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
