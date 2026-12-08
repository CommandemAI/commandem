import AppKit
import XCTest
@testable import CommandemMenuBar

/// Owner decision 2026-12-08: gestures start anywhere in a chat pane (the 26pt
/// start strip is gone). Events are constructed and handed to the controller;
/// nothing is posted to the live desktop and the window is off-screen.
@MainActor
final class DesktopRightGestureTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }
    private final class ContextSink: NSView {
        var rightDowns = 0
        override func rightMouseDown(with event: NSEvent) { rightDowns += 1 }
    }
    private struct Fixture {
        let window: NSWindow
        let sink: ContextSink
        let profile: DesktopGestureProfile
        let region: DesktopMiddleGestureRegionNSView
        let controller: DesktopMiddleGestureController
        var actions: ActionLog
    }
    private final class ActionLog { var actions: [DesktopGestureAction] = [] }

    private var windows: [NSWindow] = []
    private var controllers: [DesktopMiddleGestureController] = []
    private var eventNumber = 91000

    override func tearDown() {
        controllers.forEach { $0.stop() }; controllers = []
        for w in windows { w.orderOut(nil); w.contentView = nil; w.close() }
        windows = []
        super.tearDown()
    }

    private func fixture(enabled: Bool) -> Fixture {
        _ = NSApplication.shared
        let window = OffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 600, height: 360),
                                     styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        windows.append(window); MainWindowRegistry.shared.add(window)
        let sink = ContextSink(frame: NSRect(x: 0, y: 0, width: 600, height: 360))
        let region = DesktopMiddleGestureRegionNSView(frame: sink.bounds)
        let gate = DesktopMiddleGestureWindowGateNSView(frame: .zero)
        let profile = DesktopGestureProfile()
        if enabled { profile.setEnabled(true) }
        let log = ActionLog()
        region.marker.paneID = "middle|fixture-pane"
        region.engine.profile = profile
        region.engine.paneKey = "fixture-pane"; region.engine.project = "fixture"
        region.engine.identity = "original"; region.engine.available = { _ in true }
        region.engine.perform = { log.actions.append($0) }
        sink.addSubview(region); sink.addSubview(gate); window.contentView = sink
        window.orderFront(nil)
        window.contentView?.layoutSubtreeIfNeeded()
        let controller = DesktopMiddleGestureController(button: DesktopMiddleGestureController.rightButtonNumber)
        controllers.append(controller)
        return Fixture(window: window, sink: sink, profile: profile, region: region,
                       controller: controller, actions: log)
    }

    private func event(_ type: NSEvent.EventType, at point: NSPoint, in window: NSWindow) throws -> NSEvent {
        eventNumber += 1
        let native = try XCTUnwrap(NSEvent.mouseEvent(with: type, location: point, modifierFlags: [],
            timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: window.windowNumber,
            context: nil, eventNumber: eventNumber, clickCount: 1, pressure: 1))
        // The factory leaves buttonNumber 0; stamp the public CG field for a real right-button NSEvent.
        let cg = try XCTUnwrap(native.cgEvent?.copy())
        cg.setIntegerValueField(.mouseEventButtonNumber, value: 1)
        cg.setIntegerValueField(.mouseEventWindowUnderMousePointer, value: Int64(window.windowNumber))
        cg.setIntegerValueField(.mouseEventWindowUnderMousePointerThatCanHandleThisEvent, value: Int64(window.windowNumber))
        let result = try XCTUnwrap(NSEvent(cgEvent: cg))
        XCTAssertEqual(result.type, type)
        XCTAssertEqual(result.buttonNumber, 1)
        XCTAssertEqual(result.windowNumber, window.windowNumber)
        return result
    }

    private func pump() { RunLoop.main.run(until: Date().addingTimeInterval(0.05)) }

    func testRightDragStartingMidPaneDispatchesAGesture() throws {
        let f = fixture(enabled: true), start = NSPoint(x: 200, y: 180)
        XCTAssertNil(f.controller.handle(try event(.rightMouseDown, at: start, in: f.window)))
        XCTAssertNil(f.controller.handle(try event(.rightMouseDragged, at: NSPoint(x: 240, y: 180), in: f.window)))
        XCTAssertTrue(f.region.engine.previewText.contains("Next tab"))
        XCTAssertEqual(f.actions.actions, [], "held tracking never acts")
        XCTAssertNil(f.controller.handle(try event(.rightMouseUp, at: NSPoint(x: 240, y: 180), in: f.window)))
        XCTAssertEqual(f.actions.actions, [.nextTab])
        XCTAssertEqual(f.sink.rightDowns, 0, "a drawn gesture must not open the context menu")
    }

    func testUnmovedRightClickReachesTheContextMenu() throws {
        let f = fixture(enabled: true), p = NSPoint(x: 200, y: 180)
        XCTAssertNil(f.controller.handle(try event(.rightMouseDown, at: p, in: f.window)))
        XCTAssertNil(f.controller.handle(try event(.rightMouseUp, at: p, in: f.window)))
        XCTAssertEqual(f.sink.rightDowns, 1, "click without movement replays to the view under the pointer")
        XCTAssertEqual(f.actions.actions, [])
    }

    func testGesturesOffInstallNothingAndLeaveEventsUntouched() throws {
        let f = fixture(enabled: false)
        f.controller.syncWithProfile(f.profile)
        XCTAssertFalse(f.controller.isInstalled, "gestures off means no event monitor")
        let down = try event(.rightMouseDown, at: NSPoint(x: 200, y: 180), in: f.window)
        XCTAssertTrue(f.controller.handle(down) === down, "event passes through untouched")
    }

    func testMonitorFollowsTheProfileAndTheWindow() throws {
        let f = fixture(enabled: false)
        f.controller.syncWithProfile(f.profile)
        XCTAssertFalse(f.controller.isInstalled)
        f.profile.setEnabled(true); pump()
        XCTAssertTrue(f.controller.isInstalled)
        f.profile.setEnabled(false); pump()
        XCTAssertFalse(f.controller.isInstalled)
        f.profile.setEnabled(true); pump()
        XCTAssertTrue(f.controller.isInstalled)
        f.window.close(); pump()
        XCTAssertFalse(f.controller.isInstalled, "last window closing removes the monitor")
    }
}
