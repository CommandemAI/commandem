import AppKit
import XCTest
@testable import CommandemMenuBar

final class ChatThinkingGroupTests: XCTestCase {
    private var style: TranscriptDoc.Style { .init(bodySize: 13, designName: "System") }

    // MARK: thinking group (item 4)
    private func thinking(_ t: String) -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: "thinking", text: t)
    }

    func testConsecutiveThinkingRowsGroupIntoOneExpandableLine() {
        let a = thinking("first thought"), b = thinking("second thought"), c = thinking("third thought")
        let user = CommandemChat.ChatMessage(role: "assistant", text: "done")
        let msgs = [a, b, c, user]
        let heads = TranscriptDoc.liveThinkingRunHeads(msgs)
        XCTAssertEqual(heads[0], a.id); XCTAssertEqual(heads[1], a.id); XCTAssertEqual(heads[2], a.id)
        XCTAssertNil(heads[3])
        let policy = TranscriptDoc.ActionPolicy(canRetry: false, expanded: [], expandedTools: [])
        let closed = TranscriptDoc.buildWithRanges(msgs, style: style, newMarker: nil, policy: policy).text.string
        XCTAssertTrue(closed.contains("3 thinking steps"))
        XCTAssertFalse(closed.contains("second thought"))
        XCTAssertEqual(closed.components(separatedBy: "Thinking\n").count - 1, 0)
        let open = TranscriptDoc.buildWithRanges(msgs, style: style, newMarker: nil,
            policy: TranscriptDoc.ActionPolicy(canRetry: false, expanded: [], expandedTools: [],
                                               expandedRuns: [a.id])).text.string
        for t in ["first thought", "second thought", "third thought"] {
            XCTAssertTrue(open.contains(t), t)
        }
    }

    func testSingleThinkingRowDoesNotGroup() {
        XCTAssertTrue(TranscriptDoc.liveThinkingRunHeads([thinking("only")]).isEmpty)
    }

}
