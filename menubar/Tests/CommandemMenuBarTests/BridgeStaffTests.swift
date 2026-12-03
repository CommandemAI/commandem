import XCTest
import SwiftUI
@testable import CommandemMenuBar

/// Mission m-004f079c: the Admiral's staff on the Bridge, read from the
/// squadron data the Bridge already loads (the standing flag marks the board).
final class BridgeStaffTests: XCTestCase {
    private func member(_ id: String, role: String, status: String = "running", task: String = "Watch",
                        why: String? = nil, blocked: String? = nil, commit: String? = nil, left: Bool = false,
                        staleness: String = "fresh") -> String {
        func q(_ s: String?) -> String { s.map { "\"\($0)\"" } ?? "null" }
        let c = commit.map { "{\"sha\":\"abc1234\",\"subject\":\"\($0)\"}" } ?? "null"
        return """
        {"id":"\(id)","role":"\(role)","agent":"claude","task":"\(task)","status":"\(status)","staleness":"\(staleness)",
         "why":\(q(why)),"blocked_reason":\(q(blocked)),"last_commit":\(c),"left_at":\(left ? "\"2026-12-03T10:00:00Z\"" : "null"),"dismissed":false}
        """
    }

    private func board(id: String = "sq-staff", standing: Bool = true, open: Bool = true, project: String = "Commandem",
                       members: [String]) throws -> SquadronJSON {
        let json = """
        {"id":"\(id)","title":"the Admiral's staff","project":"\(project)","open":\(open),"standing":\(standing),
         "created_at":"2026-12-03T09:00:00Z","members":[\(members.joined(separator: ","))]}
        """
        return try JSONDecoder().decode(SquadronJSON.self, from: Data(json.utf8))
    }

    private func fullBoard() throws -> SquadronJSON {
        try board(members: [
            member("admiral", role: "coordinator", task: "Coordinate"),
            member("staff-auditor", role: "auditor", status: "done", commit: "Audit: two findings, one fixed"),
            member("staff-diag", role: "diagnostician", status: "blocked", blocked: "needs the crash log"),
            member("staff-fleet", role: "fleet-watch", status: "running", why: "all projects quiet"),
            member("staff-release", role: "release-watch", status: "waiting_owner"),
            member("staff-research", role: "researcher", status: "running", staleness: "stale"),
        ])
    }

    func testFiveRolesRenderWithStateAndLastResult() throws {
        let boards = BridgeStaff.boards([try fullBoard()])
        XCTAssertEqual(boards.count, 1)
        let seats = boards[0].seats
        XCTAssertEqual(seats.map(\.role), BridgeStaff.roles)
        XCTAssertEqual(seats.map { BridgeStaff.label($0.role) },
                       ["Auditor", "Diagnostician", "Fleet watch", "Release watch", "Researcher"])
        XCTAssertEqual(seats[0].state, "done")
        XCTAssertEqual(seats[0].lastResult, "Audit: two findings, one fixed")
        XCTAssertEqual(seats[1].state, "blocked")
        XCTAssertEqual(seats[1].lastResult, "Blocked: needs the crash log")
        XCTAssertEqual(seats[2].state, "running")
        XCTAssertEqual(seats[2].lastResult, "all projects quiet")
        XCTAssertEqual(seats[3].state, "waiting on you")
        XCTAssertNil(seats[3].lastResult)
        XCTAssertEqual(seats[4].state, "STALE", "staleness overrides the reported status")
        XCTAssertFalse(seats.contains(where: \.isEmpty))
    }

    func testRoleWithNoSeatIsEmptyAndDepartedMembersDoNotHoldSeats() throws {
        let sq = try board(members: [
            member("staff-auditor", role: "auditor"),
            member("staff-research", role: "researcher", left: true),
            member("stray", role: "builder"),
        ])
        let seats = BridgeStaff.board(sq).seats
        XCTAssertEqual(seats.map(\.isEmpty), [false, true, true, true, true])
        XCTAssertNil(seats[4].state)
        XCTAssertEqual(BridgeStaff.emptySeatText, "No seat")
    }

