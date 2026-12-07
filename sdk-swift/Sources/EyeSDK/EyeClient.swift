import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// A Swift port of web-sdk's `EyeClient`: session persistence (via a
/// pluggable key-value store, `UserDefaults` by default on iOS), a bounded
/// ring buffer, and size/time-threshold flush batching against the eye
/// collector's `/sessions` and `/ingest` REST endpoints.
public struct EyeEvent: Codable {
    public let eventId: String
    public let sessionId: String
    public let eventName: String
    public let clientTs: Int64
    public let payload: [String: AnyCodable]
    public let dims: [String: AnyCodable]

    enum CodingKeys: String, CodingKey {
        case eventId = "event_id"
        case sessionId = "session_id"
        case eventName = "event_name"
        case clientTs = "client_ts"
        case payload, dims
    }
}

/// Minimal `Codable` wrapper so payload/dims can hold heterogeneous JSON
/// values, mirroring the TS SDK's `Record<string, any>`.
public struct AnyCodable: Codable {
    public let value: Any

    public init(_ value: Any) { self.value = value }

    public init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        if c.decodeNil() { value = NSNull() }
        else if let v = try? c.decode(Bool.self) { value = v }
        else if let v = try? c.decode(String.self) { value = v }
        else if let v = try? c.decode(Int.self) { value = v }
        else if let v = try? c.decode(UInt64.self) { value = v }
        else if let v = try? c.decode(Double.self) { value = v }
        else if let v = try? c.decode([String: AnyCodable].self) { value = v.mapValues { $0.value } }
        else if let v = try? c.decode([AnyCodable].self) { value = v.map { $0.value } }
        else { throw DecodingError.dataCorruptedError(in: c, debugDescription: "Invalid JSON value") }
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        switch value {
        case let v as String: try c.encode(v)
        case let v as Bool: try c.encode(v)
        case let v as Int: try c.encode(v)
        case let v as Int64: try c.encode(v)
        case let v as UInt64: try c.encode(v)
        case let v as Double: try c.encode(v)
        case let v as [String: AnyCodable]: try c.encode(v)
        case let v as [AnyCodable]: try c.encode(v)
        case let v as [String: Any]: try c.encode(v.mapValues { AnyCodable($0) })
        case let v as [Any]: try c.encode(v.map { AnyCodable($0) })
        case is NSNull: try c.encodeNil()
        default: try c.encodeNil()
        }
    }
}

/// Key-value store abstraction so tests (and non-iOS targets) don't depend
/// on `UserDefaults`. `UserDefaults.standard` conforms to this out of the box.
public protocol KeyValueStore {
    func string(forKey key: String) -> String?
    func set(_ value: String, forKey key: String)
}

/// `UserDefaults.set(_:forKey:)` takes `Any?`, not `String`, so it needs an
/// explicit shim rather than a bare protocol conformance.
public final class UserDefaultsStore: KeyValueStore {
    private let defaults: UserDefaults
    public init(_ defaults: UserDefaults = .standard) { self.defaults = defaults }
    public func string(forKey key: String) -> String? { defaults.string(forKey: key) }
    public func set(_ value: String, forKey key: String) { defaults.set(value, forKey: key) }
}

public final class EyeClient {
    public struct Options {
        public var endpoint: String
        public var apiKey: String
        public var tenantId: String
        /// Namespace for endpoint- and tenant-scoped session caching.
        public var storageKey: String = "eye_session_id"
        public var maxBufferSize: Int = 1000
        public var batchSize: Int = 20
        public var flushIntervalSeconds: Double = 5.0
        public var receiptAwareFlush: Bool = false

        public init(endpoint: String, apiKey: String, tenantId: String) {
            self.endpoint = endpoint
            self.apiKey = apiKey
            self.tenantId = tenantId
        }
    }

    private let opts: Options
    private let store: KeyValueStore
    private let sessionStorageKey: String
    private let transportSession: EyeNoRedirectSession
    private var session: URLSession { transportSession.session }
    private let queue = DispatchQueue(label: "eyesdk.client")

    private var buffer: [EyeEvent] = []
    private var flushActive = false
    private var receiptNotBefore: Int64 = 0
    private var sessionId: String?
    private var sessionWaiters: [(Result<String, Error>) -> Void] = []
    private var timer: Timer?

