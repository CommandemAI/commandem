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
        // Pins the LEGACY look (owner decision 2026-11-13: saved runs expand in place, live thinking is a
        // timeline). The window route and the old thinking groups remain under HarnessLookSwitch.think == .today.
        HarnessLookSwitch.think = .today; defer { HarnessLookSwitch.think = .shipped }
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

    func testSingleThinkingRowDoesNotGroupInTheLegacyLook() {
        HarnessLookSwitch.think = .today; defer { HarnessLookSwitch.think = .shipped }
        XCTAssertTrue(TranscriptDoc.liveThinkingRunHeads([thinking("only")]).isEmpty)
    }

    // MARK: the shipped look (Timeline)

    /// The shipped counterpart of the group test above: consecutive thinking rows are ONE timeline, the
    /// last three steps visible, older ones behind "N more", and it opens.
    func testShippedConsecutiveThinkingRowsAreOneTimelineThatOpens() {
        let thoughts = ["first thought", "second thought", "third thought", "fourth thought", "fifth thought"].map(thinking)
        let msgs = thoughts + [CommandemChat.ChatMessage(role: "assistant", text: "done")]
        let heads = TranscriptDoc.liveThinkingRunHeads(msgs)
        for i in 0..<5 { XCTAssertEqual(heads[i], thoughts[0].id) }
        XCTAssertNil(heads[5])
        let policy = TranscriptDoc.ActionPolicy(canRetry: false, expanded: [], expandedTools: [])
        let closed = TranscriptDoc.buildWithRanges(msgs, style: style, newMarker: nil, policy: policy).text.string
        XCTAssertEqual(closed.components(separatedBy: "Thinking").count - 1, 1, "one header for the run")
        XCTAssertTrue(closed.contains("5 steps") && closed.contains("2 more"))
        XCTAssertFalse(closed.contains("first thought") || closed.contains("second thought"))
        for t in ["third thought", "fourth thought", "fifth thought"] { XCTAssertTrue(closed.contains(t), t) }
        let open = TranscriptDoc.buildWithRanges(msgs, style: style, newMarker: nil,
            policy: TranscriptDoc.ActionPolicy(canRetry: false, expanded: [], expandedTools: [],
                                               expandedRuns: [thoughts[3].id])).text.string
        for t in ["first thought", "second thought", "third thought", "fourth thought", "fifth thought"] {
            XCTAssertTrue(open.contains(t), "any member key opens the run: " + t)
        }
        XCTAssertFalse(open.contains(" more"))
    }

    func testShippedSingleThinkingRowIsATimelineOfOne() {
        let only = thinking("only")
        XCTAssertEqual(TranscriptDoc.liveThinkingRunHeads([only]), [0: only.id])
        let text = TranscriptDoc.buildWithRanges([only], style: style, newMarker: nil).text.string
        XCTAssertTrue(text.contains("Thinking \u{00B7} 1 step\n"), text)
    }

}
