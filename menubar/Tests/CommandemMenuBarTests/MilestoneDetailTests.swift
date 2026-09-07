import XCTest
@testable import CommandemMenuBar

/// The milestone detail view's load-bearing logic is the ASSOCIATION (which
/// phases belong to this milestone) and the GROUPING (which are done). Both can
/// be silently wrong and still render something plausible, so they are pinned.
final class MilestoneDetailTests: XCTestCase {

    private func phase(_ t: String, _ status: String, milestone: String?,
                       tasks: [RoadmapTask]? = nil) -> RoadmapPhase {
        RoadmapPhase(title: t, status: status, note: nil, milestone: milestone,
                     tasks: tasks, due: nil, comments: nil)
    }
    private let m = RoadmapMilestone(title: "Ship v1", why: "the goal",
                                     status: "now", due: "2026-10-01",
                                     phases_done: 99, phases_total: 99)

    func testAssociatesOnlyPhasesAlignedToThisMilestone() {
        let phases = [
            phase("a", "now",  milestone: "Ship v1"),
            phase("b", "done", milestone: "Ship v1"),
            phase("c", "now",  milestone: "Other"),
            phase("d", "next", milestone: nil),
        ]
        let g = RoadmapView.milestonePhases(m, phases)
        XCTAssertEqual(g.now, [0])
        XCTAssertEqual(g.done, [1])
        XCTAssertTrue(g.next.isEmpty, "unaligned phase leaked in")
        XCTAssertTrue(g.other.isEmpty)
    }

    func testGroupsEveryStatusIncludingUnknownOnes() {
        let phases = [
            phase("a", "now", milestone: "Ship v1"),
            phase("b", "next", milestone: "Ship v1"),
            phase("c", "later", milestone: "Ship v1"),
            phase("d", "blocked", milestone: "Ship v1"),
            phase("e", "done", milestone: "Ship v1"),
        ]
        let g = RoadmapView.milestonePhases(m, phases)
        XCTAssertEqual(g.now, [0]); XCTAssertEqual(g.next, [1])
        XCTAssertEqual(g.other, [2, 3], "unknown statuses must fall into LATER, not vanish")
        XCTAssertEqual(g.done, [4])
    }

    /// Progress is computed from the ACTUAL aligned phases, never the stored
    /// phases_done/phases_total counters -- those drift, the phase list cannot.
    /// The fixture's milestone claims 99/99 while only 1 of 2 phases is done.
    func testProgressIgnoresStaleStoredCounters() {
        let phases = [phase("a", "now", milestone: "Ship v1"),
                      phase("b", "done", milestone: "Ship v1")]
        let doc = RoadmapView.milestoneDetailDoc(m, index: 0, phases: phases).string
        XCTAssertTrue(doc.contains("1/2 phases complete"), "used stale counters: \(doc)")
        XCTAssertFalse(doc.contains("99"), "stale stored counter leaked into the view")
    }

    func testEmptyMilestoneExplainsItselfInsteadOfRenderingBlank() {
        let doc = RoadmapView.milestoneDetailDoc(m, index: 2, phases: []).string
        XCTAssertTrue(doc.contains("No phases are aligned"), doc)
        XCTAssertTrue(doc.contains("M3"), "milestone number should be 1-based: \(doc)")
    }

    /// The "a lot more detail" the request asked for: task progress + the
    /// completed section must actually appear.
    func testShowsTaskProgressAndACompletedSection() {
        let phases = [
            phase("build it", "now", milestone: "Ship v1",
                  tasks: [RoadmapTask(title: "t1", state: "done"),
                          RoadmapTask(title: "t2", state: "todo")]),
            phase("shipped thing", "done", milestone: "Ship v1"),
        ]
        let doc = RoadmapView.milestoneDetailDoc(m, index: 0, phases: phases).string
        XCTAssertTrue(doc.contains("1/2 tasks"), "task progress missing: \(doc)")
        XCTAssertTrue(doc.contains("COMPLETED"), "completed section missing: \(doc)")
        XCTAssertTrue(doc.contains("shipped thing"))
        XCTAssertTrue(doc.contains("the goal"), "milestone why missing")
    }
}
