import XCTest
@testable import CommandemMenuBar

final class ProjectOverviewUsageRouteTests: XCTestCase {
    @MainActor func testProjectDetailsCarriesItsExactScopeToTheUsagePane() {
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false)
        model.openUsage(for: "Café / tooling")
        XCTAssertEqual(model.pendingWindowCommand, "usageDetails")
        XCTAssertEqual(model.pendingUsageProject, "Café / tooling")
        XCTAssertEqual(WorkPane.forCommand(model.pendingWindowCommand ?? ""), .usage)
    }
}
