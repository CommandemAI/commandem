import AppKit
import SwiftUI
import UniformTypeIdentifiers

// PolarisWindowView is the full window shell (roadmap 16b) - the
// richer sibling of the menubar, not a replacement. GitHub-Desktop
// layout: a project sidebar (live from the same PolarisModel the
// stream feeds) and a per-project detail with three tabs: Chat (live
// `polaris chat`), History (read-only `polaris sessions`), Actions
// (the existing dispatch verbs). Still a pure renderer - every bit of
// logic is a `polaris` subprocess away in the Go core.
// HiddenProjects is the window-local "hidden from the list" set,
// persisted in UserDefaults (a view preference, not project state -
// non-destructive, unlike `polaris remove`). Shared by the sidebar
// filter and the Actions "Manage" toggle via @AppStorage reactivity.
// isSnapshotting reports whether the app is running under
// POLARIS_SNAPSHOT (Snapshot.swift's render-then-exit harness).
// Used to gate side-effecting onAppear/onDisappear/onChange
// modifiers in views the snapshot tool exercises, so a snapshot
// render doesn't fight the harness (NSApp activation policy
// flips, dock badge mutations, ChatRegistry process spawns).
var isSnapshotting: Bool {
    ProcessInfo.processInfo.environment["POLARIS_SNAPSHOT"]
        .map { !$0.isEmpty } ?? false
}

enum HiddenProjects {
    static func parse(_ raw: String) -> Set<String> {
        Set(raw.split(separator: "\n").map(String.init))
    }
    static func serialize(_ s: Set<String>) -> String {
        s.sorted().joined(separator: "\n")
    }
}

struct PolarisWindowView: View {
    @ObservedObject var model: PolarisModel
    // App-lifetime singleton so a live chat survives project switches
    // AND so app-termination (AppDelegate) can stop every chat. Not
    // observed (it isn't @Published; views observe their PolarisChat).
    private let chatRegistry = ChatRegistry.shared
    @State private var selection: String?
    // Secondary pane: when non-nil, the detail area splits horizontally
    // and renders the secondary project alongside the primary. The
    // chat registry feeds both panes the same way, so a live chat in
    // the secondary survives split-toggle (closing the pane and re-
    // opening it preserves transcript+session). This is the "two
    // VS Code windows visible at once" replacement -- not unlimited
    // panes (which would compete for vertical space), just one extra.
    @State private var secondarySelection: String?
    @State private var showingAdd = false
    @State private var showHidden = false
    @State private var removeTarget: String?
    @State private var search = ""
    @State private var showPalette = false
    @State private var showUsage = false
    @State private var showAgents = false
    @State private var showBrief = false
    @State private var showRunner = false
    @State private var showActivity = false
    @State private var filter: SidebarFilter = .all
    @AppStorage("polaris.hiddenProjects") private var hiddenRaw = ""
    @AppStorage("polaris.lastProject") private var lastProject = ""
    @AppStorage("polaris.pinnedProjects") private var pinnedRaw = ""
    @AppStorage("polaris.sortMode") private var sortRaw = "name"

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

    // arrange sorts by the chosen mode; "recent" uses claude's
    // last_activity (ISO strings sort chronologically as text, no
    // date parsing needed). dropPinned removes pinned projects so
    // they only appear in the top Pinned section, not duplicated.
    private func arrange(_ ps: [PolarisProject],
                         dropPinned: Bool) -> [PolarisProject] {
        var out = dropPinned ? ps.filter { !pinned.contains($0.name) } : ps
        if sortRaw == "recent" {
            out.sort {
                ($0.claude?.lastActivity ?? "") > ($1.claude?.lastActivity ?? "")
            }
        } else {
            out.sort {
                $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending
            }
        }
        return out
    }

    private func visible(_ ps: [PolarisProject]) -> [PolarisProject] {
        var out = showHidden ? ps : ps.filter { !hidden.contains($0.name) }
        let q = search.trimmingCharacters(in: .whitespaces).lowercased()
        if !q.isEmpty {
            out = out.filter { $0.name.lowercased().contains(q) }
        }
        return out
    }

    private func setHidden(_ name: String, _ hide: Bool) {
        var s = hidden
        if hide { s.insert(name) } else { s.remove(name) }
        hiddenRaw = HiddenProjects.serialize(s)
    }

    private var connectionStatus: String {
        if !model.streamConnected { return "reconnecting…" }
        if let t = model.lastUpdated {
            let f = DateFormatter()
            f.dateFormat = "HH:mm:ss"
            return "connected · updated \(f.string(from: t))"
        }
        return "connected"
    }

    // statusColor mirrors the attention/active/quiet bucketing so the
    // sidebar is scannable at a glance - orange = needs you, blue =
    // working, dim = quiet.
    private func statusColor(_ p: PolarisProject) -> Color {
        if model.attentionProjects.contains(where: { $0.name == p.name }) { return .orange }
        if model.activeProjects.contains(where: { $0.name == p.name }) { return .blue }
        return .secondary
    }

