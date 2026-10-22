import XCTest
@testable import CommandemMenuBar

/// Contracts for the roadmap's settled-vs-live split (mission 146): done
/// missions render as ONE document line each, interactive missions keep rows,
/// and the stored 1-based number survives so CLI addressing still works.
final class RoadmapDoneDocTests: XCTestCase {

    private func mission(_ t: String, _ s: String) -> RoadmapMission {
        RoadmapMission(title: t, status: s, note: nil, campaign: nil, tasks: nil)
    }

    func testWorkflowSplitSeparatesDoneFromInteractive() {
        let missions = [mission("a", "done"), mission("b", "now"), mission("c", "later"),
                      mission("d", "done"), mission("e", "next")]
        let split = RoadmapView.workflowSplit(missions)
        XCTAssertEqual(split.done, [0, 3], "done keeps stored order")
        XCTAssertEqual(split.interactive, [1, 4, 2],
                       "interactive sorts now -> next -> later, stored indices preserved")
    }

    func testDoneDocNumbersUseStoredIndices() {
        let missions = [mission("first", "done"), mission("active", "now"), mission("third", "done")]
        let doc = RoadmapView.doneDocText(missions, order: [0, 2])
        let s = String(doc.text.characters)
        XCTAssertTrue(s.contains("#1  first"))
        XCTAssertTrue(s.contains("#3  third"),
                      "the stored number survives (roadmap --set N addressing)")
        XCTAssertFalse(s.contains("active"))
        XCTAssertEqual(s.filter { $0 == "\n" }.count, 1, "one line per done mission")
        XCTAssertEqual(doc.hidden, 0)
    }

    // A finished mission's retrospective comments are discoverable in the done
    // list without expanding it (owner: "handle comments and done items"): the
    // done document carries a 💬<count> badge; a mission with none shows nothing.
    func testDoneDocShowsCommentCountBadge() {
        let withC = RoadmapMission(title: "shipped", status: "done", note: nil, campaign: nil,
                                 tasks: nil, comments: [RoadmapComment(text: "a", at: nil),
                                                        RoadmapComment(text: "b", at: nil)])
        let missions = [withC, mission("quiet", "done")]
        let s = String(RoadmapView.doneDocText(missions, order: [0, 1]).text.characters)
        XCTAssertTrue(s.contains("\u{1F4AC} 2"), "a done mission with 2 comments shows the count badge")
        let quietLine = s.split(separator: "\n").first { $0.contains("quiet") }.map(String.init) ?? ""
        XCTAssertFalse(quietLine.contains("\u{1F4AC}"), "no badge when a mission has no comments")
    }

    // The done section shows the 10 most-recent NEWEST-FIRST by default: the
    // view passes a REVERSED order + a cap of 10 (owner: "descending order by
    // default and only show like the 10 more recent"). This pins the contract
    // doneDocText honors both.
    func testDoneDocRendersReversedOrderCappedToRecent() {
        let missions = (0..<15).map { mission("P\($0)", "done") }
        let order = Array((0..<15).reversed())     // newest (stored 14) first
        let doc = RoadmapView.doneDocText(missions, order: order, cap: 10)
        let lines = String(doc.text.characters).split(separator: "\n").map(String.init)
        XCTAssertEqual(lines.count, 10, "capped to the 10 most recent")
        XCTAssertTrue(lines[0].contains("#15"), "newest first (stored index 14 -> #15)")
        XCTAssertTrue(lines[1].contains("#14"))
        XCTAssertEqual(doc.hidden, 5, "the 5 older ones are hidden until 'Show all'")
    }

    func testDoneDocCapsTitlesAndCount() {
        let fat = String(repeating: "t", count: 3000)
        let missions = (0..<400).map { _ in mission(fat, "done") }
        let doc = RoadmapView.doneDocText(missions, order: Array(missions.indices))
        XCTAssertEqual(doc.hidden, 400 - RoadmapView.doneDocCap)
        let firstLine = String(doc.text.characters).split(separator: "\n")[0]
        XCTAssertLessThan(firstLine.count, 300,
                          "a fat title typesets at most the 280-char slice per line")
        XCTAssertTrue(firstLine.contains("\u{2026}"), "truncation visible, never silent")
    }

    // Mission m-fed79cd3 coordinator review (2026-10-21): before the trust
    // glyph existed, doneDocText always drew its OWN "done" status
    // checkmark colored StatusPalette.good -- this test originally pinned
    // that. Once the trust glyph landed, a done row showed BOTH that
    // status checkmark AND the trust glyph's own filled check for
    // `verified` -- two check-shaped marks on one row, exactly the
    // confusion the coordinator sent the work back over. The status
    // checkmark is gone now (the "Done (N)" section header already states
    // status); the trust glyph is the row's only check-shaped mark, and
    // for a `verified` Mission it carries the SAME StatusPalette.good
    // color this test originally pinned -- so the intent survives through
    // the trust axis instead of the status axis.
    func testDoneDocGlyphCarriesStatusColor() {
        let verified = RoadmapMission(title: "x", status: "done", note: nil, campaign: nil,
            step: MissionStepJSON(step: "land", step_index: 3, trust: "verified", source: "gate"))
        let doc = RoadmapView.doneDocText([verified], order: [0])
        XCTAssertTrue(doc.text.runs.contains { $0.foregroundColor == StatusPalette.good },
                      "the trust glyph's filled check carries the done/verified color as an attribute run")
        XCTAssertEqual(String(doc.text.characters).filter { $0 == "\u{2713}" }.count, 1,
                      "exactly one checkmark -- the status checkmark no longer renders separately")
    }

