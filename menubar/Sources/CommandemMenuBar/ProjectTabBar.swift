import SwiftUI

// ProjectTabBar is the compact, left-aligned per-project toolbar: seven direct
// buttons (Chat, Overview, Plan, Monitor, Review, Terminal) plus the Code
// pull-down (docs/design-toolbar-restructure.md, FINAL v4). Plan, Monitor and
// Review open the last pane used in that section; the ProjectNavStrip moves
// within a section. Exactly one button is lit, decided by the entry (tab plus
// Roadmap sub-tab) because `.roadmap` belongs to both Plan and Review.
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

    /// Retired group titles and the current titles each one expands to
    /// (docs/design-toolbar-restructure.md, FINAL v4, owner 2026-11-05). A saved
    /// "Project" (the v3 pull-down) expands IN PLACE to the four buttons that
    /// replaced it. Older titles map to the one group that now owns their panes:
    /// Roadmap to Plan; Board, Comms, Messages, Activity and Actions to Monitor;
    /// Insights to Review. "More" and "Manage" held no fixed pane list in any
    /// committed table, so they map to Monitor, the broadest operational group
    /// (it carries Config, the pane "Manage" stood for). "Overview" is a CURRENT
    /// title now and is deliberately absent: it never translates.
    static let retiredTitles: [String: [String]] = [
        "Project": ["Overview", "Plan", "Monitor", "Review"],
        "Roadmap": ["Plan"], "Board": ["Monitor"], "Comms": ["Monitor"],
        "Messages": ["Monitor"], "Activity": ["Monitor"], "Actions": ["Monitor"],
        "Insights": ["Review"], "More": ["Monitor"], "Manage": ["Monitor"]]

    /// The saved group order with any RETIRED group title translated forward.
    /// The first appearance of each new title wins, so the user's own relative
    /// order is kept. An order using only the current titles, or titles this
    /// build has never heard of, is returned as is. The pref string itself is
    /// never rewritten here.
    static func orderList(_ raw: String, known: Set<String> = []) -> [String] {
        let saved = list(raw)
        // A title some current group actually uses is never translated.
        func expanded(_ t: String) -> [String] { known.contains(t) ? [t] : (retiredTitles[t] ?? [t]) }
        guard saved.contains(where: { expanded($0) != [$0] }) else { return saved }
        var out: [String] = []
        for title in saved {
            for mapped in expanded(title) where !out.contains(mapped) { out.append(mapped) }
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
    /// Fixture-only: pins the Roadmap sub-tab the bar treats as current instead
    /// of reading the project's remembered one (snapshots and tests).
    var roadmapSubOverride: RoadmapTab? = nil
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
        /// Non-nil for Plan, Monitor, Review and Code: a DIRECT button
        /// that opens the last entry used in that section for the project.
        var section: ProjectNavStrip.Section? = nil
        /// A section group's visible entries, in strip order. Empty otherwise.
        var entries: [ProjectNavStrip.Entry] = []
        /// Optional 3-5 word tooltip hint after the label; nil means the label
        /// alone. Tooltips stay short (see `tooltip`); VoiceOver gets the long
        /// description from `axHelp`.
        var help: String? = nil
        /// What VoiceOver reads after the label: a section lists its panes.
        var axHelp: String {
            guard let section else { return label }
            return "\(section.title): this project. " + entries.map(\.title).joined(separator: ", ")
        }
        /// Toolbar tooltip cap, enforced by a test so wordy text cannot grow back.
        static let tooltipLimit = 40
        /// "Plan (⌘3)": the short label, an optional hint, and the digit shortcut
        /// of the Nth visible button (`shortcut` is 1-based; nil past Cmd-8).
        func tooltip(shortcut: Int?) -> String {
            var t = help.map { "\(label): \($0)" } ?? label
            if let n = shortcut, n >= 1, n <= ToolbarShortcuts.maxGroupDigit { t += " (\u{2318}\(n))" }
            return t
        }
        /// What the owner reads on the button. `title` is the stable key the
        /// saved order and drag payloads use; a section's label is its own.
        var label: String { section?.title ?? title }

        init(title: String, icon: String, tabs: [Tab], section: ProjectNavStrip.Section? = nil,
             entries: [ProjectNavStrip.Entry] = [], help: String? = nil) {
            self.title = title; self.icon = icon; self.tabs = tabs
            self.section = section; self.entries = entries; self.help = help
        }

        /// A direct section button built from the strip's own `Section.entries`,
        /// so the button, the strip and the shortcuts cannot drift. Its `tabs`
        /// are the entries' tabs (first appearance wins, so Roadmap counts once).
        static func section(_ s: ProjectNavStrip.Section, icon: String) -> Group {
            let entries = s.entries
            var tabs: [Tab] = []
            for e in entries where !tabs.contains(e.projectTab) { tabs.append(e.projectTab) }
            return Group(title: s.key, icon: icon, tabs: tabs, section: s, entries: entries)
        }

        /// Whether this button is the lit one for the current location. A section
        /// button is decided by the ENTRY (tab plus Roadmap sub-tab), never the
        /// tab alone, because `.roadmap` belongs to both Plan and Review. It uses
        /// the section's full entry list, so the owning button stays lit even when
        /// the user hid the very pane they are on. Other buttons match by tab.
        func isActive(_ tab: Tab, roadmapSub: RoadmapTab? = nil) -> Bool {
            if let section {
                guard let e = ProjectNavStrip.entry(for: tab, roadmapSub: roadmapSub) else { return false }
                return section.entries.contains(e)
            }
            return tabs.contains(tab)
        }
    }

    /// FINAL v4 (owner 2026-11-05, "wait i thought we would have buttons for
    /// plan, monitor and review for each project"): seven direct buttons.
    /// Overview is a plain tab; Plan, Monitor, Review and Code are direct section
    /// buttons (one click opens the last pane used in that section; the strip
    /// moves within it). Code was a pull-down until 2026-11-19 (owner: a menu
    /// of three felt unlike the other buttons); its saved order key stays "Code". Icons are distinct from the
    /// all-projects Plan (`rectangle.3.group`) and Monitor
    /// (`antenna.radiowaves.left.and.right`) windows at the top right.
    static let groups: [Group] = [
        Group(title: "Chat", icon: "bubble.left.and.bubble.right",
              tabs: [.chat]),
        Group(title: "Overview", icon: "list.bullet.rectangle",
              tabs: [.overview]),
        .section(.plan, icon: "checklist"),
        .section(.monitor, icon: "waveform.path.ecg"),
        .section(.review, icon: "eye"),
        .section(.code, icon: "chevron.left.forwardslash.chevron.right"),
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
        ProjectGroupBarHost(chat: chat, project: project, roadmapSubOverride: roadmapSubOverride, tab: $tab)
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
                // Hiding is by tab raw value, so a hidden Roadmap tab removes
                // Missions, Campaigns and News together.
                return ProjectTabBar.Group(title: g.title, icon: g.icon, tabs: tabs, section: g.section,
                    entries: g.entries.filter { !hidden.contains($0.projectTab.rawValue) }, help: g.help)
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
