import XCTest
@testable import CommandemMenuBar

/// Pins the per-row text caps added for the 2026-10-14 pane=detail:Roadmap
/// HANG/STALL campaign (render_storms.log: repeated 5.4-7.5s HANGs and
/// ~3.4s STALLs, all `pane=detail:Roadmap`, `views=...RoadmapView x1`, with
/// recovery ratios of cpu/wall near 1.0 -- i.e. genuine main-thread
/// computation for the whole duration, not scheduler starvation under the
/// machine's concurrent load).
///
/// CONVICTED MECHANISM: `missionRow` (the ONE live composed SwiftUI row
/// spliced into the open-mission document at the current selection, per
/// "spliced IN POSITION" in RoadmapView.swift) rendered two fields with NO
/// character cap -- `commentList`'s per-comment `Text(c.text)` and
/// `taskList`'s per-task `Text(tasks[t].title)` -- while the sibling title
/// and note fields on the SAME row were already capped (mission 147) and
/// the DOCUMENT path (`openDocText`) already caps its own task line via
/// `.prefix(120)`. `commentList`'s own comment ("Cap the painted count...
/// a read cap, like the note cap") capped the comment COUNT but not the
/// per-comment TEXT, reproducing the exact "a read cap is NOT a render
/// cap" gap CLAUDE.md names for the Files pane preview.
///
/// Confirmed against the live roadmap this bug was caught on
/// (commandem.toml, 2026-10-14): 851 missions, 1657 roadmap-history
/// comments, the longest 8293 characters (several others 3000-5500), and
/// task titles up to 1502 characters -- any of which can land inside the
/// ONE live row whenever that mission is selected, feeding directly into
/// the StackLayout/explicitAlignment recursion "THE RULE" describes.
///
/// These tests are pure (no view hosting, no timing) -- they assert the
/// cap functions `RoadmapView.commentRowDisplayText` /
/// `taskTitleRowDisplayText` bound what a `Text` lays out, the same way
/// `RoadmapOpenDocTests.testFatTitleIsCappedVisibly` pins the sibling
/// document-path cap. A timing-based reproduction would not be trustworthy
/// evidence on a machine already saturated by the incident under
/// investigation (CLAUDE.md "a timing-based measurement is not evidence"
/// under load), so this is a count-based proof the bound actually applies,
/// not a performance claim.
final class RoadmapRowTextCapTests: XCTestCase {

    // MARK: comments

    func testShortCommentPassesThroughUnchanged() {
        let short = "shipped the thing"
        let r = RoadmapView.commentRowDisplayText(short)
        XCTAssertEqual(r.shown, short)
        XCTAssertFalse(r.truncated)
    }

    /// RED before the fix: the old code path was `Text(c.text)` with no cap
    /// at all, so `shown` would equal the full 8293-character string this
    /// bug was caught with. GREEN after: bounded to the row budget.
    func testRealWorldLongestCommentIsCapped() {
        let longest = String(repeating: "a", count: 8293)
        let r = RoadmapView.commentRowDisplayText(longest)
        XCTAssertTrue(r.truncated, "the live comment this bug was caught with must report truncated")
        XCTAssertLessThanOrEqual(r.shown.count, RoadmapView.commentRowTextCap,
                                  "a read cap is not a render cap -- the slice bounds what Text lays out")
        XCTAssertGreaterThan(r.shown.count, 0, "truncation must not blank the row")
    }

    func testCommentExactlyAtCapIsNotMarkedTruncated() {
        let exact = String(repeating: "b", count: RoadmapView.commentRowTextCap)
        let r = RoadmapView.commentRowDisplayText(exact)
        XCTAssertFalse(r.truncated, "content at the cap, not over it, is not an ellipsis case")
        XCTAssertEqual(r.shown.count, RoadmapView.commentRowTextCap)
    }

    func testCommentOneOverCapIsTruncated() {
        let over = String(repeating: "c", count: RoadmapView.commentRowTextCap + 1)
        let r = RoadmapView.commentRowDisplayText(over)
        XCTAssertTrue(r.truncated)
        XCTAssertLessThanOrEqual(r.shown.count, RoadmapView.commentRowTextCap)
    }

    // MARK: task titles

    func testShortTaskTitlePassesThroughUnchanged() {
        let short = "write the test"
        let r = RoadmapView.taskTitleRowDisplayText(short)
        XCTAssertEqual(r.shown, short)
        XCTAssertFalse(r.truncated)
    }

    /// RED before the fix: the row path (`taskList`) had no cap at all,
    /// unlike `openDocText`'s own task line (`.prefix(120)`). The live
    /// roadmap carries a 1502-character task title.
    func testRealWorldLongestTaskTitleIsCapped() {
        let longest = String(repeating: "t", count: 1502)
        let r = RoadmapView.taskTitleRowDisplayText(longest)
        XCTAssertTrue(r.truncated)
        XCTAssertLessThanOrEqual(r.shown.count, RoadmapView.taskTitleRowCap,
                                  "matches the document path's own task-title cap (120)")
    }

    func testTaskTitleCapMatchesTheDocumentPathForParity() {
        // openDocText's task line uses .prefix(120); the row path should not
        // silently drift to a different budget for the same field.
        XCTAssertEqual(RoadmapView.taskTitleRowCap, 120)
    }
}
