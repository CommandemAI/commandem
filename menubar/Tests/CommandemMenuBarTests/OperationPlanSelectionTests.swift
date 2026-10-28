import XCTest
@testable import CommandemMenuBar

final class OperationPlanSelectionTests: XCTestCase {
    private func mission(project: String = "Atlas", root: String = "/fixtures/atlas",
                         id: String? = "m-0000000a", title: String = "Bounded work",
                         index: Int = 1) throws -> CommandemRoadmapBoard.Mission {
        var json: [String: Any] = ["project": project, "working_dir": root,
                                  "index": index, "title": title, "status": "now",
                                  "depends_on": [], "dependency_issues": []]
        if let id { json["id"] = id }
        return try JSONDecoder().decode(CommandemRoadmapBoard.Mission.self,
                                       from: JSONSerialization.data(withJSONObject: json))
    }

    func testExactStableIdentityNeverFallsBackToIndex() throws {
        let item = try XCTUnwrap(OperationPlanSelection.item(for: mission(index: 99)))
        XCTAssertEqual(item.ref, "Atlas@m-0000000a")
        XCTAssertEqual(item.root, "/fixtures/atlas")
        XCTAssertNil(OperationPlanSelection.item(for: try mission(id: nil)))
        XCTAssertNil(OperationPlanSelection.item(for: try mission(id: "m-12")))
        XCTAssertNil(OperationPlanSelection.item(for: try mission(id: "m-0000000A")))
    }

    func testInvalidRootNameAndMissingTitleAreNotSelectable() throws {
        for root in ["", "relative", "/fixtures/../elsewhere", "/fixtures/./atlas"] {
            XCTAssertNil(OperationPlanSelection.item(for: try mission(root: root)), root)
        }
        for project in ["", " Atlas", "Atlas@other", "Atlas\nOther"] {
            XCTAssertNil(OperationPlanSelection.item(for: try mission(project: project)), project)
        }
        XCTAssertNil(OperationPlanSelection.item(for: try mission(title: "")))
    }

    func testSelectionSortIsDeterministicAndReferencesAreUnique() throws {
        let a = try XCTUnwrap(OperationPlanSelection.item(for: mission()))
        let b = try XCTUnwrap(OperationPlanSelection.item(for: mission(project: "Tide", root: "/fixtures/tide", id: "m-0000000b")))
        XCTAssertEqual(try OperationPlanSelection.sorted([b, a]).map(\.ref), [a.ref, b.ref])
        XCTAssertThrowsError(try OperationPlanSelection.sorted([]))
        let moved = OperationPlanSelection.Item(project: a.project, root: "/fixtures/moved", missionID: a.missionID, title: a.title)
        XCTAssertNotEqual(a.id, moved.id)
        XCTAssertThrowsError(try OperationPlanSelection.sorted([a, moved]))
        let renamedTitle = OperationPlanSelection.Item(project: a.project, root: a.root, missionID: a.missionID, title: "New title")
        XCTAssertThrowsError(try OperationPlanSelection.sorted([a, renamedTitle]))
    }

    func testReconcileRetainsOnlyExactCurrentIdentity() throws {
        let current = try mission()
        let item = try XCTUnwrap(OperationPlanSelection.item(for: current))
        XCTAssertEqual(OperationPlanSelection.reconcile([item], against: [current]), [item])
        for changed in [try mission(root: "/fixtures/moved"), try mission(project: "NewName"),
                        try mission(id: "m-0000000b"), try mission(title: "New title")] {
            XCTAssertTrue(OperationPlanSelection.reconcile([item], against: [changed]).isEmpty)
        }
        XCTAssertTrue(OperationPlanSelection.reconcile([item], against: []).isEmpty)
        XCTAssertTrue(OperationPlanSelection.reconcile([item], against: [current, current]).isEmpty)
    }

    func testSelectionBoundRefusesRatherThanTruncates() throws {
        let items = Set((0..<257).map { index in
            OperationPlanSelection.Item(project: "Atlas", root: "/fixtures/atlas",
                                        missionID: String(format: "m-%08x", index), title: "Work \(index)")
        })
        XCTAssertThrowsError(try OperationPlanSelection.sorted(items))
        XCTAssertEqual(try OperationPlanSelection.sorted(Set(items.prefix(256))).count, 256)
    }

    func testArgumentsAreExactRepeatedSelectionAndStageOnly() {
        let a = OperationPlanSelection.Item(project: "Atlas", root: "/fixtures/atlas", missionID: "m-0000000a", title: "A")
        let b = OperationPlanSelection.Item(project: "Tide", root: "/fixtures/tide", missionID: "m-0000000b", title: "B")
        let preview = ["op", "plan", "--json", "--mission", a.ref, "--mission", b.ref]
        XCTAssertEqual(OperationPlanContract.arguments(items: [b, a], stage: false), preview)
        XCTAssertEqual(OperationPlanContract.arguments(items: [b, a], stage: true), preview + ["--stage"])
        for flag in ["start", "--execute", "--yes", "--force", "--agent", "--model"] {
            XCTAssertFalse(preview.contains(flag))
        }
    }
}
