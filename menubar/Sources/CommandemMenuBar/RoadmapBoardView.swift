import AppKit
import SwiftUI

// RoadmapBoardView is the Plan workspace: a fleet-wide table and kanban of every
// project's missions. Both are live views of the roadmap missions in each
// project's polaris.toml; a drag writes the new status back through the
// comment-preserving `roadmap --set` writer. Single-user PM authoring over the
// roadmap -- see the scope-evolution note in docs/scope-and-positioning.md.
#if DEBUG
/// Test-only bridge into an already mounted preview Board. This does not
/// simulate a row gesture; native footer changes witness installed State.
@MainActor
final class OperationBoardSelectionProbe {
    private var installedSelection: ((Int, Bool) -> Bool)?
    var isInstalled: Bool { installedSelection != nil }

    fileprivate func install(_ selection: @escaping (Int, Bool) -> Bool) {
        installedSelection = selection
    }
    fileprivate func uninstall() { installedSelection = nil }

    /// True means the installed callback accepted a valid current cards index,
    /// not that product admission accepted the requested Mission identity.
    @discardableResult
    func select(rowAt index: Int, selected: Bool) -> Bool {
        installedSelection?(index, selected) ?? false
    }
}
#endif

struct RoadmapBoardView: View {
    @Environment(\.renderContext) private var renderContext
    nonisolated static func partialSourceMessage(_ errors: [String: String]) -> String {
        let details = errors.sorted { $0.key < $1.key }
            .map { "\($0.key): \($0.value)" }.joined(separator: " · ")
        return "Plan is partial: \(details)"
    }

    // The Table tab's Project column width, shared by the header and every
    // row so they can never drift out of alignment. Was a bare 72 (trigger:
    // owner visual review of gallery/shots/23-plan-current.png, 2026-10-21):
    // "commandem" -- this very project's own fixture project name, and a
    // realistic length for a real registered project -- truncated to
    // "command..." on EVERY row, in the real product, not only the fixture
    // (`.fixedSize(horizontal: true)` forces the frame regardless of window
    // width). 92 gives a 9-character name like "commandem" headroom without
    // meaningfully starving the Work/title column in a normal-width window.
    static let planProjectColumnWidth: CGFloat = 92
    let model: CommandemModel
    var dispatchPrivacyMode: PrivacyMode = .standard
    @Environment(\.dismiss) private var dismiss
    // embedded = rendered inside the command center (no Done/dismiss, no fixed
    // min-width, bounded height so it lives in the home scroll). Standalone (the
    // super-pane) keeps the full-window frame + Done button.
    var embedded = false
    // In embedded mode, "Expand" pops the full-window super-pane.
    var onExpand: (() -> Void)? = nil
    // Non-nil when Plan is mounted as a main-window SUPER-PANE (WorkPane.plan,
    // SuperPane.swift): the pane chrome owns the title and the close control,
    // the content takes the pane's full size, and "leave Plan" calls this
    // instead of the sheet-only `dismiss`. A host reference, not a closure: see WorkPaneHost.
    var paneHost: WorkPaneHost? = nil
    /// Harness-only deterministic fixture (LiveSnapshot's Plan census): when
    /// set, a pane mounted by the window uses the preview path (no CLI, no poll).
    @MainActor static var harnessCards: [CommandemRoadmapBoard.Mission]?
    /// Harness-only: the Plan mode the harness pane opens in (the soak's
    /// COMMANDEM_SOAK_PLAN_MODE). nil keeps the preview default.
    @MainActor static var harnessPlanMode: String?
    private var inPane: Bool { paneHost != nil }
    private func closeBoard() { if let paneHost { paneHost.close() } else { dismiss() } }
    // Injected fixture cards for the snapshot harness (skips the async load).
    var previewCards: [CommandemRoadmapBoard.Mission]? = nil
    var previewCampaigns: [CommandemRoadmapBoard.Campaign]? = nil
    /// Snapshot seam: a fixed "now" so deadline states render deterministically.
    var previewNow: Date? = nil
    var previewSearchText: String? = nil
    /// Snapshot fixture: start with no Mission selected (details panel closed).
    var previewNoSelection = false
    var previewSourceErrors: [String: String]? = nil
    var previewPlanMode: String? = nil
    var coordinationProject: String? = nil
    var coordinationCache: WorkbenchLaneCache? = nil
    var previewCapacity: [CommandemRoadmapBoard.CapacityRow]? = nil
    var previewActiveNow: [ActiveNowItem]? = nil
    /// Fixture last-run times keyed by Mission ref (the Needs-a-decision order).
    var previewMissionLastRun: [String: String]? = nil
    var previewResourceCapacity: [CommandemRoadmapBoard.ResourceCapacityRow]? = nil
    var previewScenario: PlanScenarioDocument? = nil
    var previewLocalCommentCounts: [String: Int]? = nil
    // Fixture checklists keyed by Card.id, for the same harness.
    var previewTasks: [String: [RoadmapTask]]? = nil
    var previewGateEntries: [String: CommandemGate.Entry]? = nil
    /// Project scope (Project > Missions, Mission m-8ec6871c): the SAME Missions
    /// document and details panel, limited to one project's Missions. The fleet
    /// chrome (scope rail, Active now, capacity, scenario, queue, Operation footer,
    /// the view toggle) is not shown; the host owns the title and list/board toggle.
    var projectScope: String? = nil
    /// The owning project loader's failure, not a fleet aggregate string.
    var projectReadError: String? = nil
    /// Project-only sections of the details panel (checklist, history, campaign,
    /// trust, design), supplied by the host so the existing implementations are
    /// mounted once for the selected Mission instead of being copied here.
    var projectExtras: ((CommandemRoadmapBoard.Mission) -> AnyView)? = nil
    /// The host bumps this when it changed the roadmap, so the list refreshes now.
    var reloadToken = 0
    /// Selection the host wants (a campaign link, a jump); applied when it changes.
    var externalSelectID: String? = nil
    /// Called when this view's refresh saw the project's Missions change (so the host
    /// can refresh its tiles and Next card), and when the owner selects a line.
    var onProjectChanged: (() -> Void)? = nil
    var onProjectSelect: ((String?) -> Void)? = nil
#if DEBUG
    var previewOperationSelectionProbe: OperationBoardSelectionProbe? = nil
    /// Hermetic seam (roadmap comment sheet tests): the same fake local-read
    /// dependencies RoadmapView's own sheet accepts, honoured only in preview.
    var localCommentThreadFixture: LocalCommentThreadFixtureDependencies? = nil
    /// Actual raw reader state, fixture-only; no fake warning labels.
    var previewRoadmapSourceErrors: [String: String]? = nil
    var previewMissionsFrames: (([String: MissionsPaneFrameObservation]) -> Void)? = nil
#endif
    // Per-view test-only input; nil keeps the existing production .task path.
    var refreshFixture: CommandemRoadmapBoard.RefreshFixture? = nil

    @State private var cards: [CommandemRoadmapBoard.Mission] = []
    @State private var canonicalCards: [CommandemRoadmapBoard.Mission] = []
    @State private var campaigns: [CommandemRoadmapBoard.Campaign] = []
    // Per-card checklists keyed by Card.id. The board JSON carries only
    // done/total counts, so refresh() enriches from the single-project JSON.
    @State private var tasks: [String: [RoadmapTask]] = [:]
    @State private var loading = true
    @State private var refreshGeneration = PlanRefreshGeneration()
    @State private var planContextState = PlanEnrichmentState.pending
    @State private var commentCountStates: [String: PlanEnrichmentState] = [:]
    @State private var knownCommentTargets: [String: Set<String>] = [:]
    @State private var taskDetailsPending = false
    @State private var taskDetailsUnavailable = false
    @State private var working = false
    /// The last board read came from a non-zero exit (a partial roadmap).
    @State private var boardPartial = false
    /// How many Table rows the document draws (Show more adds a page).
    @State private var tableLimit = PlanTableDoc.rowCap
    @State private var rowActions = PlanRowActions()
    /// The inspector's PlanPlanningEditor has typed-but-unsubmitted fields.
    @State private var editorDirty = false
    /// The pane generation this view mounted under (WorkPaneHost.generation).
    @State private var hostGeneration = 0
    @AppStorage("commandem.plan.view") private var modeRaw = PlanViewMode.missions.rawValue
    // Missions list: Done stays out of the calm list until asked for. A display
    // preference like modeRaw, written only on an explicit click.
    @AppStorage("commandem.plan.showDone") private var planShowDone = false
    // The project tab keeps its own Show Done choice: the fleet Plan's Done filter
    // and one project's tab are different questions.
    @AppStorage("commandem.projectMissions.showDone") private var projectShowDone = false
    private var showDone: Bool {
        get { projectScope == nil ? planShowDone : projectShowDone }
        nonmutating set { if projectScope == nil { planShowDone = newValue } else { projectShowDone = newValue } }
    }
    @State private var projectSort: RoadmapSortMode = .workflow
    @State private var lastProjectCards: [CommandemRoadmapBoard.Mission]?
    @State private var noteExpanded: Set<String> = []
    private var inProject: Bool { projectScope != nil }
    @State private var launchTarget: CommandemRoadmapBoard.Mission?
    @State private var pendingDelete: CommandemRoadmapBoard.Mission?
    @State private var pendingTracker: CommandemRoadmapBoard.Mission?
    @State private var renameDraft: String?
    @State private var renameFor: String?
    @AppStorage("commandem.plan.scope") private var scopeKey = "active"
    // Theater filter (owner decision 5, docs/design-operation-runner.md;
    // shipped `op plan --theater`, commit 020821481): an ADDITIONAL, narrower
    // dimension orthogonal to scopeKey's status/project selection, not folded
    // into it -- a theater spans projects, so forcing it through the same
    // mutually-exclusive scopeKey would make "Active" and "a theater" an
    // either/or choice, which is not what the task asked for. Empty = "All
    // theaters" (no narrowing). Written only when a rail button is tapped,
    // never per keystroke.
    @AppStorage("commandem.plan.theater") private var theaterFilter = ""
    // Groups Table rows under a theater header instead of one flat list (no
    // theater = "No theater"). A display mode, like modeRaw; written only on
    // tap.
    @AppStorage("commandem.plan.groupByTheater") private var groupByTheater = false
    // Sort menu (docs/design-roadmap-pin-sort.md). A single global key: the
    // Plan board has no one project to scope it to (unlike the per-project
    // Roadmap pane's RoadmapSortPrefs).
    @AppStorage("commandem.planSort") private var planSortRaw = RoadmapSortMode.workflow.rawValue
    private var planSort: RoadmapSortMode {
        inProject ? projectSort : (RoadmapSortMode(rawValue: planSortRaw) ?? .workflow)
    }
    @State private var selectedCardID: String?
    // Operation selection is independent of the single Mission inspector.
    // These retained identities never fall back to a mutable row index.
    @State private var operationSelection: Set<OperationPlanSelection.Item> = []
    @State private var operationCatalogIssue: String?
    @StateObject private var operationPlan = CommandemOperationPlan()
    @State private var showOperationPlan = false
    @State private var committedRefs: Set<String> = []
    @State private var planMutator: PlanMutator?
    @State private var needsYouCount = 0
    @State private var sourceErrors: [String: String] = [:]
    @State private var roadmapSourceErrors: [String: String] = [:]
    @State private var capacityRows: [CommandemRoadmapBoard.CapacityRow] = []
    // Active now + last-run times from `plan --json` (the refresh Plan already
    // performs). Assigned only on change; the Activity sort reads them.
    @State private var activeNow: [ActiveNowItem] = []
    @State private var missionLastRun: [String: String] = [:]
    // Plan dashboard strip (PlanDashboard). Derived on card, Active now or
    // last-run change only, never in body; assigned only when it changed.
    @State private var dashboard = PlanDashboard.Summary.empty
    // A tile or stage click narrows the Missions document. Transient.
    @State private var dashFilter: PlanDashboard.Filter?
    // One preference for the strip's disclosure, fleet and project alike.
    // Written only on an explicit click.
    @AppStorage("commandem.plan.dashboard.collapsed") private var dashboardCollapsed = false
    @State private var resourceCapacityRows: [CommandemRoadmapBoard.ResourceCapacityRow] = []
    @State private var loadError: String?
    @State private var actionOutcome: PlanActionOutcome?
    @State private var searchText = ""
    @State private var searchSelection = 0
    @State private var scenario = PlanScenarioDocument()
    @State private var scenarioEnabled = false
    @State private var showScenarioReview = false
    @State private var scenarioBusy = false
    @State private var scenarioStoreError: String?
    @State private var localCommentTarget: LocalCommentTarget?
    @State private var localCommentCounts: [String: LocalCommentCountIndex] = [:]
    private typealias Mode = PlanViewMode
    // Pending bulk-queue selection: non-nil drives the confirm dialog. Each card
    // becomes a plan-only `commandem enqueue <project> "<mission title>"`.
    @State private var pendingQueue: QueueScope?
    private struct QueueScope: Identifiable {
        let id = UUID(); let label: String; let cards: [CommandemRoadmapBoard.Mission]
        let privacyMode: PrivacyMode
    }

    // Columns are CACHED, recomputed only when cards change (refresh already
    // change-detects the cards assign): as a per-call function this ran a
    // filter + sort once per column per body eval (perf-audit finding).
    @State private var columnCache: [String: [CommandemRoadmapBoard.Mission]] = [:]
    /// The Timeline snapshot, recomputed with the columns (on card, scope or
    /// mode change), so the Timeline body never parses dates per frame.
    @State private var timelineCache = PlanDeadline.Timeline()
    // True once any card carries a derived `step`. False when the board was
    // built from the `plan --json` fallback (which has no step on any
    // Mission) or by an older CLI: the Step sort is then disabled with a
    // reason rather than silently degrading to input order. Set only in
    // recomputeColumns (on card change), only when it changes.
    @State private var stepsAvailable = true
    private func column(_ status: String) -> [CommandemRoadmapBoard.Mission] {
        columnCache[status] ?? []
    }
    private func recomputeColumns() {
        HarnessPhase.time("recomputeColumns") { recomputeColumnsUntimed() }
    }
    private func recomputeColumnsUntimed() {
        var next: [String: [CommandemRoadmapBoard.Mission]] = [:]
        for status in CommandemRoadmapBoard.columns {
            next[status] = CommandemRoadmapBoard.cards(scopedCards, in: status, matching: searchText)
        }
        if columnCache != next { columnCache = next }
        if modeRaw == Mode.timeline.rawValue {
            // Done Missions stay in: when work landed and was checked is the
            // point of this view. Scope and theater narrowing still apply.
            let timeline = PlanDeadline.timeline(cards: scopedCards(includingDone: true), campaigns: campaigns,
                                                 now: previewNow ?? Date())
            if timelineCache != timeline { timelineCache = timeline }
        }
        let steps = PlanBoardSteps.available(in: cards)
        if stepsAvailable != steps { stepsAvailable = steps }
    }

    private var dashboardScope: PlanDashboard.Scope { projectScope.map { .project($0) } ?? .fleet }

    private func recomputeDashboard() {
        let next = HarnessPhase.time("recomputeDashboard") { PlanDashboard.derive(cards: cards, activeNow: activeNow,
                                        missionLastRun: missionLastRun, scope: dashboardScope,
                                        now: previewNow ?? Date()) }
        if next != dashboard { dashboard = next }
    }

    /// The Missions document's rows while a dashboard filter is on: the whole
    /// scope the tiles count (not the scope rail), Done included, narrowed to
    /// the clicked bucket. In project scope the typed query still applies.
    private func dashboardFilteredCards(_ filter: PlanDashboard.Filter) -> [CommandemRoadmapBoard.Mission] {
        var base = PlanDashboard.scoped(cards, scope: dashboardScope).filter { PlanDashboard.matches(filter, $0, now: previewNow ?? Date()) }
        if let project = projectScope {
            base = PlanMissionsDoc.projectScoped(base, project: project, showDone: true, query: searchText)
        }
        return base
    }

    @ViewBuilder private var dashboardStrip: some View {
        let _ = HarnessPhase.count("getter.dashboardStrip")
        PlanDashboardStrip(
            summary: dashboard, filter: dashFilter, collapsed: dashboardCollapsed, working: working,
            onToggleCollapsed: { dashboardCollapsed.toggle() },
            onFilter: { next in
                dashFilter = next
                reconcileMissionSelection()
            },
            onOpen: { id in if let c = cards.first(where: { $0.id == id }) { selectedCardID = id; open(c) } },
            onChat: { id in if let c = cards.first(where: { $0.id == id }) { workInChat(c) } },
            onMarkDone: { id in Task { await move(id, to: "done") } })
    }

    @ViewBuilder private var coordinationStrip: some View {
        // Workbench and squadron activity can exist before any roadmap items.
        if !inProject && !dashboardCollapsed {
            let fleetScope = scopeKey.hasPrefix("project:") ? String(scopeKey.dropFirst("project:".count)) : nil
            CoordinationTile(project: fleetScope ?? coordinationProject,
                             commandemPath: model.commandemPath,
                             workbenches: previewCards == nil ? coordinationCache : nil)
        }
    }

    private var scopedCards: [CommandemRoadmapBoard.Mission] { scopedCards(includingDone: false) }

    /// `includingDone` is the Missions list's "Show Done" only: it widens the
    /// default Active scope by the Done Missions and changes nothing else, so
    /// Table, Kanban, Timeline and Dependencies keep their exact scope.
    private func scopedCards(includingDone: Bool) -> [CommandemRoadmapBoard.Mission] {
        HarnessPhase.time("scopedCards") { scopedCardsUntimed(includingDone: includingDone) }
    }
    private func scopedCardsUntimed(includingDone: Bool) -> [CommandemRoadmapBoard.Mission] {
        var scoped: [CommandemRoadmapBoard.Mission]
        if let project = projectScope {
            // Project tab: this project's Missions, the caller's sort, the typed
            // query as a filter. Done follows Show Done (or a query).
            scoped = PlanMissionsDoc.projectScoped(cards, project: project, showDone: includingDone,
                                                   query: searchText)
            guard planSort != .workflow else { return scoped }
            return RoadmapSortMenu.sorted(scoped, keys: { Self.cardSortKey($0) }, mode: planSort)
        }
        switch scopeKey {
        case "active":
            scoped = cards.filter {
                $0.status == "now" || $0.status == "next" || (includingDone && $0.status == "done")
            }
        case "week":
            scoped = planContextState == .available
                ? cards.filter { committedRefs.contains("\($0.project)#\($0.index)") } : cards
        case "now", "next", "later", "done": scoped = cards.filter { $0.status == scopeKey }
        case "gated": scoped = cards.filter { ($0.gateReadiness ?? "missing") != "missing" }
        default:
            if scopeKey.hasPrefix("project:") {
                scoped = cards.filter { $0.project == String(scopeKey.dropFirst("project:".count)) }
            } else {
                scoped = cards
            }
        }
        // Theater is an ADDITIONAL narrowing on top of the scopeKey filter
        // above, not an alternative to it -- "Active missions in theater X"
        // is a real combination the scope rail's single-select scopeKey
        // cannot express on its own.
        if !theaterFilter.isEmpty {
            scoped = scoped.filter { CommandemRoadmapBoard.sameTheater($0.theater, theaterFilter) }
        }
        // Sort menu (docs/design-roadmap-pin-sort.md): pinned-first, then
        // planSort. `.workflow` reproduces the scope filter's own order
        // (today's behavior) exactly.
        guard planSort != .workflow else { return scoped }
        let ranks = planSort == .activity ? ActiveNow.ranks(activeNow) : [:]
        let lastRun = planSort == .activity ? missionLastRun : [:]
        return RoadmapSortMenu.sorted(scoped, keys: {
            Self.cardSortKey($0, activityRanks: ranks, lastRun: lastRun)
        }, mode: planSort)
    }

    /// One Mission card's RoadmapSortMenu.SortKey. `stepIndex` is the
    /// derived `step.step_index` that `roadmap --board --json` attaches; nil
    /// (no `step` on the card) sorts LAST in Step mode, never as step 0.
    static func cardSortKey(_ c: CommandemRoadmapBoard.Mission) -> RoadmapSortMenu.SortKey {
        cardSortKey(c, activityRanks: [:], lastRun: [:])
    }

