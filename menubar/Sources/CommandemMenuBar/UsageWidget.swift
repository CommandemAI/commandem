import Foundation
import SwiftUI

struct FleetUsageEnvelope: Decodable, Equatable {
    let schema_version: Int
    let rows: [FleetUsageRow]
    // Additive (usage --fleet): present on the cache-only read.
    var cache: FleetUsageCache? = nil
    var lanes_at_limit: [FleetLanesAtLimit]? = nil
    var lanes_at_limit_status: String? = nil
    // Additive JOIN qualification; absent on older binaries means unknown.
    var lanes_at_limit_coverage: String? = nil
    // Additive: named accounts of one provider signed in as the same account.
    var same_account: [FleetSameAccount]? = nil
}

/// Two or more named accounts of one provider whose sign-ins resolve to the same
/// account (Go compares a hash of a non-secret identifier; the app never sees a
/// token or the identifier). `owner_step` is the one action that fixes it.
struct FleetSameAccount: Decodable, Equatable {
    let provider: String
    let accounts: [String]
    let fingerprint: String
    let owner_step: String

    /// The warning text for one account, or nil when it is not in this group.
    func notice(for account: String) -> String? {
        guard accounts.contains(where: { $0.caseInsensitiveCompare(account) == .orderedSame }) else { return nil }
        let others = accounts.filter { $0.caseInsensitiveCompare(account) != .orderedSame }
        return "Signed in as the same account as \(others.joined(separator: ", ")). They share one quota, so a second account adds no headroom. \(owner_step)"
    }
}
struct FleetUsageRow: Decodable, Equatable {
    let provider: String
    var account: String? = nil
    let kind: String
    let window: String
    var evidence: String? = nil
    var used_pct: Double? = nil
    var amount_usd: Double? = nil
    var resets_at: String? = nil
    var as_of: String? = nil
    var freshness: Int? = nil
    let source: String
    var console_url: String? = nil
    // Additive wire fields; read them through limitState / cacheState.
    var limit_state: String? = nil
    var cache_state: String? = nil
}

enum UsageWidgetDocument {
    static func render(_ rows: [FleetUsageRow], now: Date = Date()) -> AttributedString {
        var doc = AttributedString()
        let formatter = ISO8601DateFormatter()
        for row in rows {
            var value = row.evidence?.replacingOccurrences(of: "_", with: " ") ?? "unknown"
            if let pct = row.used_pct, pct.isFinite {
                let bars = Int(min(10, max(0, pct / 10)))
                value = String(repeating: "▰", count: bars) + String(repeating: "▱", count: 10 - bars)
                    + String(format: " %.0f%%", pct)
            }
            if let amount = row.amount_usd { value = String(format: "$%.2f", amount) }
            let identity = [row.provider.capitalized, row.account].compactMap { value -> String? in
                guard let value, !value.isEmpty else { return nil }
                return value
            }.joined(separator: " · ")
            var heading = AttributedString("\(identity) · \(row.window) · \(row.kind)  \(value)\n")
            heading.font = .system(size: 12, weight: .medium, design: .monospaced)
            doc.append(heading)
            var detail: [String] = []
            if let raw = row.resets_at, let reset = formatter.date(from: raw) {
                let seconds = max(0, Int(reset.timeIntervalSince(now)))
                detail.append(seconds > 0 ? "resets in \(seconds / 3600)h \((seconds % 3600) / 60)m" : "reset; awaiting capture")
            }
            detail.append(row.freshness.map { "source \($0)s old" } ?? "source age unknown")
            if let stamp = row.as_of { detail.append("as of \(stamp)") }
            var caveat = AttributedString(detail.joined(separator: " · ") + "\n" + row.source + "\n\n")
            caveat.foregroundColor = .secondary
            caveat.font = .system(size: 11)
            doc.append(caveat)
        }
        return doc
    }
}

struct UsageWidget: View {
    let rows: [FleetUsageRow]?
    let onOpen: () -> Void
    let onOpenReports: () -> Void
    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Button(action: onOpen) { Label("Usage", systemImage: "chart.bar") }
                    .buttonStyle(.plain)
                    .accessibilityHint("Open provider quota and usage details")
                Spacer()
                Button(action: onOpenReports) { Label("Reports", systemImage: "receipt") }
                    .buttonStyle(.plain)
                    .font(.caption)
                    .accessibilityHint("Open receipt-backed account and run reporting")
            }
            // One document: no per-provider view identities or lazy row layout.
            Text(rows.map { UsageWidgetDocument.render($0) }
                 ?? AttributedString("Usage unavailable. Waiting for local fleet data."))
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(12)
    }
}
