import XCTest
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif
@testable import EyeSDK

final class RedirectPolicyTests: XCTestCase {
    func testRedirectDelegateRejectsEveryRedirect() {
        let delegate = EyeNoRedirectDelegate()
        let session = URLSession(configuration: .ephemeral)
        defer { session.invalidateAndCancel() }
        let original = URL(string: "https://eye.test/ingest")!
        let foreign = URL(string: "https://foreign.invalid/collect")!
        let task = session.dataTask(with: original)
        for code in [301,302,303,307,308] {
            let response = HTTPURLResponse(url: original, statusCode: code, httpVersion: "HTTP/1.1", headerFields: ["Location":foreign.absoluteString])!
            let done = expectation(description: "reject redirect")
            delegate.urlSession(session, task: task, willPerformHTTPRedirection: response, newRequest: URLRequest(url: foreign)) { next in
                XCTAssertNil(next)
                done.fulfill()
            }
            wait(for: [done], timeout: 1)
        }
        task.cancel()
    }

    func testRedirectResponsesRetainMemoryAndDurableQueue() throws {
        for code in [301,302,303,307,308] {
            for aware in [false,true] {
                var opts = EyeClient.Options(endpoint: "https://eye.test", apiKey: "k", tenantId: "t")
                opts.receiptAwareFlush = aware
                opts.batchSize = 0
                opts.flushIntervalSeconds = 0
                let store = MockStore()
                let source = mockSession()
                defer { source.invalidateAndCancel() }
                let client = EyeClient(options: opts, store: store, urlSession: source)
                MockURLProtocol.handler = { _ in (code, Data("{\"ID\":\"foreign\"}".utf8)) }
                let created = expectation(description: "redirected session rejected")
                client.ensureSession { result in
                    if case .success = result { XCTFail("redirected session accepted") }
                    created.fulfill()
                }
                wait(for: [created], timeout: 3)
                XCTAssertTrue(store.values.isEmpty)
                client.setSessionId("s")
                client.track(name: "a")
                let flushed = expectation(description: "redirected ingest rejected")
                client.flush { result in
                    if case .success = result { XCTFail("redirected admission accepted") }
                    flushed.fulfill()
                }
                wait(for: [flushed], timeout: 3)
                XCTAssertEqual(client.bufferCount, 1)
                if aware {
                    MockURLProtocol.handler = { request in
                        request.url!.path == "/ingest/receipts" ? (code, Data()) : (200, Data("{\"accepted\":0,\"rejected\":1}".utf8))
                    }
                    let lookup = expectation(description: "redirected lookup rejected")
                    client.flush { result in
                        if case .success = result { XCTFail("redirected lookup accepted") }
                        lookup.fulfill()
                    }
                    wait(for: [lookup], timeout: 3)
                    XCTAssertEqual(client.bufferCount, 1)
                }
            }
            let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: false)
            defer { try? FileManager.default.removeItem(at: dir) }
            let opts = DurableEyeClient.Options(endpoint: "https://eye.test", apiKey: "k", tenantId: "t", queueFile: dir.appendingPathComponent("q"))
            let source = mockSession()
            defer { source.invalidateAndCancel() }
            let client = try DurableEyeClient(options: opts, urlSession: source)
            defer { client.close() }
            MockURLProtocol.handler = { _ in (code, Data()) }
            XCTAssertThrowsError(try client.ensureSession())
            MockURLProtocol.handler = { _ in (200, Data("{\"ID\":\"s\"}".utf8)) }
            XCTAssertEqual(try client.ensureSession(), "s")
            try client.track(name: "a")
            MockURLProtocol.handler = { _ in (code, Data()) }
            XCTAssertThrowsError(try client.flush())
            XCTAssertEqual(try client.diagnostics().queuedEvents, 1)
        }
    }
}
