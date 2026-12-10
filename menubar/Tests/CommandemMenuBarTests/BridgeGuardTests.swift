import XCTest
@testable import CommandemMenuBar

/// Mission #1336 piece B: the Admiral's Guard roster card. Duty is decoded
/// from the additive member fields; empty reads active.
final class BridgeGuardTests: XCTestCase {
    private func squadron(standing: Bool = true, coordinator: String? = "coord-1", _ members: [(String, String, String?)]) throws -> SquadronJSON {
        let ms = members.map { id, role, duty in
            "{\"id\":\"\(id)\",\"role\":\"\(role)\",\"status\":\"running\",\"staleness\":\"fresh\",\"duty\":\(duty.map { "\"\($0)\"" } ?? "null"),\"left_at\":null,\"dismissed\":false}"
        }.joined(separator: ",")
        let c = coordinator.map { "\"\($0)\"" } ?? "null"
        let json = "{\"id\":\"sq-g\",\"title\":\"guard\",\"project\":\"Commandem\",\"open\":true,\"standing\":\(standing),\"coordinator\":\(c),\"members\":[\(ms)]}"
        return try JSONDecoder().decode(SquadronJSON.self, from: Data(json.utf8))
    }

    func testLabelIsOneConstant() {
        XCTAssertEqual(BridgeStaff.guardLabel, "Admiral's Guard")
    }

    func testDutyDecodesAndEmptyReadsActive() throws {
        let sq = try squadron([("a", "builder", "standby"), ("b", "builder", nil), ("c", "builder", "parked"), ("d", "builder", "later-value")])
        XCTAssertEqual(sq.members.map(\.dutyVocab), [.standby, .active, .parked, .active])
    }

    func testRosterOrdersCoordinatorBuildersReviewerAndSkipsSeats() throws {
        let sq = try squadron([("rev", "reviewer", nil), ("b2", "builder", "standby"), ("coord-1", "lead", nil),
                               ("b1", "share-builder", nil), ("staff-auditor", "auditor", nil)])
        let roster = BridgeStaff.board(sq).roster
        XCTAssertEqual(roster.map(\.id), ["coord-1", "b1", "b2", "rev"])
        XCTAssertEqual(roster.map(\.roleLabel), ["Coordinator", "Share builder", "Builder", "Reviewer"])
        XCTAssertEqual(roster.map(\.duty), [.active, .active, .standby, .active])
    }

    func testDutyLineCountsStandingBoardsOnly() throws {
        let standing = try squadron([("a", "builder", nil), ("b", "builder", "standby"), ("c", "reviewer", "parked"), ("d", "builder", nil)])
        let ordinary = try squadron(standing: false, [("x", "builder", "standby")])
        XCTAssertEqual(BridgeStaff.dutyLine([standing, ordinary]), "2 active, 1 standby, 1 parked")
        XCTAssertNil(BridgeStaff.dutyLine([ordinary]))
    }

    func testStripShowsTheGuardLineOnlyWhenGiven() {
        let with = AdmiralStrip.make(phase: .idle, stepCount: 0, stepFailure: nil, deliverOn: true, undelivered: nil,
                                     controlError: nil, guardDuty: "2 active, 1 standby, 0 parked")
        XCTAssertEqual(with.guardDuty, "Admiral's Guard: 2 active, 1 standby, 0 parked")
        let without = AdmiralStrip.make(phase: .idle, stepCount: 0, stepFailure: nil, deliverOn: true, undelivered: nil, controlError: nil)
        XCTAssertNil(without.guardDuty)
    }
}
