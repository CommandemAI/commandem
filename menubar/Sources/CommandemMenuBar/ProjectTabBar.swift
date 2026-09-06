import SwiftUI

// ProjectTabBar consolidates the eleven detail tabs into a compact, left-aligned
// menu toolbar. The old control was a full-width 11-segment `.segmented` Picker:
// each segment was a cramped, often-truncated sliver and it ate an entire row of
// width. Here the two primary tabs (Chat, Actions) stay direct buttons and the
// other nine fold into Code / Activity / Insights pull-down menus -- five compact
// items instead of eleven segments, so the row reads cleanly and the space is no
// longer wasted. The active tab stays visible: the group whose member is selected
// shows that member's name and an accent tint.
//
// It still isolates chat observation here (the `•` busy dot on Chat). Observing
// the chat at ProjectDetailView level re-evaluated the whole detail view on every
// 120Hz streaming flush (a NavigationSplitView layout cascade); keeping the
// @ObservedObject in this tiny view contains that blast radius.
// TabLayoutPrefs: the user's tab-strip layout (VS Code-style customization,
// owner request 2026-07-27). Two prefs: hidden tabs (raw values, newline-sep)
// and group order (titles, newline-sep; unknown/missing titles keep default
// position). Parsed via a memoized keyed cache -- the strip renders per open
// pane per window body eval (render-path doctrine: no re-splitting per eval).
enum TabLayoutPrefs {
    static let hiddenKey = "commandem.tabHidden"
    static let orderKey = "commandem.tabGroupOrder"
    private static var cache: [String: [String]] = [:]

    static func list(_ raw: String) -> [String] {
        if let hit = cache[raw] { return hit }
        let v = raw.split(separator: "\n").map(String.init)
        if cache.count > 8 { cache.removeAll(keepingCapacity: true) }
        cache[raw] = v
        return v
    }

    /// ordered re-sorts `groups` by the saved title order; titles absent from
    /// the pref keep their default relative position, appended after the
    /// ordered ones only when the pref names at least one title. Pure, tested.
    static func ordered<T>(_ groups: [T], titles: (T) -> String, orderRaw: String) -> [T] {
        let want = list(orderRaw)
        guard !want.isEmpty else { return groups }
        var byTitle: [String: T] = [:]
        for g in groups { byTitle[titles(g)] = g }
        var out: [T] = []
        for t in want {
            if let g = byTitle.removeValue(forKey: t) { out.append(g) }
        }
        for g in groups where byTitle[titles(g)] != nil {
            byTitle.removeValue(forKey: titles(g))
            out.append(g)
        }
        return out
    }
}

struct ProjectTabBar: View {
    var chat: CommandemChat
    @Binding var tab: ProjectDetailView.Tab

    @AppStorage(TabLayoutPrefs.hiddenKey) private var hiddenRaw = ""
    @AppStorage(TabLayoutPrefs.orderKey) private var orderRaw = ""
    // Icons-only tabs (owner 2026-08-28): the strip grew to 8 groups (Chat/Code/
    // Terminal/Activity/Insights/Actions/Roadmap/Board) and overflows in a narrow
    // pane -- especially the companion (second) pane, where the tab menu became
    // hard to reach. Dropping the labels reclaims the space; each icon keeps a
    // hover tooltip so nothing is lost. Toggled here (right-click the strip) and
    // in Settings -> Layout.
    @AppStorage("commandem.tabBarIconsOnly") private var tabBarIconsOnly = false
    // Tab icon size (owner 2026-08-28): small|medium|large, applied to the tab
    // glyphs via .imageScale. Smaller also helps the strip fit more tabs.
    @AppStorage("commandem.tabIconSize") private var tabIconSizeRaw = "medium"

    private var tabImageScale: Image.Scale {
        switch tabIconSizeRaw {
        case "small": return .small
        case "large": return .large
        default: return .medium
        }
    }

    private typealias Tab = ProjectDetailView.Tab

    private struct Group {
        let title: String
        let icon: String
        let tabs: [Tab]
    }

