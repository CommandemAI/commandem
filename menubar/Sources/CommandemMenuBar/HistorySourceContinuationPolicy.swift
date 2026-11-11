import Foundation

/// Only known omission codes emitted by the bounded source walkers may retain
/// an explicit older cursor. This never recovers skipped content, invents EOF,
/// chooses a cursor, or authorizes an automatic page loop.
enum HistorySourceContinuationPolicy {
    static func permits(provider: String, limits: [HistoryPageWire.Limit]) -> Bool {
        guard ["claude", "codex"].contains(provider) else { return false }
        let provenance: Set<String> = ["bounded_legacy_representation", "event_representation_excluded"]
        var known: Set<String> = ["scan_budget_exhausted", "record_budget_exhausted", "oversized_record", "malformed_record", "incomplete_record", "row_budget_exhausted", "scan_time_budget_exhausted"]
        // This remains a visible limitation under the SAME pinned representation.
        // It is not treated as recovered content or permission to switch formats.
        if provider == "codex" { known.insert("representation_default_unverified") }
        let restrictive = limits.filter { !provenance.contains($0.code) }
        return !restrictive.isEmpty && restrictive.allSatisfy { known.contains($0.code) }
    }
}
