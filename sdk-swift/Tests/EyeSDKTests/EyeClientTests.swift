import XCTest
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif
@testable import EyeSDK

final class MockStore: KeyValueStore {
    var values: [String: String] = [:]
    func string(forKey key: String) -> String? { values[key] }
    func set(_ value: String, forKey key: String) { values[key] = value }
}

/// Routes URLSession requests to an in-process handler instead of the network,
/// so tests don't need a real server.
final class MockURLProtocol: URLProtocol {
    static var handler: ((URLRequest) -> (Int, Data))?
    static var responseHeaders: [String: String]?

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        guard let handler = MockURLProtocol.handler else {
            client?.urlProtocol(self, didFailWithError: NSError(domain: "mock", code: -1))
            return
        }
        let (status, data) = handler(request)
        let response = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: nil, headerFields: MockURLProtocol.responseHeaders)!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: data)
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}
}

func mockSession() -> URLSession {
    let config = URLSessionConfiguration.ephemeral
    config.protocolClasses = [MockURLProtocol.self]
    return URLSession(configuration: config)
}

final class EyeClientTests: XCTestCase {
    func testRingBufferEvictsOldestAtCapacity() {
        MockURLProtocol.handler = { _ in (200, Data("{}".utf8)) }
        var opts = EyeClient.Options(endpoint: "https://example.invalid", apiKey: "k", tenantId: "t1")
        opts.maxBufferSize = 3
        opts.batchSize = 0
        opts.flushIntervalSeconds = 0
        let client = EyeClient(options: opts, store: MockStore(), urlSession: mockSession())
        client.setSessionId("sess-1")

        for i in 0..<5 {
            client.track(name: "ev", payload: ["i": AnyCodable(i)])
        }

        XCTAssertEqual(client.bufferCount, 3)
    }

    func testFlushTriggeredBySizeThreshold() {
        let expectation = expectation(description: "flush called")
        var receivedCount = 0
        MockURLProtocol.handler = { req in
            if let body = req.httpBody_mockable, let json = try? JSONSerialization.jsonObject(with: body) as? [String: Any],
               let events = json["events"] as? [[String: Any]] {
                receivedCount = events.count
                expectation.fulfill()
            }
            return (200, Data("{\"accepted\":2,\"rejected\":0}".utf8))
        }
        var opts = EyeClient.Options(endpoint: "https://example.invalid", apiKey: "k", tenantId: "t1")
        opts.batchSize = 2
        opts.flushIntervalSeconds = 0
        let client = EyeClient(options: opts, store: MockStore(), urlSession: mockSession())
        client.setSessionId("sess-1")

        client.track(name: "a")
        client.track(name: "b") // hits batchSize=2

        wait(for: [expectation], timeout: 2.0)
        XCTAssertEqual(receivedCount, 2)
    }

    func testFlushTriggeredByTimeThreshold() {
        let expectation = expectation(description: "timer flush called")
        MockURLProtocol.handler = { _ in
            expectation.fulfill()
            return (200, Data("{\"accepted\":1,\"rejected\":0}".utf8))
        }
        var opts = EyeClient.Options(endpoint: "https://example.invalid", apiKey: "k", tenantId: "t1")
        opts.batchSize = 0
        opts.flushIntervalSeconds = 0.05
        let client = EyeClient(options: opts, store: MockStore(), urlSession: mockSession())
        client.setSessionId("sess-1")
        client.track(name: "a")

        wait(for: [expectation], timeout: 2.0)
        client.destroy()
    }

    func testEnsureSessionCreatesAndPersists() {
        MockURLProtocol.handler = { req in
            (200, Data("{\"ID\":\"sess-abc\"}".utf8))
        }
        let store = MockStore()
        var opts = EyeClient.Options(endpoint: "https://example.invalid", apiKey: "k", tenantId: "t1")
        opts.flushIntervalSeconds = 0
        let client = EyeClient(options: opts, store: store, urlSession: mockSession())

        let exp = expectation(description: "ensureSession")
        client.ensureSession { result in
            if case .success(let id) = result {
                XCTAssertEqual(id, "sess-abc")
            } else {
                XCTFail("expected success")
            }
            exp.fulfill()
        }
        wait(for: [exp], timeout: 2.0)
        XCTAssertEqual(Array(store.values.values), ["sess-abc"])
    }


