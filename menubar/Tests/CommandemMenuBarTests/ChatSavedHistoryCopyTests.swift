import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatSavedHistoryCopyTests: XCTestCase {
    func testSavedReadingUsesItsHeaderExitWithoutAnOverlappingLatestPill() {
        XCTAssertFalse(ChatTranscriptView.showsLatestPill(browsing: true, neverAutoScroll: false,
            messageCount: 14, atBottom: false), "Saved reading already has Back to latest in its header")
        XCTAssertTrue(ChatTranscriptView.showsLatestPill(browsing: false, neverAutoScroll: false,
            messageCount: 14, atBottom: false), "Ordinary long chat keeps its jump action")
        XCTAssertFalse(ChatTranscriptView.showsLatestPill(browsing: false, neverAutoScroll: false,
            messageCount: 2, atBottom: true))
    }

    func testStrictCaptureDoesNotOverlayItsSettledFixtureWithLatest() {
        XCTAssertFalse(ChatTranscriptView.showsLatestPill(browsing: false, neverAutoScroll: true,
            messageCount: 6, atBottom: false, captureOnly: true))
        XCTAssertTrue(ChatTranscriptView.showsLatestPill(browsing: false, neverAutoScroll: true,
            messageCount: 6, atBottom: false), "Ordinary chat retains its recovery action")
    }

    func testSavedActivityFragmentDoesNotClaimTheHistoryWasClipped() {
        var row = CommandemChat.ChatMessage(role: "history_activity", text: "Complete saved output text", historical: true)
        row.historyActivityKind = "tool_output"; row.historyPartial = true
        let style = TranscriptDoc.Style(bodySize: 13, designName: "System")
        let completeFragment = TranscriptDoc.fragment(row, style: style)
        let completeBody = completeFragment.string
        XCTAssertTrue(completeBody.contains("Saved tool output"))
        XCTAssertFalse(completeBody.contains("saved call or output record"),
            "Saved-source qualification belongs in the tooltip, not repeated in the reading body")
        XCTAssertEqual(completeFragment.attribute(.toolTip, at: 0, effectiveRange: nil) as? String,
            ChatHistoryRows.savedToolRecordNote,
            "The complete saved record still discloses its lifecycle qualification")
        XCTAssertFalse(completeBody.contains("partial history"))
        XCTAssertFalse(completeBody.contains("The saved source preview is truncated."))
        XCTAssertTrue(row.historyPartial, "Lifecycle qualification remains in metadata")
        row.messageBodyTruncated = true
        let clippedFragment = TranscriptDoc.fragment(row, style: style)
        let clipped = clippedFragment.string
        XCTAssertEqual(clippedFragment.attribute(.toolTip, at: 0, effectiveRange: nil) as? String,
            ChatHistoryRows.savedToolRecordNote,
            "Actual clipping must not discard the independent saved-record qualification")
        XCTAssertEqual(clipped.components(separatedBy: "The saved source preview is truncated.").count - 1, 1)
        XCTAssertTrue(clipped.contains("Display limits keep restored history responsive."))
        XCTAssertTrue(row.messageBodyTruncated)
    }
    func testActualNativeBodyClippingSetsTheFlagWithoutPromisingAFullCliDump() {
        let large = CommandemChat.ChatMessage(role: "assistant", text: String(repeating: "x", count: 500_000), historical: true)
        let bounded = CommandemChat.boundHistorical(large)
        XCTAssertTrue(bounded.messageBodyTruncated)
        XCTAssertLessThan(bounded.text.count, CommandemChat.historicalTextCap + 120)
        XCTAssertFalse(bounded.text.contains("full text via"))
        let small = CommandemChat.boundHistorical(.init(role: "assistant", text: "complete", historical: true))
        XCTAssertFalse(small.messageBodyTruncated)
        XCTAssertEqual(small.text, "complete")
    }
}