    public init(options: Options, store: KeyValueStore = UserDefaultsStore(), urlSession: URLSession = .shared) {
        self.opts = options
        self.store = store
        self.transportSession = EyeNoRedirectSession(urlSession)
        // Length-independent encoding prevents collisions between namespaces,
        // endpoints and tenants. API key rotation does not change ownership.
        let scope = [options.storageKey, options.endpoint, options.tenantId]
            .map { Data($0.utf8).base64EncodedString() }.joined(separator: ":")
        self.sessionStorageKey = "eye:session:v2:" + scope
        self.sessionId = store.string(forKey: self.sessionStorageKey)

        if options.flushIntervalSeconds > 0 {
            let t = Timer(timeInterval: options.flushIntervalSeconds, repeats: true) { [weak self] _ in
                self?.flush { _ in }
            }
            RunLoop.main.add(t, forMode: .common)
            self.timer = t
        }
    }

    deinit {
        timer?.invalidate()
    }

    /// Stops the background flush timer.
    public func destroy() {
        timer?.invalidate()
        timer = nil
    }

    /// Returns the current buffered event count (for tests/diagnostics).
    public var bufferCount: Int {
        queue.sync { buffer.count }
    }

    public enum EyeError: Error {
        case noSession
        case http(Int)
        case invalidResponse
        case flushInProgress
        case unconfirmed(Int)
        case retryDeferred(Int64)
    }

    /// Creates a session via POST /sessions if none is cached, persisting
    /// the id in the configured store (UserDefaults by default), matching
    /// web-sdk's localStorage persistence.
    public func ensureSession(completion: @escaping (Result<String, Error>) -> Void) {
        let state: (cached: String?, start: Bool) = queue.sync {
            if let sid = sessionId { return (sid, false) }
            let start = sessionWaiters.isEmpty
            sessionWaiters.append(completion)
            return (nil, start)
        }
        if let sid = state.cached {
            completion(.success(sid))
            return
        }
        guard state.start else { return }
        guard let url = URL(string: opts.endpoint + "/sessions") else {
            finishSessionCreation(.failure(EyeError.invalidResponse))
            return
        }
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "content-type")
        req.setValue(opts.apiKey, forHTTPHeaderField: "x-api-key")
        req.httpBody = try? JSONEncoder().encode(["tenant_id": opts.tenantId])