    func testConcurrentSessionCreationAndExplicitRestore() {
        for restore in [false, true] {
            let entered = DispatchSemaphore(value: 0)
            let release = DispatchSemaphore(value: 0)
            let lock = NSLock()
            var requests = 0
            MockURLProtocol.handler = { _ in
                lock.lock()
                requests += 1
                lock.unlock()
                entered.signal()
                _ = release.wait(timeout: .now() + 3)
                return (200, Data("{\"ID\":\"remote\"}".utf8))
            }
            defer { MockURLProtocol.handler = nil }
            let store = MockStore()
            var opts = EyeClient.Options(endpoint: "https://example.invalid", apiKey: "k", tenantId: "t")
            opts.flushIntervalSeconds = 0
            let client = EyeClient(options: opts, store: store, urlSession: mockSession())
            let first = expectation(description: "first waiter")
            let second = expectation(description: "second waiter")
            let expected = restore ? "restored" : "remote"
            client.ensureSession { result in
                XCTAssertEqual(try? result.get(), expected)
                first.fulfill()
            }
            XCTAssertEqual(entered.wait(timeout: .now() + 2), .success)
            client.ensureSession { result in
                XCTAssertEqual(try? result.get(), expected)
                second.fulfill()
            }
            if restore { client.setSessionId("restored") }
            release.signal()
            release.signal()
            wait(for: [first, second], timeout: 5)
            let cached = expectation(description: "cached waiter")
            client.ensureSession { result in
                XCTAssertEqual(try? result.get(), expected)
                cached.fulfill()
            }
            wait(for: [cached], timeout: 2)
            lock.lock()
            XCTAssertEqual(requests, 1)
            lock.unlock()
            XCTAssertEqual(Array(store.values.values), [expected])
        }
    }

    func testSessionCacheIsScopedToTenantCollectorAndNamespace() {
        let store = MockStore()
        store.values["eye_session_id"] = "unverified-legacy"
        var requests = 0
        MockURLProtocol.handler = { _ in
            requests += 1
            return (200, Data("{\"ID\":\"new-\(requests)\"}".utf8))
        }
        defer { MockURLProtocol.handler = nil }
        func session(_ tenant: String, _ endpoint: String, _ key: String, _ namespace: String = "eye_session_id") -> String? {
            var opts = EyeClient.Options(endpoint: endpoint, apiKey: key, tenantId: tenant)
            opts.storageKey = namespace
            opts.flushIntervalSeconds = 0
            let client = EyeClient(options: opts, store: store, urlSession: mockSession())
            var result: String?
            let done = expectation(description: "session")
            client.ensureSession { response in
                result = try? response.get()
                done.fulfill()
            }
            wait(for: [done], timeout: 3)
            return result
        }
        XCTAssertEqual(session("one", "https://a.test", "k"), "new-1")
        XCTAssertEqual(session("two", "https://a.test", "k"), "new-2")
        XCTAssertEqual(session("one", "https://b.test", "k"), "new-3")
        XCTAssertEqual(session("one", "https://a.test", "rotated"), "new-1")
        XCTAssertEqual(session("one", "https://a.test", "k", "custom"), "new-4")
        XCTAssertEqual(session("two", "https://a.test", "k", "custom"), "new-5")
        XCTAssertEqual(requests, 5)
        XCTAssertEqual(store.values["eye_session_id"], "unverified-legacy")
    }

