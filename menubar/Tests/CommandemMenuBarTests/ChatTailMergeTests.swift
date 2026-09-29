import XCTest
@testable import CommandemMenuBar

// 2026-09-25: a resumed session replayed only its recent tail (6 rows) and
// reconcileHistory's REPLACE swapped out a 226-row preload -- the pane showed a
// handful of messages mid-conversation, and the shortened copy was cached.
// tailMergedTranscript keeps the preload when the replay is its tail, while a
// rewind (a PREFIX replay) must still truncate through REPLACE.
@MainActor
final class ChatTailMergeTests: XCTestCase {
    typealias M = CommandemChat.ChatMessage
    private func rows(_ texts: [String]) -> [M] {
        texts.enumerated().map { M(role: $0.offset % 2 == 0 ? "user" : "assistant", text: $0.element) }
    }
    private func texts(_ m: [M]?) -> [String]? { m?.map(\.text) }

    func testResumedTailKeepsTheFullPreload() {
        let preload = rows(["a", "b", "c", "d", "e", "f"])
        let replay = Array(preload.suffix(3)).map { M(role: $0.role, text: $0.text) }
        let merged = CommandemChat.tailMergedTranscript(preload: preload, replay: replay)
        XCTAssertEqual(texts(merged), ["a", "b", "c", "d", "e", "f"])
        XCTAssertEqual(merged?.first?.id, preload.first?.id, "preload rows keep their ids (no flicker)")
    }

    func testTailWithNewTurnsAppendsOnlyTheNewRows() {
        let preload = rows(["a", "b", "c", "d"])
        let replay = [M(role: "user", text: "c"), M(role: "assistant", text: "d"),
                      M(role: "user", text: "e"), M(role: "assistant", text: "f")]
        XCTAssertEqual(texts(CommandemChat.tailMergedTranscript(preload: preload, replay: replay)),
                       ["a", "b", "c", "d", "e", "f"])
    }

    func testLeadingCompactionSummaryRowIsTolerated() {
        let preload = rows(["a", "b", "c", "d"])
        let replay = [M(role: "system", text: "summary of earlier turns"),
                      M(role: "user", text: "c"), M(role: "assistant", text: "d"),
                      M(role: "user", text: "e")]
        XCTAssertEqual(texts(CommandemChat.tailMergedTranscript(preload: preload, replay: replay)),
                       ["a", "b", "c", "d", "e"])
    }

    func testRewindPrefixReplayDoesNotMerge() {
        let preload = rows(["a", "b", "c", "d", "e", "f"])
        let prefix = rows(["a", "b", "c"])  // rewound to message 3
        XCTAssertNil(CommandemChat.tailMergedTranscript(preload: preload, replay: prefix),
                     "a rewind must still truncate through REPLACE")
    }

    func testDifferentConversationDoesNotMerge() {
        XCTAssertNil(CommandemChat.tailMergedTranscript(preload: rows(["a", "b", "c"]),
                                                        replay: rows(["x", "y", "z"])))
    }

    func testSingleRowCoincidenceCannotExtendTheTranscript() {
        let preload = rows(["a", "b", "continue"])
        let replay = [M(role: "user", text: "continue"), M(role: "assistant", text: "unrelated"),
                      M(role: "user", text: "more")]
        XCTAssertNil(CommandemChat.tailMergedTranscript(preload: preload, replay: replay))
    }
}

// 2026-09-26, named by the call-site trace: via=ChatActions.swift:111
// (restartOnCurrentSettings, a model switch applied on the next send)
// REPLACED preload=93 with a 5-row non-overlapping replay (sameSession=false)
// and the pane emptied. A restart that CONTINUES the live conversation keeps
// what is on screen; a rewind to a different id still replaces.
@MainActor
final class ChatContinueRestartTests: XCTestCase {
    typealias M = CommandemChat.ChatMessage
    private func rows(_ n: Int, _ p: String) -> [M] {
        (0..<n).map { M(role: $0 % 2 == 0 ? "user" : "assistant", text: "\(p)\($0)") }
    }

    func testSettingsRestartOfTheLiveSessionKeepsTheTranscript() {
        let c = CommandemChat()
        c.testSetMessages(rows(93, "live"))
        c.setSessionIDForTesting("sess-live")
        c.testPrepareForStart(resume: "sess-live", fork: false)   // same live conversation
        c.setSessionIDForTesting("sess-reported-new")             // resume reported a new id
        c.setHistoryBufferForTesting(rows(5, "tail"))             // short, non-overlapping replay
        c.reconcileHistoryForTesting()
        XCTAssertEqual(c.messages.count, 93, "the on-screen transcript must survive")
        XCTAssertEqual(c.messages.first?.text, "live0")
    }

