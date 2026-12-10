import SwiftUI

// Customizable keyboard shortcuts for the desktop window.
//
// The package targets macOS 13, where `.onKeyPress` (14+) isn't
// available, so shortcuts are modifier-based via `.keyboardShortcut`.
// Those stay active even while a text field is focused, hence the
// ⌘-based defaults (safe to press while typing). Each binding (key +
// modifiers) persists in UserDefaults so it survives relaunch and is
// editable in the Keyboard Shortcuts settings sheet. Plain arrow keys
// already navigate a focused List natively, so nav needs no binding.

enum KBAction: String, CaseIterable, Identifiable {
    case openSelected, ackSelected, snoozeSelected
    case commandPalette, prevProject, nextProject
    // notificationCenter opens the unified notification center super-pane
    // (phase 138) -- one ranked stream of everything that needs you.
    case notificationCenter
    // projectSwitcher is the RECENCY sibling of prev/nextProject: prev/next walk
    // the sidebar as PAINTED (positional), the switcher jumps between the 2-3
    // projects you are actually alternating between (MRU), Cmd-Tab style. Its
    // binding is a HELD chord (default ⌃⇥): the first press jumps to the
    // previous project, holding ⌃ and repeating ⇥ advances down the MRU list,
    // releasing ⌃ commits. See ProjectSwitcher.swift.
    case projectSwitcher
    var id: String { rawValue }

    var title: String {
        switch self {
        case .openSelected:   return "Open selected project"
        case .ackSelected:    return "Dismiss selected from attention"
        case .snoozeSelected: return "Snooze selected (24h)"
        case .commandPalette: return "Open command palette"
        case .prevProject:    return "Select previous project"
        case .nextProject:    return "Select next project"
        case .projectSwitcher: return "Recent-project switcher (hold to cycle)"
        case .notificationCenter: return "Open notification center"
        }
    }

    var defaultBinding: KeyBinding {
        switch self {
        case .openSelected:   return KeyBinding(key: "o", cmd: true)
        case .ackSelected:    return KeyBinding(key: "d", cmd: true)
        case .snoozeSelected: return KeyBinding(key: "e", cmd: true)
        case .commandPalette: return KeyBinding(key: "p", cmd: true)
        case .prevProject:    return KeyBinding(key: "[", cmd: true)
        case .nextProject:    return KeyBinding(key: "]", cmd: true)
        // ⌃⇥ (Ctrl-Tab): VS Code's "Open Previous Editor in MRU" chord, free in
        // this app (Cmd-Tab is the OS app switcher; Ctrl-Tab isn't used here).
        // Ctrl is the held modifier whose release commits the selection.
        case .projectSwitcher: return KeyBinding(key: "tab", ctrl: true)
        // ⌘⇧B (bell): free -- ⌘B is the sidebar toggle, ⌘⇧B is unused.
        case .notificationCenter: return KeyBinding(key: "b", cmd: true, shift: true)
        }
    }
}

// KeyBinding is a key plus modifier flags. `key` is a single letter or a
// named key ("return"/"space"); everything else is treated as the first
// character.
struct KeyBinding: Equatable {
    var key: String
    var cmd = false
    var opt = false
    var ctrl = false
    var shift = false

    var keyEquivalent: KeyEquivalent {
        switch key {
        case "return": return .return
        case "space": return .space
        case "tab": return .tab
        default:
            return KeyEquivalent(key.lowercased().first ?? "?")
        }
    }

    var modifiers: EventModifiers {
        var m: EventModifiers = []
        if cmd { m.insert(.command) }
        if opt { m.insert(.option) }
        if ctrl { m.insert(.control) }
        if shift { m.insert(.shift) }
        return m
    }

    // "cmd+opt+d" — the on-disk form.
    var serialized: String {
        var parts: [String] = []
        if cmd { parts.append("cmd") }
        if opt { parts.append("opt") }
        if ctrl { parts.append("ctrl") }
        if shift { parts.append("shift") }
        parts.append(key)
        return parts.joined(separator: "+")
    }