        session.dataTask(with: req) { [self] data, resp, err in
            if let err = err { finishSessionCreation(.failure(err)); return }
            guard let http = resp as? HTTPURLResponse, (200..<300).contains(http.statusCode), let data = data else {
                finishSessionCreation(.failure(EyeError.invalidResponse))
                return
            }
            struct SessionResp: Decodable { let ID: String }
            guard let decoded = try? JSONDecoder().decode(SessionResp.self, from: data), !decoded.ID.isEmpty else {
                finishSessionCreation(.failure(EyeError.invalidResponse))
                return
            }
            finishSessionCreation(.success(decoded.ID))
        }.resume()
    }

    private func finishSessionCreation(_ result: Result<String, Error>) {
        let completed: ([(Result<String, Error>) -> Void], Result<String, Error>) = queue.sync {
            let waiters = sessionWaiters
            sessionWaiters = []
            // A caller-restored session takes precedence over an in-flight
            // network response, including a failed response.
            if let sid = sessionId { return (waiters, .success(sid)) }
            if case .success(let sid) = result {
                sessionId = sid
                store.set(sid, forKey: sessionStorageKey)
            }
            return (waiters, result)
        }
        for waiter in completed.0 { waiter(completed.1) }
    }

    /// Lets a caller seed/restore a session id directly.
    public func setSessionId(_ id: String) {
        queue.sync {
            sessionId = id
            store.set(id, forKey: sessionStorageKey)
        }
    }

    /// Buffers an event; evicts the oldest event once `maxBufferSize` is
    /// reached (ring buffer), and triggers a background flush once
    /// `batchSize` is reached (best-effort: errors are swallowed and the
    /// events stay buffered for the next attempt, matching web-sdk).
    @discardableResult
    public func track(name: String, payload: [String: AnyCodable] = [:], dims: [String: AnyCodable] = [:]) -> Bool {
        var shouldFlush = false
        var ok = true
        queue.sync {
            guard let sid = sessionId else { ok = false; return }
            var ev = EyeEvent(
                eventId: UUID().uuidString,
                sessionId: sid,
                eventName: name,
                clientTs: Int64(Date().timeIntervalSince1970 * 1000),
                payload: payload,
                dims: dims
            )
            // Freeze the wire content before accepting the event in either mode.
            guard let raw = try? JSONEncoder().encode(ev),
                  let snapshot = try? JSONDecoder().decode(EyeEvent.self, from: raw) else { ok = false; return }
            ev = snapshot
            guard opts.maxBufferSize > 0 else { ok = false; return }
            if buffer.count >= opts.maxBufferSize {
                buffer.removeFirst()
            }
            buffer.append(ev)
            shouldFlush = opts.batchSize > 0 && buffer.count >= opts.batchSize &&
                (!opts.receiptAwareFlush || receiptNotBefore <= receiptNowMs())
        }
        if !ok { return false }
        if shouldFlush {
            flush { _ in }
        }
        return true
    }

    /// POSTs all buffered events to /ingest and clears the buffer on
    /// success; re-queues them (trimmed to maxBufferSize) on failure.
    public func flush(completion: @escaping (Result<Void, Error>) -> Void) {
        if opts.receiptAwareFlush {
            flushReceiptAware(completion: completion)
            return
        }
        let events: [EyeEvent]? = queue.sync {
            if flushActive { return nil }
            let detached = buffer
            buffer = []
            if !detached.isEmpty { flushActive = true }
            return detached
        }
        guard let events = events else { completion(.failure(EyeError.flushInProgress)); return }
        guard !events.isEmpty else { completion(.success(())); return }
        guard let url = URL(string: opts.endpoint + "/ingest") else {
            finishFlush(events, error: EyeError.invalidResponse, completion: completion)
            return
        }
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "content-type")
        req.setValue(opts.apiKey, forHTTPHeaderField: "x-api-key")
        guard let body = try? JSONEncoder().encode(["events": events]) else {
            finishFlush(events, error: EyeError.invalidResponse, completion: completion)
            return
        }
        req.httpBody = body

        session.dataTask(with: req) { [weak self] _, resp, err in
            guard let self = self else { return }
            if let err = err {
                self.finishFlush(events, error: err, completion: completion)
                return
            }
            guard let http = resp as? HTTPURLResponse, (200..<300).contains(http.statusCode) else {
                let code = (resp as? HTTPURLResponse)?.statusCode ?? -1
                self.finishFlush(events, error: EyeError.http(code), completion: completion)
                return
            }
            self.finishFlush([], error: nil, completion: completion)
        }.resume()
    }


    private func flushReceiptAware(completion: @escaping (Result<Void, Error>) -> Void) {
        let detached: Result<[EyeEvent], EyeError> = queue.sync {
            if flushActive { return .failure(.flushInProgress) }
            if buffer.isEmpty { return .success([]) }
            if receiptNotBefore > receiptNowMs() { return .failure(.retryDeferred(receiptNotBefore)) }
            let events = buffer
            buffer = []
            flushActive = true
            return .success(events)
        }
        switch detached {
        case .failure(let error): completion(.failure(error))
        case .success(let events):
            guard !events.isEmpty else { completion(.success(())); return }
            flushReceiptChunks(events, offset: 0, completion: completion)
        }
    }

    private func finishFlush(_ pending: [EyeEvent], error: Error?, completion: @escaping (Result<Void, Error>) -> Void) {
        queue.sync {
            buffer = Array((pending + buffer).suffix(max(0, opts.maxBufferSize)))
            flushActive = false
        }
        if let error = error { completion(.failure(error)) }
        else { completion(.success(())) }
    }

    private func flushReceiptChunks(_ events: [EyeEvent], offset: Int, completion: @escaping (Result<Void, Error>) -> Void) {
        if offset == events.count {
            finishFlush([], error: nil, completion: completion)
            return
        }
        let deadline = queue.sync { receiptNotBefore }
        if deadline > receiptNowMs() {
            finishFlush(Array(events[offset...]), error: EyeError.retryDeferred(deadline), completion: completion)
            return
        }
        var end = offset + 1
        while end < events.count && end - offset < 100 && events[end].sessionId == events[offset].sessionId { end += 1 }
        let nextOffset = end
        let chunk = Array(events[offset..<end])
        receiptAttempt(chunk) { result in
            switch result {
            case .failure(let error):
                self.finishFlush(Array(events[offset...]), error: error, completion: completion)
            case .success(let confirmed):
                let pending = chunk.filter { !confirmed.contains($0.eventId) }
                if pending.isEmpty {
                    self.flushReceiptChunks(events, offset: nextOffset, completion: completion)
                } else {
                    self.finishFlush(pending + Array(events[nextOffset...]), error: EyeError.unconfirmed(pending.count), completion: completion)
                }
            }
        }
    }

    private struct ReceiptIdentity: Encodable {
        let session_id: String
        let event_id: String
    }

    private func receiptAttempt(_ events: [EyeEvent], completion: @escaping (Result<Set<String>, Error>) -> Void) {
        let ids = Set(events.map { $0.eventId })
        guard ids.count == events.count, events.allSatisfy({
            !$0.eventId.isEmpty && !$0.sessionId.isEmpty && $0.eventId.utf8.count <= 1024 && $0.sessionId.utf8.count <= 1024
        }), let admission = try? JSONEncoder().encode(["events": events]),
              let lookup = try? JSONEncoder().encode(["events": events.map { ReceiptIdentity(session_id: $0.sessionId, event_id: $0.eventId) }]),
              lookup.count <= 64 * 1024 else {
            completion(.failure(EyeError.invalidResponse))
            return
        }
        let transient = receiptTransientStatuses
        receiptPost("/ingest", body: admission) { status, data, error in
            struct Counts: Decodable { let accepted: Int; let rejected: Int }
            if status == 200, error == nil, let data = data,
               let counts = try? JSONDecoder().decode(Counts.self, from: data),
               counts.accepted == events.count, counts.rejected == 0 {
                completion(.success(ids))
                return
            }
            if let status = status, status != 200, !transient.contains(status) {
                completion(.failure(EyeError.http(status)))
                return
            }
            self.receiptPost("/ingest/receipts", body: lookup) { status, data, error in
                if let error = error { completion(.failure(error)); return }
                guard status == 200, let data = data else {
                    completion(.failure(EyeError.http(status ?? -1)))
                    return
                }
                struct Receipts: Decodable { let admitted_event_ids: [String] }
                guard let receipts = try? JSONDecoder().decode(Receipts.self, from: data) else {
                    completion(.failure(EyeError.invalidResponse))
                    return
                }
                let confirmed = Set(receipts.admitted_event_ids)
                guard confirmed.count == receipts.admitted_event_ids.count, confirmed.isSubset(of: ids) else {
                    completion(.failure(EyeError.invalidResponse))
                    return
                }
                completion(.success(confirmed))
            }
        }
    }

    private func receiptPost(_ path: String, body: Data, completion: @escaping (Int?, Data?, Error?) -> Void) {
        guard let url = URL(string: opts.endpoint + path) else {
            completion(nil, nil, EyeError.invalidResponse)
            return
        }
        var req = URLRequest(url: url, timeoutInterval: 10)
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "content-type")
        req.setValue(opts.apiKey, forHTTPHeaderField: "x-api-key")
        req.httpBody = body
        session.dataTask(with: req) { data, response, error in
            let http = response as? HTTPURLResponse
            let status = http?.statusCode
            if let status = status, receiptTransientStatuses.contains(status) {
                let deadline = receiptRetryAfterDeadline(http?.value(forHTTPHeaderField: "Retry-After"), now: receiptNowMs())
                self.queue.sync { self.receiptNotBefore = max(self.receiptNotBefore, deadline) }
            }
            if let error = error { completion(status, nil, error); return }
            // URLSession data tasks buffer bytes before this validation.
            guard let data = data, data.count <= 64 * 1024 else {
                completion(status, nil, EyeError.invalidResponse)
                return
            }
            completion(status, data, nil)
        }.resume()
    }

}
