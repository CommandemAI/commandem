import Foundation
import SwiftUI

struct SpendWidgetRow: Decodable, Equatable {
    var model: String? = nil
    var role: String? = nil
    var key: String? = nil
    var label: String? = nil
    let turns: Int
    let est_cost_usd: Double
    var name: String { role ?? model ?? label ?? key ?? "Unknown" }
}
struct SpendProviderRow: Decodable, Equatable {
    struct Identity: Decodable, Equatable {
        let provider: String
        let profile: String
    }
    struct Quantity: Decodable, Equatable {
        let evidence: String
        let usd: Double?
        let reportedRuns: Int
        let unknownRuns: Int
        let partial: Bool
        /// Codex list-price estimate (Go est_usd); never a reported cost.
        var estUSD: Double? = nil
        var estUnknownRuns: Int = 0

        enum CodingKeys: String, CodingKey {
            case evidence, usd, partial
            case estUSD = "est_usd"
            case estUnknownRuns = "est_unknown_runs"
            case reportedRuns = "reported_runs"
            case unknownRuns = "unknown_runs"
        }

        init(evidence: String, usd: Double?, reportedRuns: Int, unknownRuns: Int, partial: Bool = false) {
            self.evidence = evidence
            self.usd = usd
            self.reportedRuns = reportedRuns
            self.unknownRuns = unknownRuns
            self.partial = partial
        }

        init(from decoder: Decoder) throws {
            let values = try decoder.container(keyedBy: CodingKeys.self)
            evidence = try values.decode(String.self, forKey: .evidence)
            usd = try values.decodeIfPresent(Double.self, forKey: .usd)
            reportedRuns = try values.decode(Int.self, forKey: .reportedRuns)
            unknownRuns = try values.decode(Int.self, forKey: .unknownRuns)
            partial = try values.decodeIfPresent(Bool.self, forKey: .partial) ?? false
            estUSD = try values.decodeIfPresent(Double.self, forKey: .estUSD)
            estUnknownRuns = try values.decodeIfPresent(Int.self, forKey: .estUnknownRuns) ?? 0
        }
    }
    let identity: Identity
    let runs: Int
    let cost: Quantity
}
struct SpendWidgetEnvelope: Decodable, Equatable {
    var by_model: [SpendWidgetRow]?
    var providers: [SpendProviderRow]? = nil
    var by_role: [SpendWidgetRow]? = nil
    var delegated_edits: Int? = nil
    var demotions: Int? = nil
    var escalations: Int? = nil
}
enum SpendWidgetDocument {
    // One initial capture, then every fourth slow tick; never on a fast tick.
    static func shouldRefresh(slowTick: Int) -> Bool { slowTick % 4 == 0 }
    static func render(_ rows: SpendWidgetEnvelope) -> AttributedString {
        var doc = AttributedString("Spend evidence · past 7 days\n")
        for row in (rows.providers ?? []).filter({ $0.runs > 0 }) {
            let owner = "\(row.identity.provider.capitalized)@\(row.identity.profile)"
            if let usd = row.cost.usd {
                let coverage = row.cost.partial ? " · \(row.cost.unknownRuns) run(s) unknown" : ""
                doc.append(AttributedString(String(format: "%@ · $%.2f reported%@\n", owner, usd, coverage)))
            } else {
                var note = ""
                if let est = row.cost.estUSD {
                    note = String(format: " (about $%.2f at list price (estimate))", est)
                } else if row.cost.estUnknownRuns > 0 {
                    note = " (no estimate (model price unknown or cache split not recorded))"
                }
                doc.append(AttributedString("\(owner) · cost not reported\(note) · \(row.runs) run(s)\n"))
            }
        }
        if !(rows.by_model ?? []).isEmpty {
            doc.append(AttributedString("Claude archive list-price estimates\n"))
        }
        for row in rows.by_model ?? [] {
            doc.append(AttributedString(String(format: "%@ · %d turns · est $%.2f\n", row.name, row.turns, row.est_cost_usd)))
        }
        for row in rows.by_role ?? [] {
            if row.turns < 0 {
                doc.append(AttributedString(String(format: "Role %@ · $%.2f reported\n", row.name, row.est_cost_usd)))
            } else {
                doc.append(AttributedString(String(format: "Role %@ · %d turns · est $%.2f\n", row.name, row.turns, row.est_cost_usd)))
            }
        }
        if let delegated = rows.delegated_edits { doc.append(AttributedString("Delegated edits · \(delegated) (7d)\n")) }
        if let count = rows.demotions { doc.append(AttributedString("Requests demoted · \(count) (7d)\n")) }
        if let count = rows.escalations { doc.append(AttributedString("Turns escalated · \(count) (7d)\n")) }
        let providerRuns = (rows.providers ?? []).contains { $0.runs > 0 }
        if (rows.by_model ?? []).isEmpty && (rows.by_role ?? []).isEmpty && !providerRuns {
            doc.append(AttributedString("No recorded spend.\n"))
        }
        HomeWidgetLink.append("Open Usage", url: HomeWidgetLink.url("spend", 0, "usage"), to: &doc)
        return doc
    }
}

struct SpendWidget: View {
    let rows: SpendWidgetEnvelope?
    let onOpen: () -> Void
    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button(action: onOpen) { Label("Spend", systemImage: "dollarsign.circle") }.buttonStyle(.plain)
            Text(rows.map { SpendWidgetDocument.render($0) } ?? AttributedString("Spend unavailable. Waiting for local data."))
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .environment(\.openURL, OpenURLAction { url in
                    guard HomeWidgetLink.index(url, widget: "spend", action: "usage", count: 1) != nil else { return .discarded }
                    onOpen()
                    return .handled
                })
        }.padding(12)
    }
}

// Fleet role totals are reported receipt costs, with no synthetic turn count.
struct SpendFleetEnvelope: Decodable {
    struct Role: Decodable { let role: String; let cost_usd: Double }
    var by_role: [Role]?
    var delegated_edits: Int?
    var demotions: Int?
    var escalations: Int?
}
