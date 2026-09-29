import Foundation
import SwiftUI

struct StalledWidgetRow: Decodable, Equatable {
    let project: String
    let owned: Bool
    let idle: String
    var model: String? = nil
    let suggestion: String
    var source: String? = nil
    var account: String? = nil
    var sessionID: String? = nil

    enum CodingKeys: String, CodingKey {
        case project, owned, idle, model, suggestion, source, account
        case sessionID = "session_id"
    }

    var nudgeArguments: [String] { ["nudge", project, "--yes"] }
    var provider: String {
        guard let source, !source.isEmpty else { return "claude" }
        return source
    }
    var profile: String {
        guard let account, !account.isEmpty else { return "default" }
        return account
    }
    var providerIdentity: String {
        profile == "default" ? provider : "\(provider)/\(profile)"
    }
}
struct StalledWidgetEnvelope: Decodable {
    let stalled: [StalledWidgetRow]?
}

enum StalledWidgetDocument {
    static func render(_ rows: [StalledWidgetRow]) -> AttributedString {
        guard !rows.isEmpty else { return AttributedString("No stalled sessions.") }
        var doc = AttributedString()
        for (index, row) in rows.enumerated() {
            let model = row.model.map { " · \($0)" } ?? " · model unknown"
            var heading = AttributedString("\(row.project) · idle \(row.idle) · \(row.providerIdentity)\(model) · \(row.owned ? "owned" : "external")\n")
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
