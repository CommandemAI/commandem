import SwiftUI

// FleetArea is the first Swift unit of the Swarms workspace (Mission
// m-7aaf3a41 task t-77f37ae5, docs/design-swarms-workspace.md section 9):
// a Fleet area with two PEER tabs. Overview hosts the standing-capacity
// view (registered nodes/surfaces + an active-swarms strip); Swarms holds
// the swarm list + a selected swarm's read-only detail. No business logic
// lives here -- every view polls a `commandem swarm|fleet ... --json` verb
// in `.task` and assigns only on change, exactly like RunMonitorView.
//
// S14 (live control bar)/S15 (report page + merge/export sheets)/S16
// (templates UI) are LATER slices and are NOT built here. The detail pane
// below is read-only (workers/phases/verdict/receipts totals from `swarm
// show` + `swarm report`), with no steer/kill/budget/add/remove controls --
// those are S14's "Live page + controls".
//
// WINDOW, NOT A SHEET ON CommandemWindow.body (the documented type-check
// ceiling, reference_commandemwindow_typecheck_ceiling.md): FleetWindow
// mirrors FullTableWindow's standalone-NSWindow precedent so this feature
// never adds a modifier to CommandemWindow.body's own chain. Every entry
// point (menu, palette, keybinding, the home Fleet widget) calls
// `FleetWindow.show(model:)`.
enum FleetWindow {
    private static weak var current: NSWindow?

    // initialTab opens directly to a tab (e.g. "fleet:swarms" from the
    // pendingWindowCommand dispatch); it has no effect when the window is
    // already open (reused as-is, matching the existing tab-reuse behavior
    // of every other sheet-based workspace in this app).
    static func show(model: CommandemModel, initialTab: FleetAreaTab? = nil) {
        if let w = current {
            w.makeKeyAndOrderFront(nil)
            NSApp.activate(ignoringOtherApps: true)
            return
        }
        // Coordinator review (2026-10-21): a standalone NSWindow built with
        // NSHostingView(rootView:) alone does NOT inherit the app-wide theme
        // CommandemApp applies at its own WindowGroup root
        // (.tint(themeAccent).themedForeground().preferredColorScheme(
        // themeColorScheme), CommandemApp.swift) -- a manually created
        // window falls back to the OS default appearance regardless of the
        // user's in-app light/dark/accent choice. Applying the SAME three
        // modifiers here, reading the SAME prefs, keeps this window visually
        // consistent with the rest of the app whenever a user has chosen a
        // non-"System" mode/accent. Measured separately (not assumed): this
        // does NOT close the live-snapshot harness's default-capture gap
        // (see LiveSnapshot.swift's live-11-fleet-overview comment for the
        // full four-fix measurement) -- that gap is a cacheDisplay
        // capture-method limitation, unrelated to this window's actual
        // (correct, verified both off-screen and via a composited live
        // capture) appearance.
        let view = FleetAreaView(model: model, previewTab: initialTab)
            .tint(currentAccent)
            .themedForeground()
            .preferredColorScheme(currentColorScheme)
        let w = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 920, height: 640),
            styleMask: [.titled, .closable, .resizable, .miniaturizable],
            backing: .buffered, defer: false)
        w.title = ProductWorkspace.fleet.title
        w.isReleasedWhenClosed = false
        w.contentView = NSHostingView(rootView: view)
        MainActor.assumeIsolated { WindowPlacement.place(w, name: "fleet") }
        current = w
        w.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
    }

    /// Mirrors CommandemApp's `themeColorScheme` (same precedence: an
    /// imported theme wins, else the appearance-mode pref), read directly
    /// from the same `TestPrefsOverride.defaults` store AppTheme's own
    /// `StatusPalette.style` reads from -- no @AppStorage property wrapper
    /// available outside a View, so this mirrors its storage access instead.
    static var currentColorScheme: ColorScheme? {
        if let t = ThemeStore.current { return t.isDark ? .dark : .light }
        let raw = TestPrefsOverride.defaults.string(forKey: ThemePrefs.modeKey) ?? "system"
        return AppearanceMode(rawValue: raw)?.colorScheme
    }

    /// Mirrors CommandemApp's `themeAccent`.
    static var currentAccent: Color? {
        if let t = ThemeStore.current { return Color(hex: t.accent) }
        let raw = TestPrefsOverride.defaults.string(forKey: ThemePrefs.accentKey) ?? "system"
        return AccentChoice(rawValue: raw)?.color
    }

    #if DEBUG
    static func resetForTesting() { current = nil }
    #endif
}

