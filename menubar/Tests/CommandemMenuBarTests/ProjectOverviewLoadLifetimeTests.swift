import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProjectOverviewLoadLifetimeTests: XCTestCase {
    func testStreamPublicationsDoNotCancelSupplementaryReads() {
        let mount = UUID()
        let context = ProjectDashboardLoading.Controller.Context(project: "P", executable: "/private/cli", mountID: mount)
        let first = ProjectOverviewTab.LoadKey(project: "P", publications: 1, refresh: 0, context: context, hasSnapshot: true)
        let next = ProjectOverviewTab.LoadKey(project: "P", publications: 2, refresh: 0, context: context, hasSnapshot: true)
        XCTAssertEqual(first, next, "each stream publication must rebuild the snapshot without canceling a slow token/receipt read")
    }
    func testFirstSnapshotExplicitRefreshAndContextStillRestartReads() {
        let context = ProjectDashboardLoading.Controller.Context(project: "P", executable: "/private/cli", mountID: UUID())
        let base = ProjectOverviewTab.LoadKey(project: "P", publications: 1, refresh: 0, context: context, hasSnapshot: true)
        XCTAssertNotEqual(base, .init(project: "P", publications: 1, refresh: 0, context: context, hasSnapshot: false))
        XCTAssertNotEqual(base, .init(project: "P", publications: 1, refresh: 1, context: context, hasSnapshot: true))
        let second = ProjectDashboardLoading.Controller.Context(project: "P", executable: "/private/cli", mountID: UUID())
        XCTAssertNotEqual(base, .init(project: "P", publications: 1, refresh: 0, context: second, hasSnapshot: true))
    }
}
