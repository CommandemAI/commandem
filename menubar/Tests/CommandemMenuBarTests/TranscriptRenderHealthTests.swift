import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class TranscriptRenderHealthTests: XCTestCase {
    func testFixtureSendAndPaneRemountKeepNonemptyDocument() throws {
        let suite = "render-health-" + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suite)
        }
        typealias Message = CommandemChat.ChatMessage
        let initial = [Message(role: "assistant", text: "Existing fixture answer")]
        let sent = initial + [Message(role: "user", text: "Fixture send")]
        let replied = sent + [Message(role: "assistant", text: "Fixture reply")]
        func root(_ messages: [Message], _ pane: String) -> some View {
            AppKitTranscriptView(messages: messages,
                presentationIdentity: .init(project: "Fixture", provider: "claude",
                    selection: .fresh, reloadNonce: 0, paneKey: pane),
                fontSizeName: "100", fontDesignName: "System", newMarker: nil, windowBase: 60)
                .id(pane).defaultAppStorage(defaults)
        }
        let hosting = NSHostingView(rootView: root(initial, "first"))
        hosting.frame = NSRect(x: 0, y: 0, width: 700, height: 500)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = hosting
        defer { window.contentView = nil; window.close() }
        func textView(_ view: NSView) -> NSTextView? {
            if let text = view as? NSTextView { return text }
            return view.subviews.lazy.compactMap { textView($0) }.first
        }
        for (messages, pane) in [(initial, "first"), (sent, "first"),
                                  (replied, "first"), (replied, "second")] {
            hosting.rootView = root(messages, pane)
            hosting.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            hosting.layoutSubtreeIfNeeded()
            let text = try XCTUnwrap(textView(hosting))
            XCTAssertGreaterThan(text.textStorage?.length ?? 0, 0)
            XCTAssertTrue(text.string.contains(messages.last!.text), text.string.debugDescription)
        }
    }

    func testDiscriminatesEmptyMissingAndOutsideFromHealthyDocument() {
        let rect = NSRect(x: 0, y: 0, width: 600, height: 400)
        func cause(_ count: Int, _ chars: Int?, _ document: NSRect?, _ viewport: NSRect) -> String? {
            AppKitTranscriptView.emptyRenderCause(messageCount: count, characters: chars,
                                                  document: document, viewport: viewport)
        }
        XCTAssertNil(cause(1, 12, rect, rect))
        XCTAssertNil(cause(0, 0, rect, rect))
        XCTAssertNil(cause(1, 0, rect, .zero))
        XCTAssertEqual(cause(1, nil, nil, rect), "missing-document")
        XCTAssertEqual(cause(1, 0, rect, rect), "empty-storage")
        XCTAssertEqual(cause(1, 12, .zero, rect), "zero-document-height")
        XCTAssertEqual(cause(1, 12, rect, rect.offsetBy(dx: 0, dy: 500)), "viewport-outside-document")
    }

    func testBreadcrumbDeduplicatesAndRearmsAfterRecovery() {
        let old = AppKitTranscriptView.treatWindowAsVisibleForTests
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = old }
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 600, height: 400))
        let text = NSTextView(frame: NSRect(x: 0, y: 0, width: 600, height: 400))
        scroll.documentView = text
        let c = AppKitTranscriptView.Coordinator()
        c.messages = [.init(role: "assistant", text: "fixture")]
        var lines: [String] = []
        c.renderHealthSink = { lines.append($0) }
        c.checkRenderedDocument(scroll, phase: "fixture")
        c.checkRenderedDocument(scroll, phase: "fixture")
        XCTAssertEqual(lines.count, 1)
        XCTAssertTrue(lines.first?.contains("cause=empty-storage") == true)
        XCTAssertTrue(lines.first?.contains("msgs=1 chars=0") == true)
        text.string = "fixture"
        c.checkRenderedDocument(scroll, phase: "recovery")
        text.string = ""
        c.checkRenderedDocument(scroll, phase: "fixture")
        XCTAssertEqual(lines.count, 2)
        c.messages = []
        c.checkRenderedDocument(scroll, phase: "empty-chat")
        XCTAssertEqual(lines.count, 2)
    }
    /// Owner report 2026-11-19: a blank chat pane while a turn ran. The log
    /// showed document 10570 pt tall and the viewport at y 15174. The detector
    /// must move the viewport back onto the document, not only report it.
    func testViewportPastTheShrunkDocumentIsHealed() {
        let old = AppKitTranscriptView.treatWindowAsVisibleForTests
        AppKitTranscriptView.treatWindowAsVisibleForTests = true
        defer { AppKitTranscriptView.treatWindowAsVisibleForTests = old }
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 600, height: 400))
        let text = NSTextView(frame: NSRect(x: 0, y: 0, width: 600, height: 3000))
        text.isVerticallyResizable = false
        text.string = String(repeating: "line\n", count: 40)
        scroll.documentView = text
        let c = AppKitTranscriptView.Coordinator()
        c.messages = [.init(role: "assistant", text: "fixture")]
        var lines: [String] = []
        c.renderHealthSink = { lines.append($0) }
        // The document shrank, then the update restored the reader's old raw
        // origin with NSClipView.scroll(to:), which does not clamp.
        text.setFrameSize(NSSize(width: 600, height: 1000))
        scroll.contentView.scroll(to: NSPoint(x: 0, y: 2500))
        XCTAssertFalse(text.bounds.intersects(scroll.contentView.bounds), "fixture must start outside")
        c.checkRenderedDocument(scroll, phase: "scroll")
        XCTAssertTrue(text.bounds.intersects(scroll.contentView.bounds),
                      "viewport left past the document: \(scroll.contentView.bounds)")
        XCTAssertEqual(scroll.contentView.bounds.maxY, 1000, accuracy: 1, "lands on the last screen")
        XCTAssertTrue(lines.first?.contains("RENDER-HEALED") == true, lines.debugDescription)
    }
}
