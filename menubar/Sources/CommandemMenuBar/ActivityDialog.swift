import SwiftUI

// GlobalActivityView shows `commandem history --json --n 100` across all
// projects, grouped by day. Reached from the toolbar clock icon; the
// cross-project activity timeline that ActivityPaneView (per-project)
// doesn't cover.
struct GlobalActivityView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    var paneHost: WorkPaneHost? = nil
    @Environment(\.dismiss) private var dismiss
    private var inPane: Bool { paneHost != nil }

    @State private var entries: [CommandemHistory.Entry] = []
    @State private var loading = true
    @State private var loadFailed = false

    var body: some View {
        let _ = RenderWatch.tick("GlobalActivityView", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                if !inPane {
                    Image(systemName: "clock.arrow.circlepath").font(.title2)
                    Text("Log").font(.title2).bold()
                }
                Spacer()
                if loading {
                    ProgressView().controlSize(.small)
                }
                Button {
                    Task { await load() }
                } label: { Image(systemName: "arrow.clockwise") }
                .buttonStyle(.borderless).help("Refresh")
                .accessibilityLabel("Refresh activity")
                .modifier(PaneAwareRefreshShortcut(inPane: inPane))
                if !inPane {
                    Button("Close") { dismiss() }
                        .keyboardShortcut(.cancelAction)
                }
            }
            .padding()

            Divider()

            if !loading && loadFailed {
                ContentUnavailableCompat(
                    title: "Couldn't load activity",
                    systemImage: "exclamationmark.triangle",
                    description: "The history command failed. Reopen to retry.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if !loading && entries.isEmpty {
                ContentUnavailableCompat(
                    title: "No activity",
                    systemImage: "clock.arrow.circlepath",
                    description: "No recorded state transitions across any project yet.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        ForEach(groupedEntries, id: \.label) { group in
                            Text(group.label)
                                .font(.caption).bold()
                                .foregroundStyle(.secondary)
                                .padding(.horizontal, Space.md)
                                .padding(.top, 10).padding(.bottom, Space.xs)
                            ForEach(group.entries) { e in
                                let (col, icon) = eventTone(e)
                                HStack(spacing: 10) {
                                    Image(systemName: icon)
                                        .foregroundStyle(col).font(.caption)
                                        .accessibilityHidden(true)
                                    VStack(alignment: .leading, spacing: 1) {
                                        HStack(spacing: 6) {
                                            Text(e.project).font(.callout).bold()
                                            Text(e.event.replacingOccurrences(
                                                of: "_", with: " "))
                                                .font(.callout)
                                        }
                                        Text(shortTime(e.ts)).font(.caption2)
                                            .foregroundStyle(.secondary)
                                    }
                                    Spacer()
                                }
                                .padding(.horizontal, Space.md).padding(.vertical, 6)
                                .accessibilityElement(children: .combine)
                                Divider()
                            }
                        }
                    }
                }
            }
        }
        .frame(minWidth: inPane ? nil : 680, idealWidth: inPane ? nil : 680,
               maxWidth: inPane ? .infinity : nil,
               minHeight: inPane ? nil : 520, idealHeight: inPane ? nil : 520,
               maxHeight: inPane ? .infinity : nil)
        .task { await load() }
    }

    private func eventTone(_ e: CommandemHistory.Entry) -> (Color, String) {
        activityEventTone(event: e.event, detailOK: e.detail?.ok)
    }

    private struct DayGroup {
        let label: String
        let entries: [CommandemHistory.Entry]
    }

    private var groupedEntries: [DayGroup] {
        let cal = Calendar.current
        var groups: [(String, [CommandemHistory.Entry])] = []
        var currentLabel = ""
        var currentBatch: [CommandemHistory.Entry] = []
        for e in entries {
            let date = dialogsParseISO(e.ts)
            let label: String
            if let d = date {
                if cal.isDateInToday(d) { label = "Today" }
                else if cal.isDateInYesterday(d) { label = "Yesterday" }
                else {
                    label = dialogsMediumDateFmt.string(from: d)
                }
            } else {
                label = String(e.ts.prefix(10))
            }
            if label != currentLabel {
                if !currentBatch.isEmpty {
                    groups.append((currentLabel, currentBatch))
                }
                currentLabel = label
                currentBatch = [e]
            } else {
                currentBatch.append(e)
            }
        }
        if !currentBatch.isEmpty {
            groups.append((currentLabel, currentBatch))
        }
        return groups.map { DayGroup(label: $0.0, entries: $0.1) }
    }

    private func shortTime(_ ts: String) -> String {
        guard let d = dialogsParseISO(ts) else {
            return String(ts.prefix(16))
        }
        return dialogsShortTimeFmt.string(from: d)
    }

    private func load() async {
        loading = true
        let fetched = await CommandemHistory.recent(
            commandemPath: model.commandemPath,
            project: nil,
            limit: 100)
        loadFailed = fetched == nil
        entries = fetched ?? []
        loading = false
    }
}
