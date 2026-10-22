import SwiftUI

// OverviewView is the Docker-Desktop-style landing: a global
// at-a-glance dashboard (status, bucket counts, live chat streams,
// what needs you, recent activity, usage snapshot, quick actions)
// instead of a bare "select a project" placeholder. Shown when no
// project is selected or via the Home toolbar button.
struct OverviewView: View {
    let model: CommandemModel
    @ObservedObject var chatRegistry: ChatRegistry
    let onSelect: (String) -> Void
    let onAdd: () -> Void
    var onImportFolder: () -> Void = {}
    let onPalette: () -> Void
    let onUsage: () -> Void
    let onHealth: () -> Void
    let onMonitor: () -> Void
    let onBoard: () -> Void
    var onReviewQueue: () -> Void = {}
    // Injected fixture for the snapshot harness: threaded to the embedded
    // HomeCommandBar's role-binding caption (see its own doc comment).
    var previewRolePayload: RolesSettingsPayload? = nil
    // Optional presentation inputs for the isolated website capture. Nil
    // preserves the real Home data sources for every normal caller.
    var previewFleetFixture: HomeFleetFixture? = nil
    var previewLiveSessionCount: Int? = nil

    @State private var usageReport: CommandemUsage.Report?
    private var usage: CommandemUsage.Totals? { usageReport?.total }

