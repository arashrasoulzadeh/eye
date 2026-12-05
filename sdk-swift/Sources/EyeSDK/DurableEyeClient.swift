import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// Blocking, opt-in receipt-aware client. Use a background executor and a
/// private, non-backed-up directory owned by one process.
public final class DurableEyeClient {
    public struct Options {
        public var endpoint: String
        public var apiKey: String
        public var tenantId: String
        public var queueFile: URL
        public var maxBufferSize = 1000
        public var maxQueueBytes = 1024 * 1024
        public var maxEventAgeMs: Int64 = 7 * 86400000
        public init(endpoint: String, apiKey: String, tenantId: String, queueFile: URL) {
            self.endpoint = endpoint
            self.apiKey = apiKey
            self.tenantId = tenantId
            self.queueFile = queueFile
        }
    }

    public struct Diagnostics {
        public let sessionId: String?
        public let queuedEvents: Int
        public let droppedEvents: Int
        public let notBeforeMs: Int64
    }

    public enum QueueError: Error, Equatable {
        case invalidOptions, invalidState, foreignQueue, alreadyOpen, closed, noSession
        case invalidResponse, http(Int), unconfirmed(Int), deferred(Int64), timeout
    }

    struct Response {
        let status: Int
        let body: Data
        var retryAfter: String? = nil
    }
    typealias Transport = (String, Data) throws -> Response

    private struct State: Codable {
        var version = 1
        let endpoint: String
        let tenantId: String
        var sessionId: String? = nil
        var events: [EyeEvent] = []
        var droppedEvents = 0
        var notBeforeMs: Int64 = 0
    }

    private static let reservationLock = NSLock()
    private static var reserved = Set<String>()
    private static let fileLimit = 16 * 1024 * 1024
    private static let transient: Set<Int> = [408, 429, 500, 502, 503, 504]
    private let lock = NSLock()
    private let options: Options
    private let path: URL
    private let transport: Transport
    private let nowMs: () -> Int64
    private var state: State
    private var closed = false
    private var ownsPath = false
    private var replayTimer: DispatchSourceTimer?
    private var replayToken: UUID?

    public convenience init(options: Options, urlSession: URLSession = .shared) throws {
        let endpoint = options.endpoint.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        let transportSession = EyeNoRedirectSession(urlSession)
        try self.init(options: options, transport: { route, body in
            guard let url = URL(string: endpoint + route) else { throw QueueError.invalidOptions }
            var req = URLRequest(url: url, timeoutInterval: 10)
            req.httpMethod = "POST"
            req.setValue("application/json", forHTTPHeaderField: "content-type")
            req.setValue(options.apiKey, forHTTPHeaderField: "x-api-key")
            req.httpBody = body
            let result = NetworkResult()
            let ready = DispatchSemaphore(value: 0)
            let task = transportSession.session.dataTask(with: req) { data, response, error in
                if let error = error { result.store(.failure(error)) }
                else if let http = response as? HTTPURLResponse {
                    // URLSession has already buffered the response. Bound
                    // parsing, not the underlying transport allocation.
                    let raw = data ?? Data()
                    result.store(.success(Response(status: http.statusCode,
                        body: raw.count <= 65536 ? raw : Data(),
                        retryAfter: http.value(forHTTPHeaderField: "Retry-After"))))
                } else { result.store(.failure(QueueError.invalidResponse)) }
                ready.signal()
            }
            task.resume()
            if ready.wait(timeout: .now() + 10) == .timedOut {
                task.cancel()
                throw QueueError.timeout
            }
            return try result.get()
        })
    }

    private final class NetworkResult: @unchecked Sendable {
        private let lock = NSLock()
        private var value: Result<Response, Error> = .failure(QueueError.invalidResponse)
        func store(_ next: Result<Response, Error>) { lock.lock(); defer { lock.unlock() }; value = next }
        func get() throws -> Response { lock.lock(); defer { lock.unlock() }; return try value.get() }
    }

