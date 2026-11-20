import XCTest
@testable import CommandemMenuBar

/// Toolbar restructure (docs/design-toolbar-restructure.md): the group table,
/// and the safety of every persisted raw value across the change. Pure logic.
@MainActor
final class ToolbarRestructureTests: XCTestCase {
    typealias Tab = ProjectDetailView.Tab

    // CHANGED 2026-11-05 (owner: seven direct buttons): the group table was four
    // groups with a Project pull-down; it is now Chat, Overview, Plan, Monitor,
    // Review, Code, Terminal.
    func testGroupTableOrderAndMembers() {
        let g = ProjectTabBar.groups
        XCTAssertEqual(g.map(\.title), ["Chat", "Overview", "Plan", "Monitor", "Review", "Code", "Terminal"])
        XCTAssertEqual(g[1].tabs, [.overview])
        XCTAssertEqual(g[2].tabs, [.roadmap, .notes, .links])
        XCTAssertEqual(g[3].tabs, [.actions, .board, .activity, .log, .config])
        XCTAssertEqual(g[4].tabs, [.roadmap, .history, .stats, .graph])
        XCTAssertEqual(g[5].tabs, [.files, .search, .diff])
        XCTAssertEqual(g[6].tabs, [.shell])
        XCTAssertEqual(g[1].icon, "list.bullet.rectangle", "never a house")
        // Distinct from the all-projects Plan and Monitor windows' glyphs.
        XCTAssertNotEqual(g[2].icon, CoreStageDestination.plan.systemImage)
        XCTAssertNotEqual(g[3].icon, CoreStageDestination.monitor.systemImage)
        XCTAssertEqual(Set(g.map(\.icon)).count, g.count, "every button has its own icon")
    }

    // CHANGED 2026-11-05: the Project pull-down is gone. Plan, Monitor and Review
    // are DIRECT section buttons whose entries are the strip's own list.
    func testSectionButtonsAreDirectAndKeepTheWorkLoopContents() {
        let g = ProjectTabBar.groups
        XCTAssertEqual(g.map(\.section), [nil, nil, .plan, .monitor, .review, .code, nil])
        XCTAssertEqual(g[2].entries.map(\.title), ["Missions", "Campaigns", "Notes", "Links"])
        XCTAssertEqual(g[3].entries.map(\.title), ["Control", "Messages", "Checks", "Output", "Config"])
        XCTAssertEqual(g[4].entries.map(\.title), ["News", "History", "Stats", ProductWorkspace.matrix.title])
        XCTAssertEqual(g[5].entries.map(\.title), ["Files", "Search", "Diff"], "Code is a direct section button")
        XCTAssertEqual(g[2].axHelp, "Plan: this project. Missions, Campaigns, Notes, Links")
        XCTAssertEqual(g[3].axHelp, "Bridge: this project. Control, Messages, Checks, Output, Config")
        XCTAssertEqual(Tab.controlTitle, "Control")
        XCTAssertNil(Tab(rawValue: "Comms"), "no Comms tab exists")
        XCTAssertNil(Tab(rawValue: "Review"))
    }

    func testStripEqualsItsSectionForAllThree() {
        for section in ProjectNavStrip.Section.allCases {
            let group = ProjectTabBar.groups.first { $0.section == section }
            XCTAssertEqual(group?.title, section.key)
            XCTAssertEqual(group?.entries, section.entries, "\(section.title): button and strip cannot drift")
        }
        XCTAssertEqual(ProjectNavStrip.Section.plan.entries.count, 4)
        XCTAssertEqual(ProjectNavStrip.Section.monitor.entries.count, 5)
        XCTAssertEqual(ProjectNavStrip.Section.review.entries.count, 4)
        XCTAssertEqual(ProjectNavStrip.Section.code.entries.count, 3)
    }

