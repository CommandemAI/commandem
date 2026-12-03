import Foundation
import XCTest
@testable import CommandemMenuBar

/// A squadron keeps its creation-time `coordinator` and adds `current_coordinator`
/// (internal/squadron View) after a hand-off. The Bridge must follow the latter.
final class SquadronEffectiveCoordinatorTests: XCTestCase {
    private let now = BridgeFixtures.now

    private func member(_ id: String, address: String) -> String {
        """
        {"id":"\(id)","agent":"claude","model":"opus","role":"coordinator","task":"t","status":"running",
         "chat_address":"\(address)","staleness":"fresh","in_process":false,"left_at":null,"dismissed":false}
        """
    }

    private func squadron(coordinator: String, current: String?) throws -> SquadronJSON {
        let cur = current.map { ",\"current_coordinator\":\"\($0)\"" } ?? ""
        let json = """
        {"id":"sq-aaaa1111","title":"Handoff","project":"Commandem","coordinator":"\(coordinator)"\(cur),
         "created_at":"\(BridgeFixtures.ago(30))","open":true,
         "members":[\(member("A", address: "claude@a")),\(member("B", address: "claude@b"))],
         "summary":{"members":2,"live":2}}
        """
        return try JSONDecoder().decode(SquadronJSON.self, from: Data(json.utf8))
    }

    private func bridgeText(_ sq: SquadronJSON) -> String {
        let plan = BridgePlan.plan(input: BridgeFixtures.withSquadrons([sq]), scope: .all)
        return String(BridgeDoc.build(plan: plan, now: now, width: 700, expandedSquadrons: []).text.characters)
    }

    func testAfterHandoffBridgeShowsTheCurrentCoordinator() throws {
        let sq = try squadron(coordinator: "A", current: "B")
        // Site 1: which chat is the coordinator.
        let match = try XCTUnwrap(SquadronChatMatch.resolve(.init(address: "claude@b"), in: [sq]))
        XCTAssertEqual(match.role, .coordinator)
        let old = try XCTUnwrap(SquadronChatMatch.resolve(.init(address: "claude@a"), in: [sq]))
        XCTAssertNotEqual(old.role, .coordinator, "the creator handed off")
        // Site 2: the coordinator fact on the card.
        let text = bridgeText(sq)
        XCTAssertTrue(text.contains("coordinator: B"), text)
        XCTAssertFalse(text.contains("coordinator: A"), text)
    }

    func testWithoutHandoffBridgeShowsTheCreator() throws {
        let sq = try squadron(coordinator: "A", current: "A")
        XCTAssertEqual(SquadronChatMatch.resolve(.init(address: "claude@a"), in: [sq])?.role, .coordinator)
        XCTAssertTrue(bridgeText(sq).contains("coordinator: A"))
    }

    func testOlderRecordWithoutTheFieldFallsBackToCoordinator() throws {
        let sq = try squadron(coordinator: "A", current: nil)
        XCTAssertEqual(SquadronChatMatch.resolve(.init(address: "claude@a"), in: [sq])?.role, .coordinator)
        XCTAssertTrue(bridgeText(sq).contains("coordinator: A"))
    }
}
