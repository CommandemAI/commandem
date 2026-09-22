import Foundation
import SwiftUI

struct NextActionWidgetRow: Decodable, Equatable {
    let project: String
    var now: String? = nil
    let missions_done: Int
    let missions_total: Int

    var draft: String { "Work on the current roadmap mission: \(now ?? "")." }
}

extension NextActionWidgetRow {
    private enum CodingKeys: String, CodingKey {
        case project, now, missions_done, missions_total
        case legacyMissionsDone = "phases_done", legacyMissionsTotal = "phases_total"
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        project = try c.decode(String.self, forKey: .project)
        now = try c.decodeIfPresent(String.self, forKey: .now)
        missions_done = try c.decodeIfPresent(Int.self, forKey: .missions_done)
            ?? c.decode(Int.self, forKey: .legacyMissionsDone)
        missions_total = try c.decodeIfPresent(Int.self, forKey: .missions_total)
            ?? c.decode(Int.self, forKey: .legacyMissionsTotal)
    }
}
struct NextActionWidgetEnvelope: Decodable {
    let projects: [NextActionWidgetRow]?
}

enum NextActionWidgetDocument {
    static func render(_ rows: [NextActionWidgetRow]) -> AttributedString {
        guard !rows.isEmpty else { return AttributedString("No roadmap projects yet.") }
        var doc = AttributedString()
        for (index, row) in rows.enumerated() {
            var heading = AttributedString("\(row.project) · \(row.missions_done)/\(row.missions_total) missions done\n")
            heading.font = .system(size: 12, weight: .medium)
            doc.append(heading)
            doc.append(AttributedString((row.now ?? "No current mission") + "\n"))
            if let phase = row.now, !phase.isEmpty {
                HomeWidgetLink.append("Work on it", url: HomeWidgetLink.url("nextaction", index, "work"), to: &doc)
                doc.append(AttributedString("\n"))
            }
            doc.append(AttributedString("\n"))
        }
        return doc
    }
}

struct NextActionWidget: View {
    let rows: [NextActionWidgetRow]?
    let onOpen: () -> Void
    let onWork: (NextActionWidgetRow) -> Void
    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button(action: onOpen) { Label("Next action", systemImage: "arrow.right.circle") }.buttonStyle(.plain)
            Text(rows.map { NextActionWidgetDocument.render($0) } ?? AttributedString("Roadmap unavailable. Waiting for local data."))
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .environment(\.openURL, OpenURLAction { url in
                    let current = rows ?? []
                    guard let index = HomeWidgetLink.index(url, widget: "nextaction", action: "work", count: current.count) else { return .discarded }
                    onWork(current[index])
                    return .handled
                })
        }.padding(12)
    }
}
