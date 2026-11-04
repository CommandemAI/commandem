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

    /// The saved group order with any RETIRED group title translated forward
    /// (docs/design-toolbar-restructure.md). Roadmap, Board, Overview, Comms,
    /// Messages, Activity, Insights, Actions, More and Manage all fold into
    /// "Project". The first appearance of each new title wins,
    /// so the user's own relative order is kept. An order using only the
    /// current titles, or titles this build has never heard of, is returned as
    /// is. The pref string itself is never rewritten here.
    static func orderList(_ raw: String, known: Set<String> = []) -> [String] {
        let saved = list(raw)
        let retired: [String: String] = [
            "Roadmap": "Project", "Board": "Project", "Overview": "Project", "Comms": "Project",
            "Messages": "Project", "Activity": "Project", "Insights": "Project", "Actions": "Project",
            "More": "Project", "Manage": "Project"]
        // A title some current group actually uses is never translated.
        func mapped(_ t: String) -> String { known.contains(t) ? t : (retired[t] ?? t) }
        guard saved.contains(where: { mapped($0) != $0 }) else { return saved }
        var out: [String] = []
        for title in saved {
            let mapped = mapped(title)
            if !out.contains(mapped) { out.append(mapped) }
        }
        return out
    }

    /// ordered re-sorts `groups` by the saved title order; titles absent from
    /// the pref keep their default relative position, appended after the
    /// ordered ones only when the pref names at least one title. Pure, tested.
    static func ordered<T>(_ groups: [T], titles: (T) -> String, orderRaw: String) -> [T] {
        let want = orderList(orderRaw, known: Set(groups.map(titles)))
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
    /// The project this bar belongs to: the Missions/Campaigns menu rows
    /// remember their sub-tab for it. nil in fixtures (the rows then just
    /// open the Roadmap tab).
    var project: String? = nil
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
        /// Labelled menu sections (real `NSMenuItem.sectionHeader` rows; an
        /// empty section title draws no header). No sections means one flat,
        /// unlabelled list of `tabs`.
        var sections: [Section] = []

        struct Section: Equatable {
            let title: String
            let items: [Item]
            /// A menu section built from the strip's own entry list.
            static func section(_ s: ProjectNavStrip.Section) -> Section {
                Section(title: s.title, items: s.entries.map {
                    Item($0.title, $0.projectTab, sub: $0.roadmapSub)
                })
            }
        }
        struct Item: Equatable {
            let title: String
            let tab: Tab
            /// Roadmap is one tab with sub-tabs; Missions, Campaigns and News
            /// are rows that open `.roadmap` after remembering the sub-tab.
            let roadmapSub: RoadmapTab?
            init(_ title: String, _ tab: Tab, sub: RoadmapTab? = nil) {
                self.title = title; self.tab = tab; self.roadmapSub = sub
            }
        }


        init(title: String, icon: String, tabs: [Tab], sections: [Section] = []) {
            self.title = title; self.icon = icon; self.tabs = tabs; self.sections = sections
        }

        /// A group whose members are exactly its sections' tabs (first
        /// appearance wins, so Roadmap's Missions/Campaigns/News count once).
        static func sectioned(title: String, icon: String, sections: [Section]) -> Group {
            var tabs: [Tab] = []
            for item in sections.flatMap(\.items) where !tabs.contains(item.tab) { tabs.append(item.tab) }
            return Group(title: title, icon: icon, tabs: tabs, sections: sections)
        }

        func isActive(_ tab: Tab) -> Bool { tabs.contains(tab) }

        /// The pull-down's rows, in order. `sectionHeader` is set on the first
        /// row of each labelled section.
        struct MenuEntry: Equatable {
            let title: String
            let tab: Tab
            let roadmapSub: RoadmapTab?
            let sectionHeader: String?
        }

        var menuEntries: [MenuEntry] {
            if sections.isEmpty {
                return tabs.map { MenuEntry(title: $0.displayName, tab: $0, roadmapSub: nil, sectionHeader: nil) }
            }
            var out: [MenuEntry] = []
            for section in sections {
                for (i, item) in section.items.enumerated() {
                    out.append(MenuEntry(title: item.title, tab: item.tab, roadmapSub: item.roadmapSub,
                                         sectionHeader: i == 0 && !section.title.isEmpty ? section.title : nil))
                }
            }
            return out
        }
    }

    // Logical groups. Single-tab groups render as plain buttons; multi-tab
    // groups as pull-down menus.
    /// FINAL v2 structure (owner 2026-11-04, docs/design-toolbar-restructure.md):
    /// four groups. Project is the default home.
    static let groups: [Group] = [
        Group(title: "Chat", icon: "bubble.left.and.bubble.right",
              tabs: [.chat]),
        // FINAL v3 (owner 2026-11-04, the work loop): Overview with no header,
        // then Plan (before), Monitor (during), Review (after). Each section is
        // built from ProjectNavStrip.Section.entries, the same list the strip
        // shows, so menu and strip cannot drift.
        Group.sectioned(title: "Project", icon: "list.bullet.rectangle", sections: [
            .init(title: "", items: [.init("Overview", .overview)]),
            .section(.plan), .section(.monitor), .section(.review),
        ]),
        Group(title: "Code", icon: "chevron.left.forwardslash.chevron.right",
              tabs: [.files, .search, .diff]),
        Group(title: "Terminal", icon: "terminal",
              tabs: [.shell]),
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
        ProjectGroupBarHost(chat: chat, project: project, tab: $tab)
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
                guard !tabs.isEmpty else { return nil }
                let sections = g.sections.compactMap { section -> ProjectTabBar.Group.Section? in
                    let items = section.items.filter { !hidden.contains($0.tab.rawValue) }
                    return items.isEmpty ? nil : ProjectTabBar.Group.Section(title: section.title, items: items)
                }
                return ProjectTabBar.Group(title: g.title, icon: g.icon, tabs: tabs, sections: sections)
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
        var order = orderList(orderRaw, known: Set(groups.map(\.title)))
        if order.isEmpty { order = groups.map(\.title) }
        // A title absent from the saved order joins at the end (no recursion:
        // a title that translation could keep dropping would never terminate).
        if !order.contains(title) { order.append(title) }
        guard let idx = order.firstIndex(of: title) else { return orderRaw }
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
        var order = orderList(orderRaw, known: Set(groups.map(\.title)))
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
