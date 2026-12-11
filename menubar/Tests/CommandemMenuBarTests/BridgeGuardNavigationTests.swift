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
        guard case .focusGuardMember = BridgeActionMap.effect(verb: .focusGuardMember, id: "sq-g/b1", context: ctx) else {
            return XCTFail("a member with no chat opens its details, never a flash-only dead click")
        }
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

/// The Admiral panel's Guard row: shows only with a standing squadron, chips in
/// Bridge roster order (coordinator first), "+N" for what does not fit.
final class AdmiralGuardRowTests: XCTestCase {
    private func squadron(standing: Bool, open: Bool = true) throws -> SquadronJSON {
        let ms = [("rev", "reviewer"), ("b1", "builder"), ("coord", "coordinator")].map { id, role in
            "{\"id\":\"\(id)\",\"role\":\"\(role)\",\"agent\":\"claude\",\"status\":\"running\",\"staleness\":\"fresh\",\"chat_address\":\"claude@\(id)\",\"left_at\":null,\"dismissed\":false}"
        }.joined(separator: ",")
        let json = "{\"id\":\"sq-g\",\"title\":\"guard\",\"project\":\"Commandem\",\"open\":\(open),\"standing\":\(standing),\"coordinator\":\"coord\",\"members\":[\(ms)]}"
        return try JSONDecoder().decode(SquadronJSON.self, from: Data(json.utf8))
    }

    func testRowAppearsOnlyWithAStandingSquadron() throws {
        XCTAssertTrue(AdmiralGuardRowModel.isVisible([try squadron(standing: true)]))
        XCTAssertFalse(AdmiralGuardRowModel.isVisible([try squadron(standing: false)]), "an ordinary squadron is not the Guard")
        XCTAssertFalse(AdmiralGuardRowModel.isVisible([try squadron(standing: true, open: false)]))
        XCTAssertFalse(AdmiralGuardRowModel.isVisible([]))
        XCTAssertFalse(AdmiralGuardRowModel.isVisible(nil))
    }

    func testChipsAreInRosterOrderCoordinatorFirst() throws {
        let items = AdmiralGuardRowModel.items([try squadron(standing: true)])
        XCTAssertEqual(items.map(\.member.id), ["coord", "b1", "rev"])
        XCTAssertTrue(items[0].member.isCoordinator)
        XCTAssertEqual(items.map(\.boardID), ["sq-g", "sq-g", "sq-g"])
    }

    func testClickRouteKnowsTheStandingMembers() throws {
        let ctx = AdmiralGuardRowModel.context([try squadron(standing: true)])
        guard case .focusGuardMember(let project, let member) = BridgeActionMap.effect(
            verb: .focusGuardMember, id: GuardNavigation.target(squadron: "sq-g", member: "b1"), context: ctx) else {
            return XCTFail("expected focusGuardMember")
        }
        XCTAssertEqual(project, "Commandem")
        XCTAssertEqual(member.id, "b1")
    }

    func testOverflowLabel() {
        XCTAssertNil(AdmiralGuardRowModel.overflowLabel(total: 3, shown: 3))
        XCTAssertEqual(AdmiralGuardRowModel.overflowLabel(total: 5, shown: 2), "+3")
    }
}

/// Hide and show of the Admiral panel (owner report 2026-12-10: the hide button did nothing).
/// The state contract and the wiring from the header button to it.
@MainActor
final class AdmiralPanelHideTests: XCTestCase {
    private func panel(bound: Bool) -> AdmiralPanelState {
        let p = AdmiralPanelState(defaults: ScratchDefaults(suiteName: "admiral-hide-" + UUID().uuidString)!)
        if bound { p.bind(windowID: UUID().uuidString) }
        return p
    }

    func testHideHidesAndShowRestoresBoundAndUnbound() {
        for bound in [true, false] {
            let p = panel(bound: bound)
            p.open()
            XCTAssertTrue(p.isOpen)
            p.close()
            XCTAssertFalse(p.isOpen, "hide must hide (bound=\(bound))")
            p.open()
            XCTAssertTrue(p.isOpen, "show must restore (bound=\(bound))")
        }
    }

    func testHideRemembersClosedAcrossARebindWithAStoredFalse() {
        let defaults = ScratchDefaults(suiteName: "admiral-hide-" + UUID().uuidString)!
        let id = UUID().uuidString
        let a = AdmiralPanelState(defaults: defaults)
        a.bind(windowID: id); a.open(); a.close()
        let b = AdmiralPanelState(defaults: defaults)
        b.bind(windowID: id)
        XCTAssertFalse(b.isOpen, "a stored false (not nil) must read as closed")
    }

