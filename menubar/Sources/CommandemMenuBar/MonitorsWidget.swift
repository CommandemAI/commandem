import Foundation
import SwiftUI

struct MonitorsWidgetRow: Decodable, Equatable {
    let project: String
    let url: String
    let status: String
    let latency_ms: Int
    var checked_at: String? = nil
}
struct MonitorsWidgetDeploy: Decodable, Equatable {
    let ts: String
    let project: String
    let version: String
    let ok: Bool
    let duration_s: Double
}
struct MonitorsWidgetEnvelope: Decodable { let results: [MonitorsWidgetRow]? }
struct MonitorsDeployEnvelope: Decodable {
    let deploys: [MonitorsWidgetDeploy]?
    var latest: MonitorsWidgetDeploy? {
        (deploys ?? []).max { (HomeWidgetTimestamp.date($0.ts) ?? .distantPast) < (HomeWidgetTimestamp.date($1.ts) ?? .distantPast) }
    }
}
// `projects --json` serializes registry.ProjectConfig's exported Go names.
struct MonitorsProjectRow: Decodable, Equatable {
    let Name: String
    let DeployCommand: String?
}
struct MonitorsProjectsEnvelope: Decodable {
    let projects: [MonitorsProjectRow]?
    var deployProjects: [String] {
        Array((projects ?? []).filter { !($0.DeployCommand ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }.map(\.Name).sorted().prefix(5))
    }
}
struct MonitorsWidgetData: Equatable {
    let checks: [MonitorsWidgetRow]?
    let deploys: [MonitorsWidgetDeploy]
    var unavailableDeploys: [String] = []
    var projectsUnavailable = false
    var projects: [String] { (checks ?? []).map(\.project) + deploys.map(\.project) }
}
enum MonitorsWidgetDocument {
    static func render(_ rows: MonitorsWidgetData) -> AttributedString {
        var doc = AttributedString()
        if rows.checks == nil { doc.append(AttributedString("\(ProductWorkspace.monitor.title) checks unavailable.\n")) }
        for (i, row) in (rows.checks ?? []).enumerated() {
            HomeWidgetLink.append(row.project, url: HomeWidgetLink.url("monitors", i, "open"), to: &doc)
            let recorded = row.checked_at.map { "last recorded \($0)" } ?? "no recorded check time"
            doc.append(AttributedString(" · \(row.status) · \(row.latency_ms) ms · \(row.url) · \(recorded)\n"))
        }
        for (i, row) in rows.deploys.enumerated() {
            HomeWidgetLink.append(row.project, url: HomeWidgetLink.url("monitors", (rows.checks ?? []).count + i, "open"), to: &doc)
            doc.append(AttributedString(String(format: " · deploy %@ · %@ · %.1fs · %@\n", row.version, row.ok ? "ok" : "failed", row.duration_s, row.ts)))
        }
        if rows.projectsUnavailable { doc.append(AttributedString("Deploy project list unavailable.\n")) }
        for project in rows.unavailableDeploys { doc.append(AttributedString("\(project) · deploy history unavailable.\n")) }
        if doc.characters.isEmpty { doc = AttributedString("No monitor checks or deploys recorded.") }
        return doc
    }
}

struct MonitorsWidget: View {
    let rows: MonitorsWidgetData?
    let onOpen: () -> Void
    let onAction: (String) -> Void
    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button(action: onOpen) { Label("Monitors and deploys", systemImage: "waveform.path.ecg") }.buttonStyle(.plain)
            Text(rows.map { MonitorsWidgetDocument.render($0) } ?? AttributedString("Monitors and deploys unavailable. Waiting for local data."))
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .environment(\.openURL, OpenURLAction { url in
                    let current = rows?.projects ?? []
                    guard let i = HomeWidgetLink.index(url, widget: "monitors", action: "open", count: current.count) else { return .discarded }
                    onAction(current[i])
                    return .handled
                })
        }.padding(12)
    }
}
