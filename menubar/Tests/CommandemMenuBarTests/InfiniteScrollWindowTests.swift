import XCTest
@testable import CommandemMenuBar

/// The infinite-scroll window contract.
///
/// Before this, a long transcript offered exactly two states: the budgeted
/// window (~60 messages, often far fewer for heavy markdown) or a banner that
/// painted EVERYTHING -- which on a big resumed session is the wedge the
/// budget exists to prevent. So the honest reading of the old UI is that
/// scrolling back through a long conversation had no safe path at all.
///
/// Growth is safe now for a specific structural reason: the settled transcript
/// is ONE TextKit document, where more content is linear typesetting rather
/// than N more nested SwiftUI rows for the layout system to re-propose. The
/// budget still governs the FIRST window and the live SwiftUI tail; pages
/// stack on top of it, document-side only.
final class InfiniteScrollWindowTests: XCTestCase {

    private func msgs(_ n: Int, text: String = "hello") -> [CommandemChat.ChatMessage] {
        (0..<n).map { i in
            CommandemChat.ChatMessage(role: i % 2 == 0 ? "user" : "assistant",
                                      text: "\(text) \(i)")
        }
    }

    func testZeroExtraIsTheOldBehaviourExactly() {
        // The default path must be byte-identical to before, or every existing
        // clamp guarantee (and its tests) silently changed meaning.
        let m = msgs(200)
        XCTAssertEqual(ChatTranscriptView.displayedMessages(messages: m, showAll: false).count,
                       ChatTranscriptView.displayedMessages(messages: m, showAll: false,
                                                            extra: 0).count)
        XCTAssertEqual(ChatTranscriptView.hiddenHistoryCount(messages: m, showAll: false),
                       ChatTranscriptView.hiddenHistoryCount(messages: m, showAll: false,
                                                             extra: 0))
    }

    func testEachPageWidensTheWindowAndShrinksWhatIsHidden() {
        let m = msgs(300)
        let base = ChatTranscriptView.displayedMessages(messages: m, showAll: false).count
        let page = ChatTranscriptView.historyPageSize
        let after = ChatTranscriptView.displayedMessages(messages: m, showAll: false,
                                                         extra: page).count
        XCTAssertEqual(after, base + page)
        XCTAssertEqual(ChatTranscriptView.hiddenHistoryCount(messages: m, showAll: false,
                                                             extra: page),
                       m.count - after)
    }

    /// The window may never SHRINK as pages accumulate -- a smaller repaint
    /// would yank content out from under the reader mid-scroll.
    func testWindowIsMonotonicInPages() {
        let m = msgs(300)
        var last = 0
        for page in stride(from: 0, through: 6 * ChatTranscriptView.historyPageSize,
                           by: ChatTranscriptView.historyPageSize) {
            let n = ChatTranscriptView.windowCount(m, extra: page)
            XCTAssertGreaterThanOrEqual(n, last, "window shrank at page \(page)")
            last = n
        }
    }

    func testWindowSaturatesAtTheTranscriptLengthAndNeverOverruns() {
        let m = msgs(40)
        let huge = 10_000
        XCTAssertEqual(ChatTranscriptView.windowCount(m, extra: huge), m.count,
                       "the window can never exceed what exists")
        XCTAssertEqual(ChatTranscriptView.hiddenHistoryCount(messages: m, showAll: false,
                                                             extra: huge), 0)
        XCTAssertEqual(ChatTranscriptView.displayedMessages(messages: m, showAll: false,
                                                            extra: huge).count, m.count)
    }

    /// Paging must reach the whole transcript in finite steps -- otherwise
    /// "infinite scroll" quietly bottoms out somewhere above the first message
    /// and the reader can never get back to the start.
    func testPagingEventuallyReachesTheOldestMessage() {
        let m = msgs(500, text: String(repeating: "a longer body ", count: 20))
        var extra = 0
        var guardCount = 0
        while ChatTranscriptView.hiddenHistoryCount(messages: m, showAll: false,
                                                    extra: extra) > 0 {
            extra += ChatTranscriptView.historyPageSize
            guardCount += 1
            XCTAssertLessThan(guardCount, 100, "paging failed to converge")
        }
        XCTAssertEqual(ChatTranscriptView.displayedMessages(messages: m, showAll: false,
                                                            extra: extra).first?.text,
                       m.first?.text, "the oldest message is reachable by paging")
    }

    /// Heavy rows still get the budget on the FIRST window: infinite scroll
    /// widens what the reader asks for, it does not lift the opening clamp
    /// that the layout-cost measurements set.
    func testTheFirstWindowStillHonoursTheLayoutBudget() {
        let heavy = (0..<60).map { i in
            CommandemChat.ChatMessage(role: "assistant",
                                      text: String(repeating: "line \(i)\n", count: 400))
        }
        let shown = ChatTranscriptView.displayedMessages(messages: heavy, showAll: false).count
        XCTAssertLessThan(shown, heavy.count,
                          "the opening window must still be budget-clamped for heavy rows")
    }

    func testShowAllStillOverridesEverything() {
        let m = msgs(300)
        XCTAssertEqual(ChatTranscriptView.hiddenHistoryCount(messages: m, showAll: true,
                                                             extra: 0), 0)
        XCTAssertEqual(ChatTranscriptView.displayedMessages(messages: m, showAll: true).count,
                       m.count)
    }
}