    func testFlushClearsBufferOnSuccess() {
        MockURLProtocol.handler = { _ in (200, Data("{\"accepted\":1,\"rejected\":0}".utf8)) }
        var opts = EyeClient.Options(endpoint: "https://example.invalid", apiKey: "k", tenantId: "t1")
        opts.batchSize = 0
        opts.flushIntervalSeconds = 0
        let client = EyeClient(options: opts, store: MockStore(), urlSession: mockSession())
        client.setSessionId("sess-1")
        client.track(name: "a")

        let exp = expectation(description: "flush")
        client.flush { result in
            if case .failure(let e) = result { XCTFail("flush failed: \(e)") }
            exp.fulfill()
        }
        wait(for: [exp], timeout: 2.0)
        XCTAssertEqual(client.bufferCount, 0)
    }
    func testReceiptSelectiveRetryPreservesNestedContent() throws {
        var sent: [[EyeEvent]] = []
        MockURLProtocol.handler = { req in
            guard let raw = req.httpBody_mockable else { return (400, Data()) }
            if req.url!.path == "/ingest/receipts" {
                let body = try! JSONSerialization.jsonObject(with: raw) as! [String: Any]
                let ids = (body["events"] as! [[String: String]]).map { $0["event_id"]! }
                XCTAssertEqual(ids, sent[0].map { $0.eventId })
                return (200, try! JSONSerialization.data(withJSONObject: ["admitted_event_ids": [sent[0][1].eventId]]))
            }
            struct Batch: Decodable { let events: [EyeEvent] }
            sent.append(try! JSONDecoder().decode(Batch.self, from: raw).events)
            return (200, try! JSONSerialization.data(withJSONObject: sent.count == 1
                ? ["accepted": 1, "rejected": 2] : ["accepted": sent.last!.count, "rejected": 0]))
        }
        var opts = EyeClient.Options(endpoint: "https://example.invalid", apiKey: "k", tenantId: "t")
        opts.receiptAwareFlush = true
        opts.batchSize = 0
        opts.flushIntervalSeconds = 0
        let client = EyeClient(options: opts, store: MockStore(), urlSession: mockSession())
        client.setSessionId("s")
        XCTAssertTrue(client.track(name: "a", payload: ["nested": AnyCodable(["value": ["original"]])]))
        XCTAssertTrue(client.track(name: "b"))
        XCTAssertTrue(client.track(name: "c"))
        let first = expectation(description: "partial")
        client.flush { result in
            if case .success = result { XCTFail("expected partial failure") }
            first.fulfill()
        }
        wait(for: [first], timeout: 3)
        XCTAssertEqual(client.bufferCount, 2)
        let second = expectation(description: "retry")
        client.flush { result in
            if case .failure(let error) = result { XCTFail("retry failed: \(error)") }
            second.fulfill()
        }
        wait(for: [second], timeout: 3)
        XCTAssertEqual(client.bufferCount, 0)
        XCTAssertEqual(sent[1].map { $0.eventId }, [sent[0][0].eventId, sent[0][2].eventId])
        let encode = JSONEncoder()
        encode.outputFormatting = .sortedKeys
        XCTAssertEqual(try encode.encode(sent[1][0]), try encode.encode(sent[0][0]))
        let nested = try JSONSerialization.jsonObject(with: encode.encode(sent[0][0])) as! [String: Any]
        XCTAssertEqual(((nested["payload"] as! [String: Any])["nested"] as! [String: Any])["value"] as? [String], ["original"])
    }

    func testReceiptInvalidMembershipRetainsEntireBatch() {
        for lookup in ["{}", "{\"admitted_event_ids\":null}", "{\"admitted_event_ids\":[\"foreign\"]}"] {
            MockURLProtocol.handler = { req in
                req.url!.path == "/ingest/receipts" ? (200, Data(lookup.utf8)) : (503, Data())
            }
            var opts = EyeClient.Options(endpoint: "https://example.invalid", apiKey: "k", tenantId: "t")
            opts.receiptAwareFlush = true
            opts.batchSize = 0
            opts.flushIntervalSeconds = 0
            let client = EyeClient(options: opts, store: MockStore(), urlSession: mockSession())
            client.setSessionId("s")
            client.track(name: "a")
            let done = expectation(description: "invalid receipt")
            client.flush { result in
                if case .success = result { XCTFail("invalid receipt accepted") }
                done.fulfill()
            }
            wait(for: [done], timeout: 3)
            XCTAssertEqual(client.bufferCount, 1)
        }
    }