    static func parse(_ s: String) -> KeyBinding? {
        let parts = s.split(separator: "+").map(String.init)
        guard let key = parts.last, !key.isEmpty else { return nil }
        // The key must be a single character or a known named key — this
        // rejects malformed forms like "cmd+" (where split drops the
        // trailing empty and "cmd" would masquerade as the key).
        guard key.count == 1 || key == "return" || key == "space" || key == "tab" else { return nil }
        var b = KeyBinding(key: key)
        for p in parts.dropLast() {
            switch p {
            case "cmd": b.cmd = true
            case "opt": b.opt = true
            case "ctrl": b.ctrl = true
            case "shift": b.shift = true
            default: break
            }
        }
        return b
    }

    // Human glyph form like "⌘D" / "⌘⏎".
    var display: String {
        var s = ""
        if ctrl { s += "⌃" }
        if opt { s += "⌥" }
        if shift { s += "⇧" }
        if cmd { s += "⌘" }
        switch key {
        case "return": s += "⏎"
        case "space": s += "␣"
        case "tab": s += "⇥"
        default: s += key.uppercased()
        }
        return s
    }

    var hasModifier: Bool { cmd || opt || ctrl || shift }
}

enum KeyBindingsPrefs {
    static func storeKey(_ a: KBAction) -> String { "commandem.kb.\(a.rawValue)" }

    static func binding(for a: KBAction) -> KeyBinding {
        if let raw = TestPrefsOverride.defaults.string(forKey: storeKey(a)),
           let b = KeyBinding.parse(raw) {
            return b
        }
        return a.defaultBinding
    }

    static func set(_ b: KeyBinding, for a: KBAction) {
        TestPrefsOverride.defaults.set(b.serialized, forKey: storeKey(a))
    }

    static func reset(_ a: KBAction) {
        TestPrefsOverride.defaults.removeObject(forKey: storeKey(a))
    }
}

// App commands begin unassigned unless a familiar platform shortcut already
// exists. This gives every static palette command and every detail tab a place
// in the shortcut editor without manufacturing dozens of surprising defaults.
struct KBCommandAction: Identifiable, Equatable {
    let id: String
    let title: String
    let command: String
    let defaultBinding: KeyBinding?

    init(_ id: String, _ title: String, _ command: String,
         _ defaultBinding: KeyBinding? = nil) {
        self.id = id
        self.title = title
        self.command = command
        self.defaultBinding = defaultBinding
    }

    static let palette: [KBCommandAction] = [
        .init("overview", "All projects", "palette:overview"),
        .init("peerReviews", "Peer review workspace", "reviews"),
        // Command id stays "roadmapBoard" so saved shortcuts keep working.
        .init("roadmapBoard", "Plan", "roadmapBoard"),
        // New id; no shortcut was saved before. PaletteTableTests pins the slot.
        .init("bots", "Bots", "bots"),
        // Id "agentRuns" is frozen (saved shortcuts); it now opens the Bridge.
        .init("agentRuns", ProductWorkspace.bridge.title, "bridge",
              KeyBinding(key: "b", cmd: true, opt: true)),
        // Id "branchReview" is frozen (saved shortcuts); it now opens Review.
        .init("branchReview", ProductWorkspace.review.title, "review",
              KeyBinding(key: "r", cmd: true, opt: true)),
        .init("runner", "Runner settings", "runner"),
        .init("home", "Bridge (alternate shortcut)", "home"),
        .init("broadcast", "Broadcast across projects", "broadcast"),
        .init("announce", "Announce to active chats", "announce"),
        .init("runMonitor", "Run signals", "runMonitor"),
        .init("gitRollup", ProductPaneName.gitAcrossProjects, "gitRollup"),
        .init("brief", ProductPaneName.standingDirectives, "brief"),
        .init("health", "Engineering health", "health"),
        .init("monitor", ProductWorkspace.monitor.title, "monitor"),
        .init("matrix", ProductWorkspace.matrix.title, "allGraph"),
        .init("experiments", ProductWorkspace.experiments.title, "experiments"),
        .init("fleet", ProductWorkspace.fleet.title, "fleet"),
        .init("usage", "Provider usage", "usage"),
        .init("settings", "Settings", "settings"),
        .init("insights", "Activity chart", "insights"),
        .init("activity", "Log", "activity"),
        .init("approvals", "Tool approvals", "approvals"),
        .init("inbox", "Review inbox", "inbox"),
        .init("receipts", "Run receipts", "receipts"),
        .init("addProject", "Add project", "add"),
        // Keep the command ID for existing user key bindings.
        .init("saveWorkspace", "Save current view", "saveWorkspace"),
        .init("guidedProject", "New project (guided)", "guidedNew"),
        // Added so every row of PaletteTable has a shortcut slot (the test
        // PaletteTableTests pins it). Ids are new; none were saved before.
        .init("notifications", "Notifications", "notifications"),
        .init("week", "Week (weekly review)", "week"),
        .init("credentials", "Credentials", "credentials"),
        .init("fleetTerminal", "Fleet terminal", "fleetTerminal"),
        .init("automations", ProductWorkspace.automations.title, "automations"),
        .init("discover", "Discover recipes", "discover"),
        .init("configureProfiles", "Configure Profiles", ConfigurationDestination.profiles.windowCommand),
        .init("configureLoadouts", "Configure Loadouts", ConfigurationDestination.loadouts.windowCommand),
        .init("configureSecurity", "Configure Security", ConfigurationDestination.security.windowCommand),
        .init("configureAllSettings", "All Settings", ConfigurationDestination.allSettings.windowCommand),
        .init("launchSquadron", "Launch squadron", "launchSquadron"),
        .init("importFolder", "Import from a folder", "importFolder"),
        .init("newGroup", "New group", "newGroup"),
        .init("manageGroups", "Manage groups", "manageGroups"),
        .init("savedViews", "Saved Views", "savedViews"),
        .init("changelog", "What's new", "changelog"),
    ]

