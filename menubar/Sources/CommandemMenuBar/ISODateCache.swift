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
        // Central zero-time guard: Go's zero time.Time ("0001-01-01T00:00:00Z")
        // is a parseable date but never a real event, so it reads as absent
        // for every caller (receipts, squadrons, bridge, activity).
        if iso.isEmpty || !GoTime.hasRealYear(iso) { return nil }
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

    /// Shared FORMATTING formatters (2026-11-25: the watchdog's own restart path
    /// and every ChatTrace line built a new ISO8601DateFormatter per call; the
    /// hang sample caught the sampler thread inside that ICU init for the
    /// whole capture). ISO8601DateFormatter is documented thread-safe.
    private static let stampSeconds: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime]
        return f
    }()

    /// `2026-11-25T13:46:19Z`, from one cached formatter.
    static func string(from date: Date) -> String { stampSeconds.string(from: date) }

    /// `2026-11-25T13:46:19.123Z`, from one cached formatter.
    static func fractionalString(from date: Date) -> String { fractional.string(from: date) }

    /// Parses a fractional-seconds stamp with the cached formatter.
    static func parseFractional(_ iso: String) -> Date? { fractional.date(from: iso) }

    /// parseGoTime is `parse` plus the `GoTime.hasRealYear` guard: the ONE
    /// place a Go-emitted timestamp that MIGHT be the zero/placeholder value
    /// should turn into a Date. See `GoTime` below for why this exists and
    /// which call sites route through it (activityDate, agent-run
    /// started_at/ended_at, receipt finished_at).
    static func parseGoTime(_ iso: String?) -> Date? {
        guard let iso, GoTime.hasRealYear(iso) else { return nil }
        return parse(iso)
    }
}

/// GoTime centralizes the "is this a REAL date, not Go's zero value" guard
/// shared by every Go-time-to-Swift-Date path in the menubar.
///
/// Trigger (owner report, 2026-10-14): `activityDate(_:)` in CommandemApp.swift
/// guarded only the empty string, so a project whose `last_action_time` /
/// `git.last_commit_time` / `claude.last_activity` carried Go's zero
/// time.Time rendered as "739897d ago" -- a real, PARSEABLE date
/// (0001-01-01T00:00:00Z), just not a real EVENT.
///
/// Mechanism: in Go, `encoding/json`'s `omitempty` does not omit a zero
/// `time.Time` -- it only special-cases empty strings/slices/maps/zero
/// numbers/nil pointers, never a zero-value STRUCT -- so a `time.Time`
/// field tagged `omitempty` (internal/agents.AgentRun.StartedAt/EndedAt,
/// and any future caller of the same pattern) serializes
/// "0001-01-01T00:00:00Z" whenever the Go side hasn't set it yet (an
/// unstarted/unfinished run). PrivateDemoView.swift already hand-rolled a
/// string-literal check for exactly this ("Go's non-pointer time.Time
/// fields encode the canonical zero date") -- proof this is a real,
/// previously-discovered contract, not a one-off guess.
///
/// `minRealYear` is comfortably before this project existed and well after
/// any legitimate placeholder, so any earlier year -- the Go zero value's
/// year 1, or a hand-typed `due = "0001-01-01"` -- is treated as "no real
/// date," never rendered as a bogus "ago"/due chip.
enum GoTime {
    static let minRealYear = 2000

    /// True when `raw`'s leading 4-digit year is a real year worth
    /// parsing/showing. Checked on the raw string -- cheaper than parsing
    /// then introspecting a Date via Calendar -- because every call site
    /// here sits in a per-row render path (ISODateCache's own doc comment
    /// above has the measured cost of doing this the slow way).
    static func hasRealYear(_ raw: String?) -> Bool {
        guard let raw, raw.count >= 4, let year = Int(raw.prefix(4)) else { return false }
        return year >= minRealYear
    }
}
