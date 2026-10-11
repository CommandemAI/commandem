import XCTest
@testable import CommandemMenuBar

@MainActor
final class CodexSteeringTests: XCTestCase {
    private func chat(provider: String = "codex", capabilities: [String]? = ["steer"]) -> CommandemChat {
        let chat = CommandemChat()
        var hello: [String: Any] = ["event": "hello", "provider": provider]
        if let capabilities { hello["capabilities"] = capabilities }
        chat.handle(try! JSONSerialization.data(withJSONObject: hello))
        return chat
    }

    func testOnlyAdvertisedBusyPlainHumanCodexSendSteers() {
        let id = UUID()
        let chat = chat()
        func control(_ busy: Bool = true, _ auto: Bool = false, _ text: String = "correct direction",
                     _ images: [String] = [], _ wire: String? = nil, _ ref: String? = nil) -> [String: String]? {
            chat.codexSteeringControl(busy: busy, auto: auto, text: text, images: images,
                                     wire: wire, roadmapRef: ref, messageID: id)
        }
        XCTAssertEqual(control(), ["type": "steer", "id": id.uuidString])
        XCTAssertNil(control(false))
        XCTAssertNil(control(true, true))
        XCTAssertNil(control(true, false, "/compact"))
        XCTAssertNil(control(true, false, "  "))
        XCTAssertNil(control(true, false, "text", ["image"]))
        XCTAssertNil(control(true, false, "text", [], "rewritten"))
        XCTAssertNil(control(true, false, "text", [], nil, "fixture@m-id"))
    }

    func testOldUnsupportedAndOtherProviderCapabilitiesDoNotSteer() {
        for chat in [chat(capabilities: nil), chat(capabilities: ["interrupt"]),
                     chat(provider: "claude"), chat(provider: "gemini")] {
            XCTAssertNil(chat.codexSteeringControl(busy: true, auto: false, text: "fix",
                                                   images: [], wire: nil, roadmapRef: nil, messageID: UUID()))
        }
    }

    func testAcknowledgementTargetsExactBubbleAndDuplicateIsHarmless() throws {
        let chat = chat()
        let first = CommandemChat.ChatMessage(role: "user", text: "queued task", queued: true)
        let correction = CommandemChat.ChatMessage(role: "user", text: "correction", queued: true)
        chat.messages = [first, correction]
        let data = try JSONSerialization.data(withJSONObject: ["event": "accepted_mid_turn", "user_message_id": correction.id.uuidString, "turn_id": "active"])
        chat.handle(data); chat.handle(data)
        XCTAssertTrue(chat.messages[0].queued)
        XCTAssertFalse(chat.messages[0].steering)
        XCTAssertFalse(chat.messages[1].queued)
        XCTAssertTrue(chat.messages[1].steering)
    }

    func testUnknownAndMalformedAcknowledgementsDoNotMarkOldestBubble() throws {
        let chat = chat()
        chat.messages = [.init(role: "user", text: "queued", queued: true)]
        for id in [UUID().uuidString, "malformed"] {
            chat.handle(try JSONSerialization.data(withJSONObject: ["event": "accepted_mid_turn", "user_message_id": id]))
        }
        XCTAssertTrue(chat.messages[0].queued)
        XCTAssertFalse(chat.messages[0].steering)
    }

    func testUnknownDeliveryIsRetainedButNeverAutoDrained() throws {
        let chat = chat()
        let correction = CommandemChat.ChatMessage(role: "user", text: "keep this correction", queued: true)
        chat.messages = [correction]
        chat.busy = true
        chat.handle(try JSONSerialization.data(withJSONObject: ["event": "steer_failed", "user_message_id": correction.id.uuidString, "message": "Delivery unknown; check before resending."]))
        XCTAssertTrue(chat.busy, "a steering failure must not finish the active turn")
        XCTAssertEqual(chat.messages[0].text, correction.text)
        XCTAssertFalse(chat.messages[0].queued)
        XCTAssertFalse(chat.messages[0].steering)
        XCTAssertTrue(chat.heldSends.isEmpty, "ready/quota release must not retry ambiguous delivery")
        XCTAssertEqual(chat.messages.last?.role, "system")
        chat.handle(Data(#"{"event":"result"}"#.utf8))
        XCTAssertFalse(chat.busy)
        XCTAssertTrue(chat.heldSends.isEmpty)
    }
}
