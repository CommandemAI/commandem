import AppKit
import XCTest
import GestureContract
@testable import CommandemMenuBar

/// Mission 661.6: pure mapping/arbitration tests for the extra mouse button
/// (back/forward) controller, following DesktopMiddleGestureNativeTests'
/// established synthetic-NSEvent idiom (off-screen windows, real NSEvent
/// factories, direct `controller.handle` calls -- `handle` IS the production
/// entry point the installed local monitor forwards every event through,
/// unlike the drag engine's richer `calibrateMonitorDelivery`/queue path,
/// which this simpler tap controller has no equivalent of: there is no
/// preview/overlay state for an app-queue round-trip to exercise).
@MainActor
final class DesktopExtraButtonNativeTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }
    private final class Calls {
        var actions: [DesktopGestureAction] = []
        var projects: [(String, Bool, Int)] = []
    }
    private struct Fixture {
        let window: NSWindow
        let sink: NSView
        let region: DesktopMiddleGestureRegionNSView
        let gate: DesktopMiddleGestureWindowGateNSView
        let target: DesktopGestureProjectTargetNSView
        let controller: DesktopExtraButtonController
        let calls: Calls
    }
    private enum InstrumentError: Error { case eventIdentity }
    private var windows: [NSWindow] = []
    private var eventNumber = 81900

    override func tearDown() {
        for window in windows { window.orderOut(nil); window.contentView = nil; window.close() }
        windows = []
        super.tearDown()
    }

    private func window(registered: Bool = true) -> NSWindow {
        _ = NSApplication.shared
        let window = OffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 600, height: 360),
                              styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        windows.append(window)
        if registered { MainWindowRegistry.shared.add(window) }
        return window
    }
    private func settle(_ window: NSWindow) {
        window.contentView?.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.02))
    }
    private func fixture(registered: Bool = true, enabled: Bool = true, project: String = "fixture") -> Fixture {
        let window = window(registered: registered)
        let sink = NSView(frame: NSRect(x: 0, y: 0, width: 600, height: 360))
        let region = DesktopMiddleGestureRegionNSView(frame: .zero)
        region.marker.paneID = "middle|" + project
        let calls = Calls()
        region.engine.profile = DesktopGestureProfile(); region.engine.profile.setEnabled(true)
        region.engine.paneKey = project; region.engine.project = project
        region.engine.identity = "fixture"
        region.engine.available = { _ in true }
        region.engine.perform = { calls.actions.append($0) }
        let gate = DesktopMiddleGestureWindowGateNSView(frame: .zero)
        let target = DesktopGestureProjectTargetNSView(frame: .zero)
        target.identity = project; target.primaryProject = project
        target.available = { p, secondary, delta in p == project && !secondary && delta == 1 }
        target.step = { calls.projects.append(($0, $1, $2)) }
        sink.addSubview(region); sink.addSubview(gate); sink.addSubview(target)
        window.contentView = sink; window.orderFront(nil); settle(window)
        let controller = DesktopExtraButtonController()
        controller.profile = DesktopExtraButtonProfile()
        controller.profile.setEnabled(enabled)
        return Fixture(window: window, sink: sink, region: region, gate: gate, target: target, controller: controller, calls: calls)
    }

    private func event(_ type: NSEvent.EventType, at point: NSPoint, in window: NSWindow, button: Int) throws -> NSEvent {
        guard window.frame.origin == NSPoint(x: -10000, y: -10000), !window.canBecomeKey else {
            XCTFail("native fixture must remain hard-clamped off-screen and unable to claim focus")
            throw InstrumentError.eventIdentity
        }
        eventNumber += 1
        let native = try XCTUnwrap(NSEvent.mouseEvent(with: type, location: point, modifierFlags: [],
            timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: window.windowNumber,
            context: nil, eventNumber: eventNumber, clickCount: 1, pressure: 1))
        if native.buttonNumber == button { return native }
        // Public CG fields provide real side-button NSEvents, not a fake
        // button argument ignored by NSEvent.mouseEvent's factory.
        let cg = try XCTUnwrap(native.cgEvent?.copy())
        cg.setIntegerValueField(.mouseEventButtonNumber, value: Int64(button))
        cg.setIntegerValueField(.mouseEventWindowUnderMousePointer, value: Int64(window.windowNumber))
        cg.setIntegerValueField(.mouseEventWindowUnderMousePointerThatCanHandleThisEvent, value: Int64(window.windowNumber))
        let result = try XCTUnwrap(NSEvent(cgEvent: cg))
        guard result.type == type, result.buttonNumber == button, result.windowNumber == window.windowNumber else {
            XCTFail("event factory did not deliver exact type/button/window")
            throw InstrumentError.eventIdentity
        }
        return result
    }
    private func down(_ fixture: Fixture, button: Int, point: NSPoint = NSPoint(x: 200, y: 180)) throws -> NSEvent? {
        fixture.controller.handle(try event(.otherMouseDown, at: point, in: fixture.window, button: button))
    }
    private func dragged(_ fixture: Fixture, button: Int, in window: NSWindow? = nil, point: NSPoint = NSPoint(x: 240, y: 180)) throws -> NSEvent? {
        fixture.controller.handle(try event(.otherMouseDragged, at: point, in: window ?? fixture.window, button: button))
    }
    private func up(_ fixture: Fixture, button: Int, in window: NSWindow? = nil, point: NSPoint = NSPoint(x: 240, y: 180)) throws -> NSEvent? {
        fixture.controller.handle(try event(.otherMouseUp, at: point, in: window ?? fixture.window, button: button))
    }

    // MARK: - Pass-through (unbound / disabled / unrecognized)

    func testDisabledProfilePassesBackAndForwardThroughUntouched() throws {
        let fixture = fixture(enabled: false)
        for button in [3, 4] {
            for type: NSEvent.EventType in [.otherMouseDown, .otherMouseDragged, .otherMouseUp] {
                let e = try event(type, at: NSPoint(x: 200, y: 180), in: fixture.window, button: button)
                XCTAssertTrue(fixture.controller.handle(e) === e, "disabled feature must never consume button \(button)")
            }
        }
        XCTAssertEqual(fixture.calls.actions, [])
    }

    func testPerButtonDisabledBindingPassesThroughOnlyThatButton() throws {
        let fixture = fixture()
        fixture.controller.profile.setButtonEnabled(.back, false)
        let backDown = try event(.otherMouseDown, at: NSPoint(x: 200, y: 180), in: fixture.window, button: 3)
        XCTAssertTrue(fixture.controller.handle(backDown) === backDown, "a disabled binding must pass through, not silently absorb")
        // forward (still enabled) is unaffected by back's own disablement.
        XCTAssertNil(try down(fixture, button: 4))
        XCTAssertNil(try up(fixture, button: 4))
        XCTAssertEqual(fixture.calls.actions, [.nextTab])
    }

    func testUnrecognizedButtonsAlwaysPassThroughEvenWhenFullyEnabled() throws {
        let fixture = fixture()
        for (type, button): (NSEvent.EventType, Int) in
            [(.leftMouseDown, 0), (.rightMouseDown, 1), (.otherMouseDown, 2), (.otherMouseDown, 5), (.otherMouseDown, 6)] {
            let e = try event(type, at: NSPoint(x: 200, y: 180), in: fixture.window, button: button)
            XCTAssertTrue(fixture.controller.handle(e) === e, "buttonNumber \(button) is not back/forward and must be untouched")
        }
        XCTAssertEqual(fixture.calls.actions, [])
    }

    func testUnavailableActionAtPressTimeIsNotConsumed() throws {
        let fixture = fixture()
        fixture.region.engine.available = { _ in false } // previousTab/nextTab both report unavailable
        let e = try event(.otherMouseDown, at: NSPoint(x: 200, y: 180), in: fixture.window, button: 3)
        XCTAssertTrue(fixture.controller.handle(e) === e, "an action that cannot run must not be silently absorbed either")
    }

    func testMissingOrDuplicateWindowGateNeverAdmits() throws {
        for reason in ["missing-gate", "duplicate-gate", "blocked"] {
            let fixture = fixture()
            switch reason {
            case "missing-gate": fixture.gate.removeFromSuperview()
            case "duplicate-gate": fixture.sink.addSubview(DesktopMiddleGestureWindowGateNSView(frame: .zero))
            default: fixture.gate.blocked = true
            }
            let e = try event(.otherMouseDown, at: NSPoint(x: 200, y: 180), in: fixture.window, button: 3)
            XCTAssertTrue(fixture.controller.handle(e) === e, reason)
            XCTAssertEqual(fixture.calls.actions, [], reason)
        }
    }

    func testUnregisteredWindowAndAttachedSheetNeverAdmit() throws {
        let unregistered = fixture(registered: false)
        let e = try event(.otherMouseDown, at: NSPoint(x: 200, y: 180), in: unregistered.window, button: 3)
        XCTAssertTrue(unregistered.controller.handle(e) === e)

        let fixture = fixture(), sheet = window()
        fixture.window.beginSheet(sheet)
        let blocked = try event(.otherMouseDown, at: NSPoint(x: 200, y: 180), in: fixture.window, button: 3)
        XCTAssertTrue(fixture.controller.handle(blocked) === blocked)
        fixture.window.endSheet(sheet); sheet.orderOut(nil)
        XCTAssertNil(try down(fixture, button: 3)); XCTAssertNil(try up(fixture, button: 3))
        XCTAssertEqual(fixture.calls.actions, [.previousTab])
    }

    // MARK: - Admitted cycle: consumed, dispatches exactly once

    func testBackButtonConsumedAndDispatchesPreviousTabExactlyOnceOnRelease() throws {
        let fixture = fixture()
        XCTAssertNil(try down(fixture, button: 3))
        XCTAssertNil(try dragged(fixture, button: 3))
        XCTAssertEqual(fixture.calls.actions, [], "held tracking must never act before release")
        XCTAssertNil(try up(fixture, button: 3))
        XCTAssertEqual(fixture.calls.actions, [.previousTab])
    }

    func testForwardButtonConsumedAndDispatchesNextTabExactlyOnceOnRelease() throws {
        let fixture = fixture()
        XCTAssertNil(try down(fixture, button: 4))
        XCTAssertNil(try up(fixture, button: 4))
        XCTAssertEqual(fixture.calls.actions, [.nextTab])
    }

    func testDuplicateReleaseCannotDispatchTwice() throws {
        let fixture = fixture()
        XCTAssertNil(try down(fixture, button: 3))
        XCTAssertNil(try up(fixture, button: 3))
        XCTAssertEqual(fixture.calls.actions, [.previousTab])
        // The origin was cleared by the first release; a second, stray up
        // for the same button is no longer a held cycle.
        let secondUp = try event(.otherMouseUp, at: NSPoint(x: 240, y: 180), in: fixture.window, button: 3)
        _ = fixture.controller.handle(secondUp)
        XCTAssertEqual(fixture.calls.actions, [.previousTab], "duplicate release cannot execute twice")
    }

    func testPressWithNoReleaseNeverDispatches() throws {
        let fixture = fixture()
        XCTAssertNil(try down(fixture, button: 3))
        XCTAssertNil(try dragged(fixture, button: 3))
        XCTAssertNil(try dragged(fixture, button: 3))
        XCTAssertEqual(fixture.calls.actions, [], "no action without a matching release")
    }

    func testFreshDownRetiresAPriorHeldOriginWithoutDispatchingIt() throws {
        // One controller fields events from every window in the app (in
        // production, DesktopExtraButtonController.shared), so both
        // fixtures' events are routed through `original`'s controller here.
        let original = fixture(), next = fixture()
        XCTAssertNil(original.controller.handle(try event(.otherMouseDown, at: NSPoint(x: 200, y: 180), in: original.window, button: 3)))
        // A down delivered in `next`'s window retires `original`'s stale
        // origin (mirroring Mission 744's lost-release discipline) without
        // granting `next` anything it did not itself earn.
        XCTAssertNil(original.controller.handle(try event(.otherMouseDown, at: NSPoint(x: 200, y: 180), in: next.window, button: 3)))
        XCTAssertNil(original.controller.handle(try event(.otherMouseUp, at: NSPoint(x: 240, y: 180), in: next.window, button: 3)))
        XCTAssertEqual(next.calls.actions, [.previousTab])
        XCTAssertEqual(original.calls.actions, [])
        // original's own origin is gone; releasing its (already-stale) down
        // passes through rather than resurrecting the old cycle.
        let staleUp = try event(.otherMouseUp, at: NSPoint(x: 240, y: 180), in: original.window, button: 3)
        XCTAssertTrue(original.controller.handle(staleUp) === staleUp)
        XCTAssertEqual(original.calls.actions, [])
    }

    func testForeignWindowReleaseCannotDispatchAndClearsTheHeldOrigin() throws {
        let own = fixture(), other = fixture()
        XCTAssertNil(try down(own, button: 3))
        XCTAssertNil(own.controller.handle(try event(.otherMouseUp, at: NSPoint(x: 240, y: 180), in: other.window, button: 3)))
        XCTAssertEqual(own.calls.actions, []); XCTAssertEqual(other.calls.actions, [])
        // The held cycle ended with that foreign-window release; a fresh
        // press/release in the right window works normally again.
        XCTAssertNil(try down(own, button: 3)); XCTAssertNil(try up(own, button: 3))
        XCTAssertEqual(own.calls.actions, [.previousTab])
    }

    func testEligibilityIsRecheckedFreshAtReleaseNotCachedFromPress() throws {
        let fixture = fixture()
        XCTAssertNil(try down(fixture, button: 3))
        fixture.controller.profile.setEnabled(false) // disabled mid-hold
        XCTAssertNil(try up(fixture, button: 3))
        XCTAssertEqual(fixture.calls.actions, [], "a context change mid-hold must fail closed into no action")
    }

    func testGateBlockedMidHoldAlsoFailsClosedAtRelease() throws {
        let fixture = fixture()
        XCTAssertNil(try down(fixture, button: 3))
        fixture.gate.blocked = true
        XCTAssertNil(try up(fixture, button: 3))
        XCTAssertEqual(fixture.calls.actions, [])
        fixture.gate.blocked = false
        XCTAssertNil(try down(fixture, button: 3)); XCTAssertNil(try up(fixture, button: 3))
        XCTAssertEqual(fixture.calls.actions, [.previousTab])
    }

    // MARK: - Project actions route through the window-global target, not the pane closure

    func testProjectActionRoutesThroughWindowProjectTargetNotThePaneClosure() throws {
        let fixture = fixture()
        XCTAssertTrue(fixture.controller.profile.assign(.nextProject, to: .back))
        XCTAssertNil(try down(fixture, button: 3))
        XCTAssertNil(try up(fixture, button: 3))
        XCTAssertEqual(fixture.calls.projects.count, 1)
        XCTAssertEqual(fixture.calls.projects.first?.0, "fixture")
        XCTAssertEqual(fixture.calls.projects.first?.1, false)
        XCTAssertEqual(fixture.calls.projects.first?.2, 1)
        XCTAssertEqual(fixture.calls.actions, [], "a project action must never also call the pane's own perform closure")
    }

    func testProjectActionUnavailableWhenTargetRefusesIsNotConsumedAtPress() throws {
        let fixture = fixture()
        XCTAssertTrue(fixture.controller.profile.assign(.previousProject, to: .back)) // target.available only allows delta == 1
        let e = try event(.otherMouseDown, at: NSPoint(x: 200, y: 180), in: fixture.window, button: 3)
        XCTAssertTrue(fixture.controller.handle(e) === e)
        XCTAssertEqual(fixture.calls.projects.count, 0)
    }
}
