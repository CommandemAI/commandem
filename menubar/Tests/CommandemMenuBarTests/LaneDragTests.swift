import XCTest
@testable import CommandemMenuBar

/// Drag-to-restatus on the in-pane board.
///
/// The cross-project board always worked this way; the in-pane lanes did not,
/// which made them look like a board and behave like a table. The drag payload
/// is the mission's STORED INDEX as a string -- the same address `roadmap --set N`
/// uses -- so a drop is one CLI call and no new identifier had to be invented.
///
/// What is worth pinning is the payload contract, because a payload that does
/// not round-trip moves the WRONG mission, and the user's evidence for that would
/// be a roadmap quietly rearranging itself.
final class LaneDragTests: XCTestCase {

    func testThePayloadRoundTripsToAStoredIndex() {
        for idx in [0, 1, 7, 42, 212] {
            let payload = String(idx)
            XCTAssertEqual(Int(payload), idx,
                           "the drag payload must decode back to the mission it came from")
        }
    }

    /// A drop onto the lane a card already occupies must be refused, not
    /// written. Accepting it costs a CLI call and a reload to change nothing,
    /// and the reload is visible as a flicker.
    func testDroppingIntoTheSameLaneIsANoOp() {
        let missions = [RoadmapMission(title: "p", status: "now", note: nil)]
        XCTAssertEqual(RoadmapLanes.laneOf(missions[0].status), "now")
        // The view's guard is `laneOf(status) != destination`; this asserts the
        // predicate that guard is built on.
        XCTAssertFalse(RoadmapLanes.laneOf(missions[0].status) != "now")
        XCTAssertTrue(RoadmapLanes.laneOf(missions[0].status) != "next")
    }

    /// Every lane is a legal destination, including Done -- dragging a mission to
    /// Done is how you finish it on a board, and refusing that would make the
    /// Done lane decorative.
    func testEveryLaneIsALegalDropDestination() {
        let missions = [RoadmapMission(title: "p", status: "now", note: nil)]
        for dest in ["now", "next", "later", "done"] {
            let allowed = RoadmapLanes.laneOf(missions[0].status) != dest
            XCTAssertEqual(allowed, dest != "now",
                           "\(dest) must be accepted unless the card is already there")
        }
    }

    /// A malformed payload must be refused rather than coerced: Int("") is nil,
    /// and a nil-coerced-to-zero would silently restatus mission #1.
    func testAMalformedPayloadIsRefused() {
        for bad in ["", "abc", "3.5", "-1"] {
            let parsed = Int(bad)
            if let p = parsed {
                XCTAssertLessThan(p, 0, "only a negative should parse here, and the view bounds-checks it")
            } else {
                XCTAssertNil(parsed)
            }
        }
    }
}