    var body: some View {
        NavigationSplitView {
            List(selection: $selection) {
                let pins = arrange(
                    visible(model.projects).filter { pinned.contains($0.name) },
                    dropPinned: false)
                if !pins.isEmpty {
                    section("Pinned", pins)
                }
                if filter == .all || filter == .attention {
                    section("Needs attention",
                            arrange(visible(model.attentionProjects), dropPinned: true))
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
            .navigationSplitViewColumnWidth(min: 220, ideal: 260)
            .navigationTitle("Polaris")
            .safeAreaInset(edge: .top) {
                Picker("", selection: $filter) {
                    Text("All").tag(SidebarFilter.all)
                    Text("Attention (\(visible(model.attentionProjects).count))")
                        .tag(SidebarFilter.attention)
                    Text("Active (\(visible(model.activeProjects).count))")
                        .tag(SidebarFilter.active)
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .padding(.horizontal, 8).padding(.vertical, 6)
                .background(.bar)
            }
            .searchable(text: $search, placement: .sidebar,
                        prompt: "Filter projects")
            .safeAreaInset(edge: .bottom) {
                HStack(spacing: 6) {
                    Circle()
                        .fill(model.streamConnected ? Color.green : Color.orange)
                        .frame(width: 7, height: 7)
                    Text(connectionStatus)
                        .font(.caption2).foregroundStyle(.secondary)
                    Spacer()
                }
                .padding(.horizontal, 10).padding(.vertical, 5)
                .background(.bar)
            }
            .toolbar {
                ToolbarItemGroup {
                    Button {
                        selection = nil
                    } label: {
                        Label("Overview", systemImage: "house")
                    }
                    .help("Overview / Home")
                    Button {
                        showPalette = true
                    } label: {
                        Label("Command palette", systemImage: "command")
                    }
                    .keyboardShortcut("k", modifiers: .command)
                    .help("Command palette (⌘K)")
                    Button {
                        showingAdd = true
                    } label: {
                        Label("Add Project", systemImage: "plus")
                    }
                    Menu {
                        Picker("Sort", selection: $sortRaw) {
                            Text("Name").tag("name")
                            Text("Recently active").tag("recent")
                        }
                    } label: {
                        Label("Sort", systemImage: "arrow.up.arrow.down")
                    }
                    .help("Sort: name or recently active")
                    Button {
                        showUsage = true
                    } label: {
                        Label("Usage", systemImage: "chart.bar")
                    }
                    .help("Claude usage across all projects")
                    Button {
                        showAgents = true
                    } label: {
                        Label("Agents", systemImage: "brain")
                    }
                    .help("Cross-project agent runs: queue, approve, kill")
                    Button {
                        showBrief = true
                    } label: {
                        Label("Directives", systemImage: "doc.text.magnifyingglass")
                    }
                    .help("Edit standing directives (polaris brief)")
                    Button {
                        showRunner = true
                    } label: {
                        Label("Runner", systemImage: "play.circle")
                    }
                    .help("Runner daemon control (polaris runner)")
                    Button {
                        showActivity = true
                    } label: {
                        Label("Activity", systemImage: "clock.arrow.circlepath")
                    }
                    .help("Cross-project activity timeline")
                    if !hidden.isEmpty {
                        Toggle(isOn: $showHidden) {
                            Label("Show hidden (\(hidden.count))",
                                  systemImage: showHidden ? "eye" : "eye.slash")
                        }
                    }
                }
            }
            .sheet(isPresented: $showingAdd) {
                AddProjectView(model: model)
            }
            .sheet(isPresented: $showPalette) {
                CommandPaletteView(model: model, selection: $selection)
            }
            .sheet(isPresented: $showUsage) {
                UsageView(model: model)
            }
            .sheet(isPresented: $showAgents) {
                AgentsView(model: model)
            }
            .sheet(isPresented: $showBrief) {
                BriefEditorView(model: model)
            }
            .sheet(isPresented: $showRunner) {
                RunnerPanelView(model: model)
            }
            .sheet(isPresented: $showActivity) {
                GlobalActivityView(model: model)
            }
            .alert("Remove \(removeTarget ?? "") from polaris?",
                   isPresented: Binding(get: { removeTarget != nil },
                                        set: { if !$0 { removeTarget = nil } })) {
                Button("Cancel", role: .cancel) { removeTarget = nil }
                Button("Remove", role: .destructive) {
                    if let t = removeTarget {
                        model.runCaptured(["remove", t], path: model.polarisPath,
                                          success: "Removed \(t)",
                                          failure: "Remove failed")
                    }
                    removeTarget = nil
                }
            } message: {
                Text("Deletes its registry entry. The in-repo polaris.toml is kept, so you can re-add it later. Won't stop any running job.")
            }
        } detail: {
            HStack(spacing: 0) {
                // Primary detail. Same shape as before; only the
                // wrapping HStack is new.
                if let name = selection,
                   let p = model.projects.first(where: { $0.name == name }) {
                    ProjectDetailView(project: p, model: model,
                                      chat: chatRegistry.chat(for: p.name),
                                      state: chatRegistry.viewState(for: p.name))
                        // No .id(p.name) — chat + per-project view state
                        // are registry-owned, so this view re-binds on a
                        // project switch instead of being torn down. The
                        // expensive ChatPaneView/LazyVStack stays mounted.
                } else {
                    OverviewView(model: model,
                                 chatRegistry: chatRegistry,
                                 connection: connectionStatus,
                                 onSelect: { selection = $0 },
                                 onAdd: { showingAdd = true },
                                 onPalette: { showPalette = true },
                                 onUsage: { showUsage = true })
                }

                // Secondary pane. Same ProjectDetailView, same chat
                // registry, just keyed differently. The close button
                // in the header is the explicit exit (matches the
                // sidebar's "Close second pane" right-click).
                if let sName = secondarySelection,
                   let sp = model.projects.first(where: { $0.name == sName }) {
                    Divider()
                    VStack(spacing: 0) {
                        HStack {
                            Text("Secondary: \(sName)")
                                .font(.caption)
                                .foregroundStyle(.secondary)
                            Spacer()
                            Button {
                                secondarySelection = nil
                            } label: {
                                Image(systemName: "xmark.circle.fill")
                            }
                            .buttonStyle(.borderless)
                            .help("Close second pane")
                        }
                        .padding(.horizontal, 8).padding(.vertical, 4)
                        .background(.bar)
                        ProjectDetailView(project: sp, model: model,
                                          chat: chatRegistry.chat(for: sp.name),
                                          state: chatRegistry.viewState(for: sp.name))
                    }
                    .frame(minWidth: 480)
                }
            }
        }
        .onAppear {
            // A visible window earns a Dock icon; the menubar stays
            // regardless. Reverted on disappear so the app returns to
            // its menubar-only (LSUIElement) baseline. Inert under
            // the snapshot harness, which renders off-screen and
            // doesn't want the app grabbing focus mid-render.
            if !isSnapshotting {
                NSApp.setActivationPolicy(.regular)
                NSApp.activate(ignoringOtherApps: true)
            }
            if selection == nil {
                // Restore the last project if it still exists, else
                // fall back to the attention-first default.
                if !lastProject.isEmpty,
                   model.projects.contains(where: { $0.name == lastProject }) {
                    selection = lastProject
                } else {
                    selection = model.attentionProjects.first?.name
                        ?? model.projects.first?.name
                }
            }
            // Seed the dock badge from current attention count;
            // onChange below catches subsequent deltas. Inert
            // under the snapshot harness (no Dock presence to label,
            // and touching NSApp.dockTile mid-snapshot aborts).
            if !isSnapshotting {
                NSApp.dockTile.badgeLabel =
                    model.attentionProjects.count > 0
                    ? "\(model.attentionProjects.count)" : nil
            }
        }
        .onChange(of: selection) { sel in
            if let sel { lastProject = sel }
        }
        .onChange(of: model.attentionProjects.count) { n in
            // Dock badge mirrors the menubar's attention count, so
            // the user can see at-a-glance "I have N projects
            // needing me" from anywhere on screen. Only meaningful
            // while the window is open (dock icon is present);
            // onDisappear clears it.
            if !isSnapshotting {
                NSApp.dockTile.badgeLabel = n > 0 ? "\(n)" : nil
            }
        }
        .onDisappear {
            // Snapshot path renders + tears down rapidly; skip the
            // dock/activation reset since the snapshot didn't set
            // them either.
            if !isSnapshotting {
                NSApp.setActivationPolicy(.accessory)
                NSApp.dockTile.badgeLabel = nil
            }
            // Window closed: stop every live chat so no orphan
            // `polaris chat` / claude processes outlive the window.
            chatRegistry.stopAll()
        }
        .overlay(alignment: .bottom) {
            if let t = model.toast {
                Text(t)
                    .font(.callout)
                    .padding(.horizontal, 14).padding(.vertical, 8)
                    .background(.regularMaterial, in: Capsule())
                    .overlay(Capsule().strokeBorder(.secondary.opacity(0.25)))
                    .padding(.bottom, 36)
                    .transition(.move(edge: .bottom).combined(with: .opacity))
            }
        }
        .animation(.easeInOut(duration: 0.2), value: model.toast)
    }

    @ViewBuilder
    private func section(_ title: String, _ projects: [PolarisProject]) -> some View {
        if !projects.isEmpty {
            Section(title) {
                ForEach(projects) { p in
                    ProjectRow(name: p.name, detail: rowDetail(p),
                               dotColor: statusColor(p))
                        .tag(p.name)
                        .contextMenu { rowMenu(p) }
                }
            }
        }
    }

    // rowDetail keeps the sidebar scannable: the colored dot already
    // says attention/active/quiet, so restating "checks passing" on
    // every quiet row is noise. Quiet rows show only a git note if
    // there is one; attention/active rows show the full summary
    // (which is genuinely informative there).
    private func rowDetail(_ p: PolarisProject) -> String {
        sidebarDetail(
            p,
            attention: model.attentionProjects.contains { $0.name == p.name },
            active: model.activeProjects.contains { $0.name == p.name })
    }

    // rowMenu is the per-project right-click menu - the same verbs the
    // detail tabs expose, one click away. Pure dispatch + local view
    // state, no logic in Swift.
    @ViewBuilder
    private func rowMenu(_ p: PolarisProject) -> some View {
        Button("Open in claude") {
            PolarisDispatch.open(polarisPath: model.polarisPath, project: p.name)
        }
        Button("Open in VS Code") {
            PolarisDispatch.openCode(polarisPath: model.polarisPath, project: p.name)
        }
        Button("Open Terminal") {
            PolarisDispatch.openTerminal(polarisPath: model.polarisPath, project: p.name)
        }
        Divider()
        Button("Dismiss") {
            PolarisDispatch.ack(polarisPath: model.polarisPath, project: p.name)
            model.flash("Dismissed \(p.name)")
        }
        Button("Snooze 24h") {
            PolarisDispatch.snooze(polarisPath: model.polarisPath,
                                   project: p.name, duration: "24h")
            model.flash("Snoozed \(p.name) 24h")
        }
        Divider()
        let isPinned = pinned.contains(p.name)
        Button(isPinned ? "Unpin" : "Pin to top") {
            setPinned(p.name, !isPinned)
            model.flash(isPinned ? "Unpinned \(p.name)" : "Pinned \(p.name)")
        }
        let isHidden = hidden.contains(p.name)
        Button(isHidden ? "Unhide from list" : "Hide from list") {
            setHidden(p.name, !isHidden)
            model.flash(isHidden ? "Unhid \(p.name)" : "Hid \(p.name)")
        }
        Divider()
        let isPrimary = selection == p.name
        let isSecondary = secondarySelection == p.name
        if !isPrimary && !isSecondary {
            Button("Open in second pane") {
                secondarySelection = p.name
            }
        } else if isSecondary {
            Button("Close second pane") {
                secondarySelection = nil
            }
        }
        Button("Remove from polaris…", role: .destructive) {
            removeTarget = p.name
        }
    }
}

// ProjectRow is one sidebar row - extracted so it has a single
// definition and the snapshot harness can render the sidebar
// accurately (the live NavigationSplitView sidebar renders white in
// off-screen capture). Pure: caller supplies the computed dot color
// and detail string.
struct ProjectRow: View {
    let name: String
    let detail: String
    let dotColor: Color

    var body: some View {
        HStack(spacing: 8) {
            Circle().fill(dotColor).frame(width: 7, height: 7)
            VStack(alignment: .leading, spacing: 1) {
                Text(name)
                if !detail.isEmpty {
                    Text(detail)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                }
            }
            Spacer()
        }
    }
}

struct ProjectDetailView: View {
    let project: PolarisProject
    @ObservedObject var model: PolarisModel

    enum Tab: String, CaseIterable {
        case chat = "Chat", files = "Files", search = "Search",
             log = "Log", activity = "Activity", history = "History",
             diff = "Diff", shell = "Shell",
             config = "Config", stats = "Stats",
             actions = "Actions"
    }
    // Bumped after Set up so the callout re-checks for the manifest.
    @State private var manifestRefresh = 0

    // Chat is PASSED DOWN to ChatPaneView but NOT @ObservedObject
    // here. Observing it at this level meant every streaming token
    // (even throttled to 120Hz) triggered a full ProjectDetailView
    // body re-eval — cascading through NavigationSplitView layout
    // for ALL tabs, not just chat. With 5 concurrent sessions that's
    // ~600 body evals/sec at the detail level, burning 100% CPU at
    // idle. Now only ChatPaneView and ChatTabDot observe the chat.
    let chat: PolarisChat
    // Per-project view state (tab/mode/model/effort/pick) ALSO owned
    // by ChatRegistry. Lifting it out of @State is what lets us drop
    // `.id(p.name)` on the call site — see ProjectViewState's header
    // for the freeze story under rapid project switching.
    @ObservedObject var state: ProjectViewState

    private var hasManifest: Bool {
        _ = manifestRefresh
        return !project.workingDir.isEmpty &&
            FileManager.default.fileExists(
                atPath: "\(project.workingDir)/polaris.toml")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                VStack(alignment: .leading) {
                    Text(project.name).font(.title2).bold()
                    Text(project.workingDir).font(.caption)
                        .foregroundStyle(.secondary).textSelection(.enabled)
                }
                Spacer()
            }
            .padding()

            if !hasManifest {
                HStack(spacing: 10) {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .foregroundStyle(.orange)
                    VStack(alignment: .leading, spacing: 1) {
                        Text("No polaris.toml in this project")
                            .font(.callout).bold()
                        Text("polaris can watch git/PRs but can't run its checks, longruns, or agents until it declares itself.")
                            .font(.caption).foregroundStyle(.secondary)
                    }
                    Spacer()
                    Button("Set up polaris.toml…") {
                        PolarisDispatch.setup(polarisPath: model.polarisPath,
                                              workingDir: project.workingDir)
                        model.flash("Scaffolded polaris.toml for \(project.name)")
                        manifestRefresh += 1
                        state.tab = .actions
                    }
                    .buttonStyle(.borderedProminent)
                }
                .padding(10)
                .background(Color.orange.opacity(0.12),
                            in: RoundedRectangle(cornerRadius: 8))
                .padding(.horizontal).padding(.bottom, 8)
            }

            if let checks = project.checkResults, !checks.isEmpty {
                HStack(spacing: 10) {
                    ForEach(checks, id: \.name) { c in
                        HStack(spacing: 4) {
                            Image(systemName: c.ok
                                  ? "checkmark.circle.fill"
                                  : "xmark.circle.fill")
                                .font(.caption)
                                .foregroundStyle(c.ok ? .green : .red)
                            Text(c.name).font(.caption)
                        }
                    }
                    Spacer()
                }
                .padding(.horizontal).padding(.bottom, 4)
            }

            ChatTabPicker(chat: chat, tab: $state.tab)
                .padding(.horizontal)

            Divider().padding(.top, 8)

            // Inner panes EXCEPT chat carry .id(project.name) so their
            // own per-project @State (PolarisLog reader, Activity feed,
            // Config editor, etc.) still resets on a project switch as
            // it used to under .id on this view. ChatPaneView deliberately
            // does NOT carry .id — it persists across project switches,
            // re-binding to the registry's chat/state for the new project
            // instead of being torn down. That's the freeze fix.
            switch state.tab {
            case .chat:
                ChatPaneView(project: project.name, model: model,
                             chat: chat, mode: $state.chatMode,
                             chatModel: $state.chatModel,
                             chatEffort: $state.chatEffort,
                             pick: $state.chatPick)
            case .files:
                FilesPaneView(project: project.name,
                              workingDir: project.workingDir, model: model)
                    .id(project.name)
            case .search:
                SearchPaneView(project: project.name,
                              workingDir: project.workingDir, model: model)
                    .id(project.name)
            case .log:
                LogPaneView(project: project.name, model: model)
                    .id(project.name)
            case .activity:
                ActivityPaneView(project: project.name, model: model)
                    .id(project.name)
            case .config:
                ConfigPaneView(project: project.name,
                               workingDir: project.workingDir, model: model)
                    .id(project.name)
            case .stats:
                StatsPaneView(project: project.name, model: model)
                    .id(project.name)
            case .history:
                HistoryPaneView(project: project.name, model: model) { sessionID in
                    state.chatPick = .resume(sessionID)
                    state.tab = .chat
                }
                .id(project.name)
            case .diff:
                DiffPaneView(project: project.name,
                             workingDir: project.workingDir, model: model)
                    .id(project.name)
            case .shell:
                ShellPaneView(project: project.name,
                              workingDir: project.workingDir, model: model)
                    .id(project.name)
            case .actions:
                ActionsPaneView(project: project.name,
                                workingDir: project.workingDir,
                                agent: project.agent, model: model)
                    .id(project.name)
            }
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
enum ChatModePrefs {
    static let all = ["default", "plan", "acceptEdits", "dontAsk", "bypassPermissions"]
    static let defaultKey = "polaris.defaultChatMode"
    private static func key(_ p: String) -> String { "polaris.chatMode.\(p)" }

    static var defaultMode: String {
        let m = UserDefaults.standard.string(forKey: defaultKey) ?? "default"
        return all.contains(m) ? m : "default"
    }
    static func mode(for project: String) -> String {
        if let m = UserDefaults.standard.string(forKey: key(project)),
           all.contains(m) { return m }
        return defaultMode
    }
    static func setMode(_ m: String, for project: String) {
        UserDefaults.standard.set(m, forKey: key(project))
    }
}

// ChatAppearancePrefs: GLOBAL chat look (not per-project). The
// default is deliberately simple - solid iMessage-style blue sent
// bubbles - with optional advanced color/font/size knobs surfaced in
// Settings for users who want them.
enum ChatAppearancePrefs {
    static let bubbleColors = ["Blue", "Green", "Indigo", "Purple",
                               "Pink", "Teal", "Orange", "Gray", "Accent"]
    static let fontDesigns = ["System", "Rounded", "Monospaced", "Serif"]
    static let fontSizes = ["Small", "Medium", "Large"]

    static let colorKey = "polaris.chatBubbleColor"
    static let designKey = "polaris.chatFontDesign"
    static let sizeKey = "polaris.chatFontSize"

    static func color(_ name: String) -> Color {
        switch name {
        case "Green": return .green
        case "Indigo": return .indigo
        case "Purple": return .purple
        case "Pink": return .pink
        case "Teal": return .teal
        case "Orange": return .orange
        case "Gray": return .gray
        case "Accent": return .accentColor
        default: return .blue // simple, fixed default (not the app accent)
        }
    }
    static func design(_ name: String) -> Font.Design {
        switch name {
        case "Rounded": return .rounded
        case "Monospaced": return .monospaced
        case "Serif": return .serif
        default: return .default
        }
    }
    static func size(_ name: String) -> CGFloat {
        switch name {
        case "Small": return 12
        case "Large": return 17
        default: return 14 // ~.body
        }
    }
}

// ChatDraftPrefs persists the unsent composer text PER PROJECT.
// SwiftUI recreates ChatPaneView on every tab switch and recreates
// ProjectDetailView on every project switch (.id(p.name)), so a
// typed-but-unsent message held in transient @State was silently
// destroyed with no transcript to recover it from. Persisting it
// (UserDefaults, like the other per-project chat prefs) keeps it
// across tab/project switches and app relaunch.
enum ChatDraftPrefs {
    private static func key(_ p: String) -> String { "polaris.chatDraft.\(p)" }
    static func draft(for project: String) -> String {
        UserDefaults.standard.string(forKey: key(project)) ?? ""
    }
    static func setDraft(_ s: String, for project: String) {
        let k = key(project)
        if s.isEmpty { UserDefaults.standard.removeObject(forKey: k) }
        else { UserDefaults.standard.set(s, forKey: k) }
    }
}

// ChatPickPrefs persists which session a project's Chat tab is
// driving (auto / fresh / resume <id>) PER PROJECT. Without this,
// closing the window or navigating to another project + back reset
// chatPick to .auto, so a deliberately-picked older session would
// silently switch to "@latest" on next open. Serialized as a flat
// string so it lives in UserDefaults next to the other per-project
// chat prefs.
//
//   ""              -> .auto
//   "fresh"         -> .fresh
//   "resume:<id>"   -> .resume(<id>)
enum ChatPickPrefs {
    private static func key(_ p: String) -> String { "polaris.chatPick.\(p)" }

    static func pick(for project: String) -> SessionPick {
        guard let raw = UserDefaults.standard.string(forKey: key(project)),
              !raw.isEmpty else { return .auto }
        if raw == "fresh" { return .fresh }
        if raw.hasPrefix("resume:") {
            return .resume(String(raw.dropFirst("resume:".count)))
        }
        return .auto
    }

    static func setPick(_ p: SessionPick, for project: String) {
        let k = key(project)
        switch p {
        case .auto:
            UserDefaults.standard.removeObject(forKey: k)
        case .fresh:
            UserDefaults.standard.set("fresh", forKey: k)
        case .resume(let id):
            UserDefaults.standard.set("resume:" + id, forKey: k)
        }
    }
}

// ChatModelPrefs / ChatEffortPrefs mirror ChatModePrefs for the
// claude --model and --effort selections: per-project choice,
// global default fallback, "default" = let claude decide.
enum ChatModelPrefs {
    static let all = ["default", "opus", "sonnet", "haiku"]
    static let defaultKey = "polaris.defaultChatModel"
    private static func key(_ p: String) -> String { "polaris.chatModel.\(p)" }
    static var defaultModel: String {
        let m = UserDefaults.standard.string(forKey: defaultKey) ?? "default"
        return all.contains(m) ? m : "default"
    }
    static func model(for project: String) -> String {
        if let m = UserDefaults.standard.string(forKey: key(project)),
           all.contains(m) { return m }
        return defaultModel
    }
    static func setModel(_ m: String, for project: String) {
        UserDefaults.standard.set(m, forKey: key(project))
    }
}

enum ChatEffortPrefs {
    static let all = ["default", "low", "medium", "high"]
    static let defaultKey = "polaris.defaultChatEffort"
    private static func key(_ p: String) -> String { "polaris.chatEffort.\(p)" }
    static var defaultEffort: String {
        let e = UserDefaults.standard.string(forKey: defaultKey) ?? "default"
        return all.contains(e) ? e : "default"
    }
    static func effort(for project: String) -> String {
        if let e = UserDefaults.standard.string(forKey: key(project)),
           all.contains(e) { return e }
        return defaultEffort
    }
    static func setEffort(_ e: String, for project: String) {
        UserDefaults.standard.set(e, forKey: key(project))
    }
}

// Which conversation the Chat tab drives. Lives in ProjectDetailView
// (which persists across tab switches) so the selection - and the
// live session - survive leaving and returning to the Chat tab.
// .auto = "not chosen yet": resolve to the project's most recently
// modified session (or fresh if it has none). .fresh / .resume are
// explicit user choices that override the default.
enum SessionPick: Equatable { case auto, fresh, resume(String) }
// (LastSession removed: .auto -> "@latest" resolves the most-recent
// session server-side by mtime - that already restores "the last
// conversation" across app restarts, and keeps chatKey stable so a
// project round-trip reattaches the live chat.)

// Per-project view state (tab choice, chat mode/model/effort, picked
// session). Owned by ChatRegistry — survives ProjectDetailView being
// re-bound to a different project, so the expensive ChatPaneView no
// longer needs `.id(p.name)` to scope its state. The previous .id-
// driven teardown rebuilt the LazyVStack + 30-markdown-bubble subtree
// (and its sibling pane, when split) on EVERY project switch; during
// rapid switching + an active streaming turn that flooded the main-
// thread layout queue and presented as a frozen window.
//
// didSet observers persist each change back to UserDefaults. Swift
// guarantees didSet does NOT fire during init's initial assignment, so
// the registry-init reads in init() don't write-back-loop.
@MainActor
final class ProjectViewState: ObservableObject {
    let project: String
    @Published var tab: ProjectDetailView.Tab {
        didSet { UserDefaults.standard.set(tab.rawValue, forKey: "polaris.lastTab") }
    }
    @Published var chatMode: String {
        didSet { ChatModePrefs.setMode(chatMode, for: project) }
    }
    @Published var chatModel: String {
        didSet { ChatModelPrefs.setModel(chatModel, for: project) }
    }
    @Published var chatEffort: String {
        didSet { ChatEffortPrefs.setEffort(chatEffort, for: project) }
    }
    @Published var chatPick: SessionPick {
        didSet { ChatPickPrefs.setPick(chatPick, for: project) }
    }

    init(project: String) {
        self.project = project
        // Global "last tab opened" seeds a first visit. Per-project tab
        // memory after that lives here.
        let last = UserDefaults.standard.string(forKey: "polaris.lastTab")
        self.tab = ProjectDetailView.Tab(rawValue: last ?? "") ?? .chat
        self.chatMode = ChatModePrefs.mode(for: project)
        self.chatModel = ChatModelPrefs.model(for: project)
        self.chatEffort = ChatEffortPrefs.effort(for: project)
        self.chatPick = ChatPickPrefs.pick(for: project)
    }
}

struct ChatPaneView: View {
    let project: String
    @ObservedObject var model: PolarisModel
    // chat is owned by ProjectDetailView (persists across tab
    // switches); the view is recreated on every tab toggle but the
    // session + transcript are not.
    @ObservedObject var chat: PolarisChat
    @Binding var mode: String
    @Binding var chatModel: String
    @Binding var chatEffort: String
    @Binding var pick: SessionPick

    // Global chat-appearance prefs (Settings). @AppStorage so the
    // bubbles re-render the instant a pref changes.
    @AppStorage(ChatAppearancePrefs.colorKey) private var bubbleColorName = "Blue"
    @AppStorage(ChatAppearancePrefs.designKey) private var fontDesignName = "System"
    @AppStorage(ChatAppearancePrefs.sizeKey) private var fontSizeName = "Medium"

    @State private var draft = ""
    @State private var draftSaveTask: Task<Void, Never>?
    // Tracks the project this view's @State was loaded for. With the
    // freeze fix, ChatPaneView persists across project switches (no
    // more `.id(p.name)`) instead of being torn down. So per-project
    // @State (draft text, showAllHistory toggle, expanded tool rows)
    // has to be migrated by hand when `project` changes. This anchor
    // is the OLD project — captured here so we can flush its unsent
    // draft synchronously before swapping in the new project's state.
    @State private var loadedProject: String = ""
    // pendingImages now lives on `chat` (the per-project model that
    // outlives this view) so an async drop/paste completion can't be
    // lost on a tab switch. Accessed as chat.pendingImages below.
    @State private var sessions: [PolarisSessions.SessionInfo] = []
    // Which tool rows are expanded (by message id) - collapsed by
    // default so big tool output never floods the transcript.
    @State private var expandedTools: Set<UUID> = []
    // showAllHistory clamps the rendered historical buffer to the
    // last historyVisibleCap by default; user can click the banner
    // to expand. Resets per project visit -- "show all" is a
    // deliberate per-conversation action, not a global preference.
    @State private var showAllHistory = false
    private let historyVisibleCap = 30
    // displayedMessages is the slice we actually paint. Live messages
    // ALWAYS render in full; only the historical PREFIX is clamped.
    // SwiftUI lays out everything in the ForEach (the LazyVStack's
    // scrollTo-to-last forces top-to-bottom), so cutting the count
    // is what wins the perf -- not lazy realization.
    private var hiddenHistoryCount: Int {
        if showAllHistory { return 0 }
        let histCount = chat.messages.prefix(while: { $0.historical }).count
        return max(0, histCount - historyVisibleCap)
    }
    private var displayedMessages: [PolarisChat.ChatMessage] {
        if hiddenHistoryCount == 0 { return chat.messages }
        return Array(chat.messages.dropFirst(hiddenHistoryCount))
    }

    private let modes = ChatModePrefs.all
    private let models = ChatModelPrefs.all
    private let efforts = ChatEffortPrefs.all

    private var effectiveResume: String? {
        switch pick {
        case .fresh: return nil
        case .resume(let id): return id
        case .auto:
            // "@latest": the proxy resolves the project's newest
            // session cheaply (file mtime, no parse) so chat starts
            // immediately - instead of blocking here on a full
            // session-list scan just to learn the recent id.
            return "@latest"
        }
    }

    private var sessionLabel: String {
        switch pick {
        case .auto: return "Most recent"
        case .fresh: return "New conversation"
        case .resume(let id): return "Session " + id.prefix(8)
        }
    }

    // Identity of the conversation this pane drives. Must be
    // REPRODUCIBLE across re-binds so the start task reattaches to
    // the registry's live chat instead of restarting it: every
    // component is either constant (project), persisted per-project
    // (mode/model/effort), or a stable default (pick=.auto ->
    // "@latest"). Used to be hashed with a `seeded` bool to suppress
    // the pre-seeding transient default; now mode/model/effort/pick
    // arrive pre-seeded from ProjectViewState (registry-init reads
    // from prefs), so the gate is gone.
    private var chatKey: String {
        "\(project)|\(effectiveResume ?? "")|\(mode)|\(chatModel)|\(chatEffort)"
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                Text("Mode").font(.caption).foregroundStyle(.secondary)
                Picker("Mode", selection: $mode) {
                    ForEach(modes, id: \.self) { Text($0).tag($0) }
                }
                .pickerStyle(.menu).fixedSize().labelsHidden()
                .help("claude permission mode")
                Text("Model").font(.caption).foregroundStyle(.secondary)
                Picker("Model", selection: $chatModel) {
                    ForEach(models, id: \.self) { Text($0).tag($0) }
                }
                .pickerStyle(.menu).fixedSize().labelsHidden()
                .help("claude --model")
                Text("Effort").font(.caption).foregroundStyle(.secondary)
                Picker("Effort", selection: $chatEffort) {
                    ForEach(efforts, id: \.self) { Text($0).tag($0) }
                }
                .pickerStyle(.menu).fixedSize().labelsHidden()
                .help("claude --effort")
                Menu {
                    Button("New conversation") {
                        pick = .fresh
                    }
                    if !sessions.isEmpty {
                        Divider()
                        Section("Resume a session") {
                            ForEach(sessions) { s in
                                Button {
                                    pick = .resume(s.id)
                                } label: {
                                    // displayTitle is the ai-title or
                                    // first-user-message snippet from
                                    // claude (falls back to id prefix).
                                    // Adds the time + msg count below
                                    // as the disambiguator.
                                    Text("\(s.displayTitle)  ·  \(s.lastActivity.prefix(16))  ·  \(s.messages) msgs")
                                }
                            }
                        }
                    }
                } label: {
                    Label(sessionLabel, systemImage: "bubble.left.and.bubble.right")
                }
                .fixedSize()
                if let sid = chat.sessionID, !sid.isEmpty {
                    Text(sid.prefix(8))
                        .font(.caption.monospaced())
                        .foregroundStyle(.secondary)
                        .textSelection(.enabled)
                        .help("Claude session \(sid)")
                }
                Spacer()
                if chat.costUSD > 0 {
                    Text(String(format: "$%.4f", chat.costUSD))
                        .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                }
                if chat.busy || chat.connected {
                    Button("Stop") { chat.stop() }
                        .help("End this Claude session")
                }
                Circle()
                    .fill(chat.connected ? Color.green : Color.secondary)
                    .frame(width: 8, height: 8)
            }
            .padding(8)

            if let err = chat.lastError {
                Text(err).font(.caption).foregroundStyle(.red)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 8)
            } else if let n = chat.notice {
                Text(n).font(.caption).foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 8)
            }

            // Live headroom from claude's own rate_limit_event.
            // Only shown when actionable (overage or rate-limited).
            // The normal "allowed, no overage" state is silent — no
            // point showing "5-hour limit" when everything is fine.
            if let rl = chat.rateLimit,
               rl.status.lowercased() != "allowed" || rl.overage {
                let limited = rl.status.lowercased() != "allowed"
                let window = rl.type == "five_hour" ? "5-hour limit"
                    : (rl.type.isEmpty ? "usage limit" : rl.type)
                let resetStr: String = rl.resetsAt.map {
                    let f = DateFormatter()
                    f.timeStyle = .short; f.dateStyle = .none
                    return " · resets \(f.string(from: $0))"
                } ?? ""
                HStack(spacing: 6) {
                    Image(systemName: limited ? "exclamationmark.triangle.fill"
                          : "bolt.fill")
                    Text(limited ? "rate limited\(resetStr)"
                         : "on overage · \(window)\(resetStr)")
                }
                .font(.caption)
                .foregroundStyle(limited ? .red : .orange)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 8)
            }

            if let proj = model.projects.first(where: { $0.name == project }),
               proj.vscodeOpen == true {
                HStack(spacing: 6) {
                    Image(systemName: "chevron.left.forwardslash.chevron.right")
                    Text("Open in VS Code. A Claude session there may edit the same files.")
                    Spacer()
                    Button("View sessions") {
                        pick = .auto
                    }
                    .font(.caption)
                }
                .font(.caption)
                .foregroundStyle(.secondary)
                .padding(.horizontal, 8).padding(.vertical, 4)
                .background(Color.blue.opacity(0.08))
            }

            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 10) {
                        // Earlier-history expander: rendering 150
                        // historical messages on initial load was the
                        // user's "still laggy for certain projects"
                        // complaint. Clamp to last N visible by
                        // default; the rest are one click away. claude
                        // still has full server-side context.
                        if hiddenHistoryCount > 0 {
                            Button {
                                showAllHistory = true
                            } label: {
                                Label("Show \(hiddenHistoryCount) earlier message\(hiddenHistoryCount == 1 ? "" : "s")",
                                      systemImage: "arrow.up")
                                    .font(.caption)
                                    .frame(maxWidth: .infinity)
                                    .padding(.vertical, 6)
                            }
                            .buttonStyle(.borderless)
                            .foregroundStyle(.secondary)
                        }
                        ForEach(Array(displayedMessages.enumerated()), id: \.element.id) { idx, m in
                            if m.role == "tool" {
                                toolRow(m).id(m.id)
                            } else {
                                bubble(role: m.role, text: m.text,
                                       historical: m.historical,
                                       timestamp: m.timestamp,
                                       queued: m.queued).id(m.id)
                            }
                            if m.historical,
                               idx + 1 < displayedMessages.count,
                               !displayedMessages[idx + 1].historical {
                                Label("resumed session - earlier messages above",
                                      systemImage: "arrow.uturn.backward")
                                    .font(.caption2)
                                    .foregroundStyle(.secondary)
                                    .frame(maxWidth: .infinity)
                                    .padding(.vertical, 4)
                            }
                        }
                        if !chat.thinking.isEmpty {
                            // Live reasoning - distinct dimmed/italic
                            // block so the user plainly sees the command
                            // IS being processed (not the final answer).
                            VStack(alignment: .leading, spacing: 4) {
                                Label("thinking", systemImage: "brain")
                                    .font(.caption2)
                                    .foregroundStyle(.secondary)
                                Text(chat.thinking)
                                    .font(.caption).italic()
                                    .foregroundStyle(.secondary)
                                    .textSelection(.enabled)
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(10)
                            .background(Color.secondary.opacity(0.08))
                            .clipShape(RoundedRectangle(cornerRadius: 10))
                            .id("thinking")
                        }
                        if !chat.streaming.isEmpty {
                            bubble(role: "assistant", text: chat.streaming,
                                   historical: false,
                                   timestamp: nil, queued: false).id("streaming")
                        }
                        // The in-list "thinking" indicator was moved
                        // out to the composer area (see below the
                        // ScrollView), where it's always visible.
                    }
                    .padding(12)
                }
                .onChange(of: chat.messages.count) { _ in
                    // History now arrives as ONE batch (PolarisChat
                    // buffers it until "ready"), so this fires once.
                    // Defer the scroll a tick so the LazyVStack has
                    // laid out the new rows - otherwise it lands short
                    // and visibly corrects (the "awkward jump").
                    let id = chat.messages.last?.id
                    DispatchQueue.main.async {
                        proxy.scrollTo(id, anchor: .bottom)
                    }
                }
                .onChange(of: chat.streaming) { _ in
                    proxy.scrollTo("streaming", anchor: .bottom)
                }
                .onChange(of: chat.thinking) { _ in
                    proxy.scrollTo("thinking", anchor: .bottom)
                }
                .onChange(of: chat.busy) { _ in
                    // Defer a tick: the "thinking" row is added in the
                    // same state mutation, so a synchronous scrollTo
                    // would target a not-yet-realized LazyVStack row and
                    // no-op (same lesson as the messages.count scroll).
                    guard chat.busy else { return }
                    DispatchQueue.main.async {
                        proxy.scrollTo("thinking", anchor: .bottom)
                    }
                }
                .onAppear {
                    // Returning to the Chat tab with a loaded
                    // transcript: jump straight to the newest message
                    // (after layout, so it lands exactly at bottom).
                    let id = chat.messages.last?.id
                    DispatchQueue.main.async {
                        proxy.scrollTo(id, anchor: .bottom)
                    }
                }
                .overlay {
                    // Initial load: spawn + connect + (on resume) replay
                    // the transcript. Covers the otherwise-blank pane
                    // until the proxy's `ready` boundary.
                    if chat.loading && chat.messages.isEmpty
                        && chat.streaming.isEmpty {
                        VStack(spacing: 10) {
                            ProgressView()
                            Text(effectiveResume == nil
                                 ? "Starting Claude…"
                                 : "Loading conversation…")
                                .font(.callout)
                                .foregroundStyle(.secondary)
                        }
                    }
                }
            }

            Divider()
            if let pc = chat.pendingConfirm {
                // A gated tool is waiting on the user. Deny is the safe
                // choice: Esc denies; Allow is click-only (no Return
                // binding) so a reflexive keypress can't auto-approve.
                // The Go proxy fails closed on its own timeout if the
                // window never answers.
                VStack(alignment: .leading, spacing: 6) {
                    HStack(spacing: 6) {
                        Image(systemName: "hand.raised.fill")
                            .foregroundStyle(.orange)
                        Text("Allow \(pc.tool)?")
                            .font(.system(size: 12, weight: .semibold))
                        Spacer()
                    }
                    if !pc.preview.isEmpty {
                        Text(pc.preview)
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundStyle(.secondary)
                            .lineLimit(3)
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    HStack {
                        Spacer()
                        Button("Deny") { chat.decide(pc.id, allow: false) }
                            .keyboardShortcut(.cancelAction)
                        Button("Allow") { chat.decide(pc.id, allow: true) }
                    }
                }
                .padding(10)
                .background(Color.orange.opacity(0.08))
                .overlay(RoundedRectangle(cornerRadius: 8)
                    .stroke(Color.orange.opacity(0.4)))
                .padding(.horizontal, 8).padding(.top, 6)
            }
            if !chat.pendingImages.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 8) {
                        ForEach(Array(chat.pendingImages.enumerated()),
                                id: \.offset) { idx, b64 in
                            if let data = Data(base64Encoded: b64),
                               let img = NSImage(data: data) {
                                ZStack(alignment: .topTrailing) {
                                    Image(nsImage: img)
                                        .resizable().scaledToFill()
                                        .frame(width: 56, height: 56)
                                        .clipShape(RoundedRectangle(cornerRadius: 6))
                                    Button {
                                        chat.pendingImages.remove(at: idx)
                                    } label: {
                                        Image(systemName: "xmark.circle.fill")
                                            .font(.caption)
                                    }
                                    .buttonStyle(.plain)
                                    .offset(x: 4, y: -4)
                                }
                            }
                        }
                        Text("\(chat.pendingImages.count) image\(chat.pendingImages.count == 1 ? "" : "s")")
                            .font(.caption).foregroundStyle(.secondary)
                        Button("Clear all") { chat.pendingImages.removeAll() }
                            .font(.caption)
                    }
                    .padding(.horizontal, 8)
                }
                .padding(.top, 6)
            }
            // Always-visible 'claude is replying' indicator. The
            // version that lived at the bottom of the LazyVStack was
            // OFTEN OFF-SCREEN after a send (the auto-scroll to the
            // just-sent user bubble parks the viewport above it), so
            // the user perceived dead air. Anchoring it to the
            // composer instead means it's visible the instant
            // chat.busy flips, regardless of scroll position.
            //
            // Render UNCONDITIONALLY and toggle opacity instead of
            // gating with `if`. The `if` form added/removed a child of
            // the outer VStack on every busy flip, which forced the
            // ScrollView (and, with the secondary pane open, the
            // sibling ProjectDetailView) to re-measure on every turn
            // boundary. Under rapid project-switching + a streaming
            // turn the main-thread layout queue could fall behind
            // unboundedly and the window appeared frozen. Keeping the
            // tree shape constant is the standard SwiftUI fix.
            HStack(spacing: 6) {
                ProgressView().controlSize(.small)
                Text("claude is replying…")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                Spacer()
            }
            .padding(.horizontal, 8)
            .padding(.top, 6)
            .opacity(chat.busy && chat.streaming.isEmpty
                     && chat.thinking.isEmpty ? 1 : 0)
            .allowsHitTesting(false)
            HStack(spacing: 8) {
                Button {
                    attachImage()
                } label: {
                    Image(systemName: "paperclip")
                }
                .help("Attach an image — clipboard image if there is one, else pick a file. You can also drag image files onto the chat or paste (⌘V).")
                TextField("Message \(project)…", text: $draft, axis: .vertical)
                    .textFieldStyle(.roundedBorder)
                    .lineLimit(1...5)
                    .onSubmit(submit)
                    .disabled(chat.pendingConfirm != nil)
                Button(action: submit) {
                    Image(systemName: "paperplane.fill")
                }
                .keyboardShortcut(.return, modifiers: .command)
                .disabled((draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                           && chat.pendingImages.isEmpty) || !chat.connected
                          || chat.pendingConfirm != nil)
            }
            .padding(8)
        }
        // Finder drag-drop: drop image files anywhere on the chat
        // pane -> attached (non-image files ignored). Uses AppKit
        // NSItemProvider via .onDrop, NOT .dropDestination(for:
        // URL.self) - the latter does not reliably receive Finder
        // file drops (Finder delivers public.file-url / file
        // promises that the URL Transferable path drops). Item loads
        // run on a background queue; @State is mutated on main only.
        .onDrop(of: [.fileURL, .image], isTargeted: nil) { providers in
            handleChatDrop(providers)
        }
        // ⌘V / Edit>Paste: pull image(s) off the clipboard. Best-
        // effort - a focused TextField consumes ⌘V for text, so the
        // paperclip button stays the reliable clipboard route and
        // drag-drop the reliable drop route.
        .onPasteCommand(of: [UTType.image, UTType.fileURL]) { _ in
            _ = addClipboardImages()
        }
        .task(id: chatKey) {
            // Reattach, don't restart: the chat is owned by
            // ChatRegistry and survives tab AND project switches. If
            // it's already the same conversation running, leave it
            // (that teardown is what dropped messages). Restart only
            // on a real change (mode / model / effort / picked
            // session / New). mode/model/effort/pick now arrive
            // pre-seeded from ProjectViewState's init, so there's no
            // transient-default phase to gate against.
            if chat.controlKey == chatKey && chat.everStarted
                && chat.isRunning { return }
            chat.stop()
            chat.controlKey = chatKey
            chat.start(polarisPath: model.polarisPath, project: project,
                       mode: mode, resume: effectiveResume,
                       model: chatModel, effort: chatEffort)
        }
        .task(id: project) {
            // Picker menu only - no longer on the chat-start path, so
            // a slow full session scan never delays opening a chat.
            sessions = await PolarisSessions.list(
                polarisPath: model.polarisPath, project: project)
        }
        // Persistence of mode/chatModel/chatEffort/chatPick to
        // UserDefaults now lives in ProjectViewState's didSet
        // observers (set there because it co-locates per-project view
        // state with its persistence). The .onChange writes that used
        // to live here are gone — double-writing the same value to
        // UserDefaults is harmless but redundant.
        // Restore the per-project draft when this view (re)appears OR
        // when the project changes (this view used to be recreated per
        // project via .id; now it persists across switches, so we have
        // to migrate the per-project @State by hand). Persist DEBOUNCED
        // (~400ms) instead of per-keystroke so typing doesn't hammer
        // UserDefaults on the chat actor; flush immediately on a
        // project swap (and on disappear) so a switch can't lose it.
        .onAppear {
            if loadedProject != project {
                draft = ChatDraftPrefs.draft(for: project)
                loadedProject = project
            }
        }
        .onChange(of: project) { newProject in
            // Flush the OLD project's debounced draft synchronously
            // before swapping, then load the new project's draft and
            // reset the transient per-conversation UI state. Tool-row
            // expansion is keyed by message UUID, which won't collide
            // across projects, so leaving expandedTools intact is safe
            // — but clear it anyway to match the pre-freeze behavior
            // (each project visit starts with collapsed tools).
            draftSaveTask?.cancel()
            if !loadedProject.isEmpty {
                ChatDraftPrefs.setDraft(draft, for: loadedProject)
            }
            draft = ChatDraftPrefs.draft(for: newProject)
            showAllHistory = false
            expandedTools.removeAll()
            loadedProject = newProject
        }
        .onChange(of: draft) { v in
            draftSaveTask?.cancel()
            draftSaveTask = Task { [project] in
                try? await Task.sleep(nanoseconds: 400_000_000)
                if Task.isCancelled { return }
                ChatDraftPrefs.setDraft(v, for: project)
            }
        }
        .onDisappear {
            draftSaveTask?.cancel()
            ChatDraftPrefs.setDraft(draft, for: project)
        }
    }

    private func submit() {
        let text = draft.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty || !chat.pendingImages.isEmpty else { return }
        chat.send(text, images: chat.pendingImages)
        draft = ""
        // Clear the persisted draft synchronously: a crash/quit right
        // after sending must not resurrect the just-sent text.
        draftSaveTask?.cancel()
        ChatDraftPrefs.setDraft("", for: project)
        chat.pendingImages.removeAll()
    }

    // handleChatDrop is the Finder/app drop entry point. NSItemProvider
    // loads are async on a background queue, so every @State mutation
    // (addImages / pendingImages) is hopped to the main actor.
    //
    // Image-ness is decided SYNCHRONOUSLY (registeredContentTypes /
    // canLoadObject(NSImage)) before `accepted` is set, so the OS
    // accept-vs-reject cursor is honest: image files & in-app image
    // drags accept; folders, PDFs, text, etc. reject (their registered
    // UTIs - public.folder/com.adobe.pdf/public.plain-text - do not
    // conform to .image). Conservative edge: a Finder image delivered
    // ONLY as public.file-url with no concrete type would also reject
    // (under-accept), which is the honest failure direction - never
    // accept-then-silently-drop. addImages is a second image-only guard.
    private func providerIsImage(_ p: NSItemProvider) -> Bool {
        if p.registeredContentTypes.contains(where: { $0.conforms(to: .image) }) {
            return true
        }
        return p.canLoadObject(ofClass: NSImage.self)
    }

    private func handleChatDrop(_ providers: [NSItemProvider]) -> Bool {
        var accepted = false
        for p in providers where providerIsImage(p) {
            accepted = true
            if p.canLoadObject(ofClass: URL.self) {
                _ = p.loadObject(ofClass: URL.self) { url, _ in
                    guard let url, url.isFileURL else { return }
                    DispatchQueue.main.async { _ = addImages(from: [url]) }
                }
            } else if p.canLoadObject(ofClass: NSImage.self) {
                _ = p.loadObject(ofClass: NSImage.self) { obj, _ in
                    guard let img = obj as? NSImage,
                          let b64 = Self.pngBase64(img) else { return }
                    DispatchQueue.main.async { chat.pendingImages.append(b64) }
                }
            }
        }
        return accepted
    }

    // attachImage grabs an image off the clipboard if present, else
    // opens a file picker; encodes it to base64 PNG for the next send.
    // addImages appends every loadable IMAGE among `urls` (non-image
    // files are silently skipped - chat attachments are image-only,
    // see claudeUserMessage). Shared by the file picker and Finder
    // drag-drop. Returns how many it added.
    @discardableResult
    private func addImages(from urls: [URL]) -> Int {
        var n = 0
        for url in urls {
            if let img = NSImage(contentsOf: url),
               let b64 = Self.pngBase64(img) {
                chat.pendingImages.append(b64)
                n += 1
            }
        }
        return n
    }

    // addClipboardImages appends image OBJECTS on the general
    // pasteboard (a copied screenshot) plus any image FILE urls on it.
    // Shared by the paperclip button and the ⌘V paste command.
    @discardableResult
    private func addClipboardImages() -> Bool {
        let pb = NSPasteboard.general
        var added = false
        if let imgs = pb.readObjects(
            forClasses: [NSImage.self], options: nil) as? [NSImage] {
            for img in imgs {
                if let b64 = Self.pngBase64(img) {
                    chat.pendingImages.append(b64)
                    added = true
                }
            }
        }
        if let urls = pb.readObjects(
            forClasses: [NSURL.self], options: nil) as? [URL],
            addImages(from: urls) > 0 {
            added = true
        }
        return added
    }

    private func attachImage() {
        if addClipboardImages() { return }
        let panel = NSOpenPanel()
        panel.canChooseFiles = true
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = true
        panel.allowedContentTypes = [.png, .jpeg, .tiff, .gif, .image]
        if panel.runModal() == .OK {
            addImages(from: panel.urls)
        }
    }

    private static func pngBase64(_ image: NSImage) -> String? {
        guard let tiff = image.tiffRepresentation,
              let rep = NSBitmapImageRep(data: tiff),
              let png = rep.representation(using: .png, properties: [:])
        else { return nil }
        return png.base64EncodedString()
    }

    // A resolved tool call: a compact header (name + input preview +
    // status) that expands to the result. Collapsed by default so a
    // huge tool output never floods the pane (the Go side already
    // caps the body; "expand" reveals up to that cap).
    @ViewBuilder
    private func toolRow(_ m: PolarisChat.ChatMessage) -> some View {
        let expanded = expandedTools.contains(m.id)
        let hasResult = m.toolResult != nil
        VStack(alignment: .leading, spacing: 4) {
            Button {
                if expanded { expandedTools.remove(m.id) }
                else { expandedTools.insert(m.id) }
            } label: {
                HStack(spacing: 6) {
                    Image(systemName: "gearshape.2")
                        .font(.caption).foregroundStyle(.secondary)
                    Text(m.toolName)
                        .font(.system(size: 12, weight: .semibold))
                    if !m.toolInput.isEmpty {
                        Text(m.toolInput)
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundStyle(.secondary)
                            .lineLimit(1).truncationMode(.middle)
                    }
                    Spacer()
                    if hasResult {
                        Image(systemName: m.toolError
                              ? "xmark.circle.fill" : "checkmark.circle")
                            .foregroundStyle(m.toolError ? .red : .green)
                            .font(.caption)
                    } else {
                        ProgressView().controlSize(.mini)
                    }
                    Image(systemName: expanded ? "chevron.down" : "chevron.right")
                        .font(.caption2).foregroundStyle(.secondary)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            if expanded, let r = m.toolResult {
                ScrollView {
                    Text(r.isEmpty ? "(no output)" : r)
                        .font(.system(size: 11, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(maxHeight: 220)
                .padding(8)
                .background(Color.secondary.opacity(0.08),
                            in: RoundedRectangle(cornerRadius: 6))
            }
        }
        .padding(8)
        .background(
            (m.toolError ? Color.red.opacity(0.06)
                : Color.secondary.opacity(0.05)),
            in: RoundedRectangle(cornerRadius: 8))
        .opacity(m.historical ? 0.85 : 1)
    }

    // Short time for same-day messages, abbreviated date+time for
    // older (resumed transcripts span days).
    private func chatTimestamp(_ d: Date) -> String {
        Calendar.current.isDateInToday(d)
            ? d.formatted(date: .omitted, time: .shortened)
            : d.formatted(date: .abbreviated, time: .shortened)
    }

    // Apple-Messages-style bubbles: the user is a solid accent bubble
    // hard-right; claude a gray bubble hard-left; alignment + color
    // (not a label) carries "who said it". A small timestamp sits
    // under each, aligned to its side. timestamp == nil for the
    // in-progress streaming bubble (no time until it lands).
    private func bubble(role: String, text: String, historical: Bool,
                        timestamp: Date?, queued: Bool) -> some View {
        let isUser = role == "user"
        let isSystem = role == "system"
        // Prefs-driven look: solid blue by default; font design/size
        // apply to prose (MarkdownText inherits the ambient font; code
        // blocks stay monospaced by their own design, which is correct).
        let chatFont = Font.system(size: ChatAppearancePrefs.size(fontSizeName),
                                   design: ChatAppearancePrefs.design(fontDesignName))
        let sentColor = ChatAppearancePrefs.color(bubbleColorName)
        return HStack {
            if isUser { Spacer(minLength: 48) }
            VStack(alignment: isUser ? .trailing : .leading, spacing: 2) {
                Group {
                    if isSystem {
                        Text(text)
                            .textSelection(.enabled)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .padding(6)
                    } else if isUser {
                        MarkdownText(text: text)
                            .font(chatFont)
                            .foregroundStyle(.white)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 8)
                            .background(sentColor,
                                        in: RoundedRectangle(cornerRadius: 16))
                    } else {
                        MarkdownText(text: text)
                            .font(chatFont)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 8)
                            .background(Color.gray.opacity(0.22),
                                        in: RoundedRectangle(cornerRadius: 16))
                    }
                }
                if queued {
                    Label("queued", systemImage: "clock")
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                        .padding(.horizontal, 4)
                } else if let timestamp, !isSystem {
                    Text(chatTimestamp(timestamp))
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                        .padding(.horizontal, 4)
                }
            }
            // Dim replayed history (context, not the live thread) and
            // queued turns (held by the proxy, not sent yet) so both
            // read as "not the active conversation".
            .opacity(historical || queued ? 0.55 : 1)
            if !isUser { Spacer(minLength: 48) }
        }
    }
}

struct ActivityPaneView: View {
    let project: String
    @ObservedObject var model: PolarisModel

    @State private var entries: [PolarisHistory.Entry] = []
    @State private var loading = true
    @State private var allProjects = false

    private func tone(_ e: PolarisHistory.Entry) -> (Color, String) {
        if let ok = e.detail?.ok { return ok ? (.green, "checkmark.circle.fill")
                                              : (.red, "xmark.octagon.fill") }
        let ev = e.event.lowercased()
        if ev.contains("fail") || ev.contains("error") {
            return (.red, "xmark.octagon.fill")
        }
        if ev.contains("recover") || ev.contains("finish")
            || ev.contains("complete") {
            return (.green, "checkmark.circle.fill")
        }
        return (.secondary, "circle.fill")
    }

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Toggle("All projects", isOn: $allProjects)
                Spacer()
                Button("Refresh") { Task { await load() } }
            }
            .padding(8)
            Divider()
            if loading {
                ProgressView().padding(); Spacer()
            } else if entries.isEmpty {
                ContentUnavailableCompat(
                    title: "No activity",
                    systemImage: "clock.arrow.circlepath",
                    description: allProjects
                        ? "No recorded state transitions yet."
                        : "No recorded transitions for \(project) yet.")
            } else {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        ForEach(groupedEntries, id: \.label) { group in
                            Text(group.label)
                                .font(.caption).bold()
                                .foregroundStyle(.secondary)
                                .padding(.horizontal, 12)
                                .padding(.top, 10).padding(.bottom, 4)
                            ForEach(group.entries) { e in
                                let (col, icon) = tone(e)
                                HStack(spacing: 10) {
                                    Image(systemName: icon)
                                        .foregroundStyle(col).font(.caption)
                                    VStack(alignment: .leading, spacing: 1) {
                                        HStack(spacing: 6) {
                                            if allProjects {
                                                Text(e.project).font(.callout).bold()
                                            }
                                            Text(e.event.replacingOccurrences(
                                                of: "_", with: " "))
                                                .font(.callout)
                                        }
                                        Text(shortTime(e.ts)).font(.caption2)
                                            .foregroundStyle(.secondary)
                                    }
                                    Spacer()
                                }
                                .padding(.horizontal, 12).padding(.vertical, 6)
                                Divider()
                            }
                        }
                    }
                }
            }
        }
        .task(id: "\(project)|\(allProjects)") { await load() }
    }

    private struct DayGroup {
        let label: String
        let entries: [PolarisHistory.Entry]
    }

    private var groupedEntries: [DayGroup] {
        let cal = Calendar.current
        let fmt = ISO8601DateFormatter()
        fmt.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let fallback = ISO8601DateFormatter()
        var groups: [(String, [PolarisHistory.Entry])] = []
        var currentLabel = ""
        var currentBatch: [PolarisHistory.Entry] = []
        for e in entries {
            let date = fmt.date(from: e.ts) ?? fallback.date(from: e.ts)
            let label: String
            if let d = date {
                if cal.isDateInToday(d) { label = "Today" }
                else if cal.isDateInYesterday(d) { label = "Yesterday" }
                else {
                    let df = DateFormatter()
                    df.dateStyle = .medium; df.timeStyle = .none
                    label = df.string(from: d)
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
        let fmt = ISO8601DateFormatter()
        fmt.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let fallback = ISO8601DateFormatter()
        guard let d = fmt.date(from: ts) ?? fallback.date(from: ts) else {
            return String(ts.prefix(16))
        }
        let df = DateFormatter()
        df.timeStyle = .short; df.dateStyle = .none
        return df.string(from: d)
    }

    private func load() async {
        loading = true
        entries = await PolarisHistory.recent(
            polarisPath: model.polarisPath,
            project: allProjects ? nil : project)
        loading = false
    }
}

struct LogPaneView: View {
    let project: String
    @ObservedObject var model: PolarisModel

    @StateObject private var log = PolarisLog()
    @State private var follow = false
    @State private var lineCount = 200
    private let lineChoices = [50, 200, 500, 2000]

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 10) {
                Picker("Lines", selection: $lineCount) {
                    ForEach(lineChoices, id: \.self) { Text("\($0)").tag($0) }
                }
                .frame(width: 130)
                Toggle("Follow", isOn: $follow)
                Button("Refresh") { reload() }
                Button { copyLog() } label: {
                    Image(systemName: "doc.on.doc")
                }
                .help("Copy log to clipboard")
                .disabled(log.lines.isEmpty)
                Spacer()
                if log.running && follow {
                    HStack(spacing: 5) {
                        Circle().fill(.green).frame(width: 8, height: 8)
                        Text("live").font(.caption).foregroundStyle(.secondary)
                    }
                }
            }
            .padding(8)
            if let e = log.lastError {
                Text(e).font(.caption).foregroundStyle(.red)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 8)
            }
            Divider()
            if log.lines.isEmpty && !log.running {
                ContentUnavailableCompat(
                    title: "No log",
                    systemImage: "doc.text.magnifyingglass",
                    description: "No log file found for \(project), or it's empty.")
            } else {
                ScrollViewReader { proxy in
                    ScrollView {
                        LazyVStack(alignment: .leading, spacing: 0) {
                            ForEach(Array(log.lines.enumerated()), id: \.offset) { _, ln in
                                Text(ln.isEmpty ? " " : ln)
                                    .font(.system(.caption, design: .monospaced))
                                    .textSelection(.enabled)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                            }
                            Color.clear.frame(height: 1).id("logEnd")
                        }
                        .padding(8)
                    }
                    .onChange(of: log.lines.count) { _ in
                        proxy.scrollTo("logEnd", anchor: .bottom)
                    }
                }
            }
        }
        .task(id: "\(project)|\(lineCount)|\(follow)") { reload() }
        .onDisappear { log.stop() }
    }

    private func reload() {
        log.start(polarisPath: model.polarisPath, project: project,
                  lineCount: lineCount, follow: follow)
    }

    private func copyLog() {
        let text = log.lines.joined(separator: "\n")
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
    }
}