    // Logical groups. Single-tab groups render as plain buttons; multi-tab
    // groups as pull-down menus.
    private let groups: [Group] = [
        Group(title: "Chat", icon: "bubble.left.and.bubble.right",
              tabs: [.chat]),
        Group(title: "Code", icon: "chevron.left.forwardslash.chevron.right",
              tabs: [.files, .search, .diff]),
        // Terminal gets its OWN top-level group (owner: "it seems buried") --
        // it was the 4th item in the Code pull-down, two clicks deep with no
        // terminal label. Now it's a first-class button with a terminal glyph.
        Group(title: "Terminal", icon: "terminal",
              tabs: [.shell]),
        Group(title: "Activity", icon: "clock",
              tabs: [.activity, .log, .history, .graph]),
        Group(title: "Insights", icon: "chart.bar",
              tabs: [.stats, .config, .notes, .links]),
        Group(title: "Actions", icon: "bolt",
              tabs: [.actions]),
        Group(title: "Roadmap", icon: "map",
              tabs: [.roadmap]),
        Group(title: "Board", icon: "envelope",
              tabs: [.board]),
    ]

    // The rendered layout: saved order applied, hidden tabs filtered, empty
    // groups dropped. If customization would hide EVERYTHING, the default
    // layout renders instead -- an empty tab bar is never a valid state.
    private var visibleGroups: [Group] {
        let hidden = Set(TabLayoutPrefs.list(hiddenRaw))
        let filtered = TabLayoutPrefs.ordered(groups, titles: { $0.title }, orderRaw: orderRaw)
            .compactMap { g -> Group? in
                let tabs = g.tabs.filter { !hidden.contains($0.rawValue) }
                return tabs.isEmpty ? nil : Group(title: g.title, icon: g.icon, tabs: tabs)
            }
        return filtered.isEmpty ? groups : filtered
    }

