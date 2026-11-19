import XCTest
@testable import CommandemMenuBar

final class WorkspaceEditTests: XCTestCase {
    func testToggleAddsNonMemberAndDropsMember() {
        XCTAssertEqual(WorkspaceEdit.toggleArguments(workspace: "ws", project: "p", isMember: false),
                       ["workspace", "add", "ws", "p"])
        XCTAssertEqual(WorkspaceEdit.toggleArguments(workspace: "ws", project: "p", isMember: true),
                       ["workspace", "drop", "ws", "p"])
    }

    func testDiffIsSortedAndSymmetric() {
        let d = WorkspaceEdit.diff(old: ["a", "b", "c"], new: ["b", "z", "d"])
        XCTAssertEqual(d.add, ["d", "z"])
        XCTAssertEqual(d.drop, ["a", "c"])
    }

    func testPlanNoChangeIsEmpty() {
        XCTAssertTrue(WorkspaceEdit.plan(oldName: "ws", newName: " ws ", oldMembers: ["a"], newMembers: ["a"]).isEmpty)
    }

    func testPlanRenameFirstThenUsesNewName() {
        let calls = WorkspaceEdit.plan(oldName: "ws", newName: "fresh", oldMembers: ["a", "b"], newMembers: ["b", "c"])
        XCTAssertEqual(calls, [["workspace", "rename", "ws", "fresh"],
                               ["workspace", "add", "fresh", "c"],
                               ["workspace", "drop", "fresh", "a"]])
    }

    func testPlanMembersOnlyKeepsName() {
        let calls = WorkspaceEdit.plan(oldName: "ws", newName: "ws", oldMembers: [], newMembers: ["x", "y"])
        XCTAssertEqual(calls, [["workspace", "add", "ws", "x", "y"]])
    }
}