    static func cardSortKey(_ c: CommandemRoadmapBoard.Mission,
                            activityRanks: [String: Int],
                            lastRun: [String: String]) -> RoadmapSortMenu.SortKey {
        RoadmapSortMenu.SortKey(pinned: c.pinned ?? false, priority: c.priority, due: c.due,
                                 stepIndex: c.step?.step_index, updatedAt: c.lastCommentAt,
                                 activityRank: activityRanks[c.ref], lastRunAt: lastRun[c.ref])
    }

    /// Active now's one action per row, over existing routes only: Approve
    /// opens the approvals inbox, Debrief the run's Debrief, Watch the Agents
    /// pane. Nothing here starts, approves or dispatches work by itself.
    private func openActive(_ item: ActiveNowItem) {
        switch item.action {
        case "approve": model.pendingWindowCommand = "approvals"
        case "debrief": model.openDebrief(runID: item.runID)
        default: model.queueWindowCommand(WorkPane.agents.command, because: "plan-board")
        }
    }

    private var selectedCard: CommandemRoadmapBoard.Mission? {
        guard let selectedCardID else { return nil }
        return cards.first { $0.id == selectedCardID }
    }
    private func commentTarget(_ card: CommandemRoadmapBoard.Mission) -> LocalCommentTarget? {
        .mission(card)
    }
    private func commentCount(_ card: CommandemRoadmapBoard.Mission) -> Int? {
        checkedCommentCount(project: card.project, target: commentTarget(card))
    }
    private func commentTarget(_ hit: CommandemRoadmapBoard.SearchHit) -> LocalCommentTarget? {
        .searchHit(hit)
    }
    private func commentCount(_ hit: CommandemRoadmapBoard.SearchHit) -> Int? {
        checkedCommentCount(project: hit.project, target: commentTarget(hit))
    }
    private func checkedCommentCount(project: String, target: LocalCommentTarget?) -> Int? {
        guard let target, let index = localCommentCounts[project] else { return nil }
        if knownCommentTargets[project]?.contains(target.countKey) == true {
            return index[target] // checked zero is bound to a target present at that check
        }
        guard commentCountStates[project] == nil else { return nil }
        return index.counts[target.countKey] // explicit preview/manual value only
    }
    private var searchHits: [CommandemRoadmapBoard.SearchHit] {
        CommandemRoadmapBoard.search(cards: cards, campaigns: campaigns, query: searchText)
    }

    // MARK: Toolbar pieces (extracted so a pane can lay them out in one or two rows)
    private var planSearchField: some View {
            HStack(spacing: Space.xs) {
                Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                TextField("Find mission or campaign", text: $searchText)
                    .textFieldStyle(.plain)
                    .accessibilityIdentifier("plan.header.search")
                    .onSubmit {
                        guard !inProject else { return }
                        let visible = Array(searchHits.prefix(8))
                        if visible.indices.contains(searchSelection) {
                            open(visible[searchSelection])
                        }
                    }
                if !searchText.isEmpty {
                    Button { searchText = "" } label: {
                        Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
                    }
                    .buttonStyle(.plain)
                    .help("Clear roadmap search")
                }
            }
            .padding(.horizontal, Space.sm)
            // Narrowed 180/160 -> 130/120 (coordinator review, 2026-10-22):
            // this toolbar was ALREADY packing title + search + two icon
            // menus + a 4-way segmented mode picker + refresh + Done into
            // one row with near-zero slack at a realistic narrow window
            // width -- DIRECTLY measured: even an ICON-ONLY Sort trigger
            // (the first fix tried) still wrapped "Plan" to two lines and
            // truncated "Done" to "D...", and removing the new control
            // entirely was the only thing that restored both at an
            // otherwise-unchanged width. The segmented picker's four
            // labels and the title's own font are the wrong things to
            // shrink (they carry real meaning); the search field was the
            // one oversized, purely-cosmetic fixed width with slack to
            // give back. Still a real usable search box at this width.
            .frame(width: embedded ? 120 : 130, height: 26)
            .background(RoundedRectangle(cornerRadius: Radius.sm)
                .fill(Color.secondary.opacity(0.10)))
    }
    private var demoPlan: Bool { SeededDemoWorkspace.active }
    private var presentedSourceErrors: [String: String] {
        PlanDemoPresentation.sourceErrors(sourceErrors, demo: demoPlan)
    }
    private var showStepColumn: Bool { !demoPlan }

