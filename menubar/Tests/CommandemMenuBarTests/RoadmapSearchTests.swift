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
}