    func testEachPaneIsInExactlyOneSectionAndOverviewHasNone() {
        var seen: [ProjectNavStrip.Entry] = []
        for section in ProjectNavStrip.Section.allCases { seen += section.entries }
        XCTAssertEqual(seen.count, Set(seen).count, "no entry in two sections")
        for t in [Tab.notes, .links, .actions, .board, .activity, .log, .config, .history, .stats, .graph] {
            let e = ProjectNavStrip.entry(for: t)
            XCTAssertNotNil(e, "\(t) shows a strip")
            XCTAssertEqual(ProjectNavStrip.Section.allCases.filter { $0.entries.contains(e!) }.count, 1)
        }
        for t in [Tab.files, .search, .diff] {
            XCTAssertEqual(ProjectNavStrip.entry(for: t), .tab(t), "\(t) shows the Code strip")
        }
        for t in [Tab.overview, .chat, .shell] {
            XCTAssertNil(ProjectNavStrip.entry(for: t), "\(t) shows no strip")
        }
        // Roadmap decides by sub-tab: Missions/Campaigns are Plan, News is Review.
        XCTAssertEqual(ProjectNavStrip.section(of: ProjectNavStrip.entry(for: .roadmap, roadmapSub: .missions)!), .plan)
        XCTAssertEqual(ProjectNavStrip.section(of: ProjectNavStrip.entry(for: .roadmap, roadmapSub: .campaigns)!), .plan)
        XCTAssertEqual(ProjectNavStrip.section(of: ProjectNavStrip.entry(for: .roadmap, roadmapSub: .news)!), .review)
        XCTAssertNil(ProjectNavStrip.entry(for: .roadmap), "Roadmap without a sub-tab shows none")
        XCTAssertNil(ProjectNavStrip.entry(for: .roadmap, roadmapSub: .overview))
        XCTAssertEqual(ProjectNavStrip.section(of: .tab(.notes)), .plan)
        XCTAssertEqual(ProjectNavStrip.section(of: .tab(.config)), .monitor)
        XCTAssertEqual(ProjectNavStrip.section(of: .tab(.graph)), .review)
        XCTAssertEqual(ProjectNavStrip(selected: .tab(.log), select: { _ in }),
                       ProjectNavStrip(selected: .tab(.log), select: { _ in }), "equatable on selection only")
        XCTAssertNotEqual(ProjectNavStrip(selected: .tab(.log), select: { _ in }),
                          ProjectNavStrip(selected: .tab(.config), select: { _ in }))
        XCTAssertNotEqual(ProjectNavStrip(selected: .roadmap(.news), newsBadge: 2, select: { _ in }),
                          ProjectNavStrip(selected: .roadmap(.news), newsBadge: 0, select: { _ in }))
        let monitor = ProjectTabBar.groups[3]
        for t in [Tab.config, .board, .log, .actions, .activity] {
            XCTAssertTrue(monitor.isActive(t), "\(t) lights Monitor")
        }
        XCTAssertFalse(ProjectTabBar.groups[5].isActive(.config))
    }