    private var planSortMenu: some View {
        Group {
            if let project = projectScope {
                // Same menu and per-project preference the old tab used.
                RoadmapSortMenuView(mode: Binding(
                    get: { projectSort },
                    set: { projectSort = $0; RoadmapSortPrefs.set(project, $0) }),
                    showsManual: false, activityUnavailable: true)
            } else {
                RoadmapSortMenuView(mode: Binding(
                    get: { planSort },
                    set: { planSortRaw = $0.rawValue }), iconOnly: true,
                    stepUnavailable: !stepsAvailable || !showStepColumn)
            }
        }
    }
    /// Project tab search field. It lives in the counts row now (13 section 2: one
    /// control row), beside the sort menu; the host header carries Reload.
    private var projectSearchField: some View {
        HStack(spacing: Space.xs) {
            Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
            TextField("Find mission", text: $searchText).textFieldStyle(.plain)
                .accessibilityIdentifier("plan.project.search")
            if !searchText.isEmpty {
                Button { searchText = "" } label: { Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary) }
                    .buttonStyle(.plain).help("Clear search")
            }
        }
        .padding(.horizontal, Space.sm)
        .frame(maxWidth: 200, minHeight: 24)
        .background(RoundedRectangle(cornerRadius: Radius.sm).fill(Color.secondary.opacity(0.10)))
    }
    private var planModePicker: some View {
            Picker("", selection: $modeRaw) {
                ForEach(Mode.allCases, id: \.self) { Text($0.label).tag($0.rawValue) }
            }
            .pickerStyle(.segmented).labelsHidden().fixedSize()
    }
    private var planRefreshButton: some View {
            Button { Task { await refresh() } } label: { Image(systemName: "arrow.clockwise") }
                .help("Refresh")
    }

    /// Sheet / embedded: the original single row. Pane: the mode picker leads
    /// (it is the primary control), everything fits one row when it can, and
    /// otherwise falls back to two rows (smallest wins: ViewThatFits), so
    /// nothing runs off the right edge at the main window's 900pt minimum.
    @ViewBuilder private var planHeader: some View {
        let _ = HarnessPhase.count("getter.planHeader")
        if inPane {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: Space.sm) {
                    if working { ProgressView().controlSize(.small) }
                    planModePicker
                    planSearchField
                    scenarioMenu
                    queueMenu
                    planSortMenu
                    Spacer(minLength: 0)
                    planRefreshButton
                }
                VStack(alignment: .leading, spacing: Space.xs) {
                    HStack(spacing: Space.sm) {
                        if working { ProgressView().controlSize(.small) }
                        planModePicker
                        Spacer(minLength: 0)
                        planRefreshButton
                    }
                    HStack(spacing: Space.sm) {
                        planSearchField
                        scenarioMenu
                        queueMenu
                        planSortMenu
                        Spacer(minLength: 0)
                    }
                }
            }
        } else {
            // The title never wraps (fixed size, one line). When the controls do
            // not fit beside it, they drop to their own row(s): smallest wins.
            ViewThatFits(in: .horizontal) {
                HStack(spacing: Space.sm) {
                    planTitleBlock
                    Spacer()
                    planSearchField
                    scenarioMenu
                    queueMenu
                    planSortMenu
                    planModePicker
                    planRefreshButton
                    planTrailingButtons
                }
                VStack(alignment: .leading, spacing: Space.xs) {
                    HStack(spacing: Space.sm) {
                        planTitleBlock
                        Spacer(minLength: 0)
                        planRefreshButton
                        planTrailingButtons
                    }
                    HStack(spacing: Space.sm) {
                        planSearchField
                        scenarioMenu
                        queueMenu
                        planSortMenu
                        Spacer(minLength: 0)
                        planModePicker
                    }
                }
                VStack(alignment: .leading, spacing: Space.xs) {
                    HStack(spacing: Space.sm) {
                        planTitleBlock
                        Spacer(minLength: 0)
                        planRefreshButton
                        planTrailingButtons
                    }
                    planModePicker
                    HStack(spacing: Space.sm) {
                        planSearchField
                        scenarioMenu
                        queueMenu
                        planSortMenu
                        Spacer(minLength: 0)
                    }
                }
            }
        }
    }

    /// The heading and the working spinner. Fixed size: the title is never
    /// squeezed into a column of one letter per line.
    private var planTitleBlock: some View {
        HStack(spacing: Space.sm) {
            if !inPane {
                Image(systemName: "rectangle.3.group")
                Text("Plan").font(embedded ? .headline : .title2).bold()
                    .lineLimit(1).fixedSize(horizontal: true, vertical: false)
                    .accessibilityIdentifier("plan.header.title")
            }
            if working { ProgressView().controlSize(.small) }
        }
        .fixedSize()
    }

    @ViewBuilder private var planTrailingButtons: some View {
        if embedded {
            if let onExpand {
                Button { onExpand() } label: { Image(systemName: "arrow.up.left.and.arrow.down.right") }
                    .help("Open the full Plan workspace")
            }
        } else if !inPane {
            Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
                .accessibilityIdentifier("operation.board.close")
        }
    }

    var body: some View {
        let _ = RenderWatch.tick("RoadmapBoardView", context: renderContext)
        let _ = RenderWatch.tick("RoadmapBoard", context: renderContext)
        let _ = HarnessPhase.count("body.RoadmapBoardView")
        let _ = installRowActions()
        let _ = PlanMountProbe.fireArmedBlock() // harness plant (nil-checked, one-shot)
        VStack(alignment: .leading, spacing: Space.md) {
            if !inProject { planHeader.harnessPhase("planHeader.ViewThatFits") }

            if !inProject, !searchText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                searchResults
            }

            planStatusLine
            if !inProject, LiveSnapshotOperationCatalog.witnessEnabled() {
                // A live-snapshot witness only. It is not product copy: the
                // product's empty state is the "No roadmap items yet" panel.
                Text(operationCatalogState.label)
                    .font(.caption).foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                    .overlay {
                        NativeAccessibleText(identifier: "operation.catalog-state",
                                             label: operationCatalogState.label, value: operationCatalogState.value)
                    }
            }
            if !inProject, planContextState == .available && !activeNow.isEmpty {
                ActiveNowSection(items: activeNow, onAction: openActive)
            }
            if !inProject, !demoPlan, planContextState == .available && (!capacityRows.isEmpty || !resourceCapacityRows.isEmpty) { capacityStrip }

            coordinationStrip

            if loading {
                Spacer(); ProgressView("Loading roadmap…").frame(maxWidth: .infinity); Spacer()
            } else if inProject {
                projectBody
            } else if cards.isEmpty && campaigns.isEmpty {
                ContentUnavailableCompat(
                    title: "No roadmap items yet",
                    systemImage: "map",
                    description: "Add missions or campaigns from a project's Roadmap tab.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                planBody
            }
            if !inProject, !loading && !cards.isEmpty { operationFooter }
            sourceIssueFooter
        }
        .padding(inProject ? 0 : (embedded ? 0 : (inPane ? Space.md : 18)))
        .frame(minWidth: embedded || inPane || inProject ? nil : 980, idealWidth: embedded || inPane || inProject ? nil : 1160,
               minHeight: inPane || inProject ? nil : (embedded ? 340 : 560), idealHeight: inPane || inProject ? nil : (embedded ? 440 : 620),
               maxHeight: inPane || inProject ? .infinity : (embedded ? 520 : nil))
        .confirmationDialog(pendingQueue.map { "Queue \($0.cards.count) mission\($0.cards.count == 1 ? "" : "s") as agent tasks?" } ?? "",
                            isPresented: Binding(get: { pendingQueue != nil },
                                                 set: { if !$0 { pendingQueue = nil } }),
                            titleVisibility: .visible) {
            if let scope = pendingQueue {
                Button("Queue \(scope.label)") {
                    let cs = scope.cards
                    let privacyMode = scope.privacyMode
                    pendingQueue = nil
                    Task { await queue(cs, privacyMode: privacyMode) }
                }
                Button("Cancel", role: .cancel) { pendingQueue = nil }
            }
        } message: {
            Text("Each mission becomes a plan-only queued run (kind=enqueue, --mode plan). Nothing executes until you start the runner.")
        }
        .sheet(isPresented: $showOperationPlan, onDismiss: { operationPlan.invalidate() }) {
            OperationPlanSheet(controller: operationPlan) {
                operationPlan.invalidate()
                showOperationPlan = false
            }
        }
        .sheet(isPresented: $showScenarioReview) {
            PlanScenarioReviewSheet(
                document: scenario, missions: canonicalCards, working: scenarioBusy,
                onApply: { Task { await applyScenario() } },
                onUndo: { Task { await undoScenario() } },
                onDiscard: { discardScenario() })
        }
        .sheet(item: $launchTarget) { card in
            MissionLaunchHost(project: card.project, missionID: card.missionID,
                              commandemPath: model.commandemPath, missionTitle: card.title,
                              onClose: { launchTarget = nil })
        }
        .confirmationDialog(pendingDelete.map { "Delete \($0.title)?" } ?? "",
                            isPresented: Binding(get: { pendingDelete != nil },
                                                 set: { if !$0 { pendingDelete = nil } }),
                            titleVisibility: .visible) {
            if let card = pendingDelete {
                Button("Delete Mission", role: .destructive) {
                    pendingDelete = nil
                    Task { await delete(card) }
                }
                Button("Cancel", role: .cancel) { pendingDelete = nil }
            }
        } message: {
            Text("This removes the Mission from its project's roadmap. It cannot be undone from here.")
        }
        .confirmationDialog(pendingTracker.map { "Create a tracker issue for \($0.title)?" } ?? "",
                            isPresented: Binding(get: { pendingTracker != nil },
                                                 set: { if !$0 { pendingTracker = nil } }),
                            titleVisibility: .visible) {
            if let card = pendingTracker {
                Button("Create issue") {
                    pendingTracker = nil
                    Task { await promote(card) }
                }
                Button("Cancel", role: .cancel) { pendingTracker = nil }
            }
        } message: {
            Text("This creates a GitHub issue from the Mission and links it. Nothing runs.")
        }
        .sheet(item: $localCommentTarget) { target in
            commentSheet(target)
        }
        .onChange(of: searchText) { _ in
            searchSelection = 0
            recomputeColumns()
            if inProject { reconcileMissionSelection() }
        }
        .onChange(of: cards) { next in
            recomputeDashboard()
            let retained = OperationPlanSelection.reconcile(operationSelection, against: next)
            if retained != operationSelection {
                operationSelection = retained
                operationPlan.invalidate()
            }
            updateOperationCatalogIssue()
            reconcileMissionSelection()
        }
        .onChange(of: loading) { _ in reconcileMissionSelection() }
        .onChange(of: showDone) { _ in reconcileMissionSelection() }
        .onChange(of: model.commandemPath) { _ in operationPlan.invalidate() }
        .onDisappear {
            paneHost?.reset(generation: hostGeneration)
            // rowActions -> closure -> this view value -> rowActions is a retain
            // cycle: break it when the pane unmounts (a new mount owns a new object).
            rowActions.detach()
            operationPlan.invalidate()
#if DEBUG
            previewOperationSelectionProbe?.uninstall()
#endif
        }
        .onChange(of: scopeKey) { _ in
            operationPlan.invalidate()
            if let selectedCardID, !scopedCards.contains(where: { $0.id == selectedCardID }) {
                self.selectedCardID = nil
            }
            recomputeColumns()
            reconcileMissionSelection()
        }
        .onChange(of: planSortRaw) { _ in recomputeColumns() }
        .onChange(of: projectSort) { _ in reconcileMissionSelection() }
        .onChange(of: selectedCardID) { id in if inProject { onProjectSelect?(id) } }
        .onChange(of: externalSelectID) { id in
            guard inProject, let id, id != selectedCardID, cards.contains(where: { $0.id == id }) else { return }
            if !missionsRows().contains(where: { $0.id == id }) { showDone = true }
            selectedCardID = id
        }
        .onChange(of: reloadToken) { _ in
            guard inProject, previewCards == nil, refreshFixture == nil else { return }
            Task { await refresh() }
        }
        .onChange(of: modeRaw) { _ in
            recomputeColumns()
            reconcileMissionSelection()
            if refreshFixture == nil && modeRaw == Mode.board.rawValue { Task { await refresh() } }
        }
        .background(RoadmapSearchKeyHandler(
            onUp: {
                searchSelection = RoadmapSearchSelection.moving(
                    searchSelection, by: -1, count: min(8, searchHits.count))
            },
            onDown: {
                searchSelection = RoadmapSearchSelection.moving(
                    searchSelection, by: 1, count: min(8, searchHits.count))
            },
            onEscape: {
                if !searchText.isEmpty { searchText = "" }
            }))
        .task {
            // In a pane, Esc first clears the search box (chrome binds Esc once).
            if let paneHost {
                hostGeneration = paneHost.claimMount()
                paneHost.escapeConsumer = {
                    if searchText.isEmpty { return false }
                    searchText = ""
                    return true
                }
                // Closing Plan from the x, Esc or a project selection asks first
                // when a selection or an unsubmitted planning edit would be lost.
                paneHost.hasUnsavedWork = {
                    let summary = PlanUnsavedWork.summary(
                        selectedMissions: operationSelection.count, unsubmittedPlanning: editorDirty)
                    if let summary { paneHost.unsavedWorkSummary = summary }
                    return summary != nil
                }
            }
            if let project = projectScope { projectSort = RoadmapSortPrefs.get(project) }
            if let previewCards {
                cards = previewCards
                canonicalCards = previewCards
                campaigns = previewCampaigns ?? []
                searchText = previewSearchText ?? ""
                if !inProject {
                    // The project tab must never rewrite the fleet Plan's saved view or scope.
                    modeRaw = previewPlanMode ?? Mode.missions.rawValue
                    scopeKey = "all"
                } else {
                    projectSort = RoadmapSortPrefs.get(projectScope ?? "")
                }
                selectedCardID = inProject ? externalSelectID
                    : (previewSearchText == nil && !previewNoSelection ? previewCards.first?.id : nil)
                recomputeColumns()
                tasks = previewTasks ?? [:]
                sourceErrors = previewSourceErrors ?? [:]
#if DEBUG
                roadmapSourceErrors = previewRoadmapSourceErrors ?? [:]
#endif
                planContextState = .available
                capacityRows = previewCapacity ?? []
                activeNow = previewActiveNow ?? []
                resourceCapacityRows = previewResourceCapacity ?? []
                scenario = previewScenario ?? PlanScenarioDocument()
                if let previewLocalCommentCounts {
                    var grouped: [String: LocalCommentCountIndex] = [:]
                    for (key, count) in previewLocalCommentCounts {
                        let parts = key.split(separator: ":", maxSplits: 2).map(String.init)
                        guard parts.count == 3 else { continue }
                        var index = grouped[parts[1]] ?? LocalCommentCountIndex()
                        index.counts["\(parts[0]):\(parts[2])"] = count
                        grouped[parts[1]] = index
                    }
                    localCommentCounts = grouped
                }
                scenarioEnabled = previewScenario?.changes.isEmpty == false
                if scenarioEnabled { cards = scenario.projecting(previewCards) }
                missionLastRun = previewMissionLastRun ?? [:]
                recomputeDashboard()
                loading = false
#if DEBUG
                previewOperationSelectionProbe?.install { index, selected in
                    guard cards.indices.contains(index) else { return false }
                    setOperationSelection(cards[index], selected: selected)
                    return true
                }
#endif
                return
            }
            if let refreshFixture {
                modeRaw = refreshFixture.initialMode
                scopeKey = refreshFixture.initialScope
                await refreshFixture.run { await refresh() }
                return // fixture owns finite refresh tasks; no scenario disk read or poll
            }
            do {
                scenario = try PlanScenarioStore.load()
            } catch {
                scenarioStoreError = error.localizedDescription
                actionOutcome = PlanActionOutcome(
                    succeeded: false,
                    message: "The local scenario draft is unreadable and was not replaced: \(error.localizedDescription)")
            }
            await refresh()
            // Poll in 5 s slices so a backgrounded app backs off to 2 minutes
            // (PlanPollPolicy) and an app brought forward refreshes within 5 s.
            var lastPoll = ProcessInfo.processInfo.systemUptime
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 5_000_000_000)
                if Task.isCancelled { break }
                let due = PlanPollPolicy.interval(appActive: PlanPollPolicy.appIsActive())
                if ProcessInfo.processInfo.systemUptime - lastPoll >= due, !working {
                    await refresh()
                    lastPoll = ProcessInfo.processInfo.systemUptime
                }
            }
        }
    }

    @ViewBuilder private var scenarioMenu: some View {
        Menu {
            if let scenarioStoreError {
                Text("Draft unreadable: \(scenarioStoreError)")
                Button("Reset local draft", role: .destructive) { discardScenario() }
                Divider()
            }
            Button(scenarioEnabled ? "Hide draft overlay" : "Show draft overlay") {
                setScenarioEnabled(!scenarioEnabled)
            }
            .disabled(scenarioStoreError != nil)
            Button("Review and apply… (\(scenario.changes.count))") { showScenarioReview = true }
                .disabled(scenario.changes.isEmpty || scenarioStoreError != nil)
            Button("Undo last apply…") { showScenarioReview = true }
                .disabled(scenario.undo.isEmpty || scenarioStoreError != nil)
            Divider()
            Button("Discard draft", role: .destructive) { discardScenario() }
                .disabled(scenario.changes.isEmpty)
        } label: {
            Image(systemName: scenarioEnabled ? "square.3.layers.3d.top.filled" : "square.3.layers.3d")
        }
        .menuStyle(.borderlessButton)
        .fixedSize()
        .help("Scenario draft: stage, review, apply, or undo planning changes")
    }

    @ViewBuilder private var planStatusLine: some View {
        if scenarioEnabled {
            let scenarioReviews = scenario.reviews(against: canonicalCards)
            let blocked = scenarioReviews.filter {
                $0.state == .conflict || $0.state == .missing
            }.count
            let color = blocked > 0 ? StatusPalette.warn : StatusPalette.info
            HStack(spacing: Space.xs) {
                Image(systemName: "square.3.layers.3d.top.filled")
                Text("Scenario overlay · \(scenario.changes.count) staged")
                if blocked > 0 {
                    Text("· \(blocked) conflicted or missing").fontWeight(.semibold)
                }
                Spacer()
                Button("Review") { showScenarioReview = true }
                    .buttonStyle(.borderless)
                    .disabled(scenario.changes.isEmpty)
                Button("Hide") { setScenarioEnabled(false) }
                    .buttonStyle(.borderless)
            }
            .font(.caption).foregroundStyle(color)
            .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
            .background(color.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.sm))
        }
        if let outcome = actionOutcome {
            statusBanner(
                icon: outcome.succeeded ? "checkmark.circle.fill" : "xmark.octagon.fill",
                message: outcome.message,
                color: outcome.succeeded ? StatusPalette.good : StatusPalette.bad,
                dismiss: { actionOutcome = nil })
        }
        if !loading && planContextState == .pending {
            statusBanner(icon: "arrow.triangle.2.circlepath",
                         message: scopeKey == "week"
                            ? "Plan context is updating; showing roadmap items without the Week filter."
                            : "Plan context is updating. Roadmap items are available.",
                         color: StatusPalette.info, dismiss: nil)
        }
        if demoPlan {
            statusBanner(icon: "info.circle", message: PlanDemoPresentation.notice,
                         color: StatusPalette.info, dismiss: nil)
        }
        // A pending comment count shows nothing (13 section 2); only a failed
        // refresh earns a line, below.
        if !demoPlan && commentCountStates.values.contains(.unavailable) {
            statusBanner(icon: "text.bubble", message: "Some comment counts could not refresh; retained counts are from the last successful check.",
                         color: StatusPalette.warn, dismiss: nil)
        }
        if taskDetailsPending || taskDetailsUnavailable {
            statusBanner(icon: "checklist", message: taskDetailsPending
                            ? "Checklist details are updating." : "Some checklist details could not refresh; retained details are from the last successful check.",
                         color: taskDetailsPending ? StatusPalette.info : StatusPalette.warn, dismiss: nil)
        }
        if let loadError {
            statusBanner(icon: "arrow.triangle.2.circlepath.circle.fill",
                         message: loadError, color: StatusPalette.warn,
                         dismiss: { self.loadError = nil })
        } else if planContextState == .unavailable {
            statusBanner(icon: "exclamationmark.triangle",
                         message: scopeKey == "week"
                            ? "Plan context is unavailable. The Week filter is not applied."
                            : "Plan context is unavailable; attention and capacity are not checked.",
                         color: StatusPalette.warn, dismiss: nil)
        }
    }

    /// Source problems as ONE quiet footer line, never a top banner (13 section 3).
    @ViewBuilder private var sourceIssueFooter: some View {
        if let project = projectScope {
            let root = model.projects.first { $0.name == project }?.workingDir
            if let issue = Self.projectSourceIssue(project: project, root: root,
                readError: projectReadError, roadmapErrors: roadmapSourceErrors,
                planErrors: presentedSourceErrors, partialRead: boardPartial) {
                observedMissionsLeaf("source:project", text: issue.text, content:
                HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                    Label(issue.text, systemImage: "exclamationmark.triangle")
                        .font(.caption2).foregroundStyle(.secondary).lineLimit(2)
                    Spacer(minLength: 0)
                    if issue.offersManifestAction {
                    Button("Open manifest") {
                        guard let path = issue.manifestPath else { return }
                        FileLinkOpen.open(absPath: path, project: project, model: model)
                    }
                    .buttonStyle(.borderless).font(.caption2).fixedSize()
                    .disabled(issue.manifestPath == nil)
                    .help(issue.manifestPath == nil
                        ? "The registered project folder is unavailable." : "Open this project's commandem.toml")
                    }
                }
                .padding(.horizontal, Space.sm)
                .accessibilityIdentifier("plan.projectSourceIssue"))
            }
        } else {
        let lines = planContextState == .available || boardPartial
            ? PlanSourceIssues.lines(planContextState == .available ? presentedSourceErrors : [:],
                                     project: projectScope, partialRead: boardPartial)
            : []
        if !lines.isEmpty {
            VStack(alignment: .leading, spacing: 2) {
                ForEach(lines, id: \.self) { line in
                    observedMissionsLeaf("source:" + line, text: line,
                        content: Label(line, systemImage: "exclamationmark.triangle")
                            .font(.caption2).foregroundStyle(.secondary).lineLimit(2))
                }
            }
            .padding(.horizontal, Space.sm)
            .accessibilityIdentifier("plan.sourceIssues")
        }
        if let note = FleetRoadmapRead.partialMessage(roadmapSourceErrors) {
            observedMissionsLeaf("source:partial", text: note,
                content: statusBanner(icon: "exclamationmark.triangle.fill", message: note,
                    color: StatusPalette.warn, dismiss: nil))
        }
        }
    }

    /// Typed own-manifest failures, registry failures and unattributed partial
    /// reads stay honest. Plan collector failures name their kinds, not a
    /// guessed project extracted from prose. Fleet-only manifest failures stay out.
    struct ProjectSourceIssue: Equatable {
        let text: String
        let manifestPath: String?
        let offersManifestAction: Bool
    }
    static func projectSourceIssue(project: String, root: String?, readError: String?,
                                   roadmapErrors: [String: String], planErrors: [String: String],
                                   partialRead: Bool) -> ProjectSourceIssue? {
        func capped(_ text: String) -> String {
            text.count > 260 ? String(text.prefix(260)) + "\u{2026}" : text
        }
        var lines: [String] = []
        if let error = readError, !error.isEmpty { lines.append(project + ": " + capped(error)) }
        let ownManifestError = roadmapErrors[project].flatMap { $0.isEmpty ? nil : $0 }
        if let error = ownManifestError, error != readError { lines.append(project + ": " + capped(error)) }
        if let error = roadmapErrors["registry"], !error.isEmpty {
            lines.append("Project registry: " + capped(error))
        }
        let hasTypedAttribution = roadmapErrors.values.contains { !$0.isEmpty }
        let roadmapSummaryFailed = planErrors["roadmaps"].map { !PlanSourceIssues.isByDesign($0) } ?? false
        if partialRead && !hasTypedAttribution && !roadmapSummaryFailed {
            lines.append("Some roadmap sources could not be read; source attribution is unavailable.")
        }
        let contextKinds = planErrors.filter { !PlanSourceIssues.isByDesign($0.value) }.keys.sorted()
        if !contextKinds.isEmpty {
            lines.append("Some project context could not be read (" + contextKinds.joined(separator: ", ") + ").")
        }
        guard !lines.isEmpty else { return nil }
        let path = ownManifestError == nil ? nil : root.flatMap { value -> String? in
            guard !value.isEmpty else { return nil }
            return ((value as NSString).expandingTildeInPath as NSString).appendingPathComponent("commandem.toml")
        }
        return ProjectSourceIssue(text: lines.joined(separator: "\n"), manifestPath: path,
                                  offersManifestAction: ownManifestError != nil)
    }

    private var capacityStrip: some View {
        let ordered = capacityRows.sorted {
            let left = $0.usedPct ?? -1
            let right = $1.usedPct ?? -1
            if left != right { return left > right }
            if $0.provider != $1.provider { return $0.provider < $1.provider }
            return ($0.account ?? "") < ($1.account ?? "")
        }
        return VStack(alignment: .leading, spacing: 4) {
            if !resourceCapacityRows.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: Space.sm) {
                        Label("Resources", systemImage: "cpu")
                            .font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                        ForEach(resourceCapacityRows.prefix(6)) { row in
                            HStack(spacing: 5) {
                                Circle().fill(resourceCapacityColor(row.state)).frame(width: 6, height: 6)
                                Text(row.name).fontWeight(.medium)
                                Text("· \(row.detail)").foregroundStyle(.secondary)
                                if let used = row.used, let total = row.total {
                                    Text("\(used)/\(total)").monospacedDigit()
                                } else if let used = row.usedPct {
                                    Text("\(Int(used.rounded()))% pressure").monospacedDigit()
                                }
                            }
                            .font(.caption2)
                            .padding(.horizontal, Space.sm).padding(.vertical, 5)
                            .background(resourceCapacityColor(row.state).opacity(0.08), in: Capsule())
                            .overlay(Capsule().strokeBorder(resourceCapacityColor(row.state).opacity(0.18)))
                            .help(row.source)
                        }
                    }
                    .padding(.horizontal, 2)
                }
            }
            if !ordered.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: Space.sm) {
                        Label("Accounts", systemImage: "gauge.with.dots.needle.67percent")
                            .font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                        ForEach(ordered.prefix(8)) { row in
                            HStack(spacing: 5) {
                                Circle().fill(capacityColor(row.usedPct)).frame(width: 6, height: 6)
                                Text(row.provider.capitalized).fontWeight(.medium)
                                if let account = row.account, !account.isEmpty {
                                    Text(account).foregroundStyle(.secondary)
                                }
                                Text("· \(row.window)").foregroundStyle(.secondary)
                                if let used = row.usedPct {
                                    Text("\(Int(used.rounded()))% used").monospacedDigit()
                                } else if let amount = row.amountUSD {
                                    Text(amount, format: .currency(code: "USD")).monospacedDigit()
                                } else {
                                    Text("unknown").foregroundStyle(StatusPalette.warn)
                                }
                            }
                            .font(.caption2)
                            .padding(.horizontal, Space.sm).padding(.vertical, 5)
                            .background(capacityColor(row.usedPct).opacity(0.08), in: Capsule())
                            .overlay(Capsule().strokeBorder(capacityColor(row.usedPct).opacity(0.18)))
                            .help(capacityHelp(row))
                        }
                    }
                    .padding(.horizontal, 2)
                }
            }
        }
    }

    private func resourceCapacityColor(_ state: String) -> Color {
        switch state {
        case "offline": return StatusPalette.bad
        case "busy", "unknown": return StatusPalette.warn
        default: return StatusPalette.good
        }
    }

    private func capacityColor(_ used: Double?) -> Color {
        guard let used else { return StatusPalette.warn }
        if used >= 90 { return StatusPalette.bad }
        if used >= 70 { return StatusPalette.warn }
        return StatusPalette.good
    }

    private func capacityHelp(_ row: CommandemRoadmapBoard.CapacityRow) -> String {
        var parts = [row.source]
        if let freshness = row.freshness { parts.append("observed \(freshness)s ago") }
        if let reset = row.resetsAt, !reset.isEmpty { parts.append("resets \(reset)") }
        return parts.filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private func statusBanner(icon: String, message: String, color: Color,
                              dismiss: (() -> Void)?) -> some View {
        HStack(spacing: Space.xs) {
            Image(systemName: icon)
            Text(message).lineLimit(2)
            Spacer()
            if let dismiss {
                Button(action: dismiss) { Image(systemName: "xmark") }
                    .buttonStyle(.plain).help("Dismiss status")
            }
        }
        .font(.caption).foregroundStyle(color)
        .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
        .background(color.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.sm))
    }

    @ViewBuilder private var searchResults: some View {
        let visible = Array(searchHits.prefix(8))
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack {
                Text("Jump to").font(.caption).fontWeight(.semibold)
                Spacer()
                if !searchHits.isEmpty {
                    Text(searchHits.count > 8
                         ? "Showing 8 of \(searchHits.count)"
                         : "\(searchHits.count) result\(searchHits.count == 1 ? "" : "s")")
                        .font(.caption2).foregroundStyle(.secondary)
                    Text("↑↓ select · ↩ open · esc clear")
                        .font(.caption2).foregroundStyle(.tertiary)
                }
            }
            if visible.isEmpty {
                Text("No mission or campaign matches “\(searchText)”.")
                    .font(.caption).foregroundStyle(.secondary)
                    .padding(.vertical, Space.xs)
            } else {
                ScrollViewReader { proxy in
                    ScrollView {
                        // bounded-scroller: at most eight compact search results
                        VStack(alignment: .leading, spacing: 1) {
                            ForEach(Array(visible.enumerated()), id: \.element.id) { idx, hit in
                                HStack(spacing: Space.xs) {
                                    Button { open(hit) } label: {
                                        HStack(spacing: Space.sm) {
                                            Image(systemName: hit.kind == .mission ? "checklist" : "flag.checkered")
                                                .foregroundStyle(statusColor(hit.status))
                                                .frame(width: 15)
                                            Text(hit.project).font(.caption).foregroundStyle(.secondary)
                                                .frame(width: 130, alignment: .leading)
                                                .lineLimit(1)
                                            Text(hit.address).font(.caption.monospacedDigit())
                                                .foregroundStyle(.tertiary)
                                                .frame(width: 36, alignment: .leading)
                                            Text(hit.title).font(.callout).lineLimit(1)
                                            Spacer()
                                            Image(systemName: "arrow.right").font(.caption2)
                                                .foregroundStyle(.tertiary)
                                        }
                                        .contentShape(Rectangle())
                                        .padding(.horizontal, Space.sm)
                                        .padding(.vertical, 5)
                                        .background(idx == searchSelection
                                            ? Color.accentColor.opacity(0.14) : Color.clear)
                                        .cornerRadius(Radius.sm)
                                    }
                                    .buttonStyle(.plain)
                                    .onHover { inside in if inside { searchSelection = idx } }
                                    .accessibilityLabel("Open \(hit.project) \(hit.address), \(hit.title)")
                                    .id(hit.id)
                                    if commentTarget(hit) != nil {
                                        PlanCommentCountButton(count: commentCount(hit), targetLabel: hit.title) {
                                            localCommentTarget = commentTarget(hit)
                                        }
                                        .padding(.trailing, Space.xs)
                                    }
                                }
                            }
                        }
                    }
                    .onChange(of: searchSelection) { idx in
                        if visible.indices.contains(idx) {
                            withAnimation(Motion.animation(.default)) {
                                proxy.scrollTo(visible[idx].id)
                            }
                        }
                    }
                }
                .frame(maxHeight: 156)
            }
        }
        .padding(Space.sm)
        .background(RoundedRectangle(cornerRadius: Radius.md)
            .fill(Surface.elevated.color ?? Color.secondary.opacity(0.08)))
        .overlay(RoundedRectangle(cornerRadius: Radius.md)
            .strokeBorder(Color.secondary.opacity(0.16)))
    }

    private func open(_ hit: CommandemRoadmapBoard.SearchHit) {
        let state = ChatRegistry.shared.viewState(for: hit.project)
        state.tab = .roadmap
        state.roadmapFocus = hit.roadmapRef
        model.navigate(to: hit.project,
                       reason: "opened \(hit.kind.rawValue) \(hit.address) from roadmap search")
        searchText = ""
        if !embedded { closeBoard() }
    }

    /// Scope rail + the active mode + the inspector. In a pane the main window
    /// can be as narrow as ~650pt beside the sidebar, less than the rail (168)
    /// + inspector (278) + five board columns need, so the row scrolls
    /// horizontally from `planPaneMinContentWidth` down instead of clipping.
    static let planPaneMinContentWidth: CGFloat = 940
    /// The least height the Plan body keeps in a pane; below it the pane scrolls as a whole.
    static let planPaneMinContentHeight: CGFloat = 200
    @ViewBuilder private var planBody: some View {
        let _ = HarnessPhase.count("getter.planBody")
        if inPane {
            // A horizontal ScrollView proposes no height to its content, so the body took its IDEAL
            // height (about 760pt in the 1024x680 Harbor window), the pane overflowed, and the centered
            // overflow pushed the header and the Resources/Accounts strip up under the toolbar (VM AX
            // measurement, 2026-12-06). The GeometryReader fills the space the pane has left and hands
            // the row exactly that height, so only the width scrolls.
            GeometryReader { geo in
                ScrollView(.horizontal) {
                    planRow.frame(width: max(geo.size.width, Self.planPaneMinContentWidth),
                                  height: geo.size.height)
                }
            }
            .frame(minHeight: Self.planPaneMinContentHeight)
        } else {
            planRow
        }
    }

    private var planRow: some View { HarnessPhase.time("getter.planRow") { planRowUntimed } }
    private var planRowUntimed: some View {
        HStack(spacing: 0) {
            scopeRail
            Divider()
            Group {
                switch modeRaw {
                case Mode.table.rawValue: tableView
                case Mode.board.rawValue: boardView
                case Mode.timeline.rawValue: timelineView
                case Mode.dependencies.rawValue: dependenciesView
                default: missionsView
                }
            }
            if !embedded, let card = selectedCard {
                Divider()
                inspector(card)
            }
        }
    }

    // MARK: Project scope layout

    /// The Missions document beside the details panel. A narrow tab stacks them
    /// (list on top, panel below) so neither is squeezed to an unreadable width.
    // Keep a useful title lane, not merely enough total width for two panels.
    // At 700 pt the existing inspector stacks below; at 860/1100 it fits beside.
    private static let projectSideBySideMinWidth: CGFloat = 760
    @ViewBuilder private var projectBody: some View {
        dashboardStrip
        GeometryReader { geo in
            if geo.size.width >= Self.projectSideBySideMinWidth {
                HStack(spacing: 0) {
                    missionsView
                    if let card = selectedCard { Divider(); inspector(card) }
                }
            } else {
                VStack(spacing: 0) {
                    missionsContent(compact: true)
                        .frame(maxHeight: selectedCard == nil ? .infinity : max(140, geo.size.height * 0.42))
                    if let card = selectedCard { Divider(); inspector(card, fullWidth: true) }
                }
            }
        }
    }

    // MARK: Missions list (default view)

    private var showsDoneInList: Bool {
        inProject ? (showDone || !searchText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                  : (showDone || scopeKey == "done")
    }

    private func missionsRows() -> [CommandemRoadmapBoard.Mission] {
        if let dashFilter { return PlanMissionsDoc.visible(dashboardFilteredCards(dashFilter), showDone: true) }
        return PlanMissionsDoc.visible(scopedCards(includingDone: true), showDone: showsDoneInList)
    }

    private func moveMissionSelection(_ delta: Int) {
        let ids = missionsRows().map(\.id)
        if let next = PlanMissionNavigation.moved(from: selectedCardID, by: delta, in: ids),
           next != selectedCardID { selectedCardID = next }
    }

    /// Keeps the details panel populated: a still-visible selection stays, else
    /// the first line. Search results own the pane while a query is typed.
    private func reconcileMissionSelection() {
#if DEBUG
        // Closed-detail snapshots keep the requested fixture state. Live reconciliation is unchanged.
        if previewCards != nil && previewNoSelection { return }
#endif
        guard inProject || PlanViewMode.resolve(modeRaw) == .missions, !loading,
              inProject || searchText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        let next = PlanMissionNavigation.reconciled(selectedCardID, in: missionsRows().map(\.id))
        if next != selectedCardID { selectedCardID = next }
    }

    @ViewBuilder private func commentSheet(_ target: LocalCommentTarget) -> some View {
        let record: (Int) -> Void = { count in
            var index = localCommentCounts[target.project] ?? LocalCommentCountIndex()
            index.counts[target.countKey] = count
            localCommentCounts[target.project] = index
            knownCommentTargets[target.project, default: []].insert(target.countKey)
        }
#if DEBUG
        if previewCards != nil, let localCommentThreadFixture {
            LocalCommentThreadSheet(target: target, commandemPath: model.commandemPath,
                                    fixture: localCommentThreadFixture, onCountChange: record)
        } else {
            LocalCommentThreadSheet(target: target, commandemPath: model.commandemPath, onCountChange: record)
        }
#else
        LocalCommentThreadSheet(target: target, commandemPath: model.commandemPath, onCountChange: record)
#endif
    }

    private func missionsMenuItems(_ id: String) -> [(title: String, action: () -> Void)] {
        guard let card = cards.first(where: { $0.id == id }) else { return [] }
        var items: [(title: String, action: () -> Void)] = [
            ("Work in Chat", { workInChat(card) }),
            ("Launch\u{2026}", { launch(card) }),
            (ConversationLanguage.comments, { if let t = commentTarget(card) { localCommentTarget = t } }),
            ((card.pinned ?? false) ? "Unpin" : "Pin", { Task { await togglePin(card) } }),
        ]
        items.append(("Open Mission", { open(card) }))
        return items
    }

    @ViewBuilder private func observedMissionsLeaf<V: View>(_ key: String, text: String, content: V) -> some View {
#if DEBUG
        if previewCards != nil, inProject, let sink = previewMissionsFrames {
            content.receivingMissionsFrame(key: key, text: text, sink: sink)
        } else { content }
#else
        content
#endif
    }

    private func missionsCountStat(_ stat: PlanCountsRow.Stat) -> some View {
        let tint: Color? = stat.tone == .bad ? StatusPalette.bad : (stat.tone == .warn ? StatusPalette.warn : nil)
        return HStack(alignment: .firstTextBaseline, spacing: 5) {
            observedMissionsLeaf("count:" + stat.label, text: "\(stat.count)",
                content: Text("\(stat.count)").font(.title3.weight(.semibold)).monospacedDigit()
                    .foregroundStyle(tint ?? .primary))
            observedMissionsLeaf("label:" + stat.label, text: stat.label,
                content: Text(stat.label).font(.callout).foregroundStyle(tint ?? .secondary))
        }
        .help(stat.help ?? "")
    }

    /// The ONE control row: counts (Now, Next, Later, Done; At risk only above
    /// zero), then search and sort in project scope, then Show Done.
    private func missionsCountsRow(counts: [String: Int]) -> some View {
        let stats = PlanCountsRow.stats(counts: counts, atRisk: inProject ? dashboard.deadlines.atRisk : 0,
                                        wipSoftLimit: RoadmapPulse.wipSoftLimit)
        func row(search: Bool) -> some View {
            HStack(spacing: Space.md) {
                ForEach(stats, id: \.label) { missionsCountStat($0) }
                Spacer(minLength: Space.sm)
                if working { ProgressView().controlSize(.small) }
                if inProject {
                    if search { projectSearchField }
                    planSortMenu
                }
                Button(showsDoneInList ? "Hide Done" : "Show Done") { showDone.toggle() }
                    .buttonStyle(.borderless)
                    .disabled(!inProject && scopeKey == "done")
                    .help(!inProject && scopeKey == "done" ? "The Done scope already shows Done Missions"
                          : "Done Missions stay out of the list until asked for")
                    .accessibilityIdentifier("plan.missions.showDone")
            }
        }
        return Group {
            if inProject {
                HStack(spacing: Space.sm) {
                    ScrollView(.horizontal, showsIndicators: true) {
                        HStack(spacing: Space.md) {
                            ForEach(stats, id: \.label) { stat in
                                missionsCountStat(stat).lineLimit(1)
                                    .fixedSize(horizontal: true, vertical: true)
                            }
                        }
                        .fixedSize(horizontal: true, vertical: false)
                    }
                    // Retain the existing one-row chrome height while counts scroll.
                    .frame(height: 30)
                    projectSearchField
                    if working { ProgressView().controlSize(.small) }
                    planSortMenu
                    Button(showsDoneInList ? "Hide Done" : "Show Done") { showDone.toggle() }
                        .buttonStyle(.borderless).fixedSize()
                        .help("Done Missions stay out of the list until asked for")
                        .accessibilityIdentifier("plan.missions.showDone")
                }
            } else {
                ViewThatFits(in: .horizontal) {
                    row(search: true)
                    row(search: false)
                }
            }
        }
        .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
        .background(RoundedRectangle(cornerRadius: Radius.sm).fill(Color.secondary.opacity(0.07)))
    }

    private func missionsStyle(_ rows: [CommandemRoadmapBoard.Mission], compact: Bool = false) -> PlanMissionsDoc.Style {
        var style = PlanMissionsDoc.Style(showProject: !inProject, compactEmptyColumns: compact)
        style.blocked = PlanMissionsDoc.blockedCounts(rows: rows, all: cards)
        style.agent = PlanMissionsDoc.agentWords(
            rows: rows, statesByRef: Dictionary(grouping: activeNow, by: \.id).mapValues { $0.map(\.state) })
        return style
    }

    private var missionsView: some View { missionsContent(compact: false) }

    @ViewBuilder private func missionsContent(compact: Bool) -> some View {
        let all = dashFilter.map(dashboardFilteredCards) ?? scopedCards(includingDone: true)
        let counts = PlanMissionsDoc.counts(all)
        let rows = PlanMissionsDoc.visible(all, showDone: dashFilter != nil || showsDoneInList)
        let style = missionsStyle(rows, compact: compact)
        let built = PlanMissionsMemo.built(
            key: PlanMissionsDoc.key(rows, selectedID: selectedCardID, showDone: showsDoneInList,
                                     counts: counts, style: style)) {
            PlanMissionsDoc.build(rows, selectedID: selectedCardID, counts: counts, style: style)
        }
        VStack(alignment: .leading, spacing: Space.sm) {
            // Fleet: the strip sits above the counts row in the Missions
            // mode. Project scope mounts it once above both of its layouts
            // (projectBody), so it is not repeated here.
            if !inProject { dashboardStrip }
            missionsCountsRow(counts: counts)
            if rows.isEmpty {
                ContentUnavailableCompat(
                    title: "No Missions here",
                    systemImage: "map",
                    description: "Nothing matches this scope. Pick another scope, or Show Done.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                PlanMissionsDocView(
                    built: built, selectedID: selectedCardID,
                    onSelect: { selectedCardID = $0 },
                    onOpen: { id in if let c = cards.first(where: { $0.id == id }) { open(c) } },
                    onMove: { moveMissionSelection($0) },
                    menuItems: { missionsMenuItems($0) })
                    .accessibilityIdentifier("plan.missions.list")
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }

    private var boardView: some View {
        HStack(alignment: .top, spacing: Space.md) {
            ForEach(CommandemRoadmapBoard.columns, id: \.self) { status in
                BoardColumn(status: status, cards: column(status), tasks: tasks, working: working,
                            commentCount: commentCount,
                            onComment: { card in localCommentTarget = commentTarget(card) },
                            onDrop: { id in Task { await move(id, to: status) } },
                            onPromote: { card in Task { await promote(card) } },
                            onToggleTask: { card, t in Task { await toggleTask(card, t) } },
                            onTogglePin: { card in Task { await togglePin(card) } },
                            operationSelected: { card in isOperationSelected(card) },
                            onOperationSelection: setOperationSelection)
            }
        }
    }

    /// The Table as ONE document (PlanTableDoc; the affordance ledger is there and
    /// in the roadmap Mission note). `tableLimit` is the "Show more" step.
    private var tableView: some View {
        GeometryReader { geo in HarnessPhase.time("tableContent.build") { tableContent(width: geo.size.width) } }
            .harnessPhase("tableContent.layout")
    }

    private func tableContent(width: CGFloat) -> some View {
        let groups: [PlanTableDoc.Group] = groupByTheater
            ? theaterGroupedCards.map { PlanTableDoc.Group(label: $0.label, cards: $0.cards) }
            : [PlanTableDoc.Group(label: nil, cards: scopedCards)]
        var counts: [String: Int] = [:]
        for g in groups { for c in g.cards { if let n = commentCount(c) { counts[c.id] = n } } }
        var inputs = PlanTableDoc.Inputs(groups: groups, selectedID: selectedCardID,
                                         operationSelected: Set(scopedCards.filter { isOperationSelected($0) }.map(\.id)),
                                         commentCounts: counts, showProject: !inProject,
                                         showSteps: showStepColumn)
        inputs.limit = tableLimit
        // Quantized so a drag does not rebuild the document on every point.
        inputs.width = (width / 8).rounded(.down) * 8
        let built = PlanTableMemo.built(key: HarnessPhase.time("PlanTableDoc.key") { PlanTableDoc.key(inputs) }) {
            HarnessPhase.time("PlanTableDoc.build(miss)") { PlanTableDoc.build(inputs) }
        }
        let total = groups.reduce(0) { $0 + $1.cards.count }
        return VStack(alignment: .leading, spacing: 0) {
            PlanMissionsDocView(
                built: built, selectedID: selectedCardID,
                onSelect: { selectedCardID = $0 },
                onOpen: { id in if let c = cards.first(where: { $0.id == id }) { open(c) } },
                onMove: { delta in
                    if let next = PlanMissionNavigation.moved(from: selectedCardID, by: delta, in: built.ids),
                       next != selectedCardID { selectedCardID = next }
                },
                menuItems: { tableMenuItems($0) },
                onToggle: { id in
                    guard let c = cards.first(where: { $0.id == id }),
                          OperationPlanSelection.item(for: c) != nil else { return }
                    setOperationSelection(c, selected: !isOperationSelected(c))
                })
                .accessibilityIdentifier("plan.table.list")
            if total > built.ids.count {
                Button("Show more (\(total - built.ids.count) more Missions)") {
                    tableLimit += PlanTableDoc.rowCap
                }
                .buttonStyle(.borderless).font(.caption)
                .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
                .accessibilityIdentifier("plan.table.showMore")
            }
        }
    }

    private func tableMenuItems(_ id: String) -> [(title: String, action: () -> Void)] {
        guard let card = cards.first(where: { $0.id == id }) else { return [] }
        var items: [(title: String, action: () -> Void)] = [
            ((card.pinned ?? false) ? "Unpin" : "Pin", { Task { await togglePin(card) } }),
            (ConversationLanguage.comments, { if let t = commentTarget(card) { localCommentTarget = t } }),
            ("Open Mission", { open(card) }),
        ]
        if OperationPlanSelection.item(for: card) != nil {
            let on = isOperationSelected(card)
            items.append((on ? "Remove from Operation preview" : "Add to Operation preview",
                          { setOperationSelection(card, selected: !on) }))
        }
        return items
    }

    /// Refreshes the row actions with this evaluation's closures. The object is
    /// the same instance every time (so rows compare equal) and is not
    /// observed, so assigning here publishes nothing.
    private func installRowActions() {
        rowActions.select = { id in selectedCardID = id }
        rowActions.comment = { card in localCommentTarget = commentTarget(card) }
        rowActions.togglePin = { card in Task { await togglePin(card) } }
        rowActions.setOperationSelection = { card, on in setOperationSelection(card, selected: on) }
    }

    // Grouping/ordering itself lives in CommandemRoadmapBoard.groupedByTheater
    // (pure, unit-tested); this just applies it to the view's own
    // scope-filtered cards.
    private var theaterGroupedCards: [CommandemRoadmapBoard.TheaterGroup] {
        CommandemRoadmapBoard.groupedByTheater(scopedCards)
    }

    private func theaterGroupHeader(_ label: String, count: Int) -> some View {
        HStack(spacing: 6) {
            Image(systemName: "theatermasks").foregroundStyle(.secondary)
            Text(label).font(.caption).fontWeight(.semibold)
            Text("(\(count))").font(.caption2.monospacedDigit()).foregroundStyle(.secondary)
            Spacer()
        }
        .padding(.horizontal, Space.sm).padding(.vertical, 5)
        .background(Color.secondary.opacity(0.07))
    }

    private func isOperationSelected(_ card: CommandemRoadmapBoard.Mission) -> Bool {
        guard let item = OperationPlanSelection.item(for: card) else { return false }
        return operationSelection.contains(item)
    }

    private func setOperationSelection(_ card: CommandemRoadmapBoard.Mission, selected: Bool) {
        guard let item = OperationPlanSelection.item(for: card) else { return }
        if selected { operationSelection.insert(item) } else { operationSelection.remove(item) }
        updateOperationCatalogIssue()
        operationPlan.invalidate()
    }

    private func updateOperationCatalogIssue() {
        let issue = OperationPlanSelection.admissionIssue(operationSelection, against: cards)
        if issue != operationCatalogIssue { operationCatalogIssue = issue }
    }

    private var operationCatalogState: LiveSnapshotOperationCatalog {
        if loading { return .loading }
        if cards.isEmpty, loadError != nil { return .failed }
        return .ready(scopedCards.compactMap { OperationPlanSelection.item(for: $0) }.count)
    }

    private var operationSelectionIssue: String? {
        guard !operationSelection.isEmpty else { return "Select at least one Mission first." }
        if let operationCatalogIssue { return operationCatalogIssue }
        guard (try? OperationPlanSelection.sorted(operationSelection)) != nil else {
            return "The selected Mission identities are ambiguous or stale. Clear the selection and refresh Plan."
        }
        guard model.commandemPath != nil else {
            return "Commandem is unavailable. Resolve the CLI path before previewing."
        }
        return nil
    }

    private var operationFooter: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: "checklist").foregroundStyle(.secondary)
            VStack(alignment: .leading, spacing: Space.xs) {
                Text(operationSelection.isEmpty
                     ? "0 Missions selected. Select in Table or Kanban, or tick a Mission in its details, to preview an Operation."
                     : "\(operationSelection.count) Mission\(operationSelection.count == 1 ? "" : "s") selected")
                    .font(.caption).foregroundStyle(.secondary)
                    .accessibilityIdentifier("operation.selection-summary")
                    .lineLimit(2)
                if let operationCatalogIssue {
                    Text(operationCatalogIssue).font(.caption).foregroundStyle(.secondary)
                        .lineLimit(2).help(operationCatalogIssue)
                        .accessibilityIdentifier("operation.selection-issue")
                }
            }
            Spacer(minLength: Space.sm)
            Button("Clear selection") {
                operationSelection.removeAll()
                operationCatalogIssue = nil
                operationPlan.invalidate()
            }
            .accessibilityIdentifier("operation.clear-selection")
            .disabled(operationSelection.isEmpty)
            Button("Operation preview") {
                if let issue = OperationPlanSelection.admissionIssue(operationSelection, against: cards) {
                    operationCatalogIssue = issue
                    operationPlan.invalidate()
                    return
                }
                guard let path = model.commandemPath,
                      let items = try? OperationPlanSelection.sorted(operationSelection),
                      !items.isEmpty else { return }
                operationPlan.configure(.init(items: items, commandemPath: path, scope: scopeKey, theater: theaterFilter))
                showOperationPlan = true
                // Opening this review surface is inert. Its Preview button
                // requests the read-only plan explicitly, before any Save.
            }
            .accessibilityIdentifier("operation.preview")
            .disabled(operationSelectionIssue != nil)
            .help(operationSelectionIssue
                  ?? "Review the selected Missions, then request a read-only preview. No agent starts.")
        }
        .padding(.horizontal, Space.sm).padding(.vertical, Space.xs)
        .background(Color.secondary.opacity(0.05))
    }

    /// Plan's Timeline is the deadline accountability view (Mission
    /// m-3dcd3ddc): plan vs actual vs check. The snapshot is memoized in
    /// recomputeColumns, never derived in body.
    private var timelineView: some View {
        PlanDeadlineTimelineView(timeline: timelineCache, selectedID: selectedCardID,
                                 onSelect: { selectedCardID = $0 })
    }

    /// Blocking chains as ONE document (PlanDependenciesDoc). A Mission nothing
    /// unfinished stands in front of says "Not blocked by another Mission."
    private var dependenciesView: some View {
        let all = CommandemRoadmapBoard.dependencyNodes(cards)
        let visible = Set(scopedCards.map(\.id))
        let blocks = PlanDependenciesDoc.blocks(all, visible: visible)
        let blocked = all.filter { visible.contains($0.id) && $0.isConnected && $0.isBlocked }.count
        let built = PlanDependenciesMemo.built(key: PlanDependenciesDoc.key(blocks, selectedID: selectedCardID)) {
            PlanDependenciesDoc.build(blocks, selectedID: selectedCardID)
        }
        return VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: Space.md) {
                Label("\(blocks.count) connected", systemImage: "point.3.connected.trianglepath.dotted")
                Label("\(blocked) blocked", systemImage: "exclamationmark.octagon")
                    .foregroundStyle(blocked > 0 ? StatusPalette.warn : .secondary)
                Spacer()
            }
            .font(.caption)
            .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
            .background(Color.secondary.opacity(0.07))

            if blocks.isEmpty {
                ContentUnavailableCompat(
                    title: PlanDependenciesDoc.notBlocked,
                    systemImage: "point.3.connected.trianglepath.dotted",
                    description: "No Mission in this scope depends on another. Add a dependency in the Mission panel.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                PlanMissionsDocView(
                    built: built, selectedID: selectedCardID,
                    onSelect: { selectedCardID = $0 },
                    onOpen: { id in if let c = cards.first(where: { $0.id == id }) { open(c) } },
                    onMove: { delta in
                        if let next = PlanMissionNavigation.moved(from: selectedCardID, by: delta, in: built.ids),
                           next != selectedCardID { selectedCardID = next }
                    },
                    menuItems: { missionsMenuItems($0) })
                    .accessibilityIdentifier("plan.dependencies.list")
            }
        }
    }

    private var planProjects: [String] {
        HarnessPhase.time("planProjects") { Array(Set(cards.filter { $0.status != "done" }.map(\.project))).sorted() }
    }

    // Every distinct theater any card on the WHOLE board declares (unfiltered
    // by scopeKey/status, unlike planProjects' "active work" scoping above --
    // a theater is a cross-cutting label, not tied to what's currently in
    // flight, so a themed-but-all-done campaign's theater should still be
    // choosable in the rail). Pure logic lives in CommandemRoadmapBoard.
    private var knownTheaters: [String] {
        CommandemRoadmapBoard.knownTheaters(cards)
    }

    private var scopeRail: some View { HarnessPhase.time("getter.scopeRail") { scopeRailUntimed } }
    private var scopeRailUntimed: some View {
        ScrollView {
            // bounded-scroller: the rail is a finite index of scopes/projects,
            // while mission rows live in the virtualized table beside it.
            VStack(alignment: .leading, spacing: 2) {
                Text("SCOPE").font(.caption2).fontWeight(.semibold)
                    .foregroundStyle(.tertiary).padding(.horizontal, Space.sm)
                scopeButton("Active", key: "active", icon: "bolt", count: cards.filter { $0.status == "now" || $0.status == "next" }.count)
                scopeButton("This week", key: "week", icon: "calendar",
                            count: planContextState == .available ? committedRefs.count : nil)
                scopeButton("All work", key: "all", icon: "square.stack.3d.up", count: cards.count)
                scopeButton("Now", key: "now", icon: "circle.fill", count: cards.filter { $0.status == "now" }.count)
                scopeButton("Next", key: "next", icon: "circle", count: cards.filter { $0.status == "next" }.count)
                scopeButton("Later", key: "later", icon: "clock", count: cards.filter { $0.status == "later" }.count)
                scopeButton("Gated", key: "gated", icon: "checkmark.shield",
                            count: cards.filter { ($0.gateReadiness ?? "missing") != "missing" }.count)
                if planContextState == .available && needsYouCount > 0 {
                    Label("\(needsYouCount) need you", systemImage: "person.crop.circle.badge.exclamationmark")
                        .font(.caption).foregroundStyle(StatusPalette.warn)
                        .padding(.horizontal, Space.sm).padding(.vertical, 5)
                }
                Divider().padding(.vertical, Space.xs)
                Text("PROJECTS").font(.caption2).fontWeight(.semibold)
                    .foregroundStyle(.tertiary).padding(.horizontal, Space.sm)
                ForEach(planProjects, id: \.self) { project in
                    scopeButton(project, key: "project:\(project)", icon: "folder",
                                count: cards.filter { $0.project == project && $0.status != "done" }.count)
                }
                // THEATERS (owner decision 5, docs/design-operation-runner.md;
                // shipped `op plan --theater`): hidden entirely when no
                // project's roadmap declares one, the same "no section when
                // nothing to show" convention PROJECTS/source-issues already
                // follow in this rail.
                if !knownTheaters.isEmpty {
                    Divider().padding(.vertical, Space.xs)
                    Text("THEATERS").font(.caption2).fontWeight(.semibold)
                        .foregroundStyle(.tertiary).padding(.horizontal, Space.sm)
                    theaterButton("All theaters", theater: "", icon: "theatermasks")
                    ForEach(knownTheaters, id: \.self) { theater in
                        theaterButton(theater, theater: theater, icon: "theatermasks",
                                      count: cards.filter { CommandemRoadmapBoard.sameTheater($0.theater, theater) }.count)
                    }
                    groupByTheaterToggle
                    if !theaterFilter.isEmpty {
                        Text("Shows only Missions in this theater's Campaigns, so totals can differ from Week.")
                            .font(.caption2).foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                            .padding(.horizontal, Space.sm)
                    }
                }
                if planContextState == .available && !presentedSourceErrors.isEmpty {
                    Divider().padding(.vertical, Space.xs)
                    Label("\(presentedSourceErrors.count) source issue\(presentedSourceErrors.count == 1 ? "" : "s")",
                          systemImage: "exclamationmark.triangle")
                        .font(.caption).foregroundStyle(StatusPalette.warn)
                        .padding(.horizontal, Space.sm)
                        .help(presentedSourceErrors.sorted { $0.key < $1.key }
                            .map { "\($0.key): \($0.value)" }.joined(separator: "\n"))
                }
            }
            .padding(.vertical, Space.sm)
        }
        .frame(width: embedded ? 145 : 168, alignment: .topLeading)
    }

    private func scopeButton(_ title: String, key: String, icon: String, count: Int?) -> some View {
        HarnessPhase.time("scopeRail.button(count: \(count == nil ? "nil" : "n"))") { scopeButtonUntimed(title, key: key, icon: icon, count: count) }
    }
    private func scopeButtonUntimed(_ title: String, key: String, icon: String, count: Int?) -> some View {
        Button {
            scopeKey = key
        } label: {
            HStack(spacing: 6) {
                Image(systemName: icon).frame(width: 14)
                Text(title).lineLimit(1)
                Spacer(minLength: 2)
                Text(count.map { String($0) } ?? "-").font(.caption2.monospacedDigit()).foregroundStyle(.secondary)
            }
            .font(.caption)
            .padding(.horizontal, Space.sm).padding(.vertical, 5)
            .contentShape(Rectangle())
            .background(scopeKey == key ? Color.accentColor.opacity(0.14) : Color.clear)
            .cornerRadius(Radius.sm)
        }
        .buttonStyle(.plain).padding(.horizontal, 3)
    }

    // theater == "" is "All theaters" (clears the filter); any other value
    // selects exactly that theater. Unlike scopeButton's mutually exclusive
    // set, this is its own independent state (theaterFilter), so selecting
    // one here never disturbs the current scopeKey selection above it.
    private func theaterButton(_ title: String, theater: String, icon: String, count: Int? = nil) -> some View {
        Button {
            theaterFilter = theater
        } label: {
            HStack(spacing: 6) {
                Image(systemName: icon).frame(width: 14)
                Text(title).lineLimit(1)
                Spacer(minLength: 2)
                if let count { Text(String(count)).font(.caption2.monospacedDigit()).foregroundStyle(.secondary) }
            }
            .font(.caption)
            .padding(.horizontal, Space.sm).padding(.vertical, 5)
            .contentShape(Rectangle())
            .background(CommandemRoadmapBoard.sameTheater(theaterFilter, theater) || (theaterFilter.isEmpty && theater.isEmpty) ? Color.accentColor.opacity(0.14) : Color.clear)
            .cornerRadius(Radius.sm)
        }
        .buttonStyle(.plain).padding(.horizontal, 3)
    }

    // A single persisted toggle, following scenarioEnabled's existing
    // text-flips-with-state Button idiom in this file (never a Toggle()
    // control here -- that idiom is reserved for per-card selection rows).
    private var groupByTheaterToggle: some View {
        Button {
            groupByTheater.toggle()
        } label: {
            HStack(spacing: 6) {
                Image(systemName: "square.grid.2x2").frame(width: 14)
                Text(groupByTheater ? "✓ Group by theater" : "Group by theater").lineLimit(1)
            }
            .font(.caption)
            .padding(.horizontal, Space.sm).padding(.vertical, 5)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain).padding(.horizontal, 3)
        .help("Group the Table view's rows under a theater header (only affects the Table view)")
    }

    /// The selected Mission's details panel. Everything that used to sit on every
    /// row lives here once (affordance ledger: docs/design-plan-missions-list.md);
    /// what is offered, and why anything is disabled, comes from
    /// `PlanMissionActions.offered` so the panel and its tests cannot drift.
    private func inspector(_ card: CommandemRoadmapBoard.Mission, fullWidth: Bool = false) -> some View {
        let offered = PlanMissionActions.offered(
            for: card, isWorking: working,
            projectScope: projectScope.map { project in
                .init(position: card.index,
                      count: cards.filter { $0.project == project }.map(\.index).max() ?? card.index)
            })
        func action(_ kind: PlanMissionActions.Kind) -> PlanMissionActions.Action? {
            (offered.primary + offered.secondary).first { $0.kind == kind }
        }
        return ScrollView {
            VStack(alignment: .leading, spacing: Space.md) {
                HStack {
                    Text("\(card.project)#\(card.index)")
                        .font(.caption.monospaced()).foregroundStyle(.secondary)
                    Spacer()
                    Button { selectedCardID = nil } label: { Image(systemName: "xmark") }
                        .buttonStyle(.plain).help("Close details")
                }
                if renameFor == card.id, renameDraft != nil {
                    HStack(spacing: Space.xs) {
                        TextField("Title", text: Binding(
                            get: { renameDraft ?? "" }, set: { renameDraft = $0 }))
                            .textFieldStyle(.roundedBorder)
                            .onSubmit { submitRename(card) }
                            .accessibilityIdentifier("plan.details.renameField")
                        Button("Save") { submitRename(card) }
                            .disabled((renameDraft ?? "").trimmingCharacters(in: .whitespaces).isEmpty)
                        Button("Cancel") { renameDraft = nil; renameFor = nil }
                    }
                } else {
                    Text(card.title).font(.headline).fixedSize(horizontal: false, vertical: true)
                }
                if let fraction = PlanMissionActions.progress(card) {
                    ProgressView(value: fraction)
                    Text("\(card.tasksDone ?? 0) of \(card.tasksTotal ?? 0) tasks complete")
                        .font(.caption).foregroundStyle(.secondary)
                }
                if let note = card.note, !note.isEmpty {
                    // Port of the content cap: a Mission note can be a paragraph of
                    // decision history, so it folds with Show more instead of laying
                    // out in full (docs/render-performance.md: a read cap is not a render cap).
                    let shown = PlanMissionsDoc.noteDisplay(note, expanded: noteExpanded.contains(card.id))
                    Text(shown.text).font(.callout).fixedSize(horizontal: false, vertical: true)
                    if shown.folded || noteExpanded.contains(card.id) {
                        Button(noteExpanded.contains(card.id) ? "Show less" : "Show more") {
                            if noteExpanded.contains(card.id) { noteExpanded.remove(card.id) }
                            else { noteExpanded.insert(card.id) }
                        }
                        .buttonStyle(.borderless).font(.caption)
                        .accessibilityIdentifier("plan.details.noteToggle")
                    }
                }
                HStack(spacing: Space.sm) {
                    if let a = action(.workInChat) {
                        Button { workInChat(card) } label: { Label(a.title, systemImage: a.systemImage) }
                            .buttonStyle(.borderedProminent).disabled(!a.enabled)
                            .help("Drafts this Mission in \(card.project)'s chat for you to review and send. "
                                  + MissionChatDraft.note)
                            .accessibilityIdentifier("plan.details.workInChat")
                    }
                    if let a = action(.launch) {
                        Button { launch(card) } label: { Label(a.title, systemImage: a.systemImage) }
                            .buttonStyle(.bordered).disabled(!a.enabled)
                            .help(a.disabledReason ?? "Review what this Mission would be bound by before anything runs")
                            .accessibilityIdentifier("plan.details.launch")
                    }
                }
                if let extras = projectExtras {
                    // Checklist, roadmap history, campaign, trust, design: the project
                    // tab's own implementations, mounted for this one Mission.
                    Divider()
                    extras(card)
                }
                Divider()
                VStack(alignment: .leading, spacing: Space.xs) {
                    Text("STATUS").font(.caption2).fontWeight(.semibold).foregroundStyle(.tertiary)
                    Picker("Status", selection: Binding(
                        get: { card.status },
                        set: { status in
                            Task {
                                if scenarioEnabled { await editPlanning(.status(status), card) }
                                else { await move(card.id, to: status) }
                            }
                        })) {
                            ForEach(CommandemRoadmapBoard.columns, id: \.self) {
                                Text(boardLabel($0)).tag($0)
                            }
                        }
                        .labelsHidden()
                        .disabled(working)
                }
                PlanDueEditor(card: card, disabled: working, now: previewNow ?? Date(),
                              onSubmit: { mutation in Task { await editPlanning(mutation, card) } })
                    .id(card.id)
                PlanPlanningEditor(card: card, disabled: working, onSubmit: { mutation in
                    Task { await editPlanning(mutation, card) }
                }, onDirtyChange: { dirty in
                    if editorDirty != dirty { editorDirty = dirty }
                })
                // Keyed by Mission identity, NOT by its planning revision: a save of
                // Priority or Size (or a poll update) changes the revision, and
                // re-keying rebuilt every field, wiping unrelated typed text.
                // The editor reconciles saved changes field by field instead.
                .id(card.id)
                Divider()
                GateComposerCard(model: model, mission: card, dispatchPrivacyMode: dispatchPrivacyMode,
                                 previewEntry: previewGateEntries?[card.id])
                Divider()
                if let target = commentTarget(card) {
                    Button { localCommentTarget = target } label: {
                        Label(commentCount(card).flatMap { $0 > 0 ? "\(ConversationLanguage.comments) \($0)" : nil }
                              ?? ConversationLanguage.comments,
                              systemImage: ConversationLanguage.commentsIcon)
                    }
                    .buttonStyle(.bordered)
                    .help(commentCount(card) == nil
                          ? "Open local discussion; comment count is unavailable."
                          : "Durable local discussion; no agent or tracker write")
                }
                if action(.open) != nil {
                    Button {
                        open(card)
                    } label: {
                        Label("Open mission", systemImage: "arrow.up.forward.app")
                    }
                    .buttonStyle(.bordered)
                }
                Button {
                    Task { await toggleWeek(card) }
                } label: {
                    let ref = "\(card.project)#\(card.index)"
                    Label(committedRefs.contains(ref) ? "Remove from Week" : "Commit to Week",
                          systemImage: committedRefs.contains(ref) ? "calendar.badge.minus" : "calendar.badge.plus")
                }
                .buttonStyle(.bordered)
                .disabled(working)
                if let a = action(.operation) {
                    HStack(spacing: Space.xs) {
                        OperationMissionToggle(card: card, selected: isOperationSelected(card), inspector: true) {
                            setOperationSelection(card, selected: $0)
                        }
                        Text("Include in Operation preview").font(.callout)
                    }
                    .help(a.disabledReason ?? "Nothing is queued or started")
                }
                Divider()
                HStack(spacing: Space.sm) {
                    if let a = action(.rename) {
                        Button { renameFor = card.id; renameDraft = card.title } label: { Label(a.title, systemImage: a.systemImage) }
                            .disabled(!a.enabled).help(a.disabledReason ?? "Rename this Mission")
                            .accessibilityIdentifier("plan.details.rename")
                    }
                    if let a = action(.pin) {
                        Button { Task { await togglePin(card) } } label: { Label(a.title, systemImage: a.systemImage) }
                            .disabled(!a.enabled).help(a.disabledReason ?? "Owner view state; never edits the roadmap")
                            .accessibilityIdentifier("plan.details.pin")
                    }
                }
                .buttonStyle(.bordered)
                HStack(spacing: Space.sm) {
                    if let a = action(.tracker) {
                        Button { pendingTracker = card } label: { Label(a.title, systemImage: a.systemImage) }
                            .disabled(!a.enabled)
                            .help(a.disabledReason ?? "Create a GitHub issue from this Mission (asks first)")
                            .accessibilityIdentifier("plan.details.tracker")
                    }
                    if let a = action(.delete) {
                        Button(role: .destructive) { pendingDelete = card } label: { Label(a.title, systemImage: a.systemImage) }
                            .disabled(!a.enabled)
                            .help(a.disabledReason ?? "Remove this Mission from its roadmap (asks first)")
                            .accessibilityIdentifier("plan.details.delete")
                    }
                }
                .buttonStyle(.bordered)
                if projectScope != nil {
                    HStack(spacing: Space.sm) {
                        ForEach([PlanMissionActions.Kind.moveEarlier, .moveLater], id: \.self) { kind in
                            if let a = action(kind) {
                                Button { Task { await moveInRoadmap(card, by: kind == .moveEarlier ? -1 : 1) } } label: {
                                    Label(a.title, systemImage: a.systemImage)
                                }
                                .disabled(!a.enabled)
                                .help(a.disabledReason ?? "Move this Mission \(kind == .moveEarlier ? "earlier" : "later") in the roadmap file")
                                .accessibilityIdentifier("plan.details.\(kind == .moveEarlier ? "moveEarlier" : "moveLater")")
                            }
                        }
                    }
                    .buttonStyle(.bordered)
                }
            }
            .padding(Space.md)
        }
        .frame(width: fullWidth ? nil : 278, alignment: .topLeading)
        .frame(maxWidth: fullWidth ? .infinity : nil, alignment: .topLeading)
    }

    /// Reorders a Mission within the roadmap file (the old row's up/down arrows).
    /// Uses the manifest position from the card, the same address `roadmap --move`
    /// takes; the project tab reloads through `onProjectChanged`.
    private func moveInRoadmap(_ card: CommandemRoadmapBoard.Mission, by delta: Int) async {
        guard !working else { return }
        working = true
        defer { working = false }
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
            ["roadmap", card.project, "--move", String(card.index), "--to", String(card.index + delta)])
        if r.ok { await refresh(); onProjectChanged?() }
        else { model.flash("Couldn't move \(card.ref)") }
    }

    private func submitRename(_ card: CommandemRoadmapBoard.Mission) {
        let title = (renameDraft ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        renameDraft = nil; renameFor = nil
        guard !title.isEmpty, title != card.title else { return }
        Task { await editPlanning(.title(title), card) }
    }

    /// Drafts the Mission into its project's chat composer for the owner to review
    /// and send (never an auto-sent turn). Same "roadmap mission <ref>:" shape the
    /// project Roadmap row uses, so the Send-time anchor (CommandemWeek.workRef)
    /// recognizes it. Remaining tasks are attached only when this pane has them.
    private func workInChat(_ card: CommandemRoadmapBoard.Mission) {
        let text = Self.workPrompt(card, tasks: tasks[card.id])
        ChatRegistry.shared.viewState(for: card.project).tab = .chat
        MissionChatDraft.stage(text, project: card.project, commandemPath: model.commandemPath)
        model.navigate(to: card.project, reason: "drafted \(card.project)#\(card.index) from Plan")
        model.flash("Drafted in \(card.project) chat. Review and send.")
        if !embedded && !inProject { closeBoard() }
    }

    static func workPrompt(_ card: CommandemRoadmapBoard.Mission, tasks: [RoadmapTask]?) -> String {
        let ref = CommandemWeek.ref(project: card.project, stableID: card.missionID, ordinal: card.index)
        var s = "Let's work on roadmap mission \(ref): \(card.title)."
        if let n = card.note, !n.isEmpty { s += " (\(n.prefix(600)))" }
        if let all = tasks {
            let open = all.filter { $0.effectiveState == "pending" }.map(\.title)
            if !open.isEmpty { s += " Remaining: " + open.joined(separator: "; ") + "." }
            let ask = all.filter { $0.effectiveState == "ask" }.map(\.title)
            if !ask.isEmpty { s += " STOP and ask me before doing: " + ask.joined(separator: "; ") + "." }
            let skip = all.filter { $0.effectiveState == "skip" }.map(\.title)
            if !skip.isEmpty { s += " Do NOT do (skip): " + skip.joined(separator: "; ") + "." }
        } else if let total = card.tasksTotal, total > 0 {
            s += " It records \(card.tasksDone ?? 0) of \(total) tasks done; open its checklist in the Roadmap for the list."
        }
        return s
    }

    private func launch(_ card: CommandemRoadmapBoard.Mission) {
        guard card.missionID != nil else {
            model.flash("This Mission has no durable id yet, so it cannot be launched")
            return
        }
        launchTarget = card
    }

    /// Removes a Mission by resolving its CURRENT manifest index from the durable
    /// id first: a card's index can be stale after another edit.
    private func delete(_ card: CommandemRoadmapBoard.Mission) async {
        guard !working, let id = card.missionID else { return }
        working = true
        defer { working = false }
        let path = model.commandemPath
        guard let index = await PlanMutator.liveResolver(commandemPath: path)(card.project, id) else {
            model.flash("Couldn't find \(card.ref) in its roadmap, so nothing was deleted")
            return
        }
        let r = await CommandemExec.capture(commandemPath: path,
                                            ["roadmap", card.project, "--rm", String(index)])
        if r.ok {
            if selectedCardID == card.id { selectedCardID = nil }
            actionOutcome = PlanActionOutcome(succeeded: true, message: "Deleted \(card.ref).")
            await refresh()
            reconcileMissionSelection()
        } else {
            actionOutcome = PlanActionOutcome(succeeded: false, message: "Couldn't delete \(card.ref).")
            model.flash("Couldn't delete \(card.ref)")
        }
    }

    private func open(_ card: CommandemRoadmapBoard.Mission) {
        let state = ChatRegistry.shared.viewState(for: card.project)
        state.tab = .roadmap
        state.roadmapFocus = TranscriptDoc.RoadmapRef(mission: card.index)
        model.navigate(to: card.project, reason: "opened \(card.project)#\(card.index) from Plan")
        if !embedded { closeBoard() }
    }

    private func toggleWeek(_ card: CommandemRoadmapBoard.Mission) async {
        guard !working else { return }
        working = true
        let ref = PlanMutation.weekRef(project: card.project, index: card.index)
        let wasCommitted = committedRefs.contains(ref)
        let error = await submitPlanMutation(.commitment(!wasCommitted), to: card)
        if let error {
            actionOutcome = PlanActionOutcome(succeeded: false, message: error.message)
            model.flash("Couldn't update Week for \(ref)")
        } else {
            actionOutcome = PlanActionOutcome(
                succeeded: true,
                message: wasCommitted ? "Removed \(ref) from this week." : "Committed \(ref) to this week.")
            await refresh()
        }
        working = false
    }

    private func editPlanning(_ mutation: PlanMutation,
                              _ card: CommandemRoadmapBoard.Mission) async {
        guard !working else { return }
        if scenarioEnabled {
            guard scenarioStoreError == nil else {
                actionOutcome = PlanActionOutcome(
                    succeeded: false,
                    message: "Reset the unreadable local draft before staging scenario changes.")
                return
            }
            let result = scenario.stage(mutation, for: card)
            guard result != .unsupported else {
                actionOutcome = PlanActionOutcome(
                    succeeded: false,
                    message: "\(card.ref) cannot stage \(mutation.field); a durable Mission id and a supported scenario field are required.")
                return
            }
            do {
                try PlanScenarioStore.save(scenario)
                cards = scenario.projecting(canonicalCards)
                recomputeColumns()
                actionOutcome = PlanActionOutcome(
                    succeeded: true,
                    message: result == .staged
                        ? "Staged \(mutation.field) for \(card.ref); no roadmap was changed."
                        : "Removed the \(mutation.field) draft for \(card.ref); it matches the canonical value.")
            } catch {
                actionOutcome = PlanActionOutcome(
                    succeeded: false,
                    message: "Scenario could not be saved: \(error.localizedDescription)")
            }
            return
        }
        working = true
        let error = await submitPlanMutation(mutation, to: card)
        if let error {
            actionOutcome = PlanActionOutcome(succeeded: false, message: error.message)
        } else {
            actionOutcome = PlanActionOutcome(
                succeeded: true,
                message: "Updated \(mutation.field) for \(card.ref).")
            await refresh()
        }
        working = false
    }

    // submitPlanMutation routes every Plan edit through the ONE typed mutation
    // layer (PlanMutator): optimistic projection, per-project serialized write,
    // id-resolved index, and exact rollback on failure.
    private func submitPlanMutation(_ mutation: PlanMutation,
                                    to card: CommandemRoadmapBoard.Mission) async -> PlanMutationError? {
        let mutator = planMutator ?? PlanMutator(
            state: PlanState(missions: cards, committed: committedRefs),
            run: PlanMutator.liveRunner(commandemPath: model.commandemPath),
            resolveIndex: PlanMutator.liveResolver(commandemPath: model.commandemPath),
            admitDone: { project, id in
                await MissionDoneEvidence.allow(commandemPath: model.commandemPath, project: project, missionID: id)
            })
        planMutator = mutator
        mutator.onStateChange = nil
        mutator.replaceState(PlanState(missions: cards, committed: committedRefs))
        mutator.onStateChange = { next in
            cards = next.missions
            committedRefs = next.committed
            recomputeColumns()
        }
        return await mutator.submit(mutation, to: card)
    }

    private func setScenarioEnabled(_ enabled: Bool) {
        scenarioEnabled = enabled
        cards = enabled ? scenario.projecting(canonicalCards) : canonicalCards
        recomputeColumns()
        actionOutcome = PlanActionOutcome(
            succeeded: true,
            message: enabled
                ? "Scenario overlay is active; supported edits are staged locally."
                : "Scenario overlay is hidden; canonical roadmap values are shown.")
    }

    private func discardScenario() {
        scenario.changes = []
        do {
            try PlanScenarioStore.save(scenario)
            scenarioStoreError = nil
            cards = scenarioEnabled ? scenario.projecting(canonicalCards) : canonicalCards
            recomputeColumns()
            actionOutcome = PlanActionOutcome(succeeded: true, message: "Discarded the scenario draft.")
        } catch {
            actionOutcome = PlanActionOutcome(
                succeeded: false, message: "Scenario could not be discarded: \(error.localizedDescription)")
        }
    }

    private func applyScenario() async {
        guard !scenarioBusy else { return }
        scenarioBusy = true
        defer { scenarioBusy = false }
        await refresh() // Re-read canonical baselines immediately before review/write.
        let reviews = scenario.reviews(against: canonicalCards)
        let ready = reviews.filter { $0.state == .ready }
        let already = Set(reviews.filter { $0.state == .alreadyApplied }.map(\.id))
        let blocked = reviews.count - ready.count - already.count
        let mutator = PlanMutator(
            state: PlanState(missions: canonicalCards, committed: committedRefs),
            run: PlanMutator.liveRunner(commandemPath: model.commandemPath),
            resolveIndex: PlanMutator.liveResolver(commandemPath: model.commandemPath),
            admitDone: { project, id in
                await MissionDoneEvidence.allow(commandemPath: model.commandemPath, project: project, missionID: id)
            })
        var applied: [PlanScenarioChange] = []
        var failures: [PlanMutationError] = []
        for review in ready {
            guard let mission = mutator.state.missions.first(where: { $0.ref == review.change.missionRef }),
                  let mutation = review.change.field.mutation(for: review.change.after) else { continue }
            if let error = await mutator.submit(mutation, to: mission) { failures.append(error) }
            else { applied.append(review.change) }
        }

        scenario.recordApply(applied: applied, alreadyAppliedIDs: already)
        var persistenceFailure: String?
        do {
            try PlanScenarioStore.save(scenario)
        } catch {
            persistenceFailure = error.localizedDescription
        }
        await refresh()
        var summary = "Applied \(applied.count); \(blocked) conflicted or missing; \(failures.count) failed."
        if let persistenceFailure {
            summary += " The roadmap writes finished, but the local undo record could not be saved: \(persistenceFailure)"
        }
        actionOutcome = PlanActionOutcome(
            succeeded: failures.isEmpty && blocked == 0 && persistenceFailure == nil,
            message: summary)
        if scenario.changes.isEmpty && persistenceFailure == nil { showScenarioReview = false }
    }

    private func undoScenario() async {
        guard !scenarioBusy, !scenario.undo.isEmpty else { return }
        scenarioBusy = true
        defer { scenarioBusy = false }
        await refresh()
        let undoDoc = PlanScenarioDocument(changes: scenario.undo)
        let reviews = undoDoc.reviews(against: canonicalCards)
        let ready = reviews.filter { $0.state == .ready }
        let blocked = reviews.count - ready.count
        let mutator = PlanMutator(
            state: PlanState(missions: canonicalCards, committed: committedRefs),
            run: PlanMutator.liveRunner(commandemPath: model.commandemPath),
            resolveIndex: PlanMutator.liveResolver(commandemPath: model.commandemPath),
            admitDone: { project, id in
                await MissionDoneEvidence.allow(commandemPath: model.commandemPath, project: project, missionID: id)
            })
        var restored = Set<String>()
        var failures = 0
        for review in ready {
            guard let mission = mutator.state.missions.first(where: { $0.ref == review.change.missionRef }),
                  let mutation = review.change.field.mutation(for: review.change.after) else { continue }
            if await mutator.submit(mutation, to: mission) == nil { restored.insert(review.id) }
            else { failures += 1 }
        }
        scenario.recordUndo(restoredIDs: restored)
        var persistenceFailure: String?
        do {
            try PlanScenarioStore.save(scenario)
        } catch {
            persistenceFailure = error.localizedDescription
        }
        await refresh()
        var summary = "Undid \(restored.count); \(blocked) conflicted or missing; \(failures) failed."
        if let persistenceFailure {
            summary += " The roadmap writes finished, but the remaining undo state could not be saved: \(persistenceFailure)"
        }
        actionOutcome = PlanActionOutcome(
            succeeded: failures == 0 && blocked == 0 && persistenceFailure == nil,
            message: summary)
        if scenario.undo.isEmpty && persistenceFailure == nil { showScenarioReview = false }
    }

    @MainActor private var refreshPublication: CommandemRoadmapBoard.RefreshPublication {
        .init(canonicalIDs: canonicalCards.map(\.id), displayedIDs: cards.map(\.id),
              campaignIDs: campaigns.map(\.id), selectedID: selectedCardID,
              loading: loading, loadError: loadError, needsYouCount: needsYouCount,
              sourceErrors: sourceErrors, commentCounts: localCommentCounts.mapValues(\.counts),
              scopedIDs: scopedCards.map(\.id), committedRefs: committedRefs.sorted(),
              contextState: String(describing: planContextState), capacityRows: capacityRows,
              taskDetails: tasks, visibleCommentCounts: visibleCommentCounts,
              commentStates: commentCountStates.mapValues { String(describing: $0) },
              taskDetailsPending: taskDetailsPending, taskDetailsUnavailable: taskDetailsUnavailable)
    }

    private func commentTargets(_ snapshot: CommandemRoadmapBoard.Snapshot) -> [String: Set<String>] {
        var result: [String: Set<String>] = [:]
        for target in snapshot.missions.compactMap(LocalCommentTarget.mission)
            + snapshot.campaigns.compactMap(LocalCommentTarget.campaign) {
            result[target.project, default: []].insert(target.countKey)
        }
        return result
    }

    private var visibleCommentCounts: [String: [String: Int]] {
        var result: [String: [String: Int]] = [:]
        let targets = canonicalCards.compactMap(LocalCommentTarget.mission)
            + campaigns.compactMap(LocalCommentTarget.campaign)
        for target in targets {
            if let count = checkedCommentCount(project: target.project, target: target) {
                result[target.project, default: [:]][target.countKey] = count
            }
        }
        return result
    }

    @MainActor private func setPlanContextState(_ state: PlanEnrichmentState) {
        guard planContextState != state else { return }
        planContextState = state
        if scopeKey == "week" { recomputeColumns() }
    }

    @MainActor private func publishRoadmap(_ snapshot: CommandemRoadmapBoard.Snapshot) {
        if roadmapSourceErrors != snapshot.sourceErrors { roadmapSourceErrors = snapshot.sourceErrors }
        let snapshotChanged = snapshot.missions != canonicalCards || snapshot.campaigns != campaigns
        // An unchanged poll preserves the last checked context, Week subset,
        // count availability and checklist details throughout awaited enrichment.
        if snapshotChanged {
            let oldByID = Dictionary(grouping: canonicalCards, by: \.id)
            let newByID = Dictionary(grouping: snapshot.missions, by: \.id)
            let unchangedIDs = Set(snapshot.missions.filter {
                oldByID[$0.id] == [$0] && newByID[$0.id]?.count == 1
            }.map(\.id))
            let retainedTasks = tasks.filter { unchangedIDs.contains($0.key) }
            if tasks != retainedTasks { tasks = retainedTasks }
            if snapshot.missions != canonicalCards { canonicalCards = snapshot.missions }
            let campaignsChanged = snapshot.campaigns != campaigns
            if campaignsChanged { campaigns = snapshot.campaigns }
            let displayed = scenarioEnabled ? scenario.projecting(snapshot.missions) : snapshot.missions
            if displayed != cards { cards = displayed; recomputeColumns() }
            else if campaignsChanged { recomputeColumns() } // Campaign due dates feed the Timeline
            setPlanContextState(.pending) // context belongs to the prior snapshot

            let targets = commentTargets(snapshot)
            let projects = CommandemRoadmapBoard.commentProjects(
                missions: snapshot.missions, campaigns: snapshot.campaigns)
            var known: [String: Set<String>] = [:]
            var retainedCounts: [String: LocalCommentCountIndex] = [:]
            var states: [String: PlanEnrichmentState] = [:]
            for project in projects {
                let current = targets[project] ?? []
                let retained = (knownCommentTargets[project] ?? []).intersection(current)
                known[project] = retained
                if let old = localCommentCounts[project] {
                    retainedCounts[project] = .init(counts: old.counts.filter { current.contains($0.key) })
                }
                // A new target has no checked zero. Existing target badges retain
                // their checked values even if this project's new targets are pending.
                states[project] = current.isSubset(of: retained)
                    ? (commentCountStates[project] ?? .pending) : .pending
            }
            if knownCommentTargets != known { knownCommentTargets = known }
            if localCommentCounts != retainedCounts { localCommentCounts = retainedCounts }
            if commentCountStates != states { commentCountStates = states }
            let pending = modeRaw == Mode.board.rawValue && snapshot.missions.contains {
                ($0.tasksTotal ?? 0) > 0 && tasks[$0.id] == nil
            }
            if taskDetailsPending != pending { taskDetailsPending = pending }
            // Preserve an observed failure until a detail response supersedes it.
        }
        // Scenario may have changed independently of the canonical snapshot.
        let displayed = scenarioEnabled ? scenario.projecting(snapshot.missions) : snapshot.missions
        if displayed != cards { cards = displayed; recomputeColumns() }
        if loading { loading = false }
    }

    @MainActor private func refresh() async {
        refreshGeneration.value += 1
        let generation = refreshGeneration.value
        let path = model.commandemPath
        let ports = refreshFixture?.makePorts() ?? .production
        // No unconditional pending/reset here: last valid values remain visible
        // while the board is being checked and during an unchanged Plan wait.
        let board = await ports.board(path)
        guard generation == refreshGeneration.value, !Task.isCancelled else { return }
        if let board {
            if boardPartial != board.partial { boardPartial = board.partial }
            publishRoadmap(board)
            // Preserve an actual enrichment failure until that leg succeeds.
            ports.publish?(refreshPublication)
        }

        let plan = await ports.plan(path)
        guard generation == refreshGeneration.value, !Task.isCancelled else { return }
        let roadmap: CommandemRoadmapBoard.Snapshot
        if let board {
            roadmap = board
        } else if let plan {
            roadmap = .init(missions: plan.missions, campaigns: plan.campaigns)
            publishRoadmap(roadmap)
        } else {
            setPlanContextState(.unavailable)
            let message = cards.isEmpty
                ? "Roadmap and Plan summary could not load. Check the Commandem CLI and try again."
                : "Refresh failed. Showing the last successful roadmap; Plan context is unavailable."
            if loadError != message { loadError = message }
            if loading { loading = false }
            ports.publish?(refreshPublication)
            return
        }

        if let plan {
            let nextCommitted = Set(plan.committed.filter { $0.missing != true }.map(\.ref))
            if committedRefs != nextCommitted { committedRefs = nextCommitted; recomputeColumns() }
            if needsYouCount != plan.needsYouCount { needsYouCount = plan.needsYouCount }
            if sourceErrors != plan.sourceErrors { sourceErrors = plan.sourceErrors }
            if capacityRows != plan.capacity { capacityRows = plan.capacity }
            if activeNow != plan.activeNow { activeNow = plan.activeNow }
            if missionLastRun != plan.missionLastRun { missionLastRun = plan.missionLastRun }
            recomputeDashboard()
            if planSort == .activity { recomputeColumns() }
            if resourceCapacityRows != plan.resourceCapacity { resourceCapacityRows = plan.resourceCapacity }
            setPlanContextState(.available)
            let message: String? = board == nil ? "Direct roadmap read is unavailable. Showing roadmap data from Plan." : nil
            if loadError != message { loadError = message }
        } else {
            setPlanContextState(.unavailable)
            let message = "Plan summary is unavailable. Showing roadmap items without Week or attention context."
            if loadError != message { loadError = message }
        }
        ports.publish?(refreshPublication)

        // Project scope reads only its own project's tasks and comment counts: a fleet
        // fan-out per refresh for one project's tab would be the cost Plan pays
        // for being fleet-wide, not something a project tab should inherit.
        let shown = projectScope.map { project in
            CommandemRoadmapBoard.Snapshot(missions: roadmap.missions.filter { $0.project == project },
                                           campaigns: roadmap.campaigns.filter { $0.project == project })
        } ?? roadmap
        let loaded = shown.missions
        let projects: Set<String> = (modeRaw == Mode.board.rawValue || inProject)
            ? Set(loaded.filter { ($0.tasksTotal ?? 0) > 0 }.map(\.project)) : []
        // Only missing/invalidated details are pending. Known unchanged details
        // stay usable while their fresh response is awaited.
        let pending = loaded.contains {
            projects.contains($0.project) && ($0.tasksTotal ?? 0) > 0 && tasks[$0.id] == nil
        }
        if taskDetailsPending != pending { taskDetailsPending = pending }
        var byProject: [String: [Int: [RoadmapTask]]] = [:]
        await withTaskGroup(of: (String, [Int: [RoadmapTask]]).self) { group in
            for project in projects { group.addTask { (project, await ports.tasks(path, project)) } }
            for await (project, detail) in group { byProject[project] = detail }
        }
        guard generation == refreshGeneration.value, !Task.isCancelled else { return }
        var nextTasks = tasks
        for card in loaded where projects.contains(card.project) {
            if let detail = byProject[card.project]?[card.index] { nextTasks[card.id] = detail }
        }
        if tasks != nextTasks { tasks = nextTasks }
        if taskDetailsPending { taskDetailsPending = false }
        let unavailable = loaded.contains {
            projects.contains($0.project) && ($0.tasksTotal ?? 0) > 0 && byProject[$0.project]?[$0.index] == nil
        }
        if !projects.isEmpty && taskDetailsUnavailable != unavailable { taskDetailsUnavailable = unavailable }
        ports.publish?(refreshPublication)

        if demoPlan {
            // Counts remain unknown; do not invoke an intentionally unavailable
            // demo command or replace an unknown count with a fabricated zero.
            if !commentCountStates.isEmpty { commentCountStates = [:] }
            ports.publish?(refreshPublication)
            return
        }
        let targets = commentTargets(shown)
        let commentProjects = CommandemRoadmapBoard.commentProjects(
            missions: shown.missions, campaigns: shown.campaigns)
        var nextCounts = localCommentCounts
        var nextKnown = knownCommentTargets
        var nextStates = commentCountStates
        await withTaskGroup(of: (String, LocalCommentCountIndex?).self) { group in
            for project in commentProjects { group.addTask { (project, await ports.counts(path, project)) } }
            for await (project, index) in group {
                if let index {
                    nextCounts[project] = index
                    nextKnown[project] = targets[project] ?? []
                    nextStates[project] = .available
                } else {
                    nextStates[project] = .unavailable // retain last checked values, disclose failure
                }
            }
        }
        guard generation == refreshGeneration.value, !Task.isCancelled else { return }
        if localCommentCounts != nextCounts { localCommentCounts = nextCounts }
        if knownCommentTargets != nextKnown { knownCommentTargets = nextKnown }
        if commentCountStates != nextStates { commentCountStates = nextStates }
        ports.publish?(refreshPublication)
        if projectScope != nil {
            // Tell the host (tiles, Next card) only when this project's Missions
            // really changed, so the poll never loops with the host's own reload.
            let mine = loaded
            if let last = lastProjectCards, last != mine { onProjectChanged?() }
            lastProjectCards = mine
        }
    }

    private func toggleTask(_ card: CommandemRoadmapBoard.Mission, _ task: Int) async {
        working = true
        let ok = await CommandemRoadmapBoard.toggleTask(commandemPath: model.commandemPath, card: card, task: task)
        if ok { await refresh() }
        working = false
    }

    private func togglePin(_ card: CommandemRoadmapBoard.Mission) async {
        working = true
        let ok = await CommandemRoadmapBoard.togglePin(commandemPath: model.commandemPath, card: card)
        if ok { await refresh() }
        working = false
    }

    private func move(_ cardID: String, to status: String) async {
        guard !working,
              let card = cards.first(where: { $0.id == cardID }), card.status != status else { return }
        if scenarioEnabled {
            await editPlanning(.status(status), card)
            return
        }
        working = true
        let error = await submitPlanMutation(.status(status), to: card)
        if let error {
            actionOutcome = PlanActionOutcome(succeeded: false, message: error.message)
        } else {
            actionOutcome = PlanActionOutcome(
                succeeded: true,
                message: "Moved \(card.project)#\(card.index) to \(boardLabel(status)).")
            await refresh()
        }
        working = false
    }

    private func promote(_ card: CommandemRoadmapBoard.Mission) async {
        working = true
        let ok = await CommandemRoadmapBoard.promote(commandemPath: model.commandemPath, card: card)
        model.flash(ok
                    ? "Created a tracker issue from \(card.title)"
                    : "Couldn't create the tracker issue. Check tracker authentication.")
        if ok { await refresh() }
        working = false
    }

    // MARK: bulk queue

    // Only incomplete missions are ever queued -- a "done" mission is not work.
    private var incomplete: [CommandemRoadmapBoard.Mission] { cards.filter { $0.status != "done" } }
    private func scoped(_ statuses: Set<String>) -> [CommandemRoadmapBoard.Mission] {
        cards.filter { statuses.contains($0.status) }
    }
    private var projectsWithWork: [String] {
        Array(Set(incomplete.map(\.project))).sorted()
    }

    // queueMenu is the "queue the whole roadmap" dispatch: enqueue a plan-only
    // agent task per mission, scoped by all-projects / focus / a single project.
    // Everything routes through the confirm dialog (pendingQueue) first.
    @ViewBuilder private var queueMenu: some View {
        Menu {
            Button("Now (today's focus, \(scoped(["now"]).count))") {
                pendingQueue = .init(label: "the Now lane", cards: scoped(["now"]), privacyMode: dispatchPrivacyMode)
            }
            Button("All active (Now and Next, \(scoped(["now", "next"]).count))") {
                pendingQueue = .init(label: "all active missions", cards: scoped(["now", "next"]), privacyMode: dispatchPrivacyMode)
            }
            Button("Everything incomplete (\(incomplete.count))") {
                pendingQueue = .init(label: "every incomplete mission", cards: incomplete, privacyMode: dispatchPrivacyMode)
            }
            if !projectsWithWork.isEmpty {
                Divider()
                Menu("By project") {
                    ForEach(projectsWithWork, id: \.self) { p in
                        let cs = incomplete.filter { $0.project == p }
                        Button("\(p) (\(cs.count))") {
                            pendingQueue = .init(label: p, cards: cs, privacyMode: dispatchPrivacyMode)
                        }
                    }
                }
            }
        } label: {
            Label("Queue", systemImage: "tray.and.arrow.down")
        }
        .menuStyle(.borderlessButton).fixedSize()
        .disabled(incomplete.isEmpty || working)
        .help("Queue roadmap missions as plan-only agent tasks")
    }

    /// One frozen origin mode is used for every mission in the actual fanout.
    static func queueMission(commandemPath: String?, mission: CommandemRoadmapBoard.Mission,
                             privacyMode: PrivacyMode) async -> CommandemExec.Result {
        await CommandemExec.capture(commandemPath: commandemPath, ["enqueue", mission.project, mission.title],
            environment: CommandemDispatchPrivacy.environment(privacyMode: privacyMode))
    }

    private func queue(_ toQueue: [CommandemRoadmapBoard.Mission], privacyMode: PrivacyMode) async {
        guard !toQueue.isEmpty else { return }
        working = true
        var ok = 0
        // Bounded concurrency: enqueue is a quick state-only write, but a big
        // fleet's roadmap can be dozens of missions -- run them in parallel.
        await withTaskGroup(of: Bool.self) { group in
            for c in toQueue {
                group.addTask {
                    let r = await Self.queueMission(commandemPath: model.commandemPath,
                                                    mission: c, privacyMode: privacyMode)
                    return r.ok
                }
            }
            for await done in group { if done { ok += 1 } }
        }
        working = false
        model.flash("Queued \(ok)/\(toQueue.count) roadmap mission\(toQueue.count == 1 ? "" : "s") (plan-only)")
    }
}

