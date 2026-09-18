import Foundation
import SwiftUI

typealias InboxWidgetRow = CommandemInbox.Item
struct InboxWidgetEnvelope: Decodable {
    let items: [InboxWidgetRow]?
}

enum InboxWidgetDocument {
    static func render(_ rows: [InboxWidgetRow]) -> AttributedString {
        guard !rows.isEmpty else { return AttributedString("Nothing needs review.") }
        var doc = AttributedString()
        for (index, row) in rows.enumerated() {
            var heading = AttributedString("[\(row.urgency)] \(row.project) · \(row.title)\n")
            heading.font = .system(size: 12, weight: .medium)
            doc.append(heading)
            if let detail = row.detail, !detail.isEmpty {
                var text = AttributedString(detail + "\n")
                text.foregroundColor = .secondary
                doc.append(text)
            }
            if !row.action.isEmpty {
                HomeWidgetLink.append(actionLabel(row.kind),
                    url: HomeWidgetLink.url("inbox", index, "act"), to: &doc)
                if row.kind == "approval" {
                    doc.append(AttributedString(" · "))
                    HomeWidgetLink.append("Deny", url: HomeWidgetLink.url("inbox", index, "deny"), to: &doc)
                }
            }
            doc.append(AttributedString("\n\n"))
        }
        return doc
    }

    static func actionLabel(_ kind: String) -> String {
        switch kind {
        case "approval": return "Allow"
        case "plan": return "Approve plan"
        case "killed", "failed", "finished", "run": return "Review run"
        case "review": return "Review PR"
        default: return "Open"
        }
    }

    static func arguments(_ row: InboxWidgetRow, deny: Bool = false) -> [String] {
        // The inbox wire action for approvals omits the required decision flag.
        if row.kind == "approval" {
            return CommandemDispatch.approveToolArgs(id: row.ref, allow: !deny)
        }
        // Project-scoped actions keep project names with spaces as one argv.
        for verb in ["open", "review", "pr"] {
            let prefix = "\(verb) \(row.project)"
            if row.action == prefix { return [verb, row.project] }
            if row.action.hasPrefix(prefix + " ") {
                return [verb, row.project] + row.action.dropFirst(prefix.count).split(whereSeparator: \.isWhitespace).map(String.init)
            }
        }
        // Current no-PR actions are approve --run <id> and queue --receipts.
        // Dispatch passes argv directly; no shell evaluates the wire text.
        return row.action.split(whereSeparator: \.isWhitespace).map(String.init)
    }
}

struct InboxWidget: View {
    let rows: [InboxWidgetRow]?
    let onOpen: () -> Void
    let onAction: ([String]) -> Void
    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button(action: onOpen) { Label("Inbox", systemImage: "tray") }.buttonStyle(.plain)
            Text(rows.map { InboxWidgetDocument.render($0) } ?? AttributedString("Inbox unavailable. Waiting for local data."))
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .environment(\.openURL, OpenURLAction { url in
                    let current = rows ?? []
                    for action in ["act", "deny"] {
                        if let index = HomeWidgetLink.index(url, widget: "inbox", action: action, count: current.count) {
                            onAction(InboxWidgetDocument.arguments(current[index], deny: action == "deny"))
                            return .handled
                        }
                    }
                    return .discarded
                })
        }.padding(12)
    }
}