    init(options: Options, transport: @escaping Transport,
         nowMs: @escaping () -> Int64 = { Int64(Date().timeIntervalSince1970 * 1000) }) throws {
        var normalized = options
        normalized.endpoint = options.endpoint.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        guard let url = URLComponents(string: normalized.endpoint),
              ["http", "https"].contains(url.scheme ?? ""), let host = url.host, !host.isEmpty,
              url.user == nil, url.password == nil, url.query == nil, url.fragment == nil,
              !options.apiKey.isEmpty, !options.tenantId.isEmpty, options.queueFile.isFileURL,
              (1...10000).contains(options.maxBufferSize),
              (2...Self.fileLimit).contains(options.maxQueueBytes),
              (1...Int64(90 * 86400000)).contains(options.maxEventAgeMs) else { throw QueueError.invalidOptions }
        let parent = options.queueFile.deletingLastPathComponent().resolvingSymlinksInPath().standardizedFileURL
        var directory: ObjCBool = false
        guard FileManager.default.fileExists(atPath: parent.path, isDirectory: &directory), directory.boolValue else {
            throw QueueError.invalidOptions
        }
        self.options = normalized
        self.path = parent.appendingPathComponent(options.queueFile.lastPathComponent)
        self.transport = transport
        self.nowMs = nowMs
        self.state = State(endpoint: normalized.endpoint, tenantId: options.tenantId)
        Self.reservationLock.lock()
        let acquired = Self.reserved.insert(path.path).inserted
        Self.reservationLock.unlock()
        guard acquired else { throw QueueError.alreadyOpen }
        ownsPath = true
        do {
            if FileManager.default.fileExists(atPath: path.path) {
                let attrs = try FileManager.default.attributesOfItem(atPath: path.path)
                guard attrs[.type] as? FileAttributeType == .typeRegular,
                      let size = attrs[.size] as? NSNumber, size.intValue <= Self.fileLimit + 65536 else {
                    throw QueueError.invalidState
                }
                let handle = try FileHandle(forReadingFrom: path)
                defer { try? handle.close() }
                let raw = try handle.read(upToCount: Self.fileLimit + 65537) ?? Data()
                guard raw.count <= Self.fileLimit + 65536 else { throw QueueError.invalidState }
                let loaded = try JSONDecoder().decode(State.self, from: raw)
                guard loaded.version == 1, loaded.droppedEvents >= 0, loaded.notBeforeMs >= 0 else { throw QueueError.invalidState }
                guard loaded.endpoint == normalized.endpoint, loaded.tenantId == options.tenantId else { throw QueueError.foreignQueue }
                state = loaded
            } else {
                try save(state)
            }
        } catch {
            close()
            throw error
        }
    }

    deinit { close() }

    public func close() {
        lock.lock(); defer { lock.unlock() }
        closed = true
        replayTimer?.cancel()
        replayTimer = nil
        replayToken = nil
        if ownsPath {
            Self.reservationLock.lock()
            Self.reserved.remove(path.path)
            Self.reservationLock.unlock()
            ownsPath = false
        }
    }

    private func serialized<T>(_ work: () throws -> T) throws -> T {
        lock.lock(); defer { lock.unlock() }
        guard !closed else { throw QueueError.closed }
        return try work()
    }

    private func save(_ next: State) throws {
        let raw = try JSONEncoder().encode(next)
        guard raw.count <= Self.fileLimit + 65536 else { throw QueueError.invalidState }
        // Atomic replacement protects normal process restart, but is not a
        // directory-fsync, physical-disk failure or encryption guarantee.
        try raw.write(to: path, options: .atomic)
        state = next
    }