// Stable per-view token. Only MainActor refresh() reads/writes the field.
// Mutating this plain reference does not assign @State or publish observation.
private final class PlanRefreshGeneration {
    var value: UInt64 = 0
}

private enum PlanEnrichmentState: Equatable { case pending, available, unavailable }

/// Plan-only unknown count presentation; the shared comment thread stays unchanged.
private struct PlanCommentCountButton: View {
    let count: Int?
    let targetLabel: String
    let action: () -> Void
    var body: some View {
        if let count {
            LocalCommentButton(count: count, targetLabel: targetLabel, action: action)
        } else {
            Button(action: action) { Image(systemName: ConversationLanguage.commentsIcon) }
                .buttonStyle(.borderless)
                .help("Open Comments for \(targetLabel); comment count is unavailable.")
                .accessibilityLabel("Comments for \(targetLabel), count unavailable")
        }
    }
}

private struct PlanActionOutcome: Equatable {
    let succeeded: Bool
    let message: String
}

private extension CommandemRoadmapBoard.Mission {
    var planningRevision: String {
        [id, priority.map(String.init) ?? "", estimate ?? "", plannedStart ?? "",
         plannedEnd ?? "", dependsOn.joined(separator: ",")].joined(separator: "|")
    }
}

/// Stable action sink for the table rows. A reference, so a row holding it
/// compares equal across body evaluations; excluded from `==` by identity.
@MainActor
final class PlanRowActions {
    var select: (String) -> Void = { _ in }
    var comment: (CommandemRoadmapBoard.Mission) -> Void = { _ in }
    var togglePin: (CommandemRoadmapBoard.Mission) -> Void = { _ in }
    var setOperationSelection: (CommandemRoadmapBoard.Mission, Bool) -> Void = { _, _ in }