    func testReceiptFlushDoesNotOverlapAndRetainsNewArrival() {
        let started = expectation(description: "request started")
        let finished = expectation(description: "first flush finished")
        let release = DispatchSemaphore(value: 0)
        MockURLProtocol.handler = { _ in
            started.fulfill()
            _ = release.wait(timeout: .now() + 5)
            return (200, Data("{\"accepted\":1,\"rejected\":0}".utf8))
        }
        var opts = EyeClient.Options(endpoint: "https://example.invalid", apiKey: "k", tenantId: "t")
        opts.receiptAwareFlush = true
        opts.batchSize = 0
        opts.flushIntervalSeconds = 0
        let client = EyeClient(options: opts, store: MockStore(), urlSession: mockSession())
        client.setSessionId("s")
        client.track(name: "first")
        client.flush { result in
            if case .failure(let error) = result { XCTFail("first flush: \(error)") }
            finished.fulfill()
        }
        wait(for: [started], timeout: 3)
        client.track(name: "second")
        let overlap = expectation(description: "overlap rejected")
        client.flush { result in
            if case .success = result { XCTFail("overlapping flush accepted") }
            overlap.fulfill()
        }
        wait(for: [overlap], timeout: 1)
        release.signal()
        wait(for: [finished], timeout: 3)
        XCTAssertEqual(client.bufferCount, 1)
    }

    func testLegacyFlushSerializesFailureAndSnapshotsPayload() throws {
        let started = expectation(description: "first request started")
        let finished = expectation(description: "first flush failed")
        let release = DispatchSemaphore(value: 0)
        defer { release.signal(); MockURLProtocol.handler = nil }
        var batches: [[EyeEvent]] = []
        MockURLProtocol.handler = { req in
            struct Batch: Decodable { let events: [EyeEvent] }
            guard let raw = req.httpBody_mockable,
                  let batch = try? JSONDecoder().decode(Batch.self, from: raw) else { return (400, Data()) }
            batches.append(batch.events)
            if batches.count == 1 {
                started.fulfill()
                guard release.wait(timeout: .now() + 5) == .success else { return (500, Data()) }
                return (503, Data())
            }
            return (200, Data("{}".utf8))
        }
        var opts = EyeClient.Options(endpoint: "https://example.invalid", apiKey: "k", tenantId: "t")
        opts.batchSize = 0
        opts.flushIntervalSeconds = 0
        let client = EyeClient(options: opts, store: MockStore(), urlSession: mockSession())
        client.setSessionId("s")
        let nested = NSMutableDictionary(dictionary: ["value": "original"])
        XCTAssertTrue(client.track(name: "first", payload: ["nested": AnyCodable(nested)]))
        nested["value"] = "changed"
        client.flush { result in
            if case .success = result { XCTFail("expected failed first flush") }
            finished.fulfill()
        }
        wait(for: [started], timeout: 3)
        XCTAssertTrue(client.track(name: "second"))
        let overlap = expectation(description: "overlap refused")
        client.flush { result in
            if case .failure(let error) = result {
                guard let eyeError = error as? EyeClient.EyeError, case .flushInProgress = eyeError else {
                    XCTFail("unexpected overlap error: \(error)"); overlap.fulfill(); return
                }
            } else { XCTFail("overlapping flush accepted") }
            overlap.fulfill()
        }
        wait(for: [overlap], timeout: 1)
        release.signal()
        wait(for: [finished], timeout: 3)
        XCTAssertEqual(client.bufferCount, 2)
        let retry = expectation(description: "ordered retry")
        client.flush { result in
            if case .failure(let error) = result { XCTFail("retry failed: \(error)") }
            retry.fulfill()
        }
        wait(for: [retry], timeout: 3)
        XCTAssertEqual(client.bufferCount, 0)
        XCTAssertEqual(batches.map { $0.map { $0.eventName } }, [["first"], ["first", "second"]])
        guard batches.count == 2, let first = batches[0].first, let retried = batches[1].first else {
            return XCTFail("expected two admission attempts")
        }
        XCTAssertEqual(first.eventId, retried.eventId)
        XCTAssertEqual((first.payload["nested"]?.value as? [String: Any])?["value"] as? String, "original")
        let encoder = JSONEncoder()
        encoder.outputFormatting = .sortedKeys
        XCTAssertEqual(try encoder.encode(first), try encoder.encode(retried))
    }

