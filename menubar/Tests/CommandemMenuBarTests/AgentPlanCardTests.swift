import XCTest
@testable import CommandemMenuBar

// 2026-09-24: the awaiting-approval card rendered "Plan ready: <task>", so a
// ~1,300-character queued brief appeared as one giant block and the plan
// itself was never shown. These pin the pieces that fix it.
final class AgentPlanCardTests: XCTestCase {
    func testTitleIsTheFirstLineClippedAtAWordBoundary() {
        let brief = "Mission 542: extend scripts/git-hooks/roadmap-guard.sh to also refuse a staged commandem.toml that DROPS any mission id present at HEAD and more words beyond the cap"
        let t = AgentPlanCard.title(task: brief)
        XCTAssertLessThanOrEqual(t.count, AgentPlanCard.titleCap + 1)
        XCTAssertTrue(t.hasSuffix("…"))
        XCTAssertTrue(t.hasPrefix("Mission 542:"))
        XCTAssertEqual(AgentPlanCard.title(task: "\n\nShort task\nsecond line"), "Short task")
    }

    func testPreviewShowsTheLeadingLinesAndReportsMore() {
        let plan = "\n# Plan\n" + (1...20).map { "step \($0)" }.joined(separator: "\n")
        let p = AgentPlanCard.preview(plan: plan, lines: 4)
        XCTAssertEqual(p.text, "# Plan\nstep 1\nstep 2\nstep 3")
        XCTAssertTrue(p.truncated)
        XCTAssertFalse(AgentPlanCard.preview(plan: "one\ntwo", lines: 8).truncated)
    }

    func testDisplayBoundsLayoutOnALineBoundary() {
        let plan = String(repeating: "a plan line\n", count: 5_000)
        let d = AgentPlanCard.display(plan: plan, cap: 1_000)
        XCTAssertLessThan(d.count, 1_200)
        XCTAssertTrue(d.contains("plan continues"))
        XCTAssertEqual(AgentPlanCard.display(plan: "short", cap: 1_000), "short")
    }

    func testDecodesTheQueueRunJSON() {
        let json = ##"{"run": {"run_id": "r1", "task": "t", "plan": "# The plan"}}"##
        XCTAssertEqual(AgentPlanCard.decodePlan(json), "# The plan")
        XCTAssertEqual(AgentPlanCard.decodePlan(#"{"run": {"run_id": "r1"}}"#), "")
        XCTAssertNil(AgentPlanCard.decodePlan("not json"))
    }

    // Return in the pane's "Ask the agent to..." field must never approve a
    // run that writes files.
    func testApproveIsNotTheDefaultAction() {
        XCTAssertNil(AgentPlanCard.approveShortcut)
    }
}