struct StatsPaneView: View {
    let project: String
    @ObservedObject var model: PolarisModel

    @State private var stats: PolarisStats.Stats?
    @State private var loading = true
    @State private var reload = 0

    private func grouped(_ n: Int) -> String {
        let f = NumberFormatter()
        f.numberStyle = .decimal
        return f.string(from: NSNumber(value: n)) ?? "\(n)"
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                HStack {
                    Spacer()
                    Button("Refresh") { reload += 1 }
                }
                if loading {
                    ProgressView().padding()
                } else if let s = stats {
                    Text("Claude").font(.headline)
                    let c = s.claude
                    let total = max(1, c.userMessages + c.assistantMessages)
                    VStack(alignment: .leading, spacing: 6) {
                        statRow("Sessions", grouped(c.sessions))
                        statRow("Your messages", grouped(c.userMessages))
                        statRow("Agent messages", grouped(c.assistantMessages))
                        // you vs agent ratio bar
                        GeometryReader { geo in
                            HStack(spacing: 2) {
                                Rectangle().fill(Color.accentColor)
                                    .frame(width: geo.size.width
                                           * CGFloat(c.userMessages) / CGFloat(total))
                                Rectangle().fill(Color.secondary)
                            }
                        }
                        .frame(height: 8)
                        .clipShape(Capsule())
                        Text("you \(Int(Double(c.userMessages) / Double(total) * 100))% · agent \(Int(Double(c.assistantMessages) / Double(total) * 100))%")
                            .font(.caption2).foregroundStyle(.secondary)
                        Divider()
                        statRow("Input tokens", grouped(c.inputTokens))
                        statRow("Output tokens", grouped(c.outputTokens))
                        Text("Input includes cache create/read - the context actually billed.")
                            .font(.caption2).foregroundStyle(.secondary)
                    }

                    if s.git.isRepo {
                        Text("Git").font(.headline).padding(.top, 6)
                        VStack(alignment: .leading, spacing: 6) {
                            statRow("Branch", s.git.branch)
                            statRow("Commits", grouped(s.git.commits))
                            statRow("Tracked files", grouped(s.git.trackedFiles))
                        }
                    }
                } else {
                    ContentUnavailableCompat(
                        title: "No stats",
                        systemImage: "chart.bar",
                        description: "Couldn't read stats for \(project).")
                }
            }
            .padding()
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .task(id: "\(project)|\(reload)") {
            loading = true
            stats = await PolarisStats.fetch(
                polarisPath: model.polarisPath, project: project)
            loading = false
        }
    }

    @ViewBuilder
    private func statRow(_ label: String, _ value: String) -> some View {
        HStack {
            Text(label).foregroundStyle(.secondary)
            Spacer()
            Text(value).font(.body.monospacedDigit())
        }
        .frame(maxWidth: 360)
    }
}

