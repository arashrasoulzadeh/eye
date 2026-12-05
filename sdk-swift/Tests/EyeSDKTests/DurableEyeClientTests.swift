import XCTest
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif
@testable import EyeSDK

final class DurableEyeClientTests: XCTestCase {
    func testAutomaticReplayDeliversPersistedEvents() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: dir) }
        let opts = DurableEyeClient.Options(endpoint: "https://eye.test", apiKey: "k", tenantId: "t", queueFile: dir.appendingPathComponent("q.json"))
        let delivered = expectation(description: "startup delivery")
        let post: DurableEyeClient.Transport = { route, _ in
            if route == "/sessions" { return .init(status: 200, body: Data("{\"ID\":\"s\"}".utf8)) }
            delivered.fulfill()
            return .init(status: 200, body: Data("{\"accepted\":1,\"rejected\":0}".utf8))
        }
        let first = try DurableEyeClient(options: opts, transport: post)
        _ = try first.ensureSession()
        try first.track(name: "startup")
        first.close()
        let next = try DurableEyeClient(options: opts, transport: post)
        defer { next.close() }
        let stop = try next.startAutoReplay(interval: 1)
        defer { stop() }
        wait(for: [delivered], timeout: 5)
        XCTAssertEqual(try next.diagnostics().queuedEvents, 0)
    }

    func testScheduledAndManualFlushShareOneAdmission() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: dir) }
        let opts = DurableEyeClient.Options(endpoint: "https://eye.test", apiKey: "k", tenantId: "t", queueFile: dir.appendingPathComponent("q.json"))
        let entered = DispatchSemaphore(value: 0)
        let release = DispatchSemaphore(value: 0)
        let manualStarted = expectation(description: "manual flush queued")
        let manualFinished = expectation(description: "manual flush finished")
        let sentLock = NSLock()
        var names: [String] = []
        struct Batch: Decodable { let events: [EyeEvent] }
        let client = try DurableEyeClient(options: opts, transport: { route, raw in
            if route == "/sessions" { return .init(status: 200, body: Data("{\"ID\":\"s\"}".utf8)) }
            let events = try JSONDecoder().decode(Batch.self, from: raw).events
            sentLock.lock()
            names.append(contentsOf: events.map { $0.eventName })
            let first = names.count == 1
            sentLock.unlock()
            if first {
                entered.signal()
                guard release.wait(timeout: .now() + 5) == .success else { throw DurableEyeClient.QueueError.invalidResponse }
            }
            return .init(status: 200, body: try JSONSerialization.data(withJSONObject: ["accepted": events.count, "rejected": 0]))
        })
        defer { client.close() }
        _ = try client.ensureSession()
        try client.track(name: "first")
        let stop = try client.startAutoReplay(interval: 3600)
        defer { stop() }
        // Release the blocked transport before any teardown waits for the client lock.
        defer { release.signal() }
        XCTAssertEqual(entered.wait(timeout: .now() + 5), .success)
        DispatchQueue.global().async {
            manualStarted.fulfill()
            do { XCTAssertEqual(try client.flush(), 0) }
            catch { XCTFail("manual flush failed: \(error)") }
            manualFinished.fulfill()
        }
        wait(for: [manualStarted], timeout: 5)
        release.signal()
        wait(for: [manualFinished], timeout: 5)
        stop()
        try client.track(name: "second")
        XCTAssertEqual(try client.flush(), 1)
        XCTAssertEqual(try client.diagnostics().queuedEvents, 0)
        sentLock.lock()
        let recorded = names
        sentLock.unlock()
        XCTAssertEqual(recorded, ["first", "second"])
    }

    func testRestartSelectiveReplayAndOwnership() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: dir) }
        let path = dir.appendingPathComponent("queue.json")
        let opts = DurableEyeClient.Options(endpoint: "https://eye.test", apiKey: "secret-key", tenantId: "t", queueFile: path)
        var batches: [[EyeEvent]] = []
        var sessions = 0
        let post: DurableEyeClient.Transport = { route, raw in
            if route == "/sessions" { sessions += 1; return .init(status: 200, body: Data("{\"ID\":\"s\",\"Latitude\":0,\"DeviceInfo\":\"{}\"}".utf8)) }
            struct Batch: Decodable { let events: [EyeEvent] }
            if route == "/ingest/receipts" {
                return .init(status: 200, body: try JSONSerialization.data(withJSONObject: ["admitted_event_ids": [batches[0][1].eventId]]))
            }
            batches.append(try JSONDecoder().decode(Batch.self, from: raw).events)
            return .init(status: 200, body: Data((batches.count == 1 ? "{\"accepted\":1,\"rejected\":2}" : "{\"accepted\":2,\"rejected\":0}").utf8))
        }
        let c = try DurableEyeClient(options: opts, transport: post)
        XCTAssertThrowsError(try DurableEyeClient(options: opts, transport: post))
        XCTAssertEqual(try c.ensureSession(), "s")
        try c.track(name: "a", payload: ["large": AnyCodable(9007199254740993 as Int64)])
        try c.track(name: "b")
        try c.track(name: "c")
        XCTAssertThrowsError(try c.flush())
        XCTAssertEqual(try c.diagnostics().queuedEvents, 2)
        XCTAssertFalse(try String(contentsOf: path).contains("secret-key"))
        c.close()
        var foreign = opts; foreign.tenantId = "other"
        XCTAssertThrowsError(try DurableEyeClient(options: foreign, transport: post))
        let next = try DurableEyeClient(options: opts, transport: post)
        defer { next.close() }
        XCTAssertEqual(try next.ensureSession(), "s")
        XCTAssertEqual(sessions, 1)
        XCTAssertEqual(try next.flush(), 2)
        let encoder = JSONEncoder(); encoder.outputFormatting = .sortedKeys
        XCTAssertEqual(try encoder.encode(batches[1]), try encoder.encode([batches[0][0], batches[0][2]]))
        XCTAssertEqual(batches[1][0].payload["large"]?.value as? Int, 9007199254740993)
        XCTAssertEqual(try next.diagnostics().queuedEvents, 0)
        try next.clearQueue()
        XCTAssertNil(try next.diagnostics().sessionId)
    }

    func testQuotaExpiryAndPersistedRetryAfter() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: dir) }
        var opts = DurableEyeClient.Options(endpoint: "https://eye.test", apiKey: "k", tenantId: "t", queueFile: dir.appendingPathComponent("q.json"))
        opts.maxQueueBytes = 600
        opts.maxEventAgeMs = 120000
        var now: Int64 = 1000
        var admissions = 0
        let post: DurableEyeClient.Transport = { route, _ in
            if route == "/sessions" { return .init(status: 200, body: Data("{\"ID\":\"s\"}".utf8)) }
            if route == "/ingest/receipts" { return .init(status: 200, body: Data("{}".utf8)) }
            admissions += 1
            return .init(status: 429, body: Data(), retryAfter: "60")
        }
        let c = try DurableEyeClient(options: opts, transport: post, nowMs: { now })
        _ = try c.ensureSession()
        try c.track(name: "small")
        try c.track(name: "huge", payload: ["text": AnyCodable(String(repeating: "界", count: 1000))])
        XCTAssertEqual(try c.diagnostics().queuedEvents, 1)
        XCTAssertEqual(try c.diagnostics().droppedEvents, 1)
        XCTAssertThrowsError(try c.flush())
        c.close()
        now = 2000
        let next = try DurableEyeClient(options: opts, transport: post, nowMs: { now })
        defer { next.close() }
        XCTAssertThrowsError(try next.flush()) { error in
            XCTAssertEqual(error as? DurableEyeClient.QueueError, .deferred(61000))
        }
        XCTAssertEqual(admissions, 1)
        now = 121000
        XCTAssertEqual(try next.flush(), 0)
        XCTAssertEqual(try next.diagnostics().droppedEvents, 2)
    }
}
