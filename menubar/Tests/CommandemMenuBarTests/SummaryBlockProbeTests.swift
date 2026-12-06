import AppKit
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
        XCTAssertFalse(doc.string.contains("A detailed point"), "a collapsed summary hides its body")
        let s = doc.string
        XCTAssertTrue(s.contains("Context carried from a previous session"),
                      "labeled as chrome")
        XCTAssertTrue(s.contains("Show summary"), "expandable in place")
    }

    func testExpandedSummaryCapsRenderingStillWithoutUserBubble() {
        let m = CommandemChat.ChatMessage(role: "user", text: summary() + "Omitted end")
        let policy = TranscriptDoc.ActionPolicy(canRetry: false,
                                                expanded: [m.id], expandedTools: [])
        let doc = TranscriptDoc.build([m], style: style, newMarker: nil, policy: policy)
        var hasUserBubble = false
        doc.enumerateAttribute(TranscriptDoc.bubbleAttr,
                               in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let b = v as? BubbleDecoration, b.isUser { hasUserBubble = true }
        }
        XCTAssertFalse(hasUserBubble)
        XCTAssertTrue(doc.string.contains("Show less"), "collapse affordance when expanded")
        XCTAssertGreaterThan(doc.length, 2000)
        XCTAssertLessThan(doc.length, DisplaySlice.rowCap + 200)
        XCTAssertFalse(doc.string.contains("Omitted end"))
        XCTAssertTrue(doc.string.contains("More summary text"))
    }

    @MainActor
    func testExpandedSummaryDarkSnapshot() throws {
        var dark = style
        dark.dark = true
        let prefix = "This session is being continued from a previous conversation.\n\n"
        let body = "## Five-minute review\n\nWe completed **the first review**.\n\n- Confirm the schedule."
        let message = CommandemChat.ChatMessage(role: "user", text: prefix + body)
        let policy = TranscriptDoc.ActionPolicy(canRetry: false, expanded: [message.id], expandedTools: [])
        let doc = TranscriptDoc.build([message], style: dark, newMarker: nil, policy: policy)
        XCTAssertFalse(doc.string.contains("##"))
        XCTAssertFalse(doc.string.contains("**"))
        let heading = (doc.string as NSString).range(of: "Five-minute review")
        XCTAssertNotEqual(heading.location, NSNotFound)
        if heading.location == NSNotFound { return }
        XCTAssertEqual(doc.attribute(.foregroundColor, at: heading.location, effectiveRange: nil) as? NSColor,
                       .secondaryLabelColor)
        XCTAssertNotNil(doc.attribute(TranscriptDoc.carriedSummaryBackgroundAttr,
                                      at: heading.location, effectiveRange: nil))

        let storage = NSTextStorage(attributedString: doc)
        let layout = BubbleLayoutManager()
        let container = TranscriptBubbleTextContainer(size: NSSize(width: 560, height: 240))
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)
        let view = NSTextView(frame: NSRect(x: 0, y: 0, width: 560, height: 240), textContainer: container)
        view.appearance = NSAppearance(named: .darkAqua)
        view.drawsBackground = true
        view.backgroundColor = NSColor(srgbRed: 0.07, green: 0.08, blue: 0.11, alpha: 1)
        view.isEditable = false
        layout.ensureLayout(for: container)
        let bitmap = try XCTUnwrap(view.bitmapImageRepForCachingDisplay(in: view.bounds))
        view.cacheDisplay(in: view.bounds, to: bitmap)
        let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
        XCTAssertGreaterThan(png.count, 1000)
        if let path = ProcessInfo.processInfo.environment["COMMANDEM_CARRIED_SUMMARY_SNAPSHOT_DIR"] {
            try png.write(to: URL(fileURLWithPath: path).appendingPathComponent("carried-summary-dark.png"))
        }
    }
}
