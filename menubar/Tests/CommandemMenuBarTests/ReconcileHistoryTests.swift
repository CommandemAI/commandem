import XCTest
@testable import CommandemMenuBar

// Resume reconciliation. The bug these pin was TOTAL and SELF-PERPETUATING:
// an empty replay wiped a good preloaded transcript AND cached the empty
// result, so every later open preloaded empty and wiped again. The chat
// looked like it never resumed even though claude held full context, and it
// never healed -- which is why "I literally can't resume any chats" affected
// every project at once.
@MainActor
final class ReconcileHistoryTests: XCTestCase {

    private func msg(_ t: String, _ role: String = "assistant") -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: role, text: t, historical: true)
    }

    // The core regression: nothing replayed must never destroy what we have.
    func testEmptyReplayKeepsPreloadedTranscript() {
        let chat = CommandemChat()
        let cached = [msg("hello"), msg("world")]
        // Production seeds `messages` FROM the cache, so mirror that: the
        // cache must still hold the conversation afterwards.
        ChatTranscriptCache.set("s1", cached)
        chat.testSeedPreload(sid: "s1", messages: cached)
        chat.testSetHistoryBuffer([])   // replay arrived empty

        chat.testReconcileHistory()

        XCTAssertEqual(chat.messages.count, 2,
                       "an empty replay wiped the preloaded transcript")
        XCTAssertEqual(ChatTranscriptCache.get("s1")?.count, 2,
                       "the cache was overwritten with emptiness, poisoning the next open")
    }

    // A replay that DOES carry content is still authoritative.
    func testNonEmptyReplayReplacesAMismatchedPreload() {
        let chat = CommandemChat()
        chat.testSeedPreload(sid: "s2", messages: [msg("stale")])
        chat.testSetHistoryBuffer([msg("fresh a"), msg("fresh b")])

        chat.testReconcileHistory()

        XCTAssertEqual(chat.messages.count, 2)
        XCTAssertEqual(chat.messages.first?.text, "fresh a",
                       "the authoritative replay must win when it has content")
    }

    // The replacement must never pass through an EMPTY transcript. removeAll()
    // followed by a refill publishes that intermediate state under
    // @Observable, so the pane can paint blank for a frame -- the "chat
    // disappeared temporarily" report. chat_events.log caught the path:
    //   REPLACED preload=1 replay=2   (twice in three minutes)
    func testReplacementNeverPublishesAnEmptyTranscript() {
        let chat = CommandemChat()
        chat.testSeedPreload(sid: "swap", messages: [msg("stale")])
        chat.testSetHistoryBuffer([msg("fresh a"), msg("fresh b")])

        var sawEmpty = false
        chat.testObserveMessages { if $0.isEmpty { sawEmpty = true } }
        chat.testReconcileHistory()

        XCTAssertFalse(sawEmpty, "transcript went empty mid-replacement (visible blank frame)")
        XCTAssertEqual(chat.messages.count, 2)
        XCTAssertEqual(chat.messages.first?.text, "fresh a")
    }

    // Identical replay keeps the preload (no flicker, no re-diff).
    func testMatchingReplayKeepsThePreload() {
        let chat = CommandemChat()
        let same = [msg("a"), msg("b")]
        chat.testSeedPreload(sid: "s3", messages: same)
        chat.testSetHistoryBuffer(same)

        chat.testReconcileHistory()

        XCTAssertEqual(chat.messages.count, 2)
    }

    // With no preload at all, an empty replay must not cache emptiness.
    func testEmptyReplayWithNoPreloadDoesNotPoisonTheCache() {
        let chat = CommandemChat()
        chat.testSetSessionID("s4")
        chat.testSetHistoryBuffer([])

        chat.testReconcileHistory()

        XCTAssertNil(ChatTranscriptCache.get("s4"),
                     "cached an empty transcript with nothing to cache")
    }
}
