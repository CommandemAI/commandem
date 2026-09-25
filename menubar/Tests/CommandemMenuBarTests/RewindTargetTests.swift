import XCTest
@testable import CommandemMenuBar

// The pane holds a replayed TAIL of a long session, so its user-message index
// is not a position in the session file. rewindTarget converts it to a
// from-the-end position plus the original text the CLI verifies (owner report
// 2026-09-24: a tail-relative index 5 cut a long session to two prompts).
@MainActor
final class RewindTargetTests: XCTestCase {
    typealias M = CommandemChat.ChatMessage

    func testLastMessageIsFromEndOne() {
        let msgs = [M(role: "user", text: "a"), M(role: "assistant", text: "x"),
                    M(role: "user", text: "b"), M(role: "user", text: "Build it")]
        let t = ChatPaneView.rewindTarget(msgs, beforeUserIndex: 3)
        XCTAssertEqual(t?.fromEnd, 1)
        XCTAssertEqual(t?.expect, "Build it")
    }

    func testQueuedBubblesAreNotCountedFromTheEnd() {
        var held = M(role: "user", text: "held follow-up")
        held.queued = true
        let msgs = [M(role: "user", text: "a"), M(role: "user", text: "b"), held]
        let t = ChatPaneView.rewindTarget(msgs, beforeUserIndex: 1)
        XCTAssertEqual(t?.fromEnd, 2, "the unsent queued bubble is not in the session file")
        XCTAssertEqual(t?.expect, "a")
    }

    func testUnsentTargetOrBadIndexRefuses() {
        var held = M(role: "user", text: "held")
        held.queued = true
        XCTAssertNil(ChatPaneView.rewindTarget([M(role: "user", text: "a"), held], beforeUserIndex: 2))
        XCTAssertNil(ChatPaneView.rewindTarget([M(role: "user", text: "a")], beforeUserIndex: 2))
        XCTAssertNil(ChatPaneView.rewindTarget([M(role: "user", text: "a")], beforeUserIndex: 0))
    }
}

// Chat unit tests used to append fixture lines to the owner's real
// chat_events.log (2026-09-24). Under XCTest the trace must be inert.
final class ChatTraceTestIsolationTests: XCTestCase {
    func testTraceIsDisabledUnderXCTest() {
        XCTAssertFalse(ChatTrace.enabled)
    }
}