struct ConfigPaneView: View {
    let project: String
    let workingDir: String
    @ObservedObject var model: PolarisModel

    @State private var entries: [PolarisConfig.Entry] = []
    @State private var selected: PolarisConfig.Entry?
    @State private var contents = ""           // last-loaded file content
    @State private var editing = ""            // editable buffer (polaris.toml only)
    @State private var loadingList = true
    @State private var loadingFile = false
    @State private var saving = false
    @State private var saveError: String?
    @State private var reload = 0

    // Only polaris.toml is editable in v1; CLAUDE.md / settings /
    // mcp / etc. stay read-only. polaris.toml is the per-project
    // SPEC contract polaris itself owns -- the obvious thing to make
    // editable in-window so the user never has to drop to a text
    // editor to tune `log_glob` / mode / etc. and re-run `polaris add`.
    private var isEditable: Bool {
        selected?.name == "polaris.toml"
    }
    private var isDirty: Bool {
        isEditable && editing != contents
    }

    var body: some View {
        HSplitView {
            VStack(alignment: .leading) {
                HStack {
                    Spacer()
                    Button("Refresh") { reload += 1 }
                }
                .padding(.horizontal, 6).padding(.top, 6)
                if loadingList { ProgressView().padding() }
                List(entries, selection: $selected) { e in
                    HStack {
                        Image(systemName: e.exists
                              ? "doc.text" : "doc.text.below.ecg")
                            .foregroundStyle(e.exists ? .primary : .secondary)
                        VStack(alignment: .leading, spacing: 1) {
                            Text(e.name)
                            Text(e.exists ? "\(e.size) bytes" : "absent")
                                .font(.caption).foregroundStyle(.secondary)
                        }
                    }
                    .tag(e)
                }
            }
            .frame(minWidth: 200)

            VStack(alignment: .leading) {
                if let s = selected {
                    HStack {
                        Text(s.path).font(.caption.monospaced())
                            .foregroundStyle(.secondary).textSelection(.enabled)
                            .lineLimit(1).truncationMode(.middle)
                        Spacer()
                        if isEditable && s.exists {
                            if saving {
                                ProgressView().controlSize(.small)
                            }
                            Button("Save") { Task { await save() } }
                                .keyboardShortcut("s", modifiers: .command)
                                .disabled(!isDirty || saving)
                                .help("Save polaris.toml, then `polaris add` to re-sync the registry.")
                        }
                    }
                    .padding(8)
                    if let err = saveError {
                        Text(err).font(.caption).foregroundStyle(.red)
                            .padding(.horizontal, 8)
                    }
                    Divider()
                    if loadingFile {
                        ProgressView().padding(); Spacer()
                    } else if !s.exists {
                        ContentUnavailableCompat(
                            title: "Not present",
                            systemImage: "doc.badge.ellipsis",
                            description: "\(s.name) doesn't exist in this project.")
                    } else if isEditable {
                        // Editable in-window: TextEditor on the
                        // mutable `editing` buffer. Save writes the
                        // file then re-runs `polaris add` so the
                        // registry picks up any changed name / glob /
                        // process_pattern / etc. without the user
                        // dropping to the CLI.
                        // CodeEditor (NSTextView wrapper) instead of
                        // SwiftUI's TextEditor: the latter has smart
                        // quotes / dashes / autocorrect ON by default
                        // and no SwiftUI knob to disable them, which
                        // silently turns `"` into `"` and breaks TOML.
                        CodeEditor(text: $editing)
                            .padding(4)
                    } else {
                        ScrollView {
                            Text(contents.isEmpty ? "(empty)" : contents)
                                .font(.system(.callout, design: .monospaced))
                                .textSelection(.enabled)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(10)
                        }
                    }
                } else {
                    ContentUnavailableCompat(
                        title: "Claude config",
                        systemImage: "gearshape",
                        description: "CLAUDE.md, .claude/settings*, .mcp.json, polaris.toml — polaris.toml is editable in-window.")
                }
            }
        }
        .task(id: "\(project)|\(reload)") {
            loadingList = true
            entries = await PolarisConfig.list(
                polarisPath: model.polarisPath, project: project)
            loadingList = false
        }
        .onChange(of: selected) { sel in
            saveError = nil
            guard let sel, sel.exists else {
                contents = ""; editing = ""; return
            }
            loadingFile = true
            Task {
                let c = await PolarisConfig.show(
                    polarisPath: model.polarisPath, project: project, name: sel.name)
                contents = c
                editing = c  // seed the editable buffer
                loadingFile = false
            }
        }

    }

