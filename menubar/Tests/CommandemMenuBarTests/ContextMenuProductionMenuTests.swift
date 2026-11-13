import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// U1's production RED requests the actual mounted native text view menu.
/// It never dispatches an event or begins NSMenu tracking, and identifies
/// native Copy by responder selector rather than an undocumented localized label.
@MainActor
final class ContextMenuProductionMenuTests: XCTestCase {
    private final class FixtureWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ rect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: rect.size)
        }
    }

    private func textView(in view: NSView) -> NSTextView? {
        if let text = view as? NSTextView { return text }
        return view.subviews.lazy.compactMap { self.textView(in: $0) }.first
    }

    private func withTranscript(_ body: (NSTextView, UserDefaults) throws -> Void) throws {
        let _ = NSApplication.shared
        let suite = "context-menu-production-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = prior
            defaults.removePersistentDomain(forName: suite)
        }
        let host = NSHostingView(rootView:
            TranscriptDocView(messages: [.init(role: "assistant", text: "synthetic selected body")],
                              fontSizeName: "100", fontDesignName: "System", newMarker: nil)
                .frame(width: 640, height: 300).defaultAppStorage(defaults))
        host.frame = NSRect(x: 0, y: 0, width: 640, height: 300)
        let window = FixtureWindow(contentRect: host.frame, styleMask: .borderless,
                                   backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = host
        window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.15))
        let text = try XCTUnwrap(textView(in: host), "must mount the production TranscriptDocView")
        XCTAssertFalse(window.isKeyWindow)
        XCTAssertFalse(window.isMainWindow)
        XCTAssertNotNil(text.delegate, "the actual production coordinator must receive the request")
        try body(text, defaults)
    }

    private func requestMenu(_ view: NSTextView) throws -> NSMenu {
        let layout = try XCTUnwrap(view.layoutManager)
        let container = try XCTUnwrap(view.textContainer)
        layout.ensureLayout(for: container)
        let glyphs = layout.glyphRange(forCharacterRange: view.selectedRange(), actualCharacterRange: nil)
        let selectedRect = layout.boundingRect(forGlyphRange: glyphs, in: container)
        let point = view.convert(NSPoint(x: view.textContainerOrigin.x + selectedRect.midX,
                                         y: view.textContainerOrigin.y + selectedRect.midY), to: nil)
        let event = try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown,
            location: point, modifierFlags: [], timestamp: 0,
            windowNumber: try XCTUnwrap(view.window).windowNumber, context: nil,
            eventNumber: 1, clickCount: 1, pressure: 1))
        // Construction through the actual production native override/super
        // chain. No event is posted or sent and no popup is opened.
        return try XCTUnwrap(view.menu(for: event), "INSTRUMENT_INVALID: native menu construction returned nil")
    }

    func testMountedTranscriptSelectionMenuIncludesGlobalAppearanceWithoutReplacingNativeItems() throws {
        try withTranscript { view, _ in
            let selection = (view.string as NSString).range(of: "selected")
            XCTAssertNotEqual(selection.location, NSNotFound, "production fixture must deliver its message")
            view.setSelectedRange(selection)
            let before = view.string
            let result = try requestMenu(view)
            XCTAssertTrue(result.items.contains { $0.action == #selector(NSText.copy(_:)) },
                          "the native selection Copy responder command must survive app augmentation")
            XCTAssertEqual(view.selectedRange(), selection, "menu construction preserves the exact selected range")
            XCTAssertEqual(view.string, before)
            XCTAssertNotNil(result.items.first { $0.title == "Appearance (All Chats)" }?.submenu,
                            "U1 must expose existing global appearance on the native transcript selection target")
        }
    }

    func testNativeSelectedTextWriteUsesOnlySelectionAndLeavesDocumentUnchanged() throws {
        try withTranscript { view, _ in
            let selected = (view.string as NSString).range(of: "selected")
            XCTAssertNotEqual(selected.location, NSNotFound)
            view.setSelectedRange(selected)
            let before = view.string
            let clipboard = NSPasteboard.withUniqueName()
            defer { clipboard.releaseGlobally() }
            // Ask the native view for its supported formats. The finite R2
            // diagnostic proved that this SDK's actual and vanilla views do
            // not advertise .string, so forcing that type is not a copy oracle.
            let formats = view.writablePasteboardTypes
            XCTAssertFalse(formats.isEmpty, "native selected-copy formats must be advertised")
            XCTAssertTrue(view.writeSelection(to: clipboard, types: formats))
            let objects = clipboard.readObjects(forClasses: [NSAttributedString.self], options: nil)
            XCTAssertEqual(objects?.count, 1, "selected copy must yield exactly one native text object")
            let copied = try XCTUnwrap(objects?.first as? NSAttributedString)
            XCTAssertEqual(copied.string, "selected")
            XCTAssertNotEqual(copied.string, before,
                              "opposite control distinguishes selected-text copy from whole-message copy")
            XCTAssertEqual(view.string, before)
            XCTAssertEqual(view.selectedRange(), selected)
        }
    }
}