    func testNonStandingOrClosedSquadronIsNeverStaff() throws {
        let ordinary = try board(id: "sq-1", standing: false, members: [member("a", role: "auditor")])
        let closed = try board(id: "sq-2", open: false, members: [member("a", role: "auditor")])
        XCTAssertTrue(BridgeStaff.boards([ordinary, closed]).isEmpty)
        XCTAssertTrue(BridgeStaff.boards(nil).isEmpty)
        XCTAssertTrue(BridgeStaff.boards([]).isEmpty)
    }

    func testStandingFlagDecodesAndOldDataWithoutItStillDecodes() throws {
        XCTAssertEqual(try fullBoard().standing, true)
        let old = try JSONDecoder().decode(SquadronJSON.self, from: Data(#"{"id":"x","title":"t","project":"p"}"#.utf8))
        XCTAssertNil(old.standing)
    }

    func testDashboardShowsStaffOnceAndNotAsAnOrdinarySquadron() throws {
        var input = BridgeFixtures.idle
        input.squadrons = [try fullBoard()]
        let derived = BridgeDashboard.derive(input: input, scope: .all, debriefFailedOnly: false, now: BridgeFixtures.now)
        let staff = derived.items.compactMap { item -> BridgeStaffBoard? in if case .staff(let b) = item { return b }; return nil }
        XCTAssertEqual(staff.map(\.id), ["sq-staff"])
        XCTAssertFalse(derived.items.contains { if case .squadron = $0 { return true }; return false },
                       "the staff board is not also an ordinary squadron card")
        // Scoped to another project: nothing.
        let other = BridgeDashboard.derive(input: input, scope: .project("Pathem"), debriefFailedOnly: false, now: BridgeFixtures.now)
        XCTAssertFalse(other.items.contains { if case .staff = $0 { return true }; return false })
    }

    func testMissingBoardShowsNothing() throws {
        var input = BridgeFixtures.idle
        input.squadrons = [try board(id: "sq-1", standing: false, members: [member("a", role: "auditor")])]
        let derived = BridgeDashboard.derive(input: input, scope: .all, debriefFailedOnly: false, now: BridgeFixtures.now)
        XCTAssertFalse(derived.items.contains { if case .staff = $0 { return true }; return false })
        input.squadrons = nil
        let none = BridgeDashboard.derive(input: input, scope: .all, debriefFailedOnly: false, now: BridgeFixtures.now)
        XCTAssertFalse(none.items.contains { if case .staff = $0 { return true }; return false })
    }

    private func rgb(_ color: Color) -> [CGFloat] {
        let c = NSColor(color).usingColorSpace(.sRGB) ?? .black
        return [c.redComponent, c.greenComponent, c.blueComponent]
    }

    @MainActor func testBlockedAndStaleRowsHaveDistinctNonDefaultColors() throws {
        let seats = BridgeStaff.board(try fullBoard()).seats
        let blocked = seats[1], stale = seats[4]
        XCTAssertEqual(blocked.state, "blocked"); XCTAssertEqual(stale.state, "STALE")
        XCTAssertNotEqual(blocked.tone, stale.tone)
        XCTAssertNotEqual(blocked.tone, .neutral); XCTAssertNotEqual(stale.tone, .neutral)
        for dark in [true, false] {
            let appearance = OverviewAppearance.cached(palette: .current(dark: dark, accentName: "system"),
                                                       level: ChatColourLevel.parse(""))
            let neutral = rgb(appearance.dash(.neutral))
            let b = rgb(appearance.dash(blocked.tone)), s = rgb(appearance.dash(stale.tone))
            XCTAssertNotEqual(b, s, "blocked and stale resolve to different theme colors (dark=\(dark))")
            XCTAssertNotEqual(b, neutral); XCTAssertNotEqual(s, neutral)
        }
    }
}
