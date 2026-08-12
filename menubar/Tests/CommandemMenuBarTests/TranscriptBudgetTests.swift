import XCTest
@testable import CommandemMenuBar

/// The painted transcript is bounded by layout COST, not row count.
///
/// A row is not a fixed cost: 60 one-line bubbles lay out for free while 60
/// markdown replies wedged main for 5.5s (the 2026-08-11 detail:Chat freeze,
/// views=none -- pure layout, no body evals). These pin both ends so a future
/// change cannot quietly restore a count-only clamp.
final class TranscriptBudgetTests: XCTestCase {
    private func msg(_ text: String) -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: "assistant", text: text)
    }
    /// Roughly a real agent reply: prose plus list, table and code blocks.
    private func heavy() -> CommandemChat.ChatMessage {
        msg(String(repeating: "- a bullet line that wraps in the pane\n", count: 16)
            + String(repeating: "| col | col | col |\n", count: 8))
    }

    func testOrdinaryMessagesStillShowTheFullWindow() {
        let msgs = (0..<200).map { msg("short reply \($0)") }
        XCTAssertEqual(ChatTranscriptView.visibleCount(msgs),
                       ChatTranscriptView.maxVisibleCount,
                       "light transcripts must not lose rows to the budget")
    }

    /// The measured failure point: 60 heavy rows wedged, 25 passed. The clamp
    /// must land at or under that, or the gate the soak now provides is moot.
    func testHeavyMessagesClampWellBelowTheRowCeiling() {
        let msgs = (0..<200).map { _ in heavy() }
        let n = ChatTranscriptView.visibleCount(msgs)
        XCTAssertLessThanOrEqual(n, 30, "heavy rows must clamp under the measured wedge point")
        XCTAssertGreaterThan(n, 5, "clamping this hard would gut the transcript")
    }

    /// A single enormous message must still render; its own content fold is
    /// what bounds it, not the window.
    func testOneHugeMessageIsStillShown() {
        let msgs = [msg(String(repeating: "x", count: 500_000))]
        XCTAssertEqual(ChatTranscriptView.visibleCount(msgs), 1)
        XCTAssertEqual(ChatTranscriptView.hiddenHistoryCount(messages: msgs, showAll: false), 0)
    }

    func testShowAllHistoryStillOverridesTheClamp() {
        let msgs = (0..<200).map { _ in heavy() }
        XCTAssertEqual(ChatTranscriptView.hiddenHistoryCount(messages: msgs, showAll: true), 0)
    }

    /// Hidden + displayed must always reconstitute the whole transcript, or the
    /// "Show N earlier messages" banner lies about what it is hiding.
    func testHiddenAndDisplayedAccountForEveryMessage() {
        let msgs = (0..<120).map { _ in heavy() }
        let hidden = ChatTranscriptView.hiddenHistoryCount(messages: msgs, showAll: false)
        let shown = ChatTranscriptView.displayedMessages(messages: msgs, showAll: false)
        XCTAssertEqual(hidden + shown.count, msgs.count)
    }

    /// rowCost must not rescan a huge message on every render.
    func testRowCostScanIsBounded() {
        let huge = msg(String(repeating: "line\n", count: 200_000))
        XCTAssertLessThanOrEqual(ChatTranscriptView.rowCost(huge),
                                 huge.text.utf8.count + 40 * ChatTranscriptView.costScanCap)
    }
}