    func testReceiptRetryAfterDefersLaterChunksAndManualAdmission() throws {
        var calls: [String] = []
        var batches: [[EyeEvent]] = []
        MockURLProtocol.responseHeaders = ["Retry-After": "60"]
        defer { MockURLProtocol.responseHeaders = nil; MockURLProtocol.handler = nil }
        MockURLProtocol.handler = { req in
            calls.append(req.url!.path)
            if req.url!.path == "/ingest/receipts" {
                return (200, try! JSONSerialization.data(withJSONObject: ["admitted_event_ids": [batches[0][0].eventId]]))
            }
            struct Batch: Decodable { let events: [EyeEvent] }
            guard let raw = req.httpBody_mockable,
                  let batch = try? JSONDecoder().decode(Batch.self, from: raw) else { return (400, Data()) }
            batches.append(batch.events)
            return (429, Data())
        }
        var opts = EyeClient.Options(endpoint: "https://example.invalid", apiKey: "k", tenantId: "t")
        opts.receiptAwareFlush = true
        opts.batchSize = 0
        opts.flushIntervalSeconds = 0
        let client = EyeClient(options: opts, store: MockStore(), urlSession: mockSession())
        client.setSessionId("first-session")
        XCTAssertTrue(client.track(name: "first"))
        client.setSessionId("second-session")
        XCTAssertTrue(client.track(name: "second"))
        let first = expectation(description: "later chunk deferred")
        client.flush { result in
            guard case .failure(let error) = result,
                  let eyeError = error as? EyeClient.EyeError,
                  case .retryDeferred(let deadline) = eyeError else {
                XCTFail("expected retry deferral"); first.fulfill(); return
            }
            XCTAssertGreaterThan(deadline, Int64(Date().timeIntervalSince1970 * 1000))
            first.fulfill()
        }
        wait(for: [first], timeout: 3)
        XCTAssertEqual(client.bufferCount, 1)
        XCTAssertEqual(calls, ["/ingest", "/ingest/receipts"])
        let second = expectation(description: "manual flush deferred")
        client.flush { result in
            guard case .failure(let error) = result,
                  let eyeError = error as? EyeClient.EyeError,
                  case .retryDeferred = eyeError else {
                XCTFail("expected retry deferral"); second.fulfill(); return
            }
            second.fulfill()
        }
        wait(for: [second], timeout: 1)
        XCTAssertEqual(client.bufferCount, 1)
        XCTAssertEqual(calls, ["/ingest", "/ingest/receipts"])
    }

}

private extension URLRequest {
    /// URLSession sometimes moves a POST body into `httpBodyStream` before a
    /// custom URLProtocol sees the request, even though EyeClient set
    /// `httpBody` directly — so fall back to draining the stream.
    var httpBody_mockable: Data? {
        if let body = httpBody { return body }
        guard let stream = httpBodyStream else { return nil }
        stream.open()
        defer { stream.close() }
        var data = Data()
        let bufferSize = 4096
        var buffer = [UInt8](repeating: 0, count: bufferSize)
        while stream.hasBytesAvailable {
            let read = stream.read(&buffer, maxLength: bufferSize)
            if read <= 0 { break }
            data.append(buffer, count: read)
        }
        return data
    }
}