    /// Drops the closures (which capture the owning view) at final unmount.
    func detach() {
        select = { _ in }
        comment = { _ in }
        togglePin = { _ in }
        setOperationSelection = { _, _ in }
    }
}

/// One table line (Operation checkbox + row + divider) behind an Equatable
/// boundary. Value inputs only: a change to ANY of them re-renders the line, so
/// the checkbox still follows `operationSelected`.
struct PlanTableLine: View, Equatable {
    let card: CommandemRoadmapBoard.Mission
    let selected: Bool
    let operationSelected: Bool
    let commentCount: Int?
    let actions: PlanRowActions
    var showSteps = true

    static func == (l: PlanTableLine, r: PlanTableLine) -> Bool {
        l.card == r.card && l.selected == r.selected && l.operationSelected == r.operationSelected
            && l.commentCount == r.commentCount && l.actions === r.actions && l.showSteps == r.showSteps
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 0) {
                OperationMissionToggle(card: card, selected: operationSelected) {
                    actions.setOperationSelection(card, $0)
                }
                .frame(width: 28)
                PlanTableRow(card: card, selected: selected, commentCount: commentCount, showSteps: showSteps,
                             onSelect: { actions.select(card.id) },
                             onComment: { actions.comment(card) },
                             onTogglePin: { actions.togglePin(card) })
            }
            Divider().padding(.leading, Space.sm)
        }
    }
}

