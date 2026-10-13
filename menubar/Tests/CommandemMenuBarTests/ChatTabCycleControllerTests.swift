import AppKit
import XCTest
@testable import CommandemMenuBar

/// Owner bug (2026-10-13): Option+Tab created a NEW chat tab instead of
/// cycling. `ChatTabCycleController` converts the previous/next chat-tab
/// shortcut to a raw NSEvent local monitor (the same pattern already proven
/// for Cmd+F/Ctrl+Tab/Cmd+W -- see FindShortcutController/
/// ProjectSwitcherController/CloseTabShortcutTests, whose `mount`/`key`
/// pattern this mirrors) so the keystroke is consumed BEFORE either the
/// unreliable SwiftUI CommandGroup match or the composer's own competing
/// AppKit `insertTabIgnoringFieldEditor:` binding gets a chance to run.
///
/// RED/GREEN evidence for the fix itself (not just this pin): two standalone,
/// non-SwiftPM AppKit/SwiftUI reproductions of the exact shipped
/// `CommandGroup(replacing: .newItem)` structure -- driving a REAL NSEvent
/// through `NSApp.sendEvent` against the real composer NSTextView -- showed
/// Option+Tab resolving to `doCommand(by: insertTabIgnoringFieldEditor:)`
/// (confirmed via an `NSTextView` subclass recording the selector AppKit
/// actually invoked), never anything related to "New Chat Tab", whenever the
/// CommandGroup's key-equivalent match did not intercept the key first. That
/// is the RED state this pins against: before this controller existed,
/// nothing in the production code path stopped Option+Tab from being
/// swallowed by the composer's own text-editing command. These tests are
/// GREEN only because `ChatTabCycleController` now intercepts the key before
/// any responder (menu or text view) sees it at all.
@MainActor
final class ChatTabCycleControllerTests: XCTestCase {
    private typealias C = ChatTabCycleController

    private final class Window: NSWindow {
        override var canBecomeKey: Bool { true }
    }

    private var windows: [Window] = []

    override func tearDown() {
        for window in windows { window.orderOut(nil); window.contentView = nil; window.close() }
        windows = []
        super.tearDown()
    }

    private func mount() throws -> Window {
        _ = NSApplication.shared
        let window = Window(contentRect: NSRect(x: -10000, y: -10000, width: 400, height: 300),
                            styleMask: [.titled, .closable], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = NSView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        windows.append(window)
        window.orderFront(nil)
        return window
    }

    private func key(_ window: NSWindow, flags: NSEvent.ModifierFlags,
                      characters: String = "\t", keyCode: UInt16 = 48) throws -> NSEvent {
        try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: flags,
            timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: window.windowNumber,
            context: nil, characters: characters, charactersIgnoringModifiers: characters,
            isARepeat: false, keyCode: keyCode))
    }

    // MARK: pure matching

    func testDirectionMatchesOptionTabAndOptionShiftTabOnly() throws {
        let window = try mount()
        XCTAssertEqual(C.direction(for: try key(window, flags: [.option])), 1)
        XCTAssertEqual(C.direction(for: try key(window, flags: [.option, .shift])), -1)
        XCTAssertNil(C.direction(for: try key(window, flags: [])), "plain Tab must stay ordinary focus/text navigation")
        XCTAssertNil(C.direction(for: try key(window, flags: .command)), "Cmd+Tab is not ours")
        XCTAssertNil(C.direction(for: try key(window, flags: [.option, .command])), "an extra modifier must not match")
        XCTAssertNil(C.direction(for: try key(window, flags: [.option], characters: "t", keyCode: 17)),
                     "Option+T is not Option+Tab")
    }

    // MARK: handle(_:in:) -- the regression itself

    func testOptionTabSwallowsAndDispatchesNextNeverNewChatTab() throws {
        let window = try mount()
        let model = CommandemModel()
        C.shared.start(model: model)
        XCTAssertNil(C.shared.handle(try key(window, flags: [.option]), in: window),
                     "Option+Tab must be swallowed, never left to fall through to the composer")
        XCTAssertEqual(model.pendingWindowCommand, "chatTab:next")
        XCTAssertNotEqual(model.pendingWindowCommand, "newChatTab",
                          "the exact reported bug: Option+Tab must never behave like Cmd+T")
    }

    func testOptionShiftTabDispatchesPrevious() throws {
        let window = try mount()
        let model = CommandemModel()
        C.shared.start(model: model)
        XCTAssertNil(C.shared.handle(try key(window, flags: [.option, .shift]), in: window))
        XCTAssertEqual(model.pendingWindowCommand, "chatTab:prev")
    }

    func testPlainTabAndUnrelatedChordsPassThroughUntouched() throws {
        let window = try mount()
        let model = CommandemModel()
        C.shared.start(model: model)
        model.pendingWindowCommand = nil
        XCTAssertNotNil(C.shared.handle(try key(window, flags: []), in: window),
                        "plain Tab must still reach the focused view's own key-view/text handling")
        XCTAssertNil(model.pendingWindowCommand)
        XCTAssertNotNil(C.shared.handle(try key(window, flags: .command), in: window))
        XCTAssertNil(model.pendingWindowCommand)
    }

    func testAttachedSheetDefersToItsOwnTabHandling() throws {
        let window = try mount()
        let sheet = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 200, height: 150),
                             styleMask: [.titled], backing: .buffered, defer: false)
        sheet.isReleasedWhenClosed = false
        window.beginSheet(sheet)
        defer { window.endSheet(sheet); sheet.orderOut(nil); sheet.close() }
        let model = CommandemModel()
        C.shared.start(model: model)
        XCTAssertNotNil(C.shared.handle(try key(window, flags: [.option]), in: window),
                        "a modal sheet's own Tab handling must not be swallowed by this app-wide monitor")
        XCTAssertNil(model.pendingWindowCommand)
    }
}
