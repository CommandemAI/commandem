import AppKit
import XCTest
@testable import CommandemMenuBar

/// Trigger: Mission 67.114, owner report: after a click on a toolbar button a blue focus ring stays on the
/// new-chat ("+") button of the chat tab strip.
/// Mechanism: the strip's icon buttons are plain NSButtons. An NSButton accepts first responder and draws the
/// default focus ring, and a first-responder reset (a closed popover or sheet, a window that becomes key again)
/// lands on the first key view in the loop, which is the "+" button. These are pointer controls with their own
/// menu command, so they must not take focus or draw a ring.
/// Checked in process with a window that can never become key: no activation, no desktop focus.
@MainActor
final class ChatTabBarFocusTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }

    private func mounted() -> (ChatTabBarContainerView, NSWindow) {
        _ = NSApplication.shared
        let container = ChatTabBarContainerView()
        let content = NSView(frame: NSRect(x: 0, y: 0, width: 600, height: 48))
        let window = OffscreenWindow(contentRect: content.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        container.frame = content.bounds
        content.addSubview(container)
        window.contentView = content
        container.layoutSubtreeIfNeeded()
        return (container, window)
    }

    func testNewChatButtonNeverTakesFocusOrDrawsARing() {
        let (container, window) = mounted()
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        let add = container.addButtonForTesting, search = container.overflowButtonForTesting
        for (name, button) in [("new chat", add), ("search tabs", search)] {
            XCTAssertEqual(button.focusRingType, .none, "\(name): no focus ring")
            XCTAssertFalse(button.acceptsFirstResponder, "\(name): does not accept first responder")
            XCTAssertFalse(button.canBecomeKeyView, "\(name): is not in the key-view loop")
        }
    }

    func testButtonsStillClickAndFireTheirAction() {
        let (container, window) = mounted()
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        var added = 0
        container.apply(items: [ChatTabStrip.Item(id: 1, title: "One", agent: "claude", busy: false)], selected: 1,
                        paneKey: "focus-test", accent: .systemBlue, style: .underline, dark: false, canStartDrag: false,
                        onSelect: { _ in }, onClose: { _ in }, onAdd: { added += 1 }, closable: { _ in true },
                        onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
        container.addButtonForTesting.performClick(nil)
        XCTAssertEqual(added, 1, "refusing focus does not stop the click")
    }
}