private struct PlanTableRow: View {
    @Environment(\.renderContext) private var renderContext
    let card: CommandemRoadmapBoard.Mission
    let selected: Bool
    let commentCount: Int?
    let showSteps: Bool
    let onSelect: () -> Void
    let onComment: () -> Void
    let onTogglePin: () -> Void

    var body: some View {
        let _ = RenderWatch.tick("PlanTableRow", context: renderContext)
        HStack(spacing: Space.xs) {
            Button(action: onSelect) {
                HStack(spacing: Space.sm) {
                Circle().fill(statusColor(card.status)).frame(width: 7, height: 7)
                Text(card.project).font(.callout).foregroundStyle(.secondary)
                    .frame(width: RoadmapBoardView.planProjectColumnWidth, alignment: .leading).lineLimit(1)
                    .fixedSize(horizontal: true, vertical: false)
                Text("#\(card.index)").font(.caption.monospacedDigit())
                    .foregroundStyle(.tertiary).frame(width: 32, alignment: .leading)
                Text(boardLabel(card.status)).font(.caption)
                    .frame(width: 40, alignment: .leading)
                if card.pinned ?? false {
                    Image(systemName: "pin.fill").font(.caption2).foregroundStyle(Color.accentColor)
                        .help("Pinned")
                }
                Text(card.title).font(.callout).lineLimit(1)
                Spacer(minLength: 2)
                Text(card.priority.map { "P\($0)" } ?? "-")
                    .font(.caption2.monospaced()).foregroundStyle(.secondary)
                    .frame(width: 26, alignment: .trailing)
                Text(card.estimate ?? "-")
                    .font(.caption2.monospaced()).foregroundStyle(.secondary)
                    .frame(width: 28, alignment: .leading)
                Text(gateTableLabel(card.gateReadiness))
                    .font(.caption2.monospaced()).foregroundStyle(gateTableColor(card.gateReadiness))
                    .frame(width: 52, alignment: .leading)
                // One plain Text over a string built from constants: no
                // AttributedString, no per-row view. Absent step = "-".
                if showSteps {
                    Text(PlanBoardSteps.label(card.step))
                        .font(.caption2).foregroundStyle(.secondary)
                        .frame(width: PlanBoardSteps.columnWidth, alignment: .leading).lineLimit(1)
                        .help(PlanBoardSteps.help(card.step))
                }
                if let done = card.tasksDone, let total = card.tasksTotal, total > 0 {
                    Text("\(done)/\(total)").font(.caption.monospacedDigit())
                        .foregroundStyle(.secondary).frame(width: 32, alignment: .trailing)
                }
                Text(card.due?.isEmpty == false ? shortDue(card.due!) : "-")
                    .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                    .frame(width: 48, alignment: .trailing)
                }
                .contentShape(Rectangle())
                .padding(.leading, Space.sm).padding(.vertical, 7)
                .background(selected ? Color.accentColor.opacity(0.13) : Color.clear)
            }
            .buttonStyle(.plain)
            PlanCommentCountButton(count: commentCount, targetLabel: card.title,
                               action: onComment)
                .padding(.trailing, Space.sm)
        }
        .background(selected ? Color.accentColor.opacity(0.13) : Color.clear)
        .contextMenu {
            Button((card.pinned ?? false) ? "Unpin" : "Pin", action: onTogglePin)
        }
    }
}

