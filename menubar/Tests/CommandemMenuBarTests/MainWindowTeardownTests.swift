import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class MainWindowTeardownTests: XCTestCase {
    private final class FixtureWindow: NSWindow {
        var fixtureVisible = true
        override var isVisible: Bool { fixtureVisible }
        init() {
            _ = NSApplication.shared
            super.init(contentRect: NSRect(x: 0, y: 0, width: 100, height: 100),
                       styleMask: [.titled], backing: .buffered, defer: false)
            isReleasedWhenClosed = false
        }
    }

    /// Captures the scheduled check so the test decides what happens in the grace window.
    private final class Pending {
        var delay: TimeInterval?
        var work: (@MainActor () -> Void)?
        func schedule(_ d: TimeInterval, _ w: @escaping @MainActor () -> Void) { delay = d; work = w }
    }

    func testDisappearThenReappearWithinGraceDoesNotStopChats() {
        let registry = MainWindowRegistry()
        let old = FixtureWindow()
        registry.add(old)
        let pending = Pending()
        var stops = 0
        // The view disappears while the window is momentarily not visible.
        old.fixtureVisible = false
        MainWindowTeardown.windowViewDisappeared(registry: registry, schedule: pending.schedule) { stops += 1 }
        XCTAssertGreaterThanOrEqual(pending.delay ?? 0, 1.0, "teardown must wait a grace period")
        // A replacement window appears before the grace expires.
        let replacement = FixtureWindow()
        registry.add(replacement)
        pending.work?()
        XCTAssertEqual(stops, 0)
    }

    func testHiddenButRegisteredWindowDoesNotStopChats() {
        let registry = MainWindowRegistry()
        let w = FixtureWindow()
        registry.add(w)
        w.fixtureVisible = false
        let pending = Pending()
        var stops = 0
        MainWindowTeardown.windowViewDisappeared(registry: registry, schedule: pending.schedule) { stops += 1 }
        pending.work?()
        XCTAssertEqual(stops, 0)
    }

    func testRealLastWindowCloseStillStopsChats() {
        let registry = MainWindowRegistry()
        let w = FixtureWindow()
        registry.add(w)
        let pending = Pending()
        var stops = 0
        MainWindowTeardown.windowViewDisappeared(registry: registry, schedule: pending.schedule) { stops += 1 }
        // A real close: willClose removes the window from the registry.
        NotificationCenter.default.post(name: NSWindow.willCloseNotification, object: w)
        w.fixtureVisible = false
        let drained = expectation(description: "willClose observer ran")
        DispatchQueue.main.async { drained.fulfill() }
        wait(for: [drained], timeout: 2)
        pending.work?()
        XCTAssertEqual(stops, 1)
    }

    func testTrayMinimizedNeverStopsChats() {
        let registry = MainWindowRegistry()
        registry.trayMinimized = true
        let pending = Pending()
        var stops = 0
        MainWindowTeardown.windowViewDisappeared(registry: registry, schedule: pending.schedule) { stops += 1 }
        pending.work?()
        XCTAssertEqual(stops, 0)
    }

    func testWindowOnDisappearUsesTheGracedGate() throws {
        let src = try String(contentsOfFile: #filePath
            .replacingOccurrences(of: "Tests/CommandemMenuBarTests/MainWindowTeardownTests.swift",
                                  with: "Sources/CommandemMenuBar/CommandemWindow.swift"), encoding: .utf8)
        XCTAssertTrue(src.contains("MainWindowTeardown.windowViewDisappeared"))
        XCTAssertFalse(src.contains("if !reg.trayMinimized && reg.liveWindows().isEmpty"))
    }
}
