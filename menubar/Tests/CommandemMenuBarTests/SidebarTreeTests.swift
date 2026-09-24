import XCTest
@testable import CommandemMenuBar

final class SidebarTreeTests: XCTestCase {
    // Decode from the wire shape, the same idiom CommandemWindowTests uses.
    private func proj(_ name: String, tags: [String]? = nil, dirty: Bool? = nil) -> CommandemProject {
        var fields = ["\"name\":\"\(name)\"", "\"working_dir\":\"/tmp/\(name)\""]
        if let tags { fields.append("\"tags\":[\(tags.map { "\"\($0)\"" }.joined(separator: ","))]") }
        if let dirty { fields.append("\"git\":{\"dirty\":\(dirty)}") }
        let json = "{" + fields.joined(separator: ",") + "}"
        return try! JSONDecoder().decode(CommandemProject.self, from: Data(json.utf8))
    }

    func testWorkbenchNestsUnderItsBase() {
        let all = [proj("Commandem"), proj("Commandem-claude", tags: ["agent-worktree"]),
                   proj("Commandem-codex", tags: ["agent-worktree"])]
        let kids = SidebarTree.children(in: all)
        XCTAssertEqual(kids["Commandem"]?.map(\.name), ["Commandem-claude", "Commandem-codex"])
        XCTAssertNil(kids["Commandem-claude"])
    }

    func testLongestRegisteredPrefixWins() {
        let all = [proj("a"), proj("a-b"), proj("a-b-codex", tags: ["agent-worktree"])]
        XCTAssertEqual(SidebarTree.parent(of: all[2], among: all), "a-b")
    }

    func testDashNamedRealProjectsAreNeverNested() {
        // "Portfolio-2024" is a real project, not a workbench; no tag, no nesting.
        let all = [proj("Portfolio"), proj("Portfolio-2024")]
        XCTAssertTrue(SidebarTree.children(in: all).isEmpty)
    }

    func testOrphanWorkbenchStaysTopLevel() {
        let all = [proj("Other"), proj("Gone-claude", tags: ["agent-worktree"])]
        XCTAssertNil(SidebarTree.parent(of: all[1], among: all))
        XCTAssertTrue(SidebarTree.children(in: all).isEmpty)
    }

    func testAWorkbenchIsNeverSomeoneElsesParent() {
        let all = [proj("X"), proj("X-claude", tags: ["agent-worktree"]),
                   proj("X-claude-codex", tags: ["agent-worktree"])]
        XCTAssertEqual(SidebarTree.parent(of: all[2], among: all), "X")
    }

    // MARK: - Hidden rows + parent badge (supersedes the subtree rendering)

    func testWorkbenchRowHiddenButSearchAndOrphanShow() {
        let all = [proj("Commandem"), proj("Commandem-claude", tags: ["agent-worktree"]),
                   proj("Gone-codex", tags: ["agent-worktree"])]
        XCTAssertTrue(SidebarTree.rowHidden(all[1], among: all, search: ""))
        XCTAssertFalse(SidebarTree.rowHidden(all[1], among: all, search: "claude"),
                       "an explicit search naming the workbench must still find it")
        XCTAssertTrue(SidebarTree.rowHidden(all[1], among: all, search: "zebra"))
        XCTAssertFalse(SidebarTree.rowHidden(all[0], among: all, search: ""), "a real project never hides")
        XCTAssertFalse(SidebarTree.rowHidden(all[2], among: all, search: ""), "an orphan keeps its row")
    }

    // MARK: - Research fixtures + the "show" preference (2026-09-24)

    /// Owner report 2026-09-24: benchmark-spike-v2-* and project0 filled the
    /// sidebar mid-run. A fixture needs no parent to hide (unlike a
    /// workbench), but search still finds it.
    func testResearchFixtureHidesWithoutAParent() {
        let all = [proj("Commandem"), proj("benchmark-spike-v2-injected", tags: ["research-fixture"])]
        XCTAssertTrue(SidebarTree.rowHidden(all[1], among: all, search: ""))
        XCTAssertFalse(SidebarTree.rowHidden(all[1], among: all, search: "benchmark"),
                       "searching a fixture's name must still find it")
        XCTAssertFalse(SidebarTree.rowHidden(proj("benchmark-spike-v2-baseline"), among: all, search: ""),
                       "an UNtagged project never hides, whatever its name looks like")
    }

    func testShowInfraPreferenceShowsEverything() {
        let all = [proj("Commandem"), proj("Commandem-claude", tags: ["agent-worktree"]),
                   proj("benchmark-spike-v2-control", tags: ["research-fixture"])]
        XCTAssertFalse(SidebarTree.rowHidden(all[1], among: all, search: "", showInfra: true))
        XCTAssertFalse(SidebarTree.rowHidden(all[2], among: all, search: "", showInfra: true))
        XCTAssertTrue(SidebarTree.rowHidden(all[1], among: all, search: "", showInfra: false),
                      "the default stays hidden")
    }
}