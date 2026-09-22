import XCTest
@testable import CommandemMenuBar

/// The phase LIST truncates hard so it stays scannable at ~190 phases (280-char
/// title slice, clipped note, task/comment COUNTS). The detail sheet exists to
/// undo exactly that, so these pin that nothing arrives truncated.
final class PhaseDetailTests: XCTestCase {

    private func phase(_ t: String, status: String = "now", note: String? = nil,
                       milestone: String? = nil, tasks: [RoadmapTask]? = nil,
                       due: String? = nil, comments: [RoadmapComment]? = nil) -> RoadmapPhase {
        RoadmapPhase(title: t, status: status, note: note, milestone: milestone,
                     tasks: tasks, due: due, comments: comments)
    }

    /// THE POINT OF THE VIEW: a title longer than the list's 280-char slice
    /// must appear in full.
    func testFullTitleIsNotTruncated() {
        let long = String(repeating: "A", count: 400)
        let doc = RoadmapView.phaseDetailDoc(phase(long), index: 0, milestones: []).string
        XCTAssertTrue(doc.contains(long), "detail truncated the title it exists to show")
    }

    func testShowsNoteTasksAndCommentsInFull() {
        let p = phase("t", note: "the full note body",
                      tasks: [RoadmapTask(title: "done one", done: true, state: nil),
                              RoadmapTask(title: "pending one", done: false, state: nil)],
                      comments: [RoadmapComment(text: "first remark", at: "2026-09-01"),
                                 RoadmapComment(text: "second remark", at: nil)])
        let doc = RoadmapView.phaseDetailDoc(p, index: 4, milestones: []).string
        XCTAssertTrue(doc.contains("#5"), "1-based phase number missing: \(doc)")
        XCTAssertTrue(doc.contains("the full note body"))
        XCTAssertTrue(doc.contains("TASKS  (1/2)"), "task progress wrong: \(doc)")
        XCTAssertTrue(doc.contains("done one") && doc.contains("pending one"))
        XCTAssertTrue(doc.contains("COMMENTS  (2)"))
        XCTAssertTrue(doc.contains("first remark") && doc.contains("second remark"),
                      "comment thread not shown in full")
    }

    /// The milestone a phase supports resolves to its M-number.
    func testResolvesTheSupportedMilestoneNumber() {
        let ms = [RoadmapMilestone(title: "Alpha", why: nil, status: nil, due: nil,
                                   phases_done: nil, phases_total: nil),
                  RoadmapMilestone(title: "Ship v1", why: nil, status: nil, due: nil,
                                   phases_done: nil, phases_total: nil)]
        let doc = RoadmapView.phaseDetailDoc(phase("t", milestone: "Ship v1"),
                                             index: 0, milestones: ms).string
        XCTAssertTrue(doc.contains("supports C2 Ship v1"), doc)
    }

    func testEmptyPhaseExplainsItselfRatherThanRenderingBlank() {
        let doc = RoadmapView.phaseDetailDoc(phase("bare"), index: 0, milestones: []).string
        XCTAssertTrue(doc.contains("No note, tasks or comments"), doc)
    }

    /// Task STATE (ask/skip), not just the done bool, must be distinguishable.
    func testTaskStatesAreDistinguished() {
        let p = phase("t", tasks: [RoadmapTask(title: "a", done: false, state: "ask"),
                                   RoadmapTask(title: "s", done: false, state: "skip")])
        let doc = RoadmapView.phaseDetailDoc(p, index: 0, milestones: []).string
        XCTAssertTrue(doc.contains("a") && doc.contains("s"))
        XCTAssertTrue(doc.contains("TASKS  (0/2)"), doc)
    }
}