    private func bound(_ events: [EyeEvent]) throws -> [EyeEvent] {
        let now = nowMs()
        let fresh = Array(events.filter {
            $0.clientTs >= 0 && ($0.clientTs > now || now - $0.clientTs < options.maxEventAgeMs)
        }.suffix(options.maxBufferSize))
        let encoder = JSONEncoder()
        var start = fresh.count, used = 2
        while start > 0 {
            let bytes = try encoder.encode(fresh[start - 1]).count + (start == fresh.count ? 0 : 1)
            if used + bytes > options.maxQueueBytes { break }
            used += bytes
            start -= 1
        }
        return Array(fresh.suffix(fresh.count - start))
    }

    private func prune() throws {
        let events = try bound(state.events)
        if events.count != state.events.count {
            var next = state
            next.droppedEvents += state.events.count - events.count
            next.events = events
            try save(next)
        }
    }

    public func ensureSession(forceNew: Bool = false) throws -> String {
        try serialized {
            try prune()
            if !forceNew, let sid = state.sessionId { return sid }
            let raw = try JSONEncoder().encode(["tenant_id": options.tenantId])
            let response = try transport("/sessions", raw)
            guard (200..<300).contains(response.status) else { throw QueueError.http(response.status) }
            struct SessionResponse: Decodable { let session_id: String?; let ID: String?; let id: String? }
            let body = try JSONDecoder().decode(SessionResponse.self, from: response.body)
            guard let sid = body.session_id ?? body.ID ?? body.id, !sid.isEmpty else { throw QueueError.invalidResponse }
            var next = state
            next.sessionId = sid
            try save(next)
            return sid
        }
    }

    public func track(name: String, payload: [String: AnyCodable] = [:], dims: [String: AnyCodable] = [:]) throws {
        try serialized {
            guard !name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { throw QueueError.invalidOptions }
            guard let sid = state.sessionId else { throw QueueError.noSession }
            let raw = try JSONEncoder().encode(EyeEvent(eventId: UUID().uuidString, sessionId: sid,
                eventName: name, clientTs: nowMs(), payload: payload, dims: dims))
            let event = try JSONDecoder().decode(EyeEvent.self, from: raw)
            let fits = raw.count + 2 <= options.maxQueueBytes
            let events = try bound(fits ? state.events + [event] : state.events)
            var next = state
            next.events = events
            next.droppedEvents += state.events.count + 1 - events.count
            try save(next)
        }
    }

    private func observe(_ response: Response) throws {
        guard Self.transient.contains(response.status), let raw = response.retryAfter?.trimmingCharacters(in: .whitespacesAndNewlines), !raw.isEmpty else { return }
        let now = nowMs()
        var deadline: Int64 = 0
        if raw.utf8.allSatisfy({ (48...57).contains($0) }) {
            deadline = now + min(Int64(raw) ?? 86400, 86400) * 1000
        } else {
            let formatter = DateFormatter()
            formatter.locale = Locale(identifier: "en_US_POSIX")
            formatter.timeZone = TimeZone(secondsFromGMT: 0)
            formatter.dateFormat = "EEE, dd MMM yyyy HH:mm:ss 'GMT'"
            formatter.isLenient = false
            if let date = formatter.date(from: raw) { deadline = Int64(date.timeIntervalSince1970 * 1000) }
        }
        if deadline > now && deadline > state.notBeforeMs {
            var next = state
            next.notBeforeMs = deadline
            try save(next)
        }
    }

    private struct Identity: Encodable { let session_id: String; let event_id: String }
    private struct Counts: Decodable { let accepted: Int; let rejected: Int }
    private struct Receipts: Decodable { let admitted_event_ids: [String] }