    static let navigation: [KBCommandAction] = [
        // General local UI actions shared by menus, optional key overrides and
        // the pane-aware desktop gesture adapter. Existing default menu chords
        // stay with their current native handlers.
        .init("previousChatTab", "Previous tab", "chatTab:prev"),
        .init("nextChatTab", "Next tab", "chatTab:next"),
        // Chrome's tab search chord is Cmd-Shift-A, which Home already owns for
        // "focus the first approval"; Cmd-Option-A is free (checked against
        // every default and hard-coded shortcut).
        // Cycle the Admiral's Guard's ACTIVE members (standby and parked are
        // skipped). Cmd-Ctrl-[ and ] are free (checked against every default,
        // the Cmd-Opt-[ ] detail-tab chords and the menu shortcuts).
        .init("previousGuardMember", "Previous active Guard member", "guard:prev",
              KeyBinding(key: "[", cmd: true, ctrl: true)),
        .init("nextGuardMember", "Next active Guard member", "guard:next",
              KeyBinding(key: "]", cmd: true, ctrl: true)),
        .init("searchChatTabs", "Search tabs", "chatTab:search",
              KeyBinding(key: "a", cmd: true, opt: true)),
        .init("previousVisibleProject", "Previous project", "project:prev"),
        .init("nextVisibleProject", "Next project", "project:next"),
        // Free chord (checked against every default and hard-coded shortcut). Not
        // plain Cmd-J: that is "Jump to Selection" in text views.
        // rebindable like the rest. The toolbar lane owns the digit chords.
        .init("nextWaiting", "Next item waiting on you", "nextWaiting",
              KeyBinding(key: "j", cmd: true, shift: true)),
        .init("closeCurrentTab", "Close tab", "chatTab:close"),
        .init("undoClosedTab", ReopenClosedTab.keyBindingTitle, "chatTab:undoClose"),
        .init("toggleSidebar", "Toggle current / condensed sidebar", "sidebar:toggle",
              KeyBinding(key: "b", cmd: true)),
        .init("toggleSecondPane", "Toggle second pane", "toggleSecondPane",
              KeyBinding(key: "\\", cmd: true)),
        // Maximize / restore the focused pane (owner, 2026-12-08). Cmd-Shift-Return
        // is free (checked against every default and hard-coded shortcut).
        .init("togglePaneMaximize", "Maximize or restore the focused pane", "pane:toggleMaximize",
              KeyBinding(key: "return", cmd: true, shift: true)),
        .init("quickOpenFiles", "Quick Open project files", "quickOpen",
              KeyBinding(key: "o", cmd: true, shift: true)),
        .init("previousTab", "Previous detail tab", "tab:cyclePrev",
              KeyBinding(key: "[", cmd: true, opt: true)),
        .init("nextTab", "Next detail tab", "tab:cycleNext",
              KeyBinding(key: "]", cmd: true, opt: true)),
        .init("filterAll", "Sidebar filter: All", "filter:all",
              KeyBinding(key: "1", cmd: true, ctrl: true)),
        .init("filterAttention", "Sidebar filter: Attention", "filter:attention",
              KeyBinding(key: "2", cmd: true, ctrl: true)),
        .init("filterActive", "Sidebar filter: Active", "filter:active",
              KeyBinding(key: "3", cmd: true, ctrl: true)),
        .init("shortcutGuide", "Keyboard shortcuts", "shortcuts",
              KeyBinding(key: "/", cmd: true)),
        .init("conceptGuide", "Guide (help / concepts)", "help",
              KeyBinding(key: "/", cmd: true, shift: true)),
    ]