    // Companion case, recorded so a future reader does not mistake this
    // for an accidental regression: a done Mission with NO step data (an
    // older CLI, or one missionstep.Derive could not compute) now renders
    // NO checkmark at all -- the done-status glyph this suite used to draw
    // unconditionally is gone, and there is no trust glyph to show in its
    // place without evidence. The "Done (N)" section header still states
    // status either way.
    func testDoneDocHasNoCheckmarkWhenNoStepDataExists() {
        let doc = RoadmapView.doneDocText([mission("x", "done")], order: [0])
        XCTAssertFalse(String(doc.text.characters).contains("\u{2713}"),
                      "no trust step means no check-shaped mark to show")
    }

    func testDeepLinkedCompletedMissionGetsOneBoundedFocusRow() {
        var missions = (1...585).map { mission("Mission \($0)", "done") }
        missions[584] = mission("current work", "now")

        let target = RoadmapView.focusedDoneIndex(missions, selected: 583)
        XCTAssertEqual(target, 583, "commandem-roadmap://mission/584 is a 1-based reference")

        let newestFirst = Array(missions.indices.filter { missions[$0].status == "done" }.reversed())
        let document = RoadmapView.doneDocumentOrder(newestFirst, focused: target)
        XCTAssertFalse(document.contains(583),
                       "the one live focus row must not be duplicated in the compact document")
        XCTAssertEqual(document.count, newestFirst.count - 1,
                       "focusing one completed Mission must not expand or drop the archive")
    }

    func testOpenOrInvalidSelectionDoesNotCreateACompletedFocusRow() {
        let missions = [mission("done", "done"), mission("active", "now")]
        XCTAssertNil(RoadmapView.focusedDoneIndex(missions, selected: 1))
        XCTAssertNil(RoadmapView.focusedDoneIndex(missions, selected: 99))
        XCTAssertNil(RoadmapView.focusedDoneIndex(missions, selected: nil))
    }
}

/// Contracts for the open-mission visibility fix (mission 170). The cap was a
/// silent data-loss bug in the DEFAULT view: missionRowCap bounded both paths,
/// but "show all" rendered only under the editDone toggle, so a roadmap with
/// more than 30 open missions hid the remainder with no affordance to reach it
/// (20 of this repo's own 50 open missions were unreachable). The cap stays --
/// revealing 50 heavy rows is the load class under investigation -- so the
/// reveal is opt-in per view and these pin BOTH halves of that contract.
final class RoadmapInteractiveSliceTests: XCTestCase {

    func testUnderCapShowsEverythingAndHidesNothing() {
        let idx = Array(0..<5)
        let s = RoadmapView.interactiveSlice(idx, showAll: false, cap: 30)
        XCTAssertEqual(s.shown, idx)
        XCTAssertEqual(s.hidden, 0, "no banner when everything fits")
    }

    func testOverCapBoundsPaintAndReportsTheRemainder() {
        let idx = Array(0..<50)          // the owner's real open-mission count
        let s = RoadmapView.interactiveSlice(idx, showAll: false, cap: 30)
        XCTAssertEqual(s.shown.count, 30, "the cap is still the default paint bound")
        XCTAssertEqual(s.hidden, 20, "and the remainder is REACHABLE, not silently dropped")
        XCTAssertEqual(s.shown, Array(0..<30), "kept in workflow order, stored indices intact")
    }

    func testShowAllRevealsEveryOpenMission() {
        let idx = Array(0..<50)
        let s = RoadmapView.interactiveSlice(idx, showAll: true, cap: 30)
        XCTAssertEqual(s.shown, idx, "opt-in reveal paints all of them")
        XCTAssertEqual(s.hidden, 0)
    }

    func testExactlyAtCapNeedsNoBanner() {
        let idx = Array(0..<30)
        let s = RoadmapView.interactiveSlice(idx, showAll: false, cap: 30)
        XCTAssertEqual(s.hidden, 0, "off-by-one guard: 30 of 30 is not 'more'")
    }

    /// The real shape, end to end: 180 missions / 130 done / 50 open. The done
    /// tail must stay on the cheap document path while the open rows are the
    /// only thing the cap governs.
    func testOwnerShapeSplitsAndCapsAsExpected() {
        var missions: [RoadmapMission] = []
        for i in 0..<180 {
            missions.append(RoadmapMission(title: "p\(i)",
                                       status: i < 130 ? "done" : "now",
                                       note: nil, campaign: nil, tasks: nil))
        }
        let split = RoadmapView.workflowSplit(missions)
        XCTAssertEqual(split.done.count, 130)
        XCTAssertEqual(split.interactive.count, 50)
        let s = RoadmapView.interactiveSlice(split.interactive, showAll: false)
        XCTAssertEqual(s.shown.count, RoadmapView.missionRowCap)
        XCTAssertEqual(s.hidden, 50 - RoadmapView.missionRowCap)
    }
}
