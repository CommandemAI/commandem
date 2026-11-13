import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The installed-monitor positives must fail on the inert bridge. Calling
/// handle directly is deliberately reserved for independent ownership guards.
@MainActor
final class DesktopMiddleGestureNativeTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }
    private final class NativeSink: NSView {
        var received: [NSEvent.EventType] = []
        override func otherMouseDown(with event: NSEvent) { received.append(event.type) }
        override func otherMouseDragged(with event: NSEvent) { received.append(event.type) }
        override func otherMouseUp(with event: NSEvent) { received.append(event.type) }
    }
    private final class Calls {
        var actions: [DesktopGestureAction] = []
        var projects: [(String, Bool, Int)] = []
    }
    private struct Fixture {
        let window: NSWindow
        let sink: NativeSink
        let region: DesktopMiddleGestureRegionNSView
        let gate: DesktopMiddleGestureWindowGateNSView
        let controller: DesktopMiddleGestureController
        let calls: Calls
    }
    private struct SidebarFixture {
        let window: NSWindow
        let host: NSView
        let region: DesktopMiddleGestureRegionNSView
        let controller: DesktopMiddleGestureController
        let calls: Calls
        let point: NSPoint
    }
    private enum InstrumentError: Error { case eventIdentity, monitorDelivery, unexpectedQueueEvent }
    private var windows: [NSWindow] = []
    private var controllers: [DesktopMiddleGestureController] = []
    private var privateSuites: [String] = []
    private var eventNumber = 74400

    override func tearDown() {
        controllers.forEach { $0.stop() }; controllers = []
        for window in windows {
            if let sheet = window.attachedSheet { window.endSheet(sheet); sheet.orderOut(nil) }
            for view in descendants(window.contentView) {
                (view as? NSProgressIndicator)?.stopAnimation(nil)
            }
            window.orderOut(nil); window.contentView = nil; window.close()
        }
        windows = []
        for suite in privateSuites { ScratchDefaults(suiteName: suite)?.removePersistentDomain(forName: suite) }
        privateSuites = []
        super.tearDown()
    }

    private func descendants(_ root: NSView?) -> [NSView] {
        var stack = root.map { [$0] } ?? [], result: [NSView] = []
        while let view = stack.popLast() { result.append(view); stack.append(contentsOf: view.subviews) }
        return result
    }
    private func window(width: CGFloat = 600, height: CGFloat = 360, registered: Bool = true) -> NSWindow {
        _ = NSApplication.shared
        let window = OffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: height),
                              styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        windows.append(window)
        if registered { MainWindowRegistry.shared.add(window) }
        return window
    }
    private func settle(_ window: NSWindow) {
        window.contentView?.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.02))
        window.contentView?.layoutSubtreeIfNeeded()
    }
    private func fixture(registered: Bool = true) -> Fixture {
        let window = window(registered: registered), sink = NativeSink(frame: NSRect(x: 0, y: 0, width: 600, height: 360))
        let region = DesktopMiddleGestureRegionNSView(frame: sink.bounds)
        let gate = DesktopMiddleGestureWindowGateNSView(frame: .zero), calls = Calls()
        region.marker.paneID = "middle|fixture-pane"
        region.engine.profile = DesktopGestureProfile(); region.engine.profile.setEnabled(true)
        region.engine.paneKey = "fixture-pane"; region.engine.project = "fixture"
        region.engine.identity = "original"; region.engine.available = { _ in true }
        region.engine.perform = { calls.actions.append($0) }
        sink.addSubview(region); sink.addSubview(gate); window.contentView = sink
        window.orderFront(nil); settle(window)
        let controller = DesktopMiddleGestureController(); controllers.append(controller)
        return Fixture(window: window, sink: sink, region: region, gate: gate, controller: controller, calls: calls)
    }

    private func event(_ type: NSEvent.EventType, at point: NSPoint, in window: NSWindow,
                       button: Int = DesktopMiddleGestureController.middleButtonNumber) throws -> NSEvent {
        guard window.frame.origin == NSPoint(x: -10000, y: -10000),
              !window.canBecomeKey, !window.canBecomeMain else {
            XCTFail("native fixture must remain hard-clamped off-screen and unable to claim focus")
            throw InstrumentError.eventIdentity
        }
        eventNumber += 1
        let native = try XCTUnwrap(NSEvent.mouseEvent(with: type, location: point, modifierFlags: [],
            timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: window.windowNumber,
            context: nil, eventNumber: eventNumber, clickCount: 1, pressure: 1))
        let result: NSEvent
        if native.buttonNumber == button { result = native }
        else {
            // Public CG fields provide real side-button NSEvents, not a fake
            // button argument ignored by NSEvent.mouseEvent's factory.
            let cg = try XCTUnwrap(native.cgEvent?.copy())
            cg.setIntegerValueField(.mouseEventButtonNumber, value: Int64(button))
            cg.setIntegerValueField(.mouseEventWindowUnderMousePointer, value: Int64(window.windowNumber))
            cg.setIntegerValueField(.mouseEventWindowUnderMousePointerThatCanHandleThisEvent,
                                    value: Int64(window.windowNumber))
            result = try XCTUnwrap(NSEvent(cgEvent: cg))
        }
        guard result.type == type, result.buttonNumber == button,
              result.windowNumber == window.windowNumber,
              abs(result.locationInWindow.x - point.x) < 0.001,
              abs(result.locationInWindow.y - point.y) < 0.001 else {
            XCTFail("event factory did not deliver exact type/button/window/local point")
            throw InstrumentError.eventIdentity
        }
        return result
    }
    private func sameIdentity(_ received: NSEvent, _ expected: NSEvent) -> Bool {
        guard received.type == expected.type, received.windowNumber == expected.windowNumber else { return false }
        if expected.type == .keyDown {
            // AppKit's queue round-trips uptime through a different time unit:
            // baseline-3 measured 0.68 ns rounding, not a different key/window.
            return received.keyCode == expected.keyCode && received.characters == expected.characters
                && received.modifierFlags == expected.modifierFlags
                && abs(received.timestamp - expected.timestamp) <= 0.00000001
        }
        return received.eventNumber == expected.eventNumber && received.buttonNumber == expected.buttonNumber
            && received.locationInWindow == expected.locationInWindow
    }
    private func sendThroughAppQueue(_ event: NSEvent) throws {
        NSApp.postEvent(event, atStart: true)
        let mask = NSEvent.EventTypeMask(rawValue: 1 << event.type.rawValue)
        if let next = NSApp.nextEvent(matching: mask, until: Date().addingTimeInterval(0.2),
                                     inMode: .default, dequeue: true) {
            guard sameIdentity(next, event) else {
                XCTFail("app queue identity unproven: expected type=\(event.type.rawValue) window=\(event.windowNumber) timestamp=\(event.timestamp); received type=\(next.type.rawValue) window=\(next.windowNumber) timestamp=\(next.timestamp)")
                throw InstrumentError.unexpectedQueueEvent
            }
            NSApp.sendEvent(next)
        }
        // A consuming local monitor may remove the event before nextEvent
        // returns. The calibration below establishes this real dispatch seam.
    }
    private func escapeEvent(in window: NSWindow) throws -> NSEvent {
        try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [],
            timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: window.windowNumber,
            context: nil, characters: "\u{1b}", charactersIgnoringModifiers: "\u{1b}", isARepeat: false, keyCode: 53))
    }
    private func calibrateMonitorDelivery(in window: NSWindow, includeKey: Bool = false) throws {
        var events = try [NSEvent.EventType.otherMouseDown, .otherMouseDragged, .otherMouseUp].map {
            try event($0, at: NSPoint(x: 200, y: 180), in: window)
        }
        if includeKey { events.append(try escapeEvent(in: window)) }
        for expected in events {
            var deliveries = 0
            let mask = NSEvent.EventTypeMask(rawValue: 1 << expected.type.rawValue)
            let token = try XCTUnwrap(NSEvent.addLocalMonitorForEvents(matching: mask) { received in
                MainActor.assumeIsolated {
                    if self.sameIdentity(received, expected) {
                        deliveries += 1
                        if expected.type != .keyDown {
                            XCTAssertEqual(received.buttonNumber, DesktopMiddleGestureController.middleButtonNumber)
                            XCTAssertEqual(received.locationInWindow, expected.locationInWindow)
                        }
                    }
                    return received
                }
            })
            defer { NSEvent.removeMonitor(token) }
            try sendThroughAppQueue(expected)
            guard deliveries == 1 else {
                XCTFail("installed local-monitor calibration failed for type \(expected.type.rawValue); do not infer delivery from direct handle")
                throw InstrumentError.monitorDelivery
            }
            print("middle_gesture_monitor_calibrated window=\(window.windowNumber) type=\(expected.type.rawValue) deliveries=\(deliveries)")
        }
    }
    private func handle(_ type: NSEvent.EventType, _ point: NSPoint, fixture: Fixture,
                        window: NSWindow? = nil, button: Int = DesktopMiddleGestureController.middleButtonNumber) throws -> NSEvent? {
        fixture.controller.handle(try event(type, at: point, in: window ?? fixture.window, button: button))
    }
    private func draw(_ fixture: Fixture, at point: NSPoint = NSPoint(x: 200, y: 180), release: Bool = true,
                      previewEngine: DesktopGesturePadNSView? = nil) throws {
        XCTAssertNil(try handle(.otherMouseDown, point, fixture: fixture))
        XCTAssertNil(try handle(.otherMouseDragged, NSPoint(x: point.x + 40, y: point.y), fixture: fixture))
        XCTAssertTrue((previewEngine ?? fixture.region.engine).previewText.contains("Next tab"), "held origin must be admitted before a cancellation verdict")
        if release { XCTAssertNil(try handle(.otherMouseUp, NSPoint(x: point.x + 40, y: point.y), fixture: fixture)) }
    }

    func testActualQueueCalibratesInstalledMonitorAndNamedMiddleButton() throws {
        XCTAssertEqual(DesktopMiddleGestureController.middleButtonNumber, 2)
        let fixture = fixture()
        try calibrateMonitorDelivery(in: fixture.window)
        XCTAssertEqual(fixture.calls.actions, [])
    }

    func testInstalledMonitorActsOverFullPaneConsumesAndDispatchesOnce() throws {
        let fixture = fixture(), point = NSPoint(x: 200, y: 180)
        XCTAssertTrue(fixture.region.marker.convert(fixture.region.marker.bounds, to: nil).contains(point))
        XCTAssertFalse(fixture.region.engine.convert(fixture.region.engine.bounds, to: nil).contains(point),
                       "positive must not accidentally target the strip/zero-size engine")
        try calibrateMonitorDelivery(in: fixture.window)
        fixture.sink.received = []
        fixture.controller.start(); fixture.controller.start() // Idempotent installation.
        try sendThroughAppQueue(event(.otherMouseDown, at: point, in: fixture.window))
        try sendThroughAppQueue(event(.otherMouseDragged, at: NSPoint(x: 240, y: 180), in: fixture.window))
        XCTAssertEqual(fixture.calls.actions, [], "held tracking must never act")
        XCTAssertTrue(fixture.region.engine.previewText.contains("Next tab"))
        try sendThroughAppQueue(event(.otherMouseUp, at: NSPoint(x: 240, y: 180), in: fixture.window))
        XCTAssertEqual(fixture.calls.actions, [.nextTab], "inert/absent monitor must fail here")
        XCTAssertEqual(fixture.sink.received, [], "monitor must preserve handled nil, not replay middle events")
        try sendThroughAppQueue(event(.otherMouseUp, at: NSPoint(x: 240, y: 180), in: fixture.window))
        XCTAssertEqual(fixture.calls.actions, [.nextTab], "duplicate release cannot execute twice")
    }

    private func sidebarFixture() throws -> SidebarFixture {
        let suite = "commandem-middle-native-" + UUID().uuidString
        privateSuites.append(suite)
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults))
        model.commandemPath = nil
        model.projects = try JSONDecoder().decode([CommandemProject].self, from: Data(#"[{"name":"fixture","working_dir":"/fixture/one","bucket":"quiet"},{"name":"sibling","working_dir":"/fixture/two","bucket":"quiet"}]"#.utf8))
        let profile = DesktopGestureProfile(); profile.setEnabled(true)
        let window = window(width: 800, height: 700)
        let host = NSHostingView(rootView: CommandemWindowView(model: model,
            preferences: WindowPreferences(defaults: defaults, observe: false))
            .middleGestureSidebarFixture(profile: profile, project: "fixture")
            .defaultAppStorage(defaults))
        host.frame = NSRect(x: 0, y: 0, width: 360, height: 700)
        let root = NativeSink(frame: NSRect(x: 0, y: 0, width: 800, height: 700))
        root.addSubview(host); window.contentView = root
        let gate = DesktopMiddleGestureWindowGateNSView(frame: .zero)
        let endpoint = DesktopGestureProjectTargetNSView(frame: .zero), calls = Calls()
        endpoint.identity = "fixture-project-order"
        endpoint.available = { project, secondary, delta in project == "fixture" && !secondary && delta == 1 }
        endpoint.step = { calls.projects.append(($0, $1, $2)) }
        root.addSubview(gate); root.addSubview(endpoint); window.orderFront(nil)
        let deadline = Date().addingTimeInterval(2)
        while Date() < deadline {
            settle(window)
            if descendants(host).contains(where: { ($0 as? NSTableView)?.numberOfRows ?? 0 > 0 }),
               PaneMarkerNSView.all(in: host, includingGestureOnly: true).contains(where: { $0.paneID == "middle|sidebar" }) { break }
        }
        let table = try XCTUnwrap(descendants(host).compactMap { $0 as? NSTableView }.first { $0.numberOfRows > 0 },
                                  "fixture must mount the real native production List")
        let marker = try XCTUnwrap(PaneMarkerNSView.all(in: host, includingGestureOnly: true)
            .first { $0.paneID == "middle|sidebar" })
        let region = try XCTUnwrap(marker.superview as? DesktopMiddleGestureRegionNSView)
        XCTAssertFalse(marker.routesShortcuts); XCTAssertTrue(region.engine.profile === profile)
        XCTAssertEqual(region.engine.project, "fixture")
        let row = table.convert(table.rect(ofRow: min(1, table.numberOfRows - 1)), to: nil)
        let point = NSPoint(x: row.midX, y: row.midY)
        XCTAssertTrue(marker.convert(marker.bounds, to: nil).contains(point))
        XCTAssertTrue(table.window === window); XCTAssertNil(model.commandemPath)
        let controller = DesktopMiddleGestureController(); controllers.append(controller)
        return SidebarFixture(window: window, host: root, region: region, controller: controller,
                              calls: calls, point: point)
    }

    func testInstalledMonitorActsOverTheActualProductionSidebarList() throws {
        let fixture = try sidebarFixture(), point = fixture.point
        let end = NSPoint(x: point.x, y: point.y - 40)
        XCTAssertTrue(fixture.region.marker.convert(fixture.region.marker.bounds, to: nil).contains(end))
        try calibrateMonitorDelivery(in: fixture.window); fixture.controller.start()
        try sendThroughAppQueue(event(.otherMouseDown, at: point, in: fixture.window))
        try sendThroughAppQueue(event(.otherMouseDragged, at: end, in: fixture.window))
        XCTAssertEqual(fixture.calls.projects.count, 0, "real List held tracking cannot act")
        XCTAssertTrue(fixture.region.engine.previewText.contains("Next project"))
        try sendThroughAppQueue(event(.otherMouseUp, at: end, in: fixture.window))
        XCTAssertEqual(fixture.calls.projects.count, 1, "inert/absent monitor must fail the real List positive")
        XCTAssertEqual(fixture.calls.projects.first?.0, "fixture")
        XCTAssertEqual(fixture.calls.projects.first?.1, false); XCTAssertEqual(fixture.calls.projects.first?.2, 1)
    }

    func testReplacingPrimaryWithSameStringsCancelsHeldProductionSidebarOrigin() throws {
        let fixture = try sidebarFixture(), point = fixture.point
        func primary() -> DesktopMiddleGestureRegionNSView {
            let region = DesktopMiddleGestureRegionNSView(frame: NSRect(x: 360, y: 0, width: 440, height: 700))
            region.marker.paneID = "middle|" + ChatRegistry.storageKey(for: "fixture", secondary: false)
            region.engine.profile = fixture.region.engine.profile
            region.engine.paneKey = "fixture"; region.engine.project = "fixture"; region.engine.identity = "same"
            region.engine.available = { _ in true }; region.engine.perform = { fixture.calls.actions.append($0) }
            fixture.host.addSubview(region)
            return region
        }
        let original = primary()
        XCTAssertNil(fixture.controller.handle(try event(.otherMouseDown, at: point, in: fixture.window)))
        let end = NSPoint(x: point.x + 40, y: point.y)
        XCTAssertNil(fixture.controller.handle(try event(.otherMouseDragged, at: end, in: fixture.window)))
        XCTAssertTrue(fixture.region.engine.previewText.contains("Next tab"))
        original.removeFromSuperview()
        let replacement = primary()
        XCTAssertEqual(original.engine.identity, replacement.engine.identity)
        XCTAssertNotEqual(original.captureIdentity, replacement.captureIdentity)
        _ = fixture.controller.handle(try event(.otherMouseUp, at: end, in: fixture.window))
        XCTAssertEqual(fixture.calls.actions, [], "same semantic strings cannot certify the removed primary's origin")
    }

    func testEmptyMiddleCycleIsAbsorbedWithoutActionAndNextDragStillWorks() throws {
        let fixture = fixture(), point = NSPoint(x: 200, y: 180)
        XCTAssertNil(try handle(.otherMouseDown, point, fixture: fixture))
        XCTAssertNil(try handle(.otherMouseUp, point, fixture: fixture))
        XCTAssertEqual(fixture.calls.actions, [])
        try draw(fixture)
        XCTAssertEqual(fixture.calls.actions, [.nextTab])
    }

    func testSideButtonsAndOrdinaryButtonsPassThroughUntouched() throws {
        let fixture = fixture(), point = NSPoint(x: 200, y: 180)
        for button in [3, 4] {
            for type: NSEvent.EventType in [.otherMouseDown, .otherMouseDragged, .otherMouseUp] {
                let event = try event(type, at: point, in: fixture.window, button: button)
                XCTAssertTrue(fixture.controller.handle(event) === event)
            }
        }
        for (type, button): (NSEvent.EventType, Int) in [(.leftMouseDown, 0), (.rightMouseDown, 1)] {
            let event = try event(type, at: point, in: fixture.window, button: button)
            XCTAssertTrue(fixture.controller.handle(event) === event)
        }
        XCTAssertEqual(fixture.calls.actions, []); XCTAssertEqual(fixture.region.engine.previewText, "")
    }

    func testOutsideRegionsPassesThroughAndSmallestContainingRegionOwnsAction() throws {
        let fixture = fixture()
        let small = DesktopMiddleGestureRegionNSView(frame: NSRect(x: 100, y: 100, width: 200, height: 150))
        small.marker.paneID = "middle|sibling"; small.engine.profile = fixture.region.engine.profile
        small.engine.identity = "sibling"; small.engine.available = { _ in true }
        var sibling: [DesktopGestureAction] = []; small.engine.perform = { sibling.append($0) }
        fixture.sink.addSubview(small)
        try draw(fixture, previewEngine: small.engine)
        XCTAssertEqual(sibling, [.nextTab]); XCTAssertEqual(fixture.calls.actions, [])
        let outside = try event(.otherMouseDown, at: NSPoint(x: 800, y: 500), in: fixture.window)
        XCTAssertTrue(fixture.controller.handle(outside) === outside)
    }

    func testForeignWindowEventsCannotRetargetHeldOrigin() throws {
        let own = fixture(), other = fixture()
        try draw(own, release: false)
        let foreign = try event(.otherMouseDragged, at: NSPoint(x: 240, y: 180), in: other.window)
        XCTAssertNil(own.controller.handle(foreign), "an admitted middle cycle stays consumed after foreign-window cancellation")
        _ = try handle(.otherMouseUp, NSPoint(x: 240, y: 180), fixture: own)
        XCTAssertEqual(own.calls.actions, []); XCTAssertEqual(other.calls.actions, [])
        try draw(own); XCTAssertEqual(own.calls.actions, [.nextTab])
    }

    func testContextReplacementCancelsRatherThanRetargeting() throws {
        for markerChange in [false, true] {
            let fixture = fixture()
            try draw(fixture, release: false)
            if markerChange { fixture.region.marker.paneID = "middle|replacement" }
            else { fixture.region.engine.identity = "replacement" }
            fixture.region.engine.validateOrigin()
            _ = try handle(.otherMouseUp, NSPoint(x: 240, y: 180), fixture: fixture)
            XCTAssertEqual(fixture.calls.actions, [])
            try draw(fixture); XCTAssertEqual(fixture.calls.actions, [.nextTab])
        }
    }

    func testDisabledHiddenRemovedAndMissingOrDuplicateGateNeverAdmit() throws {
        for reason in ["disabled", "hidden", "removed", "blocked", "missing-gate", "duplicate-gate"] {
            let fixture = fixture()
            switch reason {
            case "disabled": fixture.region.engine.profile.setEnabled(false)
            case "hidden": fixture.region.isHidden = true
            case "removed": fixture.region.removeFromSuperview()
            case "blocked": fixture.gate.blocked = true
            case "missing-gate": fixture.gate.removeFromSuperview()
            default: fixture.sink.addSubview(DesktopMiddleGestureWindowGateNSView(frame: .zero))
            }
            for type: NSEvent.EventType in [.otherMouseDown, .otherMouseDragged, .otherMouseUp] {
                let event = try event(type, at: NSPoint(x: 200, y: 180), in: fixture.window)
                XCTAssertTrue(fixture.controller.handle(event) === event, reason)
            }
            XCTAssertEqual(fixture.calls.actions, [], reason)
        }
    }

    func testGateChangeCancelsHeldSequenceAndFreshSequenceCanAct() throws {
        let fixture = fixture()
        try draw(fixture, release: false); fixture.gate.blocked = true
        _ = try handle(.otherMouseUp, NSPoint(x: 240, y: 180), fixture: fixture)
        XCTAssertEqual(fixture.calls.actions, [])
        fixture.gate.blocked = false
        try draw(fixture); XCTAssertEqual(fixture.calls.actions, [.nextTab])
    }

    func testTransientGateBlockBetweenSamplesStillCancelsHeldSequence() throws {
        let fixture = fixture()
        try draw(fixture, release: false)
        fixture.gate.blocked = true; fixture.gate.blocked = false
        _ = try handle(.otherMouseUp, NSPoint(x: 240, y: 180), fixture: fixture)
        XCTAssertEqual(fixture.calls.actions, [], "a covering surface cannot disappear and revive the old origin")
        try draw(fixture); XCTAssertEqual(fixture.calls.actions, [.nextTab])
    }

    func testTransientProjectSwitcherCancelsAndFreshSequenceCanAct() throws {
        let fixture = fixture(), switcher = ProjectSwitcherState.shared
        XCTAssertFalse(switcher.isActive, "fixture cannot borrow another switcher session")
        defer { switcher.close() }
        try draw(fixture, release: false)
        switcher.open(entries: ["fixture", "sibling"]); switcher.close()
        _ = try handle(.otherMouseUp, NSPoint(x: 240, y: 180), fixture: fixture)
        XCTAssertEqual(fixture.calls.actions, [])
        try draw(fixture); XCTAssertEqual(fixture.calls.actions, [.nextTab])
    }

    func testUnregisteredWindowAndAttachedSheetNeverAdmitOrReviveOrigin() throws {
        let unregistered = fixture(registered: false)
        let event = try event(.otherMouseDown, at: NSPoint(x: 200, y: 180), in: unregistered.window)
        XCTAssertTrue(unregistered.controller.handle(event) === event)
        let fixture = fixture(), sheet = window()
        try draw(fixture, release: false)
        fixture.window.beginSheet(sheet)
        XCTAssertTrue(fixture.window.attachedSheet === sheet)
        _ = try handle(.otherMouseUp, NSPoint(x: 240, y: 180), fixture: fixture)
        XCTAssertEqual(fixture.calls.actions, [])
        let blockedDown = try self.event(.otherMouseDown, at: NSPoint(x: 200, y: 180), in: fixture.window)
        XCTAssertTrue(fixture.controller.handle(blockedDown) === blockedDown)
        fixture.window.endSheet(sheet); sheet.orderOut(nil)
        try draw(fixture); XCTAssertEqual(fixture.calls.actions, [.nextTab])
    }

    func testStopFinalizesCanceledCycleAndNextOriginCanAct() throws {
        let fixture = fixture()
        try draw(fixture, release: false); fixture.controller.stop()
        XCTAssertEqual(fixture.region.engine.previewText, "")
        _ = try handle(.otherMouseUp, NSPoint(x: 240, y: 180), fixture: fixture)
        XCTAssertEqual(fixture.calls.actions, [])
        try draw(fixture); XCTAssertEqual(fixture.calls.actions, [.nextTab])
    }

    func testFreshDownAfterLostReleaseRetiresOldOriginWithoutDispatch() throws {
        let original = fixture(), next = fixture()
        try draw(original, release: false)
        for (type, point): (NSEvent.EventType, NSPoint) in [(.otherMouseDown, NSPoint(x: 200, y: 180)),
            (.otherMouseDragged, NSPoint(x: 240, y: 180)), (.otherMouseUp, NSPoint(x: 240, y: 180))] {
            XCTAssertNil(original.controller.handle(try event(type, at: point, in: next.window)))
        }
        XCTAssertEqual(original.calls.actions, []); XCTAssertEqual(original.region.engine.previewText, "")
        XCTAssertEqual(next.calls.actions, [.nextTab])
    }

    func testProfileRevisionAndWindowDeactivationCancelHeldAction() throws {
        for revision in [true, false] {
            let fixture = fixture()
            try draw(fixture, release: false)
            if revision { fixture.region.engine.profile.setActionEnabled(.nextTab, false) }
            else { NotificationCenter.default.post(name: NSWindow.didResignKeyNotification, object: fixture.window) }
            XCTAssertEqual(fixture.region.engine.previewText, "")
            _ = try handle(.otherMouseUp, NSPoint(x: 240, y: 180), fixture: fixture)
            XCTAssertEqual(fixture.calls.actions, [])
        }
    }

    func testEscapeThroughInstalledKeyMonitorCancelsHeldAction() throws {
        let fixture = fixture()
        try calibrateMonitorDelivery(in: fixture.window, includeKey: true)
        try draw(fixture, release: false)
        let escape = try escapeEvent(in: fixture.window)
        try sendThroughAppQueue(escape)
        XCTAssertEqual(fixture.region.engine.previewText, "")
        _ = try handle(.otherMouseUp, NSPoint(x: 240, y: 180), fixture: fixture)
        XCTAssertEqual(fixture.calls.actions, [])
    }

    func testGestureOnlyMarkerLeavesExistingFindMarkerAndRouteUnchanged() throws {
        let fixture = fixture(), project = "middle-find-" + UUID().uuidString
        let shortcut = PaneMarkerNSView(frame: fixture.sink.bounds)
        shortcut.paneID = FindShortcutController.Pane.companion(project).markerID
        fixture.sink.addSubview(shortcut)
        XCTAssertEqual(PaneMarkerNSView.all(in: fixture.sink).count, 1)
        XCTAssertEqual(PaneMarkerNSView.all(in: fixture.sink, includingGestureOnly: true).count, 2)
        XCTAssertNil(FindShortcutController.Pane(markerID: fixture.region.marker.paneID))
        let click = try event(.leftMouseDown, at: NSPoint(x: 200, y: 180), in: fixture.window, button: 0)
        XCTAssertTrue(FindShortcutController.shared.handle(click, in: fixture.window) === click)
        XCTAssertTrue(FindShortcutController.shared.activePaneMarker(in: fixture.window) === shortcut)
        var routed: [String] = []
        let token = NotificationCenter.default.addObserver(forName: .commandemRoadmapFind, object: nil, queue: .main) {
            notification in MainActor.assumeIsolated { if let pane = notification.userInfo?["pane"] as? String { routed.append(pane) } }
        }
        defer { NotificationCenter.default.removeObserver(token) }
        let key = try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: .command,
            timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: fixture.window.windowNumber,
            context: nil, characters: "f", charactersIgnoringModifiers: "f", isARepeat: false, keyCode: 3))
        XCTAssertNil(FindShortcutController.shared.handle(key, in: fixture.window))
        XCTAssertEqual(routed, [ChatRegistry.storageKey(for: project, secondary: true)])
        XCTAssertEqual(fixture.calls.actions, [])
    }

    func testActualStripDrawingHasNoStaleGestureInstructions() throws {
        let fixture = fixture()
        let strip = DesktopGesturePadNSView(frame: NSRect(x: 0, y: 0, width: 600, height: 26))
        strip.profile = DesktopGestureProfile(); fixture.sink.addSubview(strip)
        for enabled in [false, true] {
            strip.profile.setEnabled(enabled)
            let bitmap = try XCTUnwrap(strip.bitmapImageRepForCachingDisplay(in: strip.bounds))
            strip.cacheDisplay(in: strip.bounds, to: bitmap)
            let label = strip.accessibilityLabel() ?? ""
            XCTAssertFalse(label.contains("Mouse gestures disabled"))
            XCTAssertFalse(label.contains("Right-drag here"))
            if let directory = ProcessInfo.processInfo.environment["COMMANDEM_GESTURE_FIXTURE_DIR"] {
                try XCTUnwrap(bitmap.representation(using: .png, properties: [:])).write(to:
                    URL(fileURLWithPath: directory).appendingPathComponent("middle-neutral-strip-\(enabled ? "enabled" : "disabled").png"))
            }
        }
    }
}