    /// Every detail destination in toolbar order. Ids stay `tab<RawValue>`
    /// so a customized (or cleared) binding keeps applying. They carry NO
    /// default digit: visible toolbar positions belong to `toolbarButtons` below.
    static let tabs: [KBCommandAction] = ToolbarShortcuts.menuOrder.map { tab in
        KBCommandAction("tab\(tab.rawValue)", "Open \(tab.displayName) tab", "tab:\(tab.rawValue)")
    }

    /// The per-project Plan / Monitor / Review buttons as individually
    /// bindable actions (no default digit; `toolbarButtons` own those). A
    /// section action opens the section's remembered entry, the same path its
    /// button takes, so it cannot ride a `tab<RawValue>` id: Plan and Review
    /// both begin on the Roadmap tab. Ids are `section<Title>`.
    static let sections: [KBCommandAction] = ProjectTabBar.groups.compactMap { group in
        guard let section = group.section else { return nil }
        return KBCommandAction("section\(section.key)", "Open \(section.title): this project",
                               "section:\(ProjectSectionMemory.sectionKey(section))")
    }

    /// A numbered shortcut opens the Nth visible toolbar button
    /// (`bar:<N>`), following saved order and hidden panes. Ids are
    /// `toolbarButton<N>`; the number of actions equals the default group count.
    static let toolbarButtons: [KBCommandAction] = (1...ToolbarShortcuts.maxGroupDigit).compactMap { n in
        guard n <= ProjectTabBar.groups.count else { return nil }
        return KBCommandAction("toolbarButton\(n)", "Open toolbar button \(n)", "bar:\(n)",
                               KeyBinding(key: String(n), cmd: true))
    }

    /// Loadout switching for the focused chat. Next/Previous carry the only
    /// defaults (checked free against every default and fixed shortcut);
    /// the numbered ones are unassigned so they never steal a chord.
    static let loadouts: [KBCommandAction] = [
        .init("loadoutNext", "Next Loadout", "loadout:next", KeyBinding(key: "l", cmd: true, shift: true)),
        .init("loadoutPrevious", "Previous Loadout", "loadout:prev",
              KeyBinding(key: "l", cmd: true, opt: true, shift: true)),
    ] + (1...9).map { KBCommandAction("loadout\($0)", "Loadout \($0)", "loadout:\($0)") }

    static let all = palette + navigation + tabs + sections + toolbarButtons + loadouts
}

/// Toolbar-derived tab navigation: default digit shortcuts, the Tab menu
/// order, and next/previous order. One place, derived from the toolbar group
/// table so the three can never disagree.
enum ToolbarShortcuts {
    /// Numbered bindings follow the visible group order, including the user's
    /// saved ordering and hidden groups. The default order is Chat, Bridge,
    /// Plan, Review, Code, and Terminal.
    static let maxGroupDigit = 8

    enum ButtonTarget: Equatable {
        case section(ProjectNavStrip.Section)
        case tab(ProjectDetailView.Tab)
    }

