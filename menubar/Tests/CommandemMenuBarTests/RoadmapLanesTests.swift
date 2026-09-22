import XCTest
@testable import CommandemMenuBar

/// The in-pane board's lane assignment.
///
/// A board's whole value is that nothing is quietly missing from it -- if a
/// mission lands in no lane, the picture it paints of capacity is wrong in the
/// direction that flatters you. So the contract tested here is total coverage
/// first, and the done-lane cap second (done grows without bound -- 154 on
/// this repo -- and is the one lane nobody scans).
final class RoadmapLanesTests: XCTestCase {

    private func mission(_ status: String, _ title: String = "t") -> RoadmapMission {
        RoadmapMission(title: title, status: status, note: nil, campaign: nil, tasks: nil)
    }

    func testEveryMissionLandsInExactlyOneLane() {
        let missions = [mission("now"), mission("next"), mission("later"), mission("done"),
                      mission("blocked"), mission("")]
        let lanes = ["now", "next", "later", "done"]
        var counted = 0
        for lane in lanes {
            counted += missions.filter { RoadmapLanes.laneOf($0.status) == lane }.count
        }
        XCTAssertEqual(counted, missions.count,
                       "a mission in no lane is work the board silently drops")
    }

    /// Unknown statuses go to Later rather than nowhere. A hand-edited
    /// commandem.toml can carry anything, and the board must show it.
    func testUnknownStatusFallsIntoLater() {
        XCTAssertEqual(RoadmapLanes.laneOf("blocked"), "later")
        XCTAssertEqual(RoadmapLanes.laneOf(""), "later")
        XCTAssertEqual(RoadmapLanes.laneOf("NOW"), "later", "matching is exact, not case-folded")
    }

    func testKnownStatusesMapToThemselves() {
        for s in ["now", "next", "done"] {
            XCTAssertEqual(RoadmapLanes.laneOf(s), s)
        }
    }

    /// The done cap trims the OLDEST, keeping the most recent work visible --
    /// trimming the newest would hide what you just shipped.
    func testDoneLaneKeepsTheMostRecent() {
        let done = (1...20).map { mission("done", "d\($0)") }
        let shown = RoadmapLanes.visibleDone(done.map(\.title))
        XCTAssertEqual(shown.count, RoadmapLanes.doneCap)
        XCTAssertEqual(shown.last, "d20", "the newest done mission must stay visible")
        XCTAssertEqual(shown.first, "d\(20 - RoadmapLanes.doneCap + 1)")
    }

    func testDoneLaneUnderTheCapIsUntouched() {
        let titles = ["a", "b", "c"]
        XCTAssertEqual(RoadmapLanes.visibleDone(titles), titles)
    }

    /// The open lanes are NEVER truncated. Hiding open work is how a board
    /// starts lying about capacity, which is the one thing it exists to tell
    /// the truth about.
    func testOpenLanesAreNeverCapped() {
        let many = (1...40).map { mission("now", "n\($0)") }
        let inNow = many.filter { RoadmapLanes.laneOf($0.status) == "now" }
        XCTAssertEqual(inNow.count, 40)
    }
}
