import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Cmd-1..9 (and the other tab shortcuts) act on the keyboard-focused pane,
/// else the last-clicked pane. Owner report 2026-12-06: focus in the RIGHT
/// pane, Cmd-1 changed the LEFT pane. Model layer plus an off-screen window
/// (orderFront only, never key, no NSApp.activate).
@MainActor
final class PaneShortcutTargetTests: XCTestCase {
    private final class Window: NSWindow { override var canBecomeKey: Bool { true } }

    private struct Fixture: View {
        let project: String
        var body: some View {
            HStack(spacing: 0) {
                Color.clear.frame(width: 400, height: 400)
                    .background(PaneMarker(id: FindShortcutController.Pane.project(project, secondary: false).markerID))
                Color.clear.frame(width: 400, height: 400)
                    .background(PaneMarker(id: FindShortcutController.Pane.project(project, secondary: true).markerID))
            }
        }
    }

    private var project = ""
    private var window: Window!
    private var suite: UserDefaults!
    private var suiteName = ""
    private var priorOverride: UserDefaults?
    private var registry: ChatRegistry!

    override func setUp() {
        super.setUp()
        project = "pane-shortcut-" + UUID().uuidString
        suiteName = "pane-shortcut-tests-" + UUID().uuidString
        suite = ScratchDefaults(suiteName: suiteName)
        priorOverride = TestPrefsOverride.active
        TestPrefsOverride.active = suite
        registry = ChatRegistry.shared
        _ = NSApplication.shared
        window = Window(contentRect: NSRect(x: -10000, y: -10000, width: 800, height: 400),
                        styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.animationBehavior = .none
        let host = NSHostingView(rootView: Fixture(project: project))
        host.frame = NSRect(x: 0, y: 0, width: 800, height: 400)
        window.contentView = host
        window.orderFront(nil)
        window.contentView?.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.04))
        window.contentView?.layoutSubtreeIfNeeded()
        // Distinct from what Cmd-1 selects, so a change is observable.
        registry.viewState(for: project, secondary: false).tab = .files
        registry.viewState(for: project, secondary: true).tab = .files
    }

    override func tearDown() {
        window.orderOut(nil)
        window.contentView = nil
        window.close()
        TestPrefsOverride.active = priorOverride
        UserDefaults.standard.removePersistentDomain(forName: suiteName)
        super.tearDown()
    }

    private func focusField(atX x: CGFloat) throws {
        let content = try XCTUnwrap(window.contentView)
        let field = NSTextField(frame: NSRect(x: x - 90, y: 188, width: 180, height: 24))
        content.addSubview(field)
        XCTAssertTrue(window.makeFirstResponder(field), "delivery control: the field must take focus")
    }

    private func click(atX x: CGFloat) throws {
        let event = try XCTUnwrap(NSEvent.mouseEvent(with: .leftMouseDown, location: NSPoint(x: x, y: 200),
            modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
            windowNumber: window.windowNumber, context: nil, eventNumber: 1, clickCount: 1, pressure: 1))
        XCTAssertNotNil(FindShortcutController.shared.handle(event, in: window))
    }

    private func tab(secondary: Bool) -> ProjectDetailView.Tab {
        registry.viewState(for: project, secondary: secondary).tab
    }

    private func cmd1() -> Bool {
        PaneShortcutTarget.selectToolbarButton(1, in: window, fallbackProject: project, registry: registry)
    }

    private func expectedFirstTab() throws -> ProjectDetailView.Tab {
        // What Cmd-1 opens, from the same table the shortcut reads.
        switch try XCTUnwrap(ToolbarShortcuts.buttonTarget(index: 1, hiddenRaw: "", orderRaw: "")) {
        case .tab(let t): return t
        case .section(let s):
            return try XCTUnwrap(ProjectSectionNav.target(for: s, project: project, hiddenRaw: "")).projectTab
        }
    }

    func testCmd1WithFocusInRightPaneSelectsRightAndLeavesLeft() throws {
        let want = try expectedFirstTab()
        XCTAssertNotEqual(want, .files, "fixture control: Cmd-1 must change the tab")
        try focusField(atX: 600)
        XCTAssertTrue(cmd1())
        XCTAssertEqual(tab(secondary: true), want)
        XCTAssertEqual(tab(secondary: false), .files, "the left pane must not change")
    }

    func testFocusInRightPaneBeatsEarlierClickInLeftPane() throws {
        let want = try expectedFirstTab()
        try focusField(atX: 600)
        try click(atX: 200)
        XCTAssertTrue(cmd1())
        XCTAssertEqual(tab(secondary: true), want)
        XCTAssertEqual(tab(secondary: false), .files)
    }

    func testNoFocusFallsBackToLastClickedPane() throws {
        let want = try expectedFirstTab()
        XCTAssertTrue(window.makeFirstResponder(nil))
        try click(atX: 600)
        XCTAssertTrue(cmd1())
        XCTAssertEqual(tab(secondary: true), want)
        XCTAssertEqual(tab(secondary: false), .files)
        try click(atX: 200)
        registry.viewState(for: project, secondary: true).tab = .files
        XCTAssertTrue(cmd1())
        XCTAssertEqual(tab(secondary: false), want)
        XCTAssertEqual(tab(secondary: true), .files)
    }
}
