import SwiftUI

// OverviewView is the Docker-Desktop-style landing: a global
// at-a-glance dashboard (status, bucket counts, live chat streams,
// what needs you, recent activity, usage snapshot, quick actions)
// instead of a bare "select a project" placeholder. Shown when no
// project is selected or via the Home toolbar button.
struct OverviewView: View {
    let model: CommandemModel
    @ObservedObject var chatRegistry: ChatRegistry
    let connection: String
    let onSelect: (String) -> Void
    let onAdd: () -> Void
    let onPalette: () -> Void
    let onUsage: () -> Void
    let onHealth: () -> Void
    let onMonitor: () -> Void
    let onBoard: () -> Void

    @State private var usageReport: CommandemUsage.Report?
    private var usage: CommandemUsage.Totals? { usageReport?.total }

    var body: some View {
        let _ = RenderWatch.mark("home")
        return ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                HStack(spacing: 10) {
                    // The mascot is the brand face; its expression reflects live
                    // state (resting quiet, smiling while agents run, wide-eyed
                    // on attention, asleep offline) -- the same face the Dock and
                    // menu bar wear.
                    Image(nsImage: MascotFace.image(MascotExpr.from(bearMood(model)), form: .icon, px: 44))
                        .resizable().frame(width: 44, height: 44)
                        .clipShape(RoundedRectangle(cornerRadius: Radius.md))
                        .help(bearMood(model).label)
                    VStack(alignment: .leading, spacing: 0) {
                        Text("Commandem").font(.title).bold()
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

                if model.projects.isEmpty {
                    VStack(spacing: Space.md) {
                        Image(systemName: "sparkles")
                            .font(.system(size: 40)).foregroundStyle(.tint)
                            .accessibilityHidden(true)
                        Text("Welcome to Commandem").font(.title2).bold()
                        Text("Register your projects to see status, chat, and dispatch work across all of them.")
                            .font(.callout).foregroundStyle(.secondary)
                            .multilineTextAlignment(.center)
                        HStack(spacing: 10) {
                            Button { runSetup(["scan", "--yes"], "Scanning for projects…") } label: {
                                Label("Scan for projects", systemImage: "folder.badge.gearshape")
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
                } else {
                    // Glance stats first -- the at-a-glance hero, each tappable to
                    // jump to that bucket. Kept at the top so the overview reads
                    // top-down (glance -> act -> what's live) instead of burying
                    // the counts below a long feed.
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

                    // The one place to act from home.
                    HomeCommandBar(model: model, onSelect: onSelect)

                    // Upcoming commandem reminders (snoozes, focus) -- cancellable;
                    // hidden when there are none.
                    HomeRemindersPanel(model: model)

                    // Stuck Claude sessions -- Open (adopt) any, Nudge the owned
                    // ones; hidden when nothing is stuck.
                    HomeStuckSessionsPanel(model: model, onSelect: onSelect)

                    // What needs you, with the actionable reason. Only rendered
                    // when there's actually something -- no "nothing needs you"
                    // filler taking up space on a calm day.
                    if !model.attentionProjects.isEmpty {
                        SectionHeader("Needs attention")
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

                    // Live cross-project runtime: fleet in flight, approvals,
                    // branches to review, git across projects.
                    HomeFleetFeed(model: model)

                    // Lightweight roadmap glance (load-once rollup + Now lane).
                    // The heavy embedded board (15s poll + per-project task
                    // fan-out + full kanban) was too much for the always-visible
                    // home view; the full board is one tap away via onBoard.
                    HomeRoadmapSummary(model: model, onBoard: onBoard)

                    // The project-history news feed -- curated to the signal
                    // (failures, recoveries, deploys, finished runs, commits);
                    // routine check polling is folded away by default.
                    ActivityFeedView(model: model)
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

                    // REAL subscription usage (from `commandem statusline`), when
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
                                Text("~\(pct)% of window used (commandem estimate)")
                                    .font(.caption2)
                                    .foregroundStyle(pct > 80 ? StatusPalette.warn : .secondary)
                                if w.overage {
                                    Text("(on overage)")
                                        .font(.caption2).foregroundStyle(StatusPalette.bad)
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
            // (the dedicated Activity / Usage panes surface the error). The
            // project-history feed is owned by ActivityFeedView (its own fetch).
            usageReport = await CommandemUsage.fetch(
                commandemPath: model.commandemPath)
        }
    }

    // runSetup shells a one-shot registry command (scan/import) for the
    // first-run welcome; the stream picks up the new projects on its next tick.
    // Surface a failure instead of leaving the new user staring at an empty
    // registry wondering whether it found nothing or just broke.
    private func runSetup(_ args: [String], _ msg: String) {
        model.flash(msg)
        Task {
            let res = await CommandemExec.capture(commandemPath: model.commandemPath, args)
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
// commandem chat session. Shows the last few lines of streaming output
// (or thinking, or the most recent assistant message) — a terminal-
// style preview so you can monitor agents without switching projects.
//
// Was `private` when OverviewView and LiveChatCard shared a file.
// Now in OverviewDialog.swift and only used here, so it stays private.
private struct LiveChatCard: View {
    let project: String
    var chat: CommandemChat
    let onSelect: () -> Void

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
                // Token-rate reads (chat.streaming/thinking) live ONLY in this
                // leaf, so a streamed flush re-renders the preview, not the whole
                // card (the StreamingTail pattern; a card body reading them
                // re-subscribed the card to every ~120Hz flush).
                LiveCardPreview(chat: chat)
            }
            .padding(10)
            .background(Color.secondary.opacity(0.06),
                        in: RoundedRectangle(cornerRadius: Radius.md))
            .overlay(
                RoundedRectangle(cornerRadius: Radius.md)
                    .strokeBorder(chat.busy ? StatusPalette.good.opacity(0.3)
                                  : Color.secondary.opacity(0.15),
                                  lineWidth: 1))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

}

// LiveCardPreview is the ONLY view that reads chat.streaming/thinking (the
// token-rate props). Isolating it means a streamed flush re-renders this leaf,
// not the whole LiveChatCard -- the StreamingTail pattern the render doctrine
// mandates for hot reads.
private struct LiveCardPreview: View {
    var chat: CommandemChat
    var body: some View {
        let isThinking = chat.streaming.isEmpty && !chat.thinking.isEmpty
        let preview: String = {
            if !chat.streaming.isEmpty { return chat.streaming }
            if !chat.thinking.isEmpty { return chat.thinking }
            if let last = chat.messages.last(where: { $0.role == "assistant" }) { return last.text }
            return chat.busy ? "Working…" : "Connected"
        }()
        return Text(Self.tailLines(preview, count: 4))
            .font(.system(.caption, design: .monospaced))
            .foregroundStyle(isThinking ? .secondary : .primary)
            .lineLimit(4)
            .frame(maxWidth: .infinity, alignment: .leading)
    }

    static func tailLines(_ text: String, count: Int) -> String {
        let lines = text.components(separatedBy: .newlines).filter { !$0.isEmpty }
        return lines.suffix(count).joined(separator: "\n")
    }
}

