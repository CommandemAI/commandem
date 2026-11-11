import SwiftUI

// docs/design-roadmap-pin-sort.md: a Sort menu for the Roadmap pane AND the
// Plan board, sharing ONE comparator + ONE SwiftUI menu so the two surfaces'
// option lists never drift. The comparator is deliberately decoupled from
// either surface's own Codable model (RoadmapMission for the pane,
// CommandemRoadmapBoard.Mission for the board) -- each call site builds a
// plain RoadmapSortMenu.SortKey from whichever model it has, so this file
// has no dependency on either and cannot collide with concurrent decode
// changes to those types.

/// One sort mode, shared by the Roadmap pane header and the Plan board
/// toolbar. `.workflow` is the default and reproduces today's fixed order
/// byte-for-byte (a pure tiebreak, see RoadmapSortMenu.orderedIndices).
enum RoadmapSortMode: String, CaseIterable, Identifiable {
    case workflow, priority, due, step, updated, activity, manual

    var id: String { rawValue }

    var label: String {
        switch self {
        case .workflow: return "Workflow"
        case .priority: return "Priority"
        case .due: return "Due date"
        case .step: return "Step"
        case .updated: return "Recently updated"
        case .activity: return "Activity"
        case .manual: return "Manual (authored order)"
        }
    }

    var systemImage: String {
        switch self {
        case .workflow: return "list.bullet"
        case .priority: return "flag"
        case .due: return "calendar"
        case .step: return "stairs"
        case .updated: return "clock.arrow.circlepath"
        case .activity: return "bolt"
        case .manual: return "hand.draw"
        }
    }
}

enum RoadmapSortMenu {
    /// The comparison-ready fields one item contributes to sorting, built by
    /// the caller from its own model. Every field is optional because a mode
    /// that needs one (e.g. `.priority`) may simply have nothing to compare
    /// for a given item -- those sort LAST within their mode, never crash,
    /// never silently drop the item.
    struct SortKey {
        var pinned: Bool = false
        /// Lower sorts first (registry.Mission's own `priority` convention).
        var priority: Int? = nil
        /// YYYY-MM-DD; lexicographic compare is correct for that format.
        var due: String? = nil
        /// 0 (shape) .. 4 (done); from the derived `step` object. nil until a
        /// surface attaches one (e.g. before the board-card decode exists).
        var stepIndex: Int? = nil
        /// RFC3339-ish timestamp (the mission/campaign thread's newest
        /// comment); lexicographic compare is correct for that format.
        var updatedAt: String? = nil
        /// In-flight rank from Active now: 0 approval waiting, 1 running,
        /// 2 queued, 3 stopped on a failed check. nil = nothing in flight.
        var activityRank: Int? = nil
        /// RFC3339 time of the Mission's most recent run or receipt.
        var lastRunAt: String? = nil
    }

    /// Reorders `base` (the caller's own already-workflow-ordered index
    /// list, e.g. RoadmapView.workflowSplit's `interactive`/`done`, or the
    /// board's project-grouped card index list) by `mode`.
    ///
    /// PINNED-FIRST, always, regardless of mode: every index whose `keys`
    /// reports `pinned == true` sorts before every unpinned index. Within
    /// each of those two groups, `mode` applies.
    ///
    /// STABLE: two indices that tie on `mode`'s own key (or `mode ==
    /// .workflow`/`.manual`, which never compares by anything else) keep
    /// their relative position in `base` -- so `.workflow` reproduces
    /// today's order byte-for-byte, and every other mode degrades
    /// predictably on a tie instead of reordering unrelated items.
    static func orderedIndices(_ base: [Int], keys: (Int) -> SortKey, mode: RoadmapSortMode) -> [Int] {
        let basePosition = Dictionary(uniqueKeysWithValues: base.enumerated().map { ($1, $0) })
        func modeLess(_ a: Int, _ b: Int) -> Bool? {
            let ka = keys(a), kb = keys(b)
            switch mode {
            case .workflow, .manual:
                return nil
            case .priority:
                let pa = ka.priority ?? Int.max, pb = kb.priority ?? Int.max
                return pa == pb ? nil : pa < pb
            case .due:
                if (ka.due == nil) != (kb.due == nil) { return ka.due != nil }
                guard let da = ka.due, let db = kb.due, da != db else { return nil }
                return da < db
            case .step:
                let sa = ka.stepIndex ?? Int.max, sb = kb.stepIndex ?? Int.max
                return sa == sb ? nil : sa < sb
            case .updated:
                if (ka.updatedAt == nil) != (kb.updatedAt == nil) { return ka.updatedAt != nil }
                guard let ua = ka.updatedAt, let ub = kb.updatedAt, ua != ub else { return nil }
                return ua > ub // most-recent first
            case .activity:
                // In-flight first (by rank), then most recent run, then base order.
                let ra = ka.activityRank ?? Int.max, rb = kb.activityRank ?? Int.max
                if ra != rb { return ra < rb }
                if (ka.lastRunAt == nil) != (kb.lastRunAt == nil) { return ka.lastRunAt != nil }
                guard let la = ka.lastRunAt, let lb = kb.lastRunAt, la != lb else { return nil }
                return la > lb
            }
        }
        return base.sorted { a, b in
            let pa = keys(a).pinned, pb = keys(b).pinned
            if pa != pb { return pa }
            if let less = modeLess(a, b) { return less }
            return basePosition[a]! < basePosition[b]!
        }
    }

