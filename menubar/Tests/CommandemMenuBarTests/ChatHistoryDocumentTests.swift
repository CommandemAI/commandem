import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatHistoryDocumentTests: XCTestCase {
    private var style: TranscriptDoc.Style { .init(bodySize: 13, designName: "System") }
    private func activity(_ kind: String, body: String) -> CommandemChat.ChatMessage {
        var message = CommandemChat.ChatMessage(role: "history_activity", text: body, historical: true)
        message.historyActivityKind = kind
        message.historyPartial = true
        message.sourceID = "source-a"
        message.recordRevision = "r1"
        return message
    }

    func testPartialLeafBoundaryExcludesActionClosureAndTracksExpansion() {
        let message = activity("thinking", body: "source thought")
        let first = ChatHistoricalActivityRow(message: message, expanded: false, onToggleExcerpt: {})
        let second = ChatHistoricalActivityRow(message: message, expanded: false, onToggleExcerpt: { _ = 1 })
        XCTAssertEqual(first, second)
        XCTAssertNotEqual(first, ChatHistoricalActivityRow(message: message, expanded: true, onToggleExcerpt: {}))
    }

    func testPartialLeafBoundaryTracksSourceRevisionAndReportedError() {
        let original = activity("tool_output", body: "source output")
        let first = ChatHistoricalActivityRow(message: original, expanded: false, onToggleExcerpt: {})
        var changed = original
        changed.recordRevision = "r2"
        XCTAssertNotEqual(first, ChatHistoricalActivityRow(message: changed, expanded: false, onToggleExcerpt: {}))
        changed = original
        changed.historyReportedError = true
        XCTAssertNotEqual(first, ChatHistoricalActivityRow(message: changed, expanded: false, onToggleExcerpt: {}))
    }

    func testCallInputIsDisplayedAndCostsItsActualBody() {
        // 2026-10-29 wall-of-noise fix: the UNEXPANDED document shows only the
        // one-line summary (the first line of the raw input), never the full
        // multi-line dump -- that raw dump is what buried the owner's real
        // messages. The full input stays reachable behind "Expand excerpt".
        var message = activity("tool_call", body: "")
        message.toolName = "ExampleTool"
        message.toolInput = "first line\nsecond line"
        let folded = ChatHistoryDocument.fragment(message, style: style, expanded: false)
        XCTAssertTrue(folded.string.contains("Tool call: ExampleTool (partial history)"))
        XCTAssertTrue(folded.string.contains("first line"))
        XCTAssertFalse(folded.string.contains("second line"), "the collapsed view shows only the first line")
        XCTAssertTrue(folded.string.contains("Expand excerpt"))
        XCTAssertFalse(folded.string.contains("✓"))
        XCTAssertFalse(folded.string.contains("Approve"))
        let expanded = ChatHistoryDocument.fragment(message, style: style, expanded: true)
        XCTAssertTrue(expanded.string.contains(message.toolInput), "expanding reveals the full raw input")
        XCTAssertTrue(expanded.string.contains("Collapse excerpt"))
        // Cost tracks what's actually painted by default (the short summary),
        // not the full raw body -- the document no longer lays out the full
        // dump unless the user expands it.
        XCTAssertEqual(ChatHistoryDocument.cost(message),
            ChatHistoryRows.activityText(message).utf8.count)
        XCTAssertLessThan(ChatHistoryDocument.cost(message), message.toolInput.utf8.count)
    }

    func testOutputErrorStaysSourceEvidenceWithoutCompletionInference() {
        var message = activity("tool_output", body: "source output")
        message.historyReportedError = true
        message.messageBodyTruncated = true
        let result = ChatHistoryDocument.fragment(message, style: style, expanded: false).string
        XCTAssertTrue(result.contains("Tool output (partial history)"))
        XCTAssertTrue(result.contains("This source record reports a tool error."))
        XCTAssertTrue(result.contains("The saved source preview is truncated."))
        XCTAssertFalse(result.contains("✓"))
        XCTAssertFalse(result.contains("✕"))
        XCTAssertFalse(message.toolError)
        XCTAssertNil(message.toolResult)
    }

    func testLongPartialBodyHasDisplayOnlyExpandAffordance() {
        let message = activity("thinking", body: String(repeating: "source line\n", count: 1000))
        let folded = ChatHistoryDocument.fragment(message, style: style, expanded: false)
        XCTAssertLessThan(folded.length, message.text.utf16.count)
        XCTAssertTrue(folded.string.contains("Expand excerpt"))
        var actions: [String] = []
        folded.enumerateAttribute(.link, in: NSRange(location: 0, length: folded.length)) { value, _, _ in
            if let url = value as? URL, let action = TranscriptDoc.parseLink(url) { actions.append(action.action) }
        }
        XCTAssertEqual(actions, ["fold"])
        let expanded = ChatHistoryDocument.fragment(message, style: style, expanded: true)
        XCTAssertTrue(expanded.string.contains("Collapse excerpt"))
        XCTAssertTrue(expanded.string.contains(message.text))
    }

    func testActualTextKitFragmentRoutesPartialActivityToNeutralRenderer() {
        let message = activity("tool_output", body: "independent source output")
        let result = TranscriptDoc.fragment(message, style: style).string
        XCTAssertTrue(result.contains("Tool output (partial history)"))
        XCTAssertTrue(result.contains(message.text))
        XCTAssertFalse(result.contains("Assistant"))
        XCTAssertFalse(result.contains("✓"))
    }
}