    /// What Cmd-`index` (1-based) opens: the Nth visible button; a section
    /// button opens its remembered entry, Code its first visible tab. nil when
    /// the bar has fewer buttons.
    static func buttonTarget(index: Int, hiddenRaw: String, orderRaw: String) -> ButtonTarget? {
        let visible = TabLayoutPrefs.visibleGroups(ProjectTabBar.groups, hiddenRaw: hiddenRaw, orderRaw: orderRaw)
        guard index >= 1, index <= visible.count else { return nil }
        let group = visible[index - 1]
        if let section = group.section { return .section(section) }
        return group.tabs.first.map { .tab($0) }
    }

    /// "Chat ⌘1, Overview ⌘2, ..." for Help, from the live group table and the
    /// saved layout (what the bar shows, in its order).
    static func helpSummary(hiddenRaw: String, orderRaw: String) -> String {
        TabLayoutPrefs.visibleGroups(ProjectTabBar.groups, hiddenRaw: hiddenRaw, orderRaw: orderRaw)
            .prefix(maxGroupDigit).enumerated().map { "\($1.label) ⌘\($0 + 1)" }.joined(separator: ", ")
    }

    static var helpSummary: String {
        let d = TestPrefsOverride.defaults
        return helpSummary(hiddenRaw: d.string(forKey: TabLayoutPrefs.hiddenKey) ?? "",
                           orderRaw: d.string(forKey: TabLayoutPrefs.orderKey) ?? "")
    }

    /// Every destination in toolbar order; any tab missing from the group
    /// table is appended so it stays reachable.
    static var menuOrder: [ProjectDetailView.Tab] {
        let grouped = uniquing(ProjectTabBar.groups.flatMap(\.tabs))
        let rest = ProjectDetailView.Tab.allCases.filter { !grouped.contains($0) }
        return grouped + rest
    }

    /// First appearance wins: Roadmap sits in both Plan and Review.
    private static func uniquing(_ tabs: [ProjectDetailView.Tab]) -> [ProjectDetailView.Tab] {
        var seen = Set<ProjectDetailView.Tab>()
        return tabs.filter { seen.insert($0).inserted }
    }

    /// Next/previous order: the VISIBLE toolbar (saved order, hidden skipped).
    static func cycleOrder(hiddenRaw: String, orderRaw: String) -> [ProjectDetailView.Tab] {
        uniquing(TabLayoutPrefs.visibleGroups(ProjectTabBar.groups, hiddenRaw: hiddenRaw, orderRaw: orderRaw)
            .flatMap(\.tabs))
    }
}

enum KBCommandPrefs {
    static func storeKey(_ action: KBCommandAction) -> String {
        "commandem.kb.command.\(action.id)"
    }

    static func binding(for action: KBCommandAction) -> KeyBinding? {
        let defaults = TestPrefsOverride.defaults
        guard defaults.object(forKey: storeKey(action)) != nil else {
            return action.defaultBinding
        }
        let raw = defaults.string(forKey: storeKey(action)) ?? ""
        return raw.isEmpty ? nil : KeyBinding.parse(raw)
    }

    static func set(_ binding: KeyBinding?, for action: KBCommandAction) {
        TestPrefsOverride.defaults.set(binding?.serialized ?? "", forKey: storeKey(action))
    }

    static func reset(_ action: KBCommandAction) {
        TestPrefsOverride.defaults.removeObject(forKey: storeKey(action))
    }
}

/// A short "what keyboard shortcut already does this" hint, read live so a
/// rebind in the shortcuts editor is reflected immediately. Two registries
/// back the two gesture-binding ActionRef families this app has: a
/// KBCommandAction (palette/nav/tab commands, unassigned by default unless
/// given one) and a KBAction (sidebar open/ack/snooze, always has a
/// default). Kept id-based (not ActionRef-based) so this file doesn't need
/// to import GestureContract just to spell the dispatch; callers that hold
/// an ActionRef switch on its family and call the matching overload.
enum KBShortcutHint {
    static let unassigned = "no shortcut"