    func testRememberWritesTheSubTab() {
        let name = "Toolbar remember " + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: name)!
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = nil; defaults.removePersistentDomain(forName: name) }
        RoadmapTabPrefs.remember(.news, project: "P")
        let raw = defaults.string(forKey: RoadmapTabPrefs.perProjectKey) ?? ""
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "P", mapRaw: raw, defaultRaw: ""), .news)
        XCTAssertEqual(RoadmapTab.allCases, [.missions, .campaigns, .news], "persisted values and routes still resolve News")
    }

    // CHANGED 2026-11-05: Roadmap now sits in two groups (Plan and Review); every
    // other tab is still in exactly one.
    func testEveryTabIsInAGroupAndOnlyRoadmapIsInTwo() {
        let all = ProjectTabBar.groups.flatMap(\.tabs)
        XCTAssertEqual(Set(all), Set(Tab.allCases))
        let dupes = Dictionary(grouping: all, by: { $0 }).filter { $0.value.count > 1 }.map(\.key)
        XCTAssertEqual(dupes, [.roadmap], "only the Roadmap tab may sit in two groups")
    }

    func testRawValuesAreFrozen() {
        let expected: [String: Tab] = [
            "Chat": .chat, "Files": .files, "Search": .search, "Log": .log, "Activity": .activity,
            "History": .history, "Graph": .graph, "Diff": .diff, "Shell": .shell, "Config": .config,
            "Stats": .stats, "Actions": .actions, "Roadmap": .roadmap, "Board": .board,
            "Notes": .notes, "Links": .links, "Overview": .overview]
        for (raw, tab) in expected { XCTAssertEqual(Tab(rawValue: raw), tab, raw) }
        XCTAssertEqual(Tab.allCases.count, expected.count)
        XCTAssertNil(Tab(rawValue: "More"), "no group title may leak in as a tab raw value")
        XCTAssertNil(Tab(rawValue: "Insights"))
        XCTAssertNil(Tab(rawValue: "future-tab"))
    }

    func testUnknownSavedTabFallsBackWithoutCrashing() {
        XCTAssertEqual(ProjectViewState.initialTab(isSecondary: false, projectDefault: "Bogus",
            savedPaneTab: nil, legacyGlobalTab: nil), .chat)
        XCTAssertEqual(ProjectViewState.initialTab(isSecondary: true, projectDefault: nil,
            savedPaneTab: "Bogus", legacyGlobalTab: nil), .overview)
    }

    func testProjectWithASavedTabKeepsIt() {
        for raw in ["Roadmap", "Actions", "Board", "Graph", "Overview"] {
            XCTAssertEqual(ProjectViewState.initialTab(isSecondary: false, projectDefault: raw,
                savedPaneTab: nil, legacyGlobalTab: nil).rawValue, raw)
            XCTAssertEqual(ProjectViewState.initialTab(isSecondary: true, projectDefault: nil,
                savedPaneTab: raw, legacyGlobalTab: nil).rawValue, raw)
        }
    }

    func testNewPaneAndLastChatClosedGoToOverview() {
        XCTAssertEqual(ProjectViewState.initialTab(isSecondary: true, projectDefault: nil,
            savedPaneTab: nil, legacyGlobalTab: nil), .overview)
        XCTAssertEqual(ChatTabFallbackPrefs.Mode.roadmap.tab, .overview)
        XCTAssertEqual(ChatTabFallbackPrefs.Mode.roadmap.rawValue, "roadmap", "stored value unchanged")
        XCTAssertEqual(ChatTabFallbackPrefs.Mode.roadmap.label, "Show Overview")
    }

    // MARK: Roadmap sub-tab: saved "overview"

    func testSavedOverviewSubTabOpensMissions() {
        let map = #"{"A":"overview","B":"news","C":"campaigns"}"#
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "A", mapRaw: map, defaultRaw: ""), .missions)
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "B", mapRaw: map, defaultRaw: ""), .news)
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "C", mapRaw: map, defaultRaw: ""), .campaigns)
    }

    func testSavedOverviewGlobalDefaultOpensMissions() {
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "X", mapRaw: "", defaultRaw: "overview"), .missions)
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "X", mapRaw: "", defaultRaw: "nonsense"), .missions)
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "X", mapRaw: "", defaultRaw: "news"), .news)
    }

    func testRoadmapOffersNoOverviewSegment() {
        XCTAssertEqual(RoadmapTab.allCases, [.missions, .campaigns, .news])
        XCTAssertEqual(RoadmapTab.overview.rawValue, "overview", "raw value is still decodable")
    }

    // MARK: saved group order from before the restructure

    // CHANGED 2026-11-05: retired titles now translate to the seven-button
    // vocabulary (see TabLayoutPrefs.retiredTitles); a saved v3 "Project"
    // expands in place (ToolbarSevenButtonsTests).
    func testLegacyGroupOrderTranslatesForward() {
        let legacy = ["Board", "Chat", "Code", "Terminal", "Activity", "Insights", "Actions", "Roadmap"]
            .joined(separator: "\n")
        let out = TabLayoutPrefs.ordered(ProjectTabBar.groups, titles: { $0.title }, orderRaw: legacy).map(\.title)
        XCTAssertEqual(out, ["Monitor", "Chat", "Code", "Terminal", "Review", "Plan", "Overview"],
                       "the user's own relative order is kept; every group appears exactly once")
        XCTAssertEqual(TabLayoutPrefs.orderList("Chat\nActivity\nInsights\nActions"), ["Chat", "Monitor", "Review"])
        XCTAssertEqual(TabLayoutPrefs.orderList("Overview\nComms\nMore\nManage"), ["Overview", "Monitor"],
                       "Overview is a current title and never translates")
    }

    func testCurrentVocabularyOrderIsUntouchedAndUnknownTitlesHarmless() {
        let saved = "Terminal\nGhost\nChat"
        XCTAssertEqual(TabLayoutPrefs.orderList(saved), ["Terminal", "Ghost", "Chat"])
        let out = TabLayoutPrefs.ordered(ProjectTabBar.groups, titles: { $0.title }, orderRaw: saved)
        XCTAssertEqual(out.map(\.title), ["Terminal", "Chat", "Overview", "Plan", "Monitor", "Review", "Code"])
    }

    func testMovingAGroupFromALegacyOrderNeverLoopsOrLosesGroups() {
        let moved = TabLayoutPrefs.movingGroup("Plan", by: 1, in: "Roadmap\nChat\nInsights",
                                               groups: ProjectTabBar.groups)
        XCTAssertEqual(TabLayoutPrefs.list(moved), ["Chat", "Plan", "Review"])
    }

    func testRestoringARetiredOverviewSubTabOpensOverview() {
        let name = "Toolbar restore " + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: name)!
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = nil; defaults.removePersistentDomain(forName: name) }
        defaults.set(#"{"P":"overview","Q":"missions","R":"campaigns"}"#, forKey: RoadmapTabPrefs.perProjectKey)
        XCTAssertEqual(ProjectViewState.restoringRetiredSubTab(.roadmap, project: "P"), .overview)
        XCTAssertEqual(ProjectViewState.restoringRetiredSubTab(.roadmap, project: "Q"), .roadmap)
        XCTAssertEqual(ProjectViewState.restoringRetiredSubTab(.roadmap, project: "R"), .roadmap)
        XCTAssertEqual(ProjectViewState.restoringRetiredSubTab(.roadmap, project: "none"), .overview,
                       "no entry and no global choice: an untouched project lands on Overview")
        XCTAssertEqual(ProjectViewState.restoringRetiredSubTab(.files, project: "P"), .files,
                       "only a restored Roadmap tab is redirected")
        defaults.set("not json", forKey: RoadmapTabPrefs.perProjectKey)
        XCTAssertEqual(ProjectViewState.restoringRetiredSubTab(.roadmap, project: "P"), .overview,
                       "an unreadable map is no choice at all")
        defaults.set("missions", forKey: RoadmapTabPrefs.defaultTabKey)
        XCTAssertEqual(ProjectViewState.restoringRetiredSubTab(.roadmap, project: "P"), .roadmap)
    }

    func testHiddenLegacyTabRawValuesStillApply() {
        let visible = TabLayoutPrefs.visibleGroups(ProjectTabBar.groups,
            hiddenRaw: "Actions\nBoard\nLog", orderRaw: "")
        let monitor = visible.first { $0.title == "Monitor" }
        XCTAssertEqual(monitor?.tabs, [.activity, .config])
        let entries = monitor?.entries.map(\.title) ?? []
        XCTAssertEqual(entries, ["Checks", "Config"])
        XCTAssertFalse(entries.contains("Control"))
        XCTAssertFalse(entries.contains("Messages"))
        XCTAssertEqual(monitor?.section, .monitor)
    }

    func testSidebarClickActionOverviewIsAdditive() {
        XCTAssertEqual(SidebarClickAction.tab(for: "overview"), .overview)
        XCTAssertEqual(SidebarClickAction.tab(for: "roadmap"), .roadmap)
        XCTAssertNil(SidebarClickAction.tab(for: "future"))
    }

    func testRestoreConsultsTheGlobalDefaultWhenAProjectHasNoEntry() {
        let name = "Toolbar restore global " + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: name)!
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = nil; defaults.removePersistentDomain(forName: name) }
        defaults.set("overview", forKey: RoadmapTabPrefs.defaultTabKey)
        XCTAssertEqual(ProjectViewState.restoringRetiredSubTab(.roadmap, project: "NoEntry"), .overview)
        defaults.set(#"{"NoEntry":"campaigns"}"#, forKey: RoadmapTabPrefs.perProjectKey)
        XCTAssertEqual(ProjectViewState.restoringRetiredSubTab(.roadmap, project: "NoEntry"), .roadmap,
                       "a project's own entry wins over the global default")
        defaults.set("missions", forKey: RoadmapTabPrefs.defaultTabKey)
        XCTAssertEqual(ProjectViewState.restoringRetiredSubTab(.roadmap, project: "Other"), .roadmap)
    }

    func testNewsUnreadStoreIsWhatTheChipAndMenuRead() {
        let project = "Toolbar unread " + UUID().uuidString
        var posts = 0
        let token = NotificationCenter.default.addObserver(forName: ProjectNewsUnreadStore.didChange,
                                                           object: nil, queue: nil) { _ in posts += 1 }
        defer { NotificationCenter.default.removeObserver(token) }
        XCTAssertEqual(ProjectNewsUnreadStore.count(for: project), 0)
        ProjectNewsUnreadStore.set(4, for: project)
        XCTAssertEqual(ProjectNewsUnreadStore.count(for: project), 4)
        ProjectNewsUnreadStore.set(4, for: project)
        XCTAssertEqual(posts, 1, "an unchanged count announces nothing")
        ProjectNewsUnreadStore.set(0, for: project)
        XCTAssertEqual(ProjectNewsUnreadStore.count(for: project), 0)
        ProjectNewsUnreadStore.set(-3, for: project)
        XCTAssertEqual(ProjectNewsUnreadStore.count(for: project), 0)
    }

    func testStripLabelsTheNewsEntryWithItsCount() {
        XCTAssertNotEqual(ProjectNavStrip(selected: .roadmap(.news), newsBadge: 3, select: { _ in }),
                          ProjectNavStrip(selected: .roadmap(.news), newsBadge: 0, select: { _ in }))
        XCTAssertNotEqual(ProjectNavStrip(selected: .roadmap(.news), roadmapOnly: true, select: { _ in }),
                          ProjectNavStrip(selected: .roadmap(.news), roadmapOnly: false, select: { _ in }))
        XCTAssertEqual(ProjectNavStrip.roadmapEntries.map(\.title), ["Missions", "Campaigns", "News"])
    }

    // MARK: Roadmap pane already on screen when the menu picks a sub-tab

    func testAMenuPickWhileRoadmapIsOnScreenSwitchesThePane() {
        XCTAssertEqual(RoadmapTabPrefs.subTabToApply(selected: .missions, remembered: .campaigns), .campaigns)
        XCTAssertEqual(RoadmapTabPrefs.subTabToApply(selected: .missions, remembered: .news), .news)
        XCTAssertEqual(RoadmapTabPrefs.subTabToApply(selected: .news, remembered: .missions), .missions)
        XCTAssertNil(RoadmapTabPrefs.subTabToApply(selected: .campaigns, remembered: .campaigns),
                     "the pane's own selectTab write must not bounce back")
        XCTAssertNil(RoadmapTabPrefs.subTabToApply(selected: .missions, remembered: .overview),
                     "the retired overview never switches an on-screen Roadmap")
    }

    // MARK: visible News-count text, chip, menu row and strip

    // CHANGED 2026-11-05: the chip no longer takes the selected member's name for
    // Project; a section button always shows its own name (the strip names the
    // pane inside it) and only Review carries the unread News count.
    func testNewsCountTextOnChipMenuRowAndStrip() {
        XCTAssertEqual(ProjectNewsBadge.label("News", count: 3), "News 3")
        XCTAssertEqual(ProjectNewsBadge.label("News", count: 0), "News")
        let g = ProjectTabBar.groups
        let plan = g[2], review = g[4], code = g[5]
        XCTAssertEqual(ProjectGroupChipView.title(group: plan, activeTab: .roadmap, roadmapSub: .campaigns, newsUnread: 0), "Plan")
        XCTAssertEqual(ProjectGroupChipView.title(group: review, activeTab: .files, roadmapSub: .missions, newsUnread: 4),
                       "Review \u{00B7} 4 news", "a count beside Review must not read as four reviews")
        XCTAssertEqual(ProjectGroupChipView.title(group: review, activeTab: .roadmap, roadmapSub: .news, newsUnread: 0), "Review")
        XCTAssertEqual(ProjectGroupChipView.title(group: g[1], activeTab: .overview, roadmapSub: .news, newsUnread: 0), "Overview")
        XCTAssertEqual(ProjectGroupChipView.title(group: code, activeTab: .chat, roadmapSub: .missions, newsUnread: 0), "Code")
        XCTAssertEqual(ProjectGroupChipView.title(group: code, activeTab: .files, roadmapSub: .missions, newsUnread: 0),
                       "Code", "Code is a section button: it always shows its own name")
        // A REAL chip view reports the same text through accessibility.
        let chip = ProjectGroupChipView(group: review, activeTab: .roadmap, iconsOnly: false, iconPointSize: 13,
                                        accent: .systemBlue, style: .glass, liveDotChat: nil,
                                        roadmapSub: .news, newsUnread: 5)
        XCTAssertEqual(chip.accessibilityLabel(), "Review \u{00B7} 5 news")
        // Strip: only the News entry carries the count.
        XCTAssertEqual(ProjectNavStrip.label(.roadmap(.news), newsBadge: 3), "News 3")
        XCTAssertEqual(ProjectNavStrip.label(.roadmap(.news), newsBadge: 0), "News")
        XCTAssertEqual(ProjectNavStrip.label(.tab(.history), newsBadge: 3), "History")
        XCTAssertEqual(ProjectNavStrip.label(.roadmap(.missions), newsBadge: 3), "Missions")
    }

}
