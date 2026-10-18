import AppKit
import GestureContract
import XCTest
@testable import CommandemMenuBar

/// Actual engine lifecycle observations; all effects are local inert counters.
/// Context/result values are transient assertions, never encoded or printed.
@MainActor
final class DesktopGestureObservationTests: XCTestCase {
    private final class QuietWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    private final class Log {
        var starts: [(UInt64, InvocationContext)] = []
        var terminals: [(UInt64, GestureRelease)] = []
        var order: [String] = []
        func record(_ observation: DesktopGestureCycleObservation) {
            switch observation.event {
            case .started(let context): starts.append((observation.cycle, context))
            case .terminal(let result): terminals.append((observation.cycle, result))
            }
        }
    }
    @MainActor
    private final class Fixture {
        let window: NSWindow
        let host = NSView(frame: NSRect(x: 0, y: 0, width: 600, height: 300))
        let engine = DesktopGesturePadNSView(frame: .zero)
        var actions: [DesktopGestureAction] = []
        var nativeClicks = 0
        private var number = 14000
        init() {
            _ = NSApplication.shared
            window = QuietWindow(contentRect: NSRect(x: -10000, y: -10000, width: 600, height: 300),
                styleMask: [.titled], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host; host.addSubview(engine)
            engine.profile = DesktopGestureProfile(defaults: nil)
            engine.profile.setEnabled(true)
            engine.identity = "original"; engine.paneKey = "local-observer-fixture"
            engine.perform = { [weak self] in self?.actions.append($0) }
            engine.nativeClick = { [weak self] _ in self?.nativeClicks += 1 }
        }
        func event(_ type: NSEvent.EventType, x: CGFloat = 100) throws -> NSEvent {
            number += 1
            return try XCTUnwrap(NSEvent.mouseEvent(with: type, location: NSPoint(x: x, y: 100),
                modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                windowNumber: window.windowNumber, context: nil, eventNumber: number, clickCount: 1, pressure: 1))
        }
        func down() throws { engine.rightMouseDown(with: try event(.rightMouseDown)) }
        func drag() throws { engine.rightMouseDragged(with: try event(.rightMouseDragged, x: 140)) }
        func up(x: CGFloat = 100) throws { engine.rightMouseUp(with: try event(.rightMouseUp, x: x)) }
        var overlayPresent: Bool { host.subviews.contains { $0 !== engine } }
        func close() {
            engine.cancel(.viewRemoved)
            if let release = try? event(.rightMouseUp) { engine.rightMouseUp(with: release) }
            engine.cycleObserver = nil
            window.orderOut(nil); window.contentView = nil; window.close()
        }
    }
    private func assertOneTerminal(_ log: Log, result: GestureReleaseResult,
                                   file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertEqual(log.starts.count, 1, file: file, line: line)
        XCTAssertEqual(log.terminals.count, 1, file: file, line: line)
        guard let start = log.starts.first, let terminal = log.terminals.first else { return }
        XCTAssertEqual(terminal.0, start.0, file: file, line: line)
        XCTAssertEqual(terminal.1.context, start.1, file: file, line: line)
        XCTAssertEqual(terminal.1.result, result, file: file, line: line)
    }

    func testDirectCancelKeepsFirstReasonOnceThroughRelease() throws {
        let fixture = Fixture(); defer { fixture.close() }
        let log = Log()
        fixture.engine.cycleObserver = { [weak fixture] observation in
            log.record(observation)
            if case .terminal = observation.event { XCTAssertFalse(fixture?.overlayPresent ?? true) }
        }
        try fixture.down(); XCTAssertTrue(fixture.overlayPresent)
        fixture.engine.cancel(.escape)
        assertOneTerminal(log, result: .cancelled(.escape))
        fixture.engine.cancel(.windowChanged)
        try fixture.up(); try fixture.up()
        assertOneTerminal(log, result: .cancelled(.escape))
        XCTAssertEqual(fixture.actions, []); XCTAssertEqual(fixture.nativeClicks, 0)
    }

    func testMoveRetainsActualSessionChangeInsteadOfCleanupLabel() throws {
        let fixture = Fixture(); defer { fixture.close() }
        let log = Log(); fixture.engine.cycleObserver = { log.record($0) }
        try fixture.down()
        fixture.engine.identity = "replacement"
        try fixture.drag()
        assertOneTerminal(log, result: .cancelled(.sessionChanged))
        try fixture.up(x: 140)
        assertOneTerminal(log, result: .cancelled(.sessionChanged))
        XCTAssertFalse(fixture.overlayPresent)
        XCTAssertEqual(fixture.actions, []); XCTAssertEqual(fixture.nativeClicks, 0)
    }

    func testActualClockRetainsSessionChangeInsteadOfCleanupTimeout() throws {
        let fixture = Fixture(); defer { fixture.close() }
        let log = Log(); fixture.engine.cycleObserver = { log.record($0) }
        try fixture.down()
        fixture.engine.identity = "replacement"
        let deadline = Date().addingTimeInterval(5)
        while log.terminals.isEmpty && Date() < deadline {
            RunLoop.main.run(until: min(deadline, Date().addingTimeInterval(0.01)))
        }
        assertOneTerminal(log, result: .cancelled(.sessionChanged))
        try fixture.up()
        assertOneTerminal(log, result: .cancelled(.sessionChanged))
        XCTAssertFalse(fixture.overlayPresent)
        XCTAssertEqual(fixture.actions, []); XCTAssertEqual(fixture.nativeClicks, 0)
    }