    /// nil when no command is registered under this id; `unassigned` when
    /// the command exists but currently has no binding.
    static func display(forCommandID id: String) -> String? {
        guard let action = KBCommandAction.all.first(where: { $0.id == id }) else { return nil }
        guard let binding = KBCommandPrefs.binding(for: action) else { return unassigned }
        return binding.display
    }

    /// nil when no sidebar KBAction is registered under this id. A KBAction
    /// always resolves to a binding (its own default, if never overridden).
    static func display(forActionID id: String) -> String? {
        guard let action = KBAction(rawValue: id) else { return nil }
        return KeyBindingsPrefs.binding(for: action).display
    }
}

// KeyBindingsView is the editor sheet: one row per action with a key
// field, modifier toggles, the live glyph, and a reset. A binding with
// no modifier is allowed but flagged (it would fire while typing).
struct KeyBindingsView: View {
    var commandsOnly = false // visual-harness focus; production uses the full editor
    @Environment(\.dismiss) private var dismiss
    // Re-read on every change so the displayed glyphs update live.
    @State private var refresh = 0

    // Fixed shortcuts, shown for discoverability (not user-editable).
    static let builtins: [(String, String)] = [
        ("New window (opens as a tab)", "⌘N"),
        ("New project", "⌘⇧N"),
        ("New chat tab", "⌘T"),
        ("Previous / next chat tab", "⌥⇧⇥ · ⌥⇥"),
        ("Find in conversation", "⌘F"),
        ("Recall last message (empty composer)", "↑"),
        ("Move selection", "↑ · ↓"),
        ("Send message", "⏎"),
        ("New line in message", "⇧⏎"),
    ]

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Label("Keyboard shortcuts", systemImage: "keyboard")
                    .font(.headline)
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
            }
            .padding()
            Divider()

            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    if !commandsOnly {
                        Text("Act on the selected sidebar project. Arrow keys move the selection.")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                        ForEach(KBAction.allCases) { action in
                            KBRow(action: action, refresh: $refresh)
                            Divider()
                        }
                    }

                    Text("Commands and tabs")
                        .font(.caption).foregroundStyle(.secondary)
                        .padding(.top, Space.xs)
                    Text("Unassigned commands stay available in Quick Open. Turn one on to give it a shortcut.")
                        .font(.caption2).foregroundStyle(.tertiary)
                    ForEach(KBCommandAction.all) { action in
                        KBCommandRow(action: action, refresh: $refresh)
                        Divider()
                    }

                    if !commandsOnly {
                        Text("Built-in").font(.caption).foregroundStyle(.secondary).padding(.top, Space.xs)
                        ForEach(Self.builtins, id: \.0) { name, key in
                            HStack {
                                Text(name)
                                Spacer()
                                Text(key)
                                    .font(.system(.caption, design: .monospaced))
                                    .foregroundStyle(.secondary)
                            }
                        }
                    }
                }
                .padding()
            }
        }
        .frame(width: 520, height: 620)
    }
}

private struct KBCommandRow: View {
    let action: KBCommandAction
    @Binding var refresh: Int
    @State private var binding: KeyBinding?
    @State private var keyText = ""

