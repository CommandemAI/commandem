import XCTest
@testable import CommandemMenuBar

final class SidebarActivityTests: XCTestCase {
    func testDifferentDestinationOpensItsPanel() {
        let decision = SidebarActivityDecision.select(
            current: .projects, collapsed: true, tapped: .search)
        XCTAssertEqual(decision, .init(destination: .search, collapsed: false))
    }

    func testRetappingActiveDestinationTogglesItsPanel() {
        XCTAssertEqual(
            SidebarActivityDecision.select(current: .files, collapsed: false, tapped: .files),
            .init(destination: .files, collapsed: true))
        XCTAssertEqual(
            SidebarActivityDecision.select(current: .files, collapsed: true, tapped: .files),
            .init(destination: .files, collapsed: false))
    }

    func testProjectRequirementsMatchContextualPanels() {
        XCTAssertFalse(SidebarActivityDestination.projects.requiresProject)
        XCTAssertFalse(SidebarActivityDestination.agents.requiresProject)
        XCTAssertTrue(SidebarActivityDestination.files.requiresProject)
        XCTAssertTrue(SidebarActivityDestination.search.requiresProject)
        XCTAssertTrue(SidebarActivityDestination.changes.requiresProject)
    }
}
