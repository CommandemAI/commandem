import XCTest
@testable import CommandemMenuBar

/// The mission LIST truncates hard so it stays scannable at ~190 missions (280-char
/// title slice, clipped note, task/comment COUNTS). The detail sheet exists to
/// undo exactly that, so these pin that nothing arrives truncated.
final class MissionDetailTests: XCTestCase {

    private func mission(_ t: String, status: String = "now", note: String? = nil,
                       campaign: String? = nil, tasks: [RoadmapTask]? = nil,
                       due: String? = nil, comments: [RoadmapComment]? = nil) -> RoadmapMission {
        RoadmapMission(title: t, status: status, note: note, campaign: campaign,
                     tasks: tasks, due: due, comments: comments)
    }

    /// THE POINT OF THE VIEW: a title longer than the list's 280-char slice
    /// must appear in full.
    func testFullTitleIsNotTruncated() {
        let long = String(repeating: "A", count: 400)
        let doc = RoadmapView.missionDetailDoc(mission(long), index: 0, campaigns: []).string
        XCTAssertTrue(doc.contains(long), "detail truncated the title it exists to show")
    }

    func testShowsNoteTasksAndCommentsInFull() {
        let p = mission("t", note: "the full note body",
                      tasks: [RoadmapTask(title: "done one", done: true, state: nil),
                              RoadmapTask(title: "pending one", done: false, state: nil)],
                      comments: [RoadmapComment(text: "first remark", at: "2026-09-01"),
                                 RoadmapComment(text: "second remark", at: nil)])
        let doc = RoadmapView.missionDetailDoc(p, index: 4, campaigns: []).string
        XCTAssertTrue(doc.contains("#5"), "1-based mission number missing: \(doc)")
        XCTAssertTrue(doc.contains("the full note body"))
        XCTAssertTrue(doc.contains("TASKS  (1/2)"), "task progress wrong: \(doc)")
        XCTAssertTrue(doc.contains("done one") && doc.contains("pending one"))
        XCTAssertTrue(doc.contains("ROADMAP HISTORY  (2)"))
        XCTAssertTrue(doc.contains("first remark") && doc.contains("second remark"),
                      "comment thread not shown in full")
    }

    /// The campaign a mission supports resolves to its M-number.
    func testResolvesTheSupportedCampaignNumber() {
        let ms = [RoadmapCampaign(title: "Alpha", why: nil, status: nil, due: nil,
                                   missions_done: nil, missions_total: nil),
                  RoadmapCampaign(title: "Ship v1", why: nil, status: nil, due: nil,
                                   missions_done: nil, missions_total: nil)]
        let doc = RoadmapView.missionDetailDoc(mission("t", campaign: "Ship v1"),
                                             index: 0, campaigns: ms).string
        XCTAssertTrue(doc.contains("supports C2 Ship v1"), doc)
    }

    func testEmptyMissionExplainsItselfRatherThanRenderingBlank() {
        let doc = RoadmapView.missionDetailDoc(mission("bare"), index: 0, campaigns: []).string
        XCTAssertTrue(doc.contains("No note, tasks or comments"), doc)
    }

    /// Task STATE (ask/skip), not just the done bool, must be distinguishable.
    func testTaskStatesAreDistinguished() {
        let p = mission("t", tasks: [RoadmapTask(title: "a", done: false, state: "ask"),
                                   RoadmapTask(title: "s", done: false, state: "skip")])
        let doc = RoadmapView.missionDetailDoc(p, index: 0, campaigns: []).string
        XCTAssertTrue(doc.contains("a") && doc.contains("s"))
        XCTAssertTrue(doc.contains("TASKS  (0/2)"), doc)
    }

    /// Owner, 2026-10-06: "why can't I toggle a task after opening a
    /// Mission" -- the detail doc's task rows previously carried NO .link
    /// attribute at all, so MissionDetailSheet's onLink had nothing to
    /// receive a click from. Pins the same commandem://task/<mission>/<task>
    /// scheme the glance/editor docs already use (RoadmapView.glanceLink),
    /// so a future change to that scheme breaks this test too, not just the
    /// glance's.
    func testTaskRowsCarryAClickableLink() {
        let p = mission("t", tasks: [RoadmapTask(title: "first", done: false, state: nil),
                                   RoadmapTask(title: "second", done: true, state: nil)])
        let doc = RoadmapView.missionDetailDoc(p, index: 4, campaigns: [])
        var links: [URL] = []
        doc.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.length)) { value, _, _ in
            if let url = value as? URL { links.append(url) }
        }
        XCTAssertEqual(links.sorted { $0.absoluteString < $1.absoluteString },
                       [RoadmapView.glanceLink("task", 4, 0), RoadmapView.glanceLink("task", 4, 1)]
                           .sorted { $0.absoluteString < $1.absoluteString })
    }

    /// MissionDetailSheet's optimistic local cycle must match the CLI's own
    /// order exactly (cmd/commandem/roadmap.go: "--cycle-task M advances task
    /// M through pending -> done -> ask -> skip" then wraps) -- this is what
    /// the sheet shows BEFORE the CLI round trip completes, so a mismatch
    /// would flash the wrong state for one frame every click, every time.
    func testTaskCycleOrderMatchesTheCLI() {
        let pending = RoadmapTask(title: "t", done: false, state: nil)
        let done = MissionDetailSheet.nextTaskState(pending)
        XCTAssertEqual(done.effectiveState, "done")
        let ask = MissionDetailSheet.nextTaskState(done)
        XCTAssertEqual(ask.effectiveState, "ask")
        let skip = MissionDetailSheet.nextTaskState(ask)
        XCTAssertEqual(skip.effectiveState, "skip")
        let wrapped = MissionDetailSheet.nextTaskState(skip)
        XCTAssertEqual(wrapped.effectiveState, "pending", "skip must wrap back to pending")
    }
}