    var body: some View {
        let vis = visibleGroups
        // OVERFLOW HANDLING (owner 2026-08-28): the strip grew past what a narrow
        // pane can show. A horizontal ScrollView means it NEVER hard-clips -- when
        // the tabs don't fit, the strip scrolls instead of pushing tabs off/under
        // the edge. Fits-in-place when there's room (no visible scrollbar), and
        // icons-only + a smaller icon size keep it fitting in the common case.
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                ForEach(Array(vis.enumerated()), id: \.offset) { _, g in
                    groupView(g)
                }
            }
        }
        .background(shortcuts)
        // Right-click the strip to customize it, VS Code style: show/hide
        // any tab, reorder groups, reset. A hidden tab stays reachable via
        // the palette + cmd-shift-[] cycle; the layout is display, not access.
        .contextMenu {
            Toggle("Icons only", isOn: $tabBarIconsOnly)
            // Button rows + menuCheck, NOT a Picker: a Picker inside eager menu
            // content is an AppKit pop-up adaptor re-synced (with per-item AX
            // label resolution) on every menu build (the 2026-08-08 tray freeze).
            Menu("Icon size") {
                ForEach([("Small", "small"), ("Medium", "medium"), ("Large", "large")], id: \.1) { label, tag in
                    Button { tabIconSizeRaw = tag } label: {
                        menuCheck(label, selected: tabIconSizeRaw == tag)
                    }
                }
            }
            Divider()
            ForEach(Array(groups.enumerated()), id: \.offset) { _, g in
                Menu(g.title) {
                    ForEach(g.tabs, id: \.self) { t in
                        Button {
                            toggleHidden(t)
                        } label: {
                            if !Set(TabLayoutPrefs.list(hiddenRaw)).contains(t.rawValue) {
                                menuCheck(t.rawValue, selected: true)
                            } else {
                                Text(t.rawValue)
                            }
                        }
                    }
                    Divider()
                    Button("Move group left") { moveGroup(g.title, by: -1) }
                    Button("Move group right") { moveGroup(g.title, by: 1) }
                }
            }
            Divider()
            Button("Reset tab layout") {
                hiddenRaw = ""
                orderRaw = ""
            }
        }
    }

    private func toggleHidden(_ t: Tab) {
        var hidden = Set(TabLayoutPrefs.list(hiddenRaw))
        if hidden.contains(t.rawValue) {
            hidden.remove(t.rawValue)
        } else {
            // Never allow hiding the last visible tab.
            let visibleCount = Tab.allCases.count - hidden.count
            guard visibleCount > 1 else { return }
            hidden.insert(t.rawValue)
        }
        hiddenRaw = hidden.sorted().joined(separator: "\n")
    }

    private func moveGroup(_ title: String, by delta: Int) {
        var order = TabLayoutPrefs.list(orderRaw)
        if order.isEmpty { order = groups.map(\.title) }
        guard let idx = order.firstIndex(of: title) else {
            order.append(title)
            return moveGroup(title, by: delta)
        }
        let to = idx + delta
        guard to >= 0, to < order.count else { return }
        order.swapAt(idx, to)
        orderRaw = order.joined(separator: "\n")
    }

    @ViewBuilder
    private func groupView(_ g: Group) -> some View {
        let active = g.tabs.contains(tab)
        if g.tabs.count == 1 {
            let t = g.tabs[0]
            Button { tab = t } label: {
                HStack(spacing: 0) {
                    Label(t.rawValue, systemImage: g.icon)
                        .imageScale(tabImageScale)
                        .tabLabel(iconsOnly: tabBarIconsOnly)
                    if t == .chat { ChatTabLiveDot(chat: chat) }
                }
                .fontWeight(active ? .semibold : .regular)
            }
            .buttonStyle(.bordered)
            .tint(active ? .accentColor : nil)
            .fixedSize()
            .help(t.rawValue) // names the icon on hover (esp. in icons-only mode)
        } else {
            Menu {
                ForEach(g.tabs, id: \.self) { t in
                    Button { tab = t } label: {
                        // A checkmark marks the active member inside the menu.
                        if tab == t {
                            menuCheck(t.rawValue, selected: true)
                        } else {
                            Text(t.rawValue)
                        }
                    }
                }
            } label: {
                // When a member is active, the menu shows ITS name (so the
                // toolbar reflects the current view), else the group name.
                Label(active ? tab.rawValue : g.title, systemImage: g.icon)
                    .fontWeight(active ? .semibold : .regular)
                    .imageScale(tabImageScale)
                    .tabLabel(iconsOnly: tabBarIconsOnly)
                    .help(active ? tab.rawValue : g.title)
            }
            // DO NOT restore `.menuStyle(.button)` + `.buttonStyle(.bordered)`
            // here. A custom ButtonStyle on a `.button`-styled Menu makes SwiftUI
            // rebuild the ENTIRE menu item list on every layout pass, and because
            // both the label and the items are Label(systemImage:), each rebuild
            // re-resolves every SF-Symbol's localized accessibility description
            // (AXSwiftUIDescriptionForSymbolName -> CoreFoundation string tables).
            // That pegged the main thread at ~100% CPU -- AMPLIFIED because this
            // tab bar renders once PER open chat pane, so 3 pinned panes = 3
            // concurrent storms (root-caused from a live `sample`). Exact same
            // bug + fix as the "/" composer menu; `.borderlessButton` never
            // storms. Border parity with the single-tab buttons is traded away
            // deliberately -- a flat menu button beats a frozen app.
            .menuStyle(.borderlessButton)
            .tint(active ? .accentColor : nil)
            .fixedSize()
        }
    }

    // (buttonTitle is gone: it read chat.busy/streaming/thinking in THIS
    // view's body, and under @Observable a body read subscribes -- so every
    // streaming FLUSH re-evaluated the whole tab strip and re-synced its
    // popup adaptors with per-item AX resolution (the 2026-08-09
    // detail:Roadmap capture's 308-sample AppKitPopUpAdaptor branch; the
    // strip renders once per open pane, multiplying it). The live dot now
    // lives in the ChatTabLiveDot leaf below, the StreamingTail discipline.)

    // Preserve Cmd-1..9 (first nine tabs in declaration order) as hidden
    // accelerators, unchanged from the old picker so muscle memory survives.
    private var shortcuts: some View {
        ForEach(Array(Tab.allCases.prefix(9).enumerated()), id: \.offset) { i, t in
            Button("") { tab = t }
                .keyboardShortcut(
                    KeyEquivalent(Character("\(i + 1)")), modifiers: .command)
                .hidden()
        }
    }
}

// The ONLY view allowed to read the hot chat properties for the tab strip
// (StreamingTail discipline): a token flush invalidates this two-character
// leaf, never the strip that hosts three popup-adaptor menus. busy flips at
// turn boundaries; streaming/thinking are per-flush -- reading them anywhere
// coarser re-creates the 2026-08-09 popup re-sync cost.
struct ChatTabLiveDot: View {
    var chat: CommandemChat
    var body: some View {
        if chat.busy || !chat.streaming.isEmpty || !chat.thinking.isEmpty {
            Text(" •")
        }
    }
}

private extension View {
    /// Icons-only vs title+icon, chosen at runtime. A conditional `.labelStyle`
    /// needs @ViewBuilder branching because the two styles are different types.
    @ViewBuilder func tabLabel(iconsOnly: Bool) -> some View {
        if iconsOnly {
            labelStyle(.iconOnly)
        } else {
            labelStyle(.titleAndIcon)
        }
    }
}
