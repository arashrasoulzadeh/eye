import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

// Copy configuration (including protocol classes) rather than inheriting a
// caller-owned delegate that might forward credentials to a different URL.
final class EyeNoRedirectDelegate: NSObject, URLSessionTaskDelegate, @unchecked Sendable {
    func urlSession(_ session: URLSession, task: URLSessionTask,
                    willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest,
                    completionHandler: @escaping (URLRequest?) -> Void) {
        completionHandler(nil)
    }
}

final class EyeNoRedirectSession {
    let session: URLSession
    init(_ source: URLSession) {
        session = URLSession(configuration: source.configuration, delegate: EyeNoRedirectDelegate(), delegateQueue: nil)
    }
    deinit { session.finishTasksAndInvalidate() }
}
