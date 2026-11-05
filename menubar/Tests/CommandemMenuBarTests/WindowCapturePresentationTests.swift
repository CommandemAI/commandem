import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class WindowCapturePresentationTests: XCTestCase {
    // This owned registry fixture never orders a window front or activates NSApp.
    private final class HiddenFixtureWindow: NSWindow {
        override var isVisible: Bool { false }
        override var isKeyWindow: Bool { false }
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }

        init() {
            _ = NSApplication.shared
            super.init(contentRect: NSRect(x: -10000, y: -10000, width: 400, height: 300),
                       styleMask: [.borderless], backing: .buffered, defer: false)
            isReleasedWhenClosed = false
        }
    }

    private final class Effects {
        var prepared = 0
        var raised: [NSWindow] = []
        var opened = 0
        var activated = 0
        var shown: [NSWindow] = []

        func invoke(_ registry: MainWindowRegistry, capture: Bool) {
            CommandemApp.raiseOrOpen(registry: registry,
                prepare: { self.prepared += 1 },
                raise: { self.raised.append($0) },
                open: { self.opened += 1 },
                activate: { self.activated += 1 },
                capturePresentation: capture,
                showWithoutActivation: { self.shown.append($0) })
        }

        // Omit capturePresentation to prove default-false source compatibility.
        func ordinaryDefault(_ registry: MainWindowRegistry) {
            CommandemApp.raiseOrOpen(registry: registry,
                prepare: { self.prepared += 1 },
                raise: { self.raised.append($0) },
                open: { self.opened += 1 },
                activate: { self.activated += 1 },
                showWithoutActivation: { self.shown.append($0) })
        }
    }

    func testCaptureReusesHiddenOwnedWindowWithoutForegroundEffects() {
        let registry = MainWindowRegistry()
        let window = HiddenFixtureWindow()
        defer { window.close() }
        let content = NSView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        window.contentView = content
        registry.add(window)
        registry.trayMinimized = true
        let frame = window.frame
        XCTAssertTrue(registry.activationWindow() === window, "Deliver the registered hidden-window branch")
        XCTAssertTrue(registry.liveWindows().isEmpty)
        XCTAssertFalse(window.isVisible)
        let effects = Effects()

        effects.invoke(registry, capture: true)

        XCTAssertEqual(effects.prepared, 0, "Capture must not change activation policy or unhide the app")
        XCTAssertEqual(effects.raised.count, 0, "Capture must not make an existing window key/front")
        XCTAssertEqual(effects.activated, 0, "Capture must not activate NSApp")
        XCTAssertEqual(effects.shown.count, 1, "Capture must present the owned window through the nonactivating effect")
        XCTAssertEqual(effects.opened, 0, "A registered hidden window must not create a duplicate")
        if let shown = effects.shown.first {
            XCTAssertTrue(shown === window, "The nonactivating effect receives the exact registered window")
        }
        XCTAssertTrue(registry.activationWindow() === window)
        XCTAssertEqual(window.frame, frame)
        XCTAssertTrue(window.contentView === content)
        XCTAssertFalse(window.isVisible, "All presentation effects are fake, including showWithoutActivation")
        XCTAssertFalse(window.isKeyWindow)
    }

    func testCaptureColdOpenDoesNotRequestForegroundEffects() {
        let registry = MainWindowRegistry()
        XCTAssertNil(registry.activationWindow(), "Deliver the empty-registry branch")
        let effects = Effects()

        effects.invoke(registry, capture: true)

        XCTAssertEqual(effects.prepared, 0, "Cold capture must not change activation policy or unhide the app")
        XCTAssertEqual(effects.activated, 0, "Cold capture must not activate NSApp")
        XCTAssertEqual(effects.opened, 1, "Cold capture still asks the existing owner to open exactly once")
        XCTAssertEqual(effects.raised.count, 0)
        XCTAssertEqual(effects.shown.count, 0, "No window exists yet to pass to the nonactivating effect")
        XCTAssertNil(registry.activationWindow(), "The fake open callback must not create a real window")
    }

    func testOrdinaryDefaultReusesHiddenWindowAndKeepsForegroundEffects() {
        let registry = MainWindowRegistry()
        let window = HiddenFixtureWindow()
        defer { window.close() }
        registry.add(window)
        registry.trayMinimized = true
        let effects = Effects()

        effects.ordinaryDefault(registry)

        XCTAssertEqual(effects.prepared, 1)
        XCTAssertEqual(effects.raised.count, 1)
        XCTAssertTrue(effects.raised.first === window)
        XCTAssertEqual(effects.activated, 1)
        XCTAssertEqual(effects.opened, 0)
        XCTAssertEqual(effects.shown.count, 0)
        XCTAssertFalse(registry.trayMinimized)
        XCTAssertFalse(window.isVisible, "Recording the ordinary raise is not a real AppKit raise")
    }

    func testOrdinaryDefaultColdOpenKeepsForegroundEffects() {
        let registry = MainWindowRegistry()
        let effects = Effects()

        effects.ordinaryDefault(registry)

        XCTAssertEqual(effects.prepared, 1)
        XCTAssertEqual(effects.activated, 1)
        XCTAssertEqual(effects.opened, 1)
        XCTAssertEqual(effects.raised.count, 0)
        XCTAssertEqual(effects.shown.count, 0)
        XCTAssertNil(registry.activationWindow())
    }
}
