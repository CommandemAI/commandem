import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Project toolbar logic and its real AppKit chips. The Bridge owns Overview
/// and the previously grouped project panes. Nothing here
/// touches the real defaults (a private suite per test) or launches the app.
@MainActor
final class ToolbarSevenButtonsTests: XCTestCase {
    typealias Tab = ProjectDetailView.Tab
    private var suiteName = ""
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "ToolbarSeven " + UUID().uuidString
        defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        super.tearDown()
    }

    private func lit(_ tab: Tab, _ sub: RoadmapTab? = nil) -> [String] {
        ProjectTabBar.groups.filter { $0.isActive(tab, roadmapSub: sub) }.map(\.title)
    }

    func testProjectBridgeOwnsOverviewAsItsDefault() {
        let section = ProjectNavStrip.Section.monitor
        XCTAssertEqual(section.entries, [.tab(.overview), .tab(.actions), .tab(.board),
                                          .tab(.activity), .tab(.log), .tab(.config)])
        XCTAssertEqual(ProjectSectionNav.target(for: section, project: "P", hiddenRaw: ""), .tab(.overview))
        XCTAssertEqual(ProjectNavStrip.entry(for: .overview).flatMap(ProjectNavStrip.section(of:)), section)
        XCTAssertEqual(lit(.overview), [section.key])
        XCTAssertFalse(ProjectTabBar.groups.contains { $0.title == "Overview" })
    }

    func testSavedProjectBridgeSubtabAndExactOverviewRouteStillWork() {
        defaults.set(#"{"P":{"monitor":"tab:Log"}}"#, forKey: ProjectSectionMemory.key)
        XCTAssertEqual(ProjectSectionNav.target(for: .monitor, project: "P", hiddenRaw: ""), .tab(.log))
        XCTAssertEqual(Tab(rawValue: "Overview"), .overview)
        XCTAssertEqual(ProjectSectionMemory.decode("tab:Overview"), .tab(.overview))
        for raw in ["Overview", "Log"] {
            let restored = ProjectViewState.initialTab(isSecondary: true, projectDefault: nil,
                                                        savedPaneTab: raw, legacyGlobalTab: nil)
            XCTAssertEqual(restored.rawValue, raw)
            XCTAssertEqual(ProjectNavStrip.entry(for: restored).flatMap(ProjectNavStrip.section(of:)), .monitor)
        }
        let overview = KBCommandAction.tabs.first { $0.command == "tab:Overview" }
        XCTAssertNotNil(overview)
        ProjectSectionNav.noteOpened(tab: .overview, project: "P")
        XCTAssertEqual(ProjectSectionNav.target(for: .monitor, project: "P", hiddenRaw: ""), .tab(.overview))
    }

    // MARK: active state: exactly one button is lit

    func testExactlyOneButtonIsLitForEveryPaneAndRoadmapSubTab() {
        for tab in Tab.allCases where tab != .roadmap {
            XCTAssertEqual(lit(tab).count, 1, "\(tab) lights exactly one button, got \(lit(tab))")
        }
        XCTAssertEqual(lit(.roadmap, .missions), ["Plan"])
        XCTAssertEqual(lit(.roadmap, .campaigns), ["Plan"])
        XCTAssertEqual(lit(.roadmap, .news), ["Review"])
        XCTAssertEqual(lit(.chat), ["Chat"])
        XCTAssertEqual(lit(.overview), ["Monitor"])
        XCTAssertEqual(lit(.notes), ["Plan"])
        XCTAssertEqual(lit(.links), ["Plan"])
        for t in [Tab.actions, .board, .activity, .log, .config] { XCTAssertEqual(lit(t), ["Monitor"], "\(t)") }
        for t in [Tab.history, .stats, .graph] { XCTAssertEqual(lit(t), ["Review"], "\(t)") }
        for t in [Tab.files, .search, .diff, .design] { XCTAssertEqual(lit(t), ["Code"], "\(t)") }
        XCTAssertEqual(lit(.shell), ["Terminal"])
    }

    /// The negative control: deciding by TAB alone (what `Group.isActive(tab)` did
    /// when one Project group owned Roadmap) lights Plan AND Review. The entry
    /// (tab plus sub-tab) is what makes the test above pass, so it can fail.
    func testTabAloneCannotDecideTheRoadmapTab() {
        let byTabOnly = ProjectTabBar.groups.filter { $0.tabs.contains(.roadmap) }.map(\.title)
        XCTAssertEqual(byTabOnly, ["Plan", "Review"], "Roadmap belongs to two sections")
        XCTAssertNil(ProjectNavStrip.entry(for: .roadmap), "no sub-tab, no entry")
        XCTAssertEqual(lit(.roadmap, nil), [], "an undecidable Roadmap lights nothing rather than two")
    }

    func testTheRealBarLightsOneChipAndFollowsASubTabChangeFromTheStrip() {
        let bar = ProjectGroupChipBarView()
        func apply(_ tab: Tab, _ sub: RoadmapTab) {
            bar.roadmapSub = sub
            bar.apply(allGroups: ProjectTabBar.groups, visibleGroups: ProjectTabBar.groups, activeTab: tab,
                      hiddenRaw: "", iconsOnly: false, iconPointSize: 13, iconSizeRaw: "medium",
                      accent: .systemBlue, style: .glass, dark: false, chat: CommandemChat(),
                      onSelectTab: { _ in }, onReorder: { _, _ in }, onToggleHidden: { _ in },
                      onMoveGroup: { _, _ in }, onSetIconsOnly: { _ in }, onSetIconSizeRaw: { _ in },
                      onReset: {})
        }
        func litChips() -> [String] {
            bar.arrangedSubviews.compactMap { $0 as? ProjectGroupChipView }.filter(\.isSelected).map(\.group.title)
        }
        apply(.roadmap, .missions)
        XCTAssertEqual(litChips(), ["Plan"])
        apply(.roadmap, .news)   // the strip inside the Roadmap pane switched to News
        XCTAssertEqual(litChips(), ["Review"], "the bar must follow a sub-tab change made from the strip")
        apply(.roadmap, .campaigns)
        XCTAssertEqual(litChips(), ["Plan"])
        apply(.log, .campaigns)
        XCTAssertEqual(litChips(), ["Monitor"])
        apply(.overview, .campaigns)
        XCTAssertEqual(litChips(), ["Monitor"])
    }

    func testPressingAButtonRoutesThroughTheRightCallback() {
        let bar = ProjectGroupChipBarView()
        var sections: [ProjectNavStrip.Section] = []
        var tabs: [Tab] = []
        bar.onSelectSectionCallback = { sections.append($0) }
        bar.apply(allGroups: ProjectTabBar.groups, visibleGroups: ProjectTabBar.groups, activeTab: .chat,
                  hiddenRaw: "", iconsOnly: false, iconPointSize: 13, iconSizeRaw: "medium",
                  accent: .systemBlue, style: .glass, dark: false, chat: CommandemChat(),
                  onSelectTab: { tabs.append($0) }, onReorder: { _, _ in }, onToggleHidden: { _ in },
                  onMoveGroup: { _, _ in }, onSetIconsOnly: { _ in }, onSetIconSizeRaw: { _ in }, onReset: {})
        for title in ["Plan", "Monitor", "Review", "Chat", "Terminal"] {
            XCTAssertTrue(bar.pressForHarness(titled: title), title)
        }
        XCTAssertEqual(sections, [.plan, .monitor, .review], "section buttons do not open a menu")
        XCTAssertEqual(tabs, [.chat, .shell])
    }

    // MARK: last entry per project and section

    private func resolve(_ section: ProjectNavStrip.Section, project: String? = "P", memory: String = "",
                         map: String = "", hidden: String = "") -> ProjectNavStrip.Entry? {
        ProjectSectionMemory.resolve(section: section, project: project, memoryRaw: memory,
                                     roadmapMapRaw: map, hiddenRaw: hidden)
    }

    func testDefaultsAreMissionsOverviewNews() {
        XCTAssertEqual(resolve(.plan), .roadmap(.missions))
        XCTAssertEqual(resolve(.monitor), .tab(.overview))
        XCTAssertEqual(resolve(.review), .roadmap(.news))
        XCTAssertEqual(ProjectNavStrip.Section.monitor.entries.first?.title, "Overview")
    }

    func testMemoryIsPerProjectAndPerSection() {
        var raw = ""
        raw = ProjectSectionMemory.updating(raw, project: "A", entry: .roadmap(.campaigns))
        raw = ProjectSectionMemory.updating(raw, project: "A", entry: .tab(.log))
        raw = ProjectSectionMemory.updating(raw, project: "A", entry: .tab(.stats))
        raw = ProjectSectionMemory.updating(raw, project: "B", entry: .tab(.notes))
        XCTAssertEqual(resolve(.plan, project: "A", memory: raw), .roadmap(.campaigns))
        XCTAssertEqual(resolve(.monitor, project: "A", memory: raw), .tab(.log))
        XCTAssertEqual(resolve(.review, project: "A", memory: raw), .tab(.stats))
        XCTAssertEqual(resolve(.plan, project: "B", memory: raw), .tab(.notes))
        XCTAssertEqual(resolve(.monitor, project: "B", memory: raw), .tab(.overview), "B never used Bridge")
        XCTAssertEqual(resolve(.plan, project: "C", memory: raw), .roadmap(.missions), "C has no memory")
        // Entries outside every section record nothing.
        XCTAssertEqual(ProjectSectionMemory.updating(raw, project: "A", entry: .tab(.chat)), raw)
        XCTAssertEqual(ProjectSectionMemory.updating(raw, project: "A", entry: .tab(.shell)), raw)
    }

    func testRememberedEntryThatNoLongerExistsOrIsHiddenFallsBackToFirstVisible() {
        let raw = #"{"A":{"monitor":"tab:Log","plan":"tab:Ghost","review":"roadmap:missions"}}"#
        XCTAssertEqual(resolve(.monitor, project: "A", memory: raw), .tab(.log))
        XCTAssertEqual(resolve(.monitor, project: "A", memory: raw, hidden: "Log"), .tab(.overview),
                       "hidden: first visible entry")
        XCTAssertEqual(resolve(.monitor, project: "A", memory: raw, hidden: "Log\nOverview\nActions"), .tab(.board),
                       "first VISIBLE, not first")
        XCTAssertEqual(resolve(.plan, project: "A", memory: raw), .roadmap(.missions), "unknown tab value")
        XCTAssertEqual(resolve(.review, project: "A", memory: raw), .roadmap(.news),
                       "an entry from another section is not this section's memory")
        XCTAssertEqual(resolve(.plan, project: "A", memory: raw, hidden: "Roadmap"), .tab(.notes),
                       "hiding Roadmap hides Missions and Campaigns")
        XCTAssertNil(resolve(.plan, project: "A", memory: raw, hidden: "Roadmap\nNotes\nLinks"), "no visible entry")
        XCTAssertEqual(resolve(.monitor, project: "A", memory: "not json"), .tab(.overview), "corrupt memory is no memory")
        XCTAssertEqual(ProjectSectionMemory.decode("roadmap:overview"), nil, "retired sub-tab")
    }

    func testRoadmapSubTabMemoryIsTheFallbackBeforeTheFirstEntry() {
        // A project that only ever used the old Roadmap strip: its remembered
        // sub-tab answers for whichever section owns it.
        let map = #"{"P":"campaigns","Q":"news"}"#
        XCTAssertEqual(resolve(.plan, project: "P", map: map), .roadmap(.campaigns))
        XCTAssertEqual(resolve(.review, project: "P", map: map), .roadmap(.news), "campaigns is not Review's")
        XCTAssertEqual(resolve(.plan, project: "Q", map: map), .roadmap(.missions), "news is not Plan's")
        // The section's own memory wins over the shared sub-tab.
        let raw = ProjectSectionMemory.updating("", project: "P", entry: .roadmap(.missions))
        XCTAssertEqual(resolve(.plan, project: "P", memory: raw, map: map), .roadmap(.missions))
    }

    func testNavigationWritesBothMemoriesAndResolvingWritesNothing() {
        XCTAssertNil(defaults.string(forKey: ProjectSectionMemory.key))
        _ = ProjectSectionNav.target(for: .plan, project: "P", hiddenRaw: "")
        _ = ProjectSectionNav.target(for: .review, project: "P", hiddenRaw: "")
        XCTAssertNil(defaults.string(forKey: ProjectSectionMemory.key), "reading is not navigating")
        XCTAssertNil(defaults.string(forKey: RoadmapTabPrefs.perProjectKey))

        let tab = ProjectSectionNav.navigate(to: .roadmap(.campaigns), project: "P")
        XCTAssertEqual(tab, .roadmap)
        XCTAssertEqual(ProjectSectionNav.target(for: .plan, project: "P", hiddenRaw: ""), .roadmap(.campaigns))
        // The Roadmap pane's own memory now says Campaigns too (what it SHOWS).
        let map = defaults.string(forKey: RoadmapTabPrefs.perProjectKey) ?? ""
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "P", mapRaw: map, defaultRaw: ""), .campaigns)

        // Review then Plan on the same Roadmap tab: the shared sub-tab flips, each
        // section still remembers its own.
        XCTAssertEqual(ProjectSectionNav.navigate(to: .roadmap(.news), project: "P"), .roadmap)
        let map2 = defaults.string(forKey: RoadmapTabPrefs.perProjectKey) ?? ""
        XCTAssertEqual(RoadmapTabPrefs.resolve(project: "P", mapRaw: map2, defaultRaw: ""), .news)
        XCTAssertEqual(ProjectSectionNav.target(for: .plan, project: "P", hiddenRaw: ""), .roadmap(.campaigns))
        XCTAssertEqual(ProjectSectionNav.target(for: .review, project: "P", hiddenRaw: ""), .roadmap(.news))
        // A non-Roadmap entry leaves the Roadmap sub-tab alone.
        XCTAssertEqual(ProjectSectionNav.navigate(to: .tab(.log), project: "P"), .log)
        XCTAssertEqual(defaults.string(forKey: RoadmapTabPrefs.perProjectKey), map2)
        XCTAssertEqual(ProjectSectionNav.target(for: .monitor, project: "P", hiddenRaw: ""), .tab(.log))
        // No project (a fixture): nothing is written.
        let before = defaults.string(forKey: ProjectSectionMemory.key)
        XCTAssertEqual(ProjectSectionNav.navigate(to: .tab(.stats), project: nil), .stats)
        XCTAssertEqual(defaults.string(forKey: ProjectSectionMemory.key), before)
    }

    func testOpeningAPaneByTabKeepsTheSectionMemoryHonest() {
        ProjectSectionNav.noteOpened(tab: .config, project: "P")
        XCTAssertEqual(ProjectSectionNav.target(for: .monitor, project: "P", hiddenRaw: ""), .tab(.config))
        ProjectSectionNav.noteOpened(tab: .files, project: "P")   // Code: not a section
        ProjectSectionNav.noteOpened(tab: .overview, project: "P")
        XCTAssertEqual(ProjectSectionNav.target(for: .monitor, project: "P", hiddenRaw: ""), .tab(.overview))
    }

    func testRawTabValuesAndTheNewKeyAreStable() {
        XCTAssertEqual(ProjectSectionMemory.key, "commandem.projectSectionLast")
        XCTAssertEqual(ProjectSectionMemory.encode(.tab(.log)), "tab:Log")
        XCTAssertEqual(ProjectSectionMemory.encode(.roadmap(.news)), "roadmap:news")
        XCTAssertTrue(SettingsWindowView.resetKeepKeys.contains(ProjectSectionMemory.key),
                      "classified for Settings reset as view state, like the Roadmap sub-tab memory")
    }

    // MARK: saved layout migration

    func testASavedProjectExpandsInPlaceWithoutTheRemovedButton() {
        XCTAssertEqual(TabLayoutPrefs.orderList("Project"), ["Overview", "Plan", "Monitor", "Review"])
        XCTAssertEqual(TabLayoutPrefs.orderList("Chat\nProject\nCode\nTerminal"),
                       ["Chat", "Overview", "Plan", "Monitor", "Review", "Code", "Terminal"])
        XCTAssertEqual(TabLayoutPrefs.orderList("Terminal\nCode\nProject\nChat"),
                       ["Terminal", "Code", "Overview", "Plan", "Monitor", "Review", "Chat"],
                       "the other groups keep their relative order around it")
        let known = Set(ProjectTabBar.groups.map(\.title))
        XCTAssertEqual(TabLayoutPrefs.orderList("Code\nProject", known: known),
                       ["Code", "Overview", "Plan", "Monitor", "Review"])
        let out = TabLayoutPrefs.ordered(ProjectTabBar.groups, titles: { $0.title }, orderRaw: "Code\nProject")
        XCTAssertEqual(out.map(\.title), ["Code", "Plan", "Monitor", "Review", "Chat", "Terminal"])
        // The pref string is not rewritten by reading.
        let saved = "Chat\nProject\nCode\nTerminal"
        _ = TabLayoutPrefs.visibleGroups(ProjectTabBar.groups, hiddenRaw: "", orderRaw: saved)
        XCTAssertEqual(saved, "Chat\nProject\nCode\nTerminal")
    }

    func testOlderRetiredTitlesMapToTheRightNewGroup() {
        XCTAssertEqual(TabLayoutPrefs.orderList("Roadmap"), ["Plan"])
        for old in ["Board", "Comms", "Messages", "Activity", "Actions", "More", "Manage"] {
            XCTAssertEqual(TabLayoutPrefs.orderList(old), ["Monitor"], old)
        }
        XCTAssertEqual(TabLayoutPrefs.orderList("Insights"), ["Review"])
        XCTAssertEqual(TabLayoutPrefs.orderList("Insights\nRoadmap\nBoard"), ["Review", "Plan", "Monitor"],
                       "first appearance wins, relative order kept")
        XCTAssertEqual(TabLayoutPrefs.orderList("Project\nRoadmap\nInsights"), ["Overview", "Plan", "Monitor", "Review"],
                       "a title already produced by an expansion is not duplicated")
    }

    func testLegacyOverviewOrderTokenLeavesBridgeAtItsSavedPosition() {
        XCTAssertEqual(TabLayoutPrefs.orderList("Overview"), ["Overview"])
        XCTAssertEqual(TabLayoutPrefs.orderList("Overview\nChat"), ["Overview", "Chat"])
        let known = Set(ProjectTabBar.groups.map(\.title))
        XCTAssertEqual(TabLayoutPrefs.orderList("Overview\nChat", known: known), ["Overview", "Chat"])
        XCTAssertNil(TabLayoutPrefs.retiredTitles["Overview"])
        let order = TabLayoutPrefs.ordered(ProjectTabBar.groups, titles: { $0.title },
                                           orderRaw: "Chat\nOverview\nPlan\nReview\nMonitor")
        XCTAssertEqual(order.map(\.title), ["Chat", "Plan", "Review", "Monitor", "Code", "Terminal"])
    }

    // MARK: hidden panes, never-empty bar, reorder

    func testHiddenPanesFilterEntriesAndDropEmptiedButtons() {
        let g = ProjectTabBar.groups
        let a = TabLayoutPrefs.visibleGroups(g, hiddenRaw: "Roadmap", orderRaw: "")
        XCTAssertEqual(a.first { $0.title == "Plan" }?.entries.map(\.title), ["Notes", "Links"])
        XCTAssertEqual(a.first { $0.title == "Review" }?.entries.map(\.title), ["History", "Stats", ProductWorkspace.matrix.title])
        let b = TabLayoutPrefs.visibleGroups(g, hiddenRaw: "Roadmap\nNotes\nLinks", orderRaw: "")
        XCTAssertEqual(b.map(\.title), ["Chat", "Monitor", "Review", "Code", "Terminal"],
                       "a button with no visible entries disappears")
        let c = TabLayoutPrefs.visibleGroups(g, hiddenRaw: "Overview", orderRaw: "")
        XCTAssertEqual(c.first { $0.section == .monitor }?.entries.first, .tab(.actions))
        let all = Tab.allCases.map(\.rawValue).joined(separator: "\n")
        XCTAssertEqual(TabLayoutPrefs.visibleGroups(g, hiddenRaw: all, orderRaw: "").map(\.title), g.map(\.title),
                       "hiding everything renders the default bar, never an empty one")
        // The right-click toggle refuses to hide the last visible pane.
        let allButOne = Tab.allCases.dropFirst().map(\.rawValue).joined(separator: "\n")
        XCTAssertEqual(TabLayoutPrefs.togglingHidden(Tab.allCases[0], in: allButOne), allButOne)
        // Hiding one pane inside a section keeps the button.
        let raw = TabLayoutPrefs.togglingHidden(.log, in: "")
        XCTAssertEqual(TabLayoutPrefs.visibleGroups(g, hiddenRaw: raw, orderRaw: "")
                        .first { $0.title == "Monitor" }?.entries.map(\.title), ["Overview", "Control", "Messages", "Checks", "Config"])
    }

    func testReorderAndMoveWorkOnTheProjectButtons() {
        let g = ProjectTabBar.groups
        let viaDrag = TabLayoutPrefs.reorderingGroup("Review", before: "Plan", in: "", groups: g)
        XCTAssertEqual(TabLayoutPrefs.list(viaDrag), ["Chat", "Monitor", "Review", "Plan", "Code", "Terminal"])
        let viaMenu = TabLayoutPrefs.movingGroup("Review", by: -1, in: "", groups: g)
        XCTAssertEqual(TabLayoutPrefs.list(viaMenu), TabLayoutPrefs.list(viaDrag), "drag and menu agree")
        XCTAssertEqual(TabLayoutPrefs.list(TabLayoutPrefs.reorderingGroup("Chat", before: nil, in: "", groups: g)).last, "Chat")
        // Starting from a saved v3 order, a drag writes the full NEW vocabulary.
        let migrated = TabLayoutPrefs.reorderingGroup("Terminal", before: "Chat", in: "Chat\nProject\nCode\nTerminal", groups: g)
        XCTAssertEqual(TabLayoutPrefs.list(migrated),
                       ["Terminal", "Chat", "Overview", "Plan", "Monitor", "Review", "Code"])
        XCTAssertEqual(TabLayoutPrefs.list(TabLayoutPrefs.reorderingGroup("Plan", before: "Plan", in: "", groups: g)), [])
    }

    func testRightClickStillOffersEveryPaneForHidingAndReset() {
        let bar = ProjectGroupChipBarView()
        bar.apply(allGroups: ProjectTabBar.groups, visibleGroups: ProjectTabBar.groups, activeTab: .chat,
                  hiddenRaw: "Log", iconsOnly: false, iconPointSize: 13, iconSizeRaw: "medium",
                  accent: .systemBlue, style: .glass, dark: false, chat: CommandemChat(),
                  onSelectTab: { _ in }, onReorder: { _, _ in }, onToggleHidden: { _ in },
                  onMoveGroup: { _, _ in }, onSetIconsOnly: { _ in }, onSetIconSizeRaw: { _ in }, onReset: {})
        let event = NSEvent.mouseEvent(with: .rightMouseDown, location: .zero, modifierFlags: [], timestamp: 0,
                                       windowNumber: 0, context: nil, eventNumber: 0, clickCount: 1, pressure: 1)!
        let menu = bar.menu(for: event)
        let titles = menu?.items.map(\.title) ?? []
        XCTAssertTrue(titles.contains("Icons only"))
        XCTAssertTrue(titles.contains("Reset tab layout"))
        for group in ["Plan", "Bridge", "Review", "Code"] {
            XCTAssertTrue(titles.contains(group), "a hide submenu for \(group)")
        }
        let monitor = menu?.items.first { $0.title == "Bridge" }?.submenu?.items.map(\.title) ?? []
        for pane in ["Overview", "Control", "Messages", "Checks", "Output", "Config"] {
            XCTAssertTrue(monitor.contains(pane), "\(pane) can be hidden individually")
        }
        let log = menu?.items.first { $0.title == "Bridge" }?.submenu?.items.first { $0.title == "Output" }
        XCTAssertEqual(log?.state, .off, "a hidden pane is unticked")
        XCTAssertTrue(monitor.contains("Move group left") && monitor.contains("Move group right"))
        let plan = menu?.items.first { $0.title == "Plan" }?.submenu?.items.map(\.title) ?? []
        XCTAssertTrue(plan.contains("Roadmap (Missions, Campaigns, News)"))
    }

    // MARK: shortcut command routing

    func testSectionShortcutsOpenTheRememberedEntry() {
        let plan = try! XCTUnwrap(KBCommandAction.sections.first { $0.id == "sectionPlan" })
        XCTAssertEqual(plan.command, "section:plan")
        XCTAssertEqual(plan.title, "Open Plan: this project")
        for s in ProjectNavStrip.Section.allCases {
            XCTAssertTrue(KBCommandAction.all.contains { $0.command == "section:\(ProjectSectionMemory.sectionKey(s))" })
        }
        _ = ProjectSectionNav.navigate(to: .tab(.notes), project: "P")
        XCTAssertEqual(ProjectSectionNav.target(for: .plan, project: "P", hiddenRaw: ""), .tab(.notes))
    }

    // MARK: width: the fallback engages instead of clipping

    private func fixtureBar(selected: Tab = .roadmap, sub: RoadmapTab = .news, unread: Int = 3,
                            iconsOnly: Bool = false, style: ToolbarChromeStyle = .glass) -> ProjectGroupChipBarView {
        let bar = ProjectGroupChipBarView()
        bar.roadmapSub = sub
        bar.newsUnread = unread
        bar.apply(allGroups: ProjectTabBar.groups, visibleGroups: ProjectTabBar.groups, activeTab: selected,
                  hiddenRaw: "", iconsOnly: iconsOnly, iconPointSize: 13, iconSizeRaw: "medium",
                  accent: .systemBlue, style: style, dark: false, chat: CommandemChat(),
                  onSelectTab: { _ in }, onReorder: { _, _ in }, onToggleHidden: { _ in },
                  onMoveGroup: { _, _ in }, onSetIconsOnly: { _ in }, onSetIconSizeRaw: { _ in }, onReset: {})
        return bar
    }

    private func chips(_ bar: ProjectGroupChipBarView) -> [ProjectGroupChipView] {
        bar.arrangedSubviews.compactMap { $0 as? ProjectGroupChipView }
    }

    func testFitModesStepDownAtThePureThresholds() {
        let c = [ProjectBarFit.Chip(labelled: 100, iconOnly: 30, selected: false),
                 ProjectBarFit.Chip(labelled: 100, iconOnly: 30, selected: true),
                 ProjectBarFit.Chip(labelled: 100, iconOnly: 30, selected: false)]
        func mode(_ w: CGFloat?) -> ProjectBarFit.Mode { ProjectBarFit.mode(chips: c, spacing: 6, insets: 12, available: w) }
        XCTAssertEqual(ProjectBarFit.width(c, mode: .full, spacing: 6, insets: 12), 324)
        XCTAssertEqual(ProjectBarFit.width(c, mode: .selectedLabel, spacing: 6, insets: 12), 184)
        XCTAssertEqual(ProjectBarFit.width(c, mode: .iconsOnly, spacing: 6, insets: 12), 114)
        XCTAssertEqual(mode(nil), .full)
        XCTAssertEqual(mode(.infinity), .full)
        XCTAssertEqual(mode(324), .full)
        XCTAssertEqual(mode(323), .selectedLabel)
        XCTAssertEqual(mode(184), .selectedLabel)
        XCTAssertEqual(mode(183), .iconsOnly)
        XCTAssertEqual(mode(0), .iconsOnly)
        XCTAssertEqual(mode(50), .iconsOnly, "the floor, even when icons do not fit either")
    }

    func testTheLabelledBarDoesNotFitNarrowPanesSoTheFallbackIsNeeded() {
        let bar = fixtureBar()
        let full = bar.fittingWidth(proposed: nil)
        XCTAssertGreaterThan(full, 420, "the labeled bar needs a compact mode in a 420pt pane")
        XCTAssertLessThan(full, 1000)
        for width: CGFloat in [1400, 760] {
            XCTAssertEqual(bar.fittingWidth(proposed: width), full, "\(width)pt shows every label")
        }
        for width: CGFloat in [min(560, full - 1), 420] {
            let used = bar.fittingWidth(proposed: width)
            XCTAssertLessThanOrEqual(used, width, "\(width)pt: the answer fits the proposal")
            XCTAssertLessThan(used, full)
        }
        XCTAssertLessThanOrEqual(bar.fittingWidth(proposed: 0), bar.fittingWidth(proposed: 420), "min <= any proposal")
    }

    /// Real chips, real Auto Layout: at every width nothing sticks out of the bar,
    /// nothing overlaps, every chip is one line tall, and tooltips and
    /// accessibility labels survive on the icon-only buttons.
    func testRealChipsNeverClipOrOverlapAtAnyWidthAndKeepTheirLabelsAndTooltips() {
        for style in [ToolbarChromeStyle.glass, .underline] {
            for width: CGFloat in [1400, 760, 560, 420, 300] {
                let bar = fixtureBar(style: style)
                let used = bar.fittingWidth(proposed: width)
                bar.frame = NSRect(x: 0, y: 0, width: used, height: ProjectGroupChipBarView.barHeight)
                bar.layoutSubtreeIfNeeded()
                let cs = chips(bar)
                XCTAssertEqual(cs.count, 6)
                var previousMaxX: CGFloat = -1
                for chip in cs {
                    XCTAssertGreaterThanOrEqual(chip.frame.minX, previousMaxX - 0.5, "overlap at \(width) \(chip.group.title)")
                    XCTAssertLessThanOrEqual(chip.frame.maxX, bar.bounds.width + 0.5, "clipped at \(width) \(chip.group.title)")
                    XCTAssertEqual(chip.frame.height, ProjectGroupChipBarView.barHeight, accuracy: 0.5, "wrapped at \(width)")
                    previousMaxX = chip.frame.maxX
                    XCTAssertFalse((chip.toolTip ?? "").isEmpty, "tooltip on \(chip.group.title) at \(width)")
                    XCTAssertFalse((chip.accessibilityLabel() ?? "").isEmpty)
                }
                if width <= 420 {
                    XCTAssertNotEqual(bar.fitMode, .full, "the fallback engaged at \(width)pt")
                }
                if width >= 760 {
                    XCTAssertEqual(bar.fitMode, .full)
                    XCTAssertTrue(cs.allSatisfy(\.labelVisible))
                }
                // The measurement used for the decision equals what layout produced.
                if let last = cs.last {
                    XCTAssertEqual(last.frame.maxX + bar.edgeInsets.right, bar.bounds.width, accuracy: 1.5,
                                   "measured width must equal laid-out width at \(width)pt (\(style))")
                }
            }
        }
    }

    func testTheSelectedButtonKeepsItsLabelWhenOnlyThatFits() {
        let bar = fixtureBar(selected: .roadmap, sub: .news, unread: 0)
        let full = bar.fittingWidth(proposed: nil)
        let icons = bar.fittingWidth(proposed: 0)
        // A width between icons-only and full where the selected label fits.
        var found = false
        var w = full - 1
        while w > icons {
            if bar.fittingWidth(proposed: w) < full, bar.fittingWidth(proposed: w) > icons {
                bar.frame = NSRect(x: 0, y: 0, width: bar.fittingWidth(proposed: w), height: ProjectGroupChipBarView.barHeight)
                bar.layoutSubtreeIfNeeded()
                XCTAssertEqual(bar.fitMode, .selectedLabel)
                let cs = chips(bar)
                XCTAssertEqual(cs.filter(\.labelVisible).map(\.group.title), ["Review"])
                XCTAssertEqual(cs.filter(\.isSelected).map(\.group.title), ["Review"])
                found = true
                break
            }
            w -= 1
        }
        XCTAssertTrue(found, "a width exists where only the lit button keeps its label")
        bar.frame = NSRect(x: 0, y: 0, width: icons, height: ProjectGroupChipBarView.barHeight)
        XCTAssertEqual(bar.fitMode, .iconsOnly)
        XCTAssertTrue(chips(bar).allSatisfy { !$0.labelVisible })
        // And it recovers when the pane widens again.
        bar.frame = NSRect(x: 0, y: 0, width: full, height: ProjectGroupChipBarView.barHeight)
        XCTAssertEqual(bar.fitMode, .full)
    }

    func testUserIconsOnlyStillWorksAndIsTheNarrowestBar() {
        let bar = fixtureBar(iconsOnly: true)
        XCTAssertEqual(bar.fittingWidth(proposed: nil), bar.fittingWidth(proposed: 0))
        XCTAssertLessThan(bar.fittingWidth(proposed: nil), 420)
        XCTAssertTrue(chips(bar).allSatisfy { $0.labelledWidth == $0.iconOnlyWidth })
    }

    func testChatBusyDotDoesNotWidenTheIconChip() throws {
        let bar = fixtureBar(iconsOnly: true)
        let chat = try XCTUnwrap(chips(bar).first { $0.group.title == "Chat" })
        let code = try XCTUnwrap(chips(bar).first { $0.group.section == .code })
        XCTAssertEqual(chat.iconOnlyWidth, code.iconOnlyWidth,
                       "The dot must fit inside Chat's padding without a trailing gap")
    }

    // MARK: strip sub-tab change reaches the bar through the real @AppStorage

    private func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }

    private func mount<V: View>(_ view: V, width: CGFloat) -> (NSWindow, NSHostingView<AnyView>) {
        let host = NSHostingView(rootView: AnyView(view.defaultAppStorage(defaults).frame(width: width, height: 40, alignment: .leading)))
        let window = NSWindow(contentRect: NSRect(x: 80, y: 80, width: width, height: 40),
                              styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        window.orderFrontRegardless()
        RunLoop.current.run(until: Date().addingTimeInterval(0.4))
        host.layoutSubtreeIfNeeded()
        return (window, host)
    }

    func testAStripSubTabChangeReachesTheBarThroughTheRealAppStorage() throws {
        defaults.set(#"{"P":"missions"}"#, forKey: RoadmapTabPrefs.perProjectKey)
        let (window, host) = mount(ProjectTabBar(chat: CommandemChat(), project: "P", tab: .constant(.roadmap)), width: 900)
        defer { window.orderOut(nil); window.close() }
        func litTitles() throws -> [String] {
            let bar = try XCTUnwrap(descendants(host).compactMap { $0 as? ProjectGroupChipBarView }.first)
            return bar.arrangedSubviews.compactMap { $0 as? ProjectGroupChipView }.filter(\.isSelected).map(\.group.title)
        }
        XCTAssertEqual(try litTitles(), ["Plan"])
        // What RoadmapView.selectTab does when the strip switches to News.
        RoadmapTabPrefs.remember(.news, project: "P")
        RunLoop.current.run(until: Date().addingTimeInterval(0.5))
        host.layoutSubtreeIfNeeded()
        XCTAssertEqual(try litTitles(), ["Review"], "the host's own @AppStorage must carry the sub-tab to the bar")
        RoadmapTabPrefs.remember(.campaigns, project: "P")
        RunLoop.current.run(until: Date().addingTimeInterval(0.5))
        host.layoutSubtreeIfNeeded()
        XCTAssertEqual(try litTitles(), ["Plan"])
    }

    // MARK: the project name keeps a reserved minimum

    func testNameReserveIsMeasuredCappedAndFloored() {
        XCTAssertEqual(ProjectBarFit.nameReserve(for: "x"), ProjectBarFit.nameReserveFloor)
        XCTAssertEqual(ProjectBarFit.nameReserve(for: String(repeating: "Commandem", count: 6)), ProjectBarFit.nameReserveCap)
        let mid = ProjectBarFit.nameReserve(for: "Orbit SDK")
        XCTAssertGreaterThan(mid, ProjectBarFit.nameReserveFloor)
        XCTAssertLessThanOrEqual(mid, ProjectBarFit.nameReserveCap)
        XCTAssertLessThan(ProjectBarFit.nameReserve(for: "Orbit SDK"), ProjectBarFit.nameReserve(for: "Orbit SDK Orbit SDK"))
    }

    /// The real header arrangement (name, bar at higher priority, spacer, another
    /// control): at every width the name keeps its reserve and the bar takes only
    /// what is left, stepping to fewer labels instead of squeezing the name.
    func testTheBarGivesUpLabelsBeforeTheNameIsSqueezed() throws {
        let other: CGFloat = 40
        for name in ["Commandem", "example-lab-ps4-study-group-with-a-very-long-name"] {
            let reserve = ProjectBarFit.nameReserve(for: name)
            var previousBarWidth: CGFloat = .infinity
            for width: CGFloat in [1400, 900, 760, 560, 420] {
                let row = HStack(spacing: 0) {
                    Text(name).font(.title2).bold().lineLimit(1).layoutPriority(1).projectTitleReserve(name)
                    ProjectTabBar(chat: CommandemChat(), project: "P", roadmapSubOverride: .news,
                                  tab: .constant(.roadmap)).layoutPriority(2)
                    Spacer(minLength: 0)
                    Color.clear.frame(width: other, height: 20)
                }
                let (window, host) = mount(row, width: width)
                defer { window.orderOut(nil); window.close() }
                let bar = try XCTUnwrap(descendants(host).compactMap { $0 as? ProjectGroupChipBarView }.first)
                let barFrame = host.convert(bar.bounds, from: bar)
                XCTAssertGreaterThanOrEqual(barFrame.minX, reserve - 0.5, "\(name) @\(width): name keeps its reserve")
                XCTAssertLessThanOrEqual(barFrame.maxX + other, width + 0.5, "\(name) @\(width): nothing pushed out")
                XCTAssertLessThanOrEqual(barFrame.width, previousBarWidth + 0.5, "narrower pane, no wider bar")
                previousBarWidth = barFrame.width
                if width <= 560 { XCTAssertNotEqual(bar.fitMode, .full, "\(name) @\(width)") }
            }
        }
    }
}
