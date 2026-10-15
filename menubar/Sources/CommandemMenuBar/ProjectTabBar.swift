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

    // The @AppStorage reads (hidden tabs, group order, icons-only, icon
    // size) now live on `ProjectGroupBarHost`, which owns the AppKit host --
    // this struct is a thin pass-through (mirrors ChatTabStrip's own split
    // with ChatTabBarHost in Phase 1). TabLayoutPrefs' hiddenKey/orderKey
    // keys, and the "commandem.tabBarIconsOnly"/"commandem.tabIconSize"
    // keys, are UNCHANGED -- no migration, same persisted prefs.

    typealias Tab = ProjectDetailView.Tab

    /// Non-private (was `private struct Group`) and `groups` is now `static`
    /// (was a per-instance `let` of the same literal): the AppKit drag host
    /// (ProjectTabBarAppKit.swift, docs/design-tab-strip-appkit-drag.md's
    /// Phase 2) needs both to build its own group chips and right-click
    /// menu content without re-declaring the group table a second time.
    struct Group {
        let title: String
        let icon: String
        let tabs: [Tab]
    }

    // Logical groups. Single-tab groups render as plain buttons; multi-tab
    // groups as pull-down menus.
    static let groups: [Group] = [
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

    // body now DELEGATES to the AppKit-hosted bar
    // (ProjectTabBarAppKit.swift, docs/design-tab-strip-appkit-drag.md's
    // Phase 2): group-level drag-to-reorder, Pathem-style, the same
    // mechanism Phase 1 built for the chat-tab strip. The pure layout/
    // layout-mutation logic (visibleGroups/toggleHidden/moveGroup) moved to
    // `TabLayoutPrefs` (below) so the AppKit host and ProjectTabBar's own
    // tests share the IDENTICAL decisions -- one path, not two, the same
    // discipline `ChatTabStrip.moveAction`/`dropInsertionPoint` already
    // follow. groupView/tabLabel (the old SwiftUI Button/Menu rendering)
    // are GONE: rebuilding them in AppKit, rather than hosting them inside
    // an AppKit drag-threshold wrapper, avoids the exact "which gesture
    // recognizer sees the mouseUp first" fragility class Phase 1 removed
    // from the chat strip (see the design doc).
    var body: some View {
        ProjectGroupBarHost(chat: chat, tab: $tab)
    }

    // (buttonTitle is gone: it read chat.busy/streaming/thinking in THIS
    // view's body, and under @Observable a body read subscribes -- so every
    // streaming FLUSH re-evaluated the whole tab strip and re-synced its
    // popup adaptors with per-item AX resolution (the 2026-08-09
    // detail:Roadmap capture's 308-sample AppKitPopUpAdaptor branch; the
    // strip renders once per open pane, multiplying it). The live dot now
    // lives in the ChatTabLiveDot leaf below, the StreamingTail discipline.)

}

extension TabLayoutPrefs {
    /// The rendered layout: saved order applied, hidden tabs filtered, empty
    /// groups dropped. If customization would hide EVERYTHING, the default
    /// layout renders instead -- an empty tab bar is never a valid state.
    /// PURE (moved out of ProjectTabBar's body, Phase 2): the AppKit host
    /// and any test share this exact decision, never a reimplementation.
    static func visibleGroups(_ groups: [ProjectTabBar.Group], hiddenRaw: String,
                               orderRaw: String) -> [ProjectTabBar.Group] {
        let hidden = Set(list(hiddenRaw))
        let filtered = ordered(groups, titles: { $0.title }, orderRaw: orderRaw)
            .compactMap { g -> ProjectTabBar.Group? in
                let tabs = g.tabs.filter { !hidden.contains($0.rawValue) }
                return tabs.isEmpty ? nil : ProjectTabBar.Group(title: g.title, icon: g.icon, tabs: tabs)
            }
        return filtered.isEmpty ? groups : filtered
    }

    /// Toggle one tab's hidden membership, refusing to hide the last visible
    /// tab across ALL groups. Pure: returns the NEW raw string rather than
    /// mutating a binding, so a menu action, the Reset button, and a test
    /// all call the identical function.
    static func togglingHidden(_ t: ProjectTabBar.Tab, in hiddenRaw: String) -> String {
        var hidden = Set(list(hiddenRaw))
        if hidden.contains(t.rawValue) {
            hidden.remove(t.rawValue)
        } else {
            let visibleCount = ProjectTabBar.Tab.allCases.count - hidden.count
            guard visibleCount > 1 else { return hiddenRaw }
            hidden.insert(t.rawValue)
        }
        return hidden.sorted().joined(separator: "\n")
    }

    /// Move a group one step left/right in the saved order (the kept
    /// right-click menu actions), seeding the order from `groups`' own
    /// default the first time it's used. Pure, returns the new raw string.
    static func movingGroup(_ title: String, by delta: Int, in orderRaw: String,
                             groups: [ProjectTabBar.Group]) -> String {
        var order = list(orderRaw)
        if order.isEmpty { order = groups.map(\.title) }
        guard let idx = order.firstIndex(of: title) else {
            return movingGroup(title, by: delta, in: (order + [title]).joined(separator: "\n"), groups: groups)
        }
        let to = idx + delta
        guard to >= 0, to < order.count else { return orderRaw }
        order.swapAt(idx, to)
        return order.joined(separator: "\n")
    }

    /// Reorders the FULL saved group order (seeded from `groups`' default
    /// order the first time it's used) by moving `title` to sit immediately
    /// before `beforeTitle` (nil = move to the end) -- the drop-target
    /// semantics `ProjectGroupChipBarView`'s AppKit drop handler computes.
    /// Always returns a COMPLETE explicit order, matching the existing
    /// full-snapshot-not-a-diff convention `orderKey` already uses, so drag
    /// and the kept "Move group left/right" menu actions can never disagree
    /// about what "the order" currently is.
    ///
    /// `beforeTitle == title` is refused as a no-op BEFORE removal
    /// (`ChatTabState.reordering`'s own guard, ported): dropping a group
    /// onto its own position removes it first, so searching for its own
    /// title AFTER removal always fails and falls through to "append" --
    /// silently flinging it to the end on what should be a no-op. Caught by
    /// `testReorderingGroupOntoItselfIsANoOp` reproducing exactly that
    /// failure before this guard was added.
    static func reorderingGroup(_ title: String, before beforeTitle: String?, in orderRaw: String,
                                 groups: [ProjectTabBar.Group]) -> String {
        guard beforeTitle != title else { return orderRaw }
        var order = list(orderRaw)
        if order.isEmpty { order = groups.map(\.title) }
        guard let from = order.firstIndex(of: title) else { return orderRaw }
        order.remove(at: from)
        let to: Int
        if let beforeTitle, let idx = order.firstIndex(of: beforeTitle) {
            to = idx
        } else {
            to = order.count
        }
        order.insert(title, at: to)
        return order.joined(separator: "\n")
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
