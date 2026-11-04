import XCTest
@testable import CommandemMenuBar

/// A1 (work-loop build plan): the fleet Plan board must read the Mission
/// `step` that `roadmap --board --json` already emits, sort by it, and show
/// it. Trigger: RoadmapBoardView.cardSortKey hardcoded `stepIndex: nil` under
/// a comment claiming the field did not exist, so the Step sort was inert.
/// The JSON below mirrors a real `roadmap --board --json` capture: a
/// shape/legacy, a land/ungated, a done/ungated, and a card with no `step`
/// key at all (a workbench-lane or id-less Mission; 44 of 1521 on the
/// 2026-11-04 registry).
final class PlanBoardStepTests: XCTestCase {
    private func card(_ id: String, _ stepJSON: String?) -> String {
        let step = stepJSON.map { #","step":\#($0)"# } ?? ""
        return #"{"project":"P","working_dir":"/tmp/p","id":"\#(id)","index":1,"title":"\#(id)","status":"now"\#(step)}"#
    }

    private func decode() throws -> [CommandemRoadmapBoard.Mission] {
        let body = [
            card("m-late", #"{"step":"done","step_index":4,"trust":"ungated","source":"x","why":"w"}"#),
            card("m-none", nil),
            card("m-shape", #"{"step":"shape","step_index":0,"trust":"legacy","source":"none","why":"w"}"#),
            card("m-land", #"{"step":"land","step_index":3,"trust":"ungated","source":"x","why":"w"}"#),
        ].joined(separator: ",")
        let data = #"{"missions":[\#(body)],"campaigns":[]}"#.data(using: .utf8)!
        return try XCTUnwrap(CommandemRoadmapBoard.decodeSnapshotForTest(data)).missions
    }

    func testStepSortOrdersByDerivedStepAndPutsUnknownLast() throws {
        let cards = try decode()
        let sorted = RoadmapSortMenu.sorted(cards, keys: RoadmapBoardView.cardSortKey, mode: .step)
        XCTAssertEqual(sorted.map(\.missionID), ["m-shape", "m-land", "m-late", "m-none"])
    }

    func testAbsentStepHasNoSortKeyAndNoTrackIsDrawn() throws {
        let none = try XCTUnwrap(decode().first { $0.missionID == "m-none" })
        XCTAssertNil(none.step)
        XCTAssertNil(RoadmapBoardView.cardSortKey(none).stepIndex)
        XCTAssertEqual(String(RoadmapView.missionProgressRun(none.step).characters), "")
    }

    func testStepSortKeyIsStepIndexNotZeroDefault() throws {
        let land = try XCTUnwrap(decode().first { $0.missionID == "m-land" })
        XCTAssertEqual(RoadmapBoardView.cardSortKey(land).stepIndex, 3)
    }

    func testLabelIsSharedTrackAndDashWhenAbsent() throws {
        let cards = try decode()
        let land = try XCTUnwrap(cards.first { $0.missionID == "m-land" })
        XCTAssertTrue(PlanBoardSteps.label(land.step).hasPrefix(RoadmapView.missionStepTrackString(3)))
        XCTAssertEqual(PlanBoardSteps.label(nil), "\u{2014}")
    }

    func testStepUnavailableWhenNoCardCarriesOne() throws {
        let cards = try decode()
        XCTAssertTrue(PlanBoardSteps.available(in: cards))
        XCTAssertFalse(PlanBoardSteps.available(in: cards.filter { $0.step == nil }))
        XCTAssertTrue(PlanBoardSteps.available(in: []))
    }
}
