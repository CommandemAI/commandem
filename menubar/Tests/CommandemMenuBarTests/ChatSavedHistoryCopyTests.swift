import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatSavedHistoryCopyTests: XCTestCase {
    func testSavedActivityFragmentDoesNotClaimTheHistoryWasClipped() {
        var row = CommandemChat.ChatMessage(role: "history_activity", text: "Complete saved output text", historical: true)
        row.historyActivityKind = "tool_output"; row.historyPartial = true
        let style = TranscriptDoc.Style(bodySize: 13, designName: "System")
        let completeBody = TranscriptDoc.fragment(row, style: style).string
        XCTAssertTrue(completeBody.contains("Saved tool output"))
        XCTAssertTrue(completeBody.contains("saved call or output record"))
        XCTAssertFalse(completeBody.contains("partial history"))
        XCTAssertFalse(completeBody.contains("The saved source preview is truncated."))
        XCTAssertTrue(row.historyPartial, "Lifecycle qualification remains in metadata")
        row.messageBodyTruncated = true
        let clipped = TranscriptDoc.fragment(row, style: style).string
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
