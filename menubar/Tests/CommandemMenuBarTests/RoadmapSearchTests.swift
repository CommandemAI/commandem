import XCTest
@testable import CommandemMenuBar

/// Roadmap mission search (owner request, 2026-10-10: "make sure the roadmap
/// is searchable too"). The filter works on INDICES so every renderer keeps
/// indexing the full missions array; these pin the match fields and that
/// invariant.
final class RoadmapSearchTests: XCTestCase {
    private func mission(_ title: String, note: String? = nil, campaign: String? = nil,
                         tasks: [String] = []) -> RoadmapMission {
        RoadmapMission(title: title, status: "now", note: note, campaign: campaign,
                       tasks: tasks.isEmpty ? nil : tasks.map { RoadmapTask(title: $0) },
                       due: nil, comments: nil)
    }

    func testMatchesTitleNoteCampaignAndTaskCaseInsensitively() {
        XCTAssertTrue(RoadmapView.missionMatches(mission("Ship WebDAV delivery"), query: "webdav"))
        XCTAssertTrue(RoadmapView.missionMatches(mission("x", note: "Fixes the Diff wedge"), query: "diff WEDGE"))
        XCTAssertTrue(RoadmapView.missionMatches(mission("x", campaign: "Notes & Comments"), query: "notes"))
        XCTAssertTrue(RoadmapView.missionMatches(mission("x", tasks: ["Certify Nextcloud"]), query: "nextcloud"))
        XCTAssertFalse(RoadmapView.missionMatches(mission("Ship WebDAV delivery"), query: "gestures"))
    }

    func testAnEmptyQueryMatchesEverything() {
        XCTAssertTrue(RoadmapView.missionMatches(mission("anything"), query: "   "))
    }

    func testFilteringKeepsOriginalIndicesSoRenderersStillIndexTheFullArray() {
        let missions = [mission("alpha matrix"), mission("beta"), mission("gamma matrix"), mission("delta")]
        let split = (interactive: [0, 1], done: [2, 3])
        let out = RoadmapView.searchFiltered(split, missions: missions, query: "matrix")
        XCTAssertEqual(out.interactive, [0], "index into missions, not into a filtered copy")
        XCTAssertEqual(out.done, [2])
    }

    func testAnEmptyQueryReturnsTheSplitUntouched() {
        let missions = [mission("a"), mission("b")]
        let out = RoadmapView.searchFiltered((interactive: [1], done: [0]), missions: missions, query: "")
        XCTAssertEqual(out.interactive, [1])
        XCTAssertEqual(out.done, [0])
    }

    func testCommentTextMatchesButTimestampDoesNot() {
        var m = mission("ordinary title")
        m.comments = [RoadmapComment(text: "Preserve the RETROSPECTIVE evidence", at: "timestamp-only")]
        XCTAssertTrue(RoadmapView.missionMatches(m, query: "retrospective"))
        XCTAssertFalse(RoadmapView.missionMatches(m, query: "timestamp-only"))
    }

    func testOnlyLinkedCampaignRationaleMatches() {
        let campaigns = [
            RoadmapCampaign(title: "Linked", why: "Native RELIABILITY", status: "now", due: nil,
                            missions_done: nil, missions_total: nil),
            RoadmapCampaign(title: "Unrelated", why: "Foreign rationale", status: "now", due: nil,
                            missions_done: nil, missions_total: nil)
        ]
        let m = mission("ordinary title", campaign: "Linked")
        XCTAssertTrue(RoadmapView.missionMatches(m, query: "reliability", campaigns: campaigns))
        XCTAssertFalse(RoadmapView.missionMatches(m, query: "foreign", campaigns: campaigns))
        XCTAssertFalse(RoadmapView.missionMatches(mission("unlinked"), query: "reliability", campaigns: campaigns))
        XCTAssertTrue(RoadmapView.missionMatches(m, query: "linked", campaigns: campaigns))
        let out = RoadmapView.searchFiltered((interactive: [0], done: []), missions: [m],
                                              query: "reliability", campaigns: campaigns)
        XCTAssertEqual(out.interactive, [0])
    }

    func testSearchHitsBeyondOpenBrowseCapRemainVisible() {
        let missions = (0..<40).map { mission("matching open \($0)") }
        let split = RoadmapView.searchFiltered(RoadmapView.workflowSplit(missions),
                                               missions: missions, query: "matching")
        let page = RoadmapView.searchResultPage(split, query: "matching", page: 0)
        let shown = RoadmapView.searchInteractiveSlice(page.interactive, query: "matching", showAll: false)
        XCTAssertTrue(shown.shown.contains(39))
        XCTAssertEqual(shown.hidden, 0)
        let cleared = RoadmapView.searchInteractiveSlice(split.interactive, query: " \n", showAll: false)
        XCTAssertFalse(cleared.shown.contains(39))
        XCTAssertEqual(cleared.hidden, 10)
    }