    func testRecognizedReleaseLatchesBeforeReentrantCancelAndNotifiesAfterCleanup() throws {
        let fixture = Fixture(); defer { fixture.close() }
        let log = Log()
        fixture.engine.cycleObserver = { [weak fixture] observation in
            log.record(observation)
            if case .terminal = observation.event {
                log.order.append("terminal")
                XCTAssertFalse(fixture?.overlayPresent ?? true)
            }
        }
        fixture.engine.perform = { [weak fixture] action in
            log.order.append("action")
            fixture?.actions.append(action)
            XCTAssertTrue(log.terminals.isEmpty, "release observer must wait for cleanup")
            fixture?.engine.cancel(.escape) // Stored recognizer still has pre-release state.
            XCTAssertTrue(log.terminals.isEmpty, "reentrant cancel must not publish early")
        }
        try fixture.down(); try fixture.drag(); try fixture.up(x: 140)
        XCTAssertEqual(log.order, ["action", "terminal"])
        XCTAssertEqual(fixture.actions, [.nextTab]); XCTAssertEqual(fixture.nativeClicks, 0)
        XCTAssertEqual(log.terminals.count, 1)
        guard let terminal = log.terminals.first else { return }
        guard case .recognized(let input) = terminal.1.result else {
            return XCTFail("reentrant cancellation must not replace actual recognized release")
        }
        XCTAssertEqual(input.pattern, .stroke(try GestureStroke(directions: [.right])))
        XCTAssertEqual(terminal.0, log.starts.first?.0)
        XCTAssertEqual(terminal.1.context, log.starts.first?.1)
        try fixture.up(x: 140)
        XCTAssertEqual(log.terminals.count, 1); XCTAssertEqual(fixture.actions, [.nextTab])
    }

    func testEmptyReleaseNotifiesAfterNativeCallbackAndOverlayCleanup() throws {
        let fixture = Fixture(); defer { fixture.close() }
        let log = Log()
        fixture.engine.nativeClick = { [weak fixture] _ in
            log.order.append("native")
            fixture?.nativeClicks += 1
            XCTAssertTrue(fixture?.overlayPresent ?? false, "actual native callback precedes finish")
            XCTAssertTrue(log.terminals.isEmpty)
        }
        fixture.engine.cycleObserver = { [weak fixture] observation in
            log.record(observation)
            if case .terminal = observation.event {
                log.order.append("terminal")
                XCTAssertFalse(fixture?.overlayPresent ?? true, "terminal follows actual finish")
            }
        }
        try fixture.down(); try fixture.up(); try fixture.up()
        assertOneTerminal(log, result: .empty)
        XCTAssertEqual(log.order, ["native", "terminal"])
        XCTAssertEqual(fixture.nativeClicks, 1); XCTAssertEqual(fixture.actions, [])
    }

    func testCapturedObserverAndDistinctCycleSurviveReplacementAndObserverReentry() throws {
        let fixture = Fixture(); defer { fixture.close() }
        let first = Log(), second = Log()
        fixture.engine.cycleObserver = { [weak fixture] observation in
            first.record(observation)
            if case .terminal = observation.event { fixture?.engine.cancel(.viewRemoved) }
        }
        try fixture.down()
        fixture.engine.cycleObserver = { second.record($0) }
        fixture.engine.cancel(.escape)
        assertOneTerminal(first, result: .cancelled(.escape))
        XCTAssertTrue(second.starts.isEmpty); XCTAssertTrue(second.terminals.isEmpty)
        try fixture.up()
        fixture.engine.identity = "second"
        try fixture.down(); fixture.engine.cancel(.windowChanged); try fixture.up()
        assertOneTerminal(second, result: .cancelled(.windowChanged))
        XCTAssertNotEqual(first.starts.first?.0, second.starts.first?.0)
        XCTAssertNotEqual(first.starts.first?.1, second.starts.first?.1)
        XCTAssertEqual(first.terminals.count, 1)
        XCTAssertEqual(fixture.actions, []); XCTAssertEqual(fixture.nativeClicks, 0)
    }

    func testNilDefaultRetainsExistingEmptyDrawCancelAndUnavailableEffects() throws {
        let fixture = Fixture(); defer { fixture.close() }
        XCTAssertNil(fixture.engine.cycleObserver)
        try fixture.down(); try fixture.up()
        XCTAssertEqual(fixture.nativeClicks, 1); XCTAssertEqual(fixture.actions, [])
        try fixture.down(); try fixture.drag(); try fixture.up(x: 140)
        XCTAssertEqual(fixture.actions, [.nextTab]); XCTAssertEqual(fixture.nativeClicks, 1)
        try fixture.down(); fixture.engine.cancel(.escape); try fixture.up()
        fixture.engine.available = { _ in false }
        try fixture.down(); try fixture.drag(); try fixture.up(x: 140)
        XCTAssertEqual(fixture.actions, [.nextTab]); XCTAssertEqual(fixture.nativeClicks, 1)
        XCTAssertNil(fixture.engine.cycleObserver)
    }
}