/// The two peer tabs (design doc section 9's "Overview" + "Swarms").
enum FleetAreaTab: String, CaseIterable, Identifiable {
    case overview = "Overview"
    case swarms = "Swarms"
    var id: String { rawValue }
    /// Display only: the raw value is the persisted/selection identifier.
    var title: String { self == .swarms ? "Squadrons" : rawValue }
}

struct FleetAreaView: View {
    let model: CommandemModel
    /// Injected for the snapshot/preview harness and tests -- bypasses the
    /// `.task` poll entirely so a fixed render never shells the CLI
    /// (the "never real registry, no real network" snapshot doctrine).
    var previewRows: [SwarmsModel.ListRow]? = nil
    var previewNodes: [FleetAreaNode]? = nil
    var previewActiveSwarms: [FleetAreaActiveSwarm]? = nil
    /// Preselects the Swarms tab + a detail pane for the snapshot harness
    /// (loadDetail still never runs when these are supplied, since
    /// previewRows being non-nil also short-circuits pollDetail below).
    var previewTab: FleetAreaTab? = nil
    var previewSelectedID: String? = nil
    var previewRecord: SwarmsModel.Record? = nil
    var previewReport: SwarmsModel.Report? = nil

    init(model: CommandemModel, previewRows: [SwarmsModel.ListRow]? = nil,
         previewNodes: [FleetAreaNode]? = nil, previewActiveSwarms: [FleetAreaActiveSwarm]? = nil,
         previewTab: FleetAreaTab? = nil, previewSelectedID: String? = nil,
         previewRecord: SwarmsModel.Record? = nil, previewReport: SwarmsModel.Report? = nil) {
        self.model = model
        self.previewRows = previewRows
        self.previewNodes = previewNodes
        self.previewActiveSwarms = previewActiveSwarms
        self.previewTab = previewTab
        self.previewSelectedID = previewSelectedID
        self.previewRecord = previewRecord
        self.previewReport = previewReport
        _tab = State(initialValue: previewTab ?? .overview)
        _selectedID = State(initialValue: previewSelectedID ?? previewRows?.first?.id)
        _record = State(initialValue: previewRecord)
        _report = State(initialValue: previewReport)
        _activeSwarms = State(initialValue: previewActiveSwarms ?? [])
        _fleetLoaded = State(initialValue: previewNodes != nil)
    }

    @State private var tab: FleetAreaTab
    @State private var rows: [SwarmsModel.ListRow] = []
    @State private var nodes: [FleetAreaNode] = []
    @State private var activeSwarms: [FleetAreaActiveSwarm] = []
    @State private var selectedID: String?
    @State private var record: SwarmsModel.Record?
    @State private var report: SwarmsModel.Report?
    @State private var loadedOnce = false
    @State private var fleetLoaded: Bool
    @State private var fleetError: String?

    var body: some View {
        let _ = RenderWatch.tick("FleetAreaView")
        VStack(alignment: .leading, spacing: 0) {
            header
            Divider()
            switch tab {
            case .overview: overviewContent
            case .swarms: swarmsContent
            }
        }
        .frame(minWidth: 760, idealWidth: 920, minHeight: 480, idealHeight: 640)
        .task { await pollLists() }
        // selectedID drives the detail .task below, keyed by identity (the
        // "@State tied to the view's identity" rule) so switching swarms
        // never shows a stale report under a new header.
        .task(id: selectedID) { await pollDetail() }
    }

    private var header: some View {
        HStack {
            Label(ProductWorkspace.fleet.title, systemImage: ProductWorkspace.fleet.systemImage)
                .font(.title2).bold()
            Picker("", selection: $tab) {
                ForEach(FleetAreaTab.allCases) { Text($0.title).tag($0) }
            }
            .pickerStyle(.segmented)
            .frame(width: 220)
            Spacer()
            Button { Task { await loadLists() } } label: {
                Image(systemName: "arrow.clockwise")
            }
            .help("Refresh")
        }
        .padding()
    }

    // MARK: Overview

