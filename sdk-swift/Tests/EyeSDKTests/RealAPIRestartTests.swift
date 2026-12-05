import Foundation
import XCTest
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif
@testable import EyeSDK

/// Use the actual HTTP API for all three routes. Only the admission
/// request/response is fault-injected, exactly as in the other SDK fixtures.
private final class SwiftRestartReply: @unchecked Sendable {
    private let lock = NSLock()
    private var result: Result<DurableEyeClient.Response, Error> = .failure(DurableEyeClient.QueueError.invalidResponse)
    func store(_ value: Result<DurableEyeClient.Response, Error>) {
        lock.lock(); defer { lock.unlock() }; result = value
    }
    func get() throws -> DurableEyeClient.Response {
        lock.lock(); defer { lock.unlock() }; return try result.get()
    }
}

final class RealAPIRestartTests: XCTestCase {
    func testDurableReceiptActualAPIProcessRestart() throws {
        let env = ProcessInfo.processInfo.environment
        guard let phase = env["EYE_SWIFT_E2E_PHASE"] else {
            throw XCTSkip("separate process disposable fixture required")
        }
        guard ["first", "second"].contains(phase),
              env["EYE_SDK_E2E_URL"] == "http://127.0.0.1:18081",
              let key = env["EYE_SDK_E2E_KEY"], !key.isEmpty,
              let tenant = env["EYE_SDK_E2E_TENANT"], !tenant.isEmpty,
              let work = env["EYE_SDK_E2E_WORK"], !work.isEmpty else {
            XCTFail("expected disposable local API fixture")
            return
        }
        let directory = URL(fileURLWithPath: work, isDirectory: true)
        let fixture = directory.appendingPathComponent("swift-original.json")
        let opts = DurableEyeClient.Options(endpoint: "http://127.0.0.1:18081", apiKey: key,
                                            tenantId: tenant, queueFile: directory.appendingPathComponent("swift-queue.json"))
        let session = URLSession(configuration: .ephemeral)
        defer { session.invalidateAndCancel() }
        var admissions = 0, lookups = 0, sessions = 0
        func post(_ route: String, _ body: Data) throws -> DurableEyeClient.Response {
            guard let url = URL(string: opts.endpoint + route) else { throw DurableEyeClient.QueueError.invalidOptions }
            var req = URLRequest(url: url, timeoutInterval: 10)
            req.httpMethod = "POST"
            req.httpBody = body
            req.setValue(key, forHTTPHeaderField: "x-api-key")
            req.setValue("application/json", forHTTPHeaderField: "content-type")
            let reply = SwiftRestartReply()
            let ready = DispatchSemaphore(value: 0)
            let task = session.dataTask(with: req) { data, response, error in
                defer { ready.signal() }
                if let error = error { reply.store(.failure(error)); return }
                guard let response = response as? HTTPURLResponse else {
                    reply.store(.failure(DurableEyeClient.QueueError.invalidResponse)); return
                }
                reply.store(.success(.init(status: response.statusCode, body: data ?? Data(),
                                          retryAfter: response.value(forHTTPHeaderField: "Retry-After"))))
            }
            task.resume()
            if ready.wait(timeout: .now() + 10) == .timedOut {
                task.cancel()
                throw DurableEyeClient.QueueError.timeout
            }
            return try reply.get()
        }
        func originalEvents() throws -> [[String: Any]] {
            let raw = try Data(contentsOf: fixture)
            guard let rows = try JSONSerialization.jsonObject(with: raw) as? [[String: Any]], rows.count == 3 else {
                throw DurableEyeClient.QueueError.invalidState
            }
            return rows
        }
        let client = try DurableEyeClient(options: opts, transport: { route, raw in
            if route == "/sessions" { sessions += 1; return try post(route, raw) }
            if route == "/ingest/receipts" { lookups += 1; return try post(route, raw) }
            guard route == "/ingest",
                  let body = try JSONSerialization.jsonObject(with: raw) as? [String: Any],
                  var events = body["events"] as? [[String: Any]] else {
                throw DurableEyeClient.QueueError.invalidState
            }
            admissions += 1
            if phase == "first" {
                guard events.count == 3 else { XCTFail("wrong first batch"); throw DurableEyeClient.QueueError.invalidState }
                try JSONSerialization.data(withJSONObject: events, options: .sortedKeys).write(to: fixture, options: .atomic)
                events[1].removeValue(forKey: "event_name")
                return try post(route, JSONSerialization.data(withJSONObject: ["events": events]))
            }
            let original = try originalEvents()
            let actualBytes = try JSONSerialization.data(withJSONObject: events, options: .sortedKeys)
            let expectedBytes = try JSONSerialization.data(withJSONObject: [original[1]], options: .sortedKeys)
            XCTAssertEqual(actualBytes, expectedBytes, "replayed event changed across process restart")
            let response = try post(route, raw)
            XCTAssertEqual(response.status, 200)
            let counts = try JSONSerialization.jsonObject(with: response.body) as? [String: Int]
            XCTAssertEqual(counts, ["accepted": 1, "rejected": 0])
            // The server accepted the event; only the response is lost.
            throw URLError(.networkConnectionLost)
        })
        defer { client.close() }
        let sid = try client.ensureSession()
        XCTAssertFalse(sid.isEmpty)
        if phase == "first" {
            for name in ["swift-first", "swift-rejected", "swift-third"] {
                try client.track(name: name, payload: ["marker": AnyCodable(name)])
            }
            XCTAssertThrowsError(try client.flush()) { error in
                XCTAssertEqual(error as? DurableEyeClient.QueueError, .unconfirmed(1))
            }
            XCTAssertEqual(try client.diagnostics().queuedEvents, 1)
            XCTAssertEqual(sessions, 1)
        } else {
            let original = try originalEvents()
            XCTAssertEqual(sid, original[0]["session_id"] as? String)
            XCTAssertEqual(try client.flush(), 1)
            XCTAssertEqual(try client.diagnostics().queuedEvents, 0)
            XCTAssertEqual(sessions, 0)
        }
        XCTAssertEqual(try client.diagnostics().droppedEvents, 0)
        XCTAssertEqual(admissions, 1)
        XCTAssertEqual(lookups, 1)
    }
}
