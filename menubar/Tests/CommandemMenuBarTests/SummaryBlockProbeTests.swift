import XCTest
@testable import CommandemMenuBar

// A resume-injected context summary is plumbing, not a user turn. Rendered as
// an ordinary user bubble it filled the pane with white-on-solid-blue -- "a
// giant unreadable block of blue text" (owner, 2026-08-26). It must render as
// a compact GRAY meta note with NO bubble.
final class SummaryBlockTests: XCTestCase {
    private let style = TranscriptDoc.Style(bodySize: 13, designName: "System")

    private func summary(_ n: Int = 300) -> String {
        "This session is being continued from a previous conversation that ran "
            + "out of context. The summary below covers the earlier portion.\n\n"
            + String(repeating: "A detailed point about the work. ", count: n)
    }

    func testCarriedSummaryDetection() {
        XCTAssertTrue(TranscriptDoc.isCarriedSummary(summary()))
        XCTAssertTrue(TranscriptDoc.isCarriedSummary("  \n" + summary()))
        XCTAssertFalse(TranscriptDoc.isCarriedSummary("please continue the previous work"))
        XCTAssertFalse(TranscriptDoc.isCarriedSummary("This session rocks"))
    }

    func testSummaryRendersAsGrayNoteNotBlueBubble() {
        let m = CommandemChat.ChatMessage(role: "user", text: summary())
        let doc = TranscriptDoc.build([m], style: style, newMarker: nil)
        // No user bubble decoration anywhere (that was the solid-blue fill).
        var hasUserBubble = false
        doc.enumerateAttribute(TranscriptDoc.bubbleAttr,
                               in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let b = v as? BubbleDecoration, b.isUser { hasUserBubble = true }
        }
        XCTAssertFalse(hasUserBubble, "a carried summary must not render as a user bubble")
        // Collapsed by default: the doc is far shorter than the input.
        XCTAssertLessThan(doc.length, 1200, "collapsed to a short preview")
        let s = doc.string
        XCTAssertTrue(s.contains("Context carried from a previous session"),
                      "labeled as chrome")
        XCTAssertTrue(s.contains("Show full summary"), "expandable in place")
    }

    func testExpandedSummaryShowsFullTextStillNoBubble() {
        let m = CommandemChat.ChatMessage(role: "user", text: summary())
        let policy = TranscriptDoc.ActionPolicy(canRetry: false, canRegenerate: false,
                                                expanded: [m.id], expandedTools: [])
        let doc = TranscriptDoc.build([m], style: style, newMarker: nil, policy: policy)
        var hasUserBubble = false
        doc.enumerateAttribute(TranscriptDoc.bubbleAttr,
                               in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let b = v as? BubbleDecoration, b.isUser { hasUserBubble = true }
        }
        XCTAssertFalse(hasUserBubble)
        XCTAssertTrue(doc.string.contains("Show less"), "collapse affordance when expanded")
        XCTAssertGreaterThan(doc.length, 2000, "the full summary is shown when expanded")
    }
}