    private var overviewContent: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Space.md) {
                if let error = fleetError {
                    Text(error).font(.callout).foregroundStyle(StatusPalette.bad)
                }
                activeSwarmsStrip
                Divider()
                nodesSection
            }
            .padding()
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    // A short, flat list -- the render doctrine's own exception (a handful
    // of items, no scrolled document needed). `fleet`'s own active-swarms
    // section (S4, already shipped) is exactly this shape: per surface,
    // executing workers per swarm.
    @ViewBuilder private var activeSwarmsStrip: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(spacing: 6) {
                Image(systemName: "bolt.fill").foregroundStyle(.secondary)
                Text("Squadrons under way").font(.headline)
                Text("\(activeSwarms.count)").font(.caption).foregroundStyle(.secondary)
            }
            if activeSwarms.isEmpty {
                Text(fleetError != nil ? "Squadron status unavailable." : (fleetLoaded ? "No squadron is running." : "Loading…"))
                    .font(.callout).foregroundStyle(.secondary)
            } else {
                ForEach(activeSwarms) { a in
                    Button {
                        selectedID = a.swarm_id
                        tab = .swarms
                    } label: {
                        HStack(spacing: Space.sm) {
                            Circle().fill(StatusPalette.info).frame(width: 7, height: 7)
                            Text(a.displayName).font(Typography.projectNameCompact)
                            Text("· \(a.surface)").font(.caption).foregroundStyle(.secondary)
                            Spacer()
                            Text("\(a.workers ?? 0) worker\((a.workers ?? 0) == 1 ? "" : "s")")
                                .font(.caption).foregroundStyle(.secondary)
                        }
                        .padding(Space.sm)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: Radius.sm))
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }

    @ViewBuilder private var nodesSection: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(spacing: 6) {
                Image(systemName: "network").foregroundStyle(.secondary)
                Text("Outposts").font(.headline)
                Text("\(nodes.count)").font(.caption).foregroundStyle(.secondary)
            }
            if nodes.isEmpty {
                Text(fleetError != nil ? "Outpost status unavailable." : (fleetLoaded
                     ? "No Outposts. Runs execute on This Mac."
                     : "Loading…"))
                    .font(.callout).foregroundStyle(.secondary)
            } else {
                ForEach(nodes) { n in
                    VStack(alignment: .leading, spacing: 2) {
                        HStack(spacing: Space.sm) {
                            Circle().fill(n.reachable == true ? StatusPalette.good : StatusPalette.bad)
                                .frame(width: 7, height: 7)
                            Text(n.name).font(Typography.projectNameCompact)
                                .foregroundStyle(.primary)
                            if let kind = n.kind, !kind.isEmpty {
                                Text(kind).font(.caption2).foregroundStyle(.secondary)
                            }
                            Spacer()
                            Text("\(n.runs ?? 0) run\((n.runs ?? 0) == 1 ? "" : "s")")
                                .font(.caption).foregroundStyle(.secondary)
                        }
                        if let err = n.error, !err.isEmpty {
                            Text(err).font(.caption2).foregroundStyle(StatusPalette.bad)
                            // Owner request: name the node and the exact fix in
                            // plain words, not just the raw Go error far right
                            // of a row -- a reachability error is actionable
                            // (re-register a changed token, or remove a stale
                            // node), and the command to do it should be right
                            // there rather than requiring a trip to `-h`.
                            Text(FleetAreaView.remediation(for: n))
                                .font(.caption2).foregroundStyle(.secondary)
                                .textSelection(.enabled)
                        }
                    }
                    .padding(Space.sm)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: Radius.sm))
                }
            }
        }
    }

    /// Plain-language remediation for an unreachable/unauthorized node,
    /// naming the exact `commandem` command: re-register with a fresh
    /// token, or remove it if it's no longer needed. Pure + static so it is
    /// unit-testable without a view (FleetAreaTests).
    static func remediation(for n: FleetAreaNode) -> String {
        let url = (n.base_url?.isEmpty == false) ? n.base_url! : "<url>"
        return "Fix: commandem fleet add \(n.name) \(url) --token-file F to re-register with a fresh token, "
            + "or commandem fleet rm \(n.name) if it's stale."
    }

    // MARK: Swarms

    private var swarmsContent: some View {
        HSplitView {
            SwarmListDocView(rows: rows, selectedID: selectedID) { id in
                selectedID = id
            }
            .frame(minWidth: 320, idealWidth: 420)
            detailPane
                .frame(minWidth: 360, idealWidth: 480)
        }
    }

    // S14: the read-only detail pane became the LIVE page -- control bar +
    // per-worker link runs (SwarmLiveView/SwarmLiveDoc) -- while this view
    // keeps sole ownership of the poll loop (pollDetail/loadDetail below),
    // so a control's immediate refresh (onMutated) and the regular 2s tick
    // share the exact same fetch path rather than two competing pollers.
    private var detailPane: some View {
        SwarmLiveView(model: model, swarmID: selectedID, record: record, report: report,
                     onMutated: { Task { if let selectedID { await loadDetail(selectedID) } } })
    }

    // MARK: data

    private func pollLists() async {
        while !Task.isCancelled {
            await loadLists()
            try? await Task.sleep(nanoseconds: 3_000_000_000)
        }
    }

    private func loadLists() async {
        if let previewRows {
            if rows != previewRows { rows = previewRows }
            if selectedID == nil { selectedID = previewRows.first?.id }
            loadedOnce = true
        } else {
            if let decoded = await SwarmsModel.fetchList(commandemPath: model.commandemPath) {
                if decoded != rows { rows = decoded }
                if selectedID == nil { selectedID = decoded.first?.id }
            }
            loadedOnce = true
        }
        if let previewNodes {
            if nodes != previewNodes { nodes = previewNodes }
        } else {
            await loadFleet()
        }
    }

    private func loadFleet() async {
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, ["fleet", "--json"], timeout: 30)
        let detail: String?
        let decoded = r.ok ? try? JSONDecoder().decode(FleetAreaFleetJSON.self, from: Data(r.output.utf8)) : nil
        if !r.ok {
            let reason = r.combined.trimmingCharacters(in: .whitespacesAndNewlines)
            detail = "Outposts unavailable: " + (reason.isEmpty ? "command failed." : String(reason.prefix(300)))
        } else if decoded == nil {
            detail = "Outposts unavailable: invalid JSON or fleet shape."
        } else { detail = nil }
        let error = detail.map { fleetLoaded ? $0 + " Showing last successful fleet." : $0 }
        if fleetError != error { fleetError = error }
        guard let decoded else { return }
        if !fleetLoaded { fleetLoaded = true }
        let decodedNodes = decoded.nodes ?? []
        if decodedNodes != nodes { nodes = decodedNodes }
        let decodedActive = decoded.active_swarms ?? []
        if decodedActive != activeSwarms { activeSwarms = decodedActive }
    }

    // A swarm whose derived status is terminal has nothing left to change
    // (design doc section 2.3's `Status.Terminal()`), so once reached the
    // detail poll STOPS -- the "stops polling once the swarm is terminal"
    // contract Section 9 states. Still issues exactly one load for a
    // terminal selection so its detail is populated on first open.
    private func pollDetail() async {
        // Preview/fixture mode (snapshot harness, tests): record/report were
        // already seeded by `init`, if at all -- never shell the real CLI.
        if previewRows != nil { return }
        guard let id = selectedID else { record = nil; report = nil; return }
        while !Task.isCancelled {
            await loadDetail(id)
            let terminal = record.flatMap { SwarmStatusVocab(rawValue: $0.status ?? "") }
                .map { SwarmStatusVocab.terminal.contains($0) } ?? true
            if terminal { break }
            try? await Task.sleep(nanoseconds: 2_000_000_000)
        }
    }

    private func loadDetail(_ id: String) async {
        async let showTask = SwarmsModel.fetchShow(commandemPath: model.commandemPath, ref: id)
        async let reportTask = SwarmsModel.fetchReport(commandemPath: model.commandemPath, ref: id)
        let (show, rep) = await (showTask, reportTask)
        if let show, show != record { record = show }
        if let rep, rep != report { report = rep }
    }
}

// MARK: - `fleet --json` decode (Overview tab only)

/// One registered node/surface, from `fleet --json`'s `nodes[]`
/// (cmd/commandem/fleet.go's `nodeJSON`). Lossy: only the fields the
/// Overview strip actually shows.
struct FleetAreaNode: Decodable, Identifiable, Equatable {
    let name: String
    var kind: String? = nil
    var base_url: String? = nil
    var reachable: Bool? = nil
    var runs: Int? = nil
    var error: String? = nil
    var id: String { name }
}

/// One entry of `fleet --json`'s `active_swarms[]` (cmd/commandem/fleet.go's
/// `activeSwarm`): a swarm with a worker currently executing on some surface.
struct FleetAreaActiveSwarm: Decodable, Identifiable, Equatable {
    let surface: String
    let swarm_id: String
    var name: String? = nil
    var workers: Int? = nil
    var id: String { surface + ":" + swarm_id }
    var displayName: String { let n = name ?? ""; return n.isEmpty ? swarm_id : n }
}

private struct FleetAreaFleetJSON: Decodable {
    var nodes: [FleetAreaNode]? = nil
    var active_swarms: [FleetAreaActiveSwarm]? = nil
}
