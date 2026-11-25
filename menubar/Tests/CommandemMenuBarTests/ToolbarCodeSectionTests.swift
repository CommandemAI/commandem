import XCTest
@testable import CommandemMenuBar

/// Code is a section button like Plan, Bridge and Review (owner 2026-11-19: a
/// pull-down of three felt unlike the other buttons). Pure logic.
@MainActor
final class ToolbarCodeSectionTests: XCTestCase {
    typealias Tab = ProjectDetailView.Tab

    func testCodeIsADirectSectionButtonNotAPullDown() {
        let code = ProjectTabBar.groups.first { $0.title == "Code" }
        XCTAssertEqual(code?.section, .code)
        XCTAssertEqual(code?.tabs, [.files, .search, .diff, .design])
        XCTAssertEqual(code?.entries.map(\.title), ["Files", "Search", "Diff", "Design"])
        XCTAssertEqual(ProjectNavStrip.Section.code.key, "Code", "saved order and hidden lists key on the group title")
    }

    func testStripListsFilesSearchDiffOnEachCodePane() {
        for t in [Tab.files, .search, .diff, .design] {
            let e = ProjectNavStrip.entry(for: t)
            XCTAssertEqual(e, .tab(t), "\(t) shows the strip")
            XCTAssertEqual(ProjectNavStrip.section(of: e!), .code)
        }
        XCTAssertEqual(ProjectNavStrip.Section.code.entries.map(\.title), ["Files", "Search", "Diff", "Design"])
    }

    func testClickOpensLastUsedCodePaneAndDefaultsToFiles() {
        let none = ProjectSectionMemory.resolve(section: .code, project: "P", memoryRaw: "",
                                                roadmapMapRaw: "", hiddenRaw: "")
        XCTAssertEqual(none, .tab(.files))
        let mem = ProjectSectionMemory.updating("", project: "P", entry: .tab(.diff))
        let again = ProjectSectionMemory.resolve(section: .code, project: "P", memoryRaw: mem,
                                                 roadmapMapRaw: "", hiddenRaw: "")
        XCTAssertEqual(again, .tab(.diff))
        // Another project's memory is untouched.
        XCTAssertEqual(ProjectSectionMemory.resolve(section: .code, project: "Q", memoryRaw: mem,
                                                    roadmapMapRaw: "", hiddenRaw: ""), .tab(.files))
    }

    func testHiddenPaneIsSkippedAndAllHiddenResolvesToNil() {
        let mem = ProjectSectionMemory.updating("", project: "P", entry: .tab(.diff))
        XCTAssertEqual(ProjectSectionMemory.resolve(section: .code, project: "P", memoryRaw: mem,
                                                    roadmapMapRaw: "", hiddenRaw: "Diff\nFiles"), .tab(.search))
        XCTAssertNil(ProjectSectionMemory.resolve(section: .code, project: "P", memoryRaw: mem,
                                                  roadmapMapRaw: "", hiddenRaw: "Diff\nFiles\nSearch\nDesign"))
    }

    func testSavedHiddenAndOrderPrefsThatMentionCodeStillResolve() {
        // An order saved while Code was a pull-down keeps its position.
        let order = ["Code", "Chat", "Terminal"].joined(separator: "\n")
        let visible = TabLayoutPrefs.visibleGroups(ProjectTabBar.groups, hiddenRaw: "", orderRaw: order)
        XCTAssertEqual(visible.first?.title, "Code")
        XCTAssertEqual(visible.first?.section, .code)
        // A hidden Search shrinks the strip's button entries; Code stays.
        let hiddenSearch = TabLayoutPrefs.visibleGroups(ProjectTabBar.groups, hiddenRaw: Tab.search.rawValue, orderRaw: "")
        let code = hiddenSearch.first { $0.title == "Code" }
        XCTAssertEqual(code?.tabs, [.files, .diff, .design])
        XCTAssertEqual(code?.entries.map(\.title), ["Files", "Diff", "Design"])
        // Hiding all three removes the button.
        let none = TabLayoutPrefs.visibleGroups(ProjectTabBar.groups, hiddenRaw: "Files\nSearch\nDiff\nDesign", orderRaw: "")
        XCTAssertNil(none.first { $0.title == "Code" })
    }

    func testDiffRouteLandsOnDiffAndKeepsCodeLit() {
        let code = ProjectTabBar.groups.first { $0.title == "Code" }!
        // Review's Diff button sets the tab directly; the Code button is lit
        // and the section remembers Diff for its next click.
        XCTAssertTrue(code.isActive(.diff))
        let suite = "code-section-" + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        let old = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = old; defaults.removePersistentDomain(forName: suite) }
        ProjectSectionNav.noteOpened(tab: .diff, project: "CodeSectionTest")
        let raw = defaults.string(forKey: ProjectSectionMemory.key) ?? ""
        XCTAssertEqual(ProjectSectionMemory.parse(raw)["CodeSectionTest"]?["code"], "tab:Diff")
        XCTAssertEqual(ProjectSectionNav.navigate(to: .tab(.diff), project: nil), .diff)
    }

    func testCodeShortcutActionExists() {
        XCTAssertTrue(KBCommandAction.sections.contains { $0.id == "sectionCode" })
    }

    // MARK: short tooltips (owner 2026-11-19: far too wordy)

    func testTooltipsAreShortLabelPlusShortcutAndBridgeNotMonitor() {
        let g = ProjectTabBar.groups
        XCTAssertEqual(g.enumerated().map { $1.tooltip(shortcut: $0 + 1) },
                       ["Chat (\u{2318}1)", "Bridge (\u{2318}2)", "Plan (\u{2318}3)",
                        "Review (\u{2318}4)", "Code (\u{2318}5)", "Terminal (\u{2318}6)"])
        XCTAssertEqual(g[1].title, "Monitor", "the saved-order key is frozen")
        XCTAssertEqual(g[1].label, "Bridge")
        XCTAssertEqual(g[0].tooltip(shortcut: 9), "Chat", "no digit past Cmd-8")
    }

    func testRealChipTooltipsStayUnderTheCapAndAXLabelsStayDescriptive() {
        let bar = ProjectGroupChipBarView()
        bar.apply(allGroups: ProjectTabBar.groups, visibleGroups: ProjectTabBar.groups, activeTab: .chat,
                  hiddenRaw: "", iconsOnly: true, iconPointSize: 13, iconSizeRaw: "medium",
                  accent: .systemBlue, style: .glass, dark: false, chat: CommandemChat(),
                  onSelectTab: { _ in }, onReorder: { _, _ in }, onToggleHidden: { _ in },
                  onMoveGroup: { _, _ in }, onSetIconsOnly: { _ in }, onSetIconSizeRaw: { _ in }, onReset: {})
        let chips = bar.arrangedSubviews.compactMap { $0 as? ProjectGroupChipView }
        XCTAssertEqual(chips.count, 6)
        for (i, chip) in chips.enumerated() {
            let tip = chip.toolTip ?? ""
            XCTAssertFalse(tip.isEmpty)
            XCTAssertLessThanOrEqual(tip.count, ProjectTabBar.Group.tooltipLimit, "tooltip too long: \(tip)")
            XCTAssertTrue(tip.hasSuffix("(\u{2318}\(i + 1))"), tip)
        }
        let plan = chips[2]
        XCTAssertEqual(plan.accessibilityHelp(), "Plan: this project. Missions, Campaigns, Notes, Links")
        XCTAssertEqual(chips[1].accessibilityLabel(), "Bridge")
    }
}