    func testHeaderHideButtonIsWiredToTheSurfaceCloseAndPanelClose() throws {
        let src = try String(contentsOfFile: #filePath.replacingOccurrences(
            of: "Tests/CommandemMenuBarTests/BridgeGuardNavigationTests.swift",
            with: "Sources/CommandemMenuBar/AdmiralPanel.swift"))
        XCTAssertTrue(src.contains("Button(action: close) { Image(systemName: side.hideSystemImage) }"))
        XCTAssertTrue(src.contains("close: { panel.close() }"), "the docked surface's close must hide the panel")
    }

    func testUnknownAgentDrawsNoBadgeNeverAQuestionMark() {
        XCTAssertNil(GuardNavigation.agentLetter(""))
        XCTAssertNil(GuardNavigation.agentLetter("   "))
        XCTAssertEqual(GuardNavigation.agentLetter("claude"), "C")
        XCTAssertEqual(GuardNavigation.agentLetter(" codex"), "X")
    }

    func testAgentFallsBackToChatAddressPrefix() {
        XCTAssertEqual(GuardNavigation.resolvedAgent(agent: nil, chatAddress: "claude@abc"), "claude")
        XCTAssertEqual(GuardNavigation.resolvedAgent(agent: "", chatAddress: "codex@x"), "codex")
        XCTAssertEqual(GuardNavigation.resolvedAgent(agent: "gemini", chatAddress: "claude@x"), "gemini")
        XCTAssertNil(GuardNavigation.resolvedAgent(agent: nil, chatAddress: nil))
        XCTAssertNil(GuardNavigation.resolvedAgent(agent: nil, chatAddress: "noat"))
    }

    func testChipClickReopensTheSessionWhenNoTabAndHoverSaysWhatClickDoes() throws {
        let src = try String(contentsOfFile: #filePath.replacingOccurrences(
            of: "Tests/CommandemMenuBarTests/BridgeGuardNavigationTests.swift",
            with: "Sources/CommandemMenuBar/BridgeActions.swift"), encoding: .utf8)
        XCTAssertFalse(src.contains("if !focusLiveChat(project: project, member: member) { model.flash(GuardNavigation.noTabNotice) }"))
        let nav = try String(contentsOfFile: #filePath.replacingOccurrences(
            of: "Tests/CommandemMenuBarTests/BridgeGuardNavigationTests.swift",
            with: "Sources/CommandemMenuBar/BridgeGuardNavigation.swift"), encoding: .utf8)
        XCTAssertFalse(nav.contains(".popover(isPresented: $showDetails"), "a hover popover swallows the first click")
        let m = BridgeGuardMember(id: "b1", roleLabel: "Builder", state: "running", tone: .neutral, duty: .active, lastResult: nil)
        XCTAssertTrue(GuardNavigation.clickHelp(m).hasSuffix("Click to open its chat tab, or its details when it has none."))
    }
}

/// Owner report 2026-12-11: clicking an idle, standby or stopped Guard member did nothing.
/// Recorded addresses go stale on relaunch, so the click must also match the session id,
/// and idle (not running) chats count; with no chat at all it opens the details sheet.
final class GuardClickDestinationTests: XCTestCase {
    private let lanes = [
        GuardChatLane(address: "claude@new-after-relaunch", sessionID: "sess-builder", namespace: "Commandem\u{01}tab:7"),
        GuardChatLane(address: "codex@idle-lane", sessionID: "sess-codex", namespace: "Commandem\u{01}tab:9"),
    ]

    func testStaleAddressFallsBackToTheSessionsTab() {
        XCTAssertEqual(GuardNavigation.destination(chatAddress: "claude@old-before-relaunch", sessionID: "sess-builder",
                                                   inProcess: false, lanes: lanes), .tab("Commandem\u{01}tab:7"))
    }

    func testAddressMatchWinsAndIdleLanesCount() {
        XCTAssertEqual(GuardNavigation.destination(chatAddress: "codex@idle-lane", sessionID: nil,
                                                   inProcess: false, lanes: lanes), .tab("Commandem\u{01}tab:9"))
    }

    func testNoChatOpensDetailsNeverNothing() {
        XCTAssertEqual(GuardNavigation.destination(chatAddress: "claude@gone", sessionID: "sess-gone",
                                                   inProcess: false, lanes: lanes), .details)
        XCTAssertEqual(GuardNavigation.destination(chatAddress: nil, sessionID: nil, inProcess: false, lanes: []), .details)
    }

    func testInProcessMemberOpensDetailsNotItsParent() {
        XCTAssertEqual(GuardNavigation.destination(chatAddress: nil, sessionID: "sess-builder",
                                                   inProcess: true, lanes: lanes), .details)
    }

    func testMemberWithoutAnyAddressStillRoutesToTheHost() throws {
        let json = "{\"id\":\"sq-g\",\"title\":\"g\",\"project\":\"Commandem\",\"open\":true,\"standing\":true,\"members\":[{\"id\":\"b1\",\"status\":\"stopped\",\"duty\":\"standby\"}]}"
        var ctx = BridgeActionContext()
        ctx.register(try JSONDecoder().decode(SquadronJSON.self, from: Data(json.utf8)))
        guard case .focusGuardMember(_, let m) = BridgeActionMap.effect(verb: .focusGuardMember, id: "sq-g/b1", context: ctx) else {
            return XCTFail("a member with no chat must still reach the host, which shows its details")
        }
        XCTAssertEqual(m.id, "b1")
    }
}
