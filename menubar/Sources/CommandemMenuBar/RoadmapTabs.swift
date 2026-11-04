import SwiftUI

/// The per-project Roadmap pane's top-level tab (owner, 2026-10-29: "should we
/// change the roadmap to have tabs like for campaigns and missions with a
/// preference for the default tab"). A raw-String enum so the per-project map
/// (RoadmapTabPrefs) and the global default store plain, forward-compatible
/// strings -- adding a future tab (a "News" tab is already planned by a
/// follow-up lane) is a one-case addition here; an older build reading a
/// newer value it doesn't recognize falls back to the global default
/// (RoadmapTabPrefs.resolve), never crashes or silently picks the wrong tab.
enum RoadmapTab: String, CaseIterable, Identifiable, Equatable {
    case overview, missions, campaigns
    // The follow-up this file's own doc comment anticipated (Mission:
    // m-6719091c, "Project news" committee audit): News is now the third
    // top-level tab rather than its own ResizableSections split, so the
    // roadmap gets the full pane regardless of which tab is active.
    case news

    var id: String { rawValue }

    /// The tabs the Roadmap pane offers. `.overview` is NOT one of them any
    /// more: it became the project's top-level Overview tab (toolbar
    /// restructure, docs/design-toolbar-restructure.md). The case stays in the
    /// enum because its raw value is persisted ("overview" in saved maps and
    /// the global default) and is the in-pane mode the Overview tab renders;
    /// `allCases` is deliberately the visible set so every picker and segmented
    /// control drops it. Use `resolvedForRoadmap` before treating a stored
    /// value as a Roadmap sub-tab.
    static var allCases: [RoadmapTab] { [.missions, .campaigns, .news] }

    /// A stored "overview" now means Missions under Roadmap. Every other value
    /// is unchanged.
    var resolvedForRoadmap: RoadmapTab { self == .overview ? .missions : self }

    var label: String {
        switch self {
        case .overview: return "Overview"
        case .missions: return "Missions"
        case .campaigns: return "Campaigns"
        case .news: return "News"
        }
    }

    var systemImage: String {
        switch self {
        case .overview: return "square.grid.2x2"
        case .missions: return "checklist"
        case .campaigns: return "flag.checkered"
        case .news: return "newspaper"
        }
    }
}

/// Per-project "last tab used" memory, plus the global default a project with
/// no remembered choice falls back to.
///
/// ONE @AppStorage entry for every project's choice (not one key per
/// project): CLAUDE.md's render-performance doctrine notes that every
/// @AppStorage property in a view subscribes to ALL UserDefaults writes, so a
/// per-project key family multiplies that subscription surface for no
/// benefit when a single small JSON map says the same thing. The shape and
/// the memoized parse mirror HiddenProjects.parse (CommandemWindow.swift) --
/// the established precedent for "one raw string, parsed on read, cached by
/// the raw string itself so repeated body evaluations don't re-parse."
enum RoadmapTabPrefs {
    /// `{"<project>":"<tab rawValue>", ...}`, sorted-key JSON (deterministic,
    /// and project names can contain characters a "k=v;k2=v2" scheme would
    /// have to escape -- JSON already handles that for free, the same choice
    /// AgentModelPreferences made for its own per-provider map).
    static let perProjectKey = "commandem.roadmapTabByProject"
    /// The global fallback for a project with no remembered choice.
    static let defaultTabKey = "commandem.roadmapDefaultTab"

    // Memoized PER RAW STRING, same cache shape as HiddenProjects.parse:
    // bounded, cleared past a small size so stale raws can't accumulate.
    // Main-thread only (body + action paths).
    private static var parsedCache: [String: [String: RoadmapTab]] = [:]

