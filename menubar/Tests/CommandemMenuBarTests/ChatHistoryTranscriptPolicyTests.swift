import XCTest
@testable import CommandemMenuBar

// AUTHORED ONLY. No SwiftUI/native/runtime acceptance from these pure controls.
@MainActor
final class ChatHistoryTranscriptPolicyTests: XCTestCase {
    func testSavedWindowKeepsExactIDsAndRevisionsInsteadOfFastSuffix() {
        var rows: [CommandemChat.ChatMessage] = []
        for index in 0..<50 {
            var row = CommandemChat.ChatMessage(role: "assistant", text: "equal text")
            row.sourceID = "source-\(index)"; row.recordRevision = "revision-\(index)"
            rows.append(row)
        }
        var latestRead = false
        func latest() -> [CommandemChat.ChatMessage] { latestRead = true; return [] }
        let shown = ChatHistoryTranscriptPolicy.messages(saved: rows, latest: latest(),
            fastFirstPaint: true, firstPaintCount: 12)
        XCTAssertEqual(shown, rows)
        XCTAssertFalse(latestRead, "Saved browsing never reads or merges the current live array")
        XCTAssertEqual(ChatHistoryTranscriptPolicy.settledCount(browsing: true, count: shown.count, latest: 44), 50)
    }
    func testEmptySavedWindowCannotFallBackToLiveTail() {
        let live = [CommandemChat.ChatMessage(role: "assistant", text: "live")]
        XCTAssertTrue(ChatHistoryTranscriptPolicy.messages(saved: [], latest: live,
            fastFirstPaint: true, firstPaintCount: 12).isEmpty)
    }
    func testOrdinaryLatestKeepsExistingFirstPaintProjectionAndSplit() {
        let live = (0..<40).map { CommandemChat.ChatMessage(role: "assistant", text: "\($0)") }
        XCTAssertEqual(ChatHistoryTranscriptPolicy.messages(saved: nil, latest: live,
            fastFirstPaint: true, firstPaintCount: 12), Array(live.suffix(12)))
        XCTAssertEqual(ChatHistoryTranscriptPolicy.messages(saved: nil, latest: live,
            fastFirstPaint: false, firstPaintCount: 12), live)
        XCTAssertEqual(ChatHistoryTranscriptPolicy.settledCount(browsing: false, count: 40, latest: 34), 34)
    }
    func testAlreadyQueuedCountBusyAppearanceAndFallbackLeaseCannotEscapeReading() {
        let gate = ChatHistoryNavigationGate()
        let before = ChatHistoryTranscriptDelivery(gate)
        XCTAssertTrue(before.permitted)
        gate.enterReading()
        XCTAssertFalse(before.permitted)
        XCTAssertFalse(ChatHistoryTranscriptDelivery(gate).permitted)
        gate.latest()
        XCTAssertFalse(before.permitted, "Explicit Latest cannot resurrect pre-reading work")
        XCTAssertTrue(ChatHistoryTranscriptDelivery(gate).permitted)
        gate.deactivate()
        XCTAssertFalse(ChatHistoryTranscriptDelivery(gate).permitted)
    }
    func testOrdinarySourcePreviewDisclosureNeverDuplicatesPartialActivity() {
        var message = CommandemChat.ChatMessage(role: "assistant", text: "bounded source preview")
        message.messageBodyTruncated = true
        XCTAssertTrue(ChatHistoryTranscriptPolicy.showsPreviewDisclosure(message))
        var activity = CommandemChat.ChatMessage(role: "history_activity", text: "")
        activity.messageBodyTruncated = true
        XCTAssertFalse(ChatHistoryTranscriptPolicy.showsPreviewDisclosure(activity))
        message.messageBodyTruncated = false
        XCTAssertFalse(ChatHistoryTranscriptPolicy.showsPreviewDisclosure(message))
    }
    func testRetryIsNotOfferedForClosedLocalLimitOrRefreshCursor() {
        let ready = ChatHistoryTranscriptPolicy.controls(availability: .ready,
            cachedBefore: false, cachedAfter: true, failed: true)
        XCTAssertTrue(ready.older && ready.newer && ready.retry)
        let closedStates: [HistoryPageStore.Availability] = [.limited("protected"), .refreshRequired("source changed"), .unavailable, .end]
        for closed in closedStates {
            let state = ChatHistoryTranscriptPolicy.controls(availability: closed,
                cachedBefore: true, cachedAfter: false, failed: true)
            XCTAssertTrue(state.older, "Cached movement remains a separate honest Older action")
            XCTAssertFalse(state.retry, "No dead Retry label for an unavailable cursor")
            XCTAssertFalse(state.newer)
        }
    }
}