    init(action: KBCommandAction, refresh: Binding<Int>) {
        self.action = action
        _refresh = refresh
        _binding = State(initialValue: KBCommandPrefs.binding(for: action))
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack {
                Toggle(action.title, isOn: Binding(
                    get: { binding != nil },
                    set: { enabled in
                        binding = enabled
                            ? (action.defaultBinding ?? suggestedBinding()) : nil
                        syncText(); save()
                    }))
                Spacer()
                if let binding {
                    Text(binding.display)
                        .font(.system(.body, design: .monospaced).weight(.semibold))
                        .padding(.horizontal, Space.sm).padding(.vertical, 2)
                        .background(Color.secondary.opacity(0.15))
                        .clipShape(RoundedRectangle(cornerRadius: Radius.sm))
                } else {
                    Text("Unassigned").font(.caption).foregroundStyle(.tertiary)
                }
            }
            if binding != nil {
                HStack(spacing: 10) {
                    modToggle("⌘", \.cmd)
                    modToggle("⌥", \.opt)
                    modToggle("⌃", \.ctrl)
                    modToggle("⇧", \.shift)
                    TextField("key", text: $keyText)
                        .frame(width: 44)
                        .onChange(of: keyText) { _ in commitKey() }
                    Spacer()
                    Button("Reset") {
                        KBCommandPrefs.reset(action)
                        binding = action.defaultBinding
                        syncText(); bump()
                    }
                    .font(.caption)
                }
            }
        }
        .onAppear(perform: syncText)
    }

    private func suggestedBinding() -> KeyBinding {
        let key = action.title.lowercased().first(where: { $0.isLetter || $0.isNumber }) ?? "?"
        return KeyBinding(key: String(key), cmd: true, opt: true, shift: true)
    }

    private func modToggle(_ glyph: String, _ kp: WritableKeyPath<KeyBinding, Bool>) -> some View {
        Toggle(glyph, isOn: Binding(
            get: { binding?[keyPath: kp] ?? false },
            set: { value in
                guard var b = binding else { return }
                b[keyPath: kp] = value; binding = b; save()
            }))
            .toggleStyle(.button)
            .font(.system(.caption, design: .monospaced))
    }

    private func syncText() {
        guard let b = binding else { keyText = ""; return }
        switch b.key {
        case "return": keyText = "⏎"
        case "space": keyText = "␣"
        case "tab": keyText = "⇥"
        default: keyText = b.key.uppercased()
        }
    }

    private func commitKey() {
        guard var b = binding,
              let c = keyText.trimmingCharacters(in: .whitespaces).lowercased().first else { return }
        let next = String(c)
        guard b.key != next else { return }
        b.key = next; binding = b
        keyText = String(c).uppercased()
        save()
    }

    private func save() {
        KBCommandPrefs.set(binding, for: action)
        bump()
    }

    private func bump() { refresh &+= 1 }
}

private struct KBRow: View {
    let action: KBAction
    @Binding var refresh: Int

    @State private var binding: KeyBinding = KeyBinding(key: "?")
    @State private var keyText = ""

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack {
                Text(action.title)
                Spacer()
                Text(binding.display)
                    .font(.system(.body, design: .monospaced).weight(.semibold))
                    .padding(.horizontal, Space.sm).padding(.vertical, 2)
                    .background(binding.hasModifier ? Color.secondary.opacity(0.15) : Color.orange.opacity(0.2))
                    .clipShape(RoundedRectangle(cornerRadius: Radius.sm))
            }
            HStack(spacing: 10) {
                modToggle("⌘", \.cmd)
                modToggle("⌥", \.opt)
                modToggle("⌃", \.ctrl)
                modToggle("⇧", \.shift)
                TextField("key", text: $keyText)
                    .frame(width: 44)
                    .onChange(of: keyText) { _ in commitKey() }
                Spacer()
                Button("Reset") {
                    KeyBindingsPrefs.reset(action)
                    load()
                    bump()
                }
                .font(.caption)
            }
            if !binding.hasModifier {
                Text("No modifier; this fires while typing in any field.")
                    .font(.caption2)
                    .foregroundStyle(.orange)
            }
        }
        .onAppear(perform: load)
    }

    private func modToggle(_ glyph: String, _ kp: WritableKeyPath<KeyBinding, Bool>) -> some View {
        Toggle(glyph, isOn: Binding(
            get: { binding[keyPath: kp] },
            set: { binding[keyPath: kp] = $0; save() }))
            .toggleStyle(.button)
            .font(.system(.caption, design: .monospaced))
    }

    private func load() {
        binding = KeyBindingsPrefs.binding(for: action)
        switch binding.key {
        case "return": keyText = "⏎"
        case "space":  keyText = "␣"
        case "tab":    keyText = "⇥"
        default:       keyText = binding.key.uppercased()
        }
    }

    private func commitKey() {
        let t = keyText.trimmingCharacters(in: .whitespaces)
        guard let c = t.lowercased().first else { return }
        guard binding.key != String(c) else { return }
        binding.key = String(c)
        // Keep the field showing a single uppercased char.
        keyText = String(c).uppercased()
        save()
    }

    private func save() {
        KeyBindingsPrefs.set(binding, for: action)
        bump()
    }

    private func bump() { refresh &+= 1 }
}
