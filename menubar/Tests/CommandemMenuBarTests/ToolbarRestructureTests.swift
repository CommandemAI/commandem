import XCTest
@testable import CommandemMenuBar

/// Toolbar restructure (docs/design-toolbar-restructure.md): the group table,
/// and the safety of every persisted raw value across the change. Pure logic.
@MainActor
final class ToolbarRestructureTests: XCTestCase {
    typealias Tab = ProjectDetailView.Tab

    func testGroupTableOrderAndMembers() {
        let g = ProjectTabBar.groups
        XCTAssertEqual(g.map(\.title), ["Chat", "Project", "Code", "Terminal"])
        XCTAssertEqual(g[1].tabs, [.overview, .roadmap, .notes, .links, .actions, .board, .activity, .log,
                                   .config, .history, .stats, .graph])
        XCTAssertEqual(g[2].tabs, [.files, .search, .diff])
        XCTAssertEqual(g[3].tabs, [.shell])
        XCTAssertEqual(g[1].icon, "list.bullet.rectangle", "never a house")
    }

    func testProjectMenuFollowsTheWorkLoop() {
        let entries = ProjectTabBar.groups[1].menuEntries
        XCTAssertEqual(entries.map(\.title),
                       ["Overview", "Missions", "Campaigns", "Notes", "Links",
                        "Control", "Messages", "Checks", "Log", "Config",
                        "News", "History", "Stats", ProductWorkspace.matrix.title])
        XCTAssertEqual(entries.compactMap(\.sectionHeader), ["Plan", "Monitor", "Review"],
                       "no header over the bare Overview row")
        XCTAssertEqual(entries.filter { $0.sectionHeader != nil }.map(\.title), ["Missions", "Control", "News"])
        let subs: [RoadmapTab?] = [nil, .missions, .campaigns, nil, nil, nil, nil, nil, nil, nil, .news, nil, nil, nil]
        XCTAssertEqual(entries.map(\.roadmapSub), subs)
        let tabs: [Tab] = [.overview, .roadmap, .roadmap, .notes, .links, .actions, .board, .activity, .log,
                           .config, .roadmap, .history, .stats, .graph]
        XCTAssertEqual(entries.map(\.tab), tabs)
        XCTAssertEqual(Tab.controlTitle, "Control")
        XCTAssertNil(Tab(rawValue: "Comms"), "no Comms tab exists")
        XCTAssertNil(Tab(rawValue: "Review"))
    }