/// What closing Plan would discard, in plain words (nil when nothing).
enum PlanUnsavedWork {
    static func summary(selectedMissions: Int, unsubmittedPlanning: Bool) -> String? {
        var parts: [String] = []
        if selectedMissions > 0 {
            parts.append("\(selectedMissions) Mission\(selectedMissions == 1 ? "" : "s") selected for an Operation preview")
        }
        if unsubmittedPlanning { parts.append("Planning edits not yet submitted (press Return in the field)") }
        return parts.isEmpty ? nil : parts.joined(separator: ". ")
    }
}

/// Typed text in the planning editor that was not submitted yet (priority and
/// size submit on change, so only the text fields can be pending).
enum PlanPlanningDraft {
    struct Fields: Equatable {
        var priority: Int
        var estimate: String
        var start: String
        var end: String
        var dependencies: String

        init(priority: Int, estimate: String, start: String, end: String, dependencies: String) {
            self.priority = priority; self.estimate = estimate; self.start = start
            self.end = end; self.dependencies = dependencies
        }

        init(card: CommandemRoadmapBoard.Mission) {
            self.init(priority: card.priority ?? -1, estimate: card.estimate ?? "",
                      start: card.plannedStart ?? "", end: card.plannedEnd ?? "",
                      dependencies: card.dependsOn.joined(separator: ", "))
        }
    }

    /// The fields after the SAVED card changed from `old` to `new`: only a field
    /// whose saved value changed takes the new value; every other field keeps
    /// what the user has typed.
    static func reconciled(current: Fields, old: CommandemRoadmapBoard.Mission,
                           new: CommandemRoadmapBoard.Mission) -> Fields {
        let o = Fields(card: old), n = Fields(card: new)
        var f = current
        if o.priority != n.priority { f.priority = n.priority }
        if o.estimate != n.estimate { f.estimate = n.estimate }
        if o.start != n.start { f.start = n.start }
        if o.end != n.end { f.end = n.end }
        if o.dependencies != n.dependencies { f.dependencies = n.dependencies }
        return f
    }

    static func unsubmitted(card: CommandemRoadmapBoard.Mission, start: String, end: String,
                            dependencies: String) -> Bool {
        start != (card.plannedStart ?? "") || end != (card.plannedEnd ?? "")
            || dependencies != card.dependsOn.joined(separator: ", ")
    }
}

/// Poll cadence for the pane: the full 15 s only while the app is the active
/// application; a backgrounded app polls every 2 minutes (about 42 CLI calls a cycle).
enum PlanPollPolicy {
    static func interval(appActive: Bool) -> TimeInterval { appActive ? 15 : 120 }
    /// Harness-only: the live census app is not frontmost, so it asks the poll to
    /// behave as if active.
    @MainActor static var assumeActive = false
    @MainActor static func appIsActive() -> Bool { NSApp.isActive || assumeActive }
}

private struct PlanPlanningEditor: View {
    @Environment(\.renderContext) private var renderContext
    let card: CommandemRoadmapBoard.Mission
    let disabled: Bool
    let onSubmit: (PlanMutation) -> Void
    var onDirtyChange: (Bool) -> Void = { _ in }

    private var unsubmitted: Bool {
        PlanPlanningDraft.unsubmitted(card: card, start: plannedStart, end: plannedEnd,
                                      dependencies: dependencies)
    }
    @State private var priority: Int
    @State private var estimate: String
    @State private var plannedStart: String
    @State private var plannedEnd: String
    @State private var dependencies: String
    /// The saved card the fields were last reconciled against.
    @State private var seen: CommandemRoadmapBoard.Mission

    init(card: CommandemRoadmapBoard.Mission, disabled: Bool,
         onSubmit: @escaping (PlanMutation) -> Void,
         onDirtyChange: @escaping (Bool) -> Void = { _ in }) {
        self.card = card
        self.disabled = disabled
        self.onSubmit = onSubmit
        self.onDirtyChange = onDirtyChange
        _priority = State(initialValue: card.priority ?? -1)
        _estimate = State(initialValue: card.estimate ?? "")
        _plannedStart = State(initialValue: card.plannedStart ?? "")
        _plannedEnd = State(initialValue: card.plannedEnd ?? "")
        _dependencies = State(initialValue: card.dependsOn.joined(separator: ", "))
        _seen = State(initialValue: card)
    }

    var body: some View {
        let _ = RenderWatch.tick("PlanPlanningEditor", context: renderContext)
        VStack(alignment: .leading, spacing: Space.xs) {
            Text("PLANNING").font(.caption2).fontWeight(.semibold).foregroundStyle(.tertiary)
            HStack(spacing: Space.sm) {
                Picker("Priority", selection: $priority) {
                    Text("Unranked").tag(-1)
                    ForEach(0...5, id: \.self) { Text("P\($0)").tag($0) }
                    if let value = card.priority, !(-1...5).contains(value) {
                        Text("P\(value)").tag(value)
                    }
                }
                .onChange(of: priority) { value in
                    // Not for a value that merely mirrors a saved change (reconcile).
                    if value != (card.priority ?? -1) { onSubmit(.priority(value < 0 ? nil : value)) }
                }
                Picker("Size", selection: $estimate) {
                    Text("No size").tag("")
                    ForEach(["XS", "S", "M", "L", "XL"], id: \.self) { Text($0).tag($0) }
                }
                .onChange(of: estimate) { value in
                    if value != (card.estimate ?? "") { onSubmit(.estimate(value.isEmpty ? nil : value)) }
                }
            }
            .labelsHidden()
            HStack(spacing: Space.xs) {
                Image(systemName: "calendar.badge.clock").foregroundStyle(.secondary)
                TextField("Start YYYY-MM-DD", text: $plannedStart)
                    .onSubmit { onSubmit(.plannedStart(plannedStart.nilIfBlank)) }
                Text("→").foregroundStyle(.tertiary)
                TextField("End YYYY-MM-DD", text: $plannedEnd)
                    .onSubmit { onSubmit(.plannedEnd(plannedEnd.nilIfBlank)) }
            }
            .textFieldStyle(.roundedBorder)
            HStack(spacing: Space.xs) {
                Image(systemName: "arrow.triangle.branch").foregroundStyle(.secondary)
                TextField("Dependencies: Project@m-id, …", text: $dependencies)
                    .onSubmit { onSubmit(.dependencies(PlanDependencyInput.refs(from: dependencies))) }
                    .textFieldStyle(.roundedBorder)
            }
            if !card.dependencyIssues.isEmpty {
                VStack(alignment: .leading, spacing: 3) {
                    ForEach(card.dependencyIssues, id: \.self) { issue in
                        Label(issue, systemImage: "exclamationmark.triangle.fill")
                            .font(.caption2).foregroundStyle(StatusPalette.warn)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                .padding(Space.xs)
                .background(StatusPalette.warn.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.sm))
            } else if !card.dependsOn.isEmpty {
                Text("Blocked by \(card.dependsOn.joined(separator: ", "))")
                    .font(.caption2).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .disabled(disabled)
        .onChange(of: card) { _, new in
            let merged = PlanPlanningDraft.reconciled(
                current: .init(priority: priority, estimate: estimate, start: plannedStart,
                               end: plannedEnd, dependencies: dependencies),
                old: seen, new: new)
            seen = new
            if priority != merged.priority { priority = merged.priority }
            if estimate != merged.estimate { estimate = merged.estimate }
            if plannedStart != merged.start { plannedStart = merged.start }
            if plannedEnd != merged.end { plannedEnd = merged.end }
            if dependencies != merged.dependencies { dependencies = merged.dependencies }
        }
        .onChange(of: unsubmitted) { _, dirty in onDirtyChange(dirty) }
        .onDisappear { onDirtyChange(false) }
    }
}

/// The Mission's deadline in the Plan inspector (Mission m-3dcd3ddc): its own
/// due date, editable, plus the deadline it inherits from its Campaign and the
/// accountability state the Timeline colors it by.
private struct PlanDueEditor: View {
    let card: CommandemRoadmapBoard.Mission
    let disabled: Bool
    let now: Date
    let onSubmit: (PlanMutation) -> Void
    @State private var draft: String

    init(card: CommandemRoadmapBoard.Mission, disabled: Bool, now: Date,
         onSubmit: @escaping (PlanMutation) -> Void) {
        self.card = card
        self.disabled = disabled
        self.now = now
        self.onSubmit = onSubmit
        _draft = State(initialValue: card.due ?? "")
    }

    private var trimmed: String { draft.trimmingCharacters(in: .whitespacesAndNewlines) }
    private var valid: Bool { trimmed.isEmpty || PlanMutation.due(trimmed).isValid }

    var body: some View {
        let state = PlanDeadline.state(card, now: now)
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 6) {
                Text("DEADLINE").font(.caption2).fontWeight(.semibold).foregroundStyle(.tertiary)
                if state != .noDeadline {
                    Text(state.label).font(.caption2.weight(.semibold))
                        .foregroundStyle(PlanDeadlineTimelineView.color(state))
                }
            }
            HStack(spacing: Space.xs) {
                Image(systemName: "flag.checkered").foregroundStyle(.secondary)
                TextField("Due YYYY-MM-DD", text: $draft)
                    .textFieldStyle(.roundedBorder)
                    .onSubmit { submit() }
                    .accessibilityIdentifier("plan.inspector.due")
                if !(card.due ?? "").isEmpty {
                    Button("Clear") { draft = ""; submit() }.buttonStyle(.borderless).font(.caption)
                }
            }
            if !valid {
                Text("Use a real date in YYYY-MM-DD format.").font(.caption2).foregroundStyle(StatusPalette.bad)
            } else if (card.due ?? "").isEmpty, let inherited = card.campaignDue, !inherited.isEmpty {
                Text("Inherits \(inherited) from \(card.campaign ?? "its Campaign")")
                    .font(.caption2).foregroundStyle(.secondary)
            }
        }
        .disabled(disabled)
        .onChange(of: card.due) { old, new in
            // Take a saved change only when the field still shows the old value.
            if draft == (old ?? "") { draft = new ?? "" }
        }
    }

    private func submit() {
        guard valid, trimmed != (card.due ?? "") else { return }
        onSubmit(.due(trimmed.isEmpty ? nil : trimmed))
    }
}

private extension String {
    var nilIfBlank: String? {
        let value = trimmingCharacters(in: .whitespacesAndNewlines)
        return value.isEmpty ? nil : value
    }
}

func commandFailureDetail(_ result: CommandemExec.Result) -> String {
    let detail = result.combined.trimmingCharacters(in: .whitespacesAndNewlines)
    return detail.isEmpty ? "command exited \(result.exitCode)" : String(detail.prefix(180))
}

enum RoadmapSearchSelection {
    static func moving(_ current: Int, by delta: Int, count: Int) -> Int {
        guard count > 0 else { return 0 }
        return min(count - 1, max(0, current + delta))
    }
}

private struct RoadmapSearchKeyHandler: NSViewRepresentable {
    let onUp: () -> Void
    let onDown: () -> Void
    let onEscape: () -> Void

    func makeNSView(context: Context) -> KeyView {
        let view = KeyView()
        view.wire(onUp, onDown, onEscape)
        return view
    }

    func updateNSView(_ view: KeyView, context: Context) {
        view.wire(onUp, onDown, onEscape)
    }

    final class KeyView: NSView {
        private var onUp: (() -> Void)?
        private var onDown: (() -> Void)?
        private var onEscape: (() -> Void)?

        func wire(_ up: @escaping () -> Void, _ down: @escaping () -> Void,
                  _ escape: @escaping () -> Void) {
            onUp = up
            onDown = down
            onEscape = escape
        }

