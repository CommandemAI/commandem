import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor final class SidebarProjectionTests: XCTestCase {
    private func project(_ name: String, path: String = "/owned/plain/project", tags: [String] = [],
                         branch: String? = nil, count: Int? = nil) throws -> CommandemProject {
        var wire: [String: Any] = ["name": name, "working_dir": path, "tags": tags]
        if let branch { wire["git"] = ["branch": branch] }
        if let count { wire["workbench_count"] = count }
        return try JSONDecoder().decode(CommandemProject.self, from: JSONSerialization.data(withJSONObject: wire))
    }
    func testPreparedClassificationMatchesExistingVisibilityAndWireCountPolicy() throws {
        let rows = try [project("A"), project("A-B"), project("A-B-lane", path: "/owned/worktrees/lane"),
                        project("Orphan-lane", tags: ["agent-worktree"]), project("fixture", tags: ["research-fixture"])]
        let projection = SidebarTree.Projection(rows)
        XCTAssertEqual(projection.parentByName["A-B-lane"], "A-B")
        XCTAssertEqual(projection.counts, ["A-B": 1])
        for row in rows {
            for search in ["", "lane", "fixture", "missing"] {
                XCTAssertEqual(projection.rowHidden(row, search: search), SidebarTree.rowHidden(row, among: rows, search: search))
            }
        }
        XCTAssertFalse(projection.rowHidden(rows[2], search: "", expandedParents: ["A-B"]))
        XCTAssertFalse(projection.rowHidden(rows[4], search: "", showInfra: true))
        let wireRows = try [project("A", count: 7), project("A-lane", tags: ["agent-worktree"])]
        XCTAssertEqual(SidebarTree.Projection(wireRows).counts, ["A": 7])
    }
    func testModelPreparesAndInvalidatesClassificationOnProjectPublication() throws {
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.projects = try [project("A"), project("A-lane", path: "/owned/plain/lane")]
        XCTAssertTrue(model.sidebarTreeProjection.workbenchNames.isEmpty)
        model.projects = try [project("A"), project("A-lane", path: "/owned/worktrees/lane")]
        XCTAssertEqual(model.sidebarTreeProjection.workbenchNames, ["A-lane"])
        XCTAssertEqual(model.sidebarTreeProjection.parentByName["A-lane"], "A")
        let saved = model.sidebarTreeProjection
        let unchanged = model.projects
        model.projects = unchanged
        XCTAssertEqual(model.sidebarTreeProjection, saved)
    }
}