    func testStripEqualsItsSectionForAllThree() {
        let entries = ProjectTabBar.groups[1].menuEntries
        for section in ProjectNavStrip.Section.allCases {
            let menu = entries.drop { $0.sectionHeader != section.title }
                .prefix { $0.sectionHeader == nil || $0.sectionHeader == section.title }
            XCTAssertEqual(section.entries.map(\.title), menu.map(\.title), "\(section.title) titles")
            XCTAssertEqual(section.entries.map(\.projectTab), menu.map(\.tab), "\(section.title) tabs")
            XCTAssertEqual(section.entries.map(\.roadmapSub), menu.map(\.roadmapSub), "\(section.title) subs")
        }
        XCTAssertEqual(ProjectNavStrip.Section.plan.entries.count, 4)
        XCTAssertEqual(ProjectNavStrip.Section.monitor.entries.count, 5)
        XCTAssertEqual(ProjectNavStrip.Section.review.entries.count, 4)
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
        for t in [Tab.overview, .chat, .files, .search, .diff, .shell] {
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
        let project = ProjectTabBar.groups[1]
        for t in [Tab.config, .stats, .graph, .board, .notes] {
            XCTAssertTrue(project.isActive(t), "\(t) selects the Project chip and shows its own name")
        }
        XCTAssertFalse(ProjectTabBar.groups[2].isActive(.config))
    }

    func testRememberWritesTheSubTab() {
        let name = "Toolbar remember " + UUID().uuidString
        let defaults = UserDefaults(suiteName: name)!
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = nil; defaults.removePersistentDomain(forName: name) }
        RoadmapTabPrefs.remember(.news, project: "P")
        let raw = defaults.string(forKey: RoadmapTabPrefs.perProjectKey) ?? ""
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "P", mapRaw: raw, defaultRaw: ""), .news)
        XCTAssertEqual(RoadmapTab.allCases, [.missions, .campaigns, .news], "persisted values and routes still resolve News")
    }

    func testEveryTabIsInExactlyOneGroup() {
        let all = ProjectTabBar.groups.flatMap(\.tabs)
        XCTAssertEqual(Set(all), Set(Tab.allCases))
        XCTAssertEqual(all.count, Set(all).count, "no tab may sit in two groups")
    }

    /// Persisted raw values never change, and the new one is additive.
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

    func testLegacyGroupOrderTranslatesForward() {
        let legacy = ["Board", "Chat", "Code", "Terminal", "Activity", "Insights", "Actions", "Roadmap"]
            .joined(separator: "\n")
        let out = TabLayoutPrefs.ordered(ProjectTabBar.groups, titles: { $0.title }, orderRaw: legacy).map(\.title)
        XCTAssertEqual(out, ["Project", "Chat", "Code", "Terminal"],
                       "the user's own relative order is kept; every group appears exactly once")
        XCTAssertEqual(TabLayoutPrefs.orderList("Chat\nActivity\nInsights\nActions"), ["Chat", "Project"])
        XCTAssertEqual(TabLayoutPrefs.orderList("Overview\nComms\nMore\nManage"), ["Project"])
    }

    func testCurrentVocabularyOrderIsUntouchedAndUnknownTitlesHarmless() {
        let saved = "Terminal\nGhost\nChat"
        XCTAssertEqual(TabLayoutPrefs.orderList(saved), ["Terminal", "Ghost", "Chat"])
        let out = TabLayoutPrefs.ordered(ProjectTabBar.groups, titles: { $0.title }, orderRaw: saved)
        XCTAssertEqual(out.map(\.title), ["Terminal", "Chat", "Project", "Code"])
    }

    func testMovingAGroupFromALegacyOrderNeverLoopsOrLosesGroups() {
        let moved = TabLayoutPrefs.movingGroup("Project", by: 1, in: "Roadmap\nChat\nInsights",
                                               groups: ProjectTabBar.groups)
        XCTAssertEqual(TabLayoutPrefs.list(moved), ["Chat", "Project"])
    }

    func testRestoringARetiredOverviewSubTabOpensOverview() {
        let name = "Toolbar restore " + UUID().uuidString
        let defaults = UserDefaults(suiteName: name)!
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
        let project = visible.first { $0.title == "Project" }
        XCTAssertEqual(project?.tabs, [.overview, .roadmap, .notes, .links, .activity, .config, .history, .stats, .graph])
        let entries = project?.menuEntries ?? []
        XCTAssertFalse(entries.map(\.title).contains("Control"))
        XCTAssertFalse(entries.map(\.title).contains("Messages"))
        XCTAssertEqual(entries.compactMap(\.sectionHeader), ["Plan", "Monitor", "Review"])
        XCTAssertEqual(entries.first { $0.sectionHeader == "Monitor" }?.title, "Checks")
    }

    func testSidebarClickActionOverviewIsAdditive() {
        XCTAssertEqual(SidebarClickAction.tab(for: "overview"), .overview)
        XCTAssertEqual(SidebarClickAction.tab(for: "roadmap"), .roadmap)
        XCTAssertNil(SidebarClickAction.tab(for: "future"))
    }

    func testRestoreConsultsTheGlobalDefaultWhenAProjectHasNoEntry() {
        let name = "Toolbar restore global " + UUID().uuidString
        let defaults = UserDefaults(suiteName: name)!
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

    func testNewsCountTextOnChipMenuRowAndStrip() {
        XCTAssertEqual(ProjectNewsBadge.label("News", count: 3), "News 3")
        XCTAssertEqual(ProjectNewsBadge.label("News", count: 0), "News")
        let project = ProjectTabBar.groups[1]
        // Chip: another group selected -> "Project · 4 news"; Roadmap selected -> the sub-tab's name.
        XCTAssertEqual(ProjectGroupChipView.title(group: project, activeTab: .files, roadmapSub: .missions, newsUnread: 4), "Project \u{00B7} 4 news")
        XCTAssertEqual(ProjectGroupChipView.title(group: project, activeTab: .files, roadmapSub: .missions, newsUnread: 0), "Project")
        XCTAssertEqual(ProjectGroupChipView.title(group: project, activeTab: .roadmap, roadmapSub: .campaigns, newsUnread: 0), "Campaigns")
        XCTAssertEqual(ProjectGroupChipView.title(group: project, activeTab: .roadmap, roadmapSub: .campaigns, newsUnread: 10),
                       "Campaigns \u{00B7} 10 news", "a count beside Campaigns must not read as ten campaigns")
        XCTAssertEqual(ProjectGroupChipView.title(group: project, activeTab: .roadmap, roadmapSub: .missions, newsUnread: 10),
                       "Missions \u{00B7} 10 news")
        XCTAssertEqual(ProjectGroupChipView.title(group: ProjectTabBar.groups[2], activeTab: .chat, roadmapSub: .missions, newsUnread: 0), "Code")
        XCTAssertEqual(ProjectGroupChipView.title(group: project, activeTab: .roadmap, roadmapSub: .news, newsUnread: 2), "News 2")
        XCTAssertEqual(ProjectGroupChipView.title(group: project, activeTab: .overview, roadmapSub: .news, newsUnread: 0), "Overview")
        XCTAssertEqual(ProjectGroupChipView.title(group: project, activeTab: .graph, roadmapSub: .missions, newsUnread: 1),
                       ProductWorkspace.matrix.title + " \u{00B7} 1 news")
        XCTAssertEqual(ProjectGroupChipView.title(group: ProjectTabBar.groups[2], activeTab: .files, roadmapSub: .missions, newsUnread: 0),
                       "Files", "the bar passes the count only to the group holding Roadmap")
        // A REAL chip view reports the same text through accessibility.
        let chip = ProjectGroupChipView(group: project, activeTab: .roadmap, iconsOnly: false, iconPointSize: 13,
                                        accent: .systemBlue, style: .glass, liveDotChat: nil,
                                        roadmapSub: .news, newsUnread: 5)
        XCTAssertEqual(chip.accessibilityLabel(), "News 5")
        // Strip: only the News entry carries the count.
        XCTAssertEqual(ProjectNavStrip.label(.roadmap(.news), newsBadge: 3), "News 3")
        XCTAssertEqual(ProjectNavStrip.label(.roadmap(.news), newsBadge: 0), "News")
        XCTAssertEqual(ProjectNavStrip.label(.tab(.history), newsBadge: 3), "History")
        XCTAssertEqual(ProjectNavStrip.label(.roadmap(.missions), newsBadge: 3), "Missions")
    }
}
