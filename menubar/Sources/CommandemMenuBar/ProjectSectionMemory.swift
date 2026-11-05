import Foundation

/// The last pane a project used in each toolbar section (Plan, Monitor, Review),
/// so the section's direct button reopens it with one click (docs/design-
/// toolbar-restructure.md, FINAL v4, owner 2026-11-05).
///
/// WHY A STORE OF ITS OWN: the existing Roadmap sub-tab memory
/// (`RoadmapTabPrefs.perProjectKey`) holds ONE sub-tab per project, and
/// Missions/Campaigns (Plan) and News (Review) share it, so it cannot answer
/// "what was the last Plan pane" once the user visited News. It stays the single
/// truth for what the Roadmap pane SHOWS: every navigation here also writes it,
/// and it is consulted as a fallback when a section has no entry of its own.
///
/// One small JSON map in ONE key (`{"<project>":{"plan":"roadmap:campaigns",
/// "monitor":"tab:Log"}}`), parsed through a memoized cache like
/// `RoadmapTabPrefs`. Written ONLY on explicit user navigation (a button, the
/// strip, a shortcut), never on a render path, and never observed through an
/// @AppStorage in any body: the bar reads it once, at click time.
enum ProjectSectionMemory {
    static let key = "commandem.projectSectionLast"
    typealias Entry = ProjectNavStrip.Entry

    static func encode(_ entry: Entry) -> String {
        switch entry {
        case .tab(let t): return "tab:\(t.rawValue)"
        case .roadmap(let r): return "roadmap:\(r.rawValue)"
        }
    }

    /// nil for anything this build does not recognize (a future pane, a retired
    /// sub-tab), which the caller treats as "no memory".
    static func decode(_ s: String) -> Entry? {
        if s.hasPrefix("tab:"), let t = ProjectDetailView.Tab(rawValue: String(s.dropFirst(4))) { return .tab(t) }
        if s.hasPrefix("roadmap:"), let r = RoadmapTab(rawValue: String(s.dropFirst(8))),
           RoadmapTab.allCases.contains(r) { return .roadmap(r) }
        return nil
    }

    private static var parsedCache: [String: [String: [String: String]]] = [:]

    static func parse(_ raw: String) -> [String: [String: String]] {
        if let hit = parsedCache[raw] { return hit }
        var parsed: [String: [String: String]] = [:]
        if !raw.isEmpty, let data = raw.data(using: .utf8),
           let decoded = try? JSONDecoder().decode([String: [String: String]].self, from: data) {
            parsed = decoded
        }
        if parsedCache.count > 8 { parsedCache.removeAll(keepingCapacity: true) }
        parsedCache[raw] = parsed
        return parsed
    }

    static func sectionKey(_ s: ProjectNavStrip.Section) -> String { s.title.lowercased() }

    /// Whether the user has not hidden the pane an entry opens (hiding is by tab
    /// raw value, so hiding Roadmap hides Missions, Campaigns and News).
    static func isVisible(_ entry: Entry, hiddenRaw: String) -> Bool {
        !TabLayoutPrefs.list(hiddenRaw).contains(entry.projectTab.rawValue)
    }

    /// Where a section's button goes for `project`: its remembered entry when
    /// that still exists in the section and is not hidden; else the project's
    /// explicit Roadmap sub-tab when it lies in this section; else the section's
    /// first visible entry (Plan = Missions, Monitor = Control, Review = News by
    /// default). nil only when every entry of the section is hidden.
    static func resolve(section: ProjectNavStrip.Section, project: String?, memoryRaw: String,
                        roadmapMapRaw: String, hiddenRaw: String) -> Entry? {
        let visible = section.entries.filter { isVisible($0, hiddenRaw: hiddenRaw) }
        guard !visible.isEmpty else { return nil }
        if let project {
            if let raw = parse(memoryRaw)[project]?[sectionKey(section)],
               let e = decode(raw), visible.contains(e) { return e }
            if let sub = RoadmapTabPrefs.parse(roadmapMapRaw)[project], visible.contains(.roadmap(sub)) {
                return .roadmap(sub)
            }
        }
        return visible[0]
    }

    /// The map with `entry` recorded as `project`'s last pane of its section.
    /// An entry outside every section (Overview, Chat, Code, Terminal) changes
    /// nothing. Serialized with sorted keys so equal maps are equal strings.
    static func updating(_ raw: String, project: String, entry: Entry) -> String {
        guard let section = ProjectNavStrip.section(of: entry) else { return raw }
        var map = parse(raw)
        var mine = map[project] ?? [:]
        mine[sectionKey(section)] = encode(entry)
        map[project] = mine
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        guard let data = try? encoder.encode(map) else { return raw }
        return String(decoding: data, as: UTF8.self)
    }

    /// Records `entry` in the live defaults. Call only from an explicit
    /// navigation action, never from a body or an onAppear.
    static func remember(_ entry: Entry, project: String) {
        let defaults = TestPrefsOverride.defaults
        let raw = defaults.string(forKey: key) ?? ""
        let next = updating(raw, project: project, entry: entry)
        if next != raw { defaults.set(next, forKey: key) }
    }
}

/// The one navigation path every section control shares (the bar's direct
/// buttons, the strip, the keyboard shortcuts), so they cannot disagree.
enum ProjectSectionNav {
    /// Records the entry for the project (section memory, plus the Roadmap
    /// sub-tab for a Roadmap entry, which is what the Roadmap pane shows) and
    /// returns the project tab to select. With no project (fixtures) nothing is
    /// recorded.
    @discardableResult
    static func navigate(to entry: ProjectNavStrip.Entry, project: String?) -> ProjectDetailView.Tab {
        if let project {
            if let sub = entry.roadmapSub { RoadmapTabPrefs.remember(sub, project: project) }
            ProjectSectionMemory.remember(entry, project: project)
        }
        return entry.projectTab
    }

    /// The entry a section button opens right now, read from the live defaults
    /// (click time only).
    static func target(for section: ProjectNavStrip.Section, project: String?,
                       hiddenRaw: String) -> ProjectNavStrip.Entry? {
        let d = TestPrefsOverride.defaults
        return ProjectSectionMemory.resolve(
            section: section, project: project,
            memoryRaw: d.string(forKey: ProjectSectionMemory.key) ?? "",
            roadmapMapRaw: d.string(forKey: RoadmapTabPrefs.perProjectKey) ?? "",
            hiddenRaw: hiddenRaw)
    }

    /// A bare "open this tab" navigation (palette, Tab menu, a numbered
    /// shortcut): keeps the section memory honest for a pane inside a section.
    static func noteOpened(tab: ProjectDetailView.Tab, project: String) {
        let sub: RoadmapTab? = tab == .roadmap
            ? RoadmapTabPrefs.resolve(
                project: project,
                mapRaw: TestPrefsOverride.defaults.string(forKey: RoadmapTabPrefs.perProjectKey) ?? "",
                defaultRaw: TestPrefsOverride.defaults.string(forKey: RoadmapTabPrefs.defaultTabKey)
                    ?? RoadmapTab.missions.rawValue)
            : nil
        if let e = ProjectNavStrip.entry(for: tab, roadmapSub: sub) {
            ProjectSectionMemory.remember(e, project: project)
        }
    }
}
