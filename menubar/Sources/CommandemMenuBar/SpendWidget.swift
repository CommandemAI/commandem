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
struct SpendWidgetEnvelope: Decodable, Equatable {
    var by_model: [SpendWidgetRow]?
    var by_role: [SpendWidgetRow]? = nil
    var delegated_edits: Int? = nil
    var demotions: Int? = nil
    var escalations: Int? = nil
}
enum SpendWidgetDocument {
    // One initial capture, then every fourth slow tick; never on a fast tick.
    static func shouldRefresh(slowTick: Int) -> Bool { slowTick % 4 == 0 }
    static func render(_ rows: SpendWidgetEnvelope) -> AttributedString {
        var doc = AttributedString("Estimated spend · past 7 days\n")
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
        if (rows.by_model ?? []).isEmpty && (rows.by_role ?? []).isEmpty {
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
