import SwiftUI

// OverviewView is the Docker-Desktop-style landing: a global
// at-a-glance dashboard (status, bucket counts, live chat streams,
// what needs you, recent activity, usage snapshot, quick actions)
// instead of a bare "select a project" placeholder. Shown when no
// project is selected or via the Home toolbar button.
struct OverviewView: View {
    @ObservedObject var model: PolarisModel
    @ObservedObject var chatRegistry: ChatRegistry
    let connection: String
    let onSelect: (String) -> Void
    let onAdd: () -> Void
    let onPalette: () -> Void
    let onUsage: () -> Void
    let onHealth: () -> Void
    let onMonitor: () -> Void

    @State private var activity: [PolarisHistory.Entry] = []
    @State private var usageReport: PolarisUsage.Report?
    private var usage: PolarisUsage.Totals? { usageReport?.total }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                HStack(spacing: 10) {
                    // The polar bear is the brand face; its sunglasses
                    // reflect live state (! attention, ? waiting, etc.).
                    PolarBearView(mood: bearMood(model), size: 44)
                        .background(Color.white)
                        .clipShape(RoundedRectangle(cornerRadius: Radius.md))
                        .help(bearMood(model).label)
                    VStack(alignment: .leading, spacing: 0) {
                        Text("Polaris").font(.title).bold()
                        Text(bearMood(model).label)
                            .font(.caption).foregroundStyle(.secondary)
                    }
                    Spacer()
                    Circle()
                        .fill(model.streamConnected ? StatusPalette.good : StatusPalette.warn)
                        .frame(width: 8, height: 8)
                        .accessibilityLabel(model.streamConnected ? "Connected" : "Reconnecting")
                    Text(connection).font(.caption).foregroundStyle(.secondary)
                }

                // Command inlet: message a project, broadcast a goal, or run a
                // command across projects -- the home is where work gets done.
                if !model.projects.isEmpty {
                    HomeCommandBar(model: model, onSelect: onSelect)
                }

                if model.projects.isEmpty {
                    VStack(spacing: Space.md) {
                        Image(systemName: "sparkles")
                            .font(.system(size: 40)).foregroundStyle(.tint)
                            .accessibilityHidden(true)
                        Text("Welcome to Polaris").font(.title2).bold()
                        Text("Register your projects to see status, chat, and dispatch work across all of them.")
                            .font(.callout).foregroundStyle(.secondary)
                            .multilineTextAlignment(.center)
                        HStack(spacing: 10) {
                            Button { runSetup(["scan", "--yes"], "Scanning ~/Code…") } label: {
                                Label("Scan ~/Code", systemImage: "folder.badge.gearshape")
                            }
                            .buttonStyle(.borderedProminent)
                            Button { runSetup(["import", "--apply"], "Importing from claude history…") } label: {
                                Label("Import from Claude", systemImage: "square.and.arrow.down")
                            }
                            .help("Register every project you've already used claude in")
                            Button { onAdd() } label: { Label("Add manually…", systemImage: "plus") }
                        }
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, Space.xl)
                }

                HStack(spacing: Space.md) {
                    stat("Needs attention", model.attentionProjects.count, StatusPalette.warn) {
                        if let p = model.attentionProjects.first { onSelect(p.name) }
                    }
                    stat("Active", model.activeProjects.count, StatusPalette.info) {
                        if let p = model.activeProjects.first { onSelect(p.name) }
                    }
                    stat("Idle", model.quietProjects.count, .secondary) {
                        if let p = model.quietProjects.first { onSelect(p.name) }
                    }
                    stat("Projects", model.projects.count, .primary) {}
                }

                // Real-time fleet: agent runs in flight + tool approvals across
                // every project, actionable inline (poll dies when home closes).
                HomeFleetFeed(model: model)