    /// `orderedIndices`'s array-of-elements sibling, for a caller (the Plan
    /// board's `scopedCards`) that has no original-index addressing concern
    /// of its own to preserve -- it just wants the elements themselves back
    /// in order. `items`'s OWN incoming order is the tiebreak, same as
    /// `orderedIndices` using `base`'s order.
    static func sorted<T>(_ items: [T], keys: (T) -> SortKey, mode: RoadmapSortMode) -> [T] {
        let order = orderedIndices(Array(items.indices), keys: { keys(items[$0]) }, mode: mode)
        return order.map { items[$0] }
    }
}

/// One shared Menu for both the Roadmap pane header and the Plan board
/// toolbar -- a single option-list implementation so the two surfaces can
/// never drift apart.
struct RoadmapSortMenuView: View {
    @Binding var mode: RoadmapSortMode
    /// Hidden on the per-project Roadmap pane (its own stored-order concept
    /// is "file order", already covered by `.workflow`'s tiebreak); the
    /// Plan board shows it since its cards span many projects' own authored
    /// orders.
    var showsManual: Bool = true
    /// Icon-only trigger, matching `scenarioMenu`/`queueMenu`'s compact
    /// toolbar buttons beside it (coordinator review, 2026-10-22): the
    /// Plan board toolbar already packs a title, a search field, two menu
    /// buttons, a four-way mode picker, refresh and Done into one row --
    /// adding this control with its full mode-name label ("Workflow")
    /// pushed the title into a two-line wrap and truncated Done at
    /// narrower widths (DIRECTLY reproduced: removing the control restored
    /// both at an unchanged 980pt width). The Roadmap pane header has no
    /// such pressure (one title, a search icon, a list/grid toggle), so it
    /// keeps the label -- the mode name is useful context there and the
    /// row has room for it.
    var iconOnly: Bool = false
    /// The Plan board sets this when no card carries a derived `step` (the
    /// `plan --json` fallback or an older CLI): Step is shown disabled with
    /// its reason instead of silently sorting by input order.
    var stepUnavailable: Bool = false
    /// The per-project Roadmap pane reads `roadmap --json`, which carries no
    /// run data; Activity is shown disabled with its reason there rather
    /// than silently behaving as Workflow.
    var activityUnavailable: Bool = false

    private var modes: [RoadmapSortMode] {
        showsManual ? RoadmapSortMode.allCases : RoadmapSortMode.allCases.filter { $0 != .manual }
    }

    var body: some View {
        Menu {
            // Text checkmark, never an SF Symbol (MenuCheck.swift): Menu
            // builds its content EAGERLY on every evaluation, and a symbol
            // label resolves an uncached accessibility description per item
            // per build (RenderStormGuardTests' menu-content scan).
            ForEach(modes) { m in
                Button {
                    mode = m
                } label: {
                    menuCheck(m == .step && stepUnavailable ? "Step (unavailable: no step data)"
                              : m == .activity && activityUnavailable ? "Activity (unavailable here: use Plan)"
                              : m.label,
                              selected: m == mode)
                }
                .disabled((m == .step && stepUnavailable) || (m == .activity && activityUnavailable))
            }
        } label: {
            // Two concrete label types (icon-only vs title+icon), so this
            // branches at the view level rather than via `.labelStyle(...)`
            // -- a ternary over the two static members fails to typecheck
            // (each resolves to a DIFFERENT LabelStyle conformance).
            if iconOnly {
                Image(systemName: "arrow.up.arrow.down")
            } else {
                Label(mode.label, systemImage: "arrow.up.arrow.down")
            }
        }
        .menuStyle(.borderlessButton)
        .accessibilityIdentifier("roadmap.sort.menu")
        .help("Sort: \(mode.label)")
    }
}

/// Per-project persistence for the Roadmap pane's sort mode. A plain
/// UserDefaults-backed helper (ChatLastRead's pattern), not @AppStorage,
/// because the key is dynamic per project; a single global key (like the
/// Plan board's "commandem.planSort") can use @AppStorage directly.
/// ProjectPrefs.perProjectPrefixes (CommandemWindow.swift) carries this key
/// across a project rename; SettingsWindow.resetKeepPrefixes classifies it
/// as per-view state a settings reset leaves untouched.
enum RoadmapSortPrefs {
    private static func key(_ project: String) -> String { "commandem.roadmapSort.\(project)" }

    static func get(_ project: String) -> RoadmapSortMode {
        guard let raw = TestPrefsOverride.defaults.string(forKey: key(project)) else { return .workflow }
        return RoadmapSortMode(rawValue: raw) ?? .workflow
    }

    static func set(_ project: String, _ mode: RoadmapSortMode) {
        TestPrefsOverride.defaults.set(mode.rawValue, forKey: key(project))
    }
}
