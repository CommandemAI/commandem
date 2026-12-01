import SwiftUI

// OverviewView is the all-projects Home: one page that answers "what needs me,
// what is working, what is my headroom" before it offers to start anything.
// Shown when no project is selected or via the Home toolbar button.
//
// ALL-PROJECTS HOME REDESIGN, phase 1 (Mission m-3e8cf49c, owner-approved
// 2026-11-04; committee synthesis in the orchestration evidence). Trigger: the
// page opened on counts and a dispatch form with "what needs me" below them.
// Order now: one-line header, Needs you (ranked, capped), Working now, one
// vitals line, Start work (collapsed), conditional chips, then collapsed
// Roadmap and Activity. Everything it replaced is an opt-in widget (see
// HomeWidgetRegistry); nothing was deleted.
struct OverviewView: View {
    @Environment(\.renderContext) private var renderContext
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
    // Snapshot/test seams: a fixed Needs you source (no polling) and the
    // collapsed sections forced open. Nil / false in the real app.
    var previewNeedsYou: NeedsYouSource? = nil
    var previewStartWorkOpen = false

    // What the data-owning siblings report upward. Assigned only on change.
    @State private var summary = HomeFeedSummary()
    @State private var tally: NeedsYouTally? = nil
    // Collapse state survives the pane being torn down (SceneStorage, like the
    // inlet's own draft) without subscribing to every defaults write.
    @SceneStorage("commandem.home.startWorkOpen") private var startWorkStored = false
    @SceneStorage("commandem.home.roadmapOpen") private var roadmapOpen = false
    @SceneStorage("commandem.home.activityOpen") private var activityOpen = false

    private var startWorkOpen: Binding<Bool> {
        Binding(get: { previewStartWorkOpen || startWorkStored }, set: { startWorkStored = $0 })
    }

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
            VStack(alignment: .leading, spacing: Space.lg) {
                // ONE line: name, repo span, live agents, quota, connection.
                // The connection text lives in this leaf (it reads the stream's
                // lastUpdated), so the page below does not subscribe to it.
                HomeHeaderLine(model: model, runningRuns: summary.running,
                               workingChatsOverride: previewLiveSessionCount,
                               quota: summary.quota)

                if model.projects.isEmpty {
                    VStack(spacing: Space.md) {
                        Image(systemName: "sparkles")
                            .font(.system(size: 40)).foregroundStyle(.tint)
                            .accessibilityHidden(true)
                        CommandemWordmark(prefix: "Welcome to ").font(.title2.weight(.bold))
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
                    // NEEDS YOU: the one ranked list (approvals, blocked or
                    // failed runs, stalled sessions, review, checks), capped.
                    // When nothing needs you the section says so and names the
                    // next real due date.
                    NeedsYouPanel(model: model, onSelect: onSelect, due: summary.due,
                                  onTally: { t in if t != tally { tally = t } },
                                  preview: previewNeedsYou ?? previewFleetFixture.map {
                                      // A fixture-driven Home never polls: its Needs you
                                      // rows come from the same fixture's inbox / stalled.
                                      .ok(NeedsYouBuilder.fallbackWire(inbox: $0.inbox, stalled: $0.stalled))
                                  })

                    // WORKING NOW, the vitals line, Start work, chips and the
                    // opt-in widgets. This feed owns the polling; it reports
                    // running / quota / due upward through onSummary.
                    HomeFleetFeed(model: model, onSelect: onSelect, fixture: previewFleetFixture,
                                  tally: tally, startWork: AnyView(startWorkSection),
                                  onSummary: { s in if s != summary { summary = s } },
                                  onReviewQueue: onReviewQueue, onUsage: onUsage)

                    // Collapsed by default: neither mounts (so neither fetches)
                    // until opened.
                    HomeCollapsible("Roadmap", summary: "Now, Next and Later across your projects",
                                    systemImage: "map", expanded: $roadmapOpen) {
                        HomeRoadmapSummary(model: model, onBoard: onBoard, showsHeader: false)
                    }
                    HomeCollapsible("Log", summary: "Commits, runs, checks and deploys",
                                    systemImage: "clock.arrow.circlepath", expanded: $activityOpen) {
                        ActivityFeedView(model: model)
                    }
                }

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
                .controlSize(.small)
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
        .environment(\.renderContext, renderContext.inPane("home"))
        // A Broadcast / Run entry point anywhere (palette, toolbar, app menu)
        // targets the inlet, which lives inside the collapsed Start work line:
        // open it so the request is consumed, never dropped.
        .onAppear { if model.pendingInletMode != nil { startWorkStored = true } }
        .onChange(of: model.pendingInletMode) { _, mode in if mode != nil { startWorkStored = true } }
    }

    // START WORK: one collapsed line that expands to the existing dispatch
    // modes (segmented picker kept) and the quota worker.
    private var startWorkSection: some View {
        HomeCollapsible("Start work", summary: "Broadcast a goal, run a command, queue a task, message a project",
                        systemImage: "paperplane", expanded: startWorkOpen) {
            VStack(alignment: .leading, spacing: Space.md) {
                HomeCommandBar(model: model, onSelect: onSelect,
                               previewRolePayload: previewRolePayload, embedded: true)
                HomeSaturatePanel(model: model)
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
}

// One value row; it observes no preferences and starts no fetch or poll.
struct ReviewQueueSummary: View, Equatable {
    let count: Int?
    let onOpen: () -> Void

    static func == (lhs: Self, rhs: Self) -> Bool { lhs.count == rhs.count }

    static func valueLabel(_ count: Int?) -> String { count.map(String.init) ?? "-" }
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
    @Environment(\.renderContext) private var renderContext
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
        let _ = RenderWatch.tick("AttentionHeroRow", context: renderContext)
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
