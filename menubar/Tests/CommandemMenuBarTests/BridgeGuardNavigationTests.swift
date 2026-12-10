import XCTest
@testable import CommandemMenuBar

/// Admiral's Guard navigation: active-only cycling, click routing, missing-tab
/// notice, role icons and the details popover lines.
final class BridgeGuardNavigationTests: XCTestCase {
    private func squadron(_ members: [(String, String, String?, String?)]) throws -> SquadronJSON {
        let ms = members.map { id, role, duty, chat in
            "{\"id\":\"\(id)\",\"role\":\"\(role)\",\"agent\":\"claude\",\"status\":\"running\",\"staleness\":\"fresh\",\"duty\":\(duty.map { "\"\($0)\"" } ?? "null"),\"chat_address\":\(chat.map { "\"\($0)\"" } ?? "null"),\"left_at\":null,\"dismissed\":false}"
        }.joined(separator: ",")
        let json = "{\"id\":\"sq-g\",\"title\":\"guard\",\"project\":\"Commandem\",\"open\":true,\"standing\":true,\"coordinator\":\"coord\",\"members\":[\(ms)]}"
        return try JSONDecoder().decode(SquadronJSON.self, from: Data(json.utf8))
    }

    private func roster() throws -> [BridgeGuardMember] {
        try BridgeStaff.board(squadron([("rev", "reviewer", nil, nil), ("b2", "builder", "standby", nil),
                                        ("coord", "coordinator", nil, nil), ("b1", "builder", nil, nil),
                                        ("b3", "builder", "parked", nil)])).roster
    }

    func testCycleVisitsActiveMembersOnlyAndWraps() throws {
        let r = try roster()
        XCTAssertEqual(r.map(\.id), ["coord", "b1", "b2", "b3", "rev"])
        XCTAssertEqual(GuardNavigation.cycle(from: nil, direction: 1, roster: r), "coord")
        XCTAssertEqual(GuardNavigation.cycle(from: "coord", direction: 1, roster: r), "b1")
        XCTAssertEqual(GuardNavigation.cycle(from: "b1", direction: 1, roster: r), "rev", "standby b2 and parked b3 skipped")
        XCTAssertEqual(GuardNavigation.cycle(from: "rev", direction: 1, roster: r), "coord", "wraps")
        XCTAssertEqual(GuardNavigation.cycle(from: "coord", direction: -1, roster: r), "rev", "previous wraps")
        XCTAssertEqual(GuardNavigation.cycle(from: nil, direction: -1, roster: r), "rev")
        XCTAssertEqual(GuardNavigation.cycle(from: "b2", direction: 1, roster: r), "coord", "a focused member that went standby restarts")
    }

    func testCycleWithNoActiveMemberIsNil() throws {
        let r = try BridgeStaff.board(squadron([("a", "builder", "standby", nil), ("b", "builder", "parked", nil)])).roster
        XCTAssertNil(GuardNavigation.cycle(from: nil, direction: 1, roster: r))
    }

    func testClickRoutesToTheMembersTabKey() throws {
        let sq = try squadron([("b1", "builder", nil, "claude@aaaa"), ("b2", "builder", nil, "claude@bbbb")])
        var ctx = BridgeActionContext()
        ctx.register(sq)
        guard case .focusGuardMember(let project, let member) = BridgeActionMap.effect(
            verb: .focusGuardMember, id: GuardNavigation.target(squadron: "sq-g", member: "b2"), context: ctx) else {
            return XCTFail("expected focusGuardMember")
        }
        XCTAssertEqual(project, "Commandem")
        let tabs = ["claude@aaaa": "Commandem\u{01}tab:1", "claude@bbbb": "Commandem\u{01}tab:2"]
        XCTAssertEqual(GuardNavigation.tabKey(chatAddress: member.chat_address, sessionID: member.session_id) { tabs[$0] },
                       "Commandem\u{01}tab:2")
    }

    func testMissingTabShowsNoticeAndOpensNothing() throws {
        let sq = try squadron([("b1", "builder", nil, nil)])
        var ctx = BridgeActionContext()
        ctx.register(sq)
        XCTAssertEqual(BridgeActionMap.effect(verb: .focusGuardMember, id: "sq-g/b1", context: ctx),
                       .flash(GuardNavigation.noTabNotice))
        XCTAssertNil(GuardNavigation.tabKey(chatAddress: "claude@gone", sessionID: nil) { _ in nil })
        XCTAssertFalse(GuardNavigation.noTabNotice.contains("\u{2014}"))
    }

    func testRoleSymbolsAreOneMappingWithFallback() {
        XCTAssertEqual(GuardNavigation.roleSymbol(role: "x", isCoordinator: true), "point.3.connected.trianglepath.dotted")
        XCTAssertEqual(GuardNavigation.roleSymbol(role: "share-builder", isCoordinator: false), "hammer")
        XCTAssertEqual(GuardNavigation.roleSymbol(role: "reviewer", isCoordinator: false), "checkmark.seal")
        XCTAssertEqual(GuardNavigation.roleSymbol(role: "Lookout", isCoordinator: false), "binoculars")
        XCTAssertEqual(GuardNavigation.roleSymbol(role: "side", isCoordinator: false), "wrench.and.screwdriver")
        XCTAssertEqual(GuardNavigation.roleSymbol(role: "mystery", isCoordinator: false), "person.crop.circle")
    }

    func testDetailsSayNotReportedInsteadOfInventing() throws {
        let m = try XCTUnwrap(squadron([("b1", "builder", nil, nil)]).members.first)
        let lines = Dictionary(uniqueKeysWithValues: GuardNavigation.details(m, roleLabel: "Builder").map { ($0.label, $0.value) })
        XCTAssertEqual(lines["Account"], "not reported")
        XCTAssertEqual(lines["Usage"], "not reported")
        XCTAssertEqual(lines["Agent"], "claude")
        XCTAssertEqual(lines["Duty"], "Active")
    }

    func testChipAccessibilityLabelAndRegistration() throws {
        let r = try roster()
        XCTAssertEqual(GuardNavigation.accessibilityLabel(r[0]), "Coordinator, coord, claude, Active")
        XCTAssertTrue(KBCommandAction.all.contains { $0.command == "guard:next" })
        XCTAssertTrue(PaletteTable.rows.contains { $0.command == "guard:prev" })
    }
}
