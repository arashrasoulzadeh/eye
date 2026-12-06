import Foundation

internal let receiptTransientStatuses: Set<Int> = [408, 429, 500, 502, 503, 504]

internal func receiptNowMs() -> Int64 {
    Int64(Date().timeIntervalSince1970 * 1000)
}

internal func receiptRetryAfterDeadline(_ header: String?, now: Int64) -> Int64 {
    guard let raw = header?.trimmingCharacters(in: .whitespacesAndNewlines), !raw.isEmpty else { return 0 }
    if raw.utf8.allSatisfy({ (48...57).contains($0) }) {
        return now + min(Int64(raw) ?? 86400, 86400) * 1000
    }
    let formatter = DateFormatter()
    formatter.locale = Locale(identifier: "en_US_POSIX")
    formatter.timeZone = TimeZone(secondsFromGMT: 0)
    formatter.dateFormat = "EEE, dd MMM yyyy HH:mm:ss 'GMT'"
    formatter.isLenient = false
    guard let date = formatter.date(from: raw) else { return 0 }
    let deadline = Int64(date.timeIntervalSince1970 * 1000)
    return deadline > now ? deadline : 0
}