        override var acceptsFirstResponder: Bool { true }
        override func keyDown(with event: NSEvent) {
            switch event.keyCode {
            case 126: onUp?()
            case 125: onDown?()
            case 53: onEscape?()
            default: super.keyDown(with: event)
            }
        }
    }
}

// BoardColumn is one status lane: a header + its draggable cards + a drop zone.
private struct BoardColumn: View {
    let status: String
    let cards: [CommandemRoadmapBoard.Mission]
    let tasks: [String: [RoadmapTask]]
    let working: Bool
    let commentCount: (CommandemRoadmapBoard.Mission) -> Int?
    let onComment: (CommandemRoadmapBoard.Mission) -> Void
    let onDrop: (String) -> Void
    let onPromote: (CommandemRoadmapBoard.Mission) -> Void
    let onToggleTask: (CommandemRoadmapBoard.Mission, Int) -> Void
    var onTogglePin: (CommandemRoadmapBoard.Mission) -> Void = { _ in }
    var operationSelected: (CommandemRoadmapBoard.Mission) -> Bool = { _ in false }
    var onOperationSelection: ((CommandemRoadmapBoard.Mission, Bool) -> Void)? = nil
    @State private var targeted = false

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(spacing: 6) {
                Circle().fill(statusColor(status)).frame(width: 8, height: 8)
                Text(boardLabel(status)).font(.caption).fontWeight(.semibold)
                    .foregroundStyle(.secondary).kerning(0.5)
                Text("\(cards.count)").font(.caption2).foregroundStyle(.secondary)
                Spacer()
            }
            ScrollView {
                // LazyVStack: the "done" column accumulates every completed mission
                // across the whole fleet and grows without bound -- the same
                // unbounded-list-in-a-ScrollView shape that froze the RoadmapView
                // mission list (a plain VStack built + measured every card up front).
                // Materialize only the visible cards.
                LazyVStack(alignment: .leading, spacing: Space.sm) {
                    ForEach(cards) { card in
                        BoardCard(card: card, tasks: tasks[card.id] ?? [],
                                  commentCount: commentCount(card),
                                  onComment: { onComment(card) },
                                  onToggleTask: { t in onToggleTask(card, t) },
                                  onTogglePin: { onTogglePin(card) },
                                  operationSelected: operationSelected(card),
                                  onOperationSelection: onOperationSelection.map { action in
                                      { selected in action(card, selected) }
                                  })
                            .draggable(card.id)
                            .contextMenu {
                                // Context-menu builders are eager in SwiftUI;
                                // a text row avoids repeated SF Symbol a11y work.
                                Button(ConversationLanguage.comments) { onComment(card) }
                                Divider()
                                if (card.issue ?? 0) == 0 {
                                    Button { onPromote(card) } label: {
                                        Label("Create tracker issue",
                                              systemImage: ConversationLanguage.trackerIcon)
                                    }
                                } else {
                                    Label("Linked tracker #\(card.issue ?? 0)",
                                          systemImage: ConversationLanguage.trackerIcon)
                                }
                            }
                    }
                    if cards.isEmpty {
                        Text("-").font(.caption2).foregroundStyle(.tertiary)
                            .frame(maxWidth: .infinity, minHeight: 40)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .padding(Space.sm)
        .frame(maxWidth: .infinity, alignment: .topLeading)
        .background(
            RoundedRectangle(cornerRadius: Radius.md)
                .fill(targeted
                      ? Color.secondary.opacity(0.16)
                      : (Surface.elevated.color ?? Color.secondary.opacity(0.06)))
        )
        .overlay(
            RoundedRectangle(cornerRadius: Radius.md)
                .strokeBorder(statusColor(status).opacity(targeted ? 0.6 : 0.0), lineWidth: 1.5)
        )
        .dropDestination(for: String.self) { items, _ in
            guard let id = items.first else { return false }
            onDrop(id)
            return true
        } isTargeted: { targeted = $0 }
        .disabled(working)
    }
}

struct BoardCard: View {
    let card: CommandemRoadmapBoard.Mission
    // The mission's checklist (empty when the mission has none) + the toggle
    // action, which shells `roadmap <p> --set N --toggle-task T` upstream.
    var tasks: [RoadmapTask] = []
    var commentCount: Int? = nil
    var onComment: () -> Void = {}
    var onToggleTask: (Int) -> Void = { _ in }
    var onTogglePin: () -> Void = {}
    var operationSelected = false
    var onOperationSelection: ((Bool) -> Void)? = nil
    // WIDTH COMES FROM THE COLUMN, never from the card's own content.
    // Trigger: the integrator's 980pt render of 23-roadmap-board.png showed
    // the Now column's card wider than its column (title cut at "Roadmap P",
    // the #142 chip clipped, task rows cut mid-word). Mechanism: the chip
    // row was an HStack of fixedSize() chips whose summed ideal width
    // exceeded the ~105pt column, and a flexible frame reports a child that
    // is wider than the proposal at the CHILD's width, so the card (and the
    // LazyVStack above it) grew past the column and the column clipped it.
    // Fix: ClampedWidthLayout pins the card to the proposed width, the chip
    // row wraps (FlowLayout, each chip stays whole), and the title and task
    // rows truncate at the tail inside the card.
    var body: some View {
        ClampedWidthLayout { cardContent }
    }
    private var cardContent: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 4) {
                if let onOperationSelection {
                    OperationMissionToggle(card: card, selected: operationSelected,
                                           onSelect: onOperationSelection)
                }
                if card.pinned ?? false {
                    Image(systemName: "pin.fill").font(.caption2).foregroundStyle(Color.accentColor)
                        .help("Pinned")
                }
                Text(card.title).font(.callout).fontWeight(.medium)
                    .lineLimit(3).truncationMode(.tail)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            // A card is NARROW, so every chip declares lineLimit(1) + fixedSize
            // and the project name is the one element allowed to truncate. Left
            // to negotiate freely, SwiftUI wraps a name character-by-character
            // ("com-man-dem") and a date across three lines -- which is exactly
            // what shipped before this pass.
            HStack(spacing: 6) {
                Text(card.project).font(.caption2).foregroundStyle(.secondary)
                    .lineLimit(1).truncationMode(.tail)
                // The stored mission index -- the address `roadmap --set N` (and
                // "mission N" in conversation) refers to. An address, not a rank.
                Text("#\(card.index)").font(.caption2.monospacedDigit())
                    .foregroundStyle(.tertiary)
                    .lineLimit(1).fixedSize()
                Spacer(minLength: 0)
            }
            // The chips ride their OWN row. Four of them plus a project name
            // exceed a ~200pt card, and one row means either a name truncated
            // to "c…" or a date wrapped across three lines -- both shipped
            // before this pass. A card has vertical room; it has no horizontal
            // room.
            FlowLayout(spacing: 6) {
                if let total = card.tasksTotal, total > 0 {
                    Label("\(card.tasksDone ?? 0)/\(total)", systemImage: "checklist")
                        .font(.caption2).foregroundStyle(.secondary)
                        .lineLimit(1).fixedSize()
                        .help("\(card.tasksDone ?? 0) of \(total) tasks done")
                }
                if let issue = card.issue, issue > 0 {
                    Label("#\(issue)", systemImage: ConversationLanguage.trackerIcon)
                        .font(.caption2).foregroundStyle(StatusPalette.info)
                        .lineLimit(1).fixedSize()
                        .help("Linked tracker issue #\(issue)")
                }
                PlanCommentCountButton(count: commentCount, targetLabel: card.title,
                                   action: onComment)
                if let due = card.due, !due.isEmpty {
                    // Month-day only on the card; the tooltip carries the year,
                    // so nothing is lost by the compact form.
                    Label(shortDue(due), systemImage: "calendar")
                        .font(.caption2)
                        .foregroundStyle(dueIsOverdue(due) ? StatusPalette.bad : .secondary)
                        .lineLimit(1).fixedSize()
                        .help(dueIsOverdue(due) ? "Overdue (due \(due))" : "Due \(due)")
                }
                if card.step != nil {
                    Text(PlanBoardSteps.label(card.step)).font(.caption2).foregroundStyle(.secondary)
                        .lineLimit(1).fixedSize().help(PlanBoardSteps.help(card.step))
                }
                if let priority = card.priority {
                    Text("P\(priority)").font(.caption2.monospaced()).foregroundStyle(.secondary)
                        .lineLimit(1).fixedSize().help("Shared planning priority")
                }
                if let estimate = card.estimate, !estimate.isEmpty {
                    Text(estimate).font(.caption2.monospaced()).foregroundStyle(.secondary)
                        .lineLimit(1).fixedSize().help("Shared planning estimate")
                }
            }
            if let note = card.note, !note.isEmpty {
                Text(note).font(.caption2).foregroundStyle(.tertiary).lineLimit(2)
            }
            // Task progress as a BAR, not just a fraction: a board is scanned,
            // and a bar is read at a glance where "3/7" has to be parsed.
            if let total = card.tasksTotal, total > 0 {
                let frac = Double(card.tasksDone ?? 0) / Double(total)
                // Geometry-free, same reasoning as the pulse strip's bar: a
                // GeometryReader per CARD would put N width-readers into one
                // board's layout chain. scaleEffect draws it without asking.
                ZStack(alignment: .leading) {
                    Capsule().fill(Color.secondary.opacity(0.22))
                    Capsule().fill(statusColor(card.status))
                        .scaleEffect(x: max(0.02, frac), y: 1, anchor: .leading)
                }
                .frame(height: 4)
                .padding(.top, 2)
            }
            if !tasks.isEmpty {
                VStack(alignment: .leading, spacing: 2) {
                    ForEach(tasks.indices, id: \.self) { t in
                        let done = tasks[t].done ?? false
                        Button { onToggleTask(t + 1) } label: {
                            HStack(spacing: Space.xs) {
                                Image(systemName: done ? "checkmark.square.fill" : "square")
                                    .font(.caption2)
                                    .foregroundStyle(done ? StatusPalette.good : .secondary)
                                Text(tasks[t].title).font(.caption2)
                                    .strikethrough(done)
                                    .foregroundStyle(done ? .secondary : .primary)
                                    .lineLimit(1).truncationMode(.tail)
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                        }
                        .buttonStyle(.borderless)
                        .help(done ? "Mark not done" : "Mark done")
                    }
                }
                .padding(.top, 1)
            }
        }
        .padding(Space.sm)
        .padding(.leading, 4)   // clears the status stripe
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            ZStack(alignment: .leading) {
                RoundedRectangle(cornerRadius: Radius.sm)
                    .fill(Surface.elevated.color
                          ?? Color(nsColor: .textBackgroundColor).opacity(0.5))
                // A status stripe on the leading edge: the column already says
                // the status, but a board is read in diagonal sweeps and colour
                // survives that where a column header does not.
                RoundedRectangle(cornerRadius: 2)
                    .fill(statusColor(card.status))
                    .frame(width: 3)
                    .padding(.vertical, 4)
                RoundedRectangle(cornerRadius: Radius.sm)
                    .strokeBorder(Color.secondary.opacity(0.18), lineWidth: 1)
            }
        )
        .overlay(
            RoundedRectangle(cornerRadius: Radius.sm)
                .strokeBorder(.secondary.opacity(0.18))
        )
        .contextMenu {
            Button((card.pinned ?? false) ? "Unpin" : "Pin", action: onTogglePin)
        }
    }
}

struct PlanScenarioReviewSheet: View {
    let document: PlanScenarioDocument
    let missions: [CommandemRoadmapBoard.Mission]
    let working: Bool
    let onApply: () -> Void
    let onUndo: () -> Void
    let onDiscard: () -> Void
    @Environment(\.dismiss) private var dismiss

    private var reviews: [PlanScenarioReview] { document.reviews(against: missions) }
    private var undoReviews: [PlanScenarioReview] {
        PlanScenarioDocument(changes: document.undo).reviews(against: missions)
    }
    private var readyCount: Int { reviews.filter { $0.state == .ready }.count }
    private var undoReadyCount: Int { undoReviews.filter { $0.state == .ready }.count }
    private var conflictCount: Int {
        (reviews + undoReviews).filter { $0.state == .conflict || $0.state == .missing }.count
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            HStack {
                VStack(alignment: .leading, spacing: 3) {
                    Text("Scenario review").font(.title2.bold())
                    Text("Local draft · canonical roadmaps remain authoritative")
                        .font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                if working { ProgressView().controlSize(.small) }
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }

            HStack(spacing: Space.md) {
                Label("\(readyCount) ready", systemImage: "checkmark.circle")
                    .foregroundStyle(StatusPalette.good)
                Label("\(undoReadyCount) undoable", systemImage: "arrow.uturn.backward.circle")
                    .foregroundStyle(.secondary)
                Label("\(conflictCount) conflicted or missing", systemImage: "exclamationmark.triangle")
                    .foregroundStyle(conflictCount > 0 ? StatusPalette.warn : .secondary)
                Spacer()
            }
            .font(.caption)

            if reviews.isEmpty && undoReviews.isEmpty {
                ContentUnavailableCompat(
                    title: "No staged changes",
                    systemImage: "square.3.layers.3d",
                    description: "Enable the Scenario overlay in Plan, then edit planning fields.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: Space.sm) {
                        if !reviews.isEmpty {
                            reviewSection("Draft changes", reviews: reviews)
                        }
                        if !undoReviews.isEmpty {
                            reviewSection("Last apply · reverse changes", reviews: undoReviews)
                        }
                    }
                }
            }

            Divider()
            HStack {
                Button("Discard draft", role: .destructive, action: onDiscard)
                    .disabled(working || document.changes.isEmpty)
                Spacer()
                Button("Undo \(undoReadyCount) change\(undoReadyCount == 1 ? "" : "s")", action: onUndo)
                    .disabled(working || undoReadyCount == 0)
                Button("Apply \(readyCount) ready change\(readyCount == 1 ? "" : "s")", action: onApply)
                    .buttonStyle(.borderedProminent)
                    .disabled(working || readyCount == 0)
            }
        }
        .padding(Space.lg)
        .frame(minWidth: 620, idealWidth: 700, minHeight: 440, idealHeight: 540)
    }

    @ViewBuilder private func reviewSection(_ title: String,
                                             reviews: [PlanScenarioReview]) -> some View {
        Text(title).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
        ForEach(reviews) { review in
            VStack(alignment: .leading, spacing: 6) {
                HStack {
                    Text(review.change.missionRef).font(.caption.monospaced())
                        .foregroundStyle(.secondary)
                    Text(review.change.field.rawValue.replacingOccurrences(of: "_", with: " ").capitalized)
                        .font(.callout.weight(.semibold))
                    Spacer()
                    Text(review.state.rawValue.uppercased())
                        .font(.caption2.weight(.bold))
                        .foregroundStyle(reviewColor(review.state))
                }
                HStack(alignment: .firstTextBaseline, spacing: Space.sm) {
                    Text(review.change.before.display).foregroundStyle(.secondary).lineLimit(2)
                    Image(systemName: "arrow.right").foregroundStyle(.tertiary)
                    Text(review.change.after.display).lineLimit(2)
                }
                .font(.caption)
                if review.state == .conflict {
                    Text("The canonical value changed after this field was staged; this change will be skipped.")
                        .font(.caption2).foregroundStyle(StatusPalette.warn)
                } else if review.state == .missing {
                    Text("The durable Mission reference no longer resolves; it will not be retargeted.")
                        .font(.caption2).foregroundStyle(StatusPalette.bad)
                }
            }
            .padding(Space.sm)
            .background(Color.secondary.opacity(0.05),
                        in: RoundedRectangle(cornerRadius: Radius.md))
            .overlay(RoundedRectangle(cornerRadius: Radius.md)
                .strokeBorder(Color.secondary.opacity(0.12)))
        }
    }

    private func reviewColor(_ state: PlanScenarioReview.State) -> Color {
        switch state {
        case .ready: return StatusPalette.good
        case .alreadyApplied: return StatusPalette.info
        case .conflict: return StatusPalette.warn
        case .missing: return StatusPalette.bad
        }
    }
}

// Shared column labeling + coloring (file-private helpers for the board).
private func boardLabel(_ status: String) -> String {
    switch status {
    case "now": return "Now"
    case "next": return "Next"
    case "later": return "Later"
    case "done": return "Done"
    default: return status.capitalized
    }
}

private func gateTableLabel(_ readiness: String?) -> String {
    switch readiness ?? "missing" {
    case "preflighted": return "READY"
    case "needs_review": return "REVIEW"
    case "draft": return "DRAFT"
    case "stale": return "STALE"
    case "failed": return "FAILED"
    default: return "-"
    }
}

private func gateTableColor(_ readiness: String?) -> Color {
    switch readiness ?? "missing" {
    case "preflighted": return StatusPalette.good
    case "failed": return StatusPalette.bad
    case "needs_review", "draft", "stale": return StatusPalette.warn
    default: return .secondary
    }
}

/// "2026-08-01" -> "Aug 1". A board card has ~200pt of width and the year is
/// almost always the current one; the full date stays in the tooltip.
func shortDue(_ due: String) -> String {
    let parts = due.split(separator: "-")
    guard parts.count == 3, let m = Int(parts[1]), let d = Int(parts[2]),
          (1...12).contains(m) else { return due }
    let names = ["Jan", "Feb", "Mar", "Apr", "May", "Jun",
                 "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"]
    return "\(names[m - 1]) \(d)"
}

// Routes through the ONE shared MissionStatusPalette (AppTheme.swift,
// Mission m-fed79cd3) -- this file used to carry its own now=warn/
// next=info mapping, one of five mutually inconsistent per-view mappings
// the design doc's audit found (RoadmapLanes used the opposite pairing).
private func statusColor(_ status: String) -> Color {
    MissionStatusPalette.color(status)
}

// dueIsOverdue parses a YYYY-MM-DD mission date and reports whether it's before
// today (for the red-badge treatment).
private let dueDateFormatter: DateFormatter = {
    let f = DateFormatter()
    f.dateFormat = "yyyy-MM-dd"
    f.locale = Locale(identifier: "en_US_POSIX")
    return f
}()
private func dueIsOverdue(_ due: String) -> Bool {
    guard let d = dueDateFormatter.date(from: due) else { return false }
    return d < Calendar.current.startOfDay(for: Date())
}

// A native checkbox, independent of the row/card's inspector and drag actions.
struct OperationMissionToggle: View {
    let card: CommandemRoadmapBoard.Mission
    let selected: Bool
    var inspector = false
    let onSelect: (Bool) -> Void

    var body: some View {
        let item = OperationPlanSelection.item(for: card)
        Toggle("Select \(card.title) for Operation", isOn: Binding(
            get: { selected }, set: onSelect))
            .toggleStyle(.checkbox).labelsHidden()
            .accessibilityLabel("Select \(card.title) for Operation")
            .accessibilityIdentifier(item.map { (inspector ? "operation.inspector.select." : "operation.select.") + $0.ref }
                                     ?? "operation.unavailable.\(card.id)")
            .disabled(item == nil)
            .help(item == nil
                  ? "This Mission needs a stable ID and project root before it can be selected."
                  : "Include this Mission in an Operation preview. Nothing is queued or started.")
    }
}

/// Presentation only: intentional demo omissions are named once; real source
/// errors remain warnings, and ordinary Plan keeps every existing warning.
enum PlanDemoPresentation {
    static let notice = "Resources, account usage and comments are not available in this demo. Inbox excludes PR reviews. Seeded status is not a passed check."
    static func sourceErrors(_ errors: [String: String], demo: Bool) -> [String: String] {
        guard demo else { return errors }
        return errors.filter { key, value in
            if (key == "usage" || key == "resources") && value == "Not available in demo" { return false }
            if key == "inbox" && value == "PR reviews omitted from Plan; use commandem inbox to request PR reviews." { return false }
            return true
        }
    }
}

/// Step display for the Plan board: plain strings reusing the Roadmap pane's
/// own pieces (`missionStepTrackString`, `TrustGlyph.character`), so the two
/// surfaces cannot drift. Strings (not `missionProgressRun`'s colored
/// AttributedString) because the table renders one per row on every eval.
enum PlanBoardSteps {
    static let columnWidth: CGFloat = 62
    /// "●●●◦◦ ✓" style label; "-" when the card has no derived step (unknown,
    /// never a fabricated step 0).
    static func label(_ step: MissionStepJSON?) -> String {
        guard let step else { return "-" }
        let (shape, _) = TrustGlyph.forState(step.trust_state, trust: step.trust, approved: step.check_approved ?? false)
        return RoadmapView.missionStepTrackString(step.step_index) + " " + TrustGlyph.character(for: shape)
    }
    /// False only when there ARE cards and none carries a step.
    static func available(in cards: [CommandemRoadmapBoard.Mission]) -> Bool {
        cards.isEmpty || cards.contains { $0.step != nil }
    }
    static func help(_ step: MissionStepJSON?) -> String {
        guard let step else { return "No step evidence computed for this Mission" }
        let text = TrustGlyph.hoverText(label: step.trust_label, knownBy: step.known_by, fallback: step.why)
        return text.isEmpty ? "Step: \(step.step)" : text
    }
}

/// Proposes its own proposed width to its one child and reports exactly that
/// width, so a child whose ideal width is larger (a fixedSize chip, a long
/// unbreakable word) can never widen the container. Used by BoardCard so a
/// card's width always comes from its column.
struct ClampedWidthLayout: Layout {
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let child = subviews.first else { return .zero }
        let size = child.sizeThatFits(proposal)
        if let w = proposal.width, w.isFinite { return CGSize(width: w, height: size.height) }
        return size
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, anchor: .topLeading,
                              proposal: ProposedViewSize(width: bounds.width, height: bounds.height))
    }
}
