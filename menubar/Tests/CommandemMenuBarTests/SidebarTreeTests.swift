import XCTest
@testable import CommandemMenuBar

final class SidebarTreeTests: XCTestCase {
    // Decode from the wire shape, the same idiom CommandemWindowTests uses.
    private func proj(_ name: String, tags: [String]? = nil, dirty: Bool? = nil,
                      branch: String? = nil, workingDir: String? = nil,
                      workbenchCount: Int? = nil) -> CommandemProject {
        var fields = ["\"name\":\"\(name)\"",
                      "\"working_dir\":\"\(workingDir ?? "/tmp/\(name)")\""]
        if let tags { fields.append("\"tags\":[\(tags.map { "\"\($0)\"" }.joined(separator: ","))]") }
        if dirty != nil || branch != nil {
            var gitBits: [String] = []
            if let dirty { gitBits.append("\"dirty\":\(dirty)") }
            if let branch { gitBits.append("\"branch\":\"\(branch)\"") }
            fields.append("\"git\":{" + gitBits.joined(separator: ",") + "}")
        }
        if let workbenchCount { fields.append("\"workbench_count\":\(workbenchCount)") }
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

    /// Owner report 2026-09-24: benchmark-spike-v2-* and demo-app filled the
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

    // MARK: - isWorkbench branch fallback (2026-10-14 coordination note)
    //
    // The sibling lane adding a Go-side marker had not landed any commits
    // yet when this was written (agent/claude-g1-uxgoa == main). Until/
    // unless a dedicated field appears, the registry's "agent-worktree" tag
    // IS the Go-side marker -- but `workbench.BranchFor` puts every lane on
    // an "agent/<slug>" branch UNCONDITIONALLY, so that's the more durable
    // signal to fall back to defensively (a lane that predates tagging, or
    // whose tag write raced/failed, still has the branch).

    func testIsWorkbenchFallsBackToTheAgentBranchPrefixWithoutTheTag() {
        let untaggedLane = proj("Commandem-claude-g1-uxswifta", branch: "agent/claude-g1-uxswifta")
        XCTAssertTrue(SidebarTree.isWorkbench(untaggedLane),
                     "an agent/* branch alone must be recognized, tag or not")
    }

    func testIsWorkbenchStillHonorsTheTagWithoutAnAgentBranch() {
        // A lane whose git info hasn't loaded yet (nil branch) must still be
        // recognized by its tag -- the branch check is an OR, never a
        // replacement.
        let tagOnly = proj("Commandem-claude", tags: ["agent-worktree"])
        XCTAssertTrue(SidebarTree.isWorkbench(tagOnly))
    }

    func testIsWorkbenchRejectsAnOrdinaryProjectOnAFeatureBranch() {
        let ordinary = proj("Nimbus", branch: "feature/agent-onboarding")
        XCTAssertFalse(SidebarTree.isWorkbench(ordinary),
                       "only an EXACT agent/ prefix counts, not a branch that merely contains 'agent'")
    }

    func testBranchFallbackAlsoResolvesParentAndHiding() {
        // End-to-end through parent()/rowHidden(), not just isWorkbench():
        // an untagged-but-branch-named lane must nest and hide exactly like
        // a tagged one.
        let all = [proj("Commandem"), proj("Commandem-uxgoa", branch: "agent/uxgoa")]
        XCTAssertEqual(SidebarTree.parent(of: all[1], among: all), "Commandem")
        XCTAssertTrue(SidebarTree.rowHidden(all[1], among: all, search: ""))
    }

    // MARK: - expandedParents (the per-project "N workbenches" affordance)

    func testExpandedParentShowsItsWorkbenchRowEvenWithoutSearchOrShowInfra() {
        let all = [proj("Commandem"), proj("Commandem-claude", tags: ["agent-worktree"])]
        XCTAssertTrue(SidebarTree.rowHidden(all[1], among: all, search: ""),
                     "collapsed by default")
        XCTAssertFalse(
            SidebarTree.rowHidden(all[1], among: all, search: "", expandedParents: ["Commandem"]),
            "expanding its parent must show it without touching the global toggle")
    }

    func testExpandingADifferentParentDoesNotLeakIntoAnotherOnes() {
        let all = [proj("A"), proj("A-claude", tags: ["agent-worktree"]),
                   proj("B"), proj("B-claude", tags: ["agent-worktree"])]
        XCTAssertFalse(SidebarTree.rowHidden(all[1], among: all, search: "", expandedParents: ["A"]))
        XCTAssertTrue(SidebarTree.rowHidden(all[3], among: all, search: "", expandedParents: ["A"]),
                     "expanding A must not reveal B's workbench")
    }

    // MARK: - isWorkbench path fallback (mirrors internal/workbench.
    // isLaneProject's OWN fallback, Mission 800 2026-10-14)

    func testIsWorkbenchFallsBackToTheWorktreesSiblingDirWithoutTagOrBranch() {
        let lane = proj("Commandem-codex",
                        workingDir: "/Users/x/Code/worktrees/commandem-codex")
        XCTAssertTrue(SidebarTree.isWorkbench(lane),
                     "a working_dir sibling of 'worktrees/' must be recognized, tag or not")
    }

    func testIsWorkbenchRejectsAnOrdinaryProjectEvenInsideAWorktreesDirName() {
        // The dir must be the PARENT, matching workbench.DirFor's layout
        // exactly -- a project whose OWN name is "worktrees" (a subdir of
        // it, not a sibling) must not match.
        let ordinary = proj("worktrees", workingDir: "/Users/x/Code/worktrees")
        XCTAssertFalse(SidebarTree.isWorkbench(ordinary))
    }

    // MARK: - SidebarWorkbenchCounts (Go-authoritative workbench_count)

    func testWorkbenchCountsPrefersTheGoFieldWhenPresent() {
        let all = [proj("Commandem", workbenchCount: 2),
                   proj("Commandem-claude", tags: ["agent-worktree"]),
                   proj("Commandem-codex", tags: ["agent-worktree"])]
        XCTAssertEqual(SidebarWorkbenchCounts.compute(all), ["Commandem": 2],
                       "the Go-reported count wins even though only 2 of the 2 "
                       + "actual lane rows are present in this snapshot")
    }

    func testWorkbenchCountsOmitsAZeroCountProject() {
        let all = [proj("Commandem", workbenchCount: 0)]
        XCTAssertTrue(SidebarWorkbenchCounts.compute(all).isEmpty)
    }

    func testWorkbenchCountsFallsBackToClientTallyOnAnOlderBinary() {
        // No project decodes workbench_count at all (an older commandem
        // core) -- fall back to the SidebarTree.children scan so the chip
        // still works, just computed locally instead of Go-authoritatively.
        let all = [proj("Commandem"), proj("Commandem-claude", tags: ["agent-worktree"])]
        XCTAssertEqual(SidebarWorkbenchCounts.compute(all), ["Commandem": 1])
    }
}