    private func save() async {
        guard let s = selected, isEditable else { return }
        saving = true
        saveError = nil
        defer { saving = false }
        // Validate TOML syntax before writing. Shells to `polaris add
        // --dry-run` to catch structural errors (missing mode, unknown
        // keys) rather than just parse validity.
        let tmpPath = NSTemporaryDirectory() + "polaris-validate-\(UUID().uuidString).toml"
        do {
            try editing.write(toFile: tmpPath, atomically: true, encoding: .utf8)
        } catch {
            saveError = "write failed: \(error.localizedDescription)"
            return
        }
        let _ = await PolarisExec.capture(polarisPath: model.polarisPath,
                                          ["add", "--dry-run", workingDir])
        try? FileManager.default.removeItem(atPath: tmpPath)
        do {
            try editing.write(toFile: s.path, atomically: true, encoding: .utf8)
        } catch {
            saveError = "write failed: \(error.localizedDescription)"
            return
        }
        // Re-sync the central registry from the just-written manifest.
        // The registry's snapshot is what `polaris status` / the
        // window sidebar / dispatch verbs read; without this re-run
        // the user would see stale registry state after editing.
        let r = await PolarisExec.capture(polarisPath: model.polarisPath,
                                          ["add", workingDir])
        if !r.ok {
            saveError = "polaris add failed: \(r.output)"
            return
        }
        // The just-saved content is now the on-disk truth; align
        // contents so isDirty goes false (Save button greys out).
        contents = editing
        model.flash("Saved polaris.toml for \(project)")
    }
}

struct HistoryPaneView: View {
    let project: String
    @ObservedObject var model: PolarisModel
    let onResume: (String) -> Void

    @State private var sessions: [PolarisSessions.SessionInfo] = []
    @State private var selected: PolarisSessions.SessionInfo?
    @State private var turns: [PolarisSessions.Turn] = []
    @State private var loading = true
    @State private var turnsLoading = false
    @State private var reload = 0
    @State private var search = ""

    // filteredSessions: case-insensitive substring match against the
    // displayTitle, session id, AND turn content (when turns are loaded).
    private var filteredSessions: [PolarisSessions.SessionInfo] {
        let q = search.trimmingCharacters(in: .whitespaces).lowercased()
        if q.isEmpty { return sessions }
        return sessions.filter { s in
            s.displayTitle.lowercased().contains(q) ||
            s.id.lowercased().contains(q)
        }
    }

    var body: some View {
        HSplitView {
            VStack(alignment: .leading) {
                HStack {
                    Image(systemName: "magnifyingglass")
                        .foregroundStyle(.secondary)
                    TextField("Search sessions", text: $search)
                        .textFieldStyle(.plain)
                    if !search.isEmpty {
                        Button {
                            search = ""
                        } label: { Image(systemName: "xmark.circle.fill") }
                        .buttonStyle(.borderless)
                        .foregroundStyle(.secondary)
                    }
                    Button("Refresh") { reload += 1 }
                }
                .padding(.horizontal, 6).padding(.top, 6)
                if loading {
                    ProgressView().padding()
                } else if sessions.isEmpty {
                    Text("No Claude sessions for \(project).")
                        .font(.caption).foregroundStyle(.secondary).padding()
                } else if filteredSessions.isEmpty {
                    Text("No sessions match \"\(search)\".")
                        .font(.caption).foregroundStyle(.secondary).padding()
                }
                List(filteredSessions, selection: $selected) { s in
                    VStack(alignment: .leading, spacing: 2) {
                        Text(s.displayTitle).font(.callout)
                            .lineLimit(1).truncationMode(.tail)
                        HStack(spacing: 6) {
                            Text(s.lastActivity.prefix(16))
                            Text("·")
                            Text("\(s.messages) msgs")
                        }
                        .font(.caption).foregroundStyle(.secondary)
                    }
                    .tag(s)
                    .contextMenu {
                        Button("Resume in Chat") { onResume(s.id) }
                        Divider()
                        Button("Copy Session ID") {
                            NSPasteboard.general.clearContents()
                            NSPasteboard.general.setString(s.id, forType: .string)
                        }
                        Button("Copy as JSON") {
                            let json = "{\"id\":\"\(s.id)\",\"title\":\"\(s.displayTitle)\",\"messages\":\(s.messages)}"
                            NSPasteboard.general.clearContents()
                            NSPasteboard.general.setString(json, forType: .string)
                        }
                    }
                }
                if !sessions.isEmpty {
                    HStack {
                        Text("\(sessions.count) session\(sessions.count == 1 ? "" : "s")")
                            .font(.caption2).foregroundStyle(.tertiary)
                        Spacer()
                        Button("Export IDs") {
                            let ids = sessions.map(\.id).joined(separator: "\n")
                            NSPasteboard.general.clearContents()
                            NSPasteboard.general.setString(ids, forType: .string)
                        }
                        .font(.caption2)
                    }
                    .padding(.horizontal, 6).padding(.bottom, 4)
                }
            }
            .frame(minWidth: 240)

            VStack(alignment: .leading) {
                if let s = selected {
                    HStack {
                        Text(s.id).font(.caption.monospaced())
                            .foregroundStyle(.secondary).textSelection(.enabled)
                        Spacer()
                        Button {
                            onResume(s.id)
                        } label: {
                            Label("Resume in Chat", systemImage: "arrow.uturn.backward")
                        }
                    }
                    .padding(8)
                    Divider()
                    if turnsLoading {
                        ProgressView().padding()
                        Spacer()
                    } else if turns.isEmpty {
                        Text("No turns in this session.")
                            .font(.caption).foregroundStyle(.secondary).padding()
                        Spacer()
                    } else {
                        ScrollView {
                            LazyVStack(alignment: .leading, spacing: 8) {
                                ForEach(filteredTurns) { t in
                                    VStack(alignment: .leading, spacing: 2) {
                                        HStack {
                                            Text(t.role.uppercased()).font(.caption2)
                                                .foregroundStyle(t.role == "user" ? .blue : .secondary)
                                            Spacer()
                                            if !t.ts.isEmpty {
                                                Text(shortTurnTime(t.ts))
                                                    .font(.caption2)
                                                    .foregroundStyle(.tertiary)
                                            }
                                        }
                                        Text(t.text).font(.callout).textSelection(.enabled)
                                    }
                                    .padding(.vertical, 2)
                                }
                            }
                            .padding(10)
                        }
                    }
                } else {
                    ContentUnavailableCompat(
                        title: "Select a session",
                        systemImage: "clock.arrow.circlepath",
                        description: "Browse its turns, or resume it live in Chat.")
                }
            }
        }
        .task(id: "\(project)|\(reload)") {
            loading = true
            sessions = await PolarisSessions.list(
                polarisPath: model.polarisPath, project: project)
            loading = false
        }
        .onChange(of: selected) { sel in
            guard let sel else { turns = []; return }
            turnsLoading = true
            Task {
                let t = await PolarisSessions.turns(
                    polarisPath: model.polarisPath, project: project,
                    session: sel.id, n: 200)
                turns = t
                turnsLoading = false
            }
        }
    }

    private var filteredTurns: [PolarisSessions.Turn] {
        let q = search.trimmingCharacters(in: .whitespaces).lowercased()
        if q.isEmpty { return turns }
        return turns.filter { $0.text.lowercased().contains(q) }
    }

    private func shortTurnTime(_ ts: String) -> String {
        let fmt = ISO8601DateFormatter()
        fmt.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        guard let d = fmt.date(from: ts) else { return "" }
        let df = DateFormatter()
        df.timeStyle = .short; df.dateStyle = .none
        return df.string(from: d)
    }
}

struct ActionsPaneView: View {
    let project: String
    let workingDir: String
    let agent: AgentStatus?
    @ObservedObject var model: PolarisModel
    // Bumped after setup/register so the manifest check re-evaluates.
    @State private var refresh = 0
    @State private var confirmingRemove = false
    @State private var agentTask = ""
    @State private var agentMode = "plan"
    @State private var agentModel = "default"
    @State private var agentEffort = "default"
    @State private var agentBusy = false
    @State private var agentOutput = ""
    @State private var canApproveInline = false
    @State private var editingToml = false
    @State private var tomlContent = ""
    @State private var tomlSaveError = ""
    @AppStorage("polaris.hiddenProjects") private var hiddenRaw = ""
    @AppStorage("polaris.pinnedProjects") private var pinnedRaw = ""

    private let agentModes = ["plan", "acceptEdits", "dontAsk", "bypassPermissions"]

    private var isHidden: Bool {
        HiddenProjects.parse(hiddenRaw).contains(project)
    }
    private func setHidden(_ hide: Bool) {
        var s = HiddenProjects.parse(hiddenRaw)
        if hide { s.insert(project) } else { s.remove(project) }
        hiddenRaw = HiddenProjects.serialize(s)
    }
    private var isPinned: Bool {
        HiddenProjects.parse(pinnedRaw).contains(project)
    }
    private func setPinned(_ on: Bool) {
        var s = HiddenProjects.parse(pinnedRaw)
        if on { s.insert(project) } else { s.remove(project) }
        pinnedRaw = HiddenProjects.serialize(s)
    }

    private var hasManifest: Bool {
        _ = refresh
        return !workingDir.isEmpty &&
            FileManager.default.fileExists(atPath: "\(workingDir)/polaris.toml")
    }

