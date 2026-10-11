import XCTest
@testable import Commandem

final class MobileChatSteeringTests: XCTestCase {
    func testCapabilityAndEligibility() {
        var s = MobileChatSteering(provider: "codex")
        s.consume(event("hello", capabilities: ["steer"]))
        XCTAssertFalse(s.available)
        s.consume(event("hello", capabilities: ["mobile_steer"]))
        XCTAssertTrue(s.available)
        for text in ["", "  ", "/compact", String(repeating: "x", count: 256 * 1024 + 1)] {
            XCTAssertFalse(MobileChatSteering.eligible(text))
        }
        XCTAssertTrue(MobileChatSteering.eligible("use the failing test first"))
    }

    func testExactCodexReceiptAndPostRace() {
        var s = MobileChatSteering(provider: "codex")
        s.begin("first"); s.begin("other")
        s.consume(event("accepted_mid_turn", id: "foreign"))
        XCTAssertEqual(s.states["first"], .submitting)
        s.consume(event("accepted_mid_turn", id: "first"))
        s.submitted("first")
        XCTAssertEqual(s.states["first"], .steering)
        XCTAssertEqual(s.states["other"], .submitting)
        s.consume(event("steer_queued", id: "other"))
        XCTAssertEqual(s.states["other"], .queued)
        s.consume(event("input_started", id: "other"))
        XCTAssertEqual(s.states["other"], .nextTurn)
    }

    func testClaudeAdmissionIsNotDelivery() {
        var s = MobileChatSteering(provider: "claude")
        s.begin("first")
        s.consume(event("accepted_mid_turn", id: "first"))
        XCTAssertEqual(s.states["first"], .submitting)
        s.consume(event("input_delivered", id: "first"))
        XCTAssertEqual(s.states["first"], .delivered)
        XCTAssertTrue(s.states["first"]!.label.contains("may run next"))
    }

    func testConfirmedReceiptOutranksLaterPostErrorNotice() {
        var s = MobileChatSteering(provider: "codex")
        s.begin("confirmed"); s.begin("unconfirmed")
        s.consume(event("accepted_mid_turn", id: "confirmed"))
        s.refused("confirmed", uncertain: true)
        s.refused("unconfirmed", uncertain: true)
        XCTAssertEqual(s.states["confirmed"], .steering)
        XCTAssertNil(s.states["confirmed"]?.refusalNotice)
        XCTAssertNotNil(s.states["unconfirmed"]?.refusalNotice)
    }

    func testDisconnectPreservesUnknownWithoutRetry() {
        var s = MobileChatSteering(provider: "codex")
        s.begin("unconfirmed"); s.begin("rejected")
        s.refused("rejected", uncertain: false)
        s.finish()
        XCTAssertEqual(s.states["unconfirmed"], .unknown)
        XCTAssertEqual(s.states["rejected"], .failed)
        s.consume(event("steer_failed", id: "unconfirmed"))
        XCTAssertEqual(s.states.count, 2)
    }

    func testWireIdentityDecode() throws {
        let data = Data(#"{"event":"accepted_mid_turn","user_message_id":"correction","turn_id":"active","capabilities":["mobile_steer"]}"#.utf8)
        let e = try JSONDecoder().decode(ChatEvent.self, from: data)
        XCTAssertEqual(e.userMessageID, "correction")
        XCTAssertEqual(e.turnID, "active")
        XCTAssertEqual(e.capabilities, ["mobile_steer"])
    }

    private func event(_ name: String, id: String? = nil, capabilities: [String]? = nil) -> ChatEvent {
        ChatEvent(event: name, text: nil, sessionId: nil, message: nil,
                  capabilities: capabilities, userMessageID: id)
    }
}