    private func confirmed(_ events: [EyeEvent]) throws -> Set<String> {
        let ids = Set(events.map { $0.eventId })
        guard ids.count == events.count, events.allSatisfy({
            !$0.eventId.isEmpty && !$0.sessionId.isEmpty && $0.eventId.utf8.count <= 1024 && $0.sessionId.utf8.count <= 1024
        }) else { throw QueueError.invalidState }
        let encoder = JSONEncoder()
        let lookup = try encoder.encode(["events": events.map { Identity(session_id: $0.sessionId, event_id: $0.eventId) }])
        guard lookup.count <= 65536 else { throw QueueError.invalidState }
        let admission = try encoder.encode(["events": events])
        // Transport failure may have happened after commit. Persistence
        // failures are deliberately not swallowed as transport ambiguity.
        let response = try? transport("/ingest", admission)
        if let response = response {
            try observe(response)
            if response.status == 200 {
                if response.body.count <= 65536,
                   let counts = try? JSONDecoder().decode(Counts.self, from: response.body),
                   counts.accepted == events.count && counts.rejected == 0 { return ids }
            } else if !Self.transient.contains(response.status) {
                throw QueueError.http(response.status)
            }
        }
        let receipt = try transport("/ingest/receipts", lookup)
        try observe(receipt)
        guard receipt.status == 200 else { throw QueueError.http(receipt.status) }
        guard receipt.body.count <= 65536,
              let value = try? JSONDecoder().decode(Receipts.self, from: receipt.body) else { throw QueueError.invalidResponse }
        let confirmed = Set(value.admitted_event_ids)
        guard confirmed.count == value.admitted_event_ids.count, confirmed.isSubset(of: ids) else { throw QueueError.invalidResponse }
        return confirmed
    }

    public func flush() throws -> Int {
        try serialized { try flushLocked() }
    }

    // The caller must own lock. Scheduled admission checks its generation
    // under the very same lock, so a stopped timer cannot start a stale flush.
    private func flushLocked() throws -> Int {
        try prune()
        var total = 0
        while let first = state.events.first {
            if nowMs() < state.notBeforeMs { throw QueueError.deferred(state.notBeforeMs) }
            let chunk = Array(state.events.prefix(100).prefix { $0.sessionId == first.sessionId })
            let ids = try confirmed(chunk)
            let pending = chunk.filter { !ids.contains($0.eventId) }
            var next = state
            next.events = pending + Array(state.events.dropFirst(chunk.count))
            try save(next)
            total += ids.count
            if !pending.isEmpty { throw QueueError.unconfirmed(pending.count) }
            try prune()
        }
        return total
    }

    private func replayIfActive(_ token: UUID) throws {
        lock.lock(); defer { lock.unlock() }
        guard !closed, replayToken == token else { return }
        _ = try flushLocked()
    }

    /// Starts immediate and periodic delivery on a private serial worker.
    /// The returned closure stops future attempts; an active request may finish.
    public func startAutoReplay(interval: TimeInterval = 5, onError: ((Error) -> Void)? = nil) throws -> () -> Void {
        guard interval.isFinite, (1...3600).contains(interval) else { throw QueueError.invalidOptions }
        lock.lock(); defer { lock.unlock() }
        guard !closed else { throw QueueError.closed }
        guard replayTimer == nil else { throw QueueError.alreadyOpen }
        let token = UUID()
        let timer = DispatchSource.makeTimerSource(queue: DispatchQueue(label: "eye.durable.replay"))
        replayToken = token
        replayTimer = timer
        timer.schedule(deadline: .now(), repeating: interval)
        timer.setEventHandler { [weak self] in
            guard let self = self else { return }
            do { try self.replayIfActive(token) }
            catch { onError?(error) }
        }
        timer.resume()
        return { [weak self] in
            guard let self = self else { return }
            self.lock.lock(); defer { self.lock.unlock() }
            if self.replayToken == token {
                self.replayTimer?.cancel()
                self.replayTimer = nil
                self.replayToken = nil
            }
        }
    }

    public func diagnostics() throws -> Diagnostics {
        try serialized {
            try prune()
            return Diagnostics(sessionId: state.sessionId, queuedEvents: state.events.count,
                droppedEvents: state.droppedEvents, notBeforeMs: state.notBeforeMs)
        }
    }

    public func clearQueue() throws {
        try serialized { try save(State(endpoint: options.endpoint, tenantId: options.tenantId)) }
    }
}