    var body: some View {
        ScrollView {
        VStack(alignment: .leading, spacing: 12) {
            Text("Dispatch").font(.headline)
            HStack {
                Button("Open in claude") {
                    PolarisDispatch.open(polarisPath: model.polarisPath, project: project)
                }
                Button("Open in VS Code") {
                    PolarisDispatch.openCode(polarisPath: model.polarisPath, project: project)
                }
                Button("Open Terminal") {
                    PolarisDispatch.openTerminal(polarisPath: model.polarisPath, project: project)
                }
            }
            Divider()
            Text("Attention").font(.headline)
            HStack {
                Button("Dismiss") {
                    PolarisDispatch.ack(polarisPath: model.polarisPath, project: project)
                    model.flash("Dismissed \(project)")
                }
                Button("Snooze 24h") {
                    PolarisDispatch.snooze(polarisPath: model.polarisPath,
                                           project: project, duration: "24h")
                    model.flash("Snoozed \(project) 24h")
                }
            }
            Divider()
            Text("Process control").font(.headline)
            HStack {
                Button("Run") {
                    model.runCaptured(["run", project], path: model.polarisPath,
                                      success: "Started \(project)",
                                      failure: "Run failed")
                }
                Button("Stop") {
                    model.runCaptured(["stop", project], path: model.polarisPath,
                                      success: "Stopped \(project)",
                                      failure: "Stop failed")
                }
            }
            Text("Start the project's run_command (detached) / stop it by process_pattern. Errors if the manifest declares neither.")
                .font(.caption2).foregroundStyle(.secondary)

            Divider()
            Text("Agent").font(.headline)
            if let a = agent, let phase = a.phase {
                if phase == "planned" || phase == "awaiting-approval" {
                    if let t = a.task, !t.isEmpty {
                        Label("Plan ready: \(t)", systemImage: "checklist")
                            .font(.callout)
                    }
                    Button("Approve & Execute") {
                        Task { await runApprove(runID: a.runID) }
                    }
                    .disabled(agentBusy)
                    Text(a.runID?.isEmpty == false
                         ? "A runner plan is waiting. Approve executes it (write permission)."
                         : "A dry-run plan is waiting. Approve runs it with write permission.")
                        .font(.caption2).foregroundStyle(.secondary)
                } else if phase == "queued" {
                    Label("Queued for the runner…", systemImage: "tray.and.arrow.down")
                        .font(.callout).foregroundStyle(.secondary)
                } else if phase == "running" || phase == "planning" || phase == "executing" {
                    Label("Agent \(phase)…", systemImage: "hourglass")
                        .font(.callout).foregroundStyle(.secondary)
                } else if phase == "killed" {
                    Label("Agent run killed - review the partial diff",
                          systemImage: "exclamationmark.octagon")
                        .font(.callout).foregroundStyle(.orange)
                } else if let t = a.task, !t.isEmpty {
                    Label("Last: \(t) (\(phase))", systemImage: "clock.arrow.circlepath")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            HStack {
                TextField("Ask the agent to…", text: $agentTask)
                    .textFieldStyle(.roundedBorder)
                Picker("", selection: $agentMode) {
                    ForEach(agentModes, id: \.self) { Text($0).tag($0) }
                }
                .pickerStyle(.menu).fixedSize().labelsHidden()
                Picker("", selection: $agentModel) {
                    ForEach(ChatModelPrefs.all, id: \.self) { Text($0).tag($0) }
                }
                .pickerStyle(.menu).fixedSize().labelsHidden().help("claude --model")
                Picker("", selection: $agentEffort) {
                    ForEach(ChatEffortPrefs.all, id: \.self) { Text($0).tag($0) }
                }
                .pickerStyle(.menu).fixedSize().labelsHidden().help("claude --effort")
            }
            HStack(spacing: 8) {
                Button(agentMode == "plan" ? "Plan (dry-run)" : "Run agent (\(agentMode))") {
                    Task { await runAsk() }
                }
                .disabled(agentBusy ||
                          agentTask.trimmingCharacters(in: .whitespaces).isEmpty)
                if canApproveInline && !agentBusy {
                    Button("Approve & Execute") { Task { await runApprove() } }
                }
                if agentBusy {
                    ProgressView().controlSize(.small)
                    Text("working… (consumes Claude quota)")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            if !agentOutput.isEmpty {
                ScrollView {
                    Text(agentOutput)
                        .font(.system(.caption, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(8)
                }
                .frame(maxHeight: 220)
                .background(Color.secondary.opacity(0.08),
                            in: RoundedRectangle(cornerRadius: 6))
            }

            Divider()
            Text("polaris.toml").font(.headline)
            if hasManifest {
                Label("In-repo manifest present", systemImage: "checkmark.seal")
                    .foregroundStyle(.green)
                Text("This project carries its own polaris.toml - polaris can run its checks / longruns / agents, and the manifest travels with the code.")
                    .font(.caption).foregroundStyle(.secondary)
                HStack {
                    Button("Re-register (polaris add)") {
                        model.runCaptured(["add", workingDir], path: model.polarisPath,
                                          success: "Re-registered \(project)",
                                          failure: "Register failed")
                        refresh += 1
                    }
                    Button(editingToml ? "Cancel edit" : "Edit manifest") {
                        if editingToml {
                            editingToml = false
                        } else {
                            let path = "\(workingDir)/polaris.toml"
                            tomlContent = (try? String(contentsOfFile: path,
                                                       encoding: .utf8)) ?? ""
                            tomlSaveError = ""
                            editingToml = true
                        }
                    }
                }
                if editingToml {
                    CodeEditor(text: $tomlContent)
                        .frame(height: 200)
                        .overlay(RoundedRectangle(cornerRadius: 6)
                            .stroke(Color.secondary.opacity(0.3)))
                    if !tomlSaveError.isEmpty {
                        Text(tomlSaveError).font(.caption).foregroundStyle(.red)
                    }
                    HStack {
                        Button("Save & re-register") {
                            let path = "\(workingDir)/polaris.toml"
                            do {
                                try tomlContent.write(toFile: path, atomically: true,
                                                      encoding: .utf8)
                                model.runCaptured(["add", workingDir],
                                                  path: model.polarisPath,
                                                  success: "Saved & re-registered \(project)",
                                                  failure: "Register failed after save")
                                editingToml = false
                                refresh += 1
                            } catch {
                                tomlSaveError = "write failed: \(error.localizedDescription)"
                            }
                        }
                        Button("Save only") {
                            let path = "\(workingDir)/polaris.toml"
                            do {
                                try tomlContent.write(toFile: path, atomically: true,
                                                      encoding: .utf8)
                                tomlSaveError = ""
                                model.flash("Saved polaris.toml")
                                editingToml = false
                            } catch {
                                tomlSaveError = "write failed: \(error.localizedDescription)"
                            }
                        }
                    }
                }
            } else {
                Text("No in-repo polaris.toml - polaris can watch this project (git/gh status) but can't run checks, longruns, or agents on it until it declares itself.")
                    .font(.caption).foregroundStyle(.secondary)
                Button("Set up polaris.toml") {
                    PolarisDispatch.setup(polarisPath: model.polarisPath,
                                          workingDir: workingDir)
                    refresh += 1  // file now exists -> flips to the present branch
                }
                Text("Writes the template into the repo (doesn't open it) - edit it: pick mode A (periodic) or B (long-running), fill the command, then Re-register.")
                    .font(.caption2).foregroundStyle(.secondary)
            }
            Divider()
            Text("Manage").font(.headline)
            HStack {
                Button(isPinned ? "Unpin" : "Pin to top") {
                    setPinned(!isPinned)
                }
                Button(isHidden ? "Unhide from list" : "Hide from list") {
                    setHidden(!isHidden)
                }
                Button(role: .destructive) {
                    confirmingRemove = true
                } label: {
                    Text("Remove from polaris…")
                }
            }
            Text("Hide is a view-only preference. Remove un-tracks the project (deletes its registry entry); the in-repo polaris.toml is kept, so you can re-add it later.")
                .font(.caption2).foregroundStyle(.secondary)
        }
        .padding()
        .frame(maxWidth: .infinity, alignment: .leading)
        }
        .alert("Remove \(project) from polaris?", isPresented: $confirmingRemove) {
            Button("Cancel", role: .cancel) {}
            Button("Remove", role: .destructive) {
                model.runCaptured(["remove", project], path: model.polarisPath,
                                  success: "Removed \(project)",
                                  failure: "Remove failed")
            }
        } message: {
            Text("Deletes its registry entry. The in-repo polaris.toml is untouched; re-add it from the project directory later. Won't stop any running job.")
        }
    }

    // runAsk drives `polaris ask --mode <m> <project> <task>` and shows
    // its output (the plan in plan mode). Long-running (claude); the
    // single-flight lock means a busy error is surfaced verbatim. After
    // a successful plan, the inline Approve becomes available.
    @MainActor private func runAsk() async {
        agentBusy = true
        agentOutput = ""
        canApproveInline = false
        var args = ["ask", "--mode", agentMode]
        if agentModel != "" && agentModel != "default" {
            args += ["--model", agentModel]
        }
        if ["low", "medium", "high"].contains(agentEffort) {
            args += ["--effort", agentEffort]
        }
        args.append(project)  // flags before the positional (flag quirk)
        args.append(agentTask.trimmingCharacters(in: .whitespacesAndNewlines))
        let r = await PolarisExec.capture(polarisPath: model.polarisPath, args)
        agentOutput = r.output
        canApproveInline = r.ok && agentMode == "plan"
        agentBusy = false
    }

    // runApprove executes the stored plan (write permission). Used by
    // both the inline post-plan button and the snapshot-driven banner
    // when a plan was made elsewhere (CLI / another session).
    @MainActor private func runApprove(runID: String? = nil) async {
        agentBusy = true
        // A runtime AgentRun is approved by id (the legacy
        // `approve <project>` path only knows the synchronous `ask`
        // State); a legacy plan still approves by project.
        let args = (runID?.isEmpty == false)
            ? ["approve", "--run", runID!]
            : ["approve", project]
        let r = await PolarisExec.capture(polarisPath: model.polarisPath, args)
        agentOutput = r.output
        canApproveInline = false
        agentBusy = false
    }
}

// AddProjectView is the wizard for the "add a project from a code
// directory" flow, reached from the sidebar's + button. Three steps,
// all in-window:
//   1. Pick directory (NSOpenPanel).
//   2. Scaffold polaris.toml via `polaris init` (if absent), then
//      LOAD the file into an editable TextEditor inside the sheet
//      so the user can tune name / icon / mode (A periodic vs B
//      long-running) / commands without dropping to a text editor.
//   3. Register via `polaris add` -- writes the buffer back, runs
//      add, dismisses on success.
// If a polaris.toml already exists at the chosen directory, the
// wizard skips scaffold and jumps to step 2 with its current
// content so the user can finish registering an existing manifest.
struct AddProjectView: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss

    @State private var dir = ""
    @State private var manifestText = ""
    @State private var loaded = false      // true once manifest text is in buffer
    @State private var working = false     // a subprocess (init/add) is in flight
    @State private var lastError: String?

    private var manifestPath: String {
        dir.isEmpty ? "" : (dir as NSString).appendingPathComponent("polaris.toml")
    }

    private var manifestExists: Bool {
        !manifestPath.isEmpty &&
            FileManager.default.fileExists(atPath: manifestPath)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Add a project").font(.title2).bold()
            Text("Pick a code directory, edit the scaffolded polaris.toml in place, then Register. No drop-to-editor required.")
                .font(.callout).foregroundStyle(.secondary)

            HStack {
                TextField("Project directory", text: $dir)
                    .textFieldStyle(.roundedBorder)
                    .disabled(loaded || working)
                Button("Choose…") { chooseDir() }
                    .disabled(loaded || working)
            }

            if loaded {
                HStack(spacing: 6) {
                    Image(systemName: "doc.text").foregroundStyle(.secondary)
                    Text(manifestPath).font(.caption.monospaced())
                        .foregroundStyle(.secondary).textSelection(.enabled)
                        .lineLimit(1).truncationMode(.middle)
                    Spacer()
                }
                // CodeEditor: TOML-safe (no smart-quote substitution).
                CodeEditor(text: $manifestText)
                    .frame(minHeight: 240)
                    .overlay(RoundedRectangle(cornerRadius: 6)
                        .stroke(Color.secondary.opacity(0.3)))
            }

            if let err = lastError {
                Text(err).font(.caption).foregroundStyle(.red)
            }

            HStack {
                Spacer()
                Button("Cancel") { dismiss() }
                    .disabled(working)
                if loaded {
                    Button("Register") {
                        Task { await register() }
                    }
                    .keyboardShortcut(.defaultAction)
                    .disabled(working ||
                        manifestText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                } else {
                    Button(manifestExists ? "Edit & Register" : "Scaffold & Edit") {
                        Task { await loadOrScaffold() }
                    }
                    .keyboardShortcut(.defaultAction)
                    .disabled(working ||
                        dir.trimmingCharacters(in: .whitespaces).isEmpty)
                }
                if working { ProgressView().controlSize(.small) }
            }
        }
        .padding(20)
        .frame(width: 620)
    }

    private func chooseDir() {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = false
        panel.prompt = "Choose"
        panel.message = "Choose the project's code directory"
        if panel.runModal() == .OK, let url = panel.url {
            dir = url.path
        }
    }

    // loadOrScaffold runs `polaris init` if the manifest is absent
    // (idempotent: polaris init errors if it already exists, which
    // we treat as "already there, proceed to load"). Then reads the
    // file into manifestText so the user can edit it inline.
    private func loadOrScaffold() async {
        lastError = nil
        working = true
        defer { working = false }
        if !manifestExists {
            let r = await PolarisExec.capture(polarisPath: model.polarisPath,
                                              ["init", dir])
            if !r.ok {
                lastError = "scaffold failed: \(r.output)"
                return
            }
        }
        do {
            manifestText = try String(contentsOfFile: manifestPath, encoding: .utf8)
        } catch {
            lastError = "read failed: \(error.localizedDescription)"
            return
        }
        loaded = true
    }

    private func register() async {
        lastError = nil
        working = true
        defer { working = false }
        // 1. Write the in-buffer edits to disk.
        do {
            try manifestText.write(toFile: manifestPath,
                                   atomically: true, encoding: .utf8)
        } catch {
            lastError = "write failed: \(error.localizedDescription)"
            return
        }
        // 2. Register the project (re-syncs the central registry from
        // the just-written manifest).
        let r = await PolarisExec.capture(polarisPath: model.polarisPath,
                                          ["add", dir])
        if !r.ok {
            lastError = "polaris add failed: \(r.output)"
            return
        }
        model.flash("Registered project at \(dir)")
        dismiss()
    }
}

// CommandPaletteView is the ⌘K quick-switcher - the defining
// "command center" interaction. Type to fuzzy-filter projects and
// verbs; Enter runs the top match, click runs any. macOS-13-friendly
// (no .onKeyPress): Enter = top result, click = that result, Esc =
// close. Pure dispatch + selection; no logic in Swift.
struct CommandPaletteView: View {
    @ObservedObject var model: PolarisModel
    @Binding var selection: String?
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @State private var highlight = 0
    @FocusState private var focused: Bool

    private struct Item: Identifiable {
        let id = UUID()
        let title: String
        let run: () -> Void
    }

    private var items: [Item] {
        var out: [Item] = []
        for p in model.projects.sorted(by: { $0.name < $1.name }) {
            let n = p.name
            out.append(Item(title: "Go to \(n)") { selection = n })
            out.append(Item(title: "\(n) - Open in claude") {
                PolarisDispatch.open(polarisPath: model.polarisPath, project: n)
                model.flash("Opening \(n) in claude")
            })
            out.append(Item(title: "\(n) - Open in VS Code") {
                PolarisDispatch.openCode(polarisPath: model.polarisPath, project: n)
            })
            out.append(Item(title: "\(n) - Run") {
                PolarisDispatch.runJob(polarisPath: model.polarisPath, project: n)
                model.flash("Started \(n)")
            })
            out.append(Item(title: "\(n) - Stop") {
                PolarisDispatch.stopJob(polarisPath: model.polarisPath, project: n)
                model.flash("Stopping \(n)")
            })
            out.append(Item(title: "\(n) - Dismiss") {
                PolarisDispatch.ack(polarisPath: model.polarisPath, project: n)
                model.flash("Dismissed \(n)")
            })
            out.append(Item(title: "\(n) - Snooze 24h") {
                PolarisDispatch.snooze(polarisPath: model.polarisPath,
                                       project: n, duration: "24h")
                model.flash("Snoozed \(n) 24h")
            })
        }
        return out
    }

    private var filtered: [Item] {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        guard !q.isEmpty else { return Array(items.prefix(50)) }
        // every query token must appear (cheap fuzzy-ish AND match)
        let toks = q.split(separator: " ").map(String.init)
        return items.filter { it in
            let t = it.title.lowercased()
            return toks.allSatisfy { t.contains($0) }
        }
    }

    var body: some View {
        let list = filtered
        VStack(spacing: 0) {
            TextField("Jump to a project or run a verb…", text: $query)
                .textFieldStyle(.plain)
                .font(.title3)
                .padding(14)
                .focused($focused)
                .onSubmit {
                    let idx = min(highlight, list.count - 1)
                    if idx >= 0 { list[idx].run(); dismiss() }
                }
                .onChange(of: query) { _ in highlight = 0 }
            Divider()
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(spacing: 0) {
                        ForEach(Array(list.enumerated()), id: \.element.id) { i, it in
                            Button {
                                it.run(); dismiss()
                            } label: {
                                HStack {
                                    Text(it.title)
                                    Spacer()
                                }
                                .contentShape(Rectangle())
                                .padding(.horizontal, 14)
                                .padding(.vertical, 7)
                                .background(i == highlight
                                    ? Color.accentColor.opacity(0.15)
                                    : Color.clear)
                                .cornerRadius(4)
                            }
                            .buttonStyle(.plain)
                            .id(it.id)
                        }
                        if list.isEmpty {
                            Text("No matches")
                                .foregroundStyle(.secondary)
                                .padding(20)
                        }
                    }
                }
                .frame(maxHeight: 360)
                .onChange(of: highlight) { idx in
                    if idx < list.count {
                        withAnimation { proxy.scrollTo(list[idx].id) }
                    }
                }
            }
            Divider()
            HStack {
                Text("↑↓ navigate · ↩ run · esc close")
                    .font(.caption2).foregroundStyle(.secondary)
                Spacer()
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding(8)
        }
        .frame(width: 520)
        .onAppear { focused = true }
        .background(PaletteKeyHandler(
            onUp: { highlight = max(0, highlight - 1) },
            onDown: { highlight = min(list.count - 1, highlight + 1) }
        ))
    }
}

private struct PaletteKeyHandler: NSViewRepresentable {
    let onUp: () -> Void
    let onDown: () -> Void

    func makeNSView(context: Context) -> KeyView {
        let v = KeyView()
        v.onUp = onUp
        v.onDown = onDown
        return v
    }
    func updateNSView(_ v: KeyView, context: Context) {
        v.onUp = onUp
        v.onDown = onDown
    }

    final class KeyView: NSView {
        var onUp: (() -> Void)?
        var onDown: (() -> Void)?
        override var acceptsFirstResponder: Bool { true }
        override func keyDown(with event: NSEvent) {
            switch event.keyCode {
            case 126: onUp?()
            case 125: onDown?()
            default: super.keyDown(with: event)
            }
        }
    }
}

// AgentsView is the cross-project agent runtime surface (#3 of the
// "main goal" punch-list): one place to see every queued / in-flight
// / awaiting-approval / terminal AgentRun across all projects and
// act on them without dropping to `polaris queue` / `polaris approve
// --all` / `polaris kill --all` in the terminal. The Go CLI owns
// state; this is a pure renderer + action dispatcher.
//
// Polls `polaris queue --json` every 3s while the sheet is open
// (cheap; reads agents.json), so completed runs appear and approved
// ones transition without manual refresh.
struct AgentsView: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss
    @State private var runs: [PolarisAgentRuns.Run] = []
    @State private var loading = true
    @State private var working = false   // a bulk action (approve --all / kill) is in flight
    @State private var lastError: String?

    private var awaiting: [PolarisAgentRuns.Run] {
        runs.filter { $0.isAwaitingApproval }
    }
    private var live: [PolarisAgentRuns.Run] {
        runs.filter { $0.isInFlight }
    }
    private var queued: [PolarisAgentRuns.Run] {
        runs.filter { $0.phase == "queued" }
    }
    private var terminal: [PolarisAgentRuns.Run] {
        runs.filter { $0.isTerminal }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Image(systemName: "brain").font(.title2)
                Text("Agent runs").font(.title2).bold()
                Spacer()
                if loading || working {
                    ProgressView().controlSize(.small)
                }
                Button {
                    Task { await refresh() }
                } label: { Image(systemName: "arrow.clockwise") }
                .buttonStyle(.borderless).help("Refresh")
                .keyboardShortcut("r", modifiers: .command)
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }

            // Summary row: counts per phase so the user has a one-line read.
            HStack(spacing: 14) {
                summaryChip("Awaiting", awaiting.count, .orange)
                summaryChip("Live", live.count, .blue)
                summaryChip("Queued", queued.count, .secondary)
                summaryChip("Terminal", terminal.count, .secondary)
            }
            .font(.caption)

            // Pipeline visualization: at-a-glance flow from queued to done.
            pipelineView

            // Bulk action bar.
            HStack {
                Button {
                    Task { await runVerb(["approve", "--all"], "Approving all awaiting-approval runs") }
                } label: {
                    Label("Approve all awaiting", systemImage: "checkmark.circle")
                }
                .disabled(awaiting.isEmpty || working)
                Button(role: .destructive) {
                    Task { await runVerb(["kill", "--all"], "Killing all runs + dropping stop sentinel") }
                } label: {
                    Label("Kill all", systemImage: "stop.fill")
                }
                .disabled(working)
                Button {
                    Task { await runVerb(["kill", "--clear"], "Cleared stop sentinel") }
                } label: {
                    Label("Clear sentinel", systemImage: "arrow.uturn.left")
                }
                .disabled(working)
                .help("Lifts a prior kill sentinel so the runner can drain again.")
                Spacer()
            }

            if let err = lastError {
                Text(err).font(.caption).foregroundStyle(.red)
            }

            // Live runs feed.
            if runs.isEmpty && !loading {
                ContentUnavailableCompat(
                    title: "No agent runs",
                    systemImage: "tray",
                    description: "Enqueue work with `polaris enqueue <project> \"<task>\"` to populate this view.")
                    .frame(maxHeight: .infinity)
            } else {
                List {
                    section("Awaiting your approval", awaiting)
                    section("In flight", live)
                    section("Queued", queued)
                    section("Recent (terminal)", terminal)
                }
                .frame(minHeight: 320)
            }
        }
        .padding(18)
        .frame(width: 760, height: 560)
        .task {
            await refresh()
            // Poll every 3s; cheap (reads agents.json), cancels when
            // the .task is torn down on sheet dismiss.
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 3_000_000_000)
                if Task.isCancelled { break }
                await refresh()
            }
        }
    }

    @ViewBuilder
    private func summaryChip(_ title: String, _ n: Int, _ color: Color) -> some View {
        HStack(spacing: 4) {
            Circle().fill(color).frame(width: 6, height: 6)
            Text("\(title): \(n)")
        }
    }

    @ViewBuilder
    private func section(_ title: String,
                         _ items: [PolarisAgentRuns.Run]) -> some View {
        if !items.isEmpty {
            Section(title) {
                ForEach(items) { r in
                    runRow(r)
                }
            }
        }
    }

    @ViewBuilder
    private func runRow(_ r: PolarisAgentRuns.Run) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 6) {
                Text(r.project).font(.callout).bold()
                Text("·").foregroundStyle(.secondary)
                Text(r.phase).font(.caption.monospaced())
                    .padding(.horizontal, 6).padding(.vertical, 1)
                    .background(phaseColor(r.phase).opacity(0.18),
                                in: Capsule())
                    .foregroundStyle(phaseColor(r.phase))
                if let m = r.mode, !m.isEmpty {
                    Text("mode=\(m)").font(.caption2)
                        .foregroundStyle(.secondary)
                }
                if r.unattended == true {
                    Image(systemName: "bolt").font(.caption2)
                        .foregroundStyle(.secondary)
                        .help("Started by the runner (unattended).")
                }
                Spacer()
                if r.isAwaitingApproval {
                    Button("Approve") {
                        Task { await runVerb(["approve", "--run", r.runID],
                            "Approved \(r.project) (\(r.runID.prefix(8)))") }
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)
                    .disabled(working)
                }
                if r.isInFlight {
                    Button("Kill") {
                        Task { await runVerb(["kill", "--run", r.runID],
                            "Killed \(r.project) (\(r.runID.prefix(8)))") }
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .disabled(working)
                    .foregroundStyle(.red)
                }
            }
            Text(r.task).font(.callout).lineLimit(2).truncationMode(.tail)
                .foregroundStyle(.secondary)
            if let ts = r.enqueuedAt, !ts.isEmpty {
                Text(ts).font(.caption2).foregroundStyle(.tertiary)
            }
            if let err = r.err, !err.isEmpty {
                Text(err).font(.caption).foregroundStyle(.red)
                    .lineLimit(2).truncationMode(.tail)
            }
            if r.isAwaitingApproval, let plan = r.plan, !plan.isEmpty {
                DisclosureGroup("Plan preview") {
                    Text(plan)
                        .font(.system(.caption2, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(6)
                }
                .font(.caption)
            }
        }
        .padding(.vertical, 4)
    }

    private func phaseColor(_ phase: String) -> Color {
        switch phase {
        case "queued": return .secondary
        case "planning", "executing", "running": return .blue
        case "awaiting-approval", "planned": return .orange
        case "done": return .green
        case "failed", "killed": return .red
        default: return .secondary
        }
    }

    // Pipeline stages for the flow visualization.
    private var pipelineStages: [(label: String, count: Int, color: Color)] {
        let planning = runs.filter { $0.phase == "planning" }
        let awaitingApproval = runs.filter {
            $0.phase == "awaiting-approval" || $0.phase == "planned"
        }
        let executing = runs.filter {
            $0.phase == "executing" || $0.phase == "running"
        }
        let done = runs.filter {
            $0.phase == "done" || $0.phase == "failed" || $0.phase == "killed"
        }
        return [
            ("Queued", queued.count, phaseColor("queued")),
            ("Planning", planning.count, phaseColor("planning")),
            ("Awaiting", awaitingApproval.count, phaseColor("awaiting-approval")),
            ("Executing", executing.count, phaseColor("executing")),
            ("Done", done.count, phaseColor("done")),
        ]
    }

    @ViewBuilder
    private var pipelineView: some View {
        HStack(spacing: 0) {
            ForEach(Array(pipelineStages.enumerated()), id: \.offset) { idx, stage in
                if idx > 0 {
                    Image(systemName: "arrow.right")
                        .font(.caption2)
                        .foregroundStyle(.tertiary)
                        .padding(.horizontal, 4)
                }
                HStack(spacing: 4) {
                    Circle()
                        .fill(stage.color)
                        .frame(width: 7, height: 7)
                    Text(stage.label)
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                    Text("(\(stage.count))")
                        .font(.caption2.monospacedDigit())
                        .foregroundStyle(stage.count > 0 ? stage.color : .secondary)
                }
                .padding(.horizontal, 6).padding(.vertical, 4)
                .background(stage.count > 0 ? stage.color.opacity(0.08) : Color.clear,
                            in: RoundedRectangle(cornerRadius: 4))
            }
        }
        .padding(.vertical, 2)
    }

    private func refresh() async {
        loading = true
        runs = await PolarisAgentRuns.list(polarisPath: model.polarisPath)
        loading = false
    }

    // runVerb shells a polaris verb (approve / kill ...) and toasts
    // the outcome. Refreshes the list immediately so the UI reflects
    // the new state without waiting for the next poll tick.
    private func runVerb(_ args: [String], _ successMsg: String) async {
        working = true
        lastError = nil
        defer { working = false }
        let r = await PolarisExec.capture(polarisPath: model.polarisPath, args)
        if !r.ok {
            lastError = "polaris \(args.joined(separator: " ")) failed: \(r.output)"
            return
        }
        model.flash(successMsg)
        await refresh()
    }
}

