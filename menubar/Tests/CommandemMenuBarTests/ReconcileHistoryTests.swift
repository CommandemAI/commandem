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

    // ---- START/RESTART side (KEPT-ACROSS-RESTART) ----------------------------
    // The reconcile side above was made atomic long ago; the SAME symptom
    // shipped again through the start() door (chat_events.log field trace:
    //   17:02:38Z CLEARED demo-capstone resume=@latest msgs=70
    // -- a deferred model switch applied on send restarted the proxy and
    // start() blanked a 70-message transcript for the ~3s replay). These pin
    // the fix: a RESUME restart keeps the transcript and hands it to
    // reconcileHistory as a preload; fresh and fork still clear.

    // The core case, observer-proven end to end: across a same-session restart
    // plus the replay landing, `messages` never transits through empty.
    func testResumeRestartNeverTransitsThroughEmpty() {
        let chat = CommandemChat()
        chat.testSetMessages([msg("a"), msg("b")])
        chat.testSetSessionID("sess-r1")

        var sawEmpty = false
        chat.testObserveMessages { if $0.isEmpty { sawEmpty = true } }

        // The deferred-model-switch restart: resume=@latest, transcript live.
        chat.testPrepareForStart(resume: "@latest", fork: false)
        XCTAssertEqual(chat.messages.count, 2,
                       "a resume restart blanked the on-screen transcript")

        // The replay lands (grown by one turn) and swaps in atomically.
        chat.testSetHistoryBuffer([msg("a"), msg("b"), msg("newer")])
        chat.testReconcileHistory()

        XCTAssertFalse(sawEmpty,
                       "transcript transited through empty across a resume restart")
        XCTAssertEqual(chat.messages.count, 3)
        XCTAssertEqual(chat.messages.last?.text, "newer",
                       "the non-empty replay must still be authoritative")
        // The kept preview was keyed by the prior session id, but the write
        // must land under a real id, never the "@latest" alias.
        XCTAssertNil(ChatTranscriptCache.get("@latest"))
        XCTAssertEqual(ChatTranscriptCache.get("sess-r1")?.count, 3)
    }

    // An identical replay after a kept restart must not duplicate the rows
    // (messagesMatch keeps the preview).
    func testResumeRestartMatchingReplayDoesNotDuplicate() {
        let chat = CommandemChat()
        let same = [msg("x"), msg("y")]
        chat.testSetMessages(same)
        chat.testSetSessionID("sess-r2")

        chat.testPrepareForStart(resume: "sess-r2", fork: false)
        chat.testSetHistoryBuffer(same)
        chat.testReconcileHistory()

        XCTAssertEqual(chat.messages.count, 2,
                       "replay of the kept transcript duplicated the rows")
    }

    // An EMPTY replay after a kept restart keeps the preview (the existing
    // empty-replay protection now covers the restart door too).
    func testResumeRestartEmptyReplayKeepsTheKeptTranscript() {
        let chat = CommandemChat()
        chat.testSetMessages([msg("a"), msg("b")])
        chat.testSetSessionID("sess-r3")

        chat.testPrepareForStart(resume: "sess-r3", fork: false)
        chat.testSetHistoryBuffer([])
        chat.testReconcileHistory()

        XCTAssertEqual(chat.messages.count, 2,
                       "an empty replay wiped the kept transcript")
    }

    // With no prior session id at all (the field trace's resume=@latest case),
    // the restart still keeps -- and the alias never becomes a cache key.
    func testLatestAliasRestartKeepsAndNeverKeysTheCache() {
        let chat = CommandemChat()
        chat.testSetMessages([msg("kept")])

        var sawEmpty = false
        chat.testObserveMessages { if $0.isEmpty { sawEmpty = true } }

        chat.testPrepareForStart(resume: "@latest", fork: false)
        XCTAssertEqual(chat.messages.count, 1)
        chat.testSetHistoryBuffer([msg("kept"), msg("more")])
        chat.testReconcileHistory()

        XCTAssertFalse(sawEmpty)
        XCTAssertEqual(chat.messages.count, 2)
        XCTAssertNil(ChatTranscriptCache.get("@latest"),
                     "the @latest alias must never key the global transcript cache")
    }

    // A FRESH start (.fresh pick -> resume nil) still clears: it genuinely
    // begins a new conversation.
    func testFreshStartStillClears() {
        let chat = CommandemChat()
        chat.testSetMessages([msg("old")])
        chat.testSetSessionID("sess-r4")

        chat.testPrepareForStart(resume: nil, fork: false)

        XCTAssertTrue(chat.messages.isEmpty,
                      "a fresh start must blank the pane for the new conversation")
    }

    // A FORK still clears too (the branch starts visually clean and replays).
    func testForkStillClears() {
        let chat = CommandemChat()
        chat.testSetMessages([msg("old")])
        chat.testSetSessionID("sess-r5")

        chat.testPrepareForStart(resume: "sess-r5", fork: true)

        XCTAssertTrue(chat.messages.isEmpty,
                      "a fork must not keep the parent transcript pre-replay")
    }

    // Picking a DIFFERENT conversation that has its own cached transcript:
    // the cache is the truthful preview and must still win over the kept rows.
    func testPickedSessionCachePreviewStillWins() {
        let chat = CommandemChat()
        chat.testSetMessages([msg("current a"), msg("current b")])
        chat.testSetSessionID("sess-live")
        ChatTranscriptCache.set("sess-picked", [msg("picked a")])

        chat.testPrepareForStart(resume: "sess-picked", fork: false)

        XCTAssertEqual(chat.messages.count, 1)
        XCTAssertEqual(chat.messages.first?.text, "picked a",
                       "the picked session's cached transcript is the right preview")
    }
}
