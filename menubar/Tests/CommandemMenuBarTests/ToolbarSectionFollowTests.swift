import XCTest
@testable import CommandemMenuBar

/// A section button reopens what its section LAST DISPLAYED, however the pane
/// got there (cycle shortcut, notification, deep link), so clicking an already
/// lit button never changes the pane.
@MainActor
final class ToolbarSectionFollowTests: XCTestCase {
    private var suiteName = ""
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "ToolbarFollow " + UUID().uuidString
        defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        super.tearDown()
    }

    private func target(_ s: ProjectNavStrip.Section, _ project: String = "P") -> ProjectNavStrip.Entry? {
        ProjectSectionNav.target(for: s, project: project, hiddenRaw: "")
    }

    /// The reviewer's route: Monitor memory = Control, cycle to Log (cycleTab only
    /// sets the tab), click the lit Monitor button: it must stay on Log.
    func testCyclingToAPaneThenClickingTheLitButtonStaysOnThatPane() {
        let state = ProjectViewState(project: "P")
        ProjectSectionNav.navigate(to: .tab(.actions), project: "P")
        state.tab = .actions
        XCTAssertEqual(target(.monitor), .tab(.actions))
        state.tab = .log          // what cycleTab does
        XCTAssertEqual(target(.monitor), .tab(.log), "the lit Monitor button must reopen Log")
    }

    func testNotificationAndDeepLinkRoutesAreFollowedToo() {
        let state = ProjectViewState(project: "P")
        state.tab = .board        // NotificationDestination routes set the tab directly
        XCTAssertEqual(target(.monitor), .tab(.board))
        state.tab = .diff         // Code is not a section: nothing recorded
        XCTAssertEqual(target(.monitor), .tab(.board))
        state.tab = .stats
        XCTAssertEqual(target(.review), .tab(.stats))
        // A deep link that lands on the Roadmap tab shows the project's remembered sub-tab.
        RoadmapTabPrefs.remember(.campaigns, project: "P")
        state.tab = .roadmap
        XCTAssertEqual(target(.plan), .roadmap(.campaigns))
    }

    func testSecondaryPaneFollowsItsProjectToo() {
        let second = ProjectViewState(project: "P", prefKey: "Psecondary")
        second.tab = .config
        XCTAssertEqual(target(.monitor), .tab(.config))
    }
}