    func testOlderDoneSearchHitsRemainInRenderedDocument() {
        var missions = (0..<15).map { mission("matching done \($0)") }
        for i in missions.indices { missions[i].status = "done" }
        let split = RoadmapView.searchFiltered(RoadmapView.workflowSplit(missions),
                                               missions: missions, query: "matching")
        let page = RoadmapView.searchResultPage(split, query: "matching", page: 0)
        let cap = RoadmapView.doneDisplayCap(query: "matching", expanded: false)
        let doc = RoadmapView.doneDocText(missions, order: Array(page.done.reversed()), cap: cap)
        XCTAssertTrue(String(doc.text.characters).contains("#1  matching done 0"))
        XCTAssertEqual(doc.hidden, 0)
        let cleared = RoadmapView.doneDocText(missions, order: Array(split.done.reversed()),
            cap: RoadmapView.doneDisplayCap(query: "", expanded: false))
        XCTAssertFalse(String(cleared.text.characters).contains("#1  matching done 0"))
        XCTAssertEqual(cleared.hidden, 5)
    }

    func testEveryMatchIsReachableAcrossBoundedPagesExactlyOnce() {
        let split = (interactive: Array(0..<330), done: Array(330..<650))
        var all: [Int] = []
        for n in 0..<3 {
            let page = RoadmapView.searchResultPage(split, query: "needle", page: n)
            XCTAssertEqual(page.page, n)
            XCTAssertEqual(page.pages, 3)
            XCTAssertEqual(page.total, 650)
            XCTAssertLessThanOrEqual(page.interactive.count + page.done.count, RoadmapView.doneDocCap)
            all += page.interactive + Array(page.done.reversed())
        }
        XCTAssertEqual(all, split.interactive + Array(split.done.reversed()))
        XCTAssertEqual(Set(all).count, 650)
        XCTAssertEqual(RoadmapView.searchResultPage(split, query: "needle", page: -1).page, 0)
        XCTAssertEqual(RoadmapView.searchResultPage(split, query: "needle", page: 99).page, 2)
    }

    func testEmptySearchKeepsSplitAndOrdinaryBrowseLimits() {
        let split = (interactive: [3, 8], done: [1, 9])
        let page = RoadmapView.searchResultPage(split, query: " \n", page: 99)
        XCTAssertFalse(page.searching)
        XCTAssertEqual(page.interactive, split.interactive)
        XCTAssertEqual(page.done, split.done)
        XCTAssertEqual(page.page, 0)
        XCTAssertEqual(page.pages, 1)
        XCTAssertEqual(RoadmapView.doneDisplayCap(query: "", expanded: false), 10)
        XCTAssertEqual(RoadmapView.doneDisplayCap(query: "", expanded: true), RoadmapView.doneDocCap)
        let empty = RoadmapView.searchResultPage((interactive: [], done: []), query: "missing", page: 3)
        XCTAssertEqual(empty.total, 0)
        XCTAssertEqual(empty.page, 0)
    }
}

/// Memo-key discrimination for the filtered documents (codex@89402be6's
/// read-only review, 2026-10-10): a search changes WHICH missions a cached
/// document shows without changing generation, selection or cap.
final class RoadmapSearchMemoKeyTests: XCTestCase {
    func testEditorKeyDiffersForEqualSizeResultSets() {
        let a = RoadmapView.editorKey(generation: 7, selected: nil, slot: .head, count: 2,
                                      identity: [1, 4].hashValue)
        let b = RoadmapView.editorKey(generation: 7, selected: nil, slot: .head, count: 2,
                                      identity: [2, 9].hashValue)
        XCTAssertNotEqual(a, b, "two different 2-mission results must not share a cached document")
    }

    func testDoneKeyDiffersWhenOnlyTheOrderChanges() {
        let a = RoadmapView.doneDocKey(generation: 7, cap: 10, focusedDone: nil, order: [5, 3, 1])
        let b = RoadmapView.doneDocKey(generation: 7, cap: 10, focusedDone: nil, order: [5, 1])
        let c = RoadmapView.doneDocKey(generation: 7, cap: 10, focusedDone: nil, order: [5, 3, 1])
        XCTAssertNotEqual(a, b)
        XCTAssertEqual(a, c, "an unchanged order still hits the memo")
    }
}
