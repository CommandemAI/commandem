import Foundation

/// ISODateCache parses an ISO-8601 timestamp ONCE per distinct string.
///
/// Why this exists as shared infrastructure rather than a local helper: parsing
/// a timestamp is far more expensive than it looks, and this codebase renders
/// timestamps PER ROW, PER RENDER. The same bug has now been measured twice:
///
///   activity feed (60 rows, ~3 parses/row, new formatter per call)
///       22.31 ms per render   <- exceeds a whole 60fps frame budget
///        5.03 ms with static formatters
///        0.13 ms memoized     <- 171x
///
///   sidebar rows (44 projects, up to 3 stamps each)
///        3.60 ms per render
///        0.06 ms memoized     <- 60x
///
/// Two lessons are baked in:
///
///  1. NEVER construct a DateFormatter/ISO8601DateFormatter per call. Building
///     one dominates the actual parse (22.31 -> 5.03ms from that alone).
///  2. Memoize by the STRING. Stamps are stable between renders -- a project's
///     commit time does not change because SwiftUI re-evaluated a body -- so the
///     cache hits on essentially every render after the first.
///
/// Format note (verified, not assumed): the Go core emits time.RFC3339Nano, and
/// in practice its stamps carry ZERO fractional digits
/// ("2026-07-22T00:19:38-04:00"). ISO8601DateFormatter with
/// `.withFractionalSeconds` also parses 3-, 6-, and 9-digit fractions correctly
/// -- so the fractional strip below is DEFENSIVE NORMALIZATION, not a bug fix;
/// it just funnels every shape onto one formatter. This is purely a performance
/// change; the previous parsers were correct, only slow.
enum ISODateCache {
    /// Second-precision with a numeric offset or 'Z' -- what remains after the
    /// fractional strip. Constructed ONCE.
    private static let plain: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime]
        return f
    }()

    /// Fallback for a stamp we failed to normalize (<= 3 fractional digits).
    private static let fractional: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f
    }()

    private static let lock = NSLock()
    private static var cache: [String: Date?] = [:]
    /// Bounded: stamps churn as commits/sessions land. A flat clear beats an
    /// LRU here -- this is a render accelerator, not a correctness store, and a
    /// cold cache costs one parse.
    private static let cap = 2048

    /// parse returns the Date for an ISO-8601 stamp, or nil if unparseable.
    /// Safe to call from any thread; safe to call in a view body (that is the
    /// entire point).
    static func parse(_ iso: String) -> Date? {
        if iso.isEmpty { return nil }
        lock.lock()
        if let hit = cache[iso] { lock.unlock(); return hit }
        lock.unlock()

        let stripped = iso.replacingOccurrences(
            of: "\\.[0-9]+", with: "", options: .regularExpression)
        let parsed = plain.date(from: stripped) ?? fractional.date(from: iso)

        lock.lock()
        if cache.count >= cap { cache.removeAll(keepingCapacity: true) }
        cache[iso] = parsed
        lock.unlock()
        return parsed
    }
}
