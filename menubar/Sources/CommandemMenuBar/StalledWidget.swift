import Foundation
import SwiftUI

struct StalledWidgetRow: Decodable, Equatable {
    let project: String
    let owned: Bool
    let idle: String
    var model: String? = nil
    let suggestion: String

    var nudgeArguments: [String] { ["nudge", project, "--yes"] }
}
struct StalledWidgetEnvelope: Decodable {
    let stalled: [StalledWidgetRow]?
}

enum StalledWidgetDocument {
    static func render(_ rows: [StalledWidgetRow]) -> AttributedString {
        guard !rows.isEmpty else { return AttributedString("No stalled sessions.") }
        var doc = AttributedString()
        for (index, row) in rows.enumerated() {
            var heading = AttributedString("\(row.project) · idle \(row.idle) · \(row.model ?? "model unknown") · \(row.owned ? "owned" : "external")\n")
            heading.font = .system(size: 12, weight: .medium)
            doc.append(heading)
            var detail = AttributedString(row.suggestion + "\n")
            detail.foregroundColor = .secondary
            doc.append(detail)
            HomeWidgetLink.append(row.owned ? "Nudge" : "Adopt",
                url: HomeWidgetLink.url("stalled", index, row.owned ? "nudge" : "adopt"), to: &doc)
            doc.append(AttributedString("\n\n"))
        }
        return doc
    }
}

struct StalledWidget: View {
    let rows: [StalledWidgetRow]?
    let onOpen: () -> Void
    let onAction: (StalledWidgetRow) -> Void
    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button(action: onOpen) { Label("Stalled", systemImage: "pause.circle") }.buttonStyle(.plain)
            Text(rows.map { StalledWidgetDocument.render($0) } ?? AttributedString("Stalled sessions unavailable. Waiting for local data."))
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .environment(\.openURL, OpenURLAction { url in
                    let current = rows ?? []
                    for action in ["nudge", "adopt"] {
                        if let index = HomeWidgetLink.index(url, widget: "stalled", action: action, count: current.count),
                           (action == "nudge") == current[index].owned {
                            onAction(current[index])
                            return .handled
                        }
                    }
                    return .discarded
                })
        }.padding(12)
    }
}