    var body: some View {
        let _ = RenderWatch.mark("home")
        // GREEDY FRAME (2026-08-19): see the modifier at the end of this
        // ScrollView. Without it the parent consults this scroll view's IDEAL
        // height, which walks the entire lazy child list -- the
        // ScrollViewLayoutComputer -> LazyLayoutComputer -> ForEachList
        // .applyNodes chain that the transcript's own greedy frame was added to
        // stop in 2026-08. This view is a SUPER-PANE over the detail area, so
        // the parent already decided the geometry; consulting the content was
        // never needed.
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
                        // The span claim as copy (review S7): the cross-view IS
                        // the product, so the screen that embodies it says so.
                        // Every number here is live and checkable.
                        Text(spanLine)
                            .font(.caption).foregroundStyle(.secondary)
                    }
                    Spacer()
                    Circle()
                        .fill(model.streamConnected ? StatusPalette.good : StatusPalette.warn)
                        .frame(width: 8, height: 8)
                        .accessibilityLabel(model.streamConnected ? "Connected" : "Reconnecting")
                    Text(ConnectionStatusBar.text(for: model)).font(.caption).foregroundStyle(.secondary)
                }

                ReviewQueueSummary(count: model.reviewTotal, onOpen: onReviewQueue)
                    .equatable()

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
                            // Was a blind `scan --yes` on ~/Code: every repo found got
                            // registered with no chance to deselect one. This now opens
                            // the review sheet (choose folder/depth, scan, tick which
                            // candidates to register) -- nothing is written until the
                            // user confirms a selection.
                            Button { onImportFolder() } label: {
                                Label("Scan for projects", systemImage: "folder.badge.gearshape")
                            }
                            .buttonStyle(.borderedProminent)
                            Button { runSetup(["import", "--apply"], "Importing from \(["claude", "codex", "gemini"].map(ChatAgentPrefs.label).joined(separator: " / ")) history…") } label: {
                                Label("Import from \(["claude", "codex", "gemini"].map(ChatAgentPrefs.label).joined(separator: " / "))", systemImage: "square.and.arrow.down")
                            }
                            .help("Register every project you've already used \(["claude", "codex", "gemini"].map(ChatAgentPrefs.label).joined(separator: " / ")) in")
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
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: 140), spacing: Space.md)],
                              spacing: Space.md) {
                        stat("Projects needing attention", model.attentionProjects.count, StatusPalette.warn) {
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

                    // THE HERO (review S1): the urgency-ranked attention list
                    // -- the one irreplaceable output -- sits directly under
                    // the glance layer, each row carrying its suggested action
                    // and a one-tap dispatch. When nothing needs you, the
                    // section claims the victory instead of vanishing: for a
                    // proactive product, "all clear" is the deliverable.
                    attentionHero

                    // The one place to act from home -- BELOW what needs you
                    // (attention outranks dispatch on a command center).
                    HomeCommandBar(model: model, onSelect: onSelect,
                                   previewRolePayload: previewRolePayload)

                    // Connect your phone: the first-class mobile-pairing flow
                    // (starts the app-supervised web server, shows the QR +
                    // code, lists devices). Its own view + sheet, so it never
                    // grows CommandemWindow.body.
                    HomeConnectPhoneButton(model: model)

                    // Upcoming commandem reminders (snoozes, focus) -- cancellable;
                    // hidden when there are none.
                    HomeRemindersPanel(model: model)

                    // Stuck Claude sessions -- Open (adopt) any, Nudge the owned
                    // ones; hidden when nothing is stuck.
                    HomeStuckSessionsPanel(model: model, onSelect: onSelect)

                    // NOTE (review C3): the Live-sessions card grid is gone.
                    // Home carried three chat frames (this grid, the Chats
                    // rows, the Live flow with its own composer); the fleet
                    // feed's Chats + Live flow are the read-mostly "agents
                    // live" surface, with the flow's single composer.

                    // Live cross-project runtime: fleet in flight, approvals,
                    // branches to review, git across projects.
                    HomeFleetFeed(model: model, onSelect: onSelect, fixture: previewFleetFixture)

                    // Quota worker: turn unused weekly allowance into a
                    // reviewable batch of roadmap work (button-triggered; no
                    // spawn on home open). Sits between the live fleet and the
                    // roadmap glance -- it turns roadmap missions into fleet runs.
                    HomeSaturatePanel(model: model)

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
                        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.05),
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
                        Label(ProductWorkspace.monitor.title, systemImage: ProductWorkspace.monitor.systemImage)
                    }
                    Spacer()
                }
            }
            .padding(20)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        // The greedy frame itself: answer the parent's DEFINITE proposal
        // directly and never let it consult this content's ideal height. Same
        // idiom as ChatPaneView's transcript frame. HONESTY NOTE: the probe
        // built for it (GreedyFrameProbeTests) measured 1.0x on a synthetic
        // reproduction, so this ships as HYGIENE (the idiom every other
        // scrolled surface here already carries), NOT as the launch-wedge fix.
        // The sub-region beacon below is what will actually attribute the next
        // wedge.
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        // WINDOW-GRAPH ATTRIBUTION (2026-08-19): pairs with the sidebar's
        // probe; whichever region the wedge re-measures shows entries>exits.
        .background(LayoutBeaconProbe(counter: .content, sub: .home))
        .task {
            // The overview is a glance; treat a fetch failure as empty here
            // (the dedicated Activity / Usage panes surface the error). The
            // project-history feed is owned by ActivityFeedView (its own fetch).
            usageReport = await CommandemUsage.fetch(
                commandemPath: model.commandemPath)
        }
    }

    // The live, checkable span line under the brand header (S7).
    private var spanLine: String {
        var parts = ["\(model.projects.count) repos"]
        let live = previewLiveSessionCount ?? chatRegistry.activeChats.count
        if live > 0 { parts.append("\(live) live session\(live == 1 ? "" : "s")") }
        parts.append("all on your machine")
        return parts.joined(separator: " · ")
    }

    // The attention hero: project + suggested action + one-tap dispatch, or
    // the all-clear claim. Rows are Equatable child structs (render doctrine:
    // home holds live state, so a row must skip when ITS project didn't
    // change).
    @ViewBuilder private var attentionHero: some View {
        if model.attentionProjects.isEmpty {
            HStack(spacing: Space.sm) {
                Image(systemName: "checkmark.circle")
                    .foregroundStyle(StatusPalette.good)
                Text("All clear across \(model.projects.count) repos")
                    .font(.callout.weight(.semibold))
                Text("nothing needs you")
                    .font(.callout).foregroundStyle(.secondary)
                Spacer()
            }
            .padding(Space.md)
            .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                           in: RoundedRectangle(cornerRadius: Radius.md))
        } else {
            VStack(alignment: .leading, spacing: Space.sm) {
                SectionHeader("Needs attention")
                ForEach(model.attentionProjects.prefix(5)) { p in
                    AttentionHeroRow(
                        name: p.name, reason: summary(of: p),
                        emoji: p.iconEmoji, imagePath: p.iconImage,
                        colorHex: p.iconColor, monogram: p.monogram,
                        onOpen: { onSelect(p.name) },
                        onDismiss: { model.dismissAttention(p) },
                        onSnooze: {
                            CommandemDispatch.snooze(commandemPath: model.commandemPath,
                                                     project: p.name, duration: SnoozePrefs.defaultDuration)
                            model.flash("Snoozed \(p.name) 24h")
                        })
                        .equatable()
                }
                if model.attentionProjects.count > 5 {
                    Text("+\(model.attentionProjects.count - 5) more in the sidebar")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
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
                    .fixedSize(horizontal: false, vertical: true)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(Space.md)
            .themedSurface(.elevated, fallback: Color.secondary.opacity(0.08),
                           in: RoundedRectangle(cornerRadius: Radius.md))
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(label): \(n)")
        .accessibilityHint(n > 0 ? "Tap to view" : "")
    }
}

// One value row; it observes no preferences and starts no fetch or poll.
struct ReviewQueueSummary: View, Equatable {
    let count: Int?
    let onOpen: () -> Void

    static func == (lhs: Self, rhs: Self) -> Bool { lhs.count == rhs.count }

    static func valueLabel(_ count: Int?) -> String { count.map(String.init) ?? "—" }
    static func accessibleValue(_ count: Int?) -> String {
        "Review queue excluding pull requests: " + (count.map(String.init) ?? "count unavailable")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack(spacing: Space.md) {
                VStack(alignment: .leading, spacing: Space.xs) {
                    Text("Review queue").font(.caption).foregroundStyle(.secondary)
                    Text(Self.valueLabel(count)).font(.title2.weight(.semibold))
                        .accessibilityLabel(Self.accessibleValue(count))
                }
                Spacer(minLength: Space.sm)
                Button("Open inbox", action: onOpen)
                    .help("Open the full review inbox, which also checks pull requests and may have a different total")
            }
            Text("Pull requests are counted in the inbox.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(Space.md)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.08),
                       in: RoundedRectangle(cornerRadius: Radius.md))
    }
}

// One attention row in the hero: avatar + name + the Go-computed suggested
// action, with Open as the primary one-tap dispatch and Dismiss/Snooze as
// the quiet outs. Equatable on value data; closures excluded (the
// ChatMessageRow pattern).
struct AttentionHeroRow: View, Equatable {
    let name: String
    let reason: String
    var emoji: String? = nil
    var imagePath: String? = nil
    var colorHex: String? = nil
    var monogram: String? = nil
    let onOpen: () -> Void
    let onDismiss: () -> Void
    let onSnooze: () -> Void

    static func == (l: Self, r: Self) -> Bool {
        l.name == r.name && l.reason == r.reason && l.emoji == r.emoji
            && l.imagePath == r.imagePath && l.colorHex == r.colorHex
            && l.monogram == r.monogram
    }

    var body: some View {
        let _ = RenderWatch.tick("AttentionHeroRow")
        HStack(spacing: Space.sm) {
            ProjectAvatar(emoji: emoji, imagePath: imagePath,
                          colorHex: colorHex, monogram: monogram, size: 22)
                .equatable()
            VStack(alignment: .leading, spacing: 1) {
                Text(name).font(.callout.weight(.semibold))
                Text(reason).font(.caption).foregroundStyle(.secondary)
                    .lineLimit(2)
            }
            Spacer()
            Button("Snooze 24h") { onSnooze() }.controlSize(.small)
            Button("Dismiss") { onDismiss() }.controlSize(.small)
            Button("Open") { onOpen() }
                .buttonStyle(.borderedProminent).controlSize(.small)
        }
        .padding(Space.sm)
        .background(StatusPalette.warn.opacity(0.07),
                    in: RoundedRectangle(cornerRadius: Radius.md))
        .overlay(RoundedRectangle(cornerRadius: Radius.md)
            .strokeBorder(StatusPalette.warn.opacity(0.25), lineWidth: 1))
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(name), needs attention")
        .accessibilityHint(reason)
    }
}
