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

// 2026-09-27 owner report: combining a held send that already opened with
// its own "1. / 2." list with a plain follow-up rendered "1. 1. ... 2. ...
// 2. ..." -- a doubled marker and a repeated 2.
final class ChatNumberedCombinationTests: XCTestCase {
    func testASendThatIsAlreadyAListContributesItsItems() {
        let combined = CommandemChat.numberedCombination([
            "1. queue across limits?\n\n2. check on experiments",
            "also the send button stays gray",
        ])
        XCTAssertEqual(combined,
                       "1. queue across limits?\n\n2. check on experiments\n\n3. also the send button stays gray")
    }

    func testPlainSendsStillNumberOnePerSend() {
        XCTAssertEqual(CommandemChat.numberedCombination(["first ask", "second ask"]),
                       "1. first ask\n\n2. second ask")
    }

    func testMultiLineItemBodiesAndNestedMarkersStayInsideTheirItem() {
        let combined = CommandemChat.numberedCombination([
            "1. top\n   1. nested\ncontinued",
            "2) second list",
        ])
        XCTAssertEqual(combined, "1. top\n   1. nested\ncontinued\n\n2. second list")
    }

    func testTextThatMerelyContainsANumberLaterIsOneItem() {
        XCTAssertEqual(CommandemChat.numberedCombination(["fix bug\n2. maybe", "next"]),
                       "1. fix bug\n2. maybe\n\n2. next")
    }
}

// 2026-09-27 owner report: after a limit reset the Send button stayed grey
// while typing, and a send with no live proxy fell through `guard let stdin`
// -- the draft was cleared and the message vanished.
@MainActor
final class ChatDisconnectedSendTests: XCTestCase {
    func testDisconnectedSendWithAKnownSessionIsKeptNotDropped() {
        let chat = CommandemChat()
        chat.setLastStartArgsForTesting(commandemPath: "/usr/bin/false")
        chat.setSessionIDForTesting("sess-held")  // the pane's live session, torn down by a hold
        XCTAssertFalse(chat.connected)
        XCTAssertTrue(chat.canSendWhileDisconnected, "Send must stay enabled: the send respawns the session")
        // tierRouted: the delivery step every send reaches after the (async)
        // tier-routing decision -- the exact point the message used to vanish.
        chat.send("continue after reset", tierRouted: true)
        XCTAssertEqual(chat.heldCount, 1, "the message waits for the respawned session instead of vanishing")
        XCTAssertEqual(chat.messages.filter(\.queued).map(\.text), ["continue after reset"])
        chat.stop()
    }

    func testWithNoSessionContextSendIsStillDisabled() {
        let chat = CommandemChat()
        XCTAssertFalse(chat.canSendWhileDisconnected)
    }
}

// 2026-09-27 owner: "why do I get this message so often? it seems way too
// excessive" -- the large-session warning and the re-seed ledger line are
// emitted by the proxy on every spawn, and the pane respawns on every model/
// effort/tier/account switch and relaunch. Each kind shows once per transcript.
@MainActor
final class SessionStartDisclosureDedupeTests: XCTestCase {
    private func feed(_ chat: CommandemChat, _ text: String) {
        let line = #"{"event":"message","ts":"2026-09-27T12:00:00Z","role":"system","text":"\#(text)"}"#
        chat.handle(line.data(using: .utf8)!)
    }
    private let large64 = "Resuming a large session (64 MB). claude can take a while to reload it, and every turn works against that full context. To speed things up, start a fresh session from the session menu."
    private let large65 = "Resuming a large session (65 MB). claude can take a while to reload it, and every turn works against that full context. To speed things up, start a fresh session from the session menu."
    private let ledger18 = "Restored 18 fact(s) from this session's re-seed ledger (resumed after an earlier compaction)."
    private let ledger19 = "Restored 19 fact(s) from this session's re-seed ledger (resumed after an earlier compaction)."

    func testEachDisclosureKindShowsOncePerTranscript() {
        let chat = CommandemChat()
        feed(chat, large64)
        feed(chat, ledger18)
        feed(chat, "Engine mismatch: something else")  // defeats the last-system-line dedupe
        feed(chat, large65)   // a respawn: the size drifted, the kind did not
        feed(chat, ledger19)
        let sys = chat.messages.filter { $0.role == "system" }.map(\.text)
        XCTAssertEqual(sys.filter { $0.hasPrefix("Resuming a large session") }.count, 1, "\(sys)")
        XCTAssertEqual(sys.filter { $0.hasPrefix("Restored ") }.count, 1, "\(sys)")
        XCTAssertEqual(sys.count, 3)
    }

    func testOtherSystemLinesStillRepeat() {
        let chat = CommandemChat()
        feed(chat, "Limit reset -- resuming the reply that was cut off.")
        feed(chat, "Engine mismatch: something else")
        feed(chat, "Limit reset -- resuming the reply that was cut off.")
        XCTAssertEqual(chat.messages.filter { $0.role == "system" }.count, 3, "a genuinely repeated event is not a disclosure")
    }

    func testDisclosureKeyIsByKind() {
        XCTAssertEqual(CommandemChat.sessionStartDisclosureKey(large64), CommandemChat.sessionStartDisclosureKey(large65))
        XCTAssertEqual(CommandemChat.sessionStartDisclosureKey(ledger18), "reseed-ledger")
        XCTAssertNil(CommandemChat.sessionStartDisclosureKey("Restored the window"))
        XCTAssertNil(CommandemChat.sessionStartDisclosureKey("Limit reset -- resuming."))
    }
}