                let live = chatRegistry.activeChats
                if !live.isEmpty {
                    SectionHeader("Live sessions")
                    // Responsive: the cards reflow into as many columns as the
                    // detail width allows, so a wide window shows several live
                    // streams side by side instead of one tall column.
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: 320), spacing: 10)],
                              spacing: 10) {
                        ForEach(live, id: \.project) { entry in
                            LiveChatCard(project: entry.project,
                                         chat: entry.chat,
                                         onSelect: { onSelect(entry.project) })
                        }
                    }
                }

                SectionHeader("Needs attention")
                if model.attentionProjects.isEmpty {
                    Text("Nothing needs you right now.")
                        .foregroundStyle(.secondary).font(.callout)
                } else {
                    ForEach(model.attentionProjects) { p in
                        Button { onSelect(p.name) } label: {
                            HStack(alignment: .firstTextBaseline) {
                                Circle().fill(StatusPalette.warn).frame(width: 7, height: 7)
                                    .accessibilityHidden(true)
                                Text(p.name)
                                Spacer()
                                Text(summary(of: p)).font(.caption)
                                    .foregroundStyle(.secondary).lineLimit(1)
                            }
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel("\(p.name), needs attention")
                        .accessibilityHint(summary(of: p))
                    }
                }

                // All projects, compact rows — a quick jump surface
                // when the sidebar is narrow or you want to scan
                // everything (not just attention).
                if !model.projects.isEmpty {
                    Divider()
                    SectionHeader("Home")
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: 200),
                                                 spacing: 10)],
                              spacing: 10) {
                        ForEach(model.projects) { p in
                            ProjectCard(project: p, onSelect: { onSelect(p.name) })
                        }
                    }
                }

                Divider()
                SectionHeader("Recent activity")
                if activity.isEmpty {
                    Text("No recent transitions.")
                        .foregroundStyle(.secondary).font(.callout)
                } else {
                    ForEach(activity.prefix(7)) { e in
                        let ok = e.detail?.ok
                        HStack(spacing: Space.sm) {
                            Image(systemName: ok == false
                                  ? "xmark.octagon.fill" : "circle.fill")
                                .font(.caption2)
                                .foregroundStyle(ok == false ? StatusPalette.bad
                                    : (ok == true ? StatusPalette.good : Color.secondary))
                                .accessibilityLabel(ok == false ? "Failed" : (ok == true ? "Passed" : "Event"))
                            Text(e.project).font(.callout)
                            Text(e.event.replacingOccurrences(of: "_", with: " "))
                                .font(.caption).foregroundStyle(.secondary)
                            Spacer()
                            Text(e.ts.prefix(16)).font(.caption2)
                                .foregroundStyle(.secondary)
                        }
                        .accessibilityElement(children: .combine)
                    }
                }

                if let u = usage {
                    Divider()
                    HStack {
                        Text("Usage").font(.headline)
                        Spacer()
                        Button("Details") { onUsage() }
                    }
                    Text("\(dialogsGrouped(u.sessions)) sessions · you \(dialogsGrouped(u.userMessages)) / agent \(dialogsGrouped(u.assistantMessages)) · \(dialogsGrouped(u.outputTokens)) output tokens")
                        .font(.callout).foregroundStyle(.secondary)

                    // REAL subscription usage (from `polaris statusline`), when
                    // available -- the same numbers Claude's own /usage shows.
                    if let r = usageReport?.real {
                        RealUsageBars(real: r)
                    }

                    if let w = usageReport?.window, let pct = w.pctUsed {
                        VStack(alignment: .leading, spacing: Space.xs) {
                            HStack {
                                Text("Window: \(w.type.replacingOccurrences(of: "_", with: " "))")
                                    .font(.caption).foregroundStyle(.secondary)
                                Spacer()
                                let resetFmt: String = {
                                    guard let d = dialogsISOPlain.date(from: w.resetsAt) else {
                                        return w.resetsAt.prefix(16).description
                                    }
                                    return "resets \(dialogsShortTimeFmt.string(from: d))"
                                }()
                                Text(resetFmt)
                                    .font(.caption2).foregroundStyle(.secondary)
                            }
                            GeometryReader { geo in
                                ZStack(alignment: .leading) {
                                    RoundedRectangle(cornerRadius: Radius.sm)
                                        .fill(Color.secondary.opacity(0.15))
                                    RoundedRectangle(cornerRadius: Radius.sm)
                                        .fill(pct > 80 ? StatusPalette.warn : Color.accentColor)
                                        .frame(width: geo.size.width
                                               * CGFloat(min(pct, 100)) / 100)
                                }
                            }
                            .frame(height: 8)
                            .accessibilityLabel("Usage: approximately \(pct) percent of window used")
                            HStack {
                                Text("~\(pct)% of window used (polaris estimate)")
                                    .font(.caption2)
                                    .foregroundStyle(pct > 80 ? .orange : .secondary)
                                if w.overage {
                                    Text("(on overage)")
                                        .font(.caption2).foregroundStyle(.red)
                                }
                                Spacer()
                            }
                        }
                        .padding(10)
                        .background(Color.secondary.opacity(0.05),
                                    in: RoundedRectangle(cornerRadius: Radius.md))
                    }
                }

                Divider()
                HStack(spacing: 10) {
                    Button { onAdd() } label: {
                        Label("Add Project", systemImage: "plus")
                    }
                    Button { onPalette() } label: {
                        Label("Command palette", systemImage: "command")
                    }
                    Button { onUsage() } label: {
                        Label("Usage", systemImage: "chart.bar")
                    }
                    Button { onHealth() } label: {
                        Label("Health", systemImage: "stethoscope")
                    }
                    Button { onMonitor() } label: {
                        Label("Monitor", systemImage: "antenna.radiowaves.left.and.right")
                    }
                    Spacer()
                }
            }
            .padding(20)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .task {
            // The overview is a glance; treat a fetch failure as empty here
            // (the dedicated Activity / Usage panes surface the error).
            activity = await PolarisHistory.recent(
                polarisPath: model.polarisPath, project: nil, limit: 40) ?? []
            usageReport = await PolarisUsage.fetch(
                polarisPath: model.polarisPath)
        }
    }

    // runSetup shells a one-shot registry command (scan/import) for the
    // first-run welcome; the stream picks up the new projects on its next tick.
    // Surface a failure instead of leaving the new user staring at an empty
    // registry wondering whether it found nothing or just broke.
    private func runSetup(_ args: [String], _ msg: String) {
        model.flash(msg)
        Task {
            let res = await PolarisExec.capture(polarisPath: model.polarisPath, args)
            if !res.ok {
                let detail = res.combined.trimmingCharacters(in: .whitespacesAndNewlines)
                model.flash(detail.isEmpty
                    ? "\(args.first ?? "Setup") failed"
                    : "\(args.first ?? "Setup") failed: \(detail.prefix(140))")
            }
        }
    }

    @ViewBuilder
    private func stat(_ label: String, _ n: Int, _ color: Color,
                      _ tap: @escaping () -> Void) -> some View {
        Button(action: tap) {
            VStack(alignment: .leading, spacing: Space.xs) {
                Text("\(n)").font(.system(.largeTitle, weight: .bold))
                    .foregroundStyle(color)
                Text(label).font(.caption).foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(Space.md)
            .background(Color.secondary.opacity(0.08),
                        in: RoundedRectangle(cornerRadius: Radius.md))
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(label): \(n)")
        .accessibilityHint(n > 0 ? "Tap to view" : "")
    }
}

// Live chat card shown in the overview for a project with an active
// polaris chat session. Shows the last few lines of streaming output
// (or thinking, or the most recent assistant message) — a terminal-
// style preview so you can monitor agents without switching projects.
//
// Was `private` when OverviewView and LiveChatCard shared a file.
// Now in OverviewDialog.swift and only used here, so it stays private.
private struct LiveChatCard: View {
    let project: String
    @ObservedObject var chat: PolarisChat
    let onSelect: () -> Void

    private var previewText: String {
        if !chat.streaming.isEmpty { return chat.streaming }
        if !chat.thinking.isEmpty { return chat.thinking }
        if let last = chat.messages.last(where: { $0.role == "assistant" }) {
            return last.text
        }
        return chat.busy ? "Working…" : "Connected"
    }

    private var isThinking: Bool {
        chat.streaming.isEmpty && !chat.thinking.isEmpty
    }

    var body: some View {
        Button(action: onSelect) {
            VStack(alignment: .leading, spacing: 6) {
                HStack(spacing: 6) {
                    Circle()
                        .fill(chat.busy ? StatusPalette.good : StatusPalette.info)
                        .frame(width: 7, height: 7)
                        .accessibilityLabel(chat.busy ? "Actively processing" : "Connected")
                    Text(project).font(.callout).bold()
                    if chat.busy {
                        ProgressView().controlSize(.small)
                            .accessibilityLabel("Processing")
                    }
                    Spacer()
                    if chat.costUSD > 0 {
                        Text(String(format: "$%.2f", chat.costUSD))
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                }
                Text(tailLines(previewText, count: 4))
                    .font(.system(.caption, design: .monospaced))
                    .foregroundStyle(isThinking ? .secondary : .primary)
                    .lineLimit(4)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(10)
            .background(Color.secondary.opacity(0.06),
                        in: RoundedRectangle(cornerRadius: Radius.md))
            .overlay(
                RoundedRectangle(cornerRadius: Radius.md)
                    .strokeBorder(chat.busy ? Color.green.opacity(0.3)
                                  : Color.secondary.opacity(0.15),
                                  lineWidth: 1))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private func tailLines(_ text: String, count: Int) -> String {
        let lines = text.components(separatedBy: .newlines)
            .filter { !$0.isEmpty }
        let tail = lines.suffix(count)
        return tail.joined(separator: "\n")
    }
}

// Compact project card for the "All projects" grid in the overview.
// Shows name + one-line status + color dot matching the sidebar bucket.
//
// Was `private` when OverviewView and ProjectCard shared a file.
// Only used by OverviewView, so it stays private here.
private struct ProjectCard: View {
    let project: PolarisProject
    let onSelect: () -> Void

    private var dotColor: Color { projectDotColor(project) }

    private var statusLabel: String { projectStatusLabel(project) }

    var body: some View {
        Button(action: onSelect) {
            HStack(spacing: Space.sm) {
                Circle().fill(dotColor).frame(width: 7, height: 7)
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(project.name).font(.callout).lineLimit(1)
                    Text(summary(of: project))
                        .font(.caption2).foregroundStyle(.secondary).lineLimit(1)
                }
                Spacer()
            }
            .padding(Space.sm)
            .background(Color.secondary.opacity(0.05),
                        in: RoundedRectangle(cornerRadius: Radius.sm))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(project.name), \(statusLabel)")
    }
}