    /// Parses the per-project map. A malformed string (not valid JSON, or
    /// valid JSON that isn't a `[String: String]` object) decodes to an empty
    /// map rather than throwing or crashing -- callers fall back to the
    /// global default, the same leniency every other preference value here
    /// gets. An individual entry whose stored value is not a known
    /// `RoadmapTab` rawValue (a future tab's value read by an older build) is
    /// dropped from the result, which is equivalent to "no stored choice for
    /// that project" and so falls through to the global default too.
    static func parse(_ raw: String) -> [String: RoadmapTab] {
        if let hit = parsedCache[raw] { return hit }
        var parsed: [String: RoadmapTab] = [:]
        if !raw.isEmpty, let data = raw.data(using: .utf8),
           let decoded = try? JSONDecoder().decode([String: String].self, from: data) {
            for (project, rawTab) in decoded {
                if let tab = RoadmapTab(rawValue: rawTab) { parsed[project] = tab.resolvedForRoadmap }
            }
        }
        if parsedCache.count > 8 { parsedCache.removeAll(keepingCapacity: true) }
        parsedCache[raw] = parsed
        return parsed
    }

    /// The stored string for `project`, whether or not this build recognizes
    /// it. Used only to spot a retired sub-tab at restore time.
    static func rawSubTab(for project: String, mapRaw: String) -> String? {
        guard !mapRaw.isEmpty, let data = mapRaw.data(using: .utf8),
              let decoded = try? JSONDecoder().decode([String: String].self, from: data) else { return nil }
        return decoded[project]
    }

    /// Where a RESTORED Roadmap pane used to open: the project's own recognized
    /// remembered value (the retired "overview" included), else the recognized
    /// global default, else Overview. This is the pre-restructure `resolve`
    /// exactly; it exists so an untouched project (and a saved "overview")
    /// still lands on Overview, now as the top-level tab.
    static func landingSubTab(project: String, mapRaw: String, defaultRaw: String) -> RoadmapTab {
        if let raw = rawSubTab(for: project, mapRaw: mapRaw), let tab = RoadmapTab(rawValue: raw) { return tab }
        return RoadmapTab(rawValue: defaultRaw) ?? .overview
    }

    /// Remember `tab` as `project`'s Roadmap sub-tab in the live defaults.
    /// Called only on an explicit user action (a menu row or the nav strip).
    static func remember(_ tab: RoadmapTab, project: String) {
        let defaults = TestPrefsOverride.defaults
        let raw = defaults.string(forKey: perProjectKey) ?? ""
        defaults.set(updating(raw, project: project, tab: tab), forKey: perProjectKey)
    }

    /// What a changed remembered value means for a Roadmap pane that is already
    /// on screen: the sub-tab to switch to, or nil when nothing should change
    /// (it already matches, or the remembered value is the retired overview).
    static func subTabToApply(selected: RoadmapTab, remembered: RoadmapTab) -> RoadmapTab? {
        guard remembered != .overview, remembered != selected else { return nil }
        return remembered
    }

    static func serialize(_ map: [String: RoadmapTab]) -> String {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        let strMap = map.mapValues { $0.rawValue }
        guard let data = try? encoder.encode(strMap) else { return "" }
        return String(decoding: data, as: UTF8.self)
    }

    /// Resolves the effective tab for `project`: its own remembered choice if
    /// one exists and is recognized, else the global default (itself
    /// defaulting to `.missions` if that preference is empty/unrecognized --
    /// a stale/invalid preference value never hard-fails this, matching the
    /// `recall_scope` precedent in CLAUDE.md: "a hand-edited, invalid
    /// preference value degrades to the default rather than erroring").
    static func resolve(project: String, mapRaw: String, defaultRaw: String) -> RoadmapTab {
        if let tab = parse(mapRaw)[project] { return tab }
        return (RoadmapTab(rawValue: defaultRaw) ?? .missions).resolvedForRoadmap
    }

    /// Returns the map with `project` set to `tab`, serialized. Callers write
    /// this back to the @AppStorage-backed raw string ONLY when the user
    /// actually switches tabs (never on render) -- see RoadmapView.selectTab.
    static func updating(_ mapRaw: String, project: String, tab: RoadmapTab) -> String {
        var map = parse(mapRaw)
        map[project] = tab
        return serialize(map)
    }
}