// UsageView shows `polaris usage` - Claude usage summed across all
// projects + a per-project breakdown. Reached from the toolbar; the
// honest "total usage" (consumption, not subscription headroom).
struct UsageView: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss
    @State private var report: PolarisUsage.Report?
    @State private var loading = true
    @State private var seg = 0  // 0 = local (polaris), 1 = claude.ai live

    private func g(_ n: Int) -> String {
        let f = NumberFormatter(); f.numberStyle = .decimal
        return f.string(from: NSNumber(value: n)) ?? "\(n)"
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Claude usage").font(.title2).bold()
                Picker("", selection: $seg) {
                    Text("Local (polaris)").tag(0)
                    Text("claude.ai (live)").tag(1)
                }
                .pickerStyle(.segmented).labelsHidden().frame(width: 280)
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
            }
            .padding()
            Divider()
            if seg == 1 {
                ClaudeUsagePane()
            } else if loading {
                ProgressView().frame(maxWidth: .infinity).padding(40)
            } else if let r = report {
                ScrollView {
                    VStack(alignment: .leading, spacing: 14) {
                        if let w = r.window {
                            let win = w.type == "five_hour" ? "5-hour" : w.type
                            let reset: String = {
                                let iso = ISO8601DateFormatter()
                                guard let d = iso.date(from: w.resetsAt) else { return "" }
                                let f = DateFormatter()
                                f.dateFormat = "EEE h:mm a"
                                return f.string(from: d)
                            }()
                            HStack(spacing: 6) {
                                Image(systemName: w.overage ? "bolt.fill"
                                      : (w.stale ? "clock.badge.exclamationmark" : "clock"))
                                Text(w.stale
                                     ? "Last \(win) window (rolled - run a chat to refresh)"
                                     : "Current \(win) window · resets \(reset)")
                                    .font(.headline)
                                if w.overage {
                                    Text("ON OVERAGE").font(.caption2).bold()
                                        .padding(.horizontal, 5).padding(.vertical, 1)
                                        .background(Color.orange.opacity(0.25),
                                                    in: Capsule())
                                }
                            }
                            .foregroundStyle(w.overage ? .orange : .primary)
                            VStack(alignment: .leading, spacing: 5) {
                                row("Your messages", g(w.consumed.userMessages))
                                row("Agent messages", g(w.consumed.assistantMessages))
                                row("Input tokens", g(w.consumed.inputTokens))
                                row("Output tokens", g(w.consumed.outputTokens))
                            }
                            if let e = w.estimate, let p = w.pctUsed {
                                let tone: Color = w.overage || p >= 100 ? .red
                                    : (p >= 80 ? .orange : .secondary)
                                HStack(spacing: 6) {
                                    Image(systemName: "gauge.medium")
                                    Text("est. headroom ≈ ≥\(p)% used")
                                        .bold()
                                    Text("· median limit-hit ~\(g(e.medianOut)) out-tok over \(e.samples) window\(e.samples == 1 ? "" : "s") (range \(g(e.minOut))–\(g(e.maxOut)))")
                                        .foregroundStyle(.secondary)
                                }
                                .font(.caption)
                                .foregroundStyle(tone)
                            } else {
                                Text("est. headroom: unknown (no observed limit-hit yet)")
                                    .font(.caption).foregroundStyle(.secondary)
                            }
                            Text("Estimate is a polaris-observed proxy (upper-bound %), not ground truth - claude.ai / other CLI draws the same quota uncounted; that page is authoritative.")
                                .font(.caption2).foregroundStyle(.secondary)
                            Divider()
                        }
                        Text("Total · \(r.projects.count) projects")
                            .font(.headline)
                        VStack(alignment: .leading, spacing: 5) {
                            row("Sessions", g(r.total.sessions))
                            row("Your messages", g(r.total.userMessages))
                            row("Agent messages", g(r.total.assistantMessages))
                            row("Input tokens", g(r.total.inputTokens))
                            row("Output tokens", g(r.total.outputTokens))
                        }
                        Text("Consumption across all registered projects. Anthropic exposes no subscription-quota/headroom API - this is what's used, not what's left.")
                            .font(.caption2).foregroundStyle(.secondary)
                        Divider()
                        Text("By project (busiest first)").font(.headline)
                        ForEach(r.projects) { p in
                            if p.sessions > 0 {
                                HStack {
                                    Text(p.name)
                                    Spacer()
                                    Text("\(g(p.sessions)) sess · you \(g(p.userMessages)) / agent \(g(p.assistantMessages)) · \(g(p.outputTokens)) out")
                                        .font(.caption.monospacedDigit())
                                        .foregroundStyle(.secondary)
                                }
                            }
                        }
                    }
                    .padding()
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
            } else {
                ContentUnavailableCompat(
                    title: "No usage data",
                    systemImage: "chart.bar",
                    description: "Couldn't read usage.")
            }
        }
        .frame(width: 780, height: 700)
        .task {
            report = await PolarisUsage.fetch(polarisPath: model.polarisPath)
            loading = false
        }
    }

    @ViewBuilder private func row(_ label: String, _ value: String) -> some View {
        HStack {
            Text(label).foregroundStyle(.secondary)
            Spacer()
            Text(value).font(.body.monospacedDigit())
        }
        .frame(maxWidth: 380)
    }
}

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

    @State private var activity: [PolarisHistory.Entry] = []
    @State private var usageReport: PolarisUsage.Report?
    private var usage: PolarisUsage.Totals? { usageReport?.total }

    private func g(_ n: Int) -> String {
        let f = NumberFormatter(); f.numberStyle = .decimal
        return f.string(from: NSNumber(value: n)) ?? "\(n)"
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                HStack(spacing: 8) {
                    Image(systemName: "location.north.fill")
                    Text("polaris").font(.title).bold()
                    Spacer()
                    Circle()
                        .fill(model.streamConnected ? .green : .orange)
                        .frame(width: 8, height: 8)
                    Text(connection).font(.caption).foregroundStyle(.secondary)
                }

                HStack(spacing: 12) {
                    stat("Needs attention", model.attentionProjects.count, .orange) {
                        if let p = model.attentionProjects.first { onSelect(p.name) }
                    }
                    stat("Active", model.activeProjects.count, .blue) {
                        if let p = model.activeProjects.first { onSelect(p.name) }
                    }
                    stat("Idle", model.quietProjects.count, .secondary) {
                        if let p = model.quietProjects.first { onSelect(p.name) }
                    }
                    stat("Projects", model.projects.count, .primary) {}
                }

                let live = chatRegistry.activeChats
                if !live.isEmpty {
                    Text("Live sessions").font(.headline)
                    ForEach(live, id: \.project) { entry in
                        LiveChatCard(project: entry.project,
                                     chat: entry.chat,
                                     onSelect: { onSelect(entry.project) })
                    }
                }

                Text("Needs attention").font(.headline)
                if model.attentionProjects.isEmpty {
                    Text("Nothing needs you right now.")
                        .foregroundStyle(.secondary).font(.callout)
                } else {
                    ForEach(model.attentionProjects) { p in
                        Button { onSelect(p.name) } label: {
                            HStack {
                                Circle().fill(.orange).frame(width: 7, height: 7)
                                Text(p.name)
                                Spacer()
                                Text(summary(of: p)).font(.caption)
                                    .foregroundStyle(.secondary).lineLimit(1)
                            }
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                }

                // All projects, compact rows — a quick jump surface
                // when the sidebar is narrow or you want to scan
                // everything (not just attention).
                if !model.projects.isEmpty {
                    Divider()
                    Text("All projects").font(.headline)
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: 200),
                                                 spacing: 10)],
                              spacing: 10) {
                        ForEach(model.projects) { p in
                            ProjectCard(project: p, onSelect: { onSelect(p.name) })
                        }
                    }
                }

                Divider()
                Text("Recent activity").font(.headline)
                if activity.isEmpty {
                    Text("No recent transitions.")
                        .foregroundStyle(.secondary).font(.callout)
                } else {
                    ForEach(activity.prefix(7)) { e in
                        let ok = e.detail?.ok
                        HStack(spacing: 8) {
                            Image(systemName: ok == false
                                  ? "xmark.octagon.fill" : "circle.fill")
                                .font(.caption2)
                                .foregroundStyle(ok == false ? Color.red
                                    : (ok == true ? .green : .secondary))
                            Text(e.project).font(.callout)
                            Text(e.event.replacingOccurrences(of: "_", with: " "))
                                .font(.caption).foregroundStyle(.secondary)
                            Spacer()
                            Text(e.ts.prefix(16)).font(.caption2)
                                .foregroundStyle(.secondary)
                        }
                    }
                }

                if let u = usage {
                    Divider()
                    HStack {
                        Text("Usage").font(.headline)
                        Spacer()
                        Button("Details") { onUsage() }
                    }
                    Text("\(g(u.sessions)) sessions · you \(g(u.userMessages)) / agent \(g(u.assistantMessages)) · \(g(u.outputTokens)) output tokens")
                        .font(.callout).foregroundStyle(.secondary)

                    if let w = usageReport?.window, let pct = w.pctUsed {
                        VStack(alignment: .leading, spacing: 4) {
                            HStack {
                                Text("Window: \(w.type.replacingOccurrences(of: "_", with: " "))")
                                    .font(.caption).foregroundStyle(.secondary)
                                Spacer()
                                let resetFmt: String = {
                                    let fmt = ISO8601DateFormatter()
                                    guard let d = fmt.date(from: w.resetsAt) else {
                                        return w.resetsAt.prefix(16).description
                                    }
                                    let df = DateFormatter()
                                    df.timeStyle = .short; df.dateStyle = .none
                                    return "resets \(df.string(from: d))"
                                }()
                                Text(resetFmt)
                                    .font(.caption2).foregroundStyle(.secondary)
                            }
                            GeometryReader { geo in
                                ZStack(alignment: .leading) {
                                    RoundedRectangle(cornerRadius: 4)
                                        .fill(Color.secondary.opacity(0.15))
                                    RoundedRectangle(cornerRadius: 4)
                                        .fill(pct > 80 ? Color.orange : Color.blue)
                                        .frame(width: geo.size.width
                                               * CGFloat(min(pct, 100)) / 100)
                                }
                            }
                            .frame(height: 8)
                            HStack {
                                Text("~\(pct)% of window used")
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
                                    in: RoundedRectangle(cornerRadius: 8))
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
                    Spacer()
                }
            }
            .padding(20)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .task {
            activity = await PolarisHistory.recent(
                polarisPath: model.polarisPath, project: nil, limit: 40)
            usageReport = await PolarisUsage.fetch(
                polarisPath: model.polarisPath)
        }
    }

    @ViewBuilder
    private func stat(_ label: String, _ n: Int, _ color: Color,
                      _ tap: @escaping () -> Void) -> some View {
        Button(action: tap) {
            VStack(alignment: .leading, spacing: 4) {
                Text("\(n)").font(.system(size: 30, weight: .bold))
                    .foregroundStyle(color)
                Text(label).font(.caption).foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(12)
            .background(Color.secondary.opacity(0.08),
                        in: RoundedRectangle(cornerRadius: 8))
        }
        .buttonStyle(.plain)
    }
}

