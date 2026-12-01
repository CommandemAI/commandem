import AppKit
import SwiftUI
import UniformTypeIdentifiers

// HH:mm:ss formatter for the connection-status line. Hoisted to
// file-level to avoid allocating a new DateFormatter every sidebar
// body evaluation (~every 3s stream tick).
private let connectionTimeFmt: DateFormatter = {
    let f = DateFormatter()
    f.dateFormat = "HH:mm:ss"
    return f
}()

// CommandemWindowView is the full window shell (roadmap 16b) - the
// richer sibling of the menubar, not a replacement. GitHub-Desktop
// layout: a project sidebar (live from the same CommandemModel the
// stream feeds) and a per-project detail with three tabs: Chat (live
// `commandem chat`), History (read-only `commandem sessions`), Actions
// (the existing dispatch verbs). Still a pure renderer - every bit of
// logic is a `commandem` subprocess away in the Go core.
// HiddenProjects is the window-local "hidden from the list" set,
// persisted in UserDefaults (a view preference, not project state -
// non-destructive, unlike `commandem remove`). Shared by the sidebar
// filter and the Actions "Manage" toggle via @AppStorage reactivity.
// isSnapshotting reports whether the app is running under
// POLARIS_SNAPSHOT (Snapshot.swift's render-then-exit harness).
// Used to gate side-effecting onAppear/onDisappear/onChange
// modifiers in views the snapshot tool exercises, so a snapshot
// render doesn't fight the harness (NSApp activation policy
// flips, dock badge mutations, ChatRegistry process spawns).
var isSnapshotting: Bool {
    ProcessInfo.processInfo.commandemEnv("SNAPSHOT")
        .map { !$0.isEmpty } ?? false
}

/// ProjectPrefs migrates the app-side, NAME-KEYED UserDefaults when a project
/// is renamed.
///
/// The Go `rename` verb updates the registry entry, its group memberships and
/// ack/snooze state -- but pins, hides, home order and the last-selection keys
/// live ONLY in the menubar's UserDefaults, keyed by the project's NAME. So a
/// rename silently unpinned the project and dropped its hide/order state with
/// it (owner report 2026-08-11). rename.go had carried this as a known gap in
/// a source comment ("pins/hide (menubar-only @AppStorage) don't carry over")
/// -- documenting a bug is not fixing it.
///
/// Order is PRESERVED, because homeOrder is a sequence rather than a set and
/// the HiddenProjects serializer sorts. A rename ONTO a name already in a list
/// de-duplicates instead of leaving the project listed twice.
enum ProjectPrefs {
    /// Newline-delimited lists whose elements are project names.
    static let listKeys = ["commandem.pinnedProjects", "commandem.hiddenProjects",
                           "commandem.homeHidden", "commandem.homeOrder"]
    /// Keys whose entire value is a single project name.
    static let scalarKeys = ["commandem.lastProject", "commandem.lastSecondary",
                             "commandem.lastSelection"]
    /// Per-project pref namespaces keyed `<prefix><project>`. A rename must
    /// carry these to the new name or the renamed project's chat comes up
    /// UNCONFIGURED -- default mode/model/session-pick/draft, no last-read
    /// marker, default view (owner report 2026-08-22: "after renaming a
    /// project it didn't work automatically"). Kept in sync with the key(_:)
    /// helpers in ChatPrefs.swift.
    static let perProjectPrefixes = [
        "commandem.chatMode.", "commandem.chatModel.", "commandem.chatEffort.",
        "commandem.chatModel.codex.", "commandem.chatModel.gemini.",
        "commandem.chatAgent.", "commandem.chatPick.", "commandem.chatDraft.",
        "commandem.chatLastRead.", "commandem.chatAutoContinue.",
        "commandem.defaultView.", "commandem.roadmapSort.",
    ]

    static func rename(from old: String, to new: String,
                       in defaults: UserDefaults = TestPrefsOverride.defaults) {
        guard old != new, !old.isEmpty, !new.isEmpty else { return }
        for key in listKeys {
            guard let raw = defaults.string(forKey: key), !raw.isEmpty else { continue }
            var seen = Set<String>()
            let items = raw.split(separator: "\n").map(String.init)
                .map { $0 == old ? new : $0 }
                .filter { seen.insert($0).inserted }
            defaults.set(items.joined(separator: "\n"), forKey: key)
        }
        for key in scalarKeys where defaults.string(forKey: key) == old {
            defaults.set(new, forKey: key)
        }
        // Move each per-project pref from <prefix>old to <prefix>new. object(_:)
        // preserves the value's type (String/Int/Bool/Data); a value already at
        // the new key (a re-created project) is overwritten by the carried one.
        for prefix in perProjectPrefixes {
            let oldKey = prefix + old, newKey = prefix + new
            if let v = defaults.object(forKey: oldKey) {
                defaults.set(v, forKey: newKey)
                defaults.removeObject(forKey: oldKey)
            }
        }
    }
}

enum HiddenProjects {
    // Memoized PER RAW STRING: the sidebar List content reads the hidden and
    // pinned sets several times per window body eval, re-splitting the same
    // @AppStorage strings each time (visible in the 2026-07-26 hang capture
    // as StringProtocol._split under the List builder). The first cut was a
    // ONE-slot cache -- which the very next stall sample showed thrashing at
    // a 100% miss rate, because hidden and pinned are two different strings
    // read alternately. A tiny dictionary keyed by the raw string serves
    // both; it is cleared past a small bound so stale raws can't accumulate.
    // Main-thread only (body + action paths).
    private static var parsedCache: [String: Set<String>] = [:]
    static func parse(_ raw: String) -> Set<String> {
        if let hit = parsedCache[raw] { return hit }
        let parsed = Set(raw.split(separator: "\n").map(String.init))
        if parsedCache.count > 8 { parsedCache.removeAll(keepingCapacity: true) }
        parsedCache[raw] = parsed
        return parsed
    }
    static func serialize(_ s: Set<String>) -> String {
        s.sorted().joined(separator: "\n")
    }
}

// groupProjectsByTag groups an array of projects by their tags field.
// Projects with no tags (nil or empty) land in "Untagged". A project
// with multiple tags appears in each. Sections are alphabetical with
// "Untagged" forced last; projects within each section sorted by name.
func groupProjectsByTag(_ projects: [CommandemProject]) -> [(tag: String, projects: [CommandemProject])] {
    var byTag: [String: [CommandemProject]] = [:]
    for p in projects {
        let tags = p.tags ?? []
        if tags.isEmpty {
            byTag["Untagged", default: []].append(p)
        } else {
            for t in tags {
                byTag[t, default: []].append(p)
            }
        }
    }
    return byTag.sorted { a, b in
        if a.key == "Untagged" { return false }
        if b.key == "Untagged" { return true }
        return a.key.localizedCaseInsensitiveCompare(b.key) == .orderedAscending
    }.map { (tag: $0.key, projects: $0.value.sorted {
        $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending
    }) }
}

// groupProjectsByGroup sections projects by their first-class group
// (single-parent, so each project appears once). Ungrouped projects land
// in "Ungrouped", forced last; sections and members sort by name.
func groupProjectsByGroup(
    _ projects: [CommandemProject],
    groupFor: (CommandemProject) -> String? = { $0.group }
) -> [(group: String, projects: [CommandemProject])] {
    var byGroup: [String: [CommandemProject]] = [:]
    for p in projects {
        let raw = groupFor(p)
        let g = (raw?.isEmpty == false) ? raw! : "Ungrouped"
        byGroup[g, default: []].append(p)
    }
    return byGroup.sorted { a, b in
        if a.key == "Ungrouped" { return false }
        if b.key == "Ungrouped" { return true }
        return a.key.localizedCaseInsensitiveCompare(b.key) == .orderedAscending
    }.map { (group: $0.key, projects: $0.value.sorted {
        $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending
    }) }
}

/// Chooses the pane that owns a Mission link selected in chat.
///
/// This stays pure because the failure was a routing decision: a link selected
/// in the primary chat used to switch that same pane even while a Roadmap was
/// already visible beside it. The caller performs the chosen mutation and
/// writes the reference to the project's shared focus mailbox.
enum RoadmapLinkPane: Equatable {
    case primary, secondary, companion
}

enum RoadmapLinkRouting {
    static func destination(sourceIsSecondary: Bool,
                            primaryRoadmapVisible: Bool,
                            secondaryRoadmapVisible: Bool,
                            fullCompanionVisible: Bool) -> RoadmapLinkPane {
        // Prefer an explicit visible pane. The source cannot itself be both a
        // Chat and a Roadmap, but keeping the ordering deterministic makes the
        // helper safe for restoration's transient overlap frames too.
        if sourceIsSecondary {
            if primaryRoadmapVisible { return .primary }
            if secondaryRoadmapVisible { return .secondary }
        } else {
            if secondaryRoadmapVisible { return .secondary }
            if primaryRoadmapVisible { return .primary }
        }
        if fullCompanionVisible { return .companion }
        return sourceIsSecondary ? .secondary : .primary
    }
}

struct CommandemWindowView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    init(model: CommandemModel, preferences: WindowPreferences? = nil) {
        self.model = model
        _windowPreferences = State(initialValue: preferences ?? WindowPreferences())
    }
    // App-lifetime singleton so a live chat survives project switches
    // AND so app-termination (AppDelegate) can stop every chat. Not
    // observed (it isn't @Published; views observe their CommandemChat).
    private let chatRegistry = ChatRegistry.shared
    // @SceneStorage persists the selected project per window scene and restores
    // it on relaunch, so reopening the app lands you back on the project you
    // were viewing (the tab is restored separately via ProjectViewState's
    // commandem.lastTab). Replaces a plain @State, which reset to nil every launch.
    @SceneStorage("commandem.selectedProject") private var selection: String?
    /// The Admiral side panel (open, pinned, width), remembered per window.
    @StateObject private var admiralPanel = AdmiralPanelState()
#if DEBUG
    // Stable installed-owner token for shared app-driver migration slice 2.
    @State private var guidedAppTestDriverGeneration = UUID()
#endif

    // One per-property observable boundary for the main window's persisted
    // preferences. Dotted @AppStorage keys globally invalidate their owner on
    // every defaults write; WindowPreferences compares first and publishes only
    // the key that actually changed.
    @State private var windowPreferences = WindowPreferences()
    /// This window's own NSWindow, so a one-shot window command runs only in
    /// the window the user is working in (WindowCommandRoute).
    @State private var windowHandle = WindowHandle()

    private var lastSelectionRaw: String {
        get { windowPreferences.lastSelectionRaw }
        nonmutating set { windowPreferences.lastSelectionRaw = newValue }
    }
    private var sidebarSingleClick: String {
        get { windowPreferences.sidebarSingleClick }
        nonmutating set { windowPreferences.sidebarSingleClick = newValue }
    }
    private var sidebarDoubleClick: String {
        get { windowPreferences.sidebarDoubleClick }
        nonmutating set { windowPreferences.sidebarDoubleClick = newValue }
    }
    private var lastSecondaryRaw: String {
        get { windowPreferences.lastSecondaryRaw }
        nonmutating set { windowPreferences.lastSecondaryRaw = newValue }
    }
    private var roadmapCompanionHidden: Bool {
        get { windowPreferences.roadmapCompanionHidden }
        nonmutating set { windowPreferences.roadmapCompanionHidden = newValue }
    }
    private var companionExpectedRaw: String {
        get { windowPreferences.companionExpectedRaw }
        nonmutating set { windowPreferences.companionExpectedRaw = newValue }
    }
    private var sidebarCollapsed: Bool {
        get { windowPreferences.sidebarCollapsed }
        nonmutating set { windowPreferences.sidebarCollapsed = newValue }
    }
    private var dualPaneDefault: Bool {
        get { windowPreferences.dualPaneDefault }
        nonmutating set { windowPreferences.dualPaneDefault = newValue }
    }
    private var simpleLayoutPref: Bool {
        get { windowPreferences.simpleLayoutPref }
        nonmutating set { windowPreferences.simpleLayoutPref = newValue }
    }
    private var defaultSecondPane: String {
        get { windowPreferences.defaultSecondPane }
        nonmutating set { windowPreferences.defaultSecondPane = newValue }
    }
    private var hiddenRaw: String {
        get { windowPreferences.hiddenRaw }
        nonmutating set { windowPreferences.hiddenRaw = newValue }
    }
    private var lastProject: String {
        get { windowPreferences.lastProject }
        nonmutating set { windowPreferences.lastProject = newValue }
    }
    private var pinnedRaw: String {
        get { windowPreferences.pinnedRaw }
        nonmutating set { windowPreferences.pinnedRaw = newValue }
    }
    private var sortRaw: String {
        get { windowPreferences.sortRaw }
        nonmutating set { windowPreferences.sortRaw = newValue }
    }
    private var sidebarStatusRaw: String {
        get { windowPreferences.sidebarStatusRaw }
        nonmutating set { windowPreferences.sidebarStatusRaw = newValue }
    }
    private var sidebarGroup: String {
        get { windowPreferences.sidebarGroup }
        nonmutating set { windowPreferences.sidebarGroup = newValue }
    }
    private var sidebarShowInfra: Bool {
        get { windowPreferences.sidebarShowInfra }
        nonmutating set { windowPreferences.sidebarShowInfra = newValue }
    }
    private var paneSplit: Double {
        get { windowPreferences.paneSplit }
        nonmutating set { windowPreferences.paneSplit = newValue }
    }
    private var paneSplitVertical: Bool {
        get { windowPreferences.paneSplitVertical }
        nonmutating set { windowPreferences.paneSplitVertical = newValue }
    }
    private var focusGroup: String {
        get { windowPreferences.focusGroup }
        nonmutating set { windowPreferences.focusGroup = newValue }
    }
    private var hostAccentName: String {
        get { windowPreferences.hostAccentName }
        nonmutating set { windowPreferences.hostAccentName = newValue }
    }
    @ThemeGeneration private var hostThemeGen

    private func preferenceBinding<Value>(_ keyPath: ReferenceWritableKeyPath<WindowPreferences, Value>) -> Binding<Value> {
        Binding(get: { windowPreferences[keyPath: keyPath] },
                set: { windowPreferences[keyPath: keyPath] = $0 })
    }

    /// Every project in the order the sidebar PAINTS them, flattened across
    /// whatever grouping is active. Arrow navigation has to follow what the
    /// eye sees, not the unsorted model order -- otherwise "next" jumps
    /// somewhere arbitrary.
    private var sidebarOrder: [String] {
        if filter == .attention {
            return arrange(sidebarNeedsYouProjection.projects, dropPinned: false).map(\.name)
        }
        switch sidebarGroup {
        case "tags":
            return tagGroupedProjects.flatMap { $0.projects }.map { $0.name }
        case "groups":
            return groupGroupedProjects.flatMap { $0.projects }.map { $0.name }
        default:
            // Status grouping renders pinned + smart groups + buckets inline
            // rather than through a single property, so mirror the visible +
            // arranged order the rows themselves use.
            return arrange(visible(model.projects), dropPinned: false).map { $0.name }
        }
    }

    /// Move the selection by `delta` within the painted order.
    ///
    /// Commandem is keyboard-first with 40+ projects and had NO way to move
    /// between them from the keyboard: Cmd-1..9 switches TABS within a
    /// project, and the palette (Cmd-K) requires typing a name. Stepping
    /// through the list is the one motion a sidebar should always support.
    ///
    /// Deliberately does NOT wrap. Wrapping from the last project back to the
    /// first is disorienting in a grouped list -- you lose your place in the
    /// section you were reading.
    private func stepSelection(_ delta: Int) {
        model.cancelCreatedProjectOpen()
        let order = sidebarOrder
        guard !order.isEmpty else { return }
        guard let cur = selection, let i = order.firstIndex(of: cur) else {
            selection = order.first
            return
        }
        let next = i + delta
        guard next >= 0, next < order.count else { return }
        selection = order[next]
    }
    private func gestureProjectAvailable(_ project: String, secondary: Bool, delta: Int) -> Bool {
        let current: String?
        if secondary { if case .project(let name)? = secondaryContent { current = name } else { current = nil } }
        else { current = selection }
        guard current == project, let index = sidebarOrder.firstIndex(of: project) else { return false }
        return sidebarOrder.indices.contains(index + delta)
    }
    private func gestureStepProject(_ project: String, secondary: Bool, delta: Int) {
        guard gestureProjectAvailable(project, secondary: secondary, delta: delta),
              let index = sidebarOrder.firstIndex(of: project) else { return }
        let pane = ChatRegistry.storageKey(for: project, secondary: secondary)
        guard ComposerFlushRegistry.flushSelectedChatTab(inPane: pane) else { return }
        if secondary { secondaryContent = .project(sidebarOrder[index + delta]); secondPaneFollowsSelection = false }
        else { stepSelection(delta) }
    }
    // SceneStorage only restores when macOS scene-restoration fires, and it
    // reliably DOESN'T for a menubar app relaunched programmatically (the
    // update/relaunch flow) -- selection came back nil and launch landed on
    // the no-project home instead of where you left off. This AppStorage
    // mirror is the fallback restore (applied in restoreOrDefaultPanes once
    // projects load), completing resume-like-last-session together with chat
    // auto-resume + composer focus. Home stays one click away.
    // Sidebar click actions (Settings -> Layout). "open" = select only, keep the
    // project's last-used tab; a tab name jumps there; "sidebar-files" turns the
    // SIDEBAR into the selected project's file browser (files open in the second
    // pane). Single-click stays "open" (a click just selects). Double-click
    // defaults to "sidebar-files" -- the owner asked for double-click to make the
    // sidebar the project's files menu (2026-08-28), which is what "open its
    // files view" meant (NOT the detail Files tab, the earlier misread). Both
    // declarations of a key MUST share this default (SettingsWindow mirrors it).
    @State private var dropTargeted = false
    // Secondary pane: when non-nil, the detail area splits horizontally
    // and renders the secondary project alongside the primary. The
    // chat registry feeds both panes the same way, so a live chat in
    // the secondary survives split-toggle (closing the pane and re-
    // opening it preserves transcript+session). This is the "two
    // VS Code windows visible at once" replacement -- not unlimited
    // panes (which would compete for vertical space), just one extra.
    // The second pane's content: a project (its detail view) or a standalone
    // image preview (PaneContent). Phase 2 generalized this from a bare project
    // name so panes can host review artifacts, not just project tabs.
    @State private var secondaryContent: PaneContent?
    @State private var secondaryPreview = SecondaryPanePreview()
    // Does the second pane FOLLOW the sidebar selection, or is it PINNED to a
    // specific project? A COMPANION (the roadmap/diff split of the project you
    // are viewing) follows -- switch projects and it re-points, carrying its
    // tab. An explicit cross-project PIN (you chose a DIFFERENT project via the
    // pane's switcher or "Open in second pane") must NOT follow, or the moment
    // the two panes coincide on a project the right pane mirrors the left
    // forever ("same chat twice", owner report 2026-08-29). Default true (the
    // companion case); set false wherever the user names a specific project.
    @State private var secondPaneFollowsSelection = true
    // Persisted encoding of secondaryContent so the exact 2nd-pane composition
    // survives a relaunch (restored once projects load; see restoreSecondaryContent).
    // Saved Views are complete project/pane configurations. The legacy
    // saveWorkspace command ID remains compatible with user key bindings;
    // purpose-scoped project-set Workspaces are a different feature.
    @State private var workspaceNamePrompt = false
    @State private var workspaceName = ""
    @StateObject private var savedViews = ProjectSavedViewsStore.shared
    @State private var showSavedViews = false
    @State private var defaultConsideredProject: String?
    @State private var savedViewApplyRequest = UUID()
    // Guards the one-time session restore so it doesn't fight the user afterward.
    @State private var didRestoreSession = false
    // When the second pane is otherwise free, it defaults to the selected
    // project's roadmap (the "featured prominently if it's not being used"
    // companion). Dismissable via the roadmap pane's × or the title-bar map
    // toggle; an explicit secondaryContent always wins. PERSISTED, so a dismissed
    // companion (single-pane layout) is restored on relaunch too.
    // The project whose roadmap companion was LIVE last time this window ran
    // ("" = none). Written when launch settles and on selection changes (never
    // per keystroke); read at the NEXT launch to predict the split geometry
    // before any stream data exists. See LaunchPaneReservation.
    // First-frame split reservation: latched at init from prefs alone, so the
    // window paints its FINAL one-vs-two-pane geometry on frame 1 instead of
    // visibly re-splitting when the companion mounts at launch-settle (+4s) or
    // a pin restores at first snapshot. While set, the second slot shows a
    // cheap ghost; the settle task clears it (the real pane has arrived by
    // then, or the prediction was wrong and the pane collapses -- the rare
    // reverse of the common jump). The perf latch (launchSettled) is untouched:
    // the companion still mounts at the same protected time.
    @State private var launchReserveSecondPane = LaunchPaneReservation.expect(defaults: TestPrefsOverride.defaults)
    // Cache of "does the selected project have a polaris.toml" so the
    // roadmapCompanionProject body-property is syscall-free on every re-render.
    // Refreshed only when the selection changes (refreshCompanionToml), not per
    // render -- a FileManager.fileExists in a hot view body was an anti-pattern.
    @State private var companionTomlName: String?
    @State private var companionTomlExists = false
    // Sidebar density, driven by a button in our own top bar (the automatic
    // NavigationSplitView toggle is hidden -- it rendered as its own stray row).
    // PERSISTED across relaunch. The compact state keeps a narrow avatar/status
    // rail visible instead of removing project navigation altogether; that rail
    // is the low-risk foundation for the activity destinations in phase 109.
    // Default the window to two panes: on launch (per session) the second pane
    // opens on the current project's Diff -- the review split -- unless the user
    // turned it off or already has a second pane. Toggle lives in the View menu.
    /// SIMPLE LAYOUT (phase 169): flatten the detail area to a single pane.
    /// Default OFF; COMMANDEM_SIMPLE_LAYOUT=1 forces it on (the env wins, so
    /// the owner can get relief without touching Settings, and a field bisect
    /// can be armed from a launch command). See detailPanes.
    private var simpleLayout: Bool {
        if ProcessInfo.processInfo.commandemEnv("SIMPLE_LAYOUT") == "1" { return true }
        return simpleLayoutPref
    }
    // What the auto-opened second pane shows by default: "project" (the current
    // project's normal detail pane with its own toolbar/tab state), "roadmap"
    // (the tab-less companion), "diff" (the review split), or "none".
    @State private var didDefaultPanes = false
    @State private var showingAdd = false
    @State private var showingImportFolder = false
    @State private var showGuidedNew = false
    @State private var showHidden = false
    @State private var removeTarget: String?
    // "Rename…" from a row: the project being renamed + the in-progress new name.
    // nil project = alert dismissed. "Properties…" opens an info sheet by name.
    @State private var renameTarget: String?
    @State private var renameText = ""
    @State private var propertiesTarget: String?
    // "Change icon…": the project whose avatar emoji is being set + the entry.
    @State private var iconTarget: String?
    @State private var iconText = ""
    // "New group…" from a row: the project to add to the group being
    // named, and the in-progress name. nil project = alert dismissed.
    @State private var newGroupProject: String?
    @State private var newGroupName = ""
    @State private var search = ""
    // Home: the command center shown as an elevated SUPER-PANE over the detail
    // (the dual panes), with the sidebar still visible. Toggled by the title-bar
    // home button; overlays detailPanes so the panes dim beneath it.
    @State private var homeActive = false
    // Week is a sibling super-pane over the project panes. It is opened from
    // Home/the command palette/more menu, without adding permanent titlebar
    // chrome for a flow used a few times each week.
    @State private var weekActive = false
    // Settings as an elevated SUPER-PANE (like the command center), instead of
    // the cramped separate Settings window -- far more room to edit.
    @State private var settingsActive = false
    // One-shot: default the launch view to home exactly once, so an onAppear
    // re-fire (scene re-eval / occlusion) can't reopen home after you closed it.
    @State private var didDefaultHome = false
    // When the window appeared: state flips within the first seconds are
    // launch restoration (not user actions) and skip animations.
    @State private var appearedAt = Date()
    @State private var showPalette = false
    @Environment(\.openSettings) private var openSettings
    @State private var showProfileManager = false
    // Harness-only (LiveSnapshot): opens the Profiles window straight to
    // Personas with the Agent Builder sheet already presented, so a scripted
    // live capture reaches that new window-level overlay in one hop instead
    // of synthesizing clicks through two nested sheets.
    @State private var profileManagerAutoOpenBuilder = false
    @State private var showLoadoutManager = false
    @State private var showSquadronLaunch = false
    @State private var showChangelog = false
    @State private var showQuickOpen = false
    @State private var monitorInitialScope: CommandemMonitor.Scope? = nil
    /// Bumped on every request to open Monitor so an already-open one applies the new scope.
    @State private var monitorScopeRequest = 0
    /// Where the open Replay was launched from (its back control), or nil.
    @State private var replayReturn: ReplayReturn? = nil
    @State private var receiptsInitialPeriod: ReceiptReportPeriod = .sevenDays
    @State private var replayRunID: String?
    @State private var replayCompareRunID: String?
    @State private var contextOwner: String?
    @State private var contextTurn: Int?
    // NeedsYouView (owner decision 2026-10-28, Option C) replaces the
    // former three independent surfaces -- the Notifications super-pane
    // (the old `notifCenterActive`), the Approvals sheet (the old
    // `showApprovals`), and the Inbox sheet (the old `showInbox`) -- with
    // ONE super-pane over the panes (like Home/Settings), hosting all
    // three as tabs. See docs/design-needs-you-view.md in this workbench
    // for the affordance ledger (what each old surface offered and where
    // it lives now).
    @State private var needsYouActive = false
    @State private var needsYouTab: NeedsYouTab = .approvals
    private var notificationCount: Int {
        model.notificationCount
    }
    // needsYouBadgeCount: the ONE titlebar/overflow-menu/Home badge number
    // (NeedsYouCount.badge's doc comment has the full trigger/mechanism).
    private var needsYouBadgeCount: Int { model.needsYouBadgeCount }
    @State private var initialReviewID: String?
    // Working views presented as a main-window SUPER-PANE (SuperPane.swift).
    @State private var workPane: WorkPane?
    @State private var workPaneHost = WorkPaneHost()
    @State private var matrixPaneActions = MatrixPaneActions()
    @State private var receiptsInitialFilter = ""
    /// True when Run Reports was opened for ONE run (a finished-run notification),
    /// so an empty result can say "not written yet" rather than "no match".
    @State private var receiptsFocusedRun = false
    /// Bumped on every open so re-opening for the SAME run while the pane is up
    /// remounts the report and reloads it (the receipt may have landed since).
    @State private var receiptsOpenCount = 0
    @State private var usageInitialProject: String?
    @State private var usageOpenCount = 0
    @State private var receiptsInitialDebrief: String?
    @State private var showCreateGroup = false
    // Bulk "Select" mode: rows become checkable, a bulk action bar acts
    // on the set. Kept separate from the single navigation selection so
    // the detail pane / chat machinery is untouched.
    @State private var selectMode = false
    @State private var bulkSelected: Set<String> = []
    // Shift-click range anchor: the last row plain- or Cmd-clicked.
    @State private var multiAnchor: String?
    // Group-reorder drag feedback. A reference in @State on purpose: only the
    // header and row-drop leaves observe it, never this body.
    @State private var groupDrag = SidebarGroupDragModel()
    @State private var showBulkTask = false
    @State private var bulkTaskText = ""
    @State private var createGroupPreselect: Set<String> = []
    @State private var showManageGroups = false
    // Hand off a task from one project to another (rowMenu "Hand off to").
    @State private var showHandoff = false
    @State private var handoffFrom = ""
    @State private var handoffTo = ""
    @State private var handoffTask = ""
    // Tag editor: the project whose tags are being edited (nil = closed)
    // and the in-progress comma-separated text.
    @State private var tagEditProject: String?
    @State private var tagEditText = ""
    @State private var filter: SidebarFilter = .all
    // What the sidebar row's status line shows: "action" (last performed
    // action + recency), "recency", "git" (the legacy ahead/behind/dirty), or
    // "branch". User-chosen via Sidebar options -> Row status.
    /// Settings > Sidebar: show agent workbenches and research fixtures as
    /// ordinary rows (default off -- see SidebarTree.rowHidden).
    // The VS Code-style activity destination. Persisted manually (rather than
    // another @AppStorage subscription on this expensive window body) whenever
    // the user selects an icon. `sidebarCollapsed` owns panel visibility; the
    // destination remains selected while the compact rail is showing.
    @State private var sidebarActivity = SidebarActivityPrefs.current
    // Persisted divider fraction for the two detail panes (first pane's share):
    // defaults to an even 50/50 split and remembers a resize.
    // Pane-split orientation preference: false = side by side (default, vertical
    // divider), true = stacked top/bottom (horizontal divider). Toggle lives in
    // the title bar's "more" menu.
    // Single-group focus: when non-empty, the sidebar shows only this
    // group's projects (across every sidebar mode). "" = all groups.
    // Customizable keyboard shortcuts (acting on the selected project) are read
    // from UserDefaults DIRECTLY at the use site, NOT via a stored property:
    // keybindings change rarely, so they must not subscribe this window's
    // expensive body to every global defaults write (the stored-pref budget;
    // 2026-08-19 chatLastRead incident). A rebind takes effect on the next
    // natural body eval, which is fine for a shortcut. Keys mirror
    // KeyBindingsPrefs.storeKey(...).
    @State private var showShortcuts = false
    @State private var showHelp = false

    enum SidebarFilter: String, CaseIterable {
        case all = "All", attention = "Attention", active = "Active"
    }

    private var hidden: Set<String> { HiddenProjects.parse(hiddenRaw) }
    private var pinned: Set<String> { HiddenProjects.parse(pinnedRaw) }

    private func setPinned(_ name: String, _ on: Bool) {
        var s = pinned
        if on { s.insert(name) } else { s.remove(name) }
        pinnedRaw = HiddenProjects.serialize(s)
    }

    // applyDefaultPanesIfNeeded opens the second pane once per session when the
    // two-pane default is on. The content follows the defaultSecondPane pref:
    //   - "project": the current project's normal detail view with its own
    //     toolbar and independent tab selection.
    //   - "roadmap": leave secondaryContent nil so the roadmap companion fills
    //     the free pane (project detail + its roadmap). Falls back to the Diff
    //     review split only when the project has no roadmap (no polaris.toml).
    //   - "diff": the review split (project detail + its Diff).
    //   - "none": don't auto-open.
    // Guarded so it fires once and never fights the user after they close a pane.
    private func applyDefaultPanesIfNeeded() {
        guard dualPaneDefault, !didDefaultPanes,
              secondaryContent == nil, let sel = selection else { return }
        didDefaultPanes = true
        switch defaultSecondPane {
        case "none":
            return
        case "diff":
            openDiffReviewSplit(sel)
        case "project":
            prepareFollowingPane(sel)
            secondPaneFollowsSelection = true
            // A FULL second detail view of the same project -- with its OWN tab
            // strip -- so the right pane can show any view (Files/Diff/Roadmap/
            // Board) independently of the left. This is the tabbed right pane the
            // owner remembered; the roadmap companion has no tab strip.
            secondaryContent = .project(sel)
        default: // "roadmap"
            // roadmapCompanionProject is non-nil iff sel has a polaris.toml; when
            // it does, leaving secondaryContent nil lets detailPanes show the
            // roadmap companion. Otherwise fall back to the review split.
            // NO fallback to the Diff split. A project without a roadmap
            // used to get a Diff pane forced open at launch -- something the
            // user never asked for and, per their own report, could not
            // explain ("why do those diff panes keep appearing when I didn't
            // press anything"). Worse, it was self-reinforcing: the pinned
            // Diff pane is half of the freeze combination, and every
            // watchdog auto-restart re-ran this pass and re-armed it.
            // A project with no roadmap simply opens single-pane; the user
            // can still open any second pane deliberately.
            break
        }
    }

    private func openDiffReviewSplit(_ sel: String) {
        secondPaneFollowsSelection = true
        chatRegistry.viewState(for: sel, secondary: true).tab = .diff
        secondaryContent = .project(sel)
    }

    // restoreOrDefaultPanes runs the once-per-launch pane setup. It restores the
    // persisted 2nd-pane session FIRST (so the auto-default can't stomp it), but
    // only once model.projects is loaded -- we must validate the restored pane's
    // project still exists. Callers fire it from onAppear, when projects load,
    // and on selection change; the didRestoreSession guard makes it idempotent.
    private func restoreOrDefaultPanes() {
        if !didRestoreSession {
            // Wait for projects so a restored pane can be validated; retried by
            // the projects-count onChange below.
            guard !model.projects.isEmpty else { return }
            didRestoreSession = true
            // Primary-selection fallback restore: when SceneStorage came back
            // nil (programmatic relaunch -- the common case for this app), put
            // the user back on their last project. The selection onChange then
            // dismisses a launch home overlay instantly (the <3s branch), the
            // chat auto-resumes, and the composer takes focus -- the full
            // "resume like the last session" launch.
            if selection == nil, !lastSelectionRaw.isEmpty,
               WindowCommandRoute.seedsFromLastSelection(
                   otherOpenWindows: MainWindowRegistry.shared.otherOpenWindows(besides: windowHandle)),
               model.projects.contains(where: { $0.name == lastSelectionRaw }) {
                selection = lastSelectionRaw
                // NAME the navigation (2026-08-09 field report: "the
                // project window just disappeared" -- a post-install relaunch
                // restored a different project and the move read as the app
                // teleporting on its own). Every non-click selection move
                // must say why it happened.
                model.flash("Restored \(lastSelectionRaw) (last open project)")
            }
            restoreSecondaryContent()
        }
        considerProjectSavedViewDefault()
        applyDefaultPanesIfNeeded() // no-ops if restore established a layout
        updateDisplayedChats()
        registerChatTabSearchOthers()
    }

    /// Live-snapshot step for the tab search's cross-project jump: add a second
    /// tab in another project, then choose it through the same hook the list
    /// uses, so the assembled window really switches project and tab. Steps:
    /// "jump" acts, "report" prints what the window ended on, "restore" goes
    /// back. Harness only (LiveSnapshot.enabled), isolated support dir.
    private func tabSearchOtherFixture(_ step: String) {
        // stderr, unbuffered: the harness log keeps these lines even if the
        // run is cut short (stdout to a file is block-buffered).
        func note(_ text: String) { FileHandle.standardError.write(Data(("tab_search_other " + text + "\n").utf8)) }
        // Every open main window's pendingWindowCommand observer runs this, so
        // a two-window harness delivers each step to both windows (the
        // 2026-11-27 log showed the jump from each of them, windows=2). The
        // first window to see "jump" acts; report and restore then act only in
        // the window that jumped, recognized by its selection being the
        // target. A missing report line therefore means the jump failed.
        if step == "jump" {
            guard TabSearchLiveFixture.claim(step) else {
                note("jump=ignored reason=another-window-already-handled windows=\(NSApp.windows.filter { $0.isVisible && $0.canBecomeMain }.count)")
                return
            }
        } else if step == "report" || step == "restore" {
            guard let expected = TabSearchLiveFixture.expected, selection == expected.project else { return }
        }
        switch step {
        case "jump":
            guard let current = selection,
                  let target = model.projects.first(where: { $0.name != current })?.name else {
                note("jump=skipped reason=no-selection-or-second-project selection=\(selection ?? "nil")"); return
            }
            let pane = ChatRegistry.storageKey(for: target)
            let added = ChatTabStore.addTab(to: pane).selected
            ChatTabStore.select(0, in: pane)
            TabSearchLiveFixture.origin = current
            TabSearchLiveFixture.expected = (target, added)
            let candidates = ChatTabSearchOthers.candidates(excludingProject: current, projects: model.projects,
                                                            registry: chatRegistry)
            guard let row = ChatTabSearch.otherRows(candidates).pool
                .first(where: { $0.project == target && $0.tabID == added }) else {
                note("jump=failed reason=row-not-listed target=\(target) tab=\(added)"); return
            }
            note("jump=started from=\(current) target=\(target) tab=\(added) caption=\(row.caption)")
            ChatTabSearchRegistry.openOther?(row)
        case "report":
            guard let (target, tab) = TabSearchLiveFixture.expected else { note("report=skipped"); return }
            let stored = ChatTabStore.state(for: ChatRegistry.storageKey(for: target)).selected
            note("report selection=\(selection ?? "nil") expected=\(target) storedTab=\(stored) expectedTab=\(tab) ok=\(selection == target && stored == tab)")
        case "restore":
            if let origin = TabSearchLiveFixture.origin { selection = origin }
        default: break
        }
    }

    /// Hands the tab search its window-level hooks: other projects' tabs, read
    /// from memory when the list opens, and the project-then-tab switch.
    private func registerChatTabSearchOthers() {
        let registry = chatRegistry
        ChatTabSearchRegistry.crossProject = { [model] pane in
            ChatTabSearchOthers.candidates(excludingProject: ChatRegistry.projectName(forPaneKey: pane),
                                           projects: model.projects, registry: registry)
        }
        ChatTabSearchRegistry.openOther = { row in
            ChatTabSearchOthers.open(row, departingPane: selection.map { ChatRegistry.storageKey(for: $0) },
                                     registry: registry, selectProject: { selection = $0 },
                                     showChat: { registry.viewState(for: $0).tab = .chat },
                                     refused: { model.flash("Preserve conflicting editor drafts before switching tabs.") })
        }
    }

    // restoreSecondaryContent brings back the exact 2nd pane from the last
    // session (a project detail or a file), dropping it if that project is gone.
    // When there's nothing to restore, it still honors an explicitly dismissed
    // roadmap companion (single-pane) by blocking the auto-default.
    private func restoreSecondaryContent() {
        // A pin must not silently outrank the user's pref across relaunches.
        //
        // An explicit second pane is deliberately sticky WITHIN a session (that
        // is what pinning is for). But restoring it on every launch made a
        // one-time "show me this over here" permanent and invisible: the pane
        // stayed on one project forever while the sidebar followed the
        // selection, and the configured default never applied because
        // applyDefaultPanesIfNeeded bails when secondaryContent != nil. The
        // user reported it as "the right pane stopped updating" and had no way
        // to see why -- nothing on screen said "pinned".
        //
        // A saved two-project split is deliberate cross-project work, so it
        // survives as a visible pin. A same-project pane normally remains the
        // old invisible-pin case and is discarded, except when its persisted
        // secondary tab is Chat: Phase 430 made that a deliberate independent
        // conversation, and restoring it as FOLLOWING preserves the sidebar
        // behavior the old guard existed to protect. In "none" mode the user
        // manages the pane by hand, so the pre-existing restore behavior stays.
        if !lastSecondaryRaw.isEmpty,
           case .project(let pinned) = PaneContent(encoded: lastSecondaryRaw) {
            let stillExists = model.projects.contains(where: { $0.name == pinned })
            let savedTab = ChatTabPrefs.tab(
                forKey: ChatRegistry.storageKey(for: pinned, secondary: true))
            let action = SecondaryPaneRestoreDecision.decide(
                pinnedProject: pinned, primaryProject: selection,
                projectExists: stillExists, defaultSecondPane: defaultSecondPane,
                savedSecondaryIsChat: savedTab == ProjectDetailView.Tab.chat.rawValue)
            switch action {
            case .restoreFollowingSelection:
                prepareFollowingPane(pinned)
                secondPaneFollowsSelection = true
                secondaryContent = .project(pinned)
                didDefaultPanes = true
                return
            case .restorePinned:
                secondPaneFollowsSelection = false
                secondaryContent = .project(pinned)
                didDefaultPanes = true
                return
            case .discard:
                break
            }
            // A same-project non-Chat pane (or a removed project) yields to the
            // configured companion/default.
            lastSecondaryRaw = ""
            if roadmapCompanionHidden { didDefaultPanes = true }
            return
        }
        guard let pane = PaneContent(encoded: lastSecondaryRaw) else {
            if roadmapCompanionHidden { didDefaultPanes = true }
            return
        }
        switch pane {
        case .project(let n):
            guard model.projects.contains(where: { $0.name == n }) else {
                if roadmapCompanionHidden { didDefaultPanes = true }
                return
            }
        case .file, .image:
            // Transient panes are no longer persisted (a glanced file must not
            // become the permanent companion), but an OLD lastSecondaryRaw may
            // still hold one -- ignore it so the roadmap companion defaults
            // back in, and let the next .project pane overwrite the stale raw.
            if roadmapCompanionHidden { didDefaultPanes = true }
            return
        }
        secondaryContent = pane
        didDefaultPanes = true
    }

    // openImageInPane shows an image-file picker and previews the result in the
    // second pane (the Phase 2 image content).
    private func openImageInPane() {
        let panel = NSOpenPanel()
        panel.allowsMultipleSelection = false
        panel.canChooseDirectories = false
        panel.allowedContentTypes = [.image]
        if panel.runModal() == .OK, let url = panel.url {
            openSecondaryPreview(.image(url))
        }
    }

    // arrange sorts by the chosen mode; "recent" uses claude's
    // last_activity (ISO strings sort chronologically as text, no
    // date parsing needed). dropPinned removes pinned projects so
    // they only appear in the top Pinned section, not duplicated.
    // handleProjectDrop reads the dropped folder URL(s) and registers each as a
    // project. Uses the data-representation form (the reliable way to decode a
    // file URL from a drag) and hops to the main actor to run the add.
    private func handleProjectDrop(_ providers: [NSItemProvider]) {
        // Resolve the complete gesture before choosing single-open versus
        // multi-add. Preserve provider order despite callback completion order.
        Task { @MainActor in
            var paths: [String] = []
            for provider in providers {
                let path: String? = await withCheckedContinuation { continuation in
                    provider.loadDataRepresentation(forTypeIdentifier: UTType.fileURL.identifier) { data, _ in
                        let path = data.flatMap { URL(dataRepresentation: $0, relativeTo: nil)?.path }
                        continuation.resume(returning: path)
                    }
                }
                if let path { paths.append(path) }
            }
            model.addProjectsAtPaths(paths, scaffoldIfMissing: true)
        }
    }

    private func arrange(_ ps: [CommandemProject],
                         dropPinned: Bool) -> [CommandemProject] {
        var out = dropPinned ? ps.filter { !pinned.contains($0.name) } : ps
        if sortRaw == "recent" {
            // Sort by ACTIVITY: the freshest of last commit / last Claude
            // session (activityDate), not just Claude mtime -- so a project you
            // committed to floats up even with no recent chat -- OR "now" when a
            // live chat is waiting on you (activitySortDate; see its doc comment
            // for why a stale transcript mtime must not outrank that). Key
            // computed once per project (not per comparison) to keep the sort cheap.
            let keyed = out.map { (p: $0, d: activitySortDate($0)) }
            out = keyed.sorted { $0.d > $1.d }.map { $0.p }
        } else {
            out.sort {
                $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending
            }
        }
        return out
    }

    private var tagGroupedProjects: [(tag: String, projects: [CommandemProject])] {
        let g = groupProjectsByTag(visible(model.projects))
        return SidebarGroupOrder.ordered(g, name: { $0.tag },
            stored: SidebarGroupOrder.parse(windowPreferences.sidebarTagOrderRaw),
            fallback: SidebarGroupOrder.Mode.tags.fallbackName)
    }

    private var groupGroupedProjects: [(group: String, projects: [CommandemProject])] {
        let g = groupProjectsByGroup(visible(model.projects), groupFor: { model.effectiveGroup($0) })
        return SidebarGroupOrder.ordered(g, name: { $0.group },
            stored: SidebarGroupOrder.parse(windowPreferences.sidebarGroupOrderRaw),
            fallback: SidebarGroupOrder.Mode.groups.fallbackName)
    }

    /// Header for a reorderable group/tag section; writes the order pref only
    /// when the owner moves, drops or resets.
    private func sidebarSectionHeader(_ mode: SidebarGroupOrder.Mode, _ title: String,
                                      displayed: [String]) -> SidebarGroupHeader {
        let fb = mode.fallbackName
        let movable = title != fb
        let stored = mode == .groups ? windowPreferences.sidebarGroupOrderRaw : windowPreferences.sidebarTagOrderRaw
        let movableNames = displayed.filter { $0 != fb }
        let idx = movableNames.firstIndex(of: title)
        func write(_ order: [String]?) { writeGroupOrder(mode, order) }
        func existing() -> [String] { existingGroupNames(mode) }
        return SidebarGroupHeader(
            title: title, mode: mode, movable: movable,
            canMoveUp: (idx ?? 0) > 0,
            canMoveDown: idx.map { $0 < movableNames.count - 1 } ?? false,
            hasStoredOrder: !stored.isEmpty,
            displayed: displayed, drag: groupDrag,
            onMove: { write(SidebarGroupOrder.moving(title, by: $0, displayed: displayed, fallback: fb,
                                                     existing: existing(), stored: SidebarGroupOrder.parse(stored))) },
            onDrop: { dragged, slot in reorderGroups(mode, dragged, slot, displayed: displayed) },
            onReset: { write([]) })
    }

    // Every group that exists, search and filters ignored, so a move keeps
    // hidden groups in their slots (read only when acted on).
    private func existingGroupNames(_ mode: SidebarGroupOrder.Mode) -> [String] {
        mode == .groups
            ? groupProjectsByGroup(model.projects, groupFor: { model.effectiveGroup($0) }).map(\.group)
            : groupProjectsByTag(model.projects).map(\.tag)
    }

    private func writeGroupOrder(_ mode: SidebarGroupOrder.Mode, _ order: [String]?) {
        guard let order else { return }
        let raw = SidebarGroupOrder.serialize(order)
        if mode == .groups { windowPreferences.sidebarGroupOrderRaw = raw }
        else { windowPreferences.sidebarTagOrderRaw = raw }
    }

    // The one preference write of a group drag, on the drop.
    private func reorderGroups(_ mode: SidebarGroupOrder.Mode, _ dragged: String,
                               _ slot: SidebarGroupOrder.Slot, displayed: [String]) -> Bool {
        let stored = mode == .groups ? windowPreferences.sidebarGroupOrderRaw : windowPreferences.sidebarTagOrderRaw
        let o = SidebarGroupOrder.reordering(dragged, slot: slot, displayed: displayed,
                                             fallback: mode.fallbackName, existing: existingGroupNames(mode),
                                             stored: SidebarGroupOrder.parse(stored))
        writeGroupOrder(mode, o)
        return o != nil
    }

    // A project row inside a Groups/Tags section that also accepts a group drop.
    private func groupedRow(_ p: CommandemProject, _ mode: SidebarGroupOrder.Mode, group: String,
                            projects: [CommandemProject], displayed: [String]) -> some View {
        projectRow(p).modifier(SidebarGroupRowDrop(
            mode: mode, group: group, index: projects.firstIndex { $0.id == p.id } ?? 0,
            count: projects.count, displayed: displayed, drag: groupDrag,
            onDrop: { dragged, slot in reorderGroups(mode, dragged, slot, displayed: displayed) }))
    }

    private func visible(_ ps: [CommandemProject]) -> [CommandemProject] {
        var out = showHidden ? ps : ps.filter { !hidden.contains($0.name) }
        // Workbench/fixture hide applies HERE, the one path every layout reads
        // (status sections, Pinned, smart groups, and the tag/group layouts).
        // It used to live only in section(), so grouping the sidebar by tag or
        // group skipped it -- tag mode even gave workbenches their own
        // "agent-worktree" section (found 2026-09-24).
        out = out.filter {
            !model.sidebarTreeProjection.rowHidden($0, search: search,
                                  showInfra: sidebarShowInfra,
                                  expandedParents: expandedWorkbenchParents)
        }
        // Self-heal a stale focus: if the focused group no longer exists
        // (e.g. it was deleted), ignore it rather than blanking the list.
        if !focusGroup.isEmpty && availableGroups.contains(focusGroup) {
            out = out.filter { model.effectiveGroup($0) == focusGroup }
        }
        let q = search.trimmingCharacters(in: .whitespaces).lowercased()
        if !q.isEmpty {
            out = out.filter { $0.name.lowercased().contains(q) }
        }
        return out
    }

    // availableGroups is the sorted set of group names present across the
    // current projects, driving the focus-switcher menu AND every sidebar row's
    // context-menu Group submenu. CACHED, recomputed only when projects/
    // overrides change: as a computed property it scanned + sorted ALL projects
    // once PER ROW per body eval (`.contextMenu` content is built eagerly on
    // every row render), which a CPU profile showed as one of the hottest
    // app-code paths during project switching.
    @State private var cachedGroups: [String] = []
    private var availableGroups: [String] { cachedGroups }
    // Parent-project-name -> workbench-lane COUNT, backing the sidebar's "N
    // workbenches" affordance (ProjectRow.workbenchCount). Recomputed
    // alongside cachedGroups (same trigger points), not per row -- which
    // would make the sidebar's render cost quadratic in project count.
    @State private var cachedWorkbenchCounts: [String: Int] = [:]
    // Sorted project names for the row menu's "Hand off to" submenu: ONE sort
    // per projects change, not one per row.
    @State private var cachedHandoffNames: [String] = []
    private func recomputeGroups() {
        var seen = Set<String>()
        for p in model.projects {
            if let g = model.effectiveGroup(p), !g.isEmpty { seen.insert(g) }
        }
        let sorted = seen.sorted { $0.localizedCaseInsensitiveCompare($1) == .orderedAscending }
        if sorted != cachedGroups { cachedGroups = sorted }

        let handoff = model.projects.map { $0.name }.sorted()
        if handoff != cachedHandoffNames { cachedHandoffNames = handoff }

        let counts = model.sidebarTreeProjection.counts
        if counts != cachedWorkbenchCounts { cachedWorkbenchCounts = counts }
    }

    // expandedWorkbenchParents: parents whose workbench lanes are shown
    // inline right now, toggled by tapping a row's "N workbenches" chip --
    // LOCAL and per-project, distinct from the global Settings > Sidebar
    // "Show workbenches and research fixtures" toggle (sidebarShowInfra).
    // Plain @State, not @AppStorage: this is ephemeral view state the user
    // toggles mid-session, not a persisted preference, and the render-
    // performance doctrine's @AppStorage warning is specifically about
    // subscribing this expensive window body to EVERY defaults write --
    // a plain @State carries no such risk.
    @State private var expandedWorkbenchParents: Set<String> = []
    // The on-demand secondary fetch (CommandemStream.streamArguments's doc
    // comment): the stream no longer carries lane rows, so expanding a
    // parent's chip -- or opening its row context menu's "Workbenches"
    // submenu, see rowMenu -- fetches them here instead of merely revealing
    // rows already in model.projects.
    @State private var workbenchLaneCache = WorkbenchLaneCache()
    private func toggleWorkbenchExpansion(_ name: String) {
        if expandedWorkbenchParents.contains(name) {
            expandedWorkbenchParents.remove(name)
        } else {
            expandedWorkbenchParents.insert(name)
            workbenchLaneCache.fetchIfNeeded(project: name, commandemPath: model.commandemPath)
        }
    }

    // The Idle bucket is the overflow bucket: on a large fleet it can run
    // long enough to push Attention/Active off the first screen, with
    // nothing else capping it. showAllIdle is session-scoped @State (the
    // RoadmapView "Show all (\(count))" precedent), never persisted --
    // reopening the window starts collapsed again, which is the safer
    // default for a list that can be in the hundreds. The cap DECISION
    // itself is SidebarIdleCap.visibleCount, a free function below.
    @State private var showAllIdle = false

    private func setHidden(_ name: String, _ hide: Bool) {
        var s = hidden
        if hide { s.insert(name) } else { s.remove(name) }
        hiddenRaw = HiddenProjects.serialize(s)
    }

    // statusColor mirrors the attention/active/quiet bucketing so the
    // sidebar is scannable at a glance - orange = needs you, yellow =
    // chat waiting for your input, blue = working, dim = quiet.
    private func statusColor(_ p: CommandemProject) -> Color {
        IconStatusBadgeAppearance.statusColour(signal: .project(attention: model.attentionNames.contains(p.name),
            waiting: p.hasWaitingChat, active: model.activeNames.contains(p.name)),
            style: StatusPalette.style, theme: ThemeStore.current)
    }

    private func statusBadgeState(_ p: CommandemProject) -> IconStatusBadgeState {
        IconStatusBadgeState.project(attention: model.attentionNames.contains(p.name),
            waiting: p.hasWaitingChat, active: model.activeNames.contains(p.name))
    }

    private func statusBadgeVisible(_ p: CommandemProject) -> Bool {
        model.attentionNames.contains(p.name) || p.hasWaitingChat || model.activeNames.contains(p.name)
    }

    // statusText is the a11y/label counterpart of statusColor -- derived from
    // the SAME buckets, never re-read from the color (which is now a palette
    // value that may not == .orange under color-blind-safe).
    private func statusText(_ p: CommandemProject) -> String {
        if model.attentionNames.contains(p.name) { return "waiting on you" }
        if p.hasWaitingChat { return "waiting for input" }
        if model.activeNames.contains(p.name) { return "active" }
        return "idle"
    }

    // Dwell-only enrichment. File IO and decoding are bounded and detached
    // from the main actor; the row validates its mounted hover after await.
    private func sidebarHoverCardModel(for p: CommandemProject) async -> SidebarHoverCardModel {
        let snapshot = await Task.detached(priority: .utility) {
            ChatProcessLedger.observedSnapshot()
        }.value
        // Same `active` the row's own rowDetail()/lastActionLine already use
        // (model.activeNames.contains(p.name)) -- so the card's fullAction
        // picks the SAME live-summary-vs-stored-action branch the row did,
        // never a second, possibly-disagreeing derivation.
        let active = model.activeNames.contains(p.name)
        switch snapshot {
        case .available(let entries):
            return .build(project: p, bucketLabel: statusText(p), bucketColor: statusColor(p),
                chatLanes: SidebarHoverCardModel.recordedChatLanes(from: entries, for: p.name),
                active: active)
        case .unavailable:
            return .build(project: p, bucketLabel: statusText(p), bucketColor: statusColor(p),
                          chatLanes: [], chatSnapshotAvailable: false, active: active)
        }
    }

    private func kbBinding(_ raw: String, _ action: KBAction) -> KeyBinding {
        KeyBinding.parse(raw) ?? action.defaultBinding
    }

    // moveSelection moves the sidebar selection to the prev/next visible
    // project (alphabetical), wrapping. Seeds from first/last when none.
    private func moveSelection(_ delta: Int) {
        model.cancelCreatedProjectOpen()
        let names = visible(model.projects)
            .map { $0.name }
            .sorted { $0.localizedCaseInsensitiveCompare($1) == .orderedAscending }
        guard !names.isEmpty else { return }
        if let cur = selection, let i = names.firstIndex(of: cur) {
            selection = names[(i + delta + names.count) % names.count]
        } else {
            selection = delta >= 0 ? names.first : names.last
        }
    }

    // actOnSelection runs the closure with the currently-selected
    // project (the sidebar selection), if any.
    private func actOnSelection(_ act: (CommandemProject) -> Void) {
        guard let name = selection,
              let p = model.projects.first(where: { $0.name == name }) else { return }
        act(p)
    }

    // shortcutButtons are zero-size buttons whose only job is to register
    // the customizable keyboard shortcuts; pressing one acts on the
    // selected project. opacity(0)+zero frame keeps them invisible while
    // still live (the shortcut fires when the window is key).
    @ViewBuilder private var shortcutButtons: some View {
        let kbDefaults = TestPrefsOverride.defaults
        let openB = kbBinding(kbDefaults.string(forKey: "commandem.kb.openSelected") ?? "cmd+o", .openSelected)
        let ackB = kbBinding(kbDefaults.string(forKey: "commandem.kb.ackSelected") ?? "cmd+d", .ackSelected)
        let snoozeB = kbBinding(kbDefaults.string(forKey: "commandem.kb.snoozeSelected") ?? "cmd+e", .snoozeSelected)
        let paletteB = kbBinding(kbDefaults.string(forKey: "commandem.kb.commandPalette") ?? "cmd+p", .commandPalette)
        let prevB = kbBinding(kbDefaults.string(forKey: "commandem.kb.prevProject") ?? "cmd+[", .prevProject)
        let nextB = kbBinding(kbDefaults.string(forKey: "commandem.kb.nextProject") ?? "cmd+]", .nextProject)
        let notifB = kbBinding(kbDefaults.string(forKey: "commandem.kb.notificationCenter") ?? "cmd+shift+b", .notificationCenter)
        Group {
            Button("") { openWorkPane(.fleetTerminal) }.keyboardShortcut("t", modifiers: [.command, .option])
            Button("") {
                actOnSelection { p in
                    CommandemDispatch.open(commandemPath: model.commandemPath, project: p.name)
                    model.flash("Opening \(p.name)")
                }
            }
            .keyboardShortcut(openB.keyEquivalent, modifiers: openB.modifiers)
            Button("") {
                actOnSelection { p in
                    CommandemDispatch.ack(commandemPath: model.commandemPath, project: p.name)
                    model.flash("Dismissed \(p.name)")
                }
            }
            .keyboardShortcut(ackB.keyEquivalent, modifiers: ackB.modifiers)
            Button("") {
                actOnSelection { p in
                    CommandemDispatch.snooze(commandemPath: model.commandemPath, project: p.name, duration: SnoozePrefs.defaultDuration)
                    model.flash("Snoozed \(p.name) 24h")
                }
            }
            .keyboardShortcut(snoozeB.keyEquivalent, modifiers: snoozeB.modifiers)
            // ⌘P quick-switcher: opens the command palette (also ⌘K), the
            // conventional quick-open shortcut for jump-to-project.
            Button("") { showPalette = true }
                .keyboardShortcut(paletteB.keyEquivalent, modifiers: paletteB.modifiers)
            // Launch squadron sheet: hosted here, not on body's chain (type-check ceiling).
            Color.clear.frame(width: 0, height: 0)
                .sheet(isPresented: $showSquadronLaunch) {
                    SquadronLaunchSheetHost(commandemPath: model.commandemPath,
                                            projects: model.projects.map(\.name),
                                            contextProject: selection,
                                            openBridge: { openWorkPane(.bridge) })
                }
            // ⌘[ / ⌘]: move the sidebar selection to the prev/next project.
            Button("") { moveSelection(-1) }.keyboardShortcut(prevB.keyEquivalent, modifiers: prevB.modifiers)
            Button("") { moveSelection(1) }.keyboardShortcut(nextB.keyEquivalent, modifiers: nextB.modifiers)
            // Needs You (formerly "Notification center", phase 138),
            // rebindable via the keybindings registry (default ⌘⇧B). Opens
            // to the Notifications tab, matching the shortcut's prior
            // behavior exactly. Read from prefs like the other bindings.
            Button("") { openNeedsYou(.notifications) }
                .keyboardShortcut(notifB.keyEquivalent, modifiers: notifB.modifiers)
            // Keep the original Bridge alias independent of toolbar density
            // and any saved custom binding for the legacy home command.
            Button("") { openHome() }
                .keyboardShortcut("h", modifiers: [.command, .shift])
            // Admiral side panel toggle (Cmd-Shift-.).
            Button("") { admiralPanel.toggle() }
                .keyboardShortcut(".", modifiers: [.command, .shift])
            // Every static palette command and detail tab is independently
            // assignable. Unassigned commands emit no hidden Button, so they
            // cannot steal a chord from text editing or the system.
            ForEach(KBCommandAction.all) { action in
                if let binding = KBCommandPrefs.binding(for: action) {
                    Button("") { model.queueWindowCommand(action.command, because: "custom-shortcut") }
                        .keyboardShortcut(binding.keyEquivalent, modifiers: binding.modifiers)
                }
            }
        }
        .opacity(0)
        .frame(width: 0, height: 0)
        .accessibilityHidden(true)
    }

    // cycleTab moves the selected project's detail tab by delta, wrapping, so
    // ⌘⇧[ / ⌘⇧] page through every tab (not just the first nine ⌘-digit ones).
    private func cycleTab(_ delta: Int) {
        guard let sel = selection else { return }
        let vs = chatRegistry.viewState(for: sel)
        // Visible toolbar order (saved group order, hidden tabs skipped), not enum order.
        let defaults = TestPrefsOverride.defaults
        let all = ToolbarShortcuts.cycleOrder(
            hiddenRaw: defaults.string(forKey: TabLayoutPrefs.hiddenKey) ?? "",
            orderRaw: defaults.string(forKey: TabLayoutPrefs.orderKey) ?? "")
        guard let idx = all.firstIndex(of: vs.tab) else {
            if let first = all.first { vs.tab = first }
            return
        }
        vs.tab = all[(idx + delta + all.count) % all.count]
    }

    // The global header follows the selected project's primary pane on open;
    // the usage center itself keeps every provider one click away. With no
    // selection, honor the configured default agent rather than silently
    // treating Claude as the only provider.
    private var preferredUsageProvider: String {
        let selectedProvider = selection.map { chatRegistry.viewState(for: $0).chatAgent }
        let configured = TestPrefsOverride.defaults.string(forKey: ChatAgentPrefs.defaultKey) ?? "claude"
        return UsageView.preferredProvider(selected: selectedProvider, configuredDefault: configured)
    }

    // paletteCommands are the app-level "do anything" entries for the command
    // palette -- every dialog/view + a couple of layout toggles. Kept here (not
    // in the palette) because they toggle this view's @State. Each dismisses
    // the palette then runs on the next tick (see runItem), so opening another
    // sheet doesn't collide with the palette's own sheet.
    private var paletteCommands: [PaletteCommand] {
        [
            PaletteCommand(title: "All projects") { selectProjectFromUser(nil) },
            PaletteCommand(title: "Notifications (everything that needs you)") { openNeedsYou(.notifications) },
            PaletteCommand(title: "Week (weekly review)") { openWeek() },
            PaletteCommand(title: "Peer review workspace") {
                openReviews(focus: nil)
            },
            PaletteCommand(title: "Credentials") { openWorkPane(.credentials) },
            PaletteCommand(title: "Fleet terminal (⌥⌘T)") { openWorkPane(.fleetTerminal) },
            PaletteCommand(title: "Plan") { openWorkPane(.plan) },
            PaletteCommand(title: ProductWorkspace.bridge.title) { openWorkPane(.bridge) },
            PaletteCommand(title: ProductWorkspace.review.title) { openWorkPane(.review) },
            PaletteCommand(title: "Runner settings") { openWorkPane(.runner) },
            // Review C3: "Broadcast" IS the home inlet -- one canonical
            // broadcast surface, so every entry point focuses it.
            PaletteCommand(title: "Broadcast (run/queue/goal across projects)") {
                openHome(inlet: "goal")
            },
            PaletteCommand(title: "Announce to active chats") {
                openHome(inlet: "announce")
            },
            PaletteCommand(title: "Run signals") { openMonitor(.runs) },
            PaletteCommand(title: ProductPaneName.gitAcrossProjects) { openWorkPane(.gitRollup) },
            PaletteCommand(title: ProductPaneName.standingDirectives) { openWorkPane(.brief) },
            PaletteCommand(title: "Engineering health (\(ProductWorkspace.monitor.title))") { openMonitor(.projects) },
            PaletteCommand(title: ProductWorkspace.monitor.title) { openMonitor(nil) },
            PaletteCommand(title: ProductWorkspace.automations.title) { openWorkPane(.automations) },
            PaletteCommand(title: ProductWorkspace.experiments.title) { openWorkPane(.experiments) },
            PaletteCommand(title: ProductWorkspace.fleet.title + " (nodes, swarms)") {
                FleetWindow.show(model: model)
            },
            PaletteCommand(title: ProductWorkspace.matrix.title + " (cross-project relationships)") {
                openWorkPane(.matrix)
            },
            PaletteCommand(title: "Provider usage") { openMonitor(.providers) },
            PaletteCommand(title: "Configure Profiles") { showProfileManager = true },
            PaletteCommand(title: "Configure Loadouts") { showLoadoutManager = true },
            PaletteCommand(title: "Launch squadron…") { showSquadronLaunch = true },
            PaletteCommand(title: "Configure Security") {
                TestPrefsOverride.defaults.set(SettingsSection.security.rawValue,
                                          forKey: "commandem.settingsTab")
                showSettingsPane()
            },
            PaletteCommand(title: "All Settings") { showSettingsPane() },
            PaletteCommand(title: "Activity chart") { openWorkPane(.insights) },
            PaletteCommand(title: "Log") { openWorkPane(.activity) },
            PaletteCommand(title: "Tool approvals") { openNeedsYou(.approvals) },
            PaletteCommand(title: "Review inbox") { openNeedsYou(.inbox) },
            PaletteCommand(title: "Run receipts") { openReceipts() },
            PaletteCommand(title: "Add project…") { showingAdd = true },
            PaletteCommand(title: "Save current view…") {
                workspaceName = ""
                workspaceNamePrompt = true
            },
            PaletteCommand(title: "Saved Views…") { showSavedViews = true },
            PaletteCommand(title: "New project (guided)") { showGuidedNew = true },
            PaletteCommand(title: "Guide (help / concepts)") { showHelp = true },
            PaletteCommand(title: "Keyboard shortcuts") { showShortcuts = true },
            PaletteCommand(title: "Toggle current / condensed sidebar") {
                withAnimation(Motion.animation(.easeInOut(duration: 0.18))) {
                    sidebarCollapsed.toggle()
                }
            },
            PaletteCommand(title: "Toggle second pane") { toggleSecondPane() },
        ] + workspaceCommands + customPaletteCommands
    }

    // -- Custom palette commands (customizable-surfaces phase 2) -----------
    // User-defined cmd-K entries: name + commandem ARGV (never a shell line;
    // the app runs `commandem <args>` only -- the exec verb's you-own-it
    // rationale doesn't extend to a GUI surface). {project} substitutes the
    // current selection. Stored "name\u{1}args" per entry.
    private static let customCommandsKey = "commandem.customCommands"

    private var customPaletteCommands: [PaletteCommand] {
        let raw = (TestPrefsOverride.defaults.stringArray(forKey: Self.customCommandsKey)) ?? []
        return raw.compactMap { entry in
            let parts = entry.components(separatedBy: "\u{1}")
            guard parts.count == 2, !parts[0].isEmpty, !parts[1].isEmpty else { return nil }
            let (name, argline) = (parts[0], parts[1])
            return PaletteCommand(title: "⌁ \(name)") {
                var args = argline.split(separator: " ").map(String.init)
                if let sel = selection {
                    args = args.map { $0 == "{project}" ? sel : $0 }
                }
                let path = model.commandemPath
                Task {
                    let r = await CommandemExec.capture(commandemPath: path, args,
                        environment: CommandemDispatchPrivacy.environment(privacyMode: .standard))
                    let first = r.combined.split(separator: "\n").first.map(String.init) ?? (r.ok ? "done" : "failed")
                    model.flash("\(name): \(first.prefix(90))")
                }
            }
        }
    }

    // The pin's DEFAULT tab: Roadmap when the project has a manifest, else
    // Chat -- NEVER silently Diff (owner feedback 2026-08-14: "the code diff
    // pane should not be prioritized so heavily. it's not that useful", and
    // the wedge trail's recurring pane=detail:Diff hot path was this exact
    // forced default re-mounting on every pin. Same doctrine as the day-one
    // auto-Diff-fallback fix: a pane the user did not ask for must not be
    // the default). An EXPLICIT choice still wins everywhere it exists: the
    // defaultSecondPane="diff" pref keeps its review split, and a Diff tab
    // the user picks after the one-time migration persists normally.
    static func pinDefaultTab(hasManifest: Bool) -> ProjectDetailView.Tab {
        hasManifest ? .overview : .chat
    }

    // pinSecondPane opens `sel` in the second pane on the pin-default tab.
    // Shared by toggleSecondPane and the title-bar split button so the two
    // entry points cannot drift.
    private func prepareFollowingPane(_ sel: String) {
        let dir = model.projects.first { $0.name == sel }?.workingDir ?? ""
        let has = !dir.isEmpty && commandemManifestExists(inDir: dir)
        chatRegistry.viewState(for: sel, secondary: true)
            .prepareForFollowingSelection(defaultTab: Self.pinDefaultTab(hasManifest: has))
    }

    private func pinSecondPane(_ sel: String) {
        secondaryPreview.discard()
        prepareFollowingPane(sel)
        secondPaneFollowsSelection = true
        // An explicit split owns the free slot. Keep the automatic companion
        // eligible for a later launch, but never let it replace the split in
        // the same click that closes it.
        roadmapCompanionHidden = false
        secondaryContent = .project(sel)
    }

    // Hiding is one operation for both kinds of second pane. Previously this
    // only cleared secondaryContent; roadmapCompanionProject then filled the
    // newly-free slot in the same render, so Close appeared to replace one
    // pane with another.
    private func hideSecondPane() {
        secondaryPreview.discard()
        secondaryContent = nil
        lastSecondaryRaw = ""
        roadmapCompanionHidden = true
        companionExpectedRaw = ""
        launchReserveSecondPane = false
    }

    /// A preview borrows this slot; replacement files/images keep its first
    /// origin. Restoring never pins a project or resets its independent tab.
    private func openSecondaryPreview(_ content: PaneContent) {
        let layout = SecondaryPanePreview.Layout(
            content: secondaryContent, followsSelection: secondPaneFollowsSelection,
            companionHidden: roadmapCompanionHidden, durableContent: lastSecondaryRaw)
        secondaryContent = secondaryPreview.open(content, from: layout)
    }

    private func closeSecondaryPreview() {
        guard let layout = secondaryPreview.close() else {
            hideSecondPane() // a Saved View may deliberately contain a file
            return
        }
        if layout.followsSelection, case .project(let project)? = layout.content {
            prepareFollowingPane(project)
        }
        secondaryContent = layout.content
        secondPaneFollowsSelection = layout.followsSelection
        roadmapCompanionHidden = layout.companionHidden
        lastSecondaryRaw = layout.durableContent
        if launchSettled { companionExpectedRaw = roadmapCompanionProject ?? "" }
    }

    // One show/hide contract for the title bar and Cmd-\\: any visible
    // second pane closes completely; an empty slot opens the current project's
    // normal detail pane, including its independent toolbar and tab memory.
    private func toggleSecondPane() {
        if secondPaneShowing {
            hideSecondPane()
        } else if let sel = selection {
            pinSecondPane(sel)
        }
    }

    /// Cmd+T (owner request, 2026-10-08): a new chat tab via the keyboard,
    /// matching ChatTabStrip's "+" (Mission 662). Targets the PRIMARY pane's
    /// tab strip -- a menu-bar command has no per-pane keyboard-focus signal
    /// to route to the companion pane instead when one is open (disclosed,
    /// not silently assumed; the "+" button stays the precise per-pane way
    /// to add a tab to a specific strip). A no-op with nothing selected
    /// (the menu item is also disabled then, via focusedProject).
    private func addNewChatTab() {
        guard let sel = selection else { return }
        let pane = ChatRegistry.storageKey(for: sel, secondary: false)
        flushDepartingComposer(forPane: pane)
        ChatTabStore.addTab(to: pane)
    }

    /// Option+Tab / Option+Shift+Tab (owner request, 2026-10-10, superseding
    /// the initial Cmd+Shift+[ / ] chord -- see CommandemCommands for why):
    /// the previous / next chat tab in the selected project's PRIMARY pane,
    /// wrapping -- the same primary-pane targeting and disclosed limit as
    /// Cmd+T above. The departing composer is flushed first (the e7006372
    /// tab-switch data-loss fix), and the detail view is brought to Chat so
    /// the switch is visible rather than happening behind another tab.
    private func cycleChatTab(_ delta: Int) {
        guard let sel = selection else { return }
        let pane = ChatRegistry.storageKey(for: sel, secondary: false)
        guard ChatTabStore.state(for: pane).ids.count > 1 else { return }
        flushDepartingComposer(forPane: pane)
        ChatTabStore.cycle(by: delta, in: pane)
        chatRegistry.viewState(for: sel).tab = .chat
    }

    /// Opens the tab search list of the selected project's PRIMARY pane (same
    /// primary-pane targeting as Cmd+T), bringing the detail view to Chat so
    /// the strip is on screen.
    private func openChatTabSearch() {
        guard let sel = selection else { return }
        let pane = ChatRegistry.storageKey(for: sel, secondary: false)
        chatRegistry.viewState(for: sel).tab = .chat
        DispatchQueue.main.async { ChatTabSearchRegistry.open(pane: pane) }
    }

    /// Pane-level sibling of ProjectDetailView.flushDepartingComposer: Cmd+T
    /// (which has no per-pane keyboard-focus signal, so it always targets
    /// the primary pane) auto-selects the new tab the same way addChatTab
    /// does, so it needs the same pre-switch flush of whatever tab was
    /// active before it.
    private func flushDepartingComposer(forPane pane: String) {
        ComposerFlushRegistry.flushSelectedChatTab(inPane: pane)
    }

    /// Opens a project file as a tab in the selected project's PRIMARY chat
    /// strip, where it previews and edits in place (owner request,
    /// 2026-10-09: file previews and editing live in the tab bar, VS Code
    /// style). The sidebar file browser and Quick Open both route here; with
    /// no project selected there is no strip, so the second pane remains the
    /// fallback.
    private func openFileTab(project: String, relativePath: String) {
        guard let sel = selection else {
            openSecondaryPreview(.file(project, relativePath))
            return
        }
        FileLinkOpen.openAsChatTab(project: project, relativePath: relativePath,
                                   paneKey: ChatRegistry.storageKey(for: sel, secondary: false),
                                   model: model)
    }

    // secondPaneShowing reports whether the free second pane currently displays
    // anything -- an explicit pinned pane OR the auto roadmap companion.
    private var secondPaneShowing: Bool {
        secondaryContent != nil || roadmapCompanionProject != nil
    }

    /// Isolated assembled-window verification; never reads the real registry
    /// or starts a provider. The driver's close action presses the real button.
    private func previewFixtureCommand(_ command: String) {
        guard PreviewReturnVerification.enabled, let dir = LiveSnapshot.dir else { return }
        switch command {
        case "record":
            let primary = chatRegistry.viewState(for: selection ?? "Preview A")
            let secondaryProject = secondPaneFollowsSelection ? selection ?? "Preview A" : "Preview B"
            let state = chatRegistry.viewState(for: secondaryProject, secondary: true)
            let identity = chatRegistry.existingChat(for: secondaryProject, secondary: true)
                .map { String(describing: ObjectIdentifier($0)) } ?? ""
            let receipt: [String: Any] = [
                "selection": selection ?? "", "secondary": secondaryContent?.encoded ?? "",
                "visible": secondPaneShowing, "follows": secondPaneFollowsSelection,
                "companion_hidden": roadmapCompanionHidden, "durable_secondary": lastSecondaryRaw,
                "primary_tab": primary.tab.rawValue, "secondary_tab": state.tab.rawValue,
                "secondary_agent": state.chatAgent, "secondary_model": state.chatModel,
                "secondary_chat_identity": identity,
            ]
            do {
                let data = try JSONSerialization.data(withJSONObject: receipt, options: [.sortedKeys])
                try data.write(to: URL(fileURLWithPath: dir).appendingPathComponent("preview-state.json"),
                               options: .atomic)
            } catch { NSLog("Preview fixture receipt failed: %@", error.localizedDescription) }
        case "selectB": selection = "Preview B"
        case "hide": hideSecondPane()
        case "explicit", "following", "companion", "hidden":
            secondaryPreview.discard()
            didRestoreSession = true
            didDefaultPanes = true
            homeActive = false
            simpleLayoutPref = false
            launchSettled = true
            launchReserveSecondPane = false
            paneSplitVertical = false
            paneSplit = 0.5
            selection = "Preview A"
            lastProject = "Preview A"
            refreshCompanionToml("Preview A")
            let primary = chatRegistry.viewState(for: "Preview A")
            primary.tab = .chat
            primary.chatAgent = "codex"
            primary.chatModel = "gpt-6.1-sol"
            for project in ["Preview A", "Preview B"] {
                let state = chatRegistry.viewState(for: project, secondary: true)
                state.tab = project == "Preview A" ? .diff : .chat
                state.chatAgent = project == "Preview A" ? "codex" : "claude"
                state.chatModel = project == "Preview A" ? "gpt-6.1-sol" : "opus"
                _ = chatRegistry.chat(for: project, secondary: true)
            }
            secondPaneFollowsSelection = command != "explicit"
            roadmapCompanionHidden = command == "hidden"
            switch command {
            case "explicit": secondaryContent = .project("Preview B")
            case "following": secondaryContent = .project("Preview A")
            default: secondaryContent = nil
            }
            updateDisplayedChats()
        default: break
        }
    }

    /// Isolated assembled-window verification of the pane-switch pill-
    /// callback routing fix (Mission 662 task 9,
    /// docs/design-662-tab-click-routing.md). Mirrors `previewFixtureCommand`'s
    /// bootstrap shape; sets up two projects whose PRIMARY chat-tab strip
    /// renders IDENTICALLY (two tabs, root tab 0 unselected in both) so a
    /// real `selection` switch exercises the reproduced mechanism: a
    /// visually-equal chat-tab chip must still deliver the CURRENT pane's
    /// `onSelect`, not the previous pane's retained one.
    private func tabClickFixtureCommand(_ command: String) {
        guard ChatTabClickLiveProbe.enabled, let dir = LiveSnapshot.dir else { return }
        switch command {
        case "setup":
            secondaryPreview.discard()
            didRestoreSession = true
            didDefaultPanes = true
            homeActive = false
            simpleLayoutPref = false
            launchSettled = true
            launchReserveSecondPane = false
            for project in [ChatTabClickLiveProbe.projectA, ChatTabClickLiveProbe.projectB] {
                let key = ChatRegistry.storageKey(for: project)
                let primary = chatRegistry.viewState(for: project)
                primary.tab = .chat
                primary.chatAgent = "claude"
                // Each pane ends on ids [0, 1] selected 1 -- tab 0 ("Claude")
                // rendered but NOT selected in BOTH panes, so the pill a pane
                // switch exposes stays visually identical across it.
                _ = ChatTabStore.addTab(to: key)
            }
            selection = ChatTabClickLiveProbe.projectA
            lastProject = ChatTabClickLiveProbe.projectA
        case "switchToB":
            selection = ChatTabClickLiveProbe.projectB
        case "record":
            var panes: [String: Any] = [:]
            for project in [ChatTabClickLiveProbe.projectA, ChatTabClickLiveProbe.projectB] {
                let tabs = ChatTabStore.state(for: ChatRegistry.storageKey(for: project))
                panes[project] = ["ids": tabs.ids, "selected": tabs.selected]
            }
            let receipt: [String: Any] = ["selection": selection ?? "", "panes": panes]
            do {
                let data = try JSONSerialization.data(withJSONObject: receipt, options: [.sortedKeys])
                try data.write(to: URL(fileURLWithPath: dir).appendingPathComponent("tabclick-state.json"),
                               options: .atomic)
            } catch { NSLog("Tab click fixture receipt failed: %@", error.localizedDescription) }
        default: break
        }
    }

    /// Isolated assembled-window verification of the chat-tab DRAG surface
    /// (ChatTabDragLiveProbe): same-pane reorder, the self-drop refusal, a
    /// cross-pane move of the first tab (the disclosed gap
    /// docs/design-pane-tab-transfer.md records -- "a live cross-pane drag
    /// was not separately re-driven... time-boxed"), and the first tab's
    /// close behavior (sole tab vs a sibling present). Mirrors
    /// `tabClickFixtureCommand`'s bootstrap shape.
    private func tabDragFixtureCommand(_ command: String) {
        guard ChatTabDragLiveProbe.enabled, let dir = LiveSnapshot.dir else { return }
        switch command {
        case "setup":
            secondaryPreview.discard()
            didRestoreSession = true
            didDefaultPanes = true
            homeActive = false
            simpleLayoutPref = false
            launchSettled = true
            launchReserveSecondPane = false
            let name = ChatTabDragLiveProbe.dragProject
            let primaryKey = ChatRegistry.storageKey(for: name, secondary: false)
            let primary = chatRegistry.viewState(for: name, secondary: false)
            primary.tab = .chat
            primary.chatAgent = "claude"
            _ = ChatTabStore.addTab(to: primaryKey) // ids [0, 1]
            _ = ChatTabStore.addTab(to: primaryKey) // ids [0, 1, 2], selected 2
            // A companion pane on the SAME project (its own, independent tab
            // strip) -- the "project" default-second-pane shape
            // (applyDefaultPanesIfNeeded's "project" case), set directly so
            // the fixture never depends on the pref default.
            let secondary = chatRegistry.viewState(for: name, secondary: true)
            secondary.tab = .chat
            secondary.chatAgent = "claude"
            selection = name
            lastProject = name
            secondPaneFollowsSelection = false
            secondaryContent = .project(name)
        case "setupCloseSole":
            let name = ChatTabDragLiveProbe.closeSoleProject
            let primary = chatRegistry.viewState(for: name, secondary: false)
            primary.tab = .chat
            primary.chatAgent = "claude"
            // ids stays the default [0] -- a pane with no addTab call is the
            // SOLE-tab case the close UI gates on (ChatTabStrip.closable).
            selection = name
            lastProject = name
            secondPaneFollowsSelection = true
            secondaryContent = nil
        case "setupCloseSibling":
            let name = ChatTabDragLiveProbe.closeSiblingProject
            let key = ChatRegistry.storageKey(for: name, secondary: false)
            let primary = chatRegistry.viewState(for: name, secondary: false)
            primary.tab = .chat
            primary.chatAgent = "claude"
            _ = ChatTabStore.addTab(to: key) // ids [0, 1], selected 1
            _ = ChatTabStore.select(0, in: key) // selected 0: a click that only
            // re-selects an already-selected tab 0 is a true no-op, the clean
            // negative control (see ChatTabDragLiveProbe's header).
            selection = name
            lastProject = name
            secondPaneFollowsSelection = true
            secondaryContent = nil
        case "record":
            func paneDump(_ key: String) -> [String: Any] {
                let s = ChatTabStore.state(for: key)
                var namespaces: [String: String] = [:]
                for id in s.ids { namespaces["\(id)"] = ChatTabStore.resolvedNamespace(forLocalID: id, inPane: key) }
                return ["ids": s.ids, "selected": s.selected, "namespaces": namespaces]
            }
            let dragName = ChatTabDragLiveProbe.dragProject
            let soleName = ChatTabDragLiveProbe.closeSoleProject
            let sibName = ChatTabDragLiveProbe.closeSiblingProject
            let payload: [String: Any] = [
                "dragPrimary": paneDump(ChatRegistry.storageKey(for: dragName, secondary: false)),
                "dragSecondary": paneDump(ChatRegistry.storageKey(for: dragName, secondary: true)),
                "closeSoleIds": ChatTabStore.state(for: ChatRegistry.storageKey(for: soleName, secondary: false)).ids,
                "closeSoleTab": chatRegistry.viewState(for: soleName, secondary: false).tab.rawValue,
                "closeSiblingIds": ChatTabStore.state(for: ChatRegistry.storageKey(for: sibName, secondary: false)).ids,
                "closeSiblingSelected": ChatTabStore.state(for: ChatRegistry.storageKey(for: sibName, secondary: false)).selected,
                "closeSiblingTab": chatRegistry.viewState(for: sibName, secondary: false).tab.rawValue,
                // Diagnostics only (2026-10-14 FAIL triage): confirms the
                // window is actually DISPLAYING the project the probe is
                // clicking into, not just that the store holds the right
                // state -- a real discriminator between "the drag/click
                // mechanism is broken" and "the probe is interacting with
                // the wrong window content."
                "selection": selection ?? "(nil)",
                "projects": model.projects.map(\.name),
            ]
            do {
                let data = try JSONSerialization.data(withJSONObject: payload, options: [.sortedKeys])
                try data.write(to: URL(fileURLWithPath: dir).appendingPathComponent("tabdrag-state.json"),
                               options: .atomic)
            } catch { NSLog("Tab drag fixture receipt failed: %@", error.localizedDescription) }
        default: break
        }
    }

    /// Isolated assembled-window verification of Option+Tab chat-tab
    /// cycling (ChatTabCycleLiveProbe).
    private func tabCycleFixtureCommand(_ command: String) {
        guard ChatTabCycleLiveProbe.enabled, let dir = LiveSnapshot.dir else { return }
        switch command {
        case "setup":
            secondaryPreview.discard()
            didRestoreSession = true
            didDefaultPanes = true
            homeActive = false
            simpleLayoutPref = false
            launchSettled = true
            launchReserveSecondPane = false
            let name = ChatTabCycleLiveProbe.project
            let key = ChatRegistry.storageKey(for: name, secondary: false)
            let primary = chatRegistry.viewState(for: name, secondary: false)
            primary.tab = .chat
            primary.chatAgent = "claude"
            _ = ChatTabStore.addTab(to: key) // ids [0, 1]
            _ = ChatTabStore.addTab(to: key) // ids [0, 1, 2], selected 2
            _ = ChatTabStore.select(1, in: key) // selected 1: a mid-strip start so
            // a cycle has an unambiguous expected next neighbor (id 2).
            selection = name
            lastProject = name
            secondPaneFollowsSelection = true
            secondaryContent = nil
        case "record":
            let key = ChatRegistry.storageKey(for: ChatTabCycleLiveProbe.project, secondary: false)
            let s = ChatTabStore.state(for: key)
            let payload: [String: Any] = ["ids": s.ids, "selected": s.selected]
            do {
                let data = try JSONSerialization.data(withJSONObject: payload, options: [.sortedKeys])
                try data.write(to: URL(fileURLWithPath: dir).appendingPathComponent("tabcycle-state.json"),
                               options: .atomic)
            } catch { NSLog("Tab cycle fixture receipt failed: %@", error.localizedDescription) }
        default: break
        }
    }

    // windowTopBar is the full-width bar across the top of the window (the
    // standard split title bar is hidden). The leading inset clears the traffic
    // lights; empty areas drag the window (WindowDragArea); the rest holds the
    // actions lifted from the old NavigationSplitView .toolbar.
    // The detail side: the resizable two-pane split. Each pane is an INDEPENDENT
    // (project, view) -- the secondary gets its own view state (secondary: true),
    // so it can show a DIFFERENT tab than the primary even for the SAME project
    // (chat in one, Diff/Trace in the other). The chat proxy stays registry-keyed
    // by project (one shared session, mirrored). Extracted from body to keep the
    // body small enough for the type-checker.
    // The per-pane live-value boxes (PaneLiveValue.swift). @State holding a
    // reference type = a stable object for the window's lifetime; the pane
    // content closures capture the REFERENCE, so the IsolatedHost key can
    // drop every volatile field (the field-day wedge fix).
    @State private var primaryPaneBox = PaneProjectBox()
    @State private var secondPaneBox = PaneProjectBox()
    // The chat-identity generation memos (ChatIdentityMemo's header carries
    // the full field story): the keys carry a replacement GENERATION instead
    // of the raw ObjectIdentifier?, so the nil -> instance CREATION echo --
    // which remounted the populated pane seconds after every first-visit
    // switch and drove the 2026-08-13 freeze-restart loop -- never flips a
    // key, while a genuine instance replacement still does.
    @State private var primaryChatMemo = ChatIdentityMemo()
    @State private var secondChatMemo = ChatIdentityMemo()
    // A scene-restored selection can precede the first project snapshot. The
    // primary host then captures the placeholder, and its churn-proof identity
    // key cannot distinguish that launch state from a later transient omission.
    // This one-way memo contributes exactly the missing first-resolution edge.
    @State private var primaryResolutionMemo = PaneResolutionMemo()

    /// True when the fields the hosted pane DISPLAYS from the value differ --
    /// the exact set the old IsolatedHost key carried (and remounted on).
    /// Pure + unit-pinned (PaneLiveValueTests).
    static func paneDisplayDelta(_ a: CommandemProject?, _ b: CommandemProject?) -> Bool {
        switch (a, b) {
        case (nil, nil): return false
        case (nil, _), (_, nil): return true
        case let (x?, y?):
            return x.name != y.name || x.workingDir != y.workingDir
                || x.dirMissing != y.dirMissing || x.error != y.error
                || x.checkOK != y.checkOK || x.checkResults != y.checkResults
                || x.agent != y.agent || x.lastCompletion != y.lastCompletion
                || (x.runningPID != nil) != (y.runningPID != nil)
                || x.bucket != y.bucket
        }
    }

    /// Whether the second pane should re-point to the new selection on a
    /// project switch. TRUE only for a FOLLOWING companion whose pinned project
    /// is the one being left (lastProject) -- so a roadmap/diff of the project
    /// you were viewing follows the selection. The destination project keeps
    /// its own secondary tab memory (or starts on Roadmap). A PINNED cross-project
    /// pane (follows == false) never follows, and neither does a companion pinned
    /// to some third project. Pure + unit-pinned (SecondPaneFollowTests) -- the fix for the
    /// "same chat shown twice" report where an explicit cross-project pin got
    /// dragged along by every switch.
    static func secondPaneShouldFollow(follows: Bool, sel: String,
                                       lastProject: String?, pinned: String?) -> Bool {
        guard follows, let pinned, let lastProject else { return false }
        return sel != lastProject && pinned == lastProject
    }

    /// The second pane's declared `.project` target names a project no
    /// longer in the live roster (removed, or not yet loaded). Returns that
    /// dangling name, or nil when `content` is not a `.project` case or the
    /// name still resolves. Pure + unit-pinned (SecondPaneStaleProjectTests).
    ///
    /// `secondaryPane(_:)`'s `.project` switch case used to be a bare
    /// `if let sp = model.projects.first(where: ...) { PaneRoot(...) }` with
    /// NO else -- so once a pinned or followed second-pane project vanished
    /// from `model.projects`, the pane rendered as a silent EMPTY GAP in the
    /// split: no placeholder, no explanation, and (because secondPaneKey is
    /// deliberately identity-only, per paneIdentityFields' header, so a
    /// transient resolution flip can't remount the pane) no on-screen signal
    /// that anything had changed. The PRIMARY pane already falls back to
    /// `noProjectPlaceholder` in exactly this situation (`primaryPane`'s
    /// combined `if let name = selection, let p = ... else`); the second
    /// pane had no equivalent. This is the detection half of that fix --
    /// Mission 800 t-3678bba0 ("second pane sticks on the wrong project"):
    /// an unreadable blank is indistinguishable from "stuck".
    static func secondPaneMissingProjectName(content: PaneContent?,
                                             projects: [CommandemProject]) -> String? {
        guard case .project(let name)? = content else { return nil }
        guard !projects.contains(where: { $0.name == name }) else { return nil }
        return name
    }

    private var resolvedPrimaryProject: CommandemProject? {
        selection.flatMap { n in model.projects.first { $0.name == n } }
    }
    private var resolvedSecondProject: CommandemProject? {
        if case .project(let s)? = secondaryContent {
            return model.projects.first { $0.name == s }
        }
        return nil
    }

    /// The detail column with the Admiral drawer over its right edge. Its own
    /// view type keeps the window body under the type-check ceiling.
    @ViewBuilder private var admiralDetail: some View {
        AdmiralPanelHost(panel: admiralPanel, model: model, registry: chatRegistry) { detailPanes }
    }

    @ViewBuilder private var detailPanes: some View {
        // SIMPLE LAYOUT (phase 169, owner-directed strategy change): render
        // the detail area with the structural chain FLATTENED -- one pane, no
        // DraggableSplit, no companion, minimal nesting between the pane root
        // and the content. Two jobs at once:
        //   RELIEF: a usable app today while the wedge class is still open.
        //   BISECT: the field experiment the instruments cannot run for us.
        //     Five graphs and seven sub-regions all report clean-or-stale
        //     while a ~1300-frame recursion runs, so the next discriminator
        //     has to be structural SUBTRACTION, not another counter. If
        //     wedges continue with the split and companion structurally
        //     ABSENT, the whole structural-chain hypothesis is dead and the
        //     search moves to the pane's own content composition; if they
        //     stop, the removed structure is convicted by the strongest
        //     evidence this campaign can produce.
        // Every wedge line carries mode=simple|full so no future line is
        // ambiguous about which composition produced it.
        if simpleLayout {
            let _ = { RenderWatch.layoutMode = "simple" }()
            IsolatedHost(key: primaryPaneKey, label: "primary",
                         names: Self.primaryKeyNames) {
                primaryPane.tint(hostAccent).themedForeground()
                    .background(PaneMarker(id: primaryPaneMarkerID))
            }
        } else {
            fullDetailPanes
        }
    }

    private var projectSplitMinimums: (first: CGFloat, second: CGFloat)? {
        guard selection != nil, case .project? = secondaryContent else { return nil }
        return PaneSplitGeometry.projectMinimumWidths
    }

    @ViewBuilder private var fullDetailPanes: some View {
        let _ = { RenderWatch.layoutMode = "full" }()
        // ONE container, always the same shape. The second pane collapses to zero
        // when there's no companion/secondary content, instead of the whole
        // DraggableSplit being swapped for a bare `primaryPane`. Swapping the
        // container shape re-homed primaryPane in the view tree and tore down the
        // PERSISTENT ChatPaneView -- a one-frame blank flash on every project
        // switch that showed/hid the roadmap companion. See DraggableSplit's
        // `collapsed`. Even 50/50 default that remembers a resize; side by side
        // by default, stacked top/bottom when the user prefers it.
        let companion = roadmapCompanionProject
        DraggableSplit(axis: paneSplitVertical ? .vertical : .horizontal,
                       fraction: preferenceBinding(\.paneSplit),
                       // launchReserveSecondPane keeps the split OPEN from the
                       // first frame when prefs predict a second pane, so the
                       // real content (companion at launch-settle, pin at first
                       // snapshot) replaces a ghost IN PLACE instead of
                       // re-splitting the window (see LaunchPaneReservation).
                       collapsed: secondaryContent == nil && companion == nil
                                  && !launchReserveSecondPane,
                       horizontalMinimums: projectSplitMinimums) {
            // Each pane renders behind its OWN IsolatedHost: the structural
            // freeze fix. Every freeze capture ended in one NSHostingView
            // layout pass spanning sidebar + detail + composer + chrome, so a
            // deep pane hierarchy (detail:Chat, detail:Roadmap, detail:Diff in
            // the pane labels) wedged the whole window; leaf fixes made passes
            // cheaper but never changed that shape. With a host per pane, a
            // pane's layout runs in its own subgraph: it cannot stall the
            // sidebar, the chrome, or the SIBLING pane (the 2026-07-26
            // composer-indicator incident was exactly pane-to-pane
            // re-measurement). DraggableSplit stays in the window graph -- it
            // assigns explicit frames, so the hosts just fill (IsolatedHost
            // reports no intrinsic size) and no measurement crosses the
            // boundary. The hosts sit INSIDE the split's stable three-child
            // tree, so the persistent ChatPaneView keeps its position and its
            // NSHostingView lives for the window's lifetime -- chats reattach,
            // never restart. Environment does not cross the boundary; the
            // themed accent is re-applied per pane (hostAccent), and the
            // window appearance (colorScheme) inherits through AppKit.
            //
            // The KEYS carry every by-value capture the pane content reads
            // from this window (see IsolatedHost's doc): the selection + the
            // resolved CommandemProject SNAPSHOT (so a stream tick that
            // changes check results / agent phase / dirMissing still reaches
            // the banners — those arrive as a value, not via @Observable) +
            // the accent inputs. A composer keystroke changes none of them,
            // so typing no longer re-renders the hosted panes; a data tick
            // reassigns at most once per changed project, a few times a
            // minute instead of per keystroke.
            IsolatedHost(key: primaryPaneKey, label: "primary",
                         names: Self.primaryKeyNames) {
                primaryPane.tint(hostAccent).themedForeground()
                    .background(PaneMarker(id: primaryPaneMarkerID))
            }
        } second: {
            IsolatedHost(key: secondPaneKey(companion), label: "second",
                         names: Self.secondKeyNames) {
                secondPaneContent(companion).tint(hostAccent).themedForeground()
                    .background(PaneMarker(id: secondPaneMarkerID(companion)))
            }
        }
        // WINDOW-graph layout-pass beacon (field wedge 38): this background
        // lives in the WINDOW's own graph -- the one graph the per-pane
        // IsolatedHost split leaves without a beacon site, which is exactly
        // where the 08:45Z unsaturated scroll wedge ran its 1100-frame stack
        // re-layout while every pane-content counter read +0. Feeds the
        // winlayout= wedge-line field; O(1) per window-graph pass.
        .background(LayoutBeaconProbe(counter: .window))
    }

    // Every BY-VALUE input the titlebar sections DISPLAY (button states and the
    // approvals + Notifications badges). Drives
    // TitlebarBarAccessory's keyed update -- see its doc for why a missed
    // input goes stale rather than storming.
    private var titlebarKey: [AnyHashable] {
        var key = [AnyHashable(selection ?? ""), AnyHashable(secondaryContent != nil),
                   AnyHashable(paneSplitVertical), AnyHashable(sidebarCollapsed),
                   AnyHashable(homeActive), AnyHashable(selectMode)]
        key.append(contentsOf: Self.titlebarNotificationKey(
            count: needsYouBadgeCount, active: needsYouActive,
            complete: model.effectiveReviewProjection.isComplete))
        key.append(contentsOf: [
            AnyHashable(sidebarActivity.rawValue),
            AnyHashable(roadmapCompanionProject != nil),
            AnyHashable(model.pendingApprovals.count),
            AnyHashable(model.effectiveReviewTotal ?? -1),
            AnyHashable(hostAccentName), AnyHashable(hostThemeGen),
            AnyHashable(savedViews.revision),
            AnyHashable(showSavedViews),
        ])
        return key
    }

    /// The title bar is hosted in a separate NSHostingView and only receives a
    /// new root when its key changes. Keep the Notifications values explicit so
    /// clearing the count or opening/closing the center cannot leave stale bell
    /// chrome until some unrelated project/window change occurs.
    static func titlebarNotificationKey(count: Int, active: Bool, complete: Bool = true) -> [AnyHashable] {
        [AnyHashable(active), AnyHashable(count), AnyHashable(complete)]
    }

    // The primary pane's identity/value key: reassign the isolated rootView
    // when (and only when) one of these changes. selection + the project
    // VALUE snapshot + the accent inputs; chat/viewState objects are
    // registry-held per name (covered by selection) and observed inside.
    //
    // The chat identity rides as a replacement GENERATION, not the raw
    // ObjectIdentifier? (field wedges 27+, 2026-08-13 -- ChatIdentityMemo's
    // header carries the full story). The raw id's nil -> instance flip was a
    // CREATION ECHO: the pane itself creates the chat on first visit, so the
    // next window body eval remounted the freshly populated pane -- 5.5-31s+
    // wedges on the field composition, then auto-restart, then an empty
    // registry making the NEXT switch do it again. The generation bumps only
    // on a genuine instance replacement (2026-08-09 blank-transcript
    // backstop, kept -- including replacement through an intervening
    // eviction), so that path still remounts promptly.
    private var primaryPaneKey: [AnyHashable] {
        // Identity from the DECLARED selection, never a model.projects lookup --
        // the same churn-proofing as secondPaneKey (phase 46): resolving the
        // struct let `fields` flip nil<->found on a wholesale projects reassign
        // and remount the primary pane. Identity must not CREATE or reap: see
        // existingChat(for:) (chatRegistry is independent of model.projects).
        let chatID = selection.flatMap { chatRegistry.existingChat(for: $0).map(ObjectIdentifier.init) }
        let chatGen = primaryChatMemo.component(project: selection, id: chatID)
        let currentlyResolved = selection.map { name in
            model.projects.contains(where: { $0.name == name })
        } ?? false
        let resolved = primaryResolutionMemo.component(
            project: selection, isResolved: currentlyResolved)
        return [AnyHashable(selection ?? ""), AnyHashable(resolved),
                AnyHashable(paneIdentityFields(selection)), AnyHashable(chatGen),
                AnyHashable(hostAccentName), AnyHashable(hostThemeGen)]
    }

    /// Component names for the reassign log, index-matched to primaryPaneKey.
    static let primaryKeyNames = ["selection", "resolved", "fields", "chatgen", "accent", "themegen"]
    /// Index-matched to secondPaneKey.
    // MUST stay in lockstep with secondPaneKey's element order and COUNT: a
    // mismatch makes the attribution line report "shape" instead of naming the
    // component that flipped, which is the one thing this instrument exists
    // for. PaneKeyNamesTests pins the count.
    /// Which roadmap the COMPANION shows: the full RoadmapView or the glance.
    ///
    /// A persisted preference, not just an env var, because a GUI process
    /// inherits launchd's environment and never the shell's -- the same trap
    /// the local-model setting hit. Settings > General exposes it; the env var
    /// still wins as a per-launch override.
    ///
    /// DEFAULT IS THE FULL PANE, on the evidence that was missing the first
    /// two times it was defaulted on (and reverted after freezing the owner).
    ///
    /// What was wrong before was not the numbers but the HARNESS: both flips
    /// were argued from `TickCostProbeTests`, which hosts RoadmapView ALONE in
    /// one NSHostingView. The companion never lives alone -- it is `second()`
    /// inside DraggableSplit, under a GeometryReader, where layout negotiation
    /// multiplies with depth x children. An isolated probe cannot see that,
    /// and the field said so: with the glance companion a wedge sample held
    /// ZERO StackLayout and ZERO explicitAlignment frames; with the full one,
    /// 213 and 196.
    ///
    /// What changed, in order:
    ///  - CompanionSlotProbeTests measures the pane IN THIS SLOT (the real
    ///    DraggableSplit), reproducing in 0.755s what needed a 90s soak.
    ///  - A per-section bisect put 90% of the cost in `missions`, and +1582us of
    ///    that in its HEADER -- the segmented Picker, an AppKitPopUpAdaptor
    ///    doing uncached CFBundle lookups every pass. Two plain Buttons: ~59us.
    ///  - workflowSplit walked every mission from the body each change; memoized.
    ///  - 3238us -> 1463us per published change.
    ///  - THE SOAK, which is what actually licenses this:
    ///    COMMANDEM_SOAK_SECOND=roadmap COMMANDEM_COMPANION_FULL=1, the
    ///    assembled window under real typing/churn load, 3/3 clean, with
    ///    RoadmapView in every run's eval census proving the knob engaged.
    ///
    /// The glance stays one toggle away. If this regresses, the fast signal is
    /// the slot probe's absolute bound; the honest signal is a soak.
    /// The ENV half is read ONCE (see CountingHostingView.constraintQuiet for
    /// the incident): this is consulted from the companion's body, i.e. a
    /// render path, and ProcessInfo.environment materialises the whole
    /// environment dictionary on every read. The DEFAULTS half stays live, so
    /// the Settings toggle still takes effect without a relaunch -- a defaults
    /// read is cheap, an environment read is not.
    private static let companionFullEnv: String? =
        ProcessInfo.processInfo.commandemEnv("COMPANION_FULL")

    static var companionUsesFullPane: Bool {
        switch companionFullEnv {
        case "1": return true
        case "0": return false
        default:
            let d = TestPrefsOverride.defaults
            return d.object(forKey: "commandem.companionFullPane") as? Bool ?? true
        }
    }

    static let secondKeyNames = ["content", "companion", "fields", "chatgen",
                                 "accent", "themegen", "reserve"]

    // Both pane keys now derive identity fields from the DECLARED target name
    // via paneIdentityFields (see primaryPaneKey / secondPaneKey), so neither a
    // stream snapshot's live display fields (the 2026-08-13 identity-only fix)
    // NOR a transient missing-project on a wholesale projects reassign (the
    // phase 46 resolution-presence fix) can flip a key and remount the pane.
    // Display fields flow LIVE by reference through PaneProjectBox / PaneRoot
    // (PaneLiveValue.swift): a data tick re-evaluates one inner body with
    // identity preserved; only a genuine pane-identity change remounts.

    // The second pane's key: the pane composition (PaneContent is Hashable;
    // .image URLs and .file paths are identity), the roadmap companion, the
    // resolved project snapshot for a pinned .project/.file pane, the project
    // name list (the accessory picker + the Files pane read it by value), and
    // the accent inputs.
    /// What each pane shows, for FindShortcutController's Cmd+F routing
    /// ("" when a pane shows nothing Cmd+F can target).
    private var primaryPaneMarkerID: String {
        selection.map { FindShortcutController.Pane.project($0, secondary: false).markerID } ?? ""
    }

    private func secondPaneMarkerID(_ companion: String?) -> String {
        if case .project(let name)? = secondaryContent {
            return FindShortcutController.Pane.project(name, secondary: true).markerID
        }
        if secondaryContent == nil, let companion {
            return FindShortcutController.Pane.companion(companion).markerID
        }
        return ""
    }

    private func secondPaneKey(_ companion: String?) -> [AnyHashable] {
        // Pane IDENTITY is the DECLARED target, NOT whether it currently
        // resolves in model.projects. Deriving `fields` (and gating chatID) on
        // a `model.projects.first { ... }` lookup let the key flip nil<->found
        // every time the stream reassigned the array wholesale (phase 46: the
        // soak's 4 streaming chats churn `projects`; the field's agent runs do
        // too). Each flip remounts the companion host, and a remount is a
        // recursive RootGeometry/StackLayout MOUNT transaction -- the detail:Diff
        // wedge (`second[content,fields]` in the reassign log; views=none, all
        // settled-content beacons stale, so the cost is the mount, not layout of
        // content). The sibling display-field version of this bug was closed
        // 2026-08-13 by reducing the fields to identity-only; this closes the
        // remaining resolution-PRESENCE vector by keying on the declared name,
        // which a transient missing-project can no longer flip.
        let declaredName: String?
        switch secondaryContent {
        case .project(let s): declaredName = s
        case .file(let proj, _): declaredName = proj
        default: declaredName = nil
        }
        var chatID: ObjectIdentifier?
        if case .project(let s)? = secondaryContent {
            // chatRegistry is independent of model.projects, so this lookup is
            // stable across a projects reassign (and it never CREATES a chat).
            chatID = chatRegistry.existingChat(for: s, secondary: true).map(ObjectIdentifier.init)
        }
        // Replacement generation, not the raw id -- the same creation-echo
        // de-remount as primaryPaneKey (see ChatIdentityMemo).
        let chatGen = secondChatMemo.component(project: declaredName, id: chatID)
        return Self.secondKeyComponents(
            content: secondaryContent, companion: companion ?? "",
            fields: AnyHashable(paneIdentityFields(declaredName)), chatGen: AnyHashable(chatGen),
            accent: hostAccentName, themeGen: hostThemeGen,
            reserve: launchReserveSecondPane)
    }

    /// Identity-only key fields from a DECLARED pane target NAME, never a
    /// model.projects lookup -- so a wholesale array reassign that momentarily
    /// omits the project can't flip the key and remount the pane (phase 46). A
    /// project's working dir is functionally determined by its unique name, so
    /// the name alone is sufficient identity; resolving the struct only
    /// reintroduced the nil<->found flip this exists to avoid.
    private func paneIdentityFields(_ name: String?) -> [AnyHashable] {
        guard let name else { return [AnyHashable("none")] }
        return [AnyHashable(name)]
    }

    /// The second pane's key, as a PURE function of its inputs.
    ///
    /// It exists so the count can be asserted. The names array is
    /// INDEX-MATCHED to this key, and when the two drift the reassign log
    /// misnames the component that flipped -- the one thing the instrument is
    /// for. That drift is not hypothetical: the project NAME LIST was removed
    /// from the names array (and a test written to keep it out) while the key
    /// itself kept building it, so for that period the pinned pane still
    /// remounted on every project-list change AND every attribution past index
    /// 3 was off by one. A test over the names array alone could not see it;
    /// a test over THIS can.
    static func secondKeyComponents(content: PaneContent?, companion: String,
                                    fields: AnyHashable, chatGen: AnyHashable,
                                    accent: String, themeGen: Int,
                                    reserve: Bool) -> [AnyHashable] {
        // `reserve` is a real content input: while set, an otherwise-empty
        // second slot renders the launch ghost, and IsolatedHost content is
        // frozen between key changes -- omit it and the ghost never appears
        // (or never clears) because the reassign that would swap it in/out
        // has no key flip to ride.
        [AnyHashable(content), AnyHashable(companion), fields, chatGen,
         AnyHashable(accent), AnyHashable(themeGen), AnyHashable(reserve)]
    }

    // Tell the registry which projects' chats are ON SCREEN (primary selection
    // + a pinned .project second pane) so neither eviction path in chat(for:)
    // can reap a hosted instance out from under its pane (the 2026-08-09
    // blank-transcript field report: launch's staggered armed-resume lookups
    // evicted the displayed pane's stopped chat, and the keyed host then
    // observed the dead object). Called from the selection/secondaryContent
    // onChanges and the launch restore; both fire AFTER the state changed, so
    // reading current state here is correct.
    private func updateDisplayedChats() {
        var d = Set<String>()
        if let sel = selection { d.insert(ChatRegistry.storageKey(for: sel)) }
        if case .project(let s)? = secondaryContent {
            d.insert(ChatRegistry.storageKey(for: s, secondary: true))
        }
        chatRegistry.setDisplayed(d)
    }

    // The second pane's content, extracted from the DraggableSplit closure so
    // the IsolatedHost wrap stays a single small expression (the window body's
    // type-checker budget is already spent).
    @ViewBuilder private func secondPaneContent(_ companion: String?) -> some View {
        if let content = secondaryContent {
            secondaryPane(content)
        } else if let name = companion {
            // No .id(name): the companion PERSISTS across project switches
            // and reloads via its own .task(id: project) instead of a full
            // teardown/rebuild -- a profiled switch-lag cost. (RoadmapView
            // resets its transient drafts on the project change.)
            // The GLANCE, not the full editor (2026-08-19, causal readout):
            // mounting the full RoadmapView here is what wedged launches --
            // the deferral experiment moved the wedge with the mount. The
            // glance mounts two Texts; the editor mounts on explicit request.
            // COMPANION A/B (2026-08-20). The glance exists because mounting
            // the FULL RoadmapView here wedged launches -- proven causally by
            // the deferral experiment, which moved the wedge with the mount.
            // Since then the pane's mission list AND its campaigns became
            // documents and its mount fell 2.8x -> 1.6x against the glance, so
            // the question "can the companion just BE the full pane?" is now
            // an empirical one, and it was answered.
            //
            // A/B RESULT (2026-08-20, 3 reps per arm, knob validated by a
            // `second[companion]` reassign in EVERY rep -- two earlier attempts
            // measured nothing because an empty support dir meant no projects
            // and no companion at all): the full pane showed NO wedge and NO
            // first-frame penalty. Glance 198/200/132ms against full
            // 141/191/131ms, distributions fully overlapping, zero STALL/HANG
            // in either arm. So the full pane is the DEFAULT companion again,
            // which is what the owner asked for; the ~45ms mount difference the
            // probe measures is lost against everything else a launch does.
            //
            // AND THE FIELD REFUTED THE DEFAULT WITHIN THE HOUR (2026-08-20
            // 10:18Z). The owner froze again with the full pane mounted. The
            // honest reading is NOT that the pane is convicted -- the machine
            // was at load 118 on 16 cores, 7.4x saturation, with Spotlight,
            // Mail and an unrelated process piling on, and at that load everything freezes.
            // What IS convicted is the decision: the A/B ran at ~0.2 load/core
            // and its own write-up called that "the favourable case, not the
            // worst one", and then the default was flipped anyway. A test that
            // cannot see the failure mode is not permission to ship past it.
            //
            // So the DEFAULT became the glance again, with the full pane
            // opt-in via COMMANDEM_COMPANION_FULL=1, pending an A/B UNDER
            // LOAD rather than another quiet one.
            //
            // SUPERSEDED (cd54abaa, 2026-08-21; kept for the record): the
            // third flip is the one that stood, because the evidence finally
            // matched the demand -- CompanionSlotProbeTests measures the pane
            // in the REAL split slot (bisect-convicted Picker -> two Buttons,
            // workflowSplit memoized, 3238us -> ~1435us/change, absolute
            // 2500us gate), and the full-mode soak ran 3/3 clean with
            // RoadmapView in every eval census proving the knob engaged. The
            // FULL pane is the default today (companionUsesFullPane falls
            // back true); the glance stays one Settings toggle away.
            ProjectRoadmapCompanion(project: name, model: model,
                full: Self.companionUsesFullPane,
                onClose: { hideSecondPane() },
                onOpenFull: { chatRegistry.viewState(for: name).tab = .roadmap })
                .background(DesktopMiddleGestureRegion(
                    paneKey: "companion|" + name, project: name, secondary: true,
                    identity: "companion|" + name))
                // COMPANION ATTRIBUTION (2026-08-19): the 04:11Z wedge finally
                // put OUR code in the recursion -- RoadmapView value copies,
                // SelectionOverlay updates, TextField adaptors -- and this
                // companion mounts beside EVERY chat, so its cost has been
                // billed to pane=detail:Chat all along. This beacon makes the
                // next wedge line say `companion` instead of leaving the pane
                // label to lie.
                .background(LayoutBeaconProbe(counter: .content, sub: .companion))
        } else if launchReserveSecondPane {
            // The launch ghost: holds the reserved split geometry until the
            // real second pane mounts at its protected time. Deliberately as
            // shallow as a view gets (one spinner over the pane background)
            // -- it exists to occupy SPACE at frame 1, never to cost layout.
            ZStack {
                Color(nsColor: .windowBackgroundColor).opacity(0.4)
                ProgressView().controlSize(.small)
            }
        }
    }

    // The themed accent, re-derived for the isolated pane hosts. The window
    // root applies it via .tint (CommandemApp.themeAccent), but that travels
    // in the SwiftUI ENVIRONMENT, which does not cross an IsolatedHost
    // boundary -- without this the detail panes would silently fall back to
    // the system accent while the sidebar kept the theme. Same derivation as
    // CommandemApp.themeAccent; @AppStorage keeps it live on a theme change.
    // colorScheme needs no such bridge: .preferredColorScheme sets the
    // window's NSAppearance, which a nested NSHostingView inherits via AppKit.
    private var hostAccent: Color? {
        _ = hostThemeGen  // re-derive when a theme is imported/activated
        if let t = ThemeStore.current { return Color(hex: t.accent) }
        return AccentChoice(rawValue: hostAccentName)?.color
    }

    // The project whose roadmap should fill the free second pane, or nil when the
    // companion shouldn't show (no selection, dismissed, or no polaris.toml).
    /// Gate the companion behind launch settling. TRIGGER DE-OVERLAP, and an
    /// EXPERIMENT, both stated plainly (2026-08-19): the companion's mount is
    /// a full second-pane remount (a HOST reassign), and tonight it landed at
    /// wedge ONSET in four separate launch wedges (`lastReassign=
    /// second[companion] ... (mid-wedge)` at 01:37, 04:30, 05:14, 06:06) --
    /// always ~5-10s after launch, exactly when the first stream snapshot
    /// lands and the window does its biggest layout. Correlation, not proven
    /// cause; the beacons cannot attribute an alignment pass (their recorded
    /// blind spot). So this delays the companion mount ~4s past first
    /// snapshot, which converts the correlation into a TESTABLE prediction:
    /// if the launch wedge MOVES to ~4s later, the companion mount is causal
    /// (fix confirmed as more than palliative); if the wedge keeps firing at
    /// snapshot-time WITHOUT the companion mounted, the companion is
    /// exonerated for real -- either outcome is information the next session
    /// can act on, unlike another silent tweak. Cost: the roadmap sidebar
    /// appears ~4s after launch instead of immediately. It re-runs on every
    /// later evaluation instantly (settled latches true once).
    @State private var launchSettled = false
    // Owner report 2026-10-29 ("the resizable sections like project news --
    // i drag to resize, then release and it snaps back"): CommandemStream's
    // snapshot decode is deliberately lossy per project, so a single tick
    // can omit an otherwise-still-registered project from model.projects.
    // Without this memo a bare `model.projects.first(where:)` lookup below
    // flipped to nil on exactly that tick, remounting the companion (a
    // brand-new ResizableSectionsNativeView starting at its 50/50 default)
    // until the next snapshot resolved -- the resolution-presence class
    // PaneResolutionMemo already closes for primaryPaneKey, applied here.
    @State private var companionResolutionMemo = CompanionResolutionMemo()

    private var roadmapCompanionProject: String? {
        guard launchSettled, !roadmapCompanionHidden, let name = selection,
              let p = companionResolutionMemo.project(selection: name, projects: model.projects),
              !p.workingDir.isEmpty,
              hasCommandemToml(name, p.workingDir),
              // Never DOUBLE the roadmap: with the primary pane already on the
              // Roadmap tab, the companion rendered a SECOND full RoadmapView
              // of the same project -- twice the ~30-row layout depth in one
              // window (the 2026-08-09 detail:Roadmap wedge investigation).
              // Overview renders a RoadmapView too (surface .overview).
              chatRegistry.viewState(for: name).tab != .roadmap,
              chatRegistry.viewState(for: name).tab != .overview
        else { return nil }
        return name
    }

    // Cache-hit path for the steady state (same selection re-rendering on data
    // ticks): no syscall. A miss (the frame right after a selection change,
    // before refreshCompanionToml runs) falls back to a single live stat so the
    // companion never flickers; the refresh then populates the cache.
    private func hasCommandemToml(_ name: String, _ workingDir: String) -> Bool {
        if companionTomlName == name { return companionTomlExists }
        return commandemManifestExists(inDir: workingDir)
    }

    // Populate the polaris.toml cache for the selected project. Called from the
    // selection onChange (and the post-load restore), never from a view body.
    private func refreshCompanionToml(_ sel: String?) {
        companionTomlName = sel
        guard let sel, let p = model.projects.first(where: { $0.name == sel }),
              !p.workingDir.isEmpty else {
            companionTomlExists = false
            return
        }
        companionTomlExists = commandemManifestExists(inDir: p.workingDir)
    }

    // workbenchLaneProject synthesizes a minimal CommandemProject for a
    // selected lane that is NOT in model.projects -- true of every lane now
    // that the stream excludes them by default (CommandemStream.
    // streamArguments). Before that change, selecting a lane (its
    // sidebar row, or an item in rowMenu's "Workbenches" submenu) opened
    // its full detail pane because the lane WAS a model.projects entry;
    // this keeps that working without re-widening the stream. Only the
    // fields chat/files/diff actually key off (name, workingDir) plus the
    // git summary `workbench ls` already reports are populated -- every
    // merged-status field stays nil, same as any other source gap
    // (CommandemProject's contract throughout: a field with no data from
    // a source stays nil, never a crash). Recomputed from
    // workbenchLaneCache on every call rather than written into
    // model.projects, so it can never go stale across a stream tick (the
    // cache is untouched by stream ticks) and never collides with the
    // next snapshot's wholesale array replacement.
    private func workbenchLaneProject(named name: String) -> CommandemProject? {
        for (base, lanes) in workbenchLaneCache.lanes {
            for lane in lanes where lane.projectName(base: base) == name {
                return CommandemProject(
                    name: name, workingDir: lane.dir, isPeriodic: nil, checkOK: nil,
                    checkResults: nil, error: nil, runningPID: nil, lastCompletion: nil,
                    git: GitStatus(branch: lane.branch, dirty: lane.dirty, ahead: lane.ahead,
                                   behind: lane.behind, lastCommitTime: nil, lastCommitSubject: nil),
                    gh: nil, agent: nil, claude: nil, vscodeOpen: nil, tags: nil, group: nil,
                    bucket: nil, suggest: nil, links: nil)
            }
        }
        return nil
    }

    @ViewBuilder private var primaryPane: some View {
        if let name = selection,
           let p = model.projects.first(where: { $0.name == name }) ?? workbenchLaneProject(named: name) {
            // PaneRoot: the project value arrives LIVE via the box (see
            // PaneLiveValue.swift), so the IsolatedHost key no longer carries
            // volatile fields and a data tick re-evaluates instead of
            // REMOUNTING (the field-day wedge mechanism).
            PaneRoot(box: primaryPaneBox, initial: p) { live in
                ProjectDetailView(project: live, model: model,
                                  chat: chatRegistry.chat(for: live.name),
                                  state: chatRegistry.viewState(for: live.name),
                                  chatRegistry: chatRegistry,
                                  openRoadmapRef: { ref in
                    openRoadmapReference(ref, project: live.name,
                                         sourceIsSecondary: false)
                }, onOpenCrossSearchResult: openCrossSearchResult)
            }
        } else {
            // No project selected: a blank landing with a picker, NOT the full
            // command center inline. The command center lives in the elevated
            // home super-pane (the "separate command screen"), so it is never
            // collapsed into a single pane.
            noProjectPlaceholder
                .background(DesktopMiddleGestureRegion(
                    paneKey: "empty-primary", project: "", identity: "empty-primary"))
        }
    }

    // The blank primary-pane state when no project is open: point to the sidebar
    // and the command center rather than rendering the overview inline.
    private var noProjectPlaceholder: some View {
        VStack(spacing: Space.md) {
            Image(systemName: "square.on.square.dashed")
                .font(.system(size: 42, weight: .light))
                .foregroundStyle(.tertiary)
            Text("No project open").font(.title3.weight(.semibold))
            Text("Choose a project from the sidebar, or open Bridge to browse all of them.")
                .font(.callout).foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .frame(maxWidth: 340)
            Button {
                openHome()
            } label: {
                Label("Open " + ProductWorkspace.bridge.title,
                      systemImage: ProductWorkspace.bridge.systemImage)
            }
            .buttonStyle(.borderedProminent)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .padding()
    }

    // The second pane's placeholder when its pinned/followed project no
    // longer resolves (removed from the registry). See
    // secondPaneMissingProjectName's header: before this, the pane simply
    // rendered nothing here, which read as the pane being stuck rather than
    // as the project being gone. "Close this pane" is the one clear escape
    // (mirrors the pin accessory's own "Hide this pane"); it never silently
    // re-points at another project on its own.
    private func secondPaneMissingPlaceholder(_ name: String) -> some View {
        VStack(spacing: Space.md) {
            Image(systemName: "questionmark.square.dashed")
                .font(.system(size: 36, weight: .light))
                .foregroundStyle(.tertiary)
            Text("\(name) is no longer tracked").font(.title3.weight(.semibold))
            Text("This pane was showing \(name), which has been removed from commandem.")
                .font(.callout).foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .frame(maxWidth: 320)
            Button {
                hideSecondPane()
            } label: {
                Label("Close this pane", systemImage: "xmark.square")
            }
            .buttonStyle(.borderedProminent)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .padding()
    }

    // Home's command-center super-pane (OverviewView) was removed when Home
    // merged into the Bridge (Mission m-fd46e6ce); openHome opens the Bridge.

    // settingsSuperPane presents Settings as an elevated pane over the detail
    // (the command-center pattern), so the full-width space makes the form easy
    // to read + edit -- the separate Settings window was cramped. Reuses the
    // real SettingsWindowView content. Esc / the x / the gear dismiss.
    @ViewBuilder private var settingsSuperPane: some View {
        VStack(spacing: 0) {
            HStack(spacing: 6) {
                Image(systemName: "gearshape.fill").foregroundStyle(Color.accentColor)
                Text("Settings").font(.headline)
                Spacer()
                Button {
                    withAnimation(Motion.animation(.easeInOut(duration: 0.2))) { settingsActive = false }
                } label: {
                    Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary).font(.title3)
                }
                .buttonStyle(.borderless)
                .keyboardShortcut(.cancelAction)
                .help("Close Settings (Esc)")
            }
            .padding(.horizontal, Space.md).padding(.vertical, Space.sm)
            Divider()
            // 190pt nav + a 720pt form: wide enough that no label wraps and no
            // popup value truncates, narrow enough to stay readable.
            SettingsWindowView(model: model)
                .frame(maxWidth: 920, alignment: .leading)
                .frame(maxWidth: .infinity)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .themedSurface(.surface, fallback: .regularMaterial)
        .overlay(alignment: .leading) {
            Rectangle().fill(.black.opacity(0.12)).frame(width: 0.5)
        }
        .shadow(color: .black.opacity(0.18), radius: 16, x: -2)
        .transition(.move(edge: .top).combined(with: .opacity))
    }

    // needsYouSuperPane presents the unified "Inbox" destination (titled
    // "Needs You" from the owner's 2026-10-28 Option C merge -- see
    // docs/design-needs-you-view.md -- until the 2026-10-29 rename back
    // to "Inbox") as an elevated pane over the detail, the SAME host
    // pattern as Home/Settings -- replacing the former dedicated
    // Notifications super-pane plus the standalone Approvals/Inbox
    // sheets with ONE tabbed pane: Approvals (rich ApprovalCard +
    // keyboard flow), Review (the keyboard-driven work queue, renamed
    // from "Inbox" the same day the super-pane itself took that name),
    // Notifications (history + dismiss/preference machinery, unchanged).
    // Opening a project from a row closes the pane. Esc / the xmark
    // dismiss.
    @ViewBuilder private var needsYouSuperPane: some View {
        NeedsYouView(
            model: model,
            tab: $needsYouTab,
            onOpenProject: { proj in
                withAnimation(Motion.animation(.easeInOut(duration: 0.2))) { needsYouActive = false }
                model.navigateFromNotification(to: proj, currentSelection: selection)
            },
            onOpenReview: { project, number in
                openReviews(focus: "\(project)#\(number)")
            },
            onClose: {
                withAnimation(Motion.animation(.easeInOut(duration: 0.2))) { needsYouActive = false }
            }, inboxOnlyItems: sidebarNeedsYouProjection.inboxOnlyItems)
        .themedSurface(.surface, fallback: .regularMaterial)
        .overlay(alignment: .leading) {
            Rectangle().fill(.black.opacity(0.12)).frame(width: 0.5)
        }
        .shadow(color: .black.opacity(0.18), radius: 16, x: -2)
        .transition(.move(edge: .top).combined(with: .opacity))
    }

    @ViewBuilder private var weekSuperPane: some View {
        VStack(spacing: 0) {
            HStack(spacing: 6) {
                Image(systemName: "calendar.badge.clock").foregroundStyle(Color.accentColor)
                Text("Week").font(.headline)
                Spacer()
                Button {
                    withAnimation(Motion.animation(.easeInOut(duration: 0.2))) { weekActive = false }
                } label: {
                    Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary).font(.title3)
                }
                .buttonStyle(.borderless)
                .keyboardShortcut(.cancelAction)
                .help("Close Week (Esc)")
            }
            .padding(.horizontal, Space.md).padding(.vertical, Space.sm)
            Divider()
            WeekView(model: model, onOpenProject: { project in
                withAnimation(Motion.animation(.easeInOut(duration: 0.2))) { weekActive = false }
                model.navigate(to: project, reason: "opened from Week")
            }, onOpenMission: { project, mission in
                let state = chatRegistry.viewState(for: project)
                state.tab = .roadmap
                state.roadmapFocus = TranscriptDoc.RoadmapRef(mission: mission)
                withAnimation(Motion.animation(.easeInOut(duration: 0.2))) { weekActive = false }
                model.navigate(to: project, reason: "opened Week mission")
            }, onWorkMission: { project, mission, title in
                let state = chatRegistry.viewState(for: project)
                state.tab = .chat
                MissionChatDraft.stage(CommandemWeek.workDraft(
                    project: project, mission: mission, title: title),
                    project: project, commandemPath: model.commandemPath)
                withAnimation(Motion.animation(.easeInOut(duration: 0.2))) { weekActive = false }
                model.navigate(to: project, reason: "worked on Week mission")
                model.flash("Drafted \(project)#\(mission) in chat. Review and send.")
            }, onOpenSession: { project, sessionID, agent, account in
                let state = chatRegistry.viewState(for: project)
                state.selectSession(sessionID, agent: agent, account: account)
                withAnimation(Motion.animation(.easeInOut(duration: 0.2))) { weekActive = false }
                model.navigate(to: project, reason: "opened Week conversation evidence")
            }, onOpenReceipt: { runID in
                withAnimation(Motion.animation(.easeInOut(duration: 0.2))) { weekActive = false }
                replayRunID = runID
                replayCompareRunID = nil
                replayReturn = nil
                openWorkPane(.replay)
            }, onOpenTheater: { theater in
                // Reuse the EXACT filter key RoadmapBoardView's own theater
                // rail already writes on tap ("commandem.plan.theater",
                // @AppStorage) rather than inventing a second seam -- the
                // Plan board reads it at init, so opening it right after
                // setting it shows that theater's cards pre-filtered.
                UserDefaults.standard.set(theater, forKey: "commandem.plan.theater")
                withAnimation(Motion.animation(.easeInOut(duration: 0.2))) { weekActive = false }
                openWorkPane(.plan)
            })
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .themedSurface(.surface, fallback: .regularMaterial)
        .overlay(alignment: .leading) {
            Rectangle().fill(.black.opacity(0.12)).frame(width: 0.5)
        }
        .shadow(color: .black.opacity(0.18), radius: 16, x: -2)
        .transition(.move(edge: .top).combined(with: .opacity))
    }

    // Keep the existing sheet's construction out of the body type-check budget.
    private var observedPendingWindowCommand: String? {
#if DEBUG
        return GuidedAppTestDriverSlice.evaluatedPendingWindowCommand(
            model: model, generation: guidedAppTestDriverGeneration)
#else
        return model.pendingWindowCommand
#endif
    }

    @ViewBuilder private var guidedCreationSheet: some View {
#if DEBUG
        if let fixture = GuidedAppTestDriverSlice.creationFixture(model: model,
                                                                  generation: guidedAppTestDriverGeneration) {
            GuidedNewView(fixtureCreationProbe: fixture.probe, model: model,
                          fixtureBlueprints: [GuidedBlueprint(name: fixture.blueprint,
                                                             description: "Synthetic starter.")],
                          fixtureStep: .review, fixtureSelection: fixture.blueprint,
                          fixtureName: fixture.name, fixtureBrief: fixture.brief,
                          fixtureParentDirectory: fixture.parentDirectory,
                          onCreated: guidedCreationCompleted)
        } else {
            GuidedNewView(model: model, onCreated: guidedCreationCompleted)
        }
#else
        GuidedNewView(model: model, onCreated: guidedCreationCompleted)
#endif
    }

    private func guidedCreationCompleted(_ target: CreatedProjectOpenTarget) {
#if DEBUG
        let requestID = model.requestCreatedProjectOpen(target, refresh: false)
        // Observation only, in the same actor turn as the ordinary callback.
        // Never publish a second handoff to make a fixture appear delivered.
        GuidedAppTestDriverSlice.bindCreationRequest(requestID, model: model,
                                                     generation: guidedAppTestDriverGeneration)
#else
        model.requestCreatedProjectOpen(target, refresh: false)
#endif
    }

#if DEBUG
    /// Read-only endpoint. In particular, never allocate viewState/chat here.
    private func recordGuidedAppTestDriverState(_ command: String, observation: GuidedAppTestDriverSlice.CommandObservation? = nil) {
        guard GuidedAppTestDriverSlice.enabled else { return }
        guard let window = GuidedAppTestDriverSlice.boundWindow(generation: guidedAppTestDriverGeneration) else { return }
        let resolved = resolvedPrimaryProject
        let state = selection.flatMap {
            chatRegistry.existingViewState(key: ChatRegistry.storageKey(for: $0, secondary: false))
        }
        let snapshot = GuidedAppTestDriverSlice.StateSnapshot(
            generation: guidedAppTestDriverGeneration,
            windowNumber: window.windowNumber,
            selected: GuidedAppTestDriverSlice.identity(name: selection),
            resolved: GuidedAppTestDriverSlice.identity(name: resolved?.name, directory: resolved?.workingDir),
            home: homeActive, week: weekActive, settings: settingsActive,
            notifications: needsYouActive,
            projectsSidebar: sidebarActivity == .projects,
            sidebarExpanded: !sidebarCollapsed, primaryTab: state?.tab.rawValue,
            addSheet: showingAdd, guidedSheet: showGuidedNew,
            hasAction: model.flashAction != nil,
            actionTitle: GuidedAppTestDriverSlice.actionTitle(model.flashAction?.title),
            notice: GuidedAppTestDriverSlice.notice(model.toast))
        if let observation {
            GuidedAppTestDriverSlice.receive(snapshot, observation: observation, model: model)
        } else {
            GuidedAppTestDriverSlice.receive(snapshot, command: command, model: model)
        }
    }
#endif

    private var windowDragArea: WindowDragArea {
#if DEBUG
        WindowDragArea(handle: windowHandle,
                       appTestDriverGeneration: GuidedAppTestDriverSlice.enabled ? guidedAppTestDriverGeneration : nil)
#else
        WindowDragArea(handle: windowHandle)
#endif
    }

    /// Opens the Admiral side panel from anywhere (toolbar, Bridge tile,
    /// wake delivery, an @admiral handoff). Makes sure the Admiral's chat
    /// exists so it starts, and takes any old Admiral tab out of the strips.
    private func openAdmiralPanel() {
        let names = model.projects.map(\.name)
        if let host = AdmiralTab.hostProject(in: names) {
            let ns = AdmiralTab.ensureNamespace(host: host)
            _ = chatRegistry.chat(project: host, key: ns,
                                  agent: chatRegistry.viewState(project: host, key: ns).chatAgent)
        }
        AdmiralTab.removeFromStrips(paneKeys: names.map { ChatRegistry.storageKey(for: $0) })
        admiralPanel.open()
    }

    private func selectProjectFromUser(_ name: String?) {
        model.cancelCreatedProjectOpen()
        selection = name
    }

    private var userProjectSelection: Binding<String?> {
        Binding(get: { selection }, set: { new in
            // A Cmd/Shift-click is handled by the row's tap gesture
            // (sidebarModifiedClick); List's own handling of it must not
            // navigate or deselect underneath that.
            if SidebarMultiSelect.click(flags: NSEvent.modifierFlags) != .plain, new != nil { return }
            selectProjectFromUser(new)
        })
    }

    // Cmd-click toggles a project into the multi-selection, Shift-click
    // extends a range over the painted order. Navigation (selection, detail
    // pane, chat) is untouched. Reuses bulkSelected.
    private func sidebarModifiedClick(_ kind: SidebarMultiSelect.Click, on name: String) {
        switch kind {
        case .plain:
            if !bulkSelected.isEmpty && !selectMode { bulkSelected.removeAll() }
            multiAnchor = name
        case .toggle:
            bulkSelected = SidebarMultiSelect.toggle(bulkSelected, name: name, current: selection)
            multiAnchor = name
        case .range:
            bulkSelected = SidebarMultiSelect.range(order: sidebarOrder, anchor: multiAnchor ?? selection, to: name)
        }
    }

    // Existing command observer calls this for both waiting and ready. A
    // same-project handoff still reveals the detail below Home; it must not
    // depend on selection.onChange firing.
    private func receiveCreatedProjectOpen(waiting: Bool) {
        let delivery: CreatedProjectOpenDelivery?
        let completionRequest: CreatedProjectOpenRequest?
        if waiting {
            guard model.createdProjectOpenRequest != nil else { return }
            delivery = nil
            completionRequest = nil
        } else {
            // consume clears the pending request, so capture its typed hint first.
            guard let request = model.createdProjectOpenRequest,
                  let current = model.consumeCreatedProjectOpen(),
                  current.requestID == request.id else { return }
            delivery = current
            completionRequest = request
        }
        // A cancelled/stale command cannot hide a later user-selected Home.
        showingAdd = false
        showGuidedNew = false
        homeActive = false
        weekActive = false
        RenderWatch.markPane("")
        workPane = nil
        settingsActive = false
        needsYouActive = false
        openSidebarActivity(.projects)
        guard let delivery, let completionRequest else { return }
        // Cache miss resolves existing primary-tab precedence; cached state
        // is retained, as with ordinary project navigation.
        _ = chatRegistry.viewState(for: delivery.project.name)
        selection = delivery.project.name
        // Use the existing saved/default pane machinery. No creation-specific
        // Files/Chat override and no fuzzy name lookup.
        restoreOrDefaultPanes()
        model.showCreatedProjectOpenCompletion(delivery, request: completionRequest)
    }

    private func statusToast(_ message: String) -> some View {
        StatusToastView(message: message,
                        actionTitle: model.flashAction?.title,
                        onAction: { if let action = model.flashAction { model.performFlashAction(id: action.id) } })
        .padding(.bottom, 36)
        .transition(.move(edge: .bottom).combined(with: .opacity))
    }

    // Home merged into the Bridge (owner decision 2026-11-19, Mission
    // m-fd46e6ce): Cmd-Shift-H and the persisted home, missionControl,
    // broadcast, announce and commandCenter routes open Bridge,
    // whose command bar is Home's HomeCommandBar. A Broadcast or Announce
    // entry sets pendingInletMode, which that bar consumes and focuses.
    private func openHome(inlet: String? = nil, file: StaticString = #fileID, line: UInt = #line) {
        WindowFocusEvidence.withRoute(.named("home"), file: file, line: line) {
            if let inlet { model.pendingInletMode = inlet }
            openWorkPane(.bridge)
        }
    }

    // Admission for a route that would replace the pane that is up: ask first
    // when it holds unsaved work (keeping the requested destination), refuse
    // while a sheet is attached, and let a hand-off the pane itself chose, or one
    // the owner just confirmed, through.
    private func admit(_ pane: WorkPane) -> Bool {
        switch WorkPaneAdmission.decide(
            current: workPane, requested: pane,
            dirty: workPaneHost.hasUnsavedWork(), sheetUp: WorkPaneHost.systemSheetIsUp(),
            handoffApproved: workPaneHost.approvingHandoff) {
        case .open:
            return true
        case .askFirst:
            return !workPaneHost.askBeforeTransition {
                workPaneHost.approvingHandoff = true
                openWorkPane(pane)
                workPaneHost.approvingHandoff = false
            }
        case .refuseSheetUp:
            model.flash("Close the open sheet first, then open \(pane.title) again.")
            return false
        }
    }

    // The ONE opener for every WorkPane: closes the sibling super-panes first
    // (only one up at a time), then slides the pane in like Home.
    private func openWorkPane(_ pane: WorkPane, file: StaticString = #fileID, line: UInt = #line) {
        guard admit(pane) else { return }
        WindowFocusEvidence.withRoute(.pane(pane), file: file, line: line) {
            presentWorkPane(pane)
        }
    }

    private func presentWorkPane(_ pane: WorkPane) {
        workPaneHost.close = { closeWorkPane() }
        workPaneHost.handoff = { performWorkPaneHandoff($0) }
        workPaneHost.willOpen(pane, current: workPane)
        model.cancelCreatedProjectOpen()
        homeActive = false
        weekActive = false
        settingsActive = false
        needsYouActive = false
        withAnimation(Motion.animation(.easeInOut(duration: 0.2))) { workPane = pane }
    }

    /// Peer review focused on one PR ("project#number") or the plain list (nil):
    /// the one entry that sets initialReviewID (Needs You rows, `reviewsFocus:`).
    private func openReviews(focus: String?) {
        initialReviewID = focus
        openWorkPane(.reviews)
    }

    /// Design is a tab of the current project: select it (and leave any super-pane).
    private func openDesignTab() {
        guard let sel = selection else { return }
        closeWorkPane()
        chatRegistry.viewState(for: sel).tab = DesignTabRouting.tab
    }

    private func closeWorkPane() {
        guard workPane != nil else { return }
        RenderWatch.markPane("")
        withAnimation(Motion.animation(.easeInOut(duration: 0.2))) { workPane = nil }
    }

    // The chrome is Equatable and ignores its content closure, so a window
    // re-evaluation that changes nothing rebuilds nothing. `workPaneContentKey`
    // must change whenever a pane's content should be rebuilt.
    @ViewBuilder private func workPaneContent(_ pane: WorkPane) -> some View {
        let _ = RenderWatch.markPane(pane.rawValue)
        SuperPaneChrome(title: pane.title, icon: pane.icon, host: workPaneHost,
                        contentKey: workPaneContentKey(pane)) {
            workPaneBody(pane)
        }
        .equatable()
        .environment(\.renderContext, renderContext.inPane(pane.rawValue))
    }

    // One arm per pane whose content depends on window state (e.g. an initial
    // scope); the default is the pane's identity.
    private func workPaneContentKey(_ pane: WorkPane) -> String {
        switch pane {
        case ._placeholderNeverPresented: return pane.rawValue
        case .monitor: return "monitor|\(monitorInitialScope?.rawValue ?? "")|\(monitorScopeRequest)"
        case .usage: return "usage|\(preferredUsageProvider)|\(usageInitialProject ?? "")|\(usageOpenCount)"
        case .activity: return pane.rawValue
        // Reviews' content depends on window state (the PR to focus), so a new
        // focus must rebuild the pane's content; the dialog then expands the row
        // in place (it is not re-keyed or remounted).
        case .reviews: return "\(pane.rawValue)|\(initialReviewID ?? "")"
        // Discover and the Matrix are built with `model.commandemPath`, window
        // state that resolves after launch: key on it so the pane rebuilds then.
        case .discover, .matrix: return "\(pane.rawValue)|\(model.commandemPath ?? "")"
        // These take the stable model and read the path at call time.
        case .branchReview, .gitRollup, .brief, .insights: return pane.rawValue
        case .receipts:
            return "receipts|\(receiptsInitialFilter)|\(receiptsFocusedRun)|\(receiptsOpenCount)|\(receiptsInitialDebrief ?? "")"
        case .replay: return "replay|\(replayRunID ?? "")|\(replayCompareRunID ?? "")|\(replayReturn?.title ?? "")"
        case .context: return "context|\(contextOwner ?? "")|\(contextTurn.map(String.init) ?? "")"
        default: return pane.rawValue
        }
    }

    // Executes a pane hand-off's steps (the mapping itself is WorkPaneHandoff.steps).
    private func performWorkPaneHandoff(_ handoff: WorkPaneHandoff) {
        workPaneHost.approvingHandoff = true
        defer { workPaneHost.approvingHandoff = false }
        for step in handoff.steps {
            switch step {
            case .closePane: closeWorkPane()
            case .openPane(let pane):
                if pane == .usage { openUsage(project: nil) } else { openWorkPane(pane) }
            case .openReplay(let id):
                replayRunID = id
                replayCompareRunID = nil
                replayReturn = nil
                openWorkPane(.replay)
            case .openReceipts(let filter): openReceipts(filter: filter)
            case .openReplayFrom(let id, let back):
                replayRunID = id
                replayCompareRunID = nil
                replayReturn = back
                openWorkPane(.replay)
            case .returnFromReplay:
                let back = replayReturn
                replayReturn = nil
                switch back {
                case .receipts(let filter, let period)?:
                    openReceiptsInputs(filter: filter, focusedRun: false, debrief: nil, period: period)
                    openWorkPane(.receipts)
                case .monitor?: openMonitor(nil)
                case nil: closeWorkPane()
                }
            case .openNeedsYouApprovals: openNeedsYou(.approvals)
            case .openSheet(let sheet):
                // MERGE POINT: a lane that converts one of these to a pane
                // deletes its arm and its WorkPaneSheet case.
                switch sheet {
                case .profiles: showProfileManager = true
                }
            }
        }
    }

    // One arm per converted view; pass `workPaneHost` to the view's `paneHost`.
    private func workPaneBody(_ pane: WorkPane) -> AnyView {
        switch pane {
        case ._placeholderNeverPresented: return AnyView(EmptyView())
        case .monitor:
            // Only stable inputs (model, scope value, the host reference): every
            // hand-off goes through workPaneHost.handoff, set once in openWorkPane.
            return AnyView(MonitorView(model: model, initialScope: monitorInitialScope,
                                       scopeRequest: monitorScopeRequest, paneHost: workPaneHost))
        case .usage:
            return AnyView(UsageView(model: model, initialProvider: preferredUsageProvider,
                                     initialProject: usageInitialProject, paneHost: workPaneHost)
                .id("usage|\(usageInitialProject ?? "")#\(usageOpenCount)"))
        case .activity:
            return AnyView(GlobalActivityView(model: model, paneHost: workPaneHost))
        case .agents: return AnyView(AgentsView(model: model, paneHost: workPaneHost))
        case .bridge:
            return AnyView(BridgePaneView(model: model, paneHost: workPaneHost,
                                          previewInput: ClickWindowCapture.bridge,
                                          coordinationProject: coordinationProject,
                                          coordinationCache: workbenchLaneCache))
        case .review: return AnyView(ReviewPaneView(model: model, paneHost: workPaneHost, previewInput: ClickWindowCapture.review))
        case .runner: return AnyView(RunnerPanelView(model: model, paneHost: workPaneHost))
        case .automations: return AnyView(AutomationsView(model: model, paneHost: workPaneHost))
        case .experiments: return AnyView(ExperimentsView(model: model, paneHost: workPaneHost))
        case .reviews:
            // Re-focusing an open Reviews pane expands the row in place (the dialog
            // observes initialReviewID); it is NOT re-keyed, which would remount
            // it and restart the `gh` fan-out.
            return AnyView(ReviewsDialog(model: model, initialReviewID: initialReviewID, paneHost: workPaneHost))
        case .discover:
            return AnyView(DiscoverView(commandemPath: model.commandemPath, model: model, paneHost: workPaneHost))
        case .branchReview: return AnyView(BranchReviewView(model: model, paneHost: workPaneHost))
        case .gitRollup: return AnyView(GitRollupView(model: model, paneHost: workPaneHost))
        case .brief: return AnyView(BriefEditorView(model: model, paneHost: workPaneHost))
        case .insights: return AnyView(InsightsView(model: model, paneHost: workPaneHost))
        case .matrix:
            // The view stores the stable `matrixPaneActions` reference, never fresh
            // closures (a new closure per window-body evaluation defeats the
            // skip and rebuilt the Canvas about once a second).
            matrixPaneActions.selectProject = { proj in
                selectProjectFromUser(proj)
                closeWorkPane()
            }
            matrixPaneActions.openSession = { node in
                guard let target = node.resumeTarget else { return }
                selectProjectFromUser(target.project)
                ChatRegistry.shared.viewState(for: target.project)
                    .selectSession(target.session, agent: target.provider, account: target.account)
                closeWorkPane()
            }
            return AnyView(AllSessionsGraphView(commandemPath: model.commandemPath,
                                                actions: matrixPaneActions, paneHost: workPaneHost))
        case .receipts:
            // The .id remounts on every open (a second link to the SAME run, or a
            // new filter, must reload).
            return AnyView(ReceiptsView(model: model, initialFilter: receiptsInitialFilter,
                                        focusedRun: receiptsFocusedRun,
                                        initialDebriefRunID: receiptsInitialDebrief,
                                        initialPeriod: receiptsInitialPeriod,
                                        paneHost: workPaneHost)
                .id("\(receiptsInitialFilter)#\(receiptsOpenCount)"))
        case .replay:
            guard let id = replayRunID else { return AnyView(EmptyView()) }
            return AnyView(ReplayView(model: model, runID: id, compareRunID: replayCompareRunID,
                                      paneHost: workPaneHost, backTitle: replayReturn?.title)
                .id("\(id)|\(replayCompareRunID ?? "")"))
        case .context:
            guard let owner = contextOwner else { return AnyView(EmptyView()) }
            return AnyView(ContextInspectorView(model: model, owner: owner, turn: contextTurn,
                                                paneHost: workPaneHost)
                .id("\(owner)|\(contextTurn.map(String.init) ?? "")"))
        case .credentials: return AnyView(CredentialRoutesPane(model: model, paneHost: workPaneHost))
        case .fleetTerminal: return AnyView(FleetTerminalPane(model: model))
        case .plan: return AnyView(RoadmapBoardView(model: model, paneHost: workPaneHost,
                                                    previewCards: RoadmapBoardView.harnessCards,
                                                    previewPlanMode: RoadmapBoardView.harnessPlanMode,
                                                    coordinationProject: coordinationProject,
                                                    coordinationCache: workbenchLaneCache))
        }
    }

    private var coordinationProject: String? {
        guard let selection else { return nil }
        if let item = model.projects.first(where: { $0.name == selection }) {
            return SidebarTree.parent(of: item, among: model.projects) ?? item.name
        }
        return selection
    }

    // The command route sets a pane's inputs from the model's one-shot pending
    // fields. A plain "receipts" with nothing pending must open UNFILTERED, so
    // the previous open's filter is reset here.
    @discardableResult
    private func consumePendingWorkPaneInputs(_ pane: WorkPane) -> Bool {
        switch pane {
        case .receipts:
            let runID = model.pendingReceiptsRunID
            let textFilter = model.pendingReceiptsFilter
            model.pendingReceiptsRunID = nil
            model.pendingReceiptsFilter = nil
            if let runID { openReceiptsInputs(filter: runID, focusedRun: true, debrief: nil) }
            else if let textFilter { openReceiptsInputs(filter: textFilter, focusedRun: false, debrief: nil) }
            else { openReceiptsInputs(filter: "", focusedRun: false, debrief: nil) }
        case .replay:
            // Read first, assign only when something is named: a bare command with
            // Replay open must not blank the pane.
            let id = WorkPane.resolveRunInput(pending: model.pendingReplayRunID,
                                              current: replayRunID, alreadyOpen: workPane == .replay)
            if model.pendingReplayRunID != nil {
                replayCompareRunID = model.pendingReplayCompareID
                replayReturn = nil
            }
            model.pendingReplayRunID = nil
            model.pendingReplayCompareID = nil
            guard let id else { model.flash(pane.missingInputMessage); return false }
            replayRunID = id
            return true
        case .context:
            let owner = WorkPane.resolveRunInput(pending: model.pendingContextOwner,
                                                 current: contextOwner, alreadyOpen: workPane == .context)
            if model.pendingContextOwner != nil { contextTurn = model.pendingContextTurn }
            model.pendingContextOwner = nil
            model.pendingContextTurn = nil
            guard let owner else { model.flash(pane.missingInputMessage); return false }
            contextOwner = owner
            return true
        case .monitor: monitorInitialScope = nil; monitorScopeRequest += 1
        case .usage:
            // A bare "usageDetails" with nothing pending opens for every project.
            let project = model.pendingUsageProject
            model.pendingUsageProject = nil
            usageInitialProject = project
            usageOpenCount += 1
        default: break
        }
        return true
    }

    private func showSettingsPane() {
        model.cancelCreatedProjectOpen()
        weekActive = false
        workPane = nil
        homeActive = false
        needsYouActive = false
        withAnimation(Motion.animation(.easeInOut(duration: 0.2))) { settingsActive = true }
    }

    private func openWeek() {
        model.cancelCreatedProjectOpen()
        homeActive = false
        workPane = nil
        settingsActive = false
        needsYouActive = false
        withAnimation(Motion.animation(.easeInOut(duration: 0.2))) { weekActive = true }
    }

    // openNeedsYou shows the unified "Inbox" super-pane (titled "Needs
    // You" from the owner's 2026-10-28 Option C merge -- replaces the
    // former separate openNotificationCenter/showApprovals/showInbox
    // entry points -- until the 2026-10-29 rename back to "Inbox"),
    // closing the sibling super-panes first so only one is up at a time.
    // A nil tab resolves via NeedsYouTab.defaultTab (approvals first, per
    // the design brief), matching every caller that used to just flip
    // one of the three old booleans without choosing a tab explicitly.
    private func openNeedsYou(_ tab: NeedsYouTab? = nil) {
        model.cancelCreatedProjectOpen()
        weekActive = false
        workPane = nil
        homeActive = false
        settingsActive = false
        needsYouTab = tab ?? NeedsYouTab.defaultTab(
            pendingApprovals: model.pendingApprovals.count,
            reviewTotal: model.effectiveReviewTotal,
            notificationCount: model.notificationCount)
        withAnimation(Motion.animation(.easeInOut(duration: 0.2))) { needsYouActive = true }
    }

    private func openReceipts(filter: String = "", focusedRun: Bool = false, debrief: String? = nil) {
        openReceiptsInputs(filter: filter, focusedRun: focusedRun, debrief: debrief)
        openWorkPane(.receipts)
    }

    private func openReceiptsInputs(filter: String, focusedRun: Bool, debrief: String?,
                                    period: ReceiptReportPeriod = .sevenDays) {
        receiptsInitialPeriod = period
        receiptsInitialFilter = filter
        receiptsFocusedRun = focusedRun
        receiptsInitialDebrief = debrief
        receiptsOpenCount += 1
    }

    /// The one way into the Usage pane from window code: a project scopes it,
    /// nil shows every project. A new open remounts the pane so the scope applies.
    private func openUsage(project: String?) {
        usageInitialProject = project
        usageOpenCount += 1
        openWorkPane(.usage)
    }

    private func openMonitor(_ scope: CommandemMonitor.Scope?) {
        monitorInitialScope = scope
        monitorScopeRequest += 1
        openWorkPane(.monitor)
    }

    @ViewBuilder private func secondaryPane(_ content: PaneContent) -> some View {
        switch content {
        case .project(let sName):
            if let sp = model.projects.first(where: { $0.name == sName }) {
                // No separate header strip: the project picker (icon only) +
                // close ride in the detail's title row via `trailing`.
                // PaneRoot: live value, identity-only key (see primaryPane).
                PaneRoot(box: secondPaneBox, initial: sp) { live in
                    ProjectDetailView(project: live, model: model,
                                      chat: chatRegistry.chat(for: live.name, secondary: true),
                                      state: chatRegistry.viewState(for: live.name, secondary: true),
                                      chatRegistry: chatRegistry, secondaryChat: true,
                                      openRoadmapRef: { ref in
                        openRoadmapReference(ref, project: live.name,
                                             sourceIsSecondary: true)
                    }, onOpenCrossSearchResult: openCrossSearchResult,
                                      trailing: secondaryPaneAccessory(sName))
                }
            } else {
                // sName no longer resolves (removed while pinned/followed).
                // Was a silent empty gap -- see secondPaneMissingProjectName's
                // header for why that reads as "the pane is stuck" rather
                // than "that project is gone."
                secondPaneMissingPlaceholder(sName)
            }
        case .image(let url):
            ImagePaneView(url: url, commandemPath: model.commandemPath) {
                closeSecondaryPreview()
            }
            .background(DesktopMiddleGestureRegion(
                paneKey: "image|" + url.absoluteString, project: "", secondary: true,
                identity: url.absoluteString))
        case .file(let proj, let path):
            if let fp = model.projects.first(where: { $0.name == proj }) {
                FilePaneView(project: proj, workingDir: fp.workingDir,
                             relativePath: path,
                             onOpenBuffer: { b in openSecondaryPreview(.file(b.project, b.path)) },
                             commandemPath: model.commandemPath) {
                    closeSecondaryPreview()
                }
                .id("\(proj)/\(path)")
                .background(DesktopMiddleGestureRegion(
                    paneKey: "file|" + proj + "|" + path, project: proj, secondary: true,
                    identity: proj + "|" + path))
            }
        }
    }

    /// Route a chat reference to a Roadmap already on screen when possible.
    /// The focus mailbox remains primary/shared by design: every same-project
    /// RoadmapView consumes it, including an explicit secondary pane and the
    /// automatic companion. Only the chosen destination's tab may change.
    /// A chat find bar's "All projects" result: the same action as the
    /// command palette's conversation-search onOpenSession, so a cross-
    /// project hit from EITHER entry point opens identically.
    private func openCrossSearchResult(project: String, source: String, sessionID: String) {
        selectProjectFromUser(project)
        chatRegistry.viewState(for: project).selectSession(sessionID, agent: source)
    }

    private func openRoadmapReference(_ ref: TranscriptDoc.RoadmapRef,
                                      project: String,
                                      sourceIsSecondary: Bool) {
        let primaryState = chatRegistry.viewState(for: project)
        let secondaryState = chatRegistry.viewState(for: project, secondary: true)
        let primaryVisible = selection == project && primaryState.tab == .roadmap
        let secondaryVisible: Bool = {
            guard case .project(let name)? = secondaryContent else { return false }
            return name == project && secondaryState.tab == .roadmap
        }()
        let companionVisible = secondaryContent == nil
            && roadmapCompanionProject == project
            && Self.companionUsesFullPane
        let destination = RoadmapLinkRouting.destination(
            sourceIsSecondary: sourceIsSecondary,
            primaryRoadmapVisible: primaryVisible,
            secondaryRoadmapVisible: secondaryVisible,
            fullCompanionVisible: companionVisible)

        switch destination {
        case .primary:
            primaryState.tab = .roadmap
        case .secondary:
            secondaryState.tab = .roadmap
        case .companion:
            break
        }
        primaryState.roadmapFocus = ref
    }

    // The second pane's title-row accessory: an icon-only project picker +
    // close, passed as ProjectDetailView's `trailing`. Extracted so the detail
    // closure stays small enough for the type-checker.
    private func secondaryPaneAccessory(_ sName: String) -> AnyView {
        // Just the project picker now -- no × button. Left-click retargets the
        // pane (with a "Hide this pane" item); right-click hides it directly.
        AnyView(
            Menu {
                Section("Show a different project here") {
                    ForEach(model.projects, id: \.name) { proj in
                        Button {
                            secondPaneFollowsSelection = false // explicit pin, do not follow
                            secondaryContent = .project(proj.name)
                        } label: {
                            // A checkmark on the pane's current project makes it
                            // obvious this menu SWITCHES the right pane to any
                            // OTHER project -- the split's different-project
                            // affordance, previously hidden behind a bare icon.
                            if proj.name == sName {
                                Label(proj.name, systemImage: "checkmark")
                            } else {
                                Text(proj.name)
                            }
                        }
                    }
                }
                Divider()
                // The way OUT of a pin. Without this the only escape was
                // hiding the pane entirely, so "I want it to follow again"
                // had no discoverable answer.
                Button("Follow selection") {
                    secondPaneFollowsSelection = true
                    secondaryContent = nil
                    lastSecondaryRaw = ""
                    didDefaultPanes = false
                }
                Button("Hide this pane") { hideSecondPane() }
            } label: {
                // Icon + chevron reads as a dropdown, not decoration -- so the
                // right pane advertises "click to show a different project."
                // A filled pin appears ONLY when the pane is NOT following the
                // sidebar. Before this, a pin (restored from a prior session,
                // or set by picking a different project here) was invisible --
                // the pane looked permanently, inexplicably stuck on one
                // project (owner report, 2026-10: "it keeps getting stuck...
                // for whatever reason"). "Follow selection" already existed as
                // the escape; nothing on screen told the user it applied.
                HStack(spacing: 2) {
                    if !secondPaneFollowsSelection {
                        Image(systemName: "pin.fill")
                            .font(.system(size: 9))
                            .foregroundStyle(.orange)
                    }
                    Image(systemName: "rectangle.righthalf.inset.filled")
                    Image(systemName: "chevron.down").font(.system(size: 8, weight: .semibold))
                }
            }
            .menuStyle(.borderlessButton)
            .fixedSize()
            .help(secondPaneFollowsSelection
                  ? "Right pane: \(sName), following the sidebar selection. Click to pin a different project here."
                  : "Right pane: PINNED to \(sName), not following the sidebar. Click \"Follow selection\" to unpin, or choose a different project. Right-click to hide.")
            .contextMenu {
                Button("Hide this pane") { hideSecondPane() }
            }
        )
    }

    // sidebarMenu sits at the top of the SIDEBAR column (its own controls): the
    // filter + file-browser toggle + a menu of add/select/group/sort. Project
    // search lives in the command palette (no filter field here). The leading
    // inset clears the traffic lights; no bottom divider (per request).
    @ViewBuilder private var sidebarMenu: some View {
        let needsProjection = sidebarNeedsYouProjection
        let activeCount = visible(model.activeProjects).count
        SidebarFilterHeader(selection: $filter, options: [
            SidebarFilterOption(value: SidebarFilter.all, label: "All", id: "commandcenter.sidebar.filter.all"),
            SidebarFilterOption(value: SidebarFilter.attention, label: needsProjection.filterLabel,
                                id: "commandcenter.sidebar.filter.attention",
                                shortLabel: BucketLabel.attention.short, compactLabel: BucketLabel.attention.long,
                                count: needsProjection.projectCount,
                                icon: BucketLabel.attention.icon, word: BucketLabel.attention.short),
            SidebarFilterOption(value: SidebarFilter.active, label: "Active (\(activeCount))",
                                id: "commandcenter.sidebar.filter.active",
                                shortLabel: "Active", compactLabel: "Active", count: activeCount,
                                icon: BucketLabel.active.icon, word: BucketLabel.active.short),
        ]) {
            WorkspacePopoverButton(model: model).sidebarIconHit()
            Menu {
                Button("Browse files") { selectSidebarActivity(.files) }
                    .disabled(selection == nil)
                Divider()
                Button { showingAdd = true } label: { Label("Add project…", systemImage: "plus") }
                Button { showGuidedNew = true } label: { Label("New project (guided)…", systemImage: "wand.and.stars") }
                Button { showingImportFolder = true } label: { Text("Import from a folder…") }
                Button {
                    selectMode.toggle()
                    if !selectMode { bulkSelected.removeAll() }
                } label: {
                    Label(selectMode ? "Done selecting" : "Select projects…", systemImage: "checkmark.circle")
                }
                Divider()
                Toggle("Open in two panes by default", isOn: preferenceBinding(\.dualPaneDefault))
                // Every Picker in this menu is .inline. A DEFAULT-styled
                // Picker inside a Menu is an NSPopUpButton
                // (AppKitPopUpAdaptor), and a Menu builds its content
                // EAGERLY -- so each one re-syncs an AppKit pop-up and
                // re-resolves its items' accessibility labels on every
                // evaluation of this window chrome. Measured 2026-08-08:
                // main wedged with 143 samples in
                // AppKitPopUpAdaptor.updateNSView and 86 in
                // accessibilityEffectiveText, pane=detail:Diff -- a freeze in
                // a pane that owns none of these controls, because the chrome
                // holding them is always present. .inline renders the options
                // as plain menu items with no pop-up behind them.
                // Buttons, not a Picker: a Picker in a Menu is an
                // AppKitPopUpAdaptor re-synced on every eager menu build.
                Section("Second pane") {
                    Button { defaultSecondPane = "project" } label: {
                        Text(defaultSecondPane == "project" ? "✓ Project (full tabs)" : "   Project (full tabs)")
                    }
                    Button { defaultSecondPane = "roadmap" } label: {
                        Text(defaultSecondPane == "roadmap" ? "✓ Roadmap (no tabs)" : "   Roadmap (no tabs)")
                    }
                    Button { defaultSecondPane = "diff" } label: {
                        Text(defaultSecondPane == "diff" ? "✓ Diff (review)" : "   Diff (review)")
                    }
                    Button { defaultSecondPane = "none" } label: {
                        Text(defaultSecondPane == "none" ? "✓ None" : "   None")
                    }
                }
                .disabled(!dualPaneDefault)
                Button { openWorkPane(.matrix) } label: {
                    Label(ProductWorkspace.matrix.title + "…", systemImage: ProductWorkspace.matrix.systemImage)
                }
                Divider()
                // Buttons, not a Picker: a Picker in a Menu is an
                // AppKitPopUpAdaptor re-synced on every eager menu build.
                Section("Group by") {
                    Button { sidebarGroup = "status" } label: {
                        Text(sidebarGroup == "status" ? "✓ Status" : "   Status")
                    }
                    Button { sidebarGroup = "tags" } label: {
                        Text(sidebarGroup == "tags" ? "✓ Tags" : "   Tags")
                    }
                    Button { sidebarGroup = "groups" } label: {
                        Text(sidebarGroup == "groups" ? "✓ Groups" : "   Groups")
                    }
                }
                // Buttons, not a Picker: a Picker in a Menu is an
                // AppKitPopUpAdaptor re-synced on every eager menu build.
                Section("Sort") {
                    Button { sortRaw = "name" } label: {
                        Text(sortRaw == "name" ? "✓ Name" : "   Name")
                    }
                    Button { sortRaw = "recent" } label: {
                        Text(sortRaw == "recent" ? "✓ Activity" : "   Activity")
                    }
                }
                // Buttons, not a Picker: a Picker in a Menu is an
                // AppKitPopUpAdaptor re-synced on every eager menu build.
                Section("Row status") {
                    Button { sidebarStatusRaw = "action" } label: {
                        Text(sidebarStatusRaw == "action" ? "✓ Last action" : "   Last action")
                    }
                    Button { sidebarStatusRaw = "recency" } label: {
                        // Display label only -- "Last active" reads plainly (owner
                        // report, 2026-10-12: "what is recency? that sounds
                        // awkward"). The stored pref value stays "recency" for
                        // back-compat (contract-resilience doctrine): existing
                        // UserDefaults, the comment above documenting the raw
                        // mode string, and sidebarRowDetail's `case "recency":`
                        // switch all keep matching unchanged.
                        Text(sidebarStatusRaw == "recency" ? "✓ Last active" : "   Last active")
                    }
                    Button { sidebarStatusRaw = "git" } label: {
                        Text(sidebarStatusRaw == "git" ? "✓ Git state" : "   Git state")
                    }
                    Button { sidebarStatusRaw = "branch" } label: {
                        Text(sidebarStatusRaw == "branch" ? "✓ Branch" : "   Branch")
                    }
                    Button { sidebarStatusRaw = "custom" } label: {
                        Text(sidebarStatusRaw == "custom" ? "✓ Custom template" : "   Custom template")
                    }
                }
                if !availableGroups.isEmpty {
                    // Buttons, not a Picker: a Picker in a Menu is an
                    // AppKitPopUpAdaptor re-synced on every eager menu build.
                    Section("Focus group") {
                        Button { focusGroup = "" } label: {
                            Text(focusGroup == "" ? "✓ All groups" : "   All groups")
                        }
                    }
                }
                if !hidden.isEmpty {
                    Toggle(isOn: $showHidden) {
                        Label("Show hidden (\(hidden.count))", systemImage: showHidden ? "eye" : "eye.slash")
                    }
                }
                Divider()
                Button { createGroupPreselect = []; showCreateGroup = true } label: {
                    Label("New group…", systemImage: "folder.badge.plus")
                }
                Button { showManageGroups = true } label: {
                    Label("Manage groups…", systemImage: "folder.badge.gearshape")
                }
            } label: {
                Image(systemName: "slider.horizontal.3")
            }
            .menuStyle(.borderlessButton).fixedSize()
            .help("Add, select, group, sort, browse files, and manage the sidebar")
            .accessibilityLabel("Sidebar options")
            .sidebarIconHit()
        }
        .buttonStyle(.borderless).font(.body)
        .frame(minHeight: 38).frame(maxWidth: .infinity)
        // .sidebar, NOT .surface: this row sits INSIDE the sidebar column (a top
        // safeAreaInset over the project list), so painting it with the generic
        // surface token made the theme visibly stop partway down the sidebar.
        // Same token as the list below it (themedListBackground(.sidebar)), so
        // the skin now reads as one continuous column.
        .background(windowDragArea.themedSurface(.sidebar, fallback: .bar))
    }

    /// One line under the filter naming BOTH numbers (items and projects), read
    /// from the same `model.needsYou` value as Home's card and the badge.
    private var sidebarNeedsYouProjection: NeedsYouProjectProjection {
        var parents: [String: String] = [:], ambiguous = Set<String>()
        for (base, lanes) in workbenchLaneCache.lanes {
            for lane in lanes {
                let name = lane.projectName(base: base)
                if let prior = parents[name], prior != base { ambiguous.insert(name) }
                else { parents[name] = base }
            }
        }
        for name in ambiguous { parents.removeValue(forKey: name) }
        return model.needsYouProjectProjection(visibleProjects: visible(model.projects),
                                               cachedWorkbenchParents: parents)
    }

    @ViewBuilder private var sidebarNeedsYouLine: some View {
        let projection = sidebarNeedsYouProjection
        if let line = projection.sidebarLine {
            VStack(alignment: .leading, spacing: 2) {
                Text(line)
                    .font(.caption).foregroundStyle(.secondary)
                    .lineLimit(2).truncationMode(.tail)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .help(NeedsYouSummary.windowNote + "\n" + projection.inboxOnlyText)
                    .accessibilityIdentifier("commandcenter.sidebar.needsyou-line")
                if projection.inboxOnlyItemCount > 0 {
                    Button("Open Inbox") { openNeedsYou(.inbox) }
                        .buttonStyle(.link).font(.caption)
                        .accessibilityIdentifier("commandcenter.sidebar.inbox-only")
                }
            }
            .padding(.horizontal, Space.md).padding(.bottom, 4)
        }
    }

    // titlebarLeadingButtons / titlebarTrailingButtons are the former panesMenu
    // controls, lifted into the title bar (hosted by TitlebarBarAccessory). The
    // panes menu row is gone; these sit in the real title bar around the palette.
    // Order: split, image, then the sidebar toggle LAST (right at the sidebar's
    // right edge, where the group is aligned).
    @ViewBuilder private var titlebarLeadingButtons: some View {
        TitlebarLeadingCluster(
            sidebarCollapsed: sidebarCollapsed,
            secondPaneShowing: secondPaneShowing,
            paneSplitVertical: paneSplitVertical,
            splitDisabled: selection == nil && !secondPaneShowing,
            toggleSecondPane: { toggleSecondPane() },
            openImage: { openImageInPane() },
            toggleSidebar: {
                withAnimation(Motion.animation(.easeInOut(duration: 0.18))) {
                    sidebarCollapsed.toggle()
                }
            })
    }

    @ViewBuilder private var titlebarTrailingButtons: some View {
        HStack(spacing: 14) {
            AdmiralToolbarButton(panel: admiralPanel)
            // The standalone hand.raised Approvals button that used to live
            // here was removed (owner decision 2026-10-28, Option C):
            // approvals are reachable via the "Inbox" icon's Approvals
            // tab (center group, renamed from "Needs You" 2026-10-29),
            // which is where its badge count now lives too
            // (NeedsYouCount.badge folds pendingApprovals in). See
            // docs/design-needs-you-view.md's affordance ledger.
            // The Usage (chart.bar) and gear buttons were folded away (owner
            // 2026-11-04): usage lives in Monitor > Providers ("Usage details"),
            // and Profiles / Loadouts / Security / Settings are the first
            // section of the overflow menu below. Cmd-, still opens Settings.
            Menu {
                // Settings first (folded in from the retired gear button).
                Button { showProfileManager = true } label: {
                    Text(ConfigurationDestination.profiles.title)
                }
                Button { showLoadoutManager = true } label: {
                    Text(ConfigurationDestination.loadouts.title)
                }
                Button {
                    TestPrefsOverride.defaults.set(SettingsSection.security.rawValue,
                                              forKey: "commandem.settingsTab")
                    showSettingsPane()
                } label: {
                    Text(ConfigurationDestination.security.title)
                }
                Button { showSettingsPane() } label: { Text("Settings…") }
                Divider()
                // Plan, the Command Center and Inbox are visible top-bar icons,
                // so their rows are gone from here (still on the bar and palette).
                Button { openWeek() } label: { Text("Week (weekly review)") }
                Button { selectProjectFromUser(nil) } label: { Label("All projects", systemImage: "rectangle.grid.2x2") }
                Button { openWorkPane(.insights) } label: { Label("Activity chart", systemImage: "chart.bar.xaxis") }
                Button {
                    if let sel = selection { chatRegistry.viewState(for: sel).tab = .stats }
                } label: { Label("Stats (current project)", systemImage: "chart.pie") }
                .disabled(selection == nil)
                Button { openWorkPane(.activity) } label: { Label("Log", systemImage: "clock.arrow.circlepath") }
                Divider()
                Button { openWorkPane(.bridge) } label: { Label(ProductWorkspace.bridge.title, systemImage: ProductWorkspace.bridge.systemImage) }
                Button { openWorkPane(.review) } label: { Label(ProductWorkspace.review.title, systemImage: ProductWorkspace.review.systemImage) }
                Button { openDesignTab() } label: { Text("Design") }
                    .disabled(selection == nil)
                Button { openHome(inlet: "goal") } label: { Label("Broadcast", systemImage: "square.stack.3d.up") }
                Button { openWorkPane(.discover) } label: { Label("Discover recipes", systemImage: "square.grid.2x2") }
                Button { openWorkPane(.gitRollup) } label: { Label(ProductPaneName.gitAcrossProjects, systemImage: "point.3.connected.trianglepath.dotted") }
                Button { openWorkPane(.brief) } label: { Label(ProductPaneName.standingDirectives, systemImage: "doc.text.magnifyingglass") }
                Divider()
                Button { openMonitor(.projects) } label: { Label("Health", systemImage: "stethoscope") }
                Button { openMonitor(nil) } label: {
                    Label(ProductWorkspace.monitor.title, systemImage: ProductWorkspace.monitor.systemImage)
                }
                Button { openWorkPane(.automations) } label: {
                    Text(ProductWorkspace.automations.title)
                }
                Button { openWorkPane(.matrix) } label: {
                    Text(ProductWorkspace.matrix.title)
                }
                // "Tool approvals" (checkmark.shield) was a duplicate of
                // the "Inbox" row above (renamed from "Needs You"
                // 2026-10-29) -- removed (owner decision 2026-10-28,
                // Option C). "Review inbox" stays as a direct one-tap
                // route to the Review tab (renamed from "Inbox" the same
                // day the super-pane itself took that name).
                Button { openNeedsYou(.inbox) } label: { Text("Review inbox") }
                Divider()
                Button { showingAdd = true } label: { Label("Add project…", systemImage: "plus") }
                Button { showGuidedNew = true } label: { Label("New project (guided)…", systemImage: "wand.and.stars") }
                Button { showingImportFolder = true } label: { Text("Import from a folder…") }
                Button { showChangelog = true } label: { Label("What's new", systemImage: "sparkles") }
                Divider()
                Button("Saved Views…") { showSavedViews = true }
                    .disabled(selection == nil)
                Toggle(isOn: preferenceBinding(\.paneSplitVertical)) {
                    Label("Stack split panes vertically", systemImage: "rectangle.split.1x2")
                }
                Divider()
                Button { showHelp = true } label: { Label("Guide (help)…", systemImage: "questionmark.circle") }
                Button { showShortcuts = true } label: { Label("Keyboard shortcuts…", systemImage: "keyboard") }
            } label: {
                Image(systemName: "ellipsis.circle")
            }
            .accessibilityIdentifier("commandcenter.toolbar.overflow")
            .menuStyle(.borderlessButton).fixedSize()
            .popover(isPresented: $showSavedViews) {
                if let project = selection {
                    ProjectSavedViewsPanel(
                        project: project, views: savedViews.views(for: project),
                        defaultID: savedViews.defaultView(for: project)?.id,
                        storageError: savedViews.loadError,
                        onSave: {
                            showSavedViews = false
                            workspaceName = ""; workspaceNamePrompt = true
                        },
                        onOpen: { view in showSavedViews = false; applySavedView(view) },
                        onDefault: { setSavedViewDefault($0, for: project) },
                        onDelete: { id in
                            do { try savedViews.delete(id) }
                            catch { model.flash(error.localizedDescription) }
                        })
                }
            }
            .help("Settings, All projects, Activity chart, Agents, Runner, \(ProductPaneName.gitAcrossProjects), \(ProductPaneName.standingDirectives), Health, \(ProductWorkspace.monitor.title), Keyboard shortcuts")
        }
        .buttonStyle(.borderless).font(.body).foregroundStyle(.secondary)
    }

    // Keep the center controls separate from the window's body so their
    // composition does not expand its Swift type-checking work.
    @ViewBuilder private var titlebarCenterGroup: some View {
        TitlebarDensityStack(kind: .center) {
            CoreStageButtonsBar(
                windowWidth: NSApp.keyWindow?.frame.width ?? 1080,
                isActive: { destination in
                    switch destination {
                    case .plan: workPane == .plan
                    case .bridge: workPane == .bridge
                    case .review: workPane == .review
                    case .monitor: workPane == .monitor
                    case .week: weekActive
                    }
                },
                onSelect: { destination in model.queueWindowCommand(destination.command, because: "workspace-toolbar") })
            // Inbox (titled "Needs You" from the owner's 2026-10-28 Option C
            // merge until the 2026-10-29 rename back to "Inbox"): ONE icon +
            // ONE badge replacing the former separate Inbox (tray.full),
            // Notifications (bell), and Approvals (hand.raised) titlebar
            // icons -- see docs/design-needs-you-view.md. Tinted when up;
            // the rebindable Cmd-Shift-B shortcut lives in the hidden
            // accelerator group and opens straight to the Notifications tab
            // (its prior exact behavior).
            Button {
                if needsYouActive {
                    withAnimation(Motion.animation(.easeInOut(duration: 0.18))) { needsYouActive = false }
                } else {
                    openNeedsYou()
                }
            } label: {
                NotificationBadgeIcon(
                    count: needsYouBadgeCount,
                    active: needsYouActive,
                    countIsLowerBound: !model.effectiveReviewProjection.isComplete)
            }
            .buttonStyle(.borderless)
            .foregroundStyle(needsYouActive ? Color.accentColor : .secondary)
            .accessibilityIdentifier("commandcenter.toolbar.needsyou")
            .help(model.effectiveReviewProjection.statusText
                ?? "Inbox: approvals, review, and notification history in one ranked, inline-actionable stream. Cmd-Shift-B")
            .contextMenu {
                Button("Open Inbox") { openNeedsYou() }
                Button("Approvals") { openNeedsYou(.approvals) }
                Button("Review") { openNeedsYou(.inbox) }
                Button("Notifications") { openNeedsYou(.notifications) }
                Divider()
                Button("Clear Board Notifications") {
                    Task { await model.clearAllBoardMessages(surface: "menu") }
                }
                .disabled(!model.notificationCenter.hasUnreadBoardMessages)
                Button("Clear All Notifications") {
                    model.clearAllNotifications(surface: "menu")
                }
                .disabled(!model.notificationCenter.hasClearableItems(model: model))
                Divider()
                Button("Notification Settings…") {
                    model.openSettings(.notifications)
                }
            }
            TitlebarPalettePill(action: { showPalette = true })
        }
    }

    // The activity/project rail IS the condensed sidebar, not permanent chrome
    // beside the current named sidebar.  Rendering both at once duplicated every
    // project (avatar-only and named) and spent 58 points even in the default
    // layout.  An activity choice made from the rail opens the corresponding
    // full panel, which replaces the rail until the sidebar is condensed again.
    @ViewBuilder
    private var activitySidebar: some View {
        // Keep a concrete column container even though the compact and named
        // sidebars are mutually exclusive. The Group-only version changed the
        // NavigationSplitView boundary into the conditional child's square
        // edge, removing the native curved join beneath the title bar.
        HStack(spacing: 0) {
            if sidebarCollapsed {
                activityRail
            } else {
                sidebarActivityPanel
                    .frame(minWidth: 200, maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .themedSurface(.sidebar, fallback: .bar)
        .background(middleGestureSidebarRegion())
        // NavigationSplitView no longer supplies the old sidebar/title-bar
        // corner once the title bar is custom-hosted. Draw that boundary
        // explicitly so both the 58pt rail and the named sidebar meet the
        // header with the same continuous top-trailing curve.
        .clipShape(UnevenRoundedRectangle(
            topLeadingRadius: 0,
            bottomLeadingRadius: 0,
            bottomTrailingRadius: 0,
            topTrailingRadius: Radius.lg,
            style: .continuous))
    }

    private func middleGestureSidebarRegion(profile: DesktopGestureProfile = .shared,
                                            project: String? = nil) -> some View {
        DesktopMiddleGestureRegion(profile: profile, paneKey: "sidebar",
            project: project ?? selection ?? "", identity: project ?? selection ?? "",
            routesPrimaryActions: true)
    }

    #if DEBUG
    /// The real List only, without the whole shell's startup/tasks/dispatch.
    /// Tests supply private preferences and an inert model; this does not
    /// introduce a second sidebar implementation.
    func middleGestureSidebarFixture(profile: DesktopGestureProfile, project: String) -> some View {
        projectSidebarPanel.background(middleGestureSidebarRegion(profile: profile, project: project))
    }
    #endif

    private var activityRail: some View {
        SidebarActivityRail(
            selected: sidebarActivity,
            collapsed: sidebarCollapsed,
            projectSelected: selection != nil,
            onSelect: selectSidebarActivity) {
            // P1's compact project navigation is retained inside the activity
            // rail, so adding VS Code destinations never makes Cmd-B erase the
            // project/status/unread affordances it just shipped.
            compactProjectList
        }
    }

    private func selectSidebarActivity(_ destination: SidebarActivityDestination) {
        model.cancelCreatedProjectOpen()
        let decision = SidebarActivityDecision.select(
            current: sidebarActivity, collapsed: sidebarCollapsed, tapped: destination)
        sidebarActivity = decision.destination
        SidebarActivityPrefs.set(decision.destination)
        withAnimation(Motion.animation(.easeInOut(duration: 0.18))) {
            sidebarCollapsed = decision.collapsed
        }
    }

    private func openSidebarActivity(_ destination: SidebarActivityDestination) {
        sidebarActivity = destination
        SidebarActivityPrefs.set(destination)
        withAnimation(Motion.animation(.easeInOut(duration: 0.18))) {
            sidebarCollapsed = false
        }
    }

    @ViewBuilder
    private var sidebarActivityPanel: some View {
        switch sidebarActivity {
        case .projects:
            projectSidebarPanel
        case .files:
            if let project = selectedSidebarProject {
                SidebarFileBrowser(
                    project: project.name, workingDir: project.workingDir,
                    onOpenFile: { rel in openFileTab(project: project.name, relativePath: rel) },
                    onBack: { openSidebarActivity(.projects) })
            } else {
                sidebarNeedsProject("Files")
            }
        case .search:
            if let project = selectedSidebarProject {
                SearchPaneView(project: project.name, workingDir: project.workingDir,
                               model: model, compact: true)
            } else {
                sidebarNeedsProject("Search")
            }
        case .changes:
            if let project = selectedSidebarProject {
                SidebarChangesPanel(project: project.name, workingDir: project.workingDir) {
                    chatRegistry.viewState(for: project.name).tab = .diff
                }
            } else {
                sidebarNeedsProject("Changes")
            }
        case .agents:
            SidebarAgentRunsPanel(model: model) { openWorkPane(.bridge) }
        }
    }

    private var selectedSidebarProject: CommandemProject? {
        selection.flatMap { selected in model.projects.first { $0.name == selected } }
    }

    private func sidebarNeedsProject(_ destination: String) -> some View {
        ContentUnavailableCompat(
            title: "Select a project",
            systemImage: "square.grid.2x2",
            description: "Choose a project before opening \(destination.lowercased()).")
            .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var projectSidebarPanel: some View {
        List(selection: userProjectSelection) {
            if filter == .attention {
                // One project list in this filter, including waiting pins once.
                Section(BucketLabel.attention.long) {
                    ForEach(arrange(sidebarNeedsYouProjection.projects, dropPinned: false)) { p in
                        projectRow(p)
                    }
                }
            } else if sidebarGroup == "tags" {
                let tagGroups = tagGroupedProjects
                let tagNames = tagGroups.map(\.tag)
                ForEach(tagGroups, id: \.tag) { group in
                    Section {
                        ForEach(group.projects) { p in
                            groupedRow(p, .tags, group: group.tag, projects: group.projects, displayed: tagNames)
                        }
                    } header: {
                        sidebarSectionHeader(.tags, group.tag, displayed: tagGroups.map(\.tag))
                    }
                }
            } else if sidebarGroup == "groups" {
                let groupGroups = groupGroupedProjects
                let groupNames = groupGroups.map(\.group)
                ForEach(groupGroups, id: \.group) { grp in
                    Section {
                        ForEach(grp.projects) { p in
                            groupedRow(p, .groups, group: grp.group, projects: grp.projects, displayed: groupNames)
                        }
                    } header: {
                        sidebarSectionHeader(.groups, grp.group, displayed: groupGroups.map(\.group))
                    }
                }
            } else {
                let pins = arrange(
                    visible(model.projects).filter { pinned.contains($0.name) },
                    dropPinned: false)
                if !pins.isEmpty {
                    section("Pinned", pins)
                }
                // SMART groups: filter-defined sections (Go-computed
                // membership, smart_groups on each project). They ride
                // above the status buckets like Pinned -- the sidebar
                // as a query surface. Empty groups don't render.
                ForEach(smartGroupNames, id: \.self) { g in
                    section("◈ " + g, arrange(
                        visible(model.projects).filter {
                            $0.smartGroups?.contains(g) ?? false
                        }, dropPinned: false))
                }
                if filter == .all || filter == .attention {
                    section(BucketLabel.attention.long,
                            arrange(sidebarNeedsYouProjection.projects, dropPinned: true))
                }
                if filter == .all || filter == .active {
                    section("Active",
                            arrange(visible(model.activeProjects), dropPinned: true))
                }
                if filter == .all {
                    section("Idle",
                            arrange(visible(model.quietProjects), dropPinned: true))
                }
            }
        }
        // SIDEBAR layout-pass beacon (field wedge 39): the sidebar is a
        // different SUBTREE from detailPanes, so the split-background
        // window probe never sees a sidebar-only storm. Its own site
        // makes the wedge line say `side:` instead of guessing.
        .background(LayoutBeaconProbe(counter: .sidebar))
        // WINDOW-GRAPH ATTRIBUTION (2026-08-19): the launch wedge lived in
        // the window's own graph and the telemetry could not say whether
        // the sidebar List or the home super-pane was the region being
        // re-measured. This probe leaf is proposed whenever the List's
        // content is, so the next wedge line's sub= field names it.
        .background(LayoutBeaconProbe(counter: .sidebar, sub: .sidebar))
        .environment(\.renderContext, renderContext.inPane("sidebar"))
        // Drag a folder onto the sidebar to add it as a project (init if
        // needed + add). An accent ring confirms the drop target.
        .onDrop(of: [.fileURL], isTargeted: $dropTargeted) { providers in
            handleProjectDrop(providers)
            return true
        }
        .overlay {
            if dropTargeted {
                RoundedRectangle(cornerRadius: Radius.md)
                    .strokeBorder(Color.accentColor, lineWidth: 3)
                    .padding(Space.xs)
                    .allowsHitTesting(false)
            }
        }
        // The sidebar's own menu (controls + filter field) at the top of its
        // column.
        .safeAreaInset(edge: .top, spacing: 0) {
            VStack(spacing: 0) { sidebarMenu; sidebarNeedsYouLine }
        }
        .themedListBackground(.sidebar)
        .onExitCommand { if !bulkSelected.isEmpty { bulkSelected.removeAll() } }
        .safeAreaInset(edge: .bottom) {
            if selectMode { bulkBar }
        }
        .safeAreaInset(edge: .bottom) {
            // A LEAF, not inline chrome. `model.lastUpdated` is restamped on
            // every snapshot tick that changes anything, and under
            // @Observable a body read IS a subscription -- read here, it
            // subscribed the ENTIRE window body (sidebar List, both pane
            // hosts' key computations, every menu and sheet modifier) to a
            // timestamp whose only job is one caption. Same extraction as
            // StreamingTail: the hot read lives in the smallest view that
            // displays it. Guarded by RenderStormGuardTests.
            ConnectionStatusBar(model: model)
        }
        // Your identity, in the canonical account slot (owner: "is there a
        // user profile with pfp?"). Its own leaf so its @AppStorage reads
        // don't invalidate the window body.
        .safeAreaInset(edge: .bottom, spacing: 0) {
            VStack(spacing: 0) {
                Divider()
                SidebarProfileFooter(model: model)
            }
        }
    }

    var body: some View {
        let _ = RenderWatch.tick("CommandemWindow", context: renderContext)
        // COMMANDEM_TRACE_CHANGES=1 makes SwiftUI NAME the property that
        // invalidated this body ("@self, @identity, _selection changed").
        //
        // It exists because the window body is the app's most expensive one
        // (it hosts the sidebar List, both pane hosts' key computations, and
        // every menu/sheet modifier), and the wedges that profile as almost
        // pure AttributeGraph invalidation are ALWAYS some hot read
        // subscribing a big body -- the exact shape ConnectionStatusBar was
        // extracted to fix. A count tells you the body ran 393 times; only
        // this tells you WHAT ran it, which is the difference between a named
        // fix and the unnamed kind this campaign has twice regressed on.
        // Off by default: _printChanges is itself expensive.
        if RenderWatch.traceChanges { Self._printChanges() }
        let base = NavigationSplitView {
            activitySidebar
            .safeAreaInset(edge: .top, spacing: 0) {
                if DemoWorkspaceDisclosure.inColumns { DemoWorkspaceDisclosure(part: .sidebar) }
            }
            .navigationSplitViewColumnWidth(
                min: sidebarCollapsed ? 58 : 258,
                ideal: sidebarCollapsed ? 58 : 318,
                max: sidebarCollapsed ? 58 : 478)
            .navigationTitle("Commandem")
            // Visible update affordance (user request): the persistent tray
            // MENU item exists, but a pending build deserves an in-window
            // button like every self-updating app -- you should never have to
            // wonder whether a fresh build is waiting. Appears when
            // AppUpdateWatch detects the installed bundle is newer than this
            // process; relaunch is always the USER's click (no-kill doctrine).
            // SIDEBAR-level, by preference. It briefly moved to the whole
            // window on the theory that a narrow column was why the user never
            // saw it -- but the real cause was that detection never fired at
            // all (AppRelaunch was stat'ing a bundle the installer had renamed
            // aside, so isStale could never be true). With detection fixed the
            // sidebar placement is visible, and it keeps the notice out of the
            // content area.
            .safeAreaInset(edge: .top, spacing: 0) {
                UpdateBanner(model: model, compact: sidebarCollapsed) { showChangelog = true }
            }
            .sheet(isPresented: $showQuickOpen) {
                if let sel = selection,
                   let p = model.projects.first(where: { $0.name == sel }) {
                    QuickOpenSheet(project: p.name,
                                   workingDir: (p.workingDir as NSString).expandingTildeInPath) { rel in
                        openFileTab(project: p.name, relativePath: rel)
                    }
                }
            }
            .sheet(isPresented: $showChangelog) {
                ChangelogView()
            }
            .sheet(isPresented: $showingAdd) {
                AddProjectView(model: model, onCreateNew: {
                    // Defer past this sheet's dismissal; presenting a second
                    // sheet in the same runloop turn is dropped by SwiftUI.
                    DispatchQueue.main.async { showGuidedNew = true }
                }, onCreated: { target in
                    model.requestCreatedProjectOpen(target, refresh: false)
                })
            }
            .sheet(isPresented: $showingImportFolder) {
                ImportProjectsSheet(commandemPath: model.commandemPath, model: model)
            }
            .sheet(isPresented: $showGuidedNew) {
                guidedCreationSheet
            }
            .sheet(isPresented: $showPalette) {
                CommandPaletteView(model: model, selection: userProjectSelection,
                                   appCommands: paletteCommands,
                                   onOpenSession: { project, provider, sessionID in
                    selectProjectFromUser(project)
                    ChatRegistry.shared.viewState(for: project)
                        .selectSession(sessionID, agent: provider)
                }, onOpenRoadmapMission: { project, mission in
                    selectProjectFromUser(project)
                    let state = ChatRegistry.shared.viewState(for: project)
                    state.tab = .roadmap
                    state.roadmapFocus = TranscriptDoc.RoadmapRef(mission: mission)
                }, onOpenRun: { run in
                    selectProjectFromUser(run.project)
                    if run.isTerminal {
                        openReceipts(filter: run.project)
                    } else {
                        openMonitor(.runs)
                    }
                })
            }
            .sheet(isPresented: $showProfileManager) {
                AgentModelSettingsView(projects: model.projects.map(\.name),
                                       commandemPath: model.commandemPath,
                                       initialAgent: profileManagerAutoOpenBuilder ? "personas" : "claude",
                                       autoOpenBuilder: profileManagerAutoOpenBuilder,
                                       initialProject: profileManagerAutoOpenBuilder ? (selection ?? "") : "")
            }
            .sheet(isPresented: $showLoadoutManager) {
                WorkModesManagerView(projects: model.projects.map(\.name),
                                     commandemPath: model.commandemPath)
            }
            .sheet(isPresented: $showShortcuts) {
                KeyBindingsView()
            }
            .sheet(isPresented: $showHelp) {
                HelpView()
            }
            .sheet(isPresented: $showCreateGroup) {
                CreateGroupView(model: model, preselected: createGroupPreselect)
            }
            .sheet(isPresented: $showManageGroups) {
                ManageGroupsView(model: model)
            }
            .sheet(isPresented: $showHandoff) {
                HandoffSheet(from: handoffFrom, to: handoffTo, task: $handoffTask) {
                    let t = handoffTask.trimmingCharacters(in: .whitespacesAndNewlines)
                    guard !t.isEmpty else { return }
                    CommandemDispatch.handoff(commandemPath: model.commandemPath,
                                              from: handoffFrom, to: handoffTo, task: t,
                                              privacyMode: .standard)
                    model.flash("Handed off to \(handoffTo) (staged)")
                }
            }
            .alert("Save current view", isPresented: $workspaceNamePrompt) {
                TextField("Name", text: $workspaceName)
                Button("Save") { saveWorkspace(named: workspaceName) }
                Button("Cancel", role: .cancel) {}
            } message: {
                Text("Saves both panes' tabs, agents, accounts, models and split layout. Saved Views can be assigned as this project's default.")
            }
            .alert("Tags for \(tagEditProject ?? "")", isPresented: Binding(
                get: { tagEditProject != nil }, set: { if !$0 { tagEditProject = nil } })) {
                TextField("comma, separated, tags", text: $tagEditText)
                Button("Cancel", role: .cancel) { tagEditProject = nil }
                Button("Save") {
                    if let proj = tagEditProject {
                        let tags = tagEditText.split(separator: ",")
                            .map { $0.trimmingCharacters(in: .whitespaces) }
                            .filter { !$0.isEmpty }
                        CommandemDispatch.tagSet(commandemPath: model.commandemPath, project: proj, tags: tags)
                        model.flash(tags.isEmpty ? "Cleared tags on \(proj)" : "Tagged \(proj)")
                    }
                    tagEditProject = nil
                }
            } message: {
                Text("Replaces the project's tags in the registry index. For tags that survive a re-add, also set them in polaris.toml.")
            }
            .sheet(isPresented: $showBulkTask) {
                VStack(alignment: .leading, spacing: Space.md) {
                    Text("Queue a task on \(bulkSelected.count) project\(bulkSelected.count == 1 ? "" : "s")")
                        .font(.headline)
                    TextField("Task (e.g. bump deps and run tests)", text: $bulkTaskText, axis: .vertical)
                        .lineLimit(3...6)
                    Text("Queues the same task on each selected project (state-only; the runner drains it).")
                        .font(.caption).foregroundStyle(.secondary)
                    HStack {
                        Spacer()
                        Button("Cancel") { showBulkTask = false }
                        Button("Queue") { bulkQueue(); showBulkTask = false }
                            .buttonStyle(.borderedProminent)
                            .disabled(bulkTaskText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    }
                }
                .padding()
                .frame(width: 440)
            }
            .background(shortcutButtons)
            .background(DesktopGestureProjectTarget(
                identity: (selection ?? "") + "|" + (secondaryContent?.encoded ?? "") + "|" + sidebarOrder.joined(separator: "\u{1f}"),
                primaryProject: selection ?? "",
                available: { project, secondary, delta in gestureProjectAvailable(project, secondary: secondary, delta: delta) },
                step: { project, secondary, delta in gestureStepProject(project, secondary: secondary, delta: delta) }))
            .background(DesktopMiddleGestureWindowGate(
                blocked: homeActive || settingsActive || needsYouActive || weekActive))
            .alert("Remove \(removeTarget ?? "") from commandem?",
                   isPresented: Binding(get: { removeTarget != nil },
                                        set: { if !$0 { removeTarget = nil } })) {
                Button("Cancel", role: .cancel) { removeTarget = nil }
                Button("Remove", role: .destructive) {
                    if let t = removeTarget {
                        model.runCaptured(["remove", t], path: model.commandemPath,
                                          success: "Removed \(t)",
                                          failure: "Remove failed")
                    }
                    removeTarget = nil
                }
            } message: {
                Text("Deletes its registry entry. The in-repo polaris.toml is kept, so you can re-add it later. Won't stop any running job.")
            }
            .alert("New group", isPresented: Binding(
                get: { newGroupProject != nil },
                set: { if !$0 { newGroupProject = nil } })) {
                TextField("Group name", text: $newGroupName)
                Button("Cancel", role: .cancel) { newGroupProject = nil }
                Button("Create") {
                    let name = newGroupName.trimmingCharacters(in: .whitespaces)
                    if let proj = newGroupProject, !name.isEmpty {
                        model.setGroupOverride(proj, to: name) // instant
                        CommandemDispatch.groupCreateAndAdd(
                            commandemPath: model.commandemPath, group: name, project: proj)
                        model.flash("Created \(name), added \(proj)")
                    }
                    newGroupProject = nil
                }
            } message: {
                Text("Create a group and add \(newGroupProject ?? "this project") to it.")
            }
            .alert("Rename \(renameTarget ?? "")", isPresented: Binding(
                get: { renameTarget != nil },
                set: { if !$0 { renameTarget = nil } })) {
                TextField("New name", text: $renameText)
                Button("Cancel", role: .cancel) { renameTarget = nil }
                Button("Rename") {
                    let newName = renameText.trimmingCharacters(in: .whitespaces)
                    if let old = renameTarget, !newName.isEmpty, newName != old {
                        // If the renamed project is selected, follow it to the new
                        // name so the detail pane doesn't fall back to the picker.
                        let wasSelected = selection == old
                        model.runCaptured(["rename", old, newName], path: model.commandemPath,
                                          success: "Renamed to \(newName)",
                                          failure: "Rename failed",
                                          refreshOnSuccess: true)
                        // Carry the app-side, name-keyed prefs across with it --
                        // pin, hide, home order, last selection. Without this the
                        // project comes back unpinned.
                        ProjectPrefs.rename(from: old, to: newName)
                        // Saved Views and their defaults are name-keyed too.
                        try? ProjectSavedViewsStore.shared.renameProject(from: old, to: newName)
                        if wasSelected { selection = newName }
                    }
                    renameTarget = nil
                }
            } message: {
                Text("Renames the project everywhere in commandem (registry, groups, mutes). The in-repo manifest is kept. Reversible.")
            }
            .sheet(isPresented: Binding(
                get: { iconTarget != nil },
                set: { if !$0 { iconTarget = nil } })) {
                if let t = iconTarget {
                    IconPickerSheet(
                        project: t,
                        current: model.projects.first(where: { $0.name == t })?.iconEmoji,
                        onSet: { emoji in
                            model.runCaptured(["icon", t, emoji], path: model.commandemPath,
                                              success: "Set \(t) icon", failure: "Icon change failed")
                            iconTarget = nil
                        },
                        onClear: {
                            model.runCaptured(["icon", t, "--clear"], path: model.commandemPath,
                                              success: "Cleared \(t) icon", failure: "Icon change failed")
                            iconTarget = nil
                        },
                        onCancel: { iconTarget = nil })
                }
            }
            .sheet(isPresented: Binding(get: { propertiesTarget != nil },
                                        set: { if !$0 { propertiesTarget = nil } })) {
                if let name = propertiesTarget,
                   let p = model.projects.first(where: { $0.name == name }) {
                    ProjectPropertiesSheet(
                        project: p,
                        group: model.effectiveGroup(p),
                        commandemPath: model.commandemPath,
                        onRename: {
                            renameText = p.name
                            propertiesTarget = nil
                            renameTarget = p.name
                        },
                        onChangeIcon: {
                            iconText = p.iconEmoji ?? ""
                            propertiesTarget = nil
                            iconTarget = p.name
                        },
                        onEditManifest: {
                            propertiesTarget = nil
                            selectProjectFromUser(p.name)
                        },
                        onClose: { propertiesTarget = nil })
                }
            }
        } detail: {
            // Panes only -- the menu that used to sit above them now lives in
            // the title bar (TitlebarBarAccessory). The command center overlays
            // HERE (the detail column) so it floats over the dual panes while the
            // sidebar stays visible.
            admiralDetail
                .themedSurface(.base, fallback: Color.clear)
                // The live-value feed for the pane boxes (PaneLiveValue.swift),
                // gated on the DISPLAY-FIELD delta: the box is written exactly
                // when the old volatile key would have REMOUNTED the pane --
                // now costing one identity-preserving inner re-evaluation
                // instead. The gate matters as much as the bridge: an
                // unconditional write ran on EVERY churn tick
                // (running_elapsed changes per second) and inflated pane body
                // evals 1.5-2x in the census (286-398 vs ~192 per 90s soak);
                // display-gated, the common tick costs the same nothing it
                // cost on master.
                .onChange(of: resolvedPrimaryProject) { _, p in
                    if Self.paneDisplayDelta(primaryPaneBox.project, p) {
                        primaryPaneBox.project = p
                    }
                }
                .onChange(of: resolvedSecondProject) { _, p in
                    if Self.paneDisplayDelta(secondPaneBox.project, p) {
                        secondPaneBox.project = p
                    }
                }
                .overlay {
                    if settingsActive { settingsSuperPane }
                    // Needs You super-pane (owner decision 2026-10-28,
                    // Option C; formerly the Notifications-only super-pane,
                    // phase 138). Folded into this EXISTING overlay closure
                    // (NOT a new .overlay modifier) so CommandemWindow.body
                    // does not grow past the type-check ceiling.
                    if needsYouActive { needsYouSuperPane }
                    if weekActive { weekSuperPane }
                    if let workPane { workPaneContent(workPane) }
                    // Recent-project switcher HUD (phase 165). Folded into this
                    // EXISTING overlay closure rather than added as a new
                    // .overlay modifier, so CommandemWindow.body does not grow
                    // (the type-check ceiling). The overlay is always present
                    // and self-observes its state, so the window body never
                    // reads the switcher state and activation re-renders only
                    // the HUD leaf.
                    ProjectSwitcherOverlay(state: ProjectSwitcherState.shared, model: model)
                }
                .safeAreaInset(edge: .top, spacing: 0) {
                    if DemoWorkspaceDisclosure.inColumns { DemoWorkspaceDisclosure(part: .detail) }
                }
        }
        .focusedSceneValue(\.commandemProject, selection)
        .onAppear {
            model.refreshThemes() // populate the menu-bar Theme switcher
            // One-time migration from the pre-activity-bar boolean. A user who
            // left the file browser open lands on the Files destination; the
            // obsolete key is then removed so two persistence sources cannot
            // disagree.
            let defaults = TestPrefsOverride.defaults
            if defaults.object(forKey: "commandem.sidebarFiles") != nil {
                if defaults.bool(forKey: "commandem.sidebarFiles") {
                    sidebarActivity = .files
                    SidebarActivityPrefs.set(.files)
                }
                defaults.removeObject(forKey: "commandem.sidebarFiles")
            }
            // Install the recent-project switcher key monitor (phase 165).
            // Idempotent + skipped under the snapshot harness.
            ProjectSwitcherController.shared.start(model: model)
            FindShortcutController.shared.start()
            ChatTabCycleController.shared.start(model: model)
            if ProcessInfo.processInfo.commandemEnv("SNAPSHOT") == nil {
                DesktopMiddleGestureController.shared.start()
                DesktopExtraButtonController.shared.start()
            }
            LiveSnapshot.run(model: model) // COMMANDEM_LIVE_SNAPSHOT: drive + capture the real window, then quit
            if !LiveSnapshot.savedViewsOnly {
                LiveSoak.run(model: model) // COMMANDEM_SOAK: typing+churn soak, verdict from RenderWatch, then quit
            }
            // Full Dock app: ensure the Dock icon + menu bar are present
            // (idempotent; also restores them if a "Minimize to Tray" had
            // dropped to .accessory). Inert under the snapshot harness.
            //
            // Do NOT NSApp.activate() here: .onAppear re-fires on scene
            // re-evaluation / occlusion changes (a MenuBarExtra + Window app
            // hits this), and a blanket activate(ignoringOtherApps:) on each
            // re-fire was stealing focus to Commandem while the user worked in
            // another app. The legitimate activations are explicit on the open
            // paths -- launch (LaunchWindowOpener) and the tray's "Open Commandem
            // Window" (restoreFromTray) -- so this isn't lost.
            if !isSnapshotting && !LiveSnapshot.noActivate {
                NSApp.setActivationPolicy(.regular)
            }
            appearedAt = Date()
            if !didDefaultHome {
                didDefaultHome = true
                // Land on the command center HOME by default (the separate,
                // elevated command screen) rather than auto-selecting a project
                // and jamming the command center into a single inline pane. The
                // panels stay blank with a "select a project" placeholder until
                // you choose one. A scene-restored selection (a session you had
                // open) keeps its panels instead of opening home. One-shot so an
                // onAppear re-fire (occlusion/scene re-eval) can't reopen home.
                if selection == nil {
                    openHome()
                }
            }
            // @SceneStorage selection may already be set on relaunch (no
            // onChange fires), so restore/default the panes here too.
            restoreOrDefaultPanes()
        }
        // WINDOW-WIDE folder drop: register + open. The sidebar List has its
        // own targeted drop (accent ring); this outer catch-all exists because
        // a user's mental model is "drop the folder into Commandem" -- and a
        // drop landing on the detail pane used to hit NO handler, so the drag
        // just raised the window and nothing happened (reported exactly that
        // way). Same handler; the sidebar's inner onDrop wins inside its area.
        .onDrop(of: [.fileURL], isTargeted: nil) { providers in
            handleProjectDrop(providers)
            return true
        }
        .onChange(of: selection) { sel in
            // Flush the OUTGOING project's active composer before anything
            // else below reads or mutates selection state. ChatPaneView
            // deliberately has no .id() across a project switch (the reused-
            // host freeze fix), so a switch inside the 450ms native-typing
            // debounce window used to hand that reused host an unflushed
            // draft -- same mechanism, same fix, as the within-project
            // tab-switch case (ProjectDetailView.flushDepartingComposer,
            // 2026-10-09 audit finding 1). Must run before `lastProject` is
            // overwritten below: lastProject is still the departing project
            // here.
            if sel != lastProject {
                let tabs = ChatTabStore.state(for: lastProject)
                if tabs.fileTab(tabs.selected) == nil {
                    ComposerFlushRegistry.flushIfMounted(
                        ChatTabStore.resolvedNamespace(forLocalID: tabs.selected, inPane: lastProject))
                }
            }
            // Mirror the selection for the launch-restore fallback (see the
            // lastSelectionRaw declaration). Never cleared on nil: "last
            // project" should survive passing through the no-selection state.
            if let sel {
                lastSelectionRaw = sel
                // One News-unread refresh per project SELECTION (and again on each
                // app activation): window level, never per pane mount, no timer,
                // and no other project is scanned.
                ProjectNewsUnreadStore.noteSelected(project: sel, commandemPath: model.commandemPath)
                // Per-switch latency probe: stamp the moment the switch
                // lands; the transcript's first committed frame closes it.
                SwitchProbe.begin(sel)
                AppResponsivenessEvidence.beginProjectSwitch(
                    project: sel, paneKey: sel)
                // Recency history for the Ctrl-Tab project switcher (phase 165).
                // O(1) splice on a plain (non-@Published) store -- recording a
                // visit must NOT invalidate this body, per the render doctrine.
                ProjectMRU.shared.record(sel)
            }
            updateDisplayedChats()
            // Companion-follow: a second pane showing the project you were JUST
            // on (the common "detail + its roadmap/diff" split) follows the new
            // selection. Use the pin default until that project's secondary
            // tab is explicitly changed in this session. A pane deliberately pinned
            // to a DIFFERENT project is left alone (cross-project comparison is
            // the reason pinning exists). Must run BEFORE lastProject is
            // overwritten below: lastProject is the previous selection here.
            if let sel { secondaryPreview.followSelection(sel, previous: lastProject) }
            let pinnedProj: String? = {
                if case .project(let p)? = secondaryContent { return p }
                return nil
            }()
            if let sel,
               Self.secondPaneShouldFollow(follows: secondPaneFollowsSelection,
                                           sel: sel, lastProject: lastProject,
                                           pinned: pinnedProj),
               pinnedProj != nil {
                prepareFollowingPane(sel)
                secondaryContent = .project(sel)
            }
            if let sel { lastProject = sel }
            // Opening a project dismisses the command-center super-pane so its
            // detail is revealed -- double-clicking a project in the sidebar
            // "enters" it rather than leaving the command screen floating over
            // it. The Home button (Cmd-Shift-H) brings the command center back.
            if WorkPane.shouldDismiss(onSelection: sel, current: workPane) { workPaneHost.requestClose() }
            if sel != nil, homeActive {
                // Instant (no animation) during the launch window: a
                // scene-restored selection lands moments after home defaults
                // on, and the animated home-dismiss read as sloppy startup
                // churn (home flashes on, then visibly slides away). A real
                // user click later still animates.
                if Date().timeIntervalSince(appearedAt) < 3 {
                    homeActive = false
                } else {
                    withAnimation(Motion.animation(.easeInOut(duration: 0.2))) { homeActive = false }
                }
            }
            // Refresh the polaris.toml cache once per selection change so the
            // roadmap-companion body-property stays syscall-free per render.
            refreshCompanionToml(sel)
            // Projects often load AFTER onAppear, so selection is set here for
            // the first time -- restore/default the second pane once it is.
            restoreOrDefaultPanes()
            // Keep next launch's split prediction tracking the live companion
            // (selection changes are rare; this is never a per-keystroke
            // write). Only once settled -- pre-settle the companion is nil by
            // gate, not by truth. Honest gap: a primary-tab change to/from
            // Roadmap also flips the companion and is not mirrored here; a
            // stale prediction from that costs one collapse at next launch's
            // settle, the rare reverse of the jump this removes.
            if launchSettled { companionExpectedRaw = roadmapCompanionProject ?? "" }
        }
        // A file-link tap in the chat (FileLinkOpen, "open in Commandem" pref)
        // posts a request here; show it in the second pane, then clear the
        // request so an identical re-tap fires again.
        .onChange(of: model.openFileRequest) { req in
            guard let req else { return }
            openSecondaryPreview(.file(req.project, req.relativePath))
            model.openFileRequest = nil
        }
        .onChange(of: model.openImageRequest) { url in
            guard let url else { return }
            openSecondaryPreview(.image(url))
            model.openImageRequest = nil
        }
        // Persist the 2nd-pane composition so it restores next launch -- but
        // ONLY a .project pane. A .file preview is a GLANCE, not layout: when
        // it persisted, one tap on a chat file chip silently became the
        // permanent companion, evicting the roadmap companion on every later
        // launch ("roadmap no longer opens; files shows instead" -- user
        // regression 2026-07-25). Images are transient the same way. Only a
        // whole-pane close clears; a preview return restores its durable origin.
        .onChange(of: secondaryContent) { content in
            updateDisplayedChats()
            if let restored = secondaryPreview.observe(content) {
                secondPaneFollowsSelection = restored.followsSelection
                roadmapCompanionHidden = restored.companionHidden
                lastSecondaryRaw = restored.durableContent
                return
            }
            if let content {
                if case .project = content {
                    // A deliberate project pane reactivates the slot. A
                    // transient preview preserves the hidden-origin preference.
                    roadmapCompanionHidden = false
                    let enc = content.encoded
                    if !enc.isEmpty { lastSecondaryRaw = enc }
                }
                // .file / .image: keep the last durable pane untouched.
            } else {
                lastSecondaryRaw = ""
            }
        }
        // Projects usually arrive after onAppear; retry the one-time restore the
        // moment they do (guarded by didRestoreSession, so it runs once).
        .onChange(of: model.projects.count) { _ in
            // A relaunch-restored selection had no workingDir when onAppear ran;
            // seed the toml cache now that projects (and their dirs) are loaded.
            if companionTomlName != selection { refreshCompanionToml(selection) }
            restoreOrDefaultPanes()
        }
        // Keep the cached group list in sync (see recomputeGroups: this replaced
        // a per-row full-project scan that profiled hot during switching).
        .onChange(of: model.projects) { _ in
            recomputeGroups()
            checkNotificationRestore()
        }
        .onChange(of: model.groupOverrides) { _ in recomputeGroups() }
        .onAppear { recomputeGroups() }
        // Keep the launch/runtime observers in a second expression. Xcode 27's
        // Swift 6.4 constraint solver otherwise tries to infer this entire
        // window, including every sheet and observer above, as one nested type
        // and gives up in release builds.
        return AnyView(base)
        // The launch-settle latch for the companion gate (see
        // roadmapCompanionProject). Waits for the FIRST snapshot (projects
        // non-empty) plus a 4s quiet margin, so the companion's full-pane
        // mount never coincides with the first-snapshot layout storm. Latches
        // once; never re-fires.
        .task {
            while model.projects.isEmpty && !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 250_000_000)
            }
            try? await Task.sleep(nanoseconds: 4_000_000_000)
            if !Task.isCancelled {
                launchSettled = true
                // The launch split reservation resolves here: the companion is
                // now allowed to mount, so either the real pane takes over the
                // reserved slot in the same frame, or the prediction was wrong
                // and dropping the flag collapses the ghost (the rare case;
                // see LaunchPaneReservation). Also record the settled
                // companion state for the NEXT launch's prediction.
                launchReserveSecondPane = false
                companionExpectedRaw = roadmapCompanionProject ?? ""
            }
        }
        .onChange(of: model.pendingNavigation) { nav in
            guard let nav, !nav.isEmpty else { return }
            // Consume ONLY when satisfiable. A just-registered project (dock
            // folder drop) isn't in model.projects until the next snapshot
            // tick, and the old clear-then-match dropped the request on the
            // floor -- the drop registered but the window stayed on the old
            // project. Left pending, the projects onChange below retries.
            if navigateToProject(nav) { consumePendingNavigation(nav) }
        }
        .onChange(of: model.projects.count) { _ in
            // Retry a pending navigation once the snapshot carries the
            // project (the second half of the dock-drop fix above).
            if let nav = model.pendingNavigation, navigateToProject(nav) {
                consumePendingNavigation(nav)
            }
        }
        .onChange(of: model.pendingMonitor) { want in
            // The menu-bar Monitor item opened the window; present
            // the Monitor pane and clear the one-shot signal.
            guard want else { return }
            model.pendingMonitor = false
            openMonitor(nil)
        }
        .onChange(of: observedPendingWindowCommand, perform: model.receivingWindowCommand { cmd in
            // Independent windows: every open window sees the one shared
            // command; only the one the user is in runs and clears it.
            guard MainWindowRegistry.shared.handlesCommand(windowHandle) else { return }
#if DEBUG
            let pendingHandler = GuidedAppTestDriverSlice.beginPendingCommandHandler(
                model: model, generation: guidedAppTestDriverGeneration, command: cmd)
            defer {
                GuidedAppTestDriverSlice.endPendingCommandHandler(pendingHandler,
                    model: model, generation: guidedAppTestDriverGeneration, command: cmd)
            }
#endif
            // A top-of-screen app-menu command (CommandemCommands) opened the
            // window; run the named action and clear the one-shot signal.
            guard let cmd else { return }
#if DEBUG
            let guidedObservation = GuidedAppTestDriverSlice.captureCommandObservation(
                command: cmd, requestID: model.createdProjectOpenRequest?.id,
                readyRequestID: model.createdProjectOpenReady?.requestID,
                generation: guidedAppTestDriverGeneration, model: model)
            defer {
                if let guidedObservation {
                    recordGuidedAppTestDriverState(cmd, observation: guidedObservation)
                }
            }
#endif
            model.pendingWindowCommand = nil
            switch cmd {
#if DEBUG
            case let command where command.hasPrefix("appTestDriver:guidedHandoff:record:") && GuidedAppTestDriverSlice.enabled:
                recordGuidedAppTestDriverState(command)
#endif
            // Dialogs / overlays.
            case "projectCreatedOpenWaiting": receiveCreatedProjectOpen(waiting: true)
            case "projectCreatedOpen": receiveCreatedProjectOpen(waiting: false)
            case "palette": showPalette = true
            case "launchSquadron": showSquadronLaunch = true
            case "importFolder": showingImportFolder = true
            case WorkPane.closeCommand: closeWorkPane()
            // Plain "reviews" clears any earlier PR focus; reviewsFocus: sets one.
            case "reviews": openReviews(focus: nil)
            case let c where WorkPane.forCommand(c) != nil:
                if let pane = WorkPane.forCommand(c) {
                    // A replay/context command with no run named opens nothing.
                    if consumePendingWorkPaneInputs(pane) { openWorkPane(pane) }
                }
            // Next item waiting on you (navigation only; see NextWaiting.swift).
            case AdmiralTab.windowCommand: openAdmiralPanel()
            case let c where c.hasPrefix(AdmiralPanelState.sizeCommandPrefix) || c.hasPrefix(AdmiralPanelState.sideCommandPrefix):
                openAdmiralPanel(); admiralPanel.apply(sizeCommand: c)
            case "nextWaiting": NextWaitingController.shared.press(model: model)
            // Selecting a project does not close the Needs You overlay (only Home
            // closes on selection), and re-selecting the current project fires
            // no onChange at all, so the walker closes both overlays itself.
            // A walked PR opens the Reviews sheet on that PR ("project#number").
            case let c where c.hasPrefix("reviewsFocus:"):
                openReviews(focus: String(c.dropFirst("reviewsFocus:".count)))
            case let c where c.hasPrefix("nextWaitingProject:"):
                let name = String(c.dropFirst("nextWaitingProject:".count))
                if model.projects.contains(where: { $0.name == name }) {
                    needsYouActive = false
                    homeActive = false
                    selection = name
                } else {
                    openNeedsYou(.inbox)
                }
            case "add": showingAdd = true
            case "project:next": stepSelection(1)
#if DEBUG
            // Existing live-snapshot driver: these commands affect only its
            // isolated seeded window, never an ordinary app or owner state.
            case "seededCoordination:split" where SeededDemoWorkspace.context?.simulation != nil && ProcessInfo.processInfo.environment["COMMANDEM_HARBOR_COORDINATION_CAPTURE"] != nil:
                homeActive = false; settingsActive = false; needsYouActive = false; weekActive = false
                closeWorkPane()
                if let sel = selection, sel == "Harbor Desk" {
                    pinSecondPane(sel)
                    SeededDemoSimulationProbe.splitApplied = true
                }
            case "seededCapture:split" where SeededDemoWorkspace.context != nil && ProcessInfo.processInfo.environment["COMMANDEM_SEEDED_DEMO_CAPTURE"] == "1":
                homeActive = false; settingsActive = false; needsYouActive = false; weekActive = false
                closeWorkPane()
                if let sel = selection { pinSecondPane(sel) }
            case "seededCapture:single" where SeededDemoWorkspace.context != nil && ProcessInfo.processInfo.environment["COMMANDEM_SEEDED_DEMO_CAPTURE"] == "1":
                hideSecondPane()
            case "dualPaneWidth:pair" where DualPaneWidthProbe.enabled:
                if let sel = selection { pinSecondPane(sel) }
#endif
            case "clickwindowCapture:single" where ClickWindowCapture.active:
                hideSecondPane()
            case "clickwindowReset" where ClickWindowCapture.active:
                // Harness only: back to the plain project window after Inbox, Week, Settings or a work pane.
                homeActive = false; settingsActive = false; needsYouActive = false; weekActive = false
                closeWorkPane()
            case "clickwindowPaletteClose" where ClickWindowCapture.active:
                showPalette = false
            case "toggleSecondPane": toggleSecondPane()
            case "newChatTab": addNewChatTab()
            case "chatTab:close": CloseTabShortcut.performCurrent()
            case "chatTab:undoClose": CloseTabShortcut.undoCurrent()
            case "chatTab:prev": cycleChatTab(-1)
            case "chatTab:next": cycleChatTab(1)
            case "chatTab:search": openChatTabSearch()
            case let command where command.hasPrefix("tabSearchOther:") && LiveSnapshot.enabled:
                tabSearchOtherFixture(String(command.dropFirst("tabSearchOther:".count)))
            case let c where c.hasPrefix("loadout:"): LoadoutShortcut.post(command: c, project: selection)
            case "project:prev": stepSelection(-1)
            case "guidedNew":
#if DEBUG
                GuidedAppTestDriverSlice.observeGuidedNewCommand(model: model, generation: guidedAppTestDriverGeneration,
                                                                 presented: showGuidedNew, before: true)
#endif
                showGuidedNew = true
#if DEBUG
                GuidedAppTestDriverSlice.observeGuidedNewCommand(model: model, generation: guidedAppTestDriverGeneration,
                                                                 presented: showGuidedNew, before: false)
#endif
            case "usage": openMonitor(.providers)
            case "profileMenu": NotificationCenter.default.post(name: .commandemOpenProfileMenu, object: nil)
            case "monitorLiveClose" where LiveSnapshot.enabled: closeWorkPane()
            case "health", "monitor:projects": openMonitor(.projects)
            case "monitor": openMonitor(nil)
			case "monitor:runs": openMonitor(.runs)
			case "monitor:services": openMonitor(.services)
            // Fleet area (Mission m-7aaf3a41, S13): its own standalone
            // NSWindow (FleetArea.swift), not a sheet on THIS body -- see
            // the documented type-check ceiling note there.
            case "fleet": FleetWindow.show(model: model)
            case "fleet:swarms": FleetWindow.show(model: model, initialTab: .swarms)
            case "debriefLiveClose" where LiveSnapshot.enabled: closeWorkPane()
            case "debrief":
                // Never filter the list behind a Debrief.
                if let id = model.pendingDebriefRunID { openReceipts(debrief: id) }
                model.pendingDebriefRunID = nil
            // "approvals" / "inbox" / "notifications" are the STABLE,
            // pre-existing pendingWindowCommand strings every call site
            // across the app (CommandemApp.swift's native-notification
            // click-through and app menu, DockMenu.swift, HomeCommandCenter
            // widget taps, KeyBindings.swift's user-assignable palette
            // commands) already dispatches -- unchanged by this
            // consolidation. Only the HANDLING changed: all three now open
            // the ONE "Inbox" super-pane (titled "Needs You" from
            // 2026-10-28 to 2026-10-29) at the matching tab instead of
            // three separate surfaces (owner decision 2026-10-28, Option C).
            case "approvals": openNeedsYou(.approvals)
            case "inbox": openNeedsYou(.inbox)
            case "runMonitor": openMonitor(.runs)
            case "commandCenter": openHome(inlet: "goal")
            case "changelog": showChangelog = true
            case "manageGroups": showManageGroups = true
            case "shortcuts": showShortcuts = true
            case "help": showHelp = true
            case ConfigurationDestination.profiles.windowCommand:
                showProfileManager = true
            // Harness-only (LiveSnapshot, Mission m-ad137ec2 U1): opens
            // Profiles straight to Personas with the Agent Builder sheet
            // already presented, so a scripted live capture reaches that new
            // window-level overlay in one hop.
            case "agentBuilderLive" where LiveSnapshot.enabled:
                profileManagerAutoOpenBuilder = true
                showProfileManager = true
            case "agentBuilderLiveClose" where LiveSnapshot.enabled:
                showProfileManager = false
                profileManagerAutoOpenBuilder = false
            case ConfigurationDestination.loadouts.windowCommand:
                showLoadoutManager = true
            case ConfigurationDestination.security.windowCommand:
                TestPrefsOverride.defaults.set(SettingsSection.security.rawValue,
                                          forKey: "commandem.settingsTab")
                showSettingsPane()
            case ConfigurationDestination.allSettings.windowCommand, "settings":
                showSettingsPane()
            case "notifications": openNeedsYou(.notifications)
            case "week": openWeek()
            case "missionControl": openHome()
            case "home": openHome()
            case "broadcast": openHome(inlet: "goal")
            case "announce": openHome(inlet: "announce")
            case "saveWorkspace": workspaceName = ""; workspaceNamePrompt = true
            case "savedViews": showSavedViews = true
#if DEBUG
            case let command where command.hasPrefix("yourDay:selectProject:") && YourDayHook.enabled:
                // The production sidebar-click path: set the selection, show the chat tab.
                let project = String(command.dropFirst("yourDay:selectProject:".count))
                didRestoreSession = true
                didDefaultPanes = true
                homeActive = false
                launchSettled = true
                chatRegistry.viewState(for: project).tab = .chat
                selection = project
                lastProject = project
#endif
            case let command where command.hasPrefix("previewFixture:") && PreviewReturnVerification.enabled:
                previewFixtureCommand(String(command.dropFirst("previewFixture:".count)))
            case let command where command.hasPrefix("tabClickFixture:") && ChatTabClickLiveProbe.enabled:
                tabClickFixtureCommand(String(command.dropFirst("tabClickFixture:".count)))
            case let command where command.hasPrefix("tabDragFixture:") && ChatTabDragLiveProbe.enabled:
                tabDragFixtureCommand(String(command.dropFirst("tabDragFixture:".count)))
            case let command where command.hasPrefix("tabCycleFixture:") && ChatTabCycleLiveProbe.enabled:
                tabCycleFixtureCommand(String(command.dropFirst("tabCycleFixture:".count)))
            case "savedViewsFixture" where LiveSnapshot.savedViewsOnly:
                let view = LiveSnapshot.savedViewFixture()
                do {
                    try savedViews.save(view)
                    try savedViews.setDefault(view, for: view.primary.project)
                    applySavedView(view)
                } catch { model.flash(error.localizedDescription) }
            case "savedViewsFixtureLeave" where LiveSnapshot.savedViewsOnly:
                showSavedViews = false
                // Deliberately perturb the primary preference before leaving:
                // re-entry must restore the assigned view, not last-used state.
                if let project = selection {
                    chatRegistry.viewState(for: project).chatModel = "default"
                    // Close the restored chat tabs too: re-entry must rebuild
                    // them from the default view (the automatic apply fills a
                    // pane that has only its own chat), proving restore rather
                    // than mere persistence.
                    for id in ChatTabStore.state(for: project).ids.dropFirst() {
                        let ns = ChatTabStore.resolvedNamespace(forLocalID: id, inPane: project)
                        ChatTabStore.closeTab(id, in: project)
                        chatRegistry.closeChatTab(namespace: ns)
                    }
                }
                selection = model.projects.last?.name
            case "savedViewsFixtureReopen" where LiveSnapshot.savedViewsOnly:
                selection = LiveSnapshot.savedViewFixture().primary.project
            case "savedViewsFixtureVerify" where LiveSnapshot.savedViewsOnly:
                do {
                    let actual = try captureSavedView(named: "Build + review")
                    try JSONEncoder().encode(actual).write(to:
                        URL(fileURLWithPath: LiveSnapshot.dir!).appendingPathComponent("saved-view-restored.json"))
                } catch { model.flash(error.localizedDescription) }
            case "palette:overview": selectProjectFromUser(nil)
            // The assembled home (the command-center super-pane over a cleared
            // selection). Used by the live-snapshot harness to capture the
            // real OverviewView in its shipped host.
            case "overview": selection = nil; openHome()
            // Navigation.
            case "nextProject": moveSelection(1)
            case "prevProject": moveSelection(-1)
            case "sidebar:compact": sidebarCollapsed = true
            case "sidebar:expanded": sidebarCollapsed = false
            case "sidebar:toggle": sidebarCollapsed.toggle()
            case "sidebar:projects": openSidebarActivity(.projects)
            case "sidebar:files": openSidebarActivity(.files)
            case "sidebar:search": openSidebarActivity(.search)
            case "sidebar:changes": openSidebarActivity(.changes)
            case "sidebar:agents": openSidebarActivity(.agents)
            case "filter:all": filter = .all
            case "filter:attention": filter = .attention
            case "filter:active": filter = .active
            case DesignTabRouting.command: openDesignTab()
            case "tab:cyclePrev": cycleTab(-1)
            case "tab:cycleNext": cycleTab(1)
            case "quickOpen": if selection != nil { showQuickOpen = true }
            // Dispatch on the selected project.
            case "openClaude": if let s = selection { CommandemDispatch.open(commandemPath: model.commandemPath, project: s) }
            case "openCode": if let s = selection { CommandemDispatch.openCode(commandemPath: model.commandemPath, project: s) }
            case "openTerminal": if let s = selection { CommandemDispatch.openTerminal(commandemPath: model.commandemPath, project: s) }
            default:
                // "tab:<RawValue>" switches the selected project's detail tab.
                if cmd.hasPrefix("tab:"), let s = selection,
                   let t = ProjectDetailView.Tab(rawValue: String(cmd.dropFirst(4))) {
                    chatRegistry.viewState(for: s).tab = t
                }
                // "section:<plan|monitor|review>" is the Plan / Monitor / Review
                // button's own path: the section's remembered entry for this project.
                else if cmd.hasPrefix("bar:"), let s = selection, let n = Int(cmd.dropFirst(4)) {
                    let d = TestPrefsOverride.defaults
                    let hidden = d.string(forKey: TabLayoutPrefs.hiddenKey) ?? ""
                    switch ToolbarShortcuts.buttonTarget(index: n, hiddenRaw: hidden,
                                                         orderRaw: d.string(forKey: TabLayoutPrefs.orderKey) ?? "") {
                    case .tab(let t)?: chatRegistry.viewState(for: s).tab = t
                    case .section(let section)?:
                        if let entry = ProjectSectionNav.target(for: section, project: s, hiddenRaw: hidden) {
                            chatRegistry.viewState(for: s).tab = ProjectSectionNav.navigate(to: entry, project: s)
                        }
                    case nil: NSSound.beep()   // fewer than N buttons are showing
                    }
                }
                else if cmd.hasPrefix("section:"), let s = selection,
                        let section = ProjectNavStrip.Section.allCases.first(where: {
                            ProjectSectionMemory.sectionKey($0) == String(cmd.dropFirst(8)) }),
                        let entry = ProjectSectionNav.target(
                            for: section, project: s,
                            hiddenRaw: TestPrefsOverride.defaults.string(forKey: TabLayoutPrefs.hiddenKey) ?? "") {
                    chatRegistry.viewState(for: s).tab = ProjectSectionNav.navigate(to: entry, project: s)
                }
                else if cmd.hasPrefix("section:") {
                    NSSound.beep()   // its button is hidden or no pane of it is visible
                }
                // "switchProject:<name>" commits the recent-project switcher's
                // choice (phase 165). Routed through this one-shot so the
                // controller never touches the @SceneStorage selection directly.
                else if cmd.hasPrefix("switchProject:") {
                    let name = String(cmd.dropFirst("switchProject:".count))
                    if model.projects.contains(where: { $0.name == name }) {
                        selectProjectFromUser(name)
                    }
                }
            }
        })
        .onDisappear {
            // Full Dock app now: closing the window keeps the Dock icon + menu
            // bar (the app stays running). Only the explicit "Minimize to Tray"
            // drops to accessory -- and it HIDES the window rather than closing
            // it, so this onDisappear never fires for that path (chats survive).
            // LAST window closed: stop live chats and detach terminal clients.
            // Explicit background holders retain their shells/history. Transient
            // chat and sign-in processes are still stopped.
            // The explicitly enabled phone server is app-scoped and remains
            // available while this menu-bar app is still running; deterministic
            // app-termination teardown lives in SnapshotDelegate.
            // Multi-window rules: closing ONE window while another is open
            // must NOT kill the shared sessions (both windows render the same
            // registries), and the tray-minimize path (windows HIDDEN, not
            // closed) suspends teardown entirely. The check runs a tick later
            // so the closing window has left the live set either way.
            // The host/Matrix callbacks capture this window and the window holds
            // them in @State: break that cycle now that the window is closing.
            workPaneHost.detachOwner()
            matrixPaneActions.detach()
            // A view disappearing is not a window closing (m-1c612ea2): the
            // check waits a grace period and needs no registered window left.
            MainWindowTeardown.windowViewDisappeared {
                chatRegistry.stopAllForWindowClose()
                TerminalRegistry.shared.stopAll()
            }
        }
        .overlay(alignment: .bottom) {
            if let b = model.undoBanner {
                HStack(spacing: Space.md) {
                    Text(b.message).font(.callout)
                    Button("Undo") { model.performUndo() }
                        .buttonStyle(.borderless)
                        .fontWeight(.semibold)
                }
                .padding(.horizontal, 14).padding(.vertical, Space.sm)
                .background(.regularMaterial, in: Capsule())
                .overlay(Capsule().strokeBorder(.secondary.opacity(0.25)))
                .padding(.bottom, 36)
                .transition(.move(edge: .bottom).combined(with: .opacity))
            } else if let t = model.toast {
                statusToast(t)
            }
        }
        .animation(Motion.animation(.easeInOut(duration: 0.2)), value: model.toast)
        .animation(Motion.animation(.easeInOut(duration: 0.2)), value: model.undoBanner?.id)
        // The whole top bar lives in the real macOS title bar: left buttons
        // (right-aligned to the sidebar's edge), centered command palette, right
        // buttons (far right) -- all hosted in one click-through titlebar
        // accessory (frame-laid-out so they paint; it reads the sidebar's right
        // edge straight from the NSSplitView).
        .background(TitlebarBarAccessory(
            key: titlebarKey,
            // The accessory's THREE hosts are their own SwiftUI graphs -- the
            // wedge-39 blind spot (layout=+0 winlayout=+0 while a 1000-sample
            // storm ran somewhere). The probe rides the leading view so a
            // titlebar-graph layout pass reports as `title:`; the hosts stay
            // concrete (a .background on all three would erase their generic
            // types through NSHostingView<L/C/T>).
            leading: { titlebarLeadingButtons.background(LayoutBeaconProbe(counter: .titlebar))
                .environment(\.renderContext, renderContext.inPane("titlebar")) },
            center: { titlebarCenterGroup.environment(\.renderContext, renderContext.inPane("titlebar")) },
            trailing: { titlebarTrailingButtons.environment(\.renderContext, renderContext.inPane("titlebar")) }))
        // Drop NavigationSplitView's automatic sidebar toggle -- ours is in the
        // title bar's leading group, and a stray auto toggle would shift the
        // accessory's leading origin and throw off the palette centering.
        .modifier(HideSidebarToggle())
    }

    /// The projects in the same order as the expanded sidebar, resolved to
    /// value snapshots once for the compact rail. Keeping one row per project
    /// matters when smart groups overlap: the expanded sidebar may repeat a
    /// project under a smart section, but an icon rail must stay spatially
    /// stable and unambiguous.
    private var compactSidebarProjects: [CommandemProject] {
        let byName = Dictionary(uniqueKeysWithValues: model.projects.map { ($0.name, $0) })
        var seen = Set<String>()
        return sidebarOrder.compactMap { name in
            guard seen.insert(name).inserted else { return nil }
            guard let p = byName[name] else { return nil }
            // Same hide as the named sidebar (the rail has no search box, so
            // the search override never applies here) -- including a parent
            // the user expanded in the full sidebar, so switching to the
            // compact rail mid-session doesn't re-hide what was just shown.
            if model.sidebarTreeProjection.rowHidden(p, search: "",
                                     showInfra: sidebarShowInfra,
                                     expandedParents: expandedWorkbenchParents) { return nil }
            return p
        }
    }

    /// Icons-only project navigation shown by Cmd-B / the title-bar sidebar
    /// button. It preserves the full row's selection, configured click actions,
    /// context menu, status, terminal, and unread signals while giving the
    /// detail panes back roughly 200 points of horizontal space.
    @ViewBuilder private var compactProjectList: some View {
        // List delegates scrollbar policy to NSTableView/NSScrollView; with
        // macOS "Always show scroll bars" it ignored
        // .scrollIndicators(.hidden) and painted a thick bar over this 58pt
        // rail. This compact surface does not need table semantics, so use the
        // scroll container whose showsIndicators contract is authoritative.
        ScrollView(.vertical, showsIndicators: false) {
            LazyVStack(spacing: 0) {
                ForEach(compactSidebarProjects) { p in
                    Button {
                        selectProjectFromUser(p.name)
                        applySidebarClick(sidebarSingleClick, to: p.name)
                    } label: {
                        CompactProjectRow(
                            name: p.name,
                            detail: rowDetail(p),
                            dotColor: statusColor(p),
                            statusText: statusText(p),
                            statusBadgeVisible: statusBadgeVisible(p), statusBadgeState: statusBadgeState(p),
                            terminalLive: TerminalRegistry.shared.isLive(p.name),
                            boardUnread: p.boardUnread ?? 0,
                            avatar: ProjectAvatar(p, size: 28),
                            accessibilityExtra: SidebarHoverCardModel.accessibilityExtra(for: p),
                            cardModel: { await sidebarHoverCardModel(for: p) })
                            .equatable()
                            .padding(.vertical, 6)
                            .padding(.horizontal, 9)
                            .background {
                                if selection == p.name {
                                    RoundedRectangle(cornerRadius: Radius.md)
                                        .fill(Color.accentColor.opacity(0.13))
                                        .padding(.horizontal, 4)
                                }
                            }
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(p.name)
                    .accessibilityValue((selection == p.name ? "Selected, " : "")
                                        + statusText(p)
                                        + (SidebarHoverCardModel.accessibilityExtra(for: p).isEmpty ? ""
                                           : ", " + SidebarHoverCardModel.accessibilityExtra(for: p)))
                    .accessibilityAddTraits(selection == p.name ? .isSelected : [])
                    .deferredContextMenu { rowMenuItems(p) }
                    .simultaneousGesture(TapGesture(count: 2).onEnded {
                        selectProjectFromUser(p.name)
                        applySidebarClick(sidebarDoubleClick, to: p.name)
                    })
                }
            }
        }
        .themedListBackground(.sidebar)
        .background(LayoutBeaconProbe(counter: .sidebar))
        .background(LayoutBeaconProbe(counter: .sidebar, sub: .sidebar))
        .environment(\.renderContext, renderContext.inPane("sidebar"))
    }

    @ViewBuilder
    private func section(_ title: String, _ projects: [CommandemProject]) -> some View {
        // Workbenches are agent INFRASTRUCTURE, not peers of real projects, so
        // their rows are hidden (SidebarTree.rowHidden; an explicit search for
        // one still finds it, an orphan still shows, and a parent the user
        // expanded via its "N workbenches" chip shows its children too). The
        // parent project carries a static COUNT, never live state -- see
        // SidebarTree's "PARENT BADGE, revisited" comment -- and its context
        // menu still opens one directly.
        let rows = projects.filter {
            !model.sidebarTreeProjection.rowHidden($0, search: search,
                                  showInfra: sidebarShowInfra,
                                  expandedParents: expandedWorkbenchParents)
        }
        if !rows.isEmpty {
            Section(title) {
                // The Idle bucket is the one that grows unbounded (Pinned /
                // Attention / Active stay naturally small); cap it with an
                // explicit "Show all N" row rather than ever auto-truncating
                // a smaller section. SidebarIdleCap.visibleCount is the pure
                // decision (unit-tested in SidebarIdleCapTests without
                // hosting the window); title-gated so a section that's long
                // for a principled reason -- e.g. a broad smart group -- is
                // never silently cut.
                let visible = SidebarIdleCap.visibleCount(
                    title: title, rowCount: rows.count, showAll: showAllIdle)
                let capped = Array(rows.prefix(visible))
                ForEach(capped) { p in
                    projectRow(p)
                    // Lanes no longer ride model.projects (see
                    // CommandemStream.streamArguments), so an expanded
                    // parent's children come from the on-demand
                    // workbenchLaneCache instead of a SidebarTree reveal.
                    if expandedWorkbenchParents.contains(p.name) {
                        workbenchLaneRows(p)
                    }
                }
                if capped.count < rows.count {
                    Button("Show all \(rows.count)") {
                        showAllIdle = true
                    }
                    .buttonStyle(.plain)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                }
            }
        }
    }

    // workbenchLaneRows renders one expanded parent's lane children,
    // fetched on demand via workbenchLaneCache (toggleWorkbenchExpansion
    // kicks the fetch off; this just reads whatever's cached). `.task(id:)`
    // is a second, idempotent trigger -- fetchIfNeeded no-ops once cached
    // -- so a lane list fetched while the window was in a different state
    // (e.g. the compact rail) still loads if this view mounts first. Tapping
    // a lane navigates to its own detail pane, same as a Workbenches submenu
    // item.
    @ViewBuilder
    private func workbenchLaneRows(_ p: CommandemProject) -> some View {
        let lanes = workbenchLaneCache.lanes[p.name] ?? []
        ForEach(lanes) { lane in
            WorkbenchLaneRow(name: lane.projectName(base: p.name), dirty: lane.dirty)
                .equatable()
                .tag(lane.projectName(base: p.name))
        }
        .task(id: p.name) {
            workbenchLaneCache.fetchIfNeeded(project: p.name, commandemPath: model.commandemPath)
        }
    }

    // projectRow builds a sidebar row. In normal mode it's a selectable
    // navigation row with hover quick-actions + right-click menu. In bulk
    // Select mode it's a checkbox toggle into bulkSelected (taps select,
    // they don't navigate). One helper so every sidebar mode behaves
    // identically.
    @ViewBuilder
    private func projectRow(_ p: CommandemProject) -> some View {
        if selectMode {
            let on = bulkSelected.contains(p.name)
            // Equatable wrapper + .equatable() so a checkbox tap re-renders
            // only the toggled row, not every sidebar row. Without it, the
            // bulkSelected @State mutation re-evaluated ALL rows per tap --
            // ProjectRow's own Equatable was never consulted because the
            // Button label closure sat between it and the List (audit
            // finding; the non-select branch below already does this).
            SelectableProjectRow(
                name: p.name, detail: rowDetail(p), dotColor: statusColor(p),
                statusText: statusText(p),
                statusBadgeVisible: statusBadgeVisible(p), statusBadgeState: statusBadgeState(p),
                group: model.effectiveGroup(p),
                terminalLive: TerminalRegistry.shared.isLive(p.name),
                avatar: ProjectAvatar(p),
                on: on,
                onToggle: {
                    if on { bulkSelected.remove(p.name) } else { bulkSelected.insert(p.name) }
                })
                .equatable()
        } else {
            ProjectRow(
                name: p.name, detail: rowDetail(p), dotColor: statusColor(p),
                statusText: statusText(p),
                statusBadgeVisible: statusBadgeVisible(p), statusBadgeState: statusBadgeState(p),
                group: model.effectiveGroup(p),
                terminalLive: TerminalRegistry.shared.isLive(p.name),
                boardUnread: p.boardUnread ?? 0,
                multiSelected: bulkSelected.count >= 2 && bulkSelected.contains(p.name),
                // "N workbenches" chip: a static count only, never shown for
                // a project that doesn't have any (cachedWorkbenchCounts
                // omits zero-count parents, see recomputeGroups).
                workbenchCount: cachedWorkbenchCounts[p.name] ?? 0,
                workbenchesExpanded: expandedWorkbenchParents.contains(p.name),
                avatar: ProjectAvatar(p),
                onOpen: {
                    CommandemDispatch.open(commandemPath: model.commandemPath, project: p.name)
                    model.flash("Opening \(p.name)")
                },
                onAck: {
                    CommandemDispatch.ack(commandemPath: model.commandemPath, project: p.name)
                    model.flash("Dismissed \(p.name)")
                },
                onSnooze: {
                    CommandemDispatch.snooze(commandemPath: model.commandemPath, project: p.name, duration: SnoozePrefs.defaultDuration)
                    model.flash("Snoozed \(p.name) 24h")
                },
                onToggleWorkbenches: { toggleWorkbenchExpansion(p.name) },
                accessibilityExtra: SidebarHoverCardModel.accessibilityExtra(for: p),
                cardModel: { await sidebarHoverCardModel(for: p) })
                .equatable()
                .tag(p.name)
                // Keyed on the project name, not index: stable across sort
                // order and filter changes, and matches what a scripted demo
                // (demo-capstone/deliverables/demos/) already knows -- the
                // project name it registered. Commandem roadmap 695.
                .accessibilityIdentifier("commandcenter.sidebar.project.\(String(p.name.map { $0.isLetter || $0.isNumber ? $0 : "-" }))")
                .deferredContextMenu { rowMenuItems(p) }
                // Configurable click actions (Settings -> Layout). BOTH are
                // .simultaneousGesture so List-native selection, the hover
                // quick-action Buttons (deeper in the hierarchy, they win
                // their own clicks), and the right-click context menu are all
                // untouched -- the investigation's verdict on the macOS
                // List(selection:) double-click cliff. Single-click rides its
                // own tap gesture (NOT .onChange(of: selection)) so keyboard
                // cycling (Cmd+[ / ]) and palette selection never force a tab
                // switch; on a double-click the single fires on click one and
                // the double overrides on click two -- net effect the double
                // action, by construction.
                .simultaneousGesture(TapGesture(count: 1).onEnded {
                    // Single-click ALWAYS selects the project -- that's how you
                    // access it. The configured action ("open" = just select, or
                    // a tab jump) applies on top. Selecting here (not relying on
                    // List's native single-click) is required because the
                    // TapGesture can swallow the click before the List sees it,
                    // and the default "open" action is a no-op tab-wise -- so
                    // without this, single-click did nothing at all.
                    let kind = SidebarMultiSelect.click(flags: NSEvent.modifierFlags)
                    if kind != .plain {
                        sidebarModifiedClick(kind, on: p.name)
                        return
                    }
                    sidebarModifiedClick(.plain, on: p.name)
                    selectProjectFromUser(p.name)
                    applySidebarClick(sidebarSingleClick, to: p.name)
                })
                .simultaneousGesture(TapGesture(count: 2).onEnded {
                    // Defensive select: the row is selected even if the first
                    // click landed on a hover button. A modified click was
                    // already handled by the single-click gesture.
                    guard SidebarMultiSelect.click(flags: NSEvent.modifierFlags) == .plain else { return }
                    selectProjectFromUser(p.name)
                    applySidebarClick(sidebarDoubleClick, to: p.name)
                })
        }
    }

    // applySidebarClick routes a configured click action. The special
    // "sidebar-files" value opens the Files activity panel; everything else
    // defers to SidebarClickAction (a detail-tab jump / select-only).
    private func applySidebarClick(_ action: String, to project: String) {
        if action == "sidebar-files" {
            openSidebarActivity(.files)
        } else {
            // "open" is deliberately a no-op tab-wise: both single and double
            // gestures fire on a double-click, so the first click must not undo
            // the Files destination selected by the second.
            if action != "open" {
                SidebarClickAction.apply(action, to: project)
            }
        }
    }

    private enum BulkOpen { case claude, code, terminal }

    private func bulkDismiss() {
        let names = Array(bulkSelected)
        for n in names { CommandemDispatch.ack(commandemPath: model.commandemPath, project: n) }
        model.showUndo("Dismissed \(names.count)") {
            for n in names { CommandemDispatch.ackClear(commandemPath: model.commandemPath, project: n) }
            model.flash("Undid dismiss")
        }
    }

    private func bulkSnooze() {
        let names = Array(bulkSelected)
        for n in names {
            CommandemDispatch.snooze(commandemPath: model.commandemPath, project: n, duration: SnoozePrefs.defaultDuration)
        }
        model.showUndo("Snoozed \(names.count) 24h") {
            for n in names { CommandemDispatch.snoozeClear(commandemPath: model.commandemPath, project: n) }
            model.flash("Undid snooze")
        }
    }

    private func bulkOpen(_ target: BulkOpen) {
        for n in bulkSelected {
            switch target {
            case .claude: CommandemDispatch.open(commandemPath: model.commandemPath, project: n)
            case .code: CommandemDispatch.openCode(commandemPath: model.commandemPath, project: n)
            case .terminal: CommandemDispatch.openTerminal(commandemPath: model.commandemPath, project: n)
            }
        }
        model.flash("Opening \(bulkSelected.count)")
    }

    // One-action "edit two projects' files side by side": put the current
    // project's Files tab in the first pane and project p's Files tab in the
    // second, so you can edit a file from each -- skipping the pin-then-flip-
    // tabs dance. The file panes are editable (see FilePaneView / the Files tab).
    private func editFilesSideBySide(with p: CommandemProject) {
        model.cancelCreatedProjectOpen()
        let primary = selection ?? p.name
        if selection == nil { selection = p.name }
        chatRegistry.viewState(for: primary).tab = .files
        secondPaneFollowsSelection = false // a distinct project side-by-side: pinned
        secondaryContent = .project(p.name)
        chatRegistry.viewState(for: p.name, secondary: true).tab = .files
        model.flash("Files side-by-side: \(primary) · \(p.name)")
    }

    // Open the selected projects as ONE multi-root VS Code window (vs bulkOpen
    // .code, which opens a separate window per project) -- the "edit files
    // across N projects in one place" workflow, routed to the tool built for it.
    private func bulkOpenCodeTogether() {
        let dirs = bulkSelected.compactMap { name in
            model.projects.first(where: { $0.name == name })?.workingDir
        }.filter { !$0.isEmpty }
        guard !dirs.isEmpty else { return }
        openDirsInVSCode(dirs, onError: { model.flash($0) })
        model.flash("Opening \(dirs.count) in one VS Code window")
    }

    private func bulkAddToGroup(_ g: String) {
        let names = Array(bulkSelected)
        // Capture each project's prior group so the move is undoable.
        let prior: [(String, String?)] = names.map { name in
            (name, model.projects.first { $0.name == name }.flatMap { model.effectiveGroup($0) })
        }
        for n in names { model.setGroupOverride(n, to: g) } // instant
        CommandemDispatch.groupAddMany(commandemPath: model.commandemPath, group: g, projects: names)
        model.showUndo("Added \(names.count) to \(g)") {
            for (name, old) in prior {
                model.setGroupOverride(name, to: old)
                if let old = old, !old.isEmpty {
                    CommandemDispatch.groupAdd(commandemPath: model.commandemPath, group: old, project: name)
                } else {
                    CommandemDispatch.groupRemove(commandemPath: model.commandemPath, group: g, project: name)
                }
            }
            model.flash("Undid group change")
        }
    }

    // Prompt once, then the ordinary `commandem remove <project>` per project,
    // sequentially off the main thread, with one summary. A plain NSAlert (not
    // new @State) for the same body type-check reason as the cloud prompt.
    private func bulkRemove() {
        let names = SidebarMultiSelect.ordered(bulkSelected, in: sidebarOrder)
        guard !names.isEmpty, BulkRemovePrompt.confirm(names: names) else { return }
        let path = model.commandemPath
        bulkSelected.removeAll()
        Task {
            let summary = await BulkRemove.run(names: names) { name in
                let r = await CommandemExec.capture(commandemPath: path, ["remove", name])
                guard !r.ok else { return nil }
                return String((r.combined.split(separator: "\n").first.map(String.init) ?? "failed").prefix(60))
            }
            model.flash(summary.message)
            if !summary.removed.isEmpty { model.refreshProjectsFromStatus() }
        }
    }

    private func performBulkMenu(_ act: SidebarRowMenu.BulkAct) {
        switch act {
        case .dismiss: bulkDismiss()
        case .snooze: bulkSnooze()
        case .openAgent: bulkOpen(.claude)
        case .openCode: bulkOpen(.code)
        case .openCodeTogether: bulkOpenCodeTogether()
        case .openTerminal: bulkOpen(.terminal)
        case .group(let g): bulkAddToGroup(g)
        case .newGroup:
            createGroupPreselect = bulkSelected
            showCreateGroup = true
        case .queueTask: showBulkTask = true
        case .clear: bulkSelected.removeAll()
        case .remove: bulkRemove()
        }
    }

    private func bulkQueue() {
        let task = bulkTaskText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !task.isEmpty else { return }
        for n in bulkSelected {
            CommandemDispatch.enqueue(commandemPath: model.commandemPath, project: n, task: task,
                                      privacyMode: .standard)
        }
        model.flash("Queued task on \(bulkSelected.count)")
        bulkTaskText = ""
    }

    // bulkBar is the action strip shown under the sidebar in Select mode.
    @ViewBuilder private var bulkBar: some View {
        VStack(spacing: 6) {
            HStack {
                Text("\(bulkSelected.count) selected")
                    .font(.caption).foregroundStyle(.secondary)
                Spacer()
                Button("All") { bulkSelected = Set(visible(model.projects).map { $0.name }) }
                    .font(.caption)
                Button("Clear") { bulkSelected.removeAll() }
                    .font(.caption).disabled(bulkSelected.isEmpty)
            }
            HStack(spacing: 6) {
                Button { bulkDismiss() } label: { Label("Dismiss", systemImage: "checkmark.circle") }
                Button { bulkSnooze() } label: { Label("Snooze", systemImage: "moon.zzz") }
                Menu {
                    Button("In \(Array(Set(bulkSelected.map { ChatAgentPrefs.label(ChatAgentPrefs.agent(for: $0)) })).sorted().joined(separator: ", "))") { bulkOpen(.claude) }
                    Button("In VS Code") { bulkOpen(.code) }
                    Button("In VS Code (one window)") { bulkOpenCodeTogether() }
                    Button("In Terminal") { bulkOpen(.terminal) }
                } label: { Label("Open", systemImage: "arrow.up.forward.app") }
                Menu {
                    if availableGroups.isEmpty { Text("No groups yet") }
                    ForEach(availableGroups, id: \.self) { g in
                        Button(g) { bulkAddToGroup(g) }
                    }
                    Divider()
                    Button("New group…") {
                        createGroupPreselect = bulkSelected
                        showCreateGroup = true
                    }
                } label: { Label("Group", systemImage: "folder") }
                Button { showBulkTask = true } label: { Label("Queue task", systemImage: "plus.circle") }
                Button(role: .destructive) { bulkRemove() } label: { Label("Remove", systemImage: "trash") }
            }
            .disabled(bulkSelected.isEmpty)
            .labelStyle(.titleAndIcon)
            .controlSize(.small)
        }
        .padding(Space.sm)
        .themedSurface(.surface, fallback: .bar)
    }

    // rowDetail keeps the sidebar scannable: the colored dot already
    // says attention/active/quiet, so restating "checks passing" on
    // every quiet row is noise. Quiet rows show only a git note if
    // there is one; attention/active rows show the full summary
    // (which is genuinely informative there).
    private func rowDetail(_ p: CommandemProject) -> String {
        // The row's status line is USER-CHOSEN (Sidebar options -> Row status).
        // sidebarRowDetail is the single source of truth shared with the
        // snapshot harness (attention -> actionable reason; else the chosen
        // field: last action + recency / recency / git / branch).
        // O(1) set lookups (precomputed in CommandemModel.projects.didSet), the
        // same pattern statusColor/statusText use. attentionProjects/
        // activeProjects are COMPUTED FILTERS -- calling them per row re-filters
        // and re-allocates the whole project array twice for every row, i.e.
        // O(N^2) plus 2N array allocations per sidebar render. That is exactly
        // the regression attentionNames/activeNames were introduced to kill, and
        // this row path had quietly reintroduced it.
        sidebarRowDetail(
            p, statusMode: sidebarStatusRaw,
            attention: model.attentionNames.contains(p.name),
            active: model.activeNames.contains(p.name))
    }

    // Distinct smart-group names present this tick, alphabetical. Cheap:
    // one pass over the (already-fetched) projects per body eval.
    private var smartGroupNames: [String] {
        var seen = Set<String>()
        for p in model.projects {
            for g in p.smartGroups ?? [] { seen.insert(g) }
        }
        return seen.sorted()
    }

    // -- Project Saved Views (not the project-set Workspace switcher) -------
    private var workspaceCommands: [PaletteCommand] {
        savedViews.document.views.sorted { $0.name < $1.name }.map { view in
            PaletteCommand(title: "Saved View: \(view.primary.project) / \(view.name)") {
                applySavedView(view)
            }
        }
    }

    private func saveWorkspace(named name: String) {
        do {
            let view = try captureSavedView(named: name)
            try savedViews.save(view)
            model.flash("Saved View \(view.name) saved")
        } catch { model.flash(error.localizedDescription) }
    }

    private func captureSavedView(named name: String) throws -> ProjectSavedView {
        guard let project = selection else { throw SavedViewError.invalid("Select a project before saving a view.") }
        // Capture the actually visible companion, not just the explicit pin.
        let content = simpleLayout ? nil : secondaryContent ?? roadmapCompanionProject.map(PaneContent.project)
        var view = ProjectSavedView(name: name,
            primary: .init(state: chatRegistry.viewState(for: project)),
            vertical: paneSplitVertical,
            fraction: min(1 - PaneSplitGeometry.defaultMinFraction, max(PaneSplitGeometry.defaultMinFraction, paneSplit)),
            followsSelection: secondPaneFollowsSelection)
        switch content {
        case .project(let project):
            view.secondary = .init(state: chatRegistry.viewState(for: project, secondary: true))
            if secondaryContent == nil { view.secondary?.tab = ProjectDetailView.Tab.overview.rawValue }
        case .file:
            view.secondaryFile = content?.encoded
        case .image:
            throw SavedViewError.invalid("Image previews are temporary. Close the image pane before saving a view.")
        case nil: break
        }
        return view
    }

    private func setSavedViewDefault(_ view: ProjectSavedView?, for project: String) {
        do {
            try savedViews.setDefault(view, for: project)
            if let view {
                ProjectDefaultViewPrefs.set(nil, for: project)
                model.flash("\(project) opens with Saved View \(view.name)")
                if selection == project { applySavedView(view) }
            } else { model.flash("\(project) uses its ordinary default view") }
        } catch { model.flash(error.localizedDescription) }
    }

    private func considerProjectSavedViewDefault() {
        guard let project = selection else { defaultConsideredProject = nil; return }
        guard model.projects.contains(where: { $0.name == project }),
              defaultConsideredProject != project else { return }
        defaultConsideredProject = project
        if let view = savedViews.defaultView(for: project) { applySavedView(view, automatic: true) }
    }

    private func applySavedView(_ view: ProjectSavedView, automatic: Bool = false) {
        if !automatic { model.cancelCreatedProjectOpen() }
        let request = UUID()
        savedViewApplyRequest = request
        // A manual palette recall must not be overwritten by the destination's
        // different default when its selection onChange subsequently fires.
        let startingSelection = selection
        Task { @MainActor in
            let providers = view.configuredAgents
            var accounts: [String: Set<String>] = [:]
            for provider in providers where AgentAccountPrefs.supports(provider) {
                if LiveSnapshot.savedViewsOnly {
                    accounts[provider] = ["default"] // fixture-only, no real account catalog
                } else {
                    guard await AgentAccountProfiles.refreshVerified(provider, commandemPath: model.commandemPath) else {
                        if savedViewApplyRequest == request, selection == startingSelection {
                            model.flash("Saved View not applied: couldn't verify \(provider) accounts. No configuration was changed.")
                        }
                        return
                    }
                    accounts[provider] = Set(AgentAccountProfiles.accounts(for: provider).map(\.name))
                }
            }
            guard savedViewApplyRequest == request, selection == startingSelection else { return }
            if automatic, savedViews.defaultView(for: view.primary.project)?.id != view.id { return }
            do {
                let projects = Set(model.projects.map(\.name))
                let affectedProjects = Set([view.primary.project, view.secondary?.project,
                                           selection, resolvedSecondProject?.name].compactMap { $0 })
                let busyPanes = Set(affectedProjects.flatMap { project in
                    chatRegistry.runningChats(for: project)
                        .filter { $0.busy || $0.pendingConfirm != nil || $0.pendingPlan != nil || $0.flaggedTurn != nil }
                        .map(\.registryPreferenceKey)
                })
                // Includes currently displayed panes that are about to close.
                if !busyPanes.isEmpty {
                    throw SavedViewError.invalid("An affected chat has an active turn. Open the Saved View after it finishes.")
                }
                try view.validate(projects: projects, agents: Set(ChatAgentPrefs.all),
                                  accounts: accounts, busyPanes: busyPanes)
                secondaryPreview.discard()
                defaultConsideredProject = view.primary.project
                @MainActor func restore(_ pane: SavedProjectPane, secondary: Bool) {
                    let state = chatRegistry.viewState(for: pane.project, secondary: secondary)
                    pane.chat?.apply(to: state)
                    // A saved view's tab string is validated on load, but never
                    // force-unwrap a persisted raw value: unknown means Chat.
                    state.tab = ProjectDetailView.Tab(rawValue: pane.tab) ?? .chat
                    pane.restoreTabs(paneKey: state.prefKey, automatic: automatic)
                }
                restore(view.primary, secondary: false)
                if let pane = view.secondary { restore(pane, secondary: true) }
                selection = view.primary.project
                secondaryContent = view.secondary.map { .project($0.project) }
                    ?? view.secondaryFile.flatMap(PaneContent.init(encoded:))
                secondPaneFollowsSelection = view.followsSelection
                paneSplitVertical = view.vertical
                paneSplit = view.fraction
                roadmapCompanionHidden = true // explicit single means single
                if secondaryContent != nil { simpleLayoutPref = false }
                didDefaultPanes = true
                updateDisplayedChats()
                model.flash("Opened Saved View \(view.name)\(automatic ? " (project default)" : "")")
            } catch { model.flash("Saved View not applied: \(error.localizedDescription)") }
        }
    }

    /// Drives the notification-restore arm/fire/cancel cycle armed by
    /// navigateFromNotification. Runs on every snapshot tick while a restore
    /// target is set (cheap: one array lookup, no-ops the instant the target
    /// clears). See CommandemModel.notificationRestoreAction for the pure
    /// decision this only executes.
    private func checkNotificationRestore() {
        guard let target = model.preNotificationRestoreTarget else { return }
        let needsApproval = model.projects.first { $0.name == target }
            .map { AgentPhase.matches($0.agent?.phase, AgentPhase.needsApproval) } ?? false
        switch CommandemModel.notificationRestoreAction(
            armed: model.preNotificationArmed,
            needsApproval: needsApproval,
            selectionMatchesTarget: selection == target
        ) {
        case .none:
            break
        case .arm:
            model.preNotificationArmed = true
        case .cancel:
            // The user navigated elsewhere on their own before the plan
            // resolved; say nothing, just stop watching.
            model.cancelNotificationRestore()
        case .restore:
            let back = model.preNotificationSelection
            model.cancelNotificationRestore()
            selection = back
            model.flash(back.map { "Back to \($0)" } ?? "Back to where you were")
        }
    }

    /// navigateToProject selects a project by exact name, else unique
    /// case-insensitive substring. Returns false when no match exists yet
    /// (the caller keeps the request pending -- see the dock-drop race).
    // Clear a satisfied pendingNavigation and, when the request came from a
    // NON-click path (a reason was attached), flash why the app just changed
    // project -- a selection move with no named cause reads as the window
    // teleporting on its own (2026-08-09 field report).
    private func consumePendingNavigation(_ nav: String) {
        model.pendingNavigation = nil
        if let reason = model.pendingNavigationReason {
            model.pendingNavigationReason = nil
            model.flash("Opened \(nav) (\(reason))")
        }
    }

    private func navigateToProject(_ nav: String) -> Bool {
        if model.projects.contains(where: { $0.name == nav }) {
            // Navigating to the ALREADY selected project fires no selection
            // change, so the pane must be left explicitly.
            if workPane != nil { workPaneHost.requestClose() }
            selection = nav
            return true
        }
        if let match = model.projects.first(where: {
            $0.name.localizedCaseInsensitiveContains(nav)
        }) {
            if workPane != nil { workPaneHost.requestClose() }
            selection = match.name
            return true
        }
        return false
    }

    // rowMenuItems is the per-project right-click menu - the same verbs the
    // detail tabs expose, one click away. Pure dispatch + local view
    // state, no logic in Swift. Built ONLY when a row's menu opens
    // (SidebarRowMenu / RowContextMenuHost): a SwiftUI `.contextMenu` builder
    // ran per row per sidebar update (incident 2026-11-25, fix 6).
    //
    // Hidden workbenches stay one right-click away. The lane fetch is kicked
    // off at open (gated on the Go-authoritative count so a project with
    // none never fires it) and mutates the cache from inside a Task.
    private func rowMenuItems(_ p: CommandemProject) -> [DeferredMenu.Item] {
        if case .selection(let n) = SidebarMultiSelect.menuScope(row: p.name, selection: bulkSelected) {
            return SidebarRowMenu.buildBulk(count: n, groups: availableGroups,
                                            perform: { performBulkMenu($0) })
        }
        var lanes: [(title: String, select: String)]?
        if (cachedWorkbenchCounts[p.name] ?? 0) > 0 {
            Task { @MainActor in
                workbenchLaneCache.fetchIfNeeded(project: p.name, commandemPath: model.commandemPath)
            }
            lanes = (workbenchLaneCache.lanes[p.name] ?? []).map { k in
                (k.projectName(base: p.name) + (k.dirty ? " (uncommitted)" : ""), k.projectName(base: p.name))
            }
        }
        let input = SidebarRowMenu.Input(
            name: p.name,
            lanes: lanes,
            agentLabel: ChatAgentPrefs.label(ChatAgentPrefs.agent(for: p.name)),
            pathemInstalled: PathemAvailability.isInstalled,
            secondPaneShowsThisProject: secondaryContent == .project(p.name),
            handoffNames: cachedHandoffNames,
            isSelected: selection == p.name,
            savedViews: savedViews.views(for: p.name),
            defaultSavedView: savedViews.defaultView(for: p.name),
            defaultTab: ProjectDefaultViewPrefs.tab(for: p.name),
            groups: availableGroups,
            currentGroup: model.effectiveGroup(p),
            workspaces: WorkspaceDirectory.shared.items,
            isPinned: pinned.contains(p.name),
            isHidden: hidden.contains(p.name),
            perform: { act in performRowMenu(act, p) })
        return SidebarRowMenu.build(input)
    }

    private func performRowMenu(_ act: SidebarRowMenu.Act, _ p: CommandemProject) {
        switch act {
        case .selectLane(let name): selectProjectFromUser(name)
        case .dispatchCloud:
            // Cloud session: dispatches off-screen (CloudDispatch.swift), no
            // external Terminal.app window. A plain NSAlert prompt rather
            // than new @State on this view (CommandemWindow.body type-check ceiling).
            guard let task = CloudDispatchPrompt.ask(projectName: p.name) else { return }
            NotificationManager.shared.post(kind: .run, title: "Dispatching cloud session",
                body: "\(p.name): \(task.prefix(80))\(task.count > 80 ? "…" : "")",
                project: p.name)
            CloudDispatcher.dispatch(project: p.name, workingDir: p.workingDir, task: task,
                                     commandemPath: model.commandemPath) { outcome in
                CloudDispatchPrompt.notify(outcome)
            }
        case .closeSecondPane: hideSecondPane()
        case .openSecondPane:
            secondPaneFollowsSelection = false // explicit pin, do not follow
            secondaryContent = .project(p.name)
        case .openAgent: CommandemDispatch.open(commandemPath: model.commandemPath, project: p.name)
        case .openCode: CommandemDispatch.openCode(commandemPath: model.commandemPath, project: p.name)
        case .openTerminal: CommandemDispatch.openTerminal(commandemPath: model.commandemPath, project: p.name)
        case .openPathem: CommandemDispatch.openPathem(commandemPath: model.commandemPath, project: p.name)
        case .editFilesSideBySide: editFilesSideBySide(with: p)
        case .handoff(let target):
            handoffFrom = p.name; handoffTo = target; handoffTask = ""; showHandoff = true
        case .dismiss:
            CommandemDispatch.ack(commandemPath: model.commandemPath, project: p.name)
            model.flash("Dismissed \(p.name)")
        case .snooze(let d):
            CommandemDispatch.snooze(commandemPath: model.commandemPath,
                                     project: p.name, duration: d == "3d" ? "72h" : d)
            model.flash("Snoozed \(p.name) \(d)")
        case .saveCurrentView: workspaceName = ""; workspaceNamePrompt = true
        case .manageSavedViews: showSavedViews = true
        case .openSavedView(let v): applySavedView(v)
        case .setSavedDefault(let v): setSavedViewDefault(v, for: p.name)
        case .deleteSavedView(let v):
            do { try savedViews.delete(v.id) }
            catch { model.flash(error.localizedDescription) }
        case .defaultLastUsed:
            do { try savedViews.setDefault(nil, for: p.name) }
            catch { model.flash(error.localizedDescription); return }
            ProjectDefaultViewPrefs.set(nil, for: p.name)
            model.flash("\(p.name) reopens on its last-used view")
        case .defaultTab(let t):
            do { try savedViews.setDefault(nil, for: p.name) }
            catch { model.flash(error.localizedDescription); return }
            ProjectDefaultViewPrefs.set(t, for: p.name)
            // Apply live too -- setting a default then switching to the
            // project and NOT seeing it would read as broken.
            chatRegistry.viewState(for: p.name).tab = t
            model.flash("\(p.name) opens on \(t.displayName)")
        case .group(let g):
            if model.effectiveGroup(p) == g {
                model.flash("\(p.name) already in \(g)")
            } else {
                model.setGroupOverride(p.name, to: g) // instant regroup
                CommandemDispatch.groupAdd(commandemPath: model.commandemPath, group: g, project: p.name)
                model.flash("Added \(p.name) to \(g)")
            }
        case .newGroup:
            newGroupName = ""
            newGroupProject = p.name
        case .manageGroups: showManageGroups = true
        case .removeFromGroup(let g):
            model.setGroupOverride(p.name, to: nil) // instant -> Ungrouped
            CommandemDispatch.groupRemove(commandemPath: model.commandemPath, group: g, project: p.name)
            model.flash("Removed \(p.name) from \(g)")
        case .toggleWorkspace(let w, let member):
            ProjectWorkspacesMenu.toggle(model: model, project: p.name, workspace: w, isMember: member)
        case .tags:
            tagEditText = (p.tags ?? []).joined(separator: ", ")
            tagEditProject = p.name
        case .togglePin:
            let isPinned = pinned.contains(p.name)
            setPinned(p.name, !isPinned)
            model.flash(isPinned ? "Unpinned \(p.name)" : "Pinned \(p.name)")
        case .toggleHide:
            let isHidden = hidden.contains(p.name)
            setHidden(p.name, !isHidden)
            model.flash(isHidden ? "Unhid \(p.name)" : "Hid \(p.name)")
        case .rename:
            renameText = p.name
            renameTarget = p.name
        case .changeIcon:
            iconText = p.iconEmoji ?? ""
            iconTarget = p.name
        case .properties: propertiesTarget = p.name
        case .remove: removeTarget = p.name
        }
    }
}

// Caps a count badge's DISPLAY text so a large raw count (447 unread board
// messages observed live on Commandem's own sidebar, demo-readiness audit
// 2026-10-29, FINDINGS.md #3) never renders as the literal number in a
// small accent badge, where it reads as an urgent alert count rather than
// routine coordination chatter. Display-only: callers still gate the
// badge's visibility and build accessibility labels/tooltips off the
// UNCAPPED count (e.g. "447 unread board messages"), so nothing here
// changes what VoiceOver or a hover card reports -- only the glyph.
// CompactProjectRow's badge already capped at "9+"; ProjectRow's sibling
// badge had drifted to rendering the raw Int. Both now call this one
// formatter instead of each carrying its own ternary.
func cappedBadgeCount(_ n: Int, max: Int = 9) -> String {
    n > max ? "\(max)+" : "\(n)"
}

// ProjectRow is one sidebar row - extracted so it has a single
// definition and the snapshot harness can render the sidebar
// accurately (the live NavigationSplitView sidebar renders white in
// off-screen capture). Pure: caller supplies the computed dot color
// and detail string.
//
// CompactProjectRow is the icons-only density of that same information. The
// avatar remains the target; status, live-terminal, and unread state stay
// visible as small badges, while the complete project/state description is
// available to VoiceOver and on hover.
struct CompactProjectRow: View, Equatable {
    let name: String
    let detail: String
    let dotColor: Color
    let statusText: String
    var statusBadgeVisible: Bool? = nil
    var statusBadgeState: IconStatusBadgeState? = nil
    let terminalLive: Bool
    let boardUnread: Int
    let avatar: ProjectAvatar
    // Cheap, eager a11y text (tags/group/approvals/running/last-activity --
    // no ChatRegistry read). Included in == since it's real row content;
    // see SidebarHoverCardModel.accessibilityExtra's doc comment.
    var accessibilityExtra: String = ""
    // Builds the (pure, Equatable) hover-card data on demand -- NOT invoked
    // on every render, only once the dwell delay actually elapses (see
    // SidebarCardHoverIntent). Excluded from == like onOpen/onAck/
    // onToggleWorkbenches elsewhere in this file: a fresh capturing closure
    // every render must never defeat the row-skip optimization.
    // docs/design-sidebar-hover-card.md.
    var cardModel: (() async -> SidebarHoverCardModel)? = nil
    @State private var cardAnchor = SidebarHoverAnchorBox()
    @State private var hovering = false

    static func == (a: Self, b: Self) -> Bool {
        a.name == b.name && a.detail == b.detail && a.dotColor == b.dotColor
            && a.statusText == b.statusText && a.statusBadgeVisible == b.statusBadgeVisible && a.statusBadgeState == b.statusBadgeState && a.terminalLive == b.terminalLive
            && a.boardUnread == b.boardUnread && a.avatar == b.avatar
            && a.accessibilityExtra == b.accessibilityExtra
    }

    private var accessibilityDescription: String {
        var parts = [name, statusText]
        if !detail.isEmpty { parts.append(detail) }
        if terminalLive { parts.append("live terminal") }
        if boardUnread > 0 {
            parts.append("\(boardUnread) unread board message\(boardUnread == 1 ? "" : "s")")
        }
        if !accessibilityExtra.isEmpty { parts.append(accessibilityExtra) }
        return parts.joined(separator: ", ")
    }

#if DEBUG
    /// Passive access to the exact existing row metadata when an offscreen
    /// SwiftUI host does not publish a native accessibility tree.
    var accessibilityDescriptionForTesting: String { accessibilityDescription }
#endif

    var body: some View {
        ZStack(alignment: .bottomTrailing) {
            avatar
            if statusBadgeVisible ?? (statusText != "idle") {
                IconStatusBadge(colour: dotColor,
                    ground: Surface.sidebar.color ?? Color(nsColor: .windowBackgroundColor), iconSide: avatar.size,
                    state: statusBadgeState ?? .projectLabel(statusText))
            }
        }
        .overlay(alignment: .topTrailing) {
            if boardUnread > 0 {
                ProjectUnreadBadge(count: boardUnread, density: .compact)
                    .offset(x: 7, y: -5)
            }
        }
        .overlay(alignment: .bottomLeading) {
            if terminalLive {
                Image(systemName: "terminal.fill")
                    .font(.system(size: 7, weight: .bold))
                    .foregroundStyle(.secondary)
                    .offset(x: -3, y: 4)
            }
        }
        .frame(maxWidth: .infinity, minHeight: 30)
        .contentShape(Rectangle())
        .sidebarProjectTooltip(showsCard: cardModel != nil, legacyText: accessibilityDescription)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(accessibilityDescription)
        // Hover-card wiring (docs/design-sidebar-hover-card.md). This is
        // the PRIMARY identification surface the card targets: the rail
        // shows only an avatar, so the card is how a condensed row is
        // identified without a click. Mirrors ProjectRow's own
        // `.onHover` + `.task(id: hovering)` debounce idiom (local @State,
        // never shared across rows), with the card's OWN slower delay --
        // SidebarCardHoverIntent.delay (0.6s), not HoverIntent.delay (0.4s,
        // the quick-action icons' unrelated timer on the full row).
        .onHover { h in hovering = h }
        .background(SidebarHoverAnchor(box: cardAnchor).allowsHitTesting(false))
        .task(id: SidebarCardRequestIdentity(project: name, hovering: hovering)) {
            if hovering {
                guard let cardModel else { return } // reused rows without project data have no card
                try? await Task.sleep(nanoseconds: UInt64(SidebarCardHoverIntent.delay * 1_000_000_000))
                guard !Task.isCancelled, let receipt = cardAnchor.receipt() else { return }
                let model = await cardModel()
                guard !Task.isCancelled, hovering, cardAnchor.isCurrent(receipt) else { return }
                let point = NSEvent.mouseLocation
                SidebarHoverCardController.shared.show(
                    key: name, owner: cardAnchor.ownerID, model: model, variant: .rich, near: point)
            } else {
                SidebarHoverCardController.shared.scheduleHide(for: name, owner: cardAnchor.ownerID)
            }
        }
        .onDisappear {
            SidebarHoverCardController.shared.hideNow(for: name, owner: cardAnchor.ownerID)
        }
    }
}

// Bulk-select sidebar row: ProjectRow plus the selection checkbox, as an
// EQUATABLE child struct per the render doctrine -- == over value data with
// the closure excluded, `on` folded in so the tapped row itself updates.
// Applied with .equatable() at the call site; see the audit note there.
struct SelectableProjectRow: View, Equatable {
    let name: String
    let detail: String
    let dotColor: Color
    let statusText: String?
    var statusBadgeVisible: Bool? = nil
    var statusBadgeState: IconStatusBadgeState? = nil
    let group: String?
    let terminalLive: Bool
    let avatar: ProjectAvatar?
    let on: Bool
    var onToggle: () -> Void = {}

    static func == (a: Self, b: Self) -> Bool {
        a.name == b.name && a.detail == b.detail && a.dotColor == b.dotColor
            && a.statusText == b.statusText && a.statusBadgeVisible == b.statusBadgeVisible && a.statusBadgeState == b.statusBadgeState && a.group == b.group
            && a.terminalLive == b.terminalLive && a.avatar == b.avatar
            && a.on == b.on
    }

    var body: some View {
        Button(action: onToggle) {
            HStack(spacing: Space.sm) {
                Image(systemName: on ? "checkmark.circle.fill" : "circle")
                    .foregroundStyle(on ? Color.accentColor : .secondary)
                ProjectRow(name: name, detail: detail, dotColor: dotColor,
                           statusText: statusText, statusBadgeVisible: statusBadgeVisible, statusBadgeState: statusBadgeState, group: group,
                           terminalLive: terminalLive, avatar: avatar)
                Spacer(minLength: 0)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

// SidebarIdleCap is the pure capping decision for the sidebar's "Idle"
// section (CommandemWindow.section), split out of the View body so it is
// unit-testable (SidebarIdleCapTests) without hosting a window. Only the
// Idle bucket caps: Pinned/Attention/Active/smart groups stay naturally
// small and a truncation there would hide exactly what the sidebar exists
// to surface.
enum SidebarIdleCap {
    static let cap = 20

    /// How many of `rowCount` rows a section titled `title` should show
    /// right now. Anything other than "Idle" (or Idle with `showAll` set,
    /// or an Idle section at/under the cap) is a no-op: the full count.
    static func visibleCount(title: String, rowCount: Int, showAll: Bool) -> Int {
        guard title == "Idle", !showAll, rowCount > cap else { return rowCount }
        return cap
    }
}

// SidebarRowTextColor is the pure color decision behind ProjectRow's
// nameColor/detailColor (split out so it's unit-testable without hosting a
// view to inject @Environment(\.colorScheme) -- SidebarRowTextColorTests).
//
// See ProjectRow.nameColor's doc comment for the full reproduction: a
// selected sidebar row's name/detail text went illegible (the "blank
// Exampleapp row") specifically when AppKit renders the row's native List
// selection as "unemphasized" (the table view isn't the key responder --
// e.g. the Notifications/Settings overlay has focus instead). `.primary`/
// `.secondary` are dynamic NSColor.labelColor/secondaryLabelColor values
// with their OWN emphasized/unemphasized variants for exactly this AppKit
// row-vibrancy swap; a FIXED literal color has no such variant, so it
// can't collapse toward the row's own near-black unemphasized fill.
enum SidebarRowTextColor {
    /// `themeForegroundHex` is `ThemeStore.current?.foreground` (an
    /// imported VS Code theme's own foreground hex) when a theme is
    /// active; nil otherwise, in which case a colorScheme-derived literal
    /// approximates the system's label color -- fixed, not swappable.
    static func name(colorScheme: ColorScheme, themeForegroundHex: String?) -> Color {
        if let themeForegroundHex { return Color(hex: themeForegroundHex) }
        return colorScheme == .dark ? Color(white: 0.93) : Color(white: 0.09)
    }

    /// Same reasoning as `name`, dimmed to read as secondary -- an active
    /// theme's foreground loses opacity (the same relationship .secondary
    /// has to .primary) rather than needing a second theme field.
    static func detail(colorScheme: ColorScheme, themeForegroundHex: String?) -> Color {
        if let themeForegroundHex { return Color(hex: themeForegroundHex).opacity(0.62) }
        return colorScheme == .dark ? Color(white: 0.68) : Color(white: 0.42)
    }
}

// HoverIntent is the pure "did the pointer mean to hover" decision behind
// ProjectRow's quick-action reveal delay, extracted so the threshold is
// unit-testable without a live Task/Timer or a hosted view.
//
// Trigger (owner report, 2026-10-15, screenshot "Screenshot 2026-10-15 at
// 3.26.03 AM.png"): "the sidebar slider menu ... now it triggers
// immediately on mouseover and makes it nearly impossible to click the
// workbench button." The reveal fired on the very first mouseover frame,
// and because the quick-action icons used to be INSERTED into the row's
// HStack only while hovering (ProjectRow.body's old `if hovering &&
// hasActions { HStack {...} }`), every sibling to its left -- including
// the "N workbenches" chip -- reflowed left the instant the pointer
// entered the row, so the chip moved out from under the pointer before a
// click could land. The delay here fixes the "fires too eagerly" half (a
// pointer merely passing over the row toward the chip no longer reveals
// the icons at all); the reflow itself is fixed separately by
// `ProjectRow.actionsOverlay`, a trailing `.overlay()` the icons float in
// rather than a layout sibling -- an overlay never contributes to its
// base view's measured size, so showing/hiding it can't move anything.
// Hiding has NO delay -- the pointer leaving the row must still feel
// instant, so only the SHOW direction is debounced.
enum HoverIntent {
    static let delay: TimeInterval = 0.4

    /// Given the pointer has been continuously hovering for `elapsed`
    /// seconds, should the quick actions become visible?
    static func isPastDelay(elapsed: TimeInterval) -> Bool {
        elapsed >= delay
    }
}

struct ProjectRow: View, Equatable {
    // Equatable over VALUE data (closures excluded, like the chat/agent rows):
    // the sidebar rebuilds its ForEach on every selection change, so without
    // this every project row re-rendered on each switch (a profiled ~33% CPU
    // spike). List(selection:) still draws the selection highlight itself, so a
    // row's own body never needs to react to selection -- only to its data.
    static func == (a: ProjectRow, b: ProjectRow) -> Bool {
        a.name == b.name && a.detail == b.detail && a.dotColor == b.dotColor
            && a.statusText == b.statusText && a.statusBadgeVisible == b.statusBadgeVisible && a.statusBadgeState == b.statusBadgeState && a.group == b.group
            && a.terminalLive == b.terminalLive && a.avatar == b.avatar
            && a.boardUnread == b.boardUnread && a.workbenchCount == b.workbenchCount
            && a.workbenchesExpanded == b.workbenchesExpanded
            && a.accessibilityExtra == b.accessibilityExtra && a.multiSelected == b.multiSelected
    }

    let name: String
    let detail: String
    let dotColor: Color
    // Semantic status text for the a11y label. Defaulted so existing call
    // sites (and the snapshot harness) stay valid; the real sidebar passes the
    // bucket-derived text so it's correct under color-blind-safe.
    var statusText: String? = nil
    var statusBadgeVisible: Bool? = nil
    var statusBadgeState: IconStatusBadgeState? = nil
    // Group membership. Surfaced via the project card (or native help on
    // reused rows without a card) and the accessibility label, NOT a visible
    // chip on the row's top line anymore
    // (removed 2026-10-15, owner report: it crowded the board-unread badge
    // and the "N workbenches" chip out of a narrow sidebar). nil/"" =
    // ungrouped. Still drives SECTION grouping elsewhere (groupProjectsByGroup,
    // the sidebar's group filter) -- this field only controls the row's OWN
    // presentation.
    var group: String? = nil
    // True when a persistent terminal session is live for this project
    // (TerminalRegistry). Shows a small terminal glyph so a background shell
    // running in another project is visible at a glance -- the payoff of
    // terminal persistence. Default false keeps existing call sites + tests
    // valid.
    var terminalLive: Bool = false
    // Unread cross-project message-board notes for this project. > 0 draws a
    // small accent count badge next to the name. Default 0 keeps existing call
    // sites + tests valid.
    var boardUnread: Int = 0
    // Part of a Cmd/Shift-click multi-selection of 2+ (the List draws only
    // its single navigation highlight). Tinted here; in == so only rows whose
    // flag flips re-render.
    var multiSelected: Bool = false
    // Number of agent workbenches (`commandem workbench new`) registered
    // under this project, 0 when it has none. A STATIC count only, never
    // live state (ahead/behind/dirty) -- that distinction is the whole
    // reason this exists where a prior per-row STATE badge was rejected
    // (see SidebarTree's "PARENT BADGE, revisited" comment). Default 0
    // keeps existing call sites + tests valid and draws nothing.
    var workbenchCount: Int = 0
    // Whether THIS project's workbenches are currently expanded inline in
    // the sidebar (CommandemWindow.expandedWorkbenchParents) -- drives the
    // chip's chevron direction only; the actual show/hide of the child
    // rows happens at the section/visible() filter, not here.
    var workbenchesExpanded: Bool = false
    // Project avatar (custom image / emoji / monogram, resolved Go-side).
    // nil-default keeps existing call sites + tests valid; when set it
    // renders between the status dot and the name.
    var avatar: ProjectAvatar? = nil
    // Optional hover quick-actions. nil-default so call sites that don't
    // wire them (and tests) stay valid; when set, the icons reveal on
    // row hover so the common verbs are one click away (no right-click).
    var onOpen: (() -> Void)? = nil
    var onAck: (() -> Void)? = nil
    var onSnooze: (() -> Void)? = nil
    // Tapping the "N workbenches" chip toggles this ONE project's inline
    // expansion. Excluded from == like the other action closures (a fresh
    // capturing closure must never defeat row-skip).
    var onToggleWorkbenches: (() -> Void)? = nil
    // Cheap, eager a11y text (tags/group/approvals/running/last-activity --
    // no ChatRegistry read); included in == since it's real row content.
    // See SidebarHoverCardModel.accessibilityExtra's doc comment.
    var accessibilityExtra: String = ""
    // Builds the (pure, Equatable) hover-card data on demand, invoked only
    // once SidebarCardHoverIntent.delay elapses -- never in a body. Excluded
    // from == like the action closures above. docs/design-sidebar-hover-card.md.
    var cardModel: (() async -> SidebarHoverCardModel)? = nil
    @State private var cardAnchor = SidebarHoverAnchorBox()
    // `hovering` tracks the raw pointer-in-row signal; `showActions` is the
    // debounced (HoverIntent.delay) value that actually drives the quick
    // actions' visibility -- see HoverIntent's doc comment for the
    // 2026-10-15 trigger. Neither participates in layout: actionsOverlay
    // below is an `.overlay()`, which SwiftUI never lets contribute to its
    // base view's own measured size, so toggling either can NEVER reflow
    // the row (round 2 of the fix -- round 1 reserved trailing WIDTH for
    // the icons, which was layout-safe but made them invisible on exactly
    // the owner's crowded rows; an overlay needs no reservation at all).
    // Neither is `private`: both gain a memberwise-init parameter this
    // way, which ProjectRowHoverReflowTests uses to render the row already
    // in its "actions visible" state without simulating a real NSEvent
    // mouse hover. BOTH must be seeded together to stick: `.task(id:
    // hovering)` below runs once on first mount regardless of any seeded
    // `showActions`, and its `else` branch (taken when `hovering` is the
    // default `false`) would otherwise immediately reset a seeded
    // `showActions: true` back to `false` before a test ever observes it
    // (caught by `testWorkbenchChipFrameIsIdenticalWithOverlayShownOrHidden`
    // initially failing for exactly this reason -- the button could never
    // be found because `showActions` never stayed true long enough to host).
    @State var hovering = false
    @State var showActions = false
    @Environment(\.colorScheme) private var colorScheme

    // nameColor / detailColor: EXPLICIT, non-dynamic colors for the row's own
    // name/detail text, replacing a bare .primary/.secondary -- fixes the
    // "blank Exampleapp row" (a selected row's name/detail going illegible
    // under AppKit's unemphasized-selection style). Full reproduction +
    // root cause in SidebarRowTextColor's doc comment below.
    private var nameColor: Color {
        SidebarRowTextColor.name(colorScheme: colorScheme, themeForegroundHex: ThemeStore.current?.foreground)
    }
    private var detailColor: Color {
        SidebarRowTextColor.detail(colorScheme: colorScheme, themeForegroundHex: ThemeStore.current?.foreground)
    }

    private var statusLabel: String {
        // Prefer the semantic text the caller passed; fall back to the legacy
        // color check only for call sites that don't supply it.
        if let statusText { return statusText }
        if dotColor == .orange { return "needs attention" }
        if dotColor == .yellow { return "waiting for input" }
        if dotColor == .blue { return "active" }
        return "idle"
    }

    private var hasActions: Bool { onOpen != nil || onAck != nil || onSnooze != nil }

    // The group/tag chip used to render inline on the row's top line
    // alongside the board-unread badge and the "N workbenches" chip --
    // cramped per the same 2026-10-15 owner report that flagged the hover
    // reflow ("tags should also be moved somewhere else from the expanded
    // view because it's getting cramped"). The hover card and accessibility
    // label now provide the group without a second native tooltip. Reused
    // rows without a card retain this legacy native-help text. The
    // sidebar's own group filters key off `model.effectiveGroup` directly,
    // not this chip, so removing the chip doesn't touch filtering. Not
    // `private`: ProjectRowHoverReflowTests asserts its exact text.
    var rowTooltip: String {
        var lines: [String] = []
        if let group, !group.isEmpty { lines.append("Group: \(group)") }
        if !detail.isEmpty { lines.append(detail) }
        return lines.joined(separator: "\n")
    }

    var body: some View {
        let displayedAvatar = avatar ?? ProjectAvatar(monogram: String(name.prefix(1)).uppercased())
        HStack(spacing: Space.sm) {
            displayedAvatar
                .overlay(alignment: .bottomTrailing) {
                    if statusBadgeVisible ?? (statusLabel != "idle") {
                        IconStatusBadge(colour: dotColor,
                            ground: Surface.sidebar.color ?? Color(nsColor: .windowBackgroundColor), iconSide: displayedAvatar.size,
                            state: statusBadgeState ?? .projectLabel(statusLabel))
                    }
                }
            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: Space.xs) {
                    Text(name)
                        .foregroundStyle(nameColor)
                    if terminalLive {
                        Image(systemName: "terminal.fill")
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                            .sidebarProjectTooltip(showsCard: cardModel != nil, legacyText: "Live terminal session")
                            .accessibilityLabel("live terminal")
                    }
                    // Group/tag chip intentionally NOT rendered here anymore
                    // -- see rowTooltip's doc comment. It still reaches
                    // VoiceOver (accessibilityLabel below) and the project
                    // card, or legacy help on a reused row without a card.
                    if boardUnread > 0 {
                        ProjectUnreadBadge(count: boardUnread, density: .expanded)
                            .sidebarProjectTooltip(showsCard: cardModel != nil,
                                legacyText: "\(boardUnread) unread board message\(boardUnread == 1 ? "" : "s")")
                            .accessibilityLabel("\(boardUnread) unread board messages")
                    }
                    // "N workbenches": a discoverability chip for the
                    // right-click "Workbenches" menu (rowMenu) that gave no
                    // visual cue it existed. A plain Button (not a passive
                    // Text like the chips above) because it toggles this
                    // project's inline expansion -- never shown for a
                    // project with none.
                    if workbenchCount > 0, let onToggleWorkbenches {
                        Button(action: onToggleWorkbenches) {
                            HStack(spacing: 2) {
                                Text("\(workbenchCount)")
                                Image(systemName: workbenchesExpanded
                                      ? "chevron.up" : "chevron.down")
                                    .font(.system(size: 8, weight: .semibold))
                            }
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                            .padding(.horizontal, 5).padding(.vertical, 0.5)
                            .background(Color.secondary.opacity(0.15))
                            .clipShape(Capsule())
                        }
                        .buttonStyle(.plain)
                        .help((workbenchesExpanded ? "Hide " : "Show ")
                              + "\(workbenchCount) workbench\(workbenchCount == 1 ? "" : "es")")
                        .accessibilityLabel(
                            "\(workbenchCount) workbench\(workbenchCount == 1 ? "" : "es"), "
                            + (workbenchesExpanded ? "expanded" : "collapsed"))
                    }
                }
                if !detail.isEmpty {
                    Text(detail)
                        .font(.caption)
                        .foregroundStyle(detailColor)
                        .lineLimit(1)
                }
            }
            Spacer()
        }
        .contentShape(Rectangle())
        .background(SidebarMultiSelectTint(on: multiSelected))
        // Quick actions render as a TRAILING OVERLAY, never a flow sibling
        // (round 2 of the 2026-10-15 fix -- see actionsOverlay's doc
        // comment for why round 1's reserved-width approach was replaced).
        // An `.overlay()` is never consulted when SwiftUI measures the base
        // HStack's own size, so this line can never change the row's width
        // or push the leading content -- including the "N workbenches"
        // chip -- regardless of whether the overlay is shown or hidden.
        .overlay(alignment: .bottomTrailing) { actionsOverlay(visible: showActions) }
        .sidebarProjectTooltip(showsCard: cardModel != nil, legacyText: rowTooltip)
        .onHover { h in
            withAnimation(Motion.animation(.easeInOut(duration: 0.1))) { hovering = h }
        }
        // HoverIntent.delay debounce: a pointer merely passing over the row
        // must not reveal the quick actions (2026-10-15 owner report). SwiftUI
        // cancels the prior iteration whenever `hovering` changes, so leaving
        // the row immediately starts the `else` branch below with no await
        // ahead of it -- hiding is instant, only showing is delayed.
        .task(id: hovering) {
            if hovering {
                try? await Task.sleep(nanoseconds: UInt64(HoverIntent.delay * 1_000_000_000))
                if !Task.isCancelled { showActions = true }
            } else {
                showActions = false
            }
        }
        // A SECOND, independent debounce on the SAME `hovering` signal, for
        // the hover CARD rather than the quick-action icons -- its own,
        // slower timer (SidebarCardHoverIntent.delay, 0.6s vs. HoverIntent's
        // 0.4s). docs/design-sidebar-hover-card.md's "Full list vs.
        // condensed rail": the full row already shows name/status/reason, so
        // this uses the LIGHT card variant (tags/chat/approvals/activity
        // only, no redundant header).
        .background(SidebarHoverAnchor(box: cardAnchor).allowsHitTesting(false))
        .task(id: SidebarCardRequestIdentity(project: name, hovering: hovering)) {
            if hovering {
                guard let cardModel else { return } // reused rows without project data have no card
                try? await Task.sleep(nanoseconds: UInt64(SidebarCardHoverIntent.delay * 1_000_000_000))
                guard !Task.isCancelled, let receipt = cardAnchor.receipt() else { return }
                let model = await cardModel()
                guard !Task.isCancelled, hovering, cardAnchor.isCurrent(receipt) else { return }
                let point = NSEvent.mouseLocation
                SidebarHoverCardController.shared.show(
                    key: name, owner: cardAnchor.ownerID, model: model, variant: .light, near: point)
            } else {
                SidebarHoverCardController.shared.scheduleHide(for: name, owner: cardAnchor.ownerID)
            }
        }
        .onDisappear {
            SidebarHoverCardController.shared.hideNow(for: name, owner: cardAnchor.ownerID)
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(name), \(statusLabel)" + (group.map { $0.isEmpty ? "" : ", group \($0)" } ?? ""))
        .accessibilityHint([detail, accessibilityExtra].filter { !$0.isEmpty }.joined(separator: ", "))
    }

    // The quick-action icons (Open/Ack/Snooze), as a small floating capsule
    // -- NOT a reserved-width sibling. ROUND 2 of the 2026-10-15 fix: round
    // 1 (`actionsArea`, since removed) kept the icons permanently in the
    // HStack's layout flow at opacity 0/1, which genuinely never reflowed
    // the row, but the coordinator caught a real regression in that
    // approach -- on the owner's OWN crowded rows (Commandem: a 1,060
    // board-unread badge + a 51-count workbench chip; similarly Pathem,
    // Exampleapp) the reserved trailing width left no room for the icons to
    // ever actually be visible, so the feature silently stopped working
    // exactly where the owner needed it. An `.overlay()` sidesteps the
    // width budget entirely: SwiftUI's layout contract never lets overlay
    // content influence its base view's measured size (documented
    // behavior, not a workaround), so the icons can float ON TOP without
    // the base row ever needing to make room for them -- which is what
    // makes `visible` safe to gate with a plain `if`, unlike a flow
    // sibling. ProjectRowHoverReflowTests.
    // testWorkbenchChipFrameIsIdenticalWithOverlayShownOrHidden pins this
    // with a real AX-frame measurement of the "N workbenches" button, not
    // just trust in the SwiftUI contract.
    //
    // POSITIONING: `.bottomTrailing` on the whole row anchors the capsule
    // under the SECOND (detail) line, at the row's true trailing edge --
    // never the top line, where the workbench chip and board-unread badge
    // live. Gated on `!detail.isEmpty` on purpose: a row with no detail
    // text has only ONE line (the top line), so there is no safe second
    // line to anchor under -- showing the capsule there would put it right
    // back on top of the chip it must never cover. A detail-less row is
    // real (recencyText/lastActionLine can both return ""), so this isn't
    // theoretical; the trade-off is a rare row loses the hover-icons
    // shortcut and keeps the right-click menu (rowMenu) as its one path to
    // the same actions, which is the safe direction for a "must never
    // cover" requirement to fail in.
    @ViewBuilder
    func actionsOverlay(visible: Bool) -> some View {
        if hasActions, visible, !detail.isEmpty {
            HStack(spacing: 1) {
                if let onOpen { hoverActionButton("terminal", "Open in \(ChatAgentPrefs.label(ChatAgentPrefs.agent(for: name)))", onOpen) }
                if let onAck { hoverActionButton("checkmark.circle", "Dismiss from attention", onAck) }
                if let onSnooze { hoverActionButton("moon.zzz", "Snooze 24h", onSnooze) }
            }
            .padding(.horizontal, 3)
            // Opaque (not merely translucent) so the capsule fully occludes
            // whatever detail text it sits over, matching the pill treatment
            // CommandemWindow's undo-banner/toast overlay already uses
            // (.background(.regularMaterial, in: Capsule()) + a hairline
            // border) rather than inventing a new floating-chip style.
            .background(.regularMaterial, in: Capsule())
            .overlay(Capsule().strokeBorder(Color.secondary.opacity(0.25), lineWidth: 0.5))
            .padding(.trailing, 2).padding(.bottom, 1)
            .transition(.opacity)
        }
    }

    private func hoverActionButton(_ icon: String, _ help: String, _ action: @escaping () -> Void) -> some View {
        // Deliberately SMALLER than the row's other glyphs (a "small
        // trailing capsule", per the fix's own framing) -- it floats over
        // live content, so a compact footprint minimizes how much of the
        // detail line it occludes. Read directly, not via @AppStorage: this
        // only builds while `actionsOverlay`'s `if` is true, and the row's
        // Equatable == stays untouched regardless (no new compared field).
        let d = ControlDensityPrefs.current
        return Button(action: action) {
            Image(systemName: icon)
                .font(.system(size: ControlDensityPrefs.scaled(10, for: d)))
                .frame(width: ControlDensityPrefs.scaled(18, for: d), height: 16)
                .contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        .foregroundStyle(.secondary)
        .help(help)
        .accessibilityLabel(help)
    }
}

// Persists which projects have dismissed the observe-only nag, so it doesn't
// re-appear on every visit. A project that later gains a polaris.toml stops
// being observe-only on its own (hasManifest), so this only suppresses the
// acknowledged nag.
enum ObserveBannerDismissals {
    private static let key = "commandem.observeBannerDismissed"
    static func isDismissed(_ project: String) -> Bool {
        Set(TestPrefsOverride.defaults.stringArray(forKey: key) ?? []).contains(project)
    }
    static func dismiss(_ project: String) {
        var s = Set(TestPrefsOverride.defaults.stringArray(forKey: key) ?? [])
        s.insert(project)
        TestPrefsOverride.defaults.set(Array(s), forKey: key)
    }
}

/// Harness-only memory for the tab search live step.
@MainActor
enum TabSearchLiveFixture {
    static var origin: String?
    static var expected: (project: String, tab: Int)?
    private static var claimed: Set<String> = []
    /// True for the first window to handle the step in this process.
    static func claim(_ step: String) -> Bool {
        claimed.insert(step).inserted
    }
}

struct ProjectDetailView: View {
    @Environment(\.renderContext) private var renderContext
    let project: CommandemProject
    let model: CommandemModel

    enum Tab: String, CaseIterable {
        case chat = "Chat", files = "Files", search = "Search",
             log = "Log", activity = "Activity", history = "History",
             graph = "Graph",
             diff = "Diff", shell = "Shell",
             config = "Config", stats = "Stats",
             actions = "Actions",
             roadmap = "Roadmap",
             board = "Board",
             notes = "Notes",
             links = "Links",
             // Additive (toolbar restructure): the project home, formerly
             // Roadmap's Overview sub-tab. Appended LAST so no existing case's
             // index (and so no default shortcut) moves; raw values unchanged.
             overview = "Overview",
             // Additive: the per-project Design tab (reference vs build, regions,
             // handoff). Appended LAST for the same reason as Overview.
             design = "Design"

        /// Visible product language is separate from the persisted raw value.
        /// `graph = "Graph"` remains a compatibility identifier for existing
        /// tab preferences, shortcuts, and window restoration.
        /// The one place the Control panel's display title lives (raw value
        /// stays "Actions"); the owner may rename it.
        static let controlTitle = "Control"

        var displayName: String {
            switch self {
            case .graph: return ProductWorkspace.matrix.title
            // Display names only: "Board" and "Shell" stay the persisted raw
            // values (tab<RawValue> shortcut keys, saved panes, saved views).
            case .board: return "Messages"
            case .shell: return "Terminal"
            case .activity: return "Checks"
            // The run_command tail. "Log" is the activity feed's screen name
            // (design-review 10 question 5), so this tab reads "Output". The
            // raw value stays "Log" (persisted tabs, tabLog shortcut).
            case .log: return "Output"
            case .actions: return Self.controlTitle
            default: return rawValue
            }
        }
    }
    // Bumped after Set up so the callout re-checks for the manifest.
    @State private var manifestRefresh = 0
    // Loaded per-project (this view has no .id(project.name), so state persists
    // across switches -- reloaded in .task(id: project.name)).
    @State private var observeDismissed = false
    // Presents the "Locate..." repoint sheet for a project whose folder is gone.
    @State private var showLocate = false

    // Chat is PASSED DOWN to ChatPaneView but NOT @ObservedObject
    // here. Observing it at this level meant every streaming token
    // (even throttled to 120Hz) triggered a full ProjectDetailView
    // body re-eval — cascading through NavigationSplitView layout
    // for ALL tabs, not just chat. With 5 concurrent sessions that's
    // ~600 body evals/sec at the detail level, burning 100% CPU at
    // idle. Now only ChatPaneView and ChatTabDot observe the chat.
    let chat: CommandemChat
    // Per-project view state (tab/mode/model/effort/pick) ALSO owned
    // by ChatRegistry. Lifting it out of @State is what lets us drop
    // `.id(p.name)` on the call site — see ProjectViewState's header
    // for the freeze story under rapid project switching.
    @ObservedObject var state: ProjectViewState
    // The fallback chat keeps snapshots and old call sites deterministic. In
    // the live window the registry supplies one runtime per pane + provider,
    // so switching the provider swaps the observed object instead of stopping
    // and repurposing it.
    var chatRegistry: ChatRegistry? = nil
    var secondaryChat = false
    var openRoadmapRef: ((TranscriptDoc.RoadmapRef) -> Void)? = nil
    // Opens a cross-project chat find result (project, source/agent,
    // session id) -- the same action as the command palette's
    // onOpenSession, threaded down here so the "All projects" find scope
    // can jump there directly. nil in snapshot/preview call sites, where
    // there is no window selection to switch.
    var onOpenCrossSearchResult: ((String, String, String) -> Void)? = nil
    // Mission 662: chat tabs live in ChatTabStore (observable, persisted per
    // pane key), so reading them in body tracks changes. Provider switching
    // moved into ChatTabHost, which owns it per chat namespace.
    @State private var pendingTabClose: Int?
    /// A chat tab from the companion pane is hovering over this pane
    /// (Mission 715); drives the drop-target outline only.
    @State private var tabDropTargeted = false
    // Snapshot-only count injection keeps the visual gate hermetic. Live detail
    // loads the one content-free Project count in its own task below.
    var previewLocalCommentCount: Int? = nil
    /// Explicit synthetic inputs for the actual detail-route fixture. Ordinary
    /// source builds never replace project data or subscribe a preview reader.
    var previewRoadmap: RoadmapPreview? = nil
    var previewRoadmapSelect: Int? = nil
    var previewNews: ProjectNewsViewConfiguration? = nil
    /// Forces the embedded Roadmap's starting tab (Mission: m-6719091c,
    /// Phase B) -- a fixture-only seam: real builds never pass this, so a
    /// live project still resolves its tab from RoadmapTabPrefs as before.
    var previewRoadmapTab: RoadmapTab? = nil
    // Optional right-aligned accessory rendered in the title row (the second
    // pane passes its project-picker icon + close button here, so they share
    // the title's row instead of a separate header strip above the detail).
    // Declared last so it stays the trailing initializer argument.
    var trailing: AnyView? = nil
    @State private var localCommentCount = 0
    @State private var localCommentTarget: LocalCommentTarget?

    // Cached: this ran a FileManager.fileExists syscall on EVERY body eval (a
    // perf-audit finding -- the detail body re-evals on each stream tick).
    // Recomputed only when the project or the manifest-refresh counter changes.
    @State private var hasManifestCached = false
    private var hasManifest: Bool { hasManifestCached }
    private func recomputeHasManifest() {
        hasManifestCached = !project.workingDir.isEmpty &&
            commandemManifestExists(inDir: project.workingDir)
    }

    private var chatTabs: ChatTabState {
        chatRegistry == nil ? ChatTabState() : ChatTabStore.state(for: state.prefKey)
    }

    /// The TRUE namespace for a local tab id in this pane -- its own
    /// formulaic namespace when native, or (Mission 667) the home namespace
    /// of a tab moved here from another pane. Every call site below reads
    /// through this, so a move needs no further UI-layer special-casing.
    private func chatNamespace(_ tab: Int) -> String {
        ChatTabStore.resolvedNamespace(forLocalID: tab, inPane: state.prefKey)
    }

    /// The selected tab's view state: the pane's own state for tab 1, the
    /// tab namespace's state otherwise.
    private var selectedChatState: ProjectViewState {
        let tabs = chatTabs
        guard tabs.selected != 0, let chatRegistry else { return state }
        return chatRegistry.viewState(project: project.name, key: chatNamespace(tabs.selected))
    }

    /// The chat the Chat tab button's busy dot follows: the selected tab's.
    /// A pure registry read; the window's pane chat is the fallback.
    private var tabBarChat: CommandemChat {
        let ns = chatNamespace(chatTabs.selected)
        return chatRegistry?.existingChat(project: project.name, key: ns,
                                          agent: ns == state.prefKey ? state.chatAgent : nil) ?? chat
    }

    /// Creates the target tab's chat BEFORE the render that shows it, so a
    /// tab switch keeps ChatPaneView mounted (see ChatTabHost.visibleChat).
    private func prepareChatTab(_ tab: Int) {
        guard let chatRegistry, chatTabs.fileTab(tab) == nil else { return }
        let ns = chatNamespace(tab)
        _ = chatRegistry.chat(project: project.name, key: ns,
                              agent: chatRegistry.viewState(project: project.name, key: ns).chatAgent)
    }

    /// Flushes the departing tab's live composer BEFORE anything switches
    /// namespace, so a click inside the 450ms native-typing debounce window
    /// never hands the reused composer host an unflushed draft (2026-10-09
    /// audit finding 1: once dirty, ComposerField's coherence flag used to
    /// stay broken for the host's whole lifetime -- wrong-tab draft
    /// delivery, clear-on-send no longer clearing, every later move
    /// refused). A file tab has no composer to flush.
    private func flushDepartingComposer(_ tab: Int) -> Bool {
        guard chatTabs.fileTab(tab) == nil else { return true }
        return ComposerFlushRegistry.flushIfMounted(chatNamespace(tab))
    }

    private func selectChatTab(_ tab: Int) {
        guard chatRegistry != nil else { return }
        if ChatTabSelection.select(tab, inPane: state.prefKey, project: project.name,
                                   registry: chatRegistry) == .refused {
            model.flash("Preserve conflicting editor drafts before switching tabs.")
        }
    }

    private func addChatTab() {
        guard flushDepartingComposer(chatTabs.selected) else {
            model.flash("Preserve conflicting editor drafts before opening a new tab."); return
        }
        let next = ChatTabStore.addTab(to: state.prefKey)
        prepareChatTab(next.selected)
    }

#if DEBUG
    /// Admits the strip's actual handlers without mounting the whole detail
    /// pane (and its chat lifecycle) in the bounded Mission 667 fixture.
    var chatTabSelectionFixtureActions: (select: (Int) -> Void, add: () -> Void) {
        (selectChatTab, addChatTab)
    }

    /// Mirrors the above for the move handlers: `handleTabMove` (the
    /// drop/pull path a `ChatTabStrip.onMove` call delivers) and
    /// `moveTabToOtherPane` (the push path the pill's "Move to Other Pane"
    /// context-menu/accessibility action calls) are PRIVATE, so a test that
    /// wants to drive the real, validated move -- not a direct
    /// `ChatTabStore.move` call, which the design doc's verification section
    /// explicitly distinguishes from "the production adapter" -- needs this
    /// seam. Exercises the ACTUAL production methods, not a reimplementation,
    /// the same justification already accepted for `chatTabSelectionFixtureActions`
    /// and `ChatTabStrip.moveAvailableForTesting`.
    var chatTabMoveFixtureActions: (move: (String, Int, Int?) -> Void, moveToOtherPane: (Int) -> Void) {
        (handleTabMove, moveTabToOtherPane)
    }
#endif

    /// Closing a tab mid-turn would kill the reply in flight, so a busy tab
    /// asks first.
    ///
    /// Mission 709 follow-up (owner, 2026-10-08): closing a pane's LAST tab
    /// -- always tab 0 today, since ChatTabStore.closing refuses to empty a
    /// pane for any id -- used to silently no-op (the close button was
    /// hidden for id 0 specifically, so this path was unreachable; the sole
    /// non-zero case in an already-rootMoved pane WAS reachable and DID
    /// silently no-op, with no feedback). "Close" on a pane's only tab never
    /// had a sane delete semantics anyway (a pane always keeps at least one
    /// tab, by design). It follows the last-tab fallback preference instead
    /// (Roadmap by default, or stay on Chat). The tab/chat itself is untouched:
    /// switching back to Chat shows it exactly as it was.
    /// Every identity follows the same close policy. Only the last remaining
    /// tab uses the fallback, even if the original conversation was reordered.
    private func requestCloseChatTab(_ tab: Int) {
        if chatTabs.ids.count == 1 {
            state.showLastChatTabFallback()
            return
        }
        let busy = chatTabs.fileTab(tab) == nil
            && (chatRegistry?.existingChat(project: project.name, key: chatNamespace(tab))?.busy ?? false)
        if busy { pendingTabClose = tab } else { closeChatTab(tab) }
    }

    private func closeChatTab(_ tab: Int) {
        let ns = chatNamespace(tab)
        if let file = chatTabs.fileTab(tab) {
            guard !OpenBuffers.shared.isDirty(OpenBuffers.Buffer(project: file.project, path: file.path)) else {
                model.flash("Save or revert the file before closing its tab."); return
            }
        } else if !ComposerFlushRegistry.flushIfMounted(ns) {
            model.flash("Preserve conflicting editor drafts before closing this tab."); return
        }
        let before = chatTabs
        let next = ChatTabStore.closeTab(tab, in: state.prefKey)
        // closeTab's own no-op case (id already gone / invalid) -- the close
        // itself is never refused for undo-retention reasons since ChatTabs'
        // retainClosure call there is now best-effort.
        guard next != before else { return }
        prepareChatTab(next.selected)
        chatRegistry?.closeChatTab(namespace: ns)
    }

    private func undoCloseChatTab() {
        guard ComposerFlushRegistry.flushSelectedChatTab(inPane: state.prefKey),
              let restored = ChatTabStore.undoClose(in: state.prefKey) else { return }
        state.tab = .chat
        prepareChatTab(restored.selected)
    }
    private func gestureAvailable(_ action: DesktopGestureAction) -> Bool {
        switch action {
        case .previousTab, .nextTab: return state.tab == .chat && chatTabs.ids.count > 1
        case .closeTab: return state.tab == .chat
        case .undoCloseTab: return ChatTabStore.canUndoClose(in: state.prefKey)
        case .previousProject, .nextProject: return false // window-owned endpoint
        }
    }
    private func performGesture(_ action: DesktopGestureAction) {
        switch action {
        case .previousTab, .nextTab:
            guard ComposerFlushRegistry.flushSelectedChatTab(inPane: state.prefKey) else { return }
            selectChatTab(chatTabs.cycling(by: action == .nextTab ? 1 : -1).selected)
        case .closeTab: requestCloseChatTab(chatTabs.selected)
        case .undoCloseTab: undoCloseChatTab()
        case .previousProject, .nextProject: break
        }
    }

    /// Mission 667: a tab (chat or file) was dropped into this pane's strip,
    /// dragged from `sourcePane` -- or a move-left/right/other-pane menu
    /// action targeting it; one path validates both. Same-pane routes to a
    /// local reorder (no identity change at all); cross-pane routes to
    /// ChatTabStore.move after the checks it cannot make itself (it only
    /// knows tab topology, never chat/file RUNTIME state):
    ///  - same project only -- the design doc scopes moves to the two
    ///    strips of ONE project; a cross-project move has no shared
    ///    registry/session model to preserve identity through.
    ///  - a chat mid-tool-confirmation refuses: a modal state the design doc
    ///    says "cannot be carried safely."
    ///  - a dirty file refuses: FilePaneView's edited text is view-local,
    ///    never in OpenBuffers (only the dirty FLAG is), so a remount on
    ///    move would silently drop an in-progress edit.
    ///  - a live chat draft is flushed through the SAME synchronous path
    ///    send() already uses (ComposerFlushRegistry), so a move started
    ///    inside the 450ms typing debounce never drops those keystrokes.
    private func handleTabMove(sourcePane: String, sourceID: Int, beforeID: Int?) {
        guard let chatRegistry else { return }
        if sourcePane == state.prefKey {
            ChatTabStore.reorder(sourceID, in: sourcePane, before: beforeID)
            return
        }
        // Cross-project refusal is SAID, not silent (Mission 714): a bare
        // return here was indistinguishable from the drag never firing at
        // all, which is exactly the ambiguity that made the gesture bug
        // hard to report ("nothing happens").
        guard ChatRegistry.projectName(forPaneKey: sourcePane) == project.name else {
            model.flash("Tabs move between the two panes of the SAME project only.")
            return
        }
        let sourceState = ChatTabStore.state(for: sourcePane)
        if let file = sourceState.fileTab(sourceID) {
            if OpenBuffers.shared.isDirty(OpenBuffers.Buffer(project: file.project, path: file.path)) {
                model.flash("Save or revert \((file.path as NSString).lastPathComponent) "
                    + "before moving it to the other pane.")
                return
            }
        } else {
            let ns = ChatTabStore.resolvedNamespace(forLocalID: sourceID, inPane: sourcePane)
            if let chat = chatRegistry.existingChat(project: project.name, key: ns),
               chat.pendingConfirm != nil {
                model.flash("Finish the pending confirmation before moving this chat to the other pane.")
                return
            }
            guard ComposerFlushRegistry.flushIfMounted(ns) else {
                model.flash("This chat's open editors have different drafts or cannot share their draft safely. "
                    + "Preserve the drafts you need, then close the other chat view before moving it.")
                return
            }
        }
        // Mission 709: tab 0 (the SOURCE pane's own root conversation) is
        // store-complete via ChatTabStore.moveRoot (docs/design-pane-tab-
        // transfer.md, Task 4) but was never dispatched to from here -- the
        // UI gate (ChatTabStrip.soleTabZero) only OFFERS this drag when tab 0
        // is the source pane's sole tab, so sourcePane always ends up
        // `rootMoved` after, never truly emptied. `ordinary move` still
        // refuses id 0 outright (ChatTabStore.move's own guard), so the
        // dispatch has to happen here, by id.
        let moved = sourceID == 0
            ? ChatTabStore.moveRoot(from: sourcePane, to: state.prefKey, before: beforeID)
            : ChatTabStore.move(sourceID, from: sourcePane, to: state.prefKey, before: beforeID)
        if !moved {
            model.flash("Couldn't move that tab (it may already be open in the other pane).")
        }
    }

    /// The "Move to Other Pane" row action/VoiceOver action (Mission 667),
    /// fixed: it used to route through `handleTabMove` via `onMove`, which
    /// this pane's OWN strip can only ever bind as ITSELF-as-destination
    /// (`sourcePane == state.prefKey` short-circuits to a same-pane
    /// reorder -- the tab never actually left). A strip has no reference to
    /// the SIBLING pane's handler to call instead, so the push has to be
    /// built here, in the pane that actually HOLDS the tab, with an
    /// explicit destination computed from the formulaic sibling key --
    /// not through the pull-shaped `handleTabMove`. Mirrors its dirty-file
    /// and pending-confirmation guards. A no-op when there's no chatRegistry
    /// (snapshot/off-screen call sites) or the sibling key resolves to this
    /// same pane (shouldn't happen -- secondary flips the formula -- but
    /// never move a tab onto itself).
    private func moveTabToOtherPane(_ sourceID: Int) {
        guard let chatRegistry else { return }
        let otherPane = ChatRegistry.storageKey(for: project.name, secondary: !secondaryChat)
        guard otherPane != state.prefKey else { return }
        if let file = chatTabs.fileTab(sourceID) {
            if OpenBuffers.shared.isDirty(OpenBuffers.Buffer(project: file.project, path: file.path)) {
                model.flash("Save or revert \((file.path as NSString).lastPathComponent) "
                    + "before moving it to the other pane.")
                return
            }
        } else {
            let ns = ChatTabStore.resolvedNamespace(forLocalID: sourceID, inPane: state.prefKey)
            if let chat = chatRegistry.existingChat(project: project.name, key: ns),
               chat.pendingConfirm != nil {
                model.flash("Finish the pending confirmation before moving this chat to the other pane.")
                return
            }
            guard ComposerFlushRegistry.flushIfMounted(ns) else {
                model.flash("This chat's open editors have different drafts or cannot share their draft safely. "
                    + "Preserve the drafts you need, then close the other chat view before moving it.")
                return
            }
        }
        // See handleTabMove's matching comment: tab 0 dispatches to moveRoot.
        let moved = sourceID == 0
            ? ChatTabStore.moveRoot(from: state.prefKey, to: otherPane, before: nil)
            : ChatTabStore.move(sourceID, from: state.prefKey, to: otherPane, before: nil)
        if !moved {
            model.flash("Couldn't move that tab (it may already be open in the other pane).")
        }
    }

    /// Incoming content targets a real conversation, never a retired root.
    /// File-only strips get a fresh namespace, preserving all existing tabs.
    @discardableResult
    private func selectIncomingChatTab() -> Bool {
        if chatTabs.fileTab(chatTabs.selected) != nil {
            if let id = chatTabs.ids.first(where: { chatTabs.fileTab($0) == nil }) {
                selectChatTab(id)
            } else {
                addChatTab()
            }
        }
        guard chatTabs.fileTab(chatTabs.selected) == nil else { return false }
        prepareChatTab(chatTabs.selected)
        return true
    }

    private func openSessionInChat(_ id: String, agent: String?, account: String?) {
        guard selectIncomingChatTab() else { return }
        selectedChatState.selectSession(id, agent: agent, account: account)
        state.tab = .chat
    }

    private func revealIncomingPaneDraft() {
        guard let draft = chat.pendingDraft else { return }
        if chatTabs.ids.contains(0) {
            selectChatTab(0)
            return
        }
        guard selectIncomingChatTab(), let chatRegistry,
              let target = chatRegistry.existingChat(project: project.name,
                  key: chatNamespace(chatTabs.selected), agent: selectedChatState.chatAgent),
              target !== chat else { return }
        let merged = ChatDraftPrefs.appendingDraft(draft, to: target.pendingDraft ?? "")
        chat.pendingDraft = nil
        target.pendingDraft = merged
    }

    /// Invoked by the native tab's dwell task, not by this window's body.
    private func chatTabHoverSnapshot(_ id: Int) async -> ChatTabHoverSnapshot? {
        func request() -> (identity: ChatTabHoverSnapshotProvider.RequestIdentity, chat: CommandemChat?)? {
            guard chatTabs.ids.contains(id), chatTabs.fileTab(id) == nil else { return nil }
            let ns = chatNamespace(id)
            let agent = id == 0 ? state.chatAgent : id == chatTabs.selected
                ? selectedChatState.chatAgent : ChatAgentPrefs.agent(for: project.name, preferenceKey: ns)
            let configured = id == chatTabs.selected ? selectedChatState.chatModel
                : ChatModelPrefs.model(for: project.name, agent: agent, preferenceKey: ns)
            let effort = id == chatTabs.selected ? selectedChatState.chatEffort
                : ChatEffortPrefs.effort(for: project.name, agent: agent, preferenceKey: ns)
            let requestedMode = id == 0 ? state.chatMode : id == chatTabs.selected
                ? selectedChatState.chatMode : ChatModePrefs.mode(for: ns, agent: agent)
            let account = AgentAccountPrefs.account(agent: agent, for: project.name, preferenceKey: ns)
            let existing = chatRegistry?.existingChat(project: project.name, key: ns, agent: agent)
            return (.init(project: project.name, namespace: ns, agent: agent,
                          configuredModel: configured, effort: effort, account: account,
                          sessionID: existing?.sessionID, chatIdentity: existing.map { ObjectIdentifier($0) },
                          requestedMode: requestedMode, commandemPath: model.commandemPath), existing)
        }
        guard let before = request() else { return nil }
        let identity = before.identity
        let snapshot = await ChatTabHoverSnapshotProvider.load(project: identity.project, agent: identity.agent,
            configuredModel: identity.configuredModel, effort: identity.effort, account: identity.account,
            chat: before.chat, commandemPath: model.commandemPath, requestedMode: identity.requestedMode,
            namespace: identity.namespace)
        // Re-read identity after the await: account-only or requested-mode-only
        // changes may leave every caption unchanged. Never admit old-account quota with the
        // newly selected account/session's live metadata.
        guard let after = request(), after.identity == identity else { return nil }
        return snapshot
    }

    /// Byte-exact durable target plus passive CLI source. Capture this when a
    /// menu opens, then check it again before and after its selected read.
    private func chatTabNameIdentity(_ id: Int) -> [Data]? {
        guard chatTabs.ids.contains(id), chatTabs.fileTab(id) == nil else { return nil }
        let source = model.commandemPath
        return [Data(project.name.utf8), Data(chatNamespace(id).utf8),
                Data([source == nil ? 0 : 1]), Data((source ?? "").utf8)]
    }

    /// Passive global name list; never guess from caption, provider or session.
    private func chatTabNameLookup(_ id: Int) async -> ChatTabNameLookup? {
        guard let before = chatTabNameIdentity(id) else { return nil }
        ChatPersonaCatalog.shared.refreshIfStale(path: model.commandemPath, project: project.name)
        let result = await ChatTabNameReader.shared.lookup(commandemPath: model.commandemPath,
            project: project.name, preferenceKey: chatNamespace(id), forceRefresh: true)
        guard chatTabNameIdentity(id) == before else { return nil }
        return result
    }

    private var openChatTabNames: [OpenChatTabName] {
        guard chatRegistry != nil else { return [] }
        return OpenChatTabName.targets(items: chatTabItems, project: project.name,
            commandemPath: model.commandemPath, namespace: chatNamespace)
    }

    private var chatTabItems: [ChatTabStrip.Item] {
        let tabs = chatTabs
        let selectedAgent = selectedChatState.chatAgent
        let selectedModel = selectedChatState.chatModel
        let selectedEffort = selectedChatState.chatEffort
        // The SELECTED tab's agent comes from its live view state, not
        // defaults: an agent switch in a new tab otherwise kept the old label
        // until something else redrew the strip (owner report, 2026-10-09).
        // Non-selected tabs cannot change agent while hidden, so their
        // persisted pref is current.
        let agentFor: (Int) -> String = { id in
            if id == 0 { return state.chatAgent }
            if id == tabs.selected { return selectedAgent }
            return ChatAgentPrefs.agent(for: project.name, preferenceKey: chatNamespace(id))
        }
        return ChatTabStrip.items(ids: tabs.ids, file: { tabs.fileTab($0) }, agent: agentFor,
        busy: { id in
            chatRegistry?.existingChat(project: project.name, key: chatNamespace(id))?.busy ?? false
        }, modelLabel: { id in
            let agent = agentFor(id)
            let configured = id == tabs.selected ? selectedModel
                : ChatModelPrefs.model(for: project.name, agent: agent, preferenceKey: chatNamespace(id))
            let reported = chatRegistry?.existingChat(project: project.name, key: chatNamespace(id),
                                                       agent: agent)?.sessionModel ?? ""
            return ChatTabStrip.modelCaption(agent: agent, configured: configured, reported: reported)
        }, localIdentity: { id in
            guard agentFor(id) == "local" else { return nil }
            let namespace = chatNamespace(id)
            let configured = id == tabs.selected ? selectedModel
                : ChatModelPrefs.model(for: project.name, agent: "local", preferenceKey: namespace)
            let reported = chatRegistry?.existingChat(project: project.name, key: namespace,
                                                       agent: "local")?.sessionModel ?? ""
            return LocalModelTabCache.shared.identity(configured: configured, reported: reported,
                                                       namespace: namespace)
        }, effort: { id in
            id == tabs.selected ? selectedEffort
                : ChatEffortPrefs.effort(for: project.name, agent: agentFor(id),
                                        preferenceKey: chatNamespace(id))
        }, personaDetail: chatTabPersonaDetail,
        label: { id, _ in ChatAgentPrefs.label(agentFor(id)) },
        name: { id in ChatTabCaptionPrefs.name(for: chatNamespace(id)) },
        roleID: { id in ChatTabRolePrefs.role(project: project.name, preferenceKey: chatNamespace(id)) },
        needsYou: chatTabNeedsYou, failed: chatTabFailed, lastActive: chatTabLastActive)
    }

    private func chatTabFailed(_ id: Int) -> Bool {
        chatRegistry?.existingChat(project: project.name, key: chatNamespace(id))?.lastError != nil
    }

    /// The chat's last stream event, for tab search only (nil before the chat
    /// exists; a cache read, no I/O).
    private func chatTabLastActive(_ id: Int) -> Date? {
        chatRegistry?.existingChat(project: project.name, key: chatNamespace(id))?.lastStreamEventAt
    }

    private func chatTabNeedsYou(_ id: Int) -> Bool {
        guard let chat = chatRegistry?.existingChat(project: project.name, key: chatNamespace(id)) else { return false }
        return chat.pendingConfirm != nil || chat.pendingPlan != nil
    }

    /// Tab chip tooltip lines for the tab's Persona: the picked persona and the
    /// enforcement label its engine reported on its last hello (kept out of
    /// chatTabItems' expression to stay under the type-check ceiling).
    private func chatTabPersonaDetail(_ id: Int) -> String? {
        guard let slug = ChatTabPersonaPrefs.slug(project: project.name, preferenceKey: chatNamespace(id)) else { return nil }
        let title = ChatPersonaCatalog.shared.options.first { $0.slug == slug }?.title ?? slug
        let chat = chatRegistry?.existingChat(project: project.name, key: chatNamespace(id))
        // Only a hello for THIS slug describes the persona the tab now shows.
        let label = chat?.personaSlug == slug ? chat?.personaLabel : nil
        return ChatTabPersonaMenu.chipDetail(title: title, label: label)
    }

    /// Approved capture-only omission while the ghost-strip cause is unknown.
    /// The normal app and ordinary seeded demo retain this complete row.
    private var captureOmitsProjectHeader: Bool {
        #if DEBUG
        return SeededDemoWorkspace.context != nil
            && ProcessInfo.processInfo.environment["COMMANDEM_SEEDED_DEMO_CAPTURE"] == "1"
        #else
        return false
        #endif
    }

    var body: some View {
        // Screen context for the AppKit exception logger.
        let _ = RenderWatch.mark("detail:\(state.tab.rawValue)")
        let _ = AppResponsivenessEvidence.markPaneBody(
            project: project.name, paneKey: state.prefKey, pane: state.tab.rawValue)
        let activeChat = tabBarChat
        return VStack(alignment: .leading, spacing: 0) {
            // Title and tab-bar navigation share one row (owner, 2026-10-05:
            // the title's trailing space was otherwise empty, and a path
            // shown permanently was lower value than one hover away). The
            // path survives as a tooltip and remains text-selectable there.
            if !captureOmitsProjectHeader {
                HStack(spacing: Space.md) {
                    Text(project.name).font(.title2).bold()
                        .lineLimit(1).layoutPriority(1)
                        .projectTitleReserve(project.name)
                        .help(project.workingDir)
                        .accessibilityValue(project.workingDir)
                    // Layout priority 2, with the name holding a reserved minimum
                    // (projectTitleReserve): the bar steps down to icons rather than
                    // squeeze the name hard, and the other header controls' minimum
                    // widths come off what the bar is proposed.
                    ProjectTabBar(chat: activeChat, project: project.name, tab: $state.tab)
                        .layoutPriority(2)
                    Spacer()
                    LocalCommentButton(count: previewLocalCommentCount ?? localCommentCount,
                                       targetLabel: project.name) {
                        localCommentTarget = .project(project.name)
                    }
                    // All-passing checks are non-actionable status, so they ride
                    // in the header's empty right side rather than burning a row
                    // above the tabs. Failing checks get their own row below.
                    if let checks = project.checkResults, !checks.isEmpty,
                       checks.allSatisfy({ $0.ok }) {
                        // Icon-only: the count + names live in the hover tooltip, not
                        // a text label.
                        Image(systemName: "checkmark.seal.fill")
                            .foregroundStyle(StatusPalette.good)
                            .font(.caption)
                            .contentShape(Rectangle())
                            .help("\(checks.count) passing: " + checks.map(\.name).joined(separator: ", "))
                            .accessibilityLabel("\(checks.count) checks passing: "
                                + checks.map(\.name).joined(separator: ", "))
                    }
                    if let trailing { trailing }
                }
                // Owner, 2026-10-06: "too much wasted spacing... should be much
                // tighter... same height as the sidebar menu." The unqualified
                // .padding() applied SwiftUI's full default inset on all four
                // sides (~16-20pt); the sidebar's own ProjectRow carries NO
                // extra padding of its own at all. This does not fully close the
                // gap on its own -- .title2 is an inherently taller glyph than
                // the sidebar's row text -- but it removes the padding most of
                // the excess height actually was.
                .padding(.horizontal, Space.md).padding(.vertical, Space.xs)
            }

			if let budget = project.tokenBudget, budget.limit > 0 {
				VStack(alignment: .leading, spacing: 5) {
					HStack {
						Label("Tracked weekly tokens", systemImage: "gauge.medium")
							.font(.caption.weight(.semibold))
						Spacer()
						Text("\(budget.used.formatted(.number.notation(.compactName))) / \(budget.limit.formatted(.number.notation(.compactName))) · \(budget.percent)%")
							.font(.caption.monospacedDigit())
							.foregroundStyle(budget.percent >= 100 ? StatusPalette.bad
								: (budget.percent >= 80 ? StatusPalette.warn : Color.secondary))
					}
					ProgressView(value: min(max(Double(budget.percent) / 100, 0), 1))
						.tint(budget.percent >= 100 ? StatusPalette.bad
							: (budget.percent >= 80 ? StatusPalette.warn : Color.accentColor))
					if budget.partial {
						let missing = budget.unreportedRuns ?? 0
						Text("Tracked scope: \(budget.scope)." +
							(missing > 0 ? " \(missing) run\(missing == 1 ? "" : "s") did not report tokens." : ""))
							.font(.caption2).foregroundStyle(.secondary)
					}
				}
				.padding(10)
				.background(Color.secondary.opacity(0.07), in: RoundedRectangle(cornerRadius: Radius.md))
				.padding(.horizontal).padding(.bottom, Space.sm)
				.accessibilityElement(children: .combine)
				.accessibilityIdentifier("project.token-budget")
			}

            // Agent plan awaiting approval: surface the action at the TOP of the
            // detail so clicking the "needs attention" project shows it
            // immediately, instead of being buried in the Actions tab. "Review"
            // opens the Actions tab, where the review card owns Approve, Edit and Discard.
            if AgentPhase.matches(project.agent?.phase, AgentPhase.needsApproval) {
                HStack(spacing: 10) {
                    Image(systemName: "checklist").foregroundStyle(StatusPalette.warn).accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 1) {
                        Text("Agent plan awaiting approval").font(.callout).bold()
                        if let t = project.agent?.task, !t.isEmpty {
                            Text(t).font(.caption).foregroundStyle(.secondary).lineLimit(2)
                        }
                    }
                    Spacer()
                    // Approving from here skipped the plan and its revision
                    // (no --expect-plan). The review card owns Approve now.
                    Button("Review in Control") { state.tab = .actions }
                        .buttonStyle(.borderedProminent)
                        .help("Read the plan, then approve, edit or discard it.")
                }
                .padding(10)
                .background(StatusPalette.warn.opacity(0.12), in: RoundedRectangle(cornerRadius: Radius.md))
                .padding(.horizontal).padding(.bottom, Space.sm)
            }

            // A moved/renamed project: its working_dir is gone. This blocks
            // almost everything (git, chat, checks), so it leads the banners.
            if project.dirMissing == true {
                HStack(spacing: 10) {
                    Image(systemName: "questionmark.folder")
                        .foregroundStyle(StatusPalette.warn)
                        .accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 1) {
                        Text("Folder not found").font(.callout).bold()
                        Text("\(project.workingDir) is missing -- moved or renamed? Locate it to repoint this project.")
                            .font(.caption).foregroundStyle(.secondary).lineLimit(2)
                    }
                    Spacer()
                    Button("Locate…") { showLocate = true }
                        .buttonStyle(.borderedProminent)
                }
                .padding(10)
                .background(StatusPalette.warn.opacity(0.12), in: RoundedRectangle(cornerRadius: Radius.md))
                .padding(.horizontal).padding(.bottom, Space.sm)
                .sheet(isPresented: $showLocate) {
                    LocateProjectSheet(projectName: project.name,
                                       oldPath: project.workingDir,
                                       model: model) { showLocate = false }
                }
            }

            if !hasManifest && project.dirMissing != true && !observeDismissed {
                HStack(spacing: 10) {
                    Image(systemName: "eye")
                        .foregroundStyle(.secondary)
                        .accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 1) {
                        Text("Observe-only: no commandem.toml")
                            .font(.callout).bold()
                        Text("Commandem is watching git, PRs, \(ChatAgentPrefs.label(ChatAgentPrefs.agent(for: project.name))), and VS Code. Add a commandem.toml to also run checks, long-runs, or agents.")
                            .font(.caption).foregroundStyle(.secondary)
                    }
                    Spacer()
                    Button("Add commandem.toml…") {
                        CommandemDispatch.setup(commandemPath: model.commandemPath,
                                              workingDir: project.workingDir)
                        model.flash("Scaffolded commandem.toml for \(project.name)")
                        manifestRefresh += 1
                        state.tab = .actions
                    }
                    .buttonStyle(.bordered)
                    Button {
                        observeDismissed = true
                        ObserveBannerDismissals.dismiss(project.name)
                    } label: {
                        Image(systemName: "xmark.circle.fill")
                    }
                    .buttonStyle(.borderless)
                    .foregroundStyle(.secondary)
                    .help("Dismiss (won't show again for this project)")
                    .accessibilityLabel("Dismiss observe-only notice")
                }
                .padding(10)
                .themedSurface(.elevated, fallback: Color.secondary.opacity(0.08),
                               in: RoundedRectangle(cornerRadius: Radius.md))
                .padding(.horizontal).padding(.bottom, Space.sm)
            }

            // Only FAILING checks take a row (they're what you act on); the
            // all-passing case is summarized in the header above.
            if let checks = project.checkResults {
                let failing = checks.filter { !$0.ok }
                if !failing.isEmpty {
                    HStack(spacing: 10) {
                        ForEach(failing, id: \.name) { c in
                            HStack(spacing: Space.xs) {
                                Image(systemName: "xmark.circle.fill")
                                    .font(.caption).foregroundStyle(StatusPalette.bad)
                                    .accessibilityHidden(true)
                                // Name the failure as a verb ("go_test failed"),
                                // not just the check name -- the red X alone is
                                // easy to miss at a glance.
                                Text("\(c.name) failed").font(.caption)
                            }
                            .accessibilityElement(children: .combine)
                            .accessibilityLabel("\(c.name): failing")
                        }
                        if failing.count < checks.count {
                            Text("· \(checks.count - failing.count) passing")
                                .font(.caption).foregroundStyle(.secondary)
                        }
                        Spacer()
                    }
                    .padding(.horizontal).padding(.bottom, Space.xs)
                }
            }

            // No top padding (owner screenshot, 2026-10-07: "why isn't this row
            // centered?"). Measured: header content at 20-42pt in a 15-55pt
            // band -- 5pt above, 13pt below -- because this 8pt sat under the
            // header's own symmetric 4pt inset. CORRECTION (committee audit,
            // same day): the claim that no banner loses separation was wrong
            // -- every banner above keeps only its own `.padding(.bottom,
            // Space.sm/.xs)`, so each is now 8-12pt closer to the Divider
            // than before this change, not unaffected by it. The failing-
            // checks row (.bottom, Space.xs = 4pt) is the tightest case.
            // Acceptable: each banner's own bottom padding is still real
            // separation, not zero: this removes a REDUNDANT second 8pt
            // stacked on top of it, not the banner's own spacing.
            Divider()

            // Inner panes EXCEPT chat carry .id(project.name) so their
            // own per-project @State (CommandemLog reader, Activity feed,
            // Config editor, etc.) still resets on a project switch as
            // it used to under .id on this view. ChatPaneView deliberately
            // does NOT carry .id — it persists across project switches,
            // re-binding to the registry's chat/state for the new project
            // instead of being torn down. That's the freeze fix.
            if let entry = ProjectNavStrip.entry(for: state.tab) {
                ProjectNavStrip(selected: entry, newsBadge: ProjectNewsUnreadStore.count(for: project.name),
                                select: { picked in
                    state.tab = ProjectSectionNav.navigate(to: picked, project: project.name)
                }).equatable()
                Divider()
            }
            switch state.tab {
            case .chat:
                let tabs = chatTabs
                let ns = chatNamespace(tabs.selected)
                VStack(spacing: 0) {
                    if chatRegistry != nil {
                        // Observes the selected tab's own view state, which
                        // this detail view does not (it observes the pane's
                        // tab-0 state), so a per-tab agent switch redraws the
                        // strip's caption immediately.
                        ObservingViewState(state: selectedChatState) {
                            ChatTabStrip(items: chatTabItems, selected: tabs.selected,
                                         onSelect: selectChatTab,
                                         onClose: requestCloseChatTab,
                                         onAdd: addChatTab,
                                         paneKey: state.prefKey,
                                         onMove: handleTabMove,
                                         onMoveToOtherPane: moveTabToOtherPane,
                                         hoverSnapshot: { id in await chatTabHoverSnapshot(id) },
                                         hoverScope: project.name + "\u{1}" + state.prefKey,
                                         tabNameLookup: { id in await chatTabNameLookup(id) },
                                         tabNameIdentity: { id in chatTabNameIdentity(id) },
                                         nameCopyFeedback: { message in model.flash(message) },
                                         openTabNames: openChatTabNames)
                        }
                    }
                    if let file = tabs.fileTab(tabs.selected) {
                        if PassiveMarkdownRequest.supports(path: file.path) {
                            PassiveMarkdownPane(project: file.project, relativePath: file.path,
                                                resolveRoot: {
                                PassiveMarkdownRequest.resolveRoot(project: file.project,
                                                                   projects: model.projects)
                            }) {
                                requestCloseChatTab(file.id)
                            }
                            .id(file.id)
                        } else {
                        FilePaneView(project: file.project,
                                     workingDir: model.projects.first { $0.name == file.project }?.workingDir
                                         ?? project.workingDir,
                                     relativePath: file.path,
                                     onOpenBuffer: { b in
                                         ChatTabStore.openFile(project: b.project, path: b.path,
                                                               in: state.prefKey)
                                     },
                                     commandemPath: model.commandemPath) {
                            requestCloseChatTab(file.id)
                        }
                        .id(file.id)
                        }
                    } else {
                        ChatTabHost(project: project.name, model: model,
                                    paneChat: tabs.selected == 0 ? chat : nil,
                                    chatState: selectedChatState,
                                    chatRegistry: chatRegistry, namespace: ns,
                                    openRoadmapRef: openRoadmapRef,
                                    onOpenCrossSearchResult: onOpenCrossSearchResult)
                    }
                }
            case .files:
                FilesPaneView(project: project.name,
                              workingDir: project.workingDir, model: model,
                              findPaneKey: ChatRegistry.storageKey(for: project.name,
                                                                   secondary: secondaryChat))
                    .id(project.name)
            case .search:
                SearchPaneView(project: project.name,
                              workingDir: project.workingDir, model: model)
                    .id(project.name)
            case .log:
                LogPaneView(project: project.name, model: model,
                            findPaneKey: ChatRegistry.storageKey(for: project.name,
                                                                 secondary: secondaryChat))
                    .id(project.name)
            case .activity:
                ActivityPaneView(project: project.name, model: model,
                    findPaneKey: ChatRegistry.storageKey(for: project.name, secondary: secondaryChat))
                    .id(project.name)
            case .config:
                ConfigPaneView(project: project.name,
                               workingDir: project.workingDir, model: model)
                    .id(project.name)
            case .stats:
                StatsPaneView(project: project.name, model: model)
                    .id(project.name)
            case .history:
                HistoryPaneView(project: project.name,
                                workbench: state.chatWorkbench, model: model,
                                findPaneKey: ChatRegistry.storageKey(for: project.name,
                                                                     secondary: secondaryChat)) { session in
                    openSessionInChat(session.id, agent: session.effectiveProvider,
                                      account: session.effectiveAccount)
                }
                .id("\(project.name)|all-providers|\(state.chatWorkbench)")
            case .graph:
                SessionGraphView(project: project.name, commandemPath: model.commandemPath) { sessionID, agent, account in
                    openSessionInChat(sessionID, agent: agent, account: account)
                }
                .id(project.name)
            case .diff:
                DiffPaneView(project: project.name,
                             workingDir: project.workingDir, model: model,
                             findPaneKey: ChatRegistry.storageKey(for: project.name, secondary: secondaryChat))
                    .id(project.name)
            case .shell:
                ShellTab(project: project.name,
                         workingDir: project.workingDir, model: model)
                    .id(project.name)
            case .actions:
                ActionsPaneView(project: project.name,
                                workingDir: project.workingDir,
                                agent: project.agent, model: model,
                                runningPID: project.runningPID,
                                onOpenConfig: { state.tab = .config })
                    .id(project.name)
            case .roadmap:
                RoadmapView(project: project.name, model: model,
                             preview: previewRoadmap, previewSelect: previewRoadmapSelect,
                             previewTab: previewRoadmapTab,
                             findPaneKey: ChatRegistry.storageKey(for: project.name,
                                                                  secondary: secondaryChat),
                             newsConfiguration: previewNews,
                             openProjectTab: { state.tab = $0 })
                    .id(project.name)
            case .overview:
                RoadmapView(project: project.name, model: model,
                            preview: previewRoadmap, previewSelect: previewRoadmapSelect,
                            previewTab: previewRoadmapTab,
                            findPaneKey: ChatRegistry.storageKey(for: project.name,
                                                                 secondary: secondaryChat),
                            newsConfiguration: previewNews,
                            surface: .overview,
                            openProjectTab: { state.tab = $0 })
                    .id(project.name)
            case .board:
                BoardPaneView(project: project.name, model: model,
                              findPaneKey: ChatRegistry.storageKey(for: project.name, secondary: secondaryChat))
                    .id(project.name)
            case .notes:
                NotesPaneView(project: project.name, model: model,
                              findPaneKey: ChatRegistry.storageKey(for: project.name, secondary: secondaryChat))
                    .id(project.name)
            case .links:
                PinnedLinksPaneView(project: project.name, model: model,
                                    findPaneKey: ChatRegistry.storageKey(for: project.name, secondary: secondaryChat))
                    .id(project.name)
            case .design:
                DesignTabHost(project: project.name, model: model, state: state)
                    .id(project.name)
            }
        }
        .environment(\.renderContext, renderContext.inPane("detail:\(state.tab.rawValue)"))
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("combined.project.detail." + ChatRegistry.storageKey(for: project.name, secondary: secondaryChat))
        .safeAreaInset(edge: .bottom, spacing: 0) {
            if chatRegistry != nil {
                DesktopGesturePad(paneKey: state.prefKey, project: project.name, secondary: secondaryChat,
                    identity: state.prefKey, available: gestureAvailable, perform: performGesture,
                    originIdentity: {
                        let tabs = ChatTabStore.state(for: state.prefKey)
                        return state.tab.rawValue + "|" + tabs.ids.map(String.init).joined(separator: ",") + "|" + String(tabs.selected)
                            + "|" + selectedChatState.chatAgent + "|" + String(describing: selectedChatState.chatPick)
                            + "|" + (tabBarChat.sessionID ?? "")
                    }).frame(height: 26)
            }
        }
        .background {
            if chatRegistry != nil {
                DesktopMiddleGestureRegion(paneKey: state.prefKey, project: project.name,
                    secondary: secondaryChat, identity: state.prefKey,
                    available: gestureAvailable, perform: performGesture,
                    originIdentity: {
                        let tabs = ChatTabStore.state(for: state.prefKey)
                        return state.tab.rawValue + "|" + tabs.ids.map(String.init).joined(separator: ",") + "|" + String(tabs.selected)
                            + "|" + selectedChatState.chatAgent + "|" + String(describing: selectedChatState.chatPick)
                            + "|" + (tabBarChat.sessionID ?? "")
                    })
            }
        }
        .task(id: project.name) {
            observeDismissed = ObserveBannerDismissals.isDismissed(project.name)
            recomputeHasManifest()
        }
        .task(id: "project-comments:\(project.name)") {
            if let previewLocalCommentCount {
                if localCommentCount != previewLocalCommentCount {
                    localCommentCount = previewLocalCommentCount
                }
                return
            }
            guard let index = await LocalCommentCountIndex.load(
                commandemPath: model.commandemPath, project: project.name)
            else { return }
            let count = index[.project(project.name)]
            if count != localCommentCount { localCommentCount = count }
        }
        .sheet(item: $localCommentTarget) { target in
            LocalCommentThreadSheet(target: target, commandemPath: model.commandemPath) { count in
                if count != localCommentCount { localCommentCount = count }
            }
        }
        .background {
            if state.tab != .chat, chatRegistry != nil {
                OpenChatTabNameRegistration(targets: openChatTabNames)
            }
            if state.tab == .chat, chatRegistry != nil {
                CloseTabTarget(paneKey: state.prefKey, closeSelectedTab: {
                    requestCloseChatTab(chatTabs.selected)
                }, undoCloseTab: { undoCloseChatTab() })
            }
        }
        // Text handed to the pane's chat (roadmap "work on it in chat", a
        // Matrix handoff) reveals the original conversation while it exists.
        // Once retired, deliver to a real open chat rather than resurrect it.
        .onChange(of: chat.pendingDraft != nil) { hasDraft in
            if hasDraft { revealIncomingPaneDraft() }
        }
        // Mission 715: a root move that promotes an existing sibling keeps
        // showing Chat; prepare that conversation before its next render.
        .onChange(of: chatTabs.rootMoved == true) { justLeft in
            guard justLeft, !ChatTabStore.rootWasBackfilled(state.prefKey) else { return }
            prepareChatTab(chatTabs.selected)
        }
        // Mission 716: `rootMoved` flips only once, so it missed a later
        // departure of the pane's last promoted/fresh tab. Each new backfill
        // has a never-reused ID. React only to a NEW ID, not mount/reload or
        // "one tab remaining", which also describes a real sibling. The
        // destination handles the drop; this source observes its own event.
        .onChange(of: ChatTabBackfillIdentity(paneKey: state.prefKey,
            replacementID: ChatTabStore.lastBackfillID(for: state.prefKey))) { previous, current in
            guard chatRegistry != nil, previous.paneKey == current.paneKey,
                  current.replacementID != nil else { return }
            state.showLastChatTabFallback()
        }
        // Mission 715: the whole pane is a drop target for a chat tab from
        // the companion pane, not just the pill strip (owner: "why did i
        // have to drag the tab directly onto the existing tab instead of
        // just drag to the tab pane"). Nested destinations keep precision
        // where it exists -- a pill still inserts before itself, the strip
        // appends -- and this outer catcher takes everything else: the
        // transcript, the composer, or a pane currently showing another
        // tab, which switches to Chat so the arriving tab is visible.
        // Same-pane drops are declined here (only the strip reorders) so a
        // pill dragged into its own transcript is not silently moved to
        // the end. Validation stays in handleTabMove (one path).
        //
        // VESTIGIAL as of the AppKit drag port (docs/design-tab-strip-appkit-drag.md,
        // Mission m-22f667f4): the chat-tab strip no longer writes a
        // `Transferable`-decodable drag (it writes a plain NSPasteboardItem
        // property list instead, see ChatTabDragPasteboard), so this modifier
        // will not fire from the new chips in practice -- a silent no-op, not
        // a crash. Left UNEDITED on purpose: CommandemWindow.body has a known
        // type-check ceiling that fails the release build if a modifier is
        // ADDED to this chain (see the project's own "CommandemWindow
        // type-check ceiling" memory), and this modifier's SHAPE is
        // unchanged, only now unreachable. Follow-up, if "drop anywhere in
        // the pane" is wanted back: a pane-content-scoped AppKit drop target
        // added inside the `.chat` switch case's own VStack, not a revival of
        // this one -- see the design doc's "Affordance deliberately
        // narrowed" section.
        .dropDestination(for: ChatTabDragPayload.self) { items, _ in
            guard chatRegistry != nil, let payload = items.first,
                  payload.pane != state.prefKey else { return false }
            handleTabMove(sourcePane: payload.pane, sourceID: payload.id, beforeID: nil)
            if state.tab != .chat { state.tab = .chat }
            return true
        } isTargeted: { targeted in
            if tabDropTargeted != targeted { tabDropTargeted = targeted }
        }
        .overlay {
            if tabDropTargeted {
                RoundedRectangle(cornerRadius: 6)
                    .strokeBorder(Color.accentColor.opacity(0.6), lineWidth: 2)
                    .padding(2)
                    .allowsHitTesting(false)
            }
        }
        .alert("Close this chat tab?", isPresented: Binding(
            get: { pendingTabClose != nil }, set: { if !$0 { pendingTabClose = nil } })) {
            Button("Cancel", role: .cancel) { pendingTabClose = nil }
            Button("Close", role: .destructive) {
                if let tab = pendingTabClose { closeChatTab(tab) }
                pendingTabClose = nil
            }
        } message: {
            Text("A reply is in progress in this tab. Closing it stops that turn. The conversation stays in History.")
        }
        // manifestRefresh bumps after an in-app `commandem init` scaffolds the
        // manifest; re-stat then (and only then -- see hasManifestCached).
        .onChange(of: manifestRefresh) { _ in
            recomputeHasManifest()
        }
        // No chat.stop() here. The chat is owned by ChatRegistry. As
        // of the freeze fix this view also persists across project
        // switches (no more `.id(p.name)`), so even SwiftUI-level
        // teardowns don't happen on switch — chat.stop() only fires on
        // the explicit Stop button or window close (ChatRegistry.stopAll).
    }
}

// ChatModePrefs persists the chat permission mode: a per-project
// choice that survives relaunch, falling back to a user-set global
// default. View preference, not project state - UserDefaults, like
// the hidden-projects set.


// SidebarClickAction maps a click-action pref value to its effect: "open"
// (select only -- the no-op here; List selection already happened) or a
// detail-tab jump via the registry-owned per-project view state (the same
// set-tab-then-navigate pattern as RoadmapView.sendToChat and
// HomeCommandCenter.sendToProject). Unknown values no-op (forward-compat:
// an older build reading a newer pref must not crash or misfire).
@MainActor
enum SidebarClickAction {
    static func tab(for action: String) -> ProjectDetailView.Tab? {
        switch action {
        case "chat": return .chat
        case "files": return .files
        case "diff": return .diff
        case "shell": return .shell
        case "actions": return .actions
        case "roadmap": return .roadmap
        case "overview": return .overview
        default: return nil // "open" + forward-compat unknowns
        }
    }

    static func apply(_ action: String, to project: String) {
        guard let tab = tab(for: action) else { return }
        ChatRegistry.shared.viewState(for: project).tab = tab
    }
}

/// The sidebar's bottom connection strip, as its OWN view.
///
/// This is a render-isolation leaf, not a styling convenience. It reads
/// `model.streamConnected` and `model.lastUpdated` -- and `lastUpdated` is
/// restamped by the stream on every snapshot tick that changed anything, which
/// while agents run is most ticks. Under @Observable a body read is a
/// subscription, so while these two lines lived inline in
/// CommandemWindowView.body, every tick re-evaluated the whole window: the
/// sidebar List, both IsolatedHost key computations, and every menu/sheet
/// modifier hanging off it. The rows themselves are Equatable and skipped their
/// bodies, which is exactly why the resulting freezes profiled as almost pure
/// AttributeGraph invalidation (AG::Graph::propagate_dirty under
/// LazyLayoutViewCache.updateItemPhases) with barely any body evaluation --
/// a shape no row-level fix could reach.
///
/// Keep the reads here. Moving either one back into the window body restores
/// the storm; RenderStormGuardTests fails if that happens.
struct ConnectionStatusBar: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel

    /// Shared with the Overview header, which renders the same line. Callers
    /// must already be a view that SHOULD re-render on a stream tick -- do not
    /// call this from a large body (that is the storm this leaf exists to end).
    static func text(for model: CommandemModel) -> String {
        if let since = model.projectFeedUnavailableSince {
            let retry = model.streamConnected ? "" : " · reconnecting"
            var reasons: [String] = []
            if let source = model.projectSourceAvailability.caption { reasons.append(source) }
            if let issue = model.projectFeedIssue?.caption, !reasons.contains(issue) { reasons.append(issue) }
            let reason = reasons.isEmpty ? "" : " · " + reasons.joined(separator: " · ")
            let status = model.hasProjectFeedSnapshot || !model.projects.isEmpty ? "Status out of date" : "Status unavailable"
            return "\(status) since \(connectionTimeFmt.string(from: since))" + retry + reason
        }
        if !model.streamConnected {
            return model.projectFeedIssue.map { "reconnecting · " + $0.caption } ?? "reconnecting…"
        }
        if let t = model.lastUpdated {
            return "connected · updated \(connectionTimeFmt.string(from: t))"
        }
        return "connected"
    }

    var body: some View {
        let _ = RenderWatch.tick("ConnectionStatusBar", context: renderContext)
        HStack(spacing: 6) {
            Circle()
                .fill(model.streamConnected && model.projectFeedUnavailableSince == nil
                      ? StatusPalette.good : StatusPalette.warn)
                .frame(width: 7, height: 7)
                .accessibilityLabel(Self.text(for: model))
            Text(Self.text(for: model))
                .font(.caption2).foregroundStyle(.secondary)
            Spacer()
        }
        .padding(.horizontal, 10).padding(.vertical, 5)
        // .sidebar to match the list + top menu (see sidebarMenu): the
        // connection strip is the bottom of the SIDEBAR column, so it
        // takes the sidebar skin, not the generic surface one.
        .themedSurface(.sidebar, fallback: .bar)
    }
}

/// Which companion renderer actually mounted.
///
/// KNOB VALIDATION for the soak's roadmap arm, and it exists because this
/// campaign has twice read outcomes off a knob that never engaged. An arm that
/// asks for the full companion and silently gets the glance reports a
/// beautiful pass and proves nothing -- the same failure mode as the
/// `sizeThatFits`-less probe and the fixture-width home columns.
enum CompanionRenderer {
    nonisolated(unsafe) private static let lock = NSLock()
    nonisolated(unsafe) private static var _full = false
    nonisolated(unsafe) private static var _mounts = 0

    static func note(full: Bool) {
        lock.lock(); defer { lock.unlock() }
        _full = full
        _mounts += 1
    }

    /// nil when no companion has mounted at all -- distinct from "mounted as
    /// the glance", which an arm must be able to tell apart.
    static var mountedFull: Bool? {
        lock.lock(); defer { lock.unlock() }
        return _mounts == 0 ? nil : _full
    }
}
