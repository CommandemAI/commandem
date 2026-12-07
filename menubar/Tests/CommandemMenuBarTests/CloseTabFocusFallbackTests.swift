import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class CloseTabFocusFallbackTests: XCTestCase {
    private final class Window: NSWindow {
        var nativeCloses = 0
        override var canBecomeKey: Bool { true }
        override func performClose(_ sender: Any?) { nativeCloses += 1 }
    }

    private final class Driver: ObservableObject {
        let project = "close-fixture-" + UUID().uuidString
        @Published var left = ChatTabState().adding().state.adding().state
        @Published var right = ChatTabState().adding().state
        var calls = [false: 0, true: 0]
        func close(_ secondary: Bool) {
            calls[secondary, default: 0] += 1
            if secondary { right = right.closing(right.selected) }
            else { left = left.closing(left.selected) }
        }
    }

    private struct Fixture: View {
        @ObservedObject var driver: Driver
        var body: some View {
            HStack(spacing: 0) {
                pane(false, selected: driver.left.selected)
                pane(true, selected: driver.right.selected)
            }
        }
        private func pane(_ secondary: Bool, selected: Int) -> some View {
            Text("Fixture tab \(selected)").frame(width: 400, height: 400)
                .background(PaneMarker(id: FindShortcutController.Pane
                    .project(driver.project, secondary: secondary).markerID))
                .background(CloseTabTarget(paneKey: ChatRegistry.storageKey(
                    for: driver.project, secondary: secondary)) { driver.close(secondary) })
        }
    }

    private var windows: [Window] = []
    private var cleanup: [() -> Void] = []
    private var priorSoak: String?

    override func setUp() {
        super.setUp()
        priorSoak = ProcessInfo.processInfo.environment["COMMANDEM_SOAK"]
        setenv("COMMANDEM_SOAK", "1", 1)
    }

    override func tearDown() {
        for window in windows {
            var stack = window.contentView.map { [$0] } ?? []
            var stopped = 0
            while let view = stack.popLast() {
                if let indicator = view as? NSProgressIndicator { indicator.stopAnimation(nil); stopped += 1 }
                stack.append(contentsOf: view.subviews)
            }
            if stopped > 0 { print("gesture fixture cleanup: stopped \(stopped) owned indicators") }
            if let sheet = window.attachedSheet { window.endSheet(sheet); sheet.orderOut(nil) }
            window.orderOut(nil)
            window.contentView = nil
            window.close()
        }
        windows = []
        cleanup.reversed().forEach { $0() }
        cleanup = []
        if let priorSoak { setenv("COMMANDEM_SOAK", priorSoak, 1) }
        else { unsetenv("COMMANDEM_SOAK") }
        super.tearDown()
    }

    private func settle(_ window: NSWindow) {
        window.contentView?.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.04))
        window.contentView?.layoutSubtreeIfNeeded()
    }

    private func mount<V: View>(_ view: V, registered: Bool = true) throws -> Window {
        _ = NSApplication.shared
        let window = Window(contentRect: NSRect(x: -10000, y: -10000, width: 800, height: 400),
                            styleMask: [.titled, .closable], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.animationBehavior = .none
        let host = NSHostingView(rootView: view)
        host.frame = NSRect(x: 0, y: 0, width: 800, height: 400)
        window.contentView = host
        windows.append(window)
        if registered { MainWindowRegistry.shared.add(window) }
        window.orderFront(nil)
        settle(window)
        XCTAssertTrue(window.isVisible, "off-screen native fixture must be mounted")
        return window
    }

    private func click(_ point: NSPoint, in window: NSWindow) throws {
        let event = try XCTUnwrap(NSEvent.mouseEvent(with: .leftMouseDown, location: point,
            modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
            windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1, pressure: 1))
        XCTAssertNotNil(FindShortcutController.shared.handle(event, in: window))
    }

    private func key(_ window: NSWindow, flags: NSEvent.ModifierFlags = .command) throws -> NSEvent {
        try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: flags,
            timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: window.windowNumber,
            context: nil, characters: "w", charactersIgnoringModifiers: "w", isARepeat: false, keyCode: 13))
    }

    private func focusEditableField(in window: NSWindow, at point: NSPoint, paneID: String) throws -> NSTextField {
        let content = try XCTUnwrap(window.contentView)
        let field = NSTextField(frame: NSRect(x: point.x - 90, y: point.y - 12, width: 180, height: 24))
        field.stringValue = "Synthetic unsent draft"
        content.addSubview(field)
        XCTAssertTrue(window.makeFirstResponder(field), "the actual native text field must receive focus")
        let responder = try XCTUnwrap(window.firstResponder as? NSView)
        let frame = responder.convert(responder.bounds, to: nil)
        XCTAssertTrue(NSRect(x: 0, y: 0, width: 400, height: 400)
            .contains(NSPoint(x: frame.midX, y: frame.midY)),
            "delivery control: current responder must be inside the primary pane")
        let matching = PaneMarkerNSView.all(in: content).filter {
            $0.convert($0.bounds, to: nil).contains(NSPoint(x: frame.midX, y: frame.midY))
        }
        guard matching.count == 1, matching[0].paneID == paneID else {
            XCTFail("INVALID delivery: actual first responder must resolve the expected primary marker")
            throw NSError(domain: "fixture.focus-admission", code: 1)
        }
        return field
    }

    func testOutsidePaneClickFallsBackToFocusedChatTab() throws {
        let driver = Driver()
        let window = try mount(Fixture(driver: driver))
        let field = try focusEditableField(in: window, at: NSPoint(x: 200, y: 200),
            paneID: FindShortcutController.Pane.project(driver.project, secondary: false).markerID)
        let beforeRight = driver.right
        let admittedResponder = try XCTUnwrap(window.firstResponder)
        // Native title-bar/toolbar clicks can be outside both content markers.
        // Feed the real local handler; no global event or owner window is used.
        try click(NSPoint(x: 200, y: 420), in: window)
        guard window.firstResponder === admittedResponder else {
            XCTFail("INVALID delivery: synthetic recording must retain the admitted responder")
            throw NSError(domain: "fixture.focus-retention", code: 1)
        }
        let markers = PaneMarkerNSView.all(in: try XCTUnwrap(window.contentView))
        XCTAssertEqual(markers.count, 2)
        XCTAssertFalse(markers.contains { $0.convert($0.bounds, to: nil).contains(NSPoint(x: 200, y: 420)) })
        XCTAssertNil(FindShortcutController.shared.handle(try key(window), in: window))
        XCTAssertEqual(driver.calls[false], 1, "an out-of-pane click must not discard the valid focused tab")
        XCTAssertEqual(driver.calls[true], 0)
        XCTAssertEqual(driver.right, beforeRight)
        XCTAssertEqual(window.nativeCloses, 0, "the window must stay open while a focused chat tab can close")
        XCTAssertEqual(field.stringValue, "Synthetic unsent draft")
    }

    func testKeyboardFocusWinsOverEarlierPaneClick() throws {
        let driver = Driver()
        let window = try mount(Fixture(driver: driver))
        _ = try focusEditableField(in: window, at: NSPoint(x: 200, y: 200),
            paneID: FindShortcutController.Pane.project(driver.project, secondary: false).markerID)
        let beforeRight = driver.right
        try click(NSPoint(x: 600, y: 200), in: window)
        XCTAssertNil(FindShortcutController.shared.handle(try key(window), in: window))
        XCTAssertEqual(driver.calls[false], 1, "focus in the primary pane outranks an earlier click in the other")
        XCTAssertEqual(driver.calls[true], 0)
        XCTAssertEqual(driver.right, beforeRight)
        XCTAssertEqual(window.nativeCloses, 0)
    }

}