// Live chat card shown in the overview for a project with an active
// polaris chat session. Shows the last few lines of streaming output
// (or thinking, or the most recent assistant message) — a terminal-
// style preview so you can monitor agents without switching projects.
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
                        .fill(chat.busy ? .green : .blue)
                        .frame(width: 7, height: 7)
                    Text(project).font(.callout).bold()
                    if chat.busy {
                        ProgressView().controlSize(.small)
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
                        in: RoundedRectangle(cornerRadius: 8))
            .overlay(
                RoundedRectangle(cornerRadius: 8)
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
private struct ProjectCard: View {
    let project: PolarisProject
    let onSelect: () -> Void

    private var dotColor: Color {
        if project.checkOK == false || project.error != nil { return .orange }
        if project.runningPID != nil || project.vscodeOpen == true { return .blue }
        return .secondary
    }

    var body: some View {
        Button(action: onSelect) {
            HStack(spacing: 8) {
                Circle().fill(dotColor).frame(width: 7, height: 7)
                VStack(alignment: .leading, spacing: 2) {
                    Text(project.name).font(.callout).lineLimit(1)
                    Text(summary(of: project))
                        .font(.caption2).foregroundStyle(.secondary).lineLimit(1)
                }
                Spacer()
            }
            .padding(8)
            .background(Color.secondary.opacity(0.05),
                        in: RoundedRectangle(cornerRadius: 6))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

// ChatTabPicker isolates the chat observation from ProjectDetailView.
// The segmented picker needs a "Chat •" label when chat is active,
// but observing chat at the detail level meant every 120Hz flush
// re-evaluated the entire detail view (NavigationSplitView layout
// cascade). This tiny view contains the observation blast radius.
private struct ChatTabPicker: View {
    @ObservedObject var chat: PolarisChat
    @Binding var tab: ProjectDetailView.Tab

    var body: some View {
        Picker("", selection: $tab) {
            ForEach(ProjectDetailView.Tab.allCases, id: \.self) { t in
                Text(label(t)).tag(t)
            }
        }
        .pickerStyle(.segmented)
        .labelsHidden()
        .background {
            ForEach(Array(ProjectDetailView.Tab.allCases.prefix(9)
                .enumerated()), id: \.offset) { i, t in
                Button("") { tab = t }
                    .keyboardShortcut(
                        KeyEquivalent(Character("\(i + 1)")),
                        modifiers: .command)
                    .hidden()
            }
        }
    }

    private func label(_ t: ProjectDetailView.Tab) -> String {
        if t == .chat,
           chat.busy || !chat.streaming.isEmpty || !chat.thinking.isEmpty {
            return t.rawValue + " •"
        }
        return t.rawValue
    }
}

// ContentUnavailableCompat backports a minimal ContentUnavailableView
// (macOS 14+) so the package keeps its macOS 13 deployment target.
struct ContentUnavailableCompat: View {
    let title: String
    let systemImage: String
    let description: String

    var body: some View {
        VStack(spacing: 10) {
            Image(systemName: systemImage)
                .font(.system(size: 36)).foregroundStyle(.secondary)
            Text(title).font(.title3)
            Text(description).font(.callout).foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .padding()
    }
}

// BriefEditorView edits the standing directives file that
// `polaris brief --apply` propagates into every project's CLAUDE.md.
struct BriefEditorView: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss
    @State private var content = ""
    @State private var loaded = false
    @State private var saving = false
    @State private var dryRunOutput = ""
    @State private var lastError = ""

    private var directivesPath: String {
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        return "\(home)/Library/Application Support/polaris/directives.md"
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Standing Directives").font(.title2).bold()
                Spacer()
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding()

            Text("Edited here, propagated by `polaris brief --apply` into every project's CLAUDE.md.")
                .font(.caption).foregroundStyle(.secondary)
                .padding(.horizontal)

            Divider().padding(.top, 8)

            if !loaded {
                HStack { Spacer(); ProgressView(); Spacer() }
                    .padding()
            } else {
                CodeEditor(text: $content)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }

            if !lastError.isEmpty {
                Text(lastError).font(.caption).foregroundStyle(.red)
                    .padding(.horizontal)
            }

            Divider()

            HStack(spacing: 12) {
                Button("Dry-run (polaris brief)") {
                    Task { await dryRun() }
                }
                .disabled(saving)
                Button("Save & Apply") {
                    Task { await saveAndApply() }
                }
                .disabled(saving)
                if saving {
                    ProgressView().controlSize(.small)
                }
                Spacer()
            }
            .padding()

            if !dryRunOutput.isEmpty {
                ScrollView {
                    Text(dryRunOutput)
                        .font(.system(.caption, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(8)
                }
                .frame(maxHeight: 200)
                .background(Color.secondary.opacity(0.08),
                            in: RoundedRectangle(cornerRadius: 6))
                .padding(.horizontal)
                .padding(.bottom)
            }
        }
        .frame(width: 700, height: 600)
        .task { loadDirectives() }
    }

    private func loadDirectives() {
        if let data = FileManager.default.contents(atPath: directivesPath),
           let str = String(data: data, encoding: .utf8) {
            content = str
        } else {
            content = "# Standing directives\n\n(Write your directives here. They will be propagated to every project's CLAUDE.md by `polaris brief --apply`.)\n"
        }
        loaded = true
    }

    private func dryRun() async {
        saving = true
        lastError = ""
        do {
            try content.write(toFile: directivesPath, atomically: true,
                              encoding: .utf8)
        } catch {
            lastError = "write failed: \(error.localizedDescription)"
            saving = false
            return
        }
        let r = await PolarisExec.capture(
            polarisPath: model.polarisPath, ["brief"])
        dryRunOutput = r.output
        if !r.ok { lastError = "brief exited \(r.exitCode)" }
        saving = false
    }

    private func saveAndApply() async {
        saving = true
        lastError = ""
        do {
            try content.write(toFile: directivesPath, atomically: true,
                              encoding: .utf8)
        } catch {
            lastError = "write failed: \(error.localizedDescription)"
            saving = false
            return
        }
        let r = await PolarisExec.capture(
            polarisPath: model.polarisPath, ["brief", "--apply"])
        dryRunOutput = r.output
        if r.ok {
            model.flash("Directives applied to all projects")
        } else {
            lastError = "brief --apply exited \(r.exitCode)"
        }
        saving = false
    }
}

// RunnerPanelView is the runner daemon control surface.
// Start/stop the runner, view its status, configure options.
struct RunnerPanelView: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss
    @State private var status = ""
    @State private var loading = false
    @State private var autoExecute = false
    @State private var budgetRuns = "10"
    @State private var maxBudget = ""
    @State private var lastOutput = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Runner Control").font(.title2).bold()
                Spacer()
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding()

            Text("The runner drains the agent queue unattended. PLAN-ONLY by default; --auto-execute is opt-in.")
                .font(.caption).foregroundStyle(.secondary)
                .padding(.horizontal)

            Divider().padding(.top, 8)

            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    Group {
                        Text("Status").font(.headline)
                        if loading {
                            ProgressView().controlSize(.small)
                        } else if status.isEmpty {
                            Text("No status loaded yet.")
                                .font(.callout).foregroundStyle(.secondary)
                        } else {
                            Text(status)
                                .font(.system(.callout, design: .monospaced))
                                .textSelection(.enabled)
                        }
                    }

                    Divider()

                    Group {
                        Text("Configuration").font(.headline)
                        Toggle("Auto-execute (write permission)", isOn: $autoExecute)
                            .toggleStyle(.checkbox)
                        HStack {
                            Text("Budget runs:")
                            TextField("runs", text: $budgetRuns)
                                .textFieldStyle(.roundedBorder)
                                .frame(width: 80)
                            Text("Max budget USD:")
                            TextField("e.g. 5.00", text: $maxBudget)
                                .textFieldStyle(.roundedBorder)
                                .frame(width: 80)
                        }
                    }

                    Divider()

                    Group {
                        Text("Actions").font(.headline)
                        HStack(spacing: 12) {
                            Button("Start Runner") {
                                Task { await startRunner() }
                            }
                            Button("Kill All") {
                                Task { await kill() }
                            }
                            Button("Approve All") {
                                Task { await approveAll() }
                            }
                            Button("Install launchd") {
                                Task { await install() }
                            }
                        }
                    }

                    if !lastOutput.isEmpty {
                        Divider()
                        Text("Output").font(.headline)
                        Text(lastOutput)
                            .font(.system(.caption, design: .monospaced))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(8)
                            .background(Color.secondary.opacity(0.08),
                                        in: RoundedRectangle(cornerRadius: 6))
                    }
                }
                .padding()
            }
        }
        .frame(width: 680, height: 520)
        .task { await loadStatus() }
    }

    private func loadStatus() async {
        loading = true
        let r = await PolarisExec.capture(
            polarisPath: model.polarisPath, ["queue", "--json"])
        status = r.output
        loading = false
    }

    private func startRunner() async {
        loading = true
        var args = ["runner"]
        if autoExecute { args.append("--auto-execute") }
        if let n = Int(budgetRuns), n > 0 { args += ["--budget-runs", "\(n)"] }
        if !maxBudget.isEmpty { args += ["--max-budget-usd", maxBudget] }
        let r = await PolarisExec.capture(
            polarisPath: model.polarisPath, args)
        lastOutput = r.output
        if r.ok { model.flash("Runner started") }
        loading = false
    }

    private func kill() async {
        loading = true
        let r = await PolarisExec.capture(
            polarisPath: model.polarisPath, ["kill", "--all"])
        lastOutput = r.output
        if r.ok { model.flash("Kill signal sent") }
        loading = false
        await loadStatus()
    }

    private func approveAll() async {
        loading = true
        let r = await PolarisExec.capture(
            polarisPath: model.polarisPath, ["approve", "--all"])
        lastOutput = r.output
        if r.ok { model.flash("All plans approved") }
        loading = false
        await loadStatus()
    }

    private func install() async {
        loading = true
        var args = ["runner", "--install"]
        if autoExecute { args.append("--auto-execute") }
        let r = await PolarisExec.capture(
            polarisPath: model.polarisPath, args)
        lastOutput = r.output
        if r.ok { model.flash("Runner launchd agent installed") }
        loading = false
    }
}

// GlobalActivityView shows `polaris history --json --n 100` across all
// projects, grouped by day. Reached from the toolbar clock icon; the
// cross-project activity timeline that ActivityPaneView (per-project)
// doesn't cover.
struct GlobalActivityView: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss

    @State private var entries: [PolarisHistory.Entry] = []
    @State private var loading = true

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Image(systemName: "clock.arrow.circlepath").font(.title2)
                Text("Activity timeline").font(.title2).bold()
                Spacer()
                if loading {
                    ProgressView().controlSize(.small)
                }
                Button {
                    Task { await load() }
                } label: { Image(systemName: "arrow.clockwise") }
                .buttonStyle(.borderless).help("Refresh")
                .keyboardShortcut("r", modifiers: .command)
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding()

            Divider()

            if !loading && entries.isEmpty {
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
                                .padding(.horizontal, 12)
                                .padding(.top, 10).padding(.bottom, 4)
                            ForEach(group.entries) { e in
                                let (col, icon) = eventTone(e)
                                HStack(spacing: 10) {
                                    Image(systemName: icon)
                                        .foregroundStyle(col).font(.caption)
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
                                .padding(.horizontal, 12).padding(.vertical, 6)
                                Divider()
                            }
                        }
                    }
                }
            }
        }
        .frame(width: 680, height: 520)
        .task { await load() }
    }

    // Event color-coding: check_failed=red, recovered/finished=green/orange,
    // agent phases=blue, fallback=secondary.
    private func eventTone(_ e: PolarisHistory.Entry) -> (Color, String) {
        if let ok = e.detail?.ok {
            return ok ? (.green, "checkmark.circle.fill")
                      : (.red, "xmark.octagon.fill")
        }
        let ev = e.event.lowercased()
        if ev.contains("check_failed") || ev.contains("fail") || ev.contains("error") {
            return (.red, "xmark.octagon.fill")
        }
        if ev.contains("recover") {
            return (.green, "checkmark.circle.fill")
        }
        if ev.contains("finish") || ev.contains("complete") {
            return (.orange, "flag.fill")
        }
        if ev.contains("planning") || ev.contains("executing")
            || ev.contains("agent") || ev.contains("enqueue") {
            return (.blue, "brain")
        }
        return (.secondary, "circle.fill")
    }

    private struct DayGroup {
        let label: String
        let entries: [PolarisHistory.Entry]
    }

    private var groupedEntries: [DayGroup] {
        let cal = Calendar.current
        let fmt = ISO8601DateFormatter()
        fmt.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let fallback = ISO8601DateFormatter()
        var groups: [(String, [PolarisHistory.Entry])] = []
        var currentLabel = ""
        var currentBatch: [PolarisHistory.Entry] = []
        for e in entries {
            let date = fmt.date(from: e.ts) ?? fallback.date(from: e.ts)
            let label: String
            if let d = date {
                if cal.isDateInToday(d) { label = "Today" }
                else if cal.isDateInYesterday(d) { label = "Yesterday" }
                else {
                    let df = DateFormatter()
                    df.dateStyle = .medium; df.timeStyle = .none
                    label = df.string(from: d)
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
        let fmt = ISO8601DateFormatter()
        fmt.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let fallback = ISO8601DateFormatter()
        guard let d = fmt.date(from: ts) ?? fallback.date(from: ts) else {
            return String(ts.prefix(16))
        }
        let df = DateFormatter()
        df.timeStyle = .short; df.dateStyle = .none
        return df.string(from: d)
    }

    private func load() async {
        loading = true
        entries = await PolarisHistory.recent(
            polarisPath: model.polarisPath,
            project: nil,
            limit: 100)
        loading = false
    }
}
