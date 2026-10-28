import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatHistoryPreviewDisclosureTests: XCTestCase {
    private var style: TranscriptDoc.Style { .init(bodySize: 13, designName: "System") }
    func testTypedBodyLimitDisclosedWithoutRelyingOnTextMarker() {
        var message = CommandemChat.ChatMessage(role: "assistant", text: "source excerpt", historical: true)
        message.sourceID = "source-a"; message.recordRevision = "r1"
        message.messageBodyTruncated = true
        XCTAssertTrue(TranscriptDoc.fragment(message, style: style).string.contains("The saved source preview is truncated."))
    }
    func testOrdinaryLegacyMessageDoesNotGainLimitNotice() {
        let message = CommandemChat.ChatMessage(role: "assistant", text: "complete text", historical: true)
        XCTAssertFalse(TranscriptDoc.fragment(message, style: style).string.contains("The saved source preview is truncated."))
    }
    func testPartialActivityDoesNotDuplicateItsOwnLimitLine() {
        var message = CommandemChat.ChatMessage(role: "history_activity", text: "output", historical: true)
        message.historyActivityKind = "tool_output"; message.historyPartial = true
        message.messageBodyTruncated = true
        let text = TranscriptDoc.fragment(message, style: style).string
        XCTAssertEqual(text.components(separatedBy: "The saved source preview is truncated.").count - 1, 1)
    }
    func testUnfoldedBrowsingToolRowsHaveDistinctSourceRanges() {
        let rows = [CommandemChat.ChatMessage(role: "tool", text: "", toolName: "Read"),
                    CommandemChat.ChatMessage(role: "tool", text: "", toolName: "Write")]
        var folded = style; folded.foldSteps = true
        let prior = TranscriptDoc.buildWithRanges(rows, style: folded, newMarker: nil).ranges
        XCTAssertEqual(prior[rows[0].id], prior[rows[1].id], "Known folded-range opposite must actually be delivered")
        var reading = style; reading.foldSteps = false
        let next = TranscriptDoc.buildWithRanges(rows, style: reading, newMarker: nil).ranges
        XCTAssertNotEqual(next[rows[0].id], next[rows[1].id])
        XCTAssertEqual(rows.count, next.count)
    }
}
