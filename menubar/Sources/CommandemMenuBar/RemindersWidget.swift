import Foundation
import SwiftUI

struct RemindersWidgetRow: Decodable, Equatable {
    let id: String
    let label: String
    var project: String? = nil
    let fires_at: String
    let remaining: String
    var cancelArguments: [String] { ["reminders", "--disable", id] }
}
struct RemindersWidgetEnvelope: Decodable { let reminders: [RemindersWidgetRow]? }
enum RemindersWidgetDocument {
    static func ordered(_ rows: [RemindersWidgetRow]) -> [RemindersWidgetRow] {
        rows.sorted {
            let a = HomeWidgetTimestamp.date($0.fires_at) ?? .distantFuture
            let b = HomeWidgetTimestamp.date($1.fires_at) ?? .distantFuture
            return a == b ? $0.id < $1.id : a < b
        }
    }
    static func render(_ rows: [RemindersWidgetRow]) -> AttributedString {
        guard !rows.isEmpty else { return AttributedString("No upcoming reminders.") }
        var doc = AttributedString()
        for (i, row) in ordered(rows).enumerated() {
            doc.append(AttributedString("\(row.label) · \(row.project ?? "Fleet") · in \(row.remaining) · \(row.fires_at)  "))
            HomeWidgetLink.append("Cancel", url: HomeWidgetLink.url("reminders", i, "cancel"), to: &doc)
            doc.append(AttributedString("\n"))
        }
        return doc
    }
}

struct RemindersWidget: View {
    let rows: [RemindersWidgetRow]?
    let onOpen: () -> Void
    let onAction: ([String]) -> Void
    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button(action: onOpen) { Label("Reminders", systemImage: "clock") }.buttonStyle(.plain)
            Text(rows.map { RemindersWidgetDocument.render($0) } ?? AttributedString("Reminders unavailable. Waiting for local data."))
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .environment(\.openURL, OpenURLAction { url in
                    let current = RemindersWidgetDocument.ordered(rows ?? [])
                    guard let i = HomeWidgetLink.index(url, widget: "reminders", action: "cancel", count: current.count) else { return .discarded }
                    onAction(current[i].cancelArguments)
                    return .handled
                })
        }.padding(12)
    }
}
