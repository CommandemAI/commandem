import Foundation

/// Only omission codes emitted by the bounded Claude source walker may retain
/// an explicit older cursor. This never recovers skipped content, invents EOF,
/// chooses a cursor, or authorizes an automatic page loop.
enum HistorySourceContinuationPolicy {
    static func permits(provider: String, limits: [HistoryPageWire.Limit]) -> Bool {
        guard provider == "claude" else { return false }
        let provenance: Set<String> = ["bounded_legacy_representation", "event_representation_excluded"]
        let known: Set<String> = ["scan_budget_exhausted", "record_budget_exhausted", "oversized_record", "malformed_record", "incomplete_record"]
        let restrictive = limits.filter { !provenance.contains($0.code) }
        return !restrictive.isEmpty && restrictive.allSatisfy { known.contains($0.code) }
    }
}
