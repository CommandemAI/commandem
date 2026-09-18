import Foundation
import SwiftUI

struct ReposWidgetRow: Decodable, Equatable {
    let project: String
    let dirty: Int
    let ahead: Int
    let behind: Int
}
struct ReposWidgetSummary: Decodable, Equatable {
    let total: Int
    let git: Int
    let dirty: Int
    let ahead: Int
    let behind: Int
    let extra_branches: Int
}
struct ReposWidgetEnvelope: Decodable, Equatable {
    var repos: [ReposWidgetRow]?
    let summary: ReposWidgetSummary
    var visible: [ReposWidgetRow] {
        Array((repos ?? []).filter { $0.dirty != 0 || $0.ahead != 0 || $0.behind != 0 }.prefix(20))
    }
}
enum ReposWidgetDocument {
    static func render(_ rows: ReposWidgetEnvelope) -> AttributedString {
        let s = rows.summary
        var doc = AttributedString("\(s.total) repos · \(s.git) git · \(s.dirty) dirty · ↑\(s.ahead) ↓\(s.behind) · \(s.extra_branches) extra branches\n")
        for (i, row) in rows.visible.enumerated() {
            HomeWidgetLink.append(row.project, url: HomeWidgetLink.url("repos", i, "open"), to: &doc)
            doc.append(AttributedString(" · \(row.dirty) dirty · ↑\(row.ahead) ↓\(row.behind)\n"))
        }
        if rows.visible.isEmpty { doc.append(AttributedString("No repository changes.\n")) }
        return doc
    }
}

struct ReposWidget: View {
    let rows: ReposWidgetEnvelope?
    let onOpen: () -> Void
    let onAction: (String) -> Void
    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button(action: onOpen) { Label("Repositories", systemImage: "externaldrive") }.buttonStyle(.plain)
            Text(rows.map { ReposWidgetDocument.render($0) } ?? AttributedString("Repositories unavailable. Waiting for local data."))
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .environment(\.openURL, OpenURLAction { url in
                    let current = rows?.visible ?? []
                    guard let i = HomeWidgetLink.index(url, widget: "repos", action: "open", count: current.count) else { return .discarded }
                    onAction(current[i].project)
                    return .handled
                })
        }.padding(12)
    }
}