    func testRewindToADifferentSessionStillReplaces() {
        let c = CommandemChat()
        c.testSetMessages(rows(10, "live"))
        c.setSessionIDForTesting("sess-live")
        c.testPrepareForStart(resume: "sess-rewound", fork: false) // a DIFFERENT id
        c.setHistoryBufferForTesting(rows(3, "rew"))
        c.reconcileHistoryForTesting()
        XCTAssertEqual(c.messages.map(\.text), ["rew0", "rew1", "rew2"])
    }
}

// 2026-09-27 field report ("strange chat jumps"): chat_events.log showed
// KEPT-ON-CONTINUE settle at shown=88, then the very next open logged
// shown=147 for the SAME generation with only replay=19 visible at reconcile
// time -- ~59 more "historical" rows kept trickling in from the resumed
// CLI's replay stream AFTER `ready` had already declared the on-screen
// transcript authoritative, and the next live event's flushHistory() blind-
// appended that stale tail onto the settled transcript. A KEPT-ON-CONTINUE
// preview is by definition the full transcript for that restart, so any
// "historical" row arriving after that decision can only be a duplicate.
@MainActor
final class ChatLateHistoricalReplayTests: XCTestCase {
    typealias M = CommandemChat.ChatMessage
    private func rows(_ n: Int, _ p: String) -> [M] {
        (0..<n).map { M(role: $0 % 2 == 0 ? "user" : "assistant", text: "\(p)\($0)") }
    }

    func testLateHistoricalRowsAfterKeptOnContinueAreDropped() {
        let c = CommandemChat()
        c.testSetMessages(rows(88, "live"))
        c.setSessionIDForTesting("sess-live")
        c.testPrepareForStart(resume: "sess-live", fork: false)  // arms continuingLiveSession
        c.setSessionIDForTesting("sess-reported-new")
        c.setHistoryBufferForTesting(rows(19, "tail"))           // short, non-overlapping replay
        c.reconcileHistoryForTesting()                            // -> KEPT-ON-CONTINUE branch
        XCTAssertEqual(c.messages.count, 88, "settle keeps exactly the preview, no more")

        // The resumed CLI keeps streaming "historical: true" rows past ready --
        // exactly what the field trace showed. Each must be dropped outright,
        // never buffered for a later flushHistory() to smuggle onto messages.
        for i in 0..<59 { c.testAppendHistorical(M(role: "user", text: "late-dup-\(i)")) }
        XCTAssertEqual(c.testHistoryBufferCount, 0, "late historical rows must never reach the buffer")
        XCTAssertEqual(c.messages.count, 88, "the settled transcript must never grow from stale replay")
    }

    func testANewRestartStillReplaysNormallyAfterAPriorKeptOnContinue() {
        // discardLateHistoricalReplay must not leak into the NEXT generation:
        // a fresh restart earns a fresh replay.
        let c = CommandemChat()
        c.testSetMessages(rows(10, "live"))
        c.setSessionIDForTesting("sess-live")
        c.testPrepareForStart(resume: "sess-live", fork: false)
        c.setSessionIDForTesting("sess-reported-new")
        c.setHistoryBufferForTesting(rows(2, "tail"))
        c.reconcileHistoryForTesting()  // settles into KEPT-ON-CONTINUE once

        c.testPrepareForStart(resume: nil, fork: false, project: "other-proj") // a genuinely fresh start
        c.testAppendHistorical(M(role: "user", text: "fresh-replay-row"))
        XCTAssertEqual(c.testHistoryBufferCount, 1, "a new generation must buffer replay normally")
    }

    func testHistoricalControlRowsStayBufferedUntilReady() {
        // 2026-09-29 live trace: a tier restart began with 92 kept rows but
        // KEPT-ON-CONTINUE saw 165 before ready. Historical thinking and card
        // events called flushHistory() while replay was still arriving, which
        // appended old rows after the authoritative live tail. The pane then
        // appeared to lose its newest answer because it was displaced by the
        // replayed rows even though Claude's raw session retained it.
        let c = CommandemChat()
        let live = rows(3, "live")
        c.testSetMessages(live)
        c.setSessionIDForTesting("sess-live")
        c.testPrepareForStart(resume: "sess-live", fork: false)

        c.handle(Data(#"{"event":"message","role":"user","text":"old replay","historical":true}"#.utf8))
        c.handle(Data(#"{"event":"thinking","text":"old thought","historical":true}"#.utf8))
        c.handle(Data(#"{"event":"confirm","confirm_id":"old-confirm","historical":true}"#.utf8))
        c.handle(Data(#"{"event":"plan","text":"old plan","historical":true}"#.utf8))

        XCTAssertEqual(c.messages.map(\.text), live.map(\.text),
                       "historical control rows must not leak into the live transcript before ready")
        c.handle(Data(#"{"event":"ready"}"#.utf8))
        XCTAssertEqual(c.messages.map(\.text), live.map(\.text),
                       "same-session restart keeps the authoritative live transcript")
        XCTAssertEqual(c.testHistoryBufferCount, 0)
    }
}
