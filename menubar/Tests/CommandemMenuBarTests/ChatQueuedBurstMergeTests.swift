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

    func testMergePreviewUsesTheComposerReturnContract() {
        XCTAssertFalse(ComposerField.Coordinator.shouldInsertNewline(for: []),
                       "plain Return must submit the editable merged draft")
        XCTAssertTrue(ComposerField.Coordinator.shouldInsertNewline(for: [.shift]),
                      "Shift-Return must keep editing the merged draft")
        XCTAssertTrue(ComposerField.Coordinator.shouldInsertNewline(for: [.option]),
                      "Option-Return must keep editing the merged draft")
    }

    @MainActor
    func testQuotaHeldBurstCanBeAtomicallyReplacedByOneEditableTurn() {
        let chat = CommandemChat()
        chat.enterQuotaHold(kind: .limit, raw: "session limit")
        chat.send("first ask")
        chat.send("second ask")

        let preview = try! XCTUnwrap(chat.heldBurstMerge)
        XCTAssertEqual(preview.combinedText, "1. first ask\n\n2. second ask")
        XCTAssertTrue(chat.consumeHeldBurst(preview))
        XCTAssertEqual(chat.heldCount, 0)
        XCTAssertTrue(chat.messages.filter(\.queued).isEmpty)

        chat.send(preview.combinedText)
        XCTAssertEqual(chat.heldCount, 1)
        XCTAssertEqual(chat.messages.filter(\.queued).map(\.text), [preview.combinedText])
    }

    @MainActor
    func testChangedHeldQueueRefusesAStalePreviewWithoutLosingMessages() {
        let chat = CommandemChat()
        chat.enterQuotaHold(kind: .limit, raw: "session limit")
        chat.send("first")
        chat.send("second")
        let preview = try! XCTUnwrap(chat.heldBurstMerge)

        chat.send("third")
        XCTAssertFalse(chat.consumeHeldBurst(preview))
        XCTAssertEqual(chat.heldCount, 3)
        XCTAssertEqual(chat.messages.filter(\.queued).map(\.text), ["first", "second", "third"])
    }

    @MainActor
    func testAttachmentsAndMetadataAreNotOfferedAsLossyTextMerge() {
        let withImage = CommandemChat()
        withImage.enterQuotaHold(kind: .limit, raw: "session limit")
        withImage.send("first")
        withImage.send("second", images: ["image-data"])
        XCTAssertNil(withImage.heldBurstMerge)

        let withReference = CommandemChat()
        withReference.enterQuotaHold(kind: .limit, raw: "session limit")
        withReference.send("first")
        withReference.send("second", roadmapRef: "Commandem@m-266611e7")
        XCTAssertNil(withReference.heldBurstMerge)
    }
}
