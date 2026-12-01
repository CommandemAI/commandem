import Charts
import SwiftUI

// ProjectActivity is one project's row from `commandem time --json`
// (git-commit clustering): hours worked + commit count over the period.
struct ProjectActivity: Decodable, Identifiable {
    let project: String
    let hours: Double
    let commits: Int
    var id: String { project }
}

private struct TimeReport: Decodable {
    let period: String
    let projects: [ProjectActivity]
}

enum CommandemInsights {
    // Returns nil if the command FAILED (vs an empty array for "genuinely no
    // activity"), so the view can say "couldn't load" instead of "no commits".
    static func fetch(commandemPath: String?, period: String) async -> [ProjectActivity]? {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["time", "--json", "--period", period])
        guard r.ok, let data = r.output.data(using: .utf8),
              let rep = try? JSONDecoder().decode(TimeReport.self, from: data)
        else { return nil }
        return rep.projects
    }
}

// InsightsView is a native Swift Charts view of cross-project activity:
// commits or hours per project over a window, top 15 by the metric.
struct InsightsView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    /// Set when hosted as a main-window WorkPane (a stable reference, NOT a
    /// closure: see WorkPaneHost). The chrome owns title and close.
    var paneHost: WorkPaneHost? = nil
    /// Snapshot fixtures: render these rows and never shell the CLI.
    var previewRows: [ProjectActivity]? = nil
    private var inPane: Bool { paneHost != nil }
    @Environment(\.dismiss) private var dismiss

    @State private var period = "7d"
    @State private var metric = "commits"
    @State private var rows: [ProjectActivity] = []
    @State private var loading = true
    @State private var loadFailed = false

    private func value(_ p: ProjectActivity) -> Double {
        metric == "hours" ? p.hours : Double(p.commits)
    }

    private var top: [ProjectActivity] {
        Array(rows.filter { value($0) > 0 }
            .sorted { value($0) > value($1) }
            .prefix(15))
    }

    var body: some View {
        let _ = RenderWatch.tick("InsightsView", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 10) {
                if !inPane { Label("Activity", systemImage: "chart.bar.xaxis").font(.headline) }
                Spacer()
                Picker("", selection: $metric) {
                    Text("Commits").tag("commits")
                    Text("Hours").tag("hours")
                }
                .pickerStyle(.segmented).frame(width: 170).labelsHidden()
                Picker("", selection: $period) {
                    Text("7d").tag("7d")
                    Text("30d").tag("30d")
                    Text("90d").tag("90d")
                }
                .pickerStyle(.segmented).frame(width: 150).labelsHidden()
                if !inPane { Button("Done") { dismiss() }.keyboardShortcut(.defaultAction) }
            }
            .padding()
            Divider()

            if loading {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if loadFailed {
                VStack(spacing: 6) {
                    Image(systemName: "exclamationmark.triangle").font(.largeTitle).foregroundStyle(.secondary)
                    Text("Couldn't load activity.").foregroundStyle(.secondary)
                    Button("Reload") { Task { await reload() } }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if top.isEmpty {
                VStack(spacing: 6) {
                    Image(systemName: "chart.bar").font(.largeTitle).foregroundStyle(.secondary)
                    Text("No \(metric) in this window.").foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ActivityChart(rows: top, metric: metric).padding()
            }
        }
        .frame(minWidth: inPane ? nil : 580, maxWidth: inPane ? .infinity : 580,
               minHeight: inPane ? nil : 480, maxHeight: inPane ? .infinity : 480)
        // metric change just re-sorts existing rows; only a period change
        // refetches.
        .task(id: period) { await reload() }
    }

    private func reload() async {
        if let previewRows { rows = previewRows; loading = false; return }
        loading = true
        let fetched = await CommandemInsights.fetch(commandemPath: model.commandemPath, period: period)
        loadFailed = fetched == nil
        rows = fetched ?? []
        loading = false
    }
}

// ActivityChart is the data-only bar chart (horizontal, one bar per
// project), extracted so it can be rendered with fixture rows in the
// snapshot harness — no network/subprocess needed.
struct ActivityChart: View {
    let rows: [ProjectActivity]
    let metric: String

    var body: some View {
        Chart(rows) { p in
            BarMark(
                x: .value(metric == "hours" ? "Hours" : "Commits",
                          metric == "hours" ? p.hours : Double(p.commits)),
                y: .value("Project", p.project)
            )
            .foregroundStyle(Color.accentColor.gradient)
            .annotation(position: .trailing) {
                Text(metric == "hours" ? String(format: "%.1f", p.hours) : "\(p.commits)")
                    .font(.caption2).foregroundStyle(.secondary)
            }
        }
        .chartYAxis { AxisMarks(preset: .aligned) }
    }
}
