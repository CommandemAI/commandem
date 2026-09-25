import XCTest
@testable import CommandemMenuBar

final class ChatQueuedBurstMergeTests: XCTestCase {
    private func queuedUser(_ text: String) -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: "user", text: text, queued: true)
    }

    func testDetectsARealMergeableBurst() {
        let assistant = CommandemChat.ChatMessage(role: "assistant", text: "answer")
        let active = CommandemChat.ChatMessage(role: "user", text: "active turn")
        let messages = [assistant, active, queuedUser("second"), queuedUser("third")]
        XCTAssertEqual(CommandemChat.mergeableQueuedBurst(in: messages)?.map(\.text),
                        ["second", "third"])
    }

    func testAssistantReplyBetweenQueuedTurnsBreaksTheBurst() {
        let messages = [queuedUser("earlier"),
                         CommandemChat.ChatMessage(role: "assistant", text: "reply landed"),
                         queuedUser("later")]
        XCTAssertNil(CommandemChat.mergeableQueuedBurst(in: messages))
    }

    func testFewerThanTwoQueuedTurnsIsNotMergeable() {
        XCTAssertNil(CommandemChat.mergeableQueuedBurst(in: [queuedUser("only one")]))
        XCTAssertNil(CommandemChat.mergeableQueuedBurst(in: []))
    }

    func testCombinedTextPreservesOrderAndIsDelimited() {
        let burst = [queuedUser("first ask"), queuedUser("second ask"), queuedUser("third ask")]
        XCTAssertEqual(CommandemChat.combinedBurstText(burst).components(separatedBy: "\n\n"),
                        ["1. first ask", "2. second ask", "3. third ask"])
    }
}
