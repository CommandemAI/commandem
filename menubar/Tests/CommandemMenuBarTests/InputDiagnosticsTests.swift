import XCTest
@testable import CommandemMenuBar

final class InputDiagnosticsTests: XCTestCase {
    private let snap = InputStateSnapshot(
        keyWindow: "1:NSWindow", mainWindow: "1:NSWindow", appActive: true,
        modalWindow: "none", modalSessionRunning: false, currentEventType: "1",
        currentEventTimestamp: 12.5, menuTracking: false, menuTrackingSince: 0,
        dragInferred: false, pressedMouseButtons: 0, windowUnderMouse: "none",
        windowUnderMouseIgnoresMouse: false, firstResponder: "NSTextView",
        hostConstraintsSwallowed: 37600, hostConstraintsPassed: 4)

    func testRecordCarriesEveryField() {
        let line = InputStateRecord.line(snap, reason: "manual", at: Date(), capture: "window-latest.png")
        for key in ["keyWindow=", "mainWindow=", "appActive=", "modalWindow=",
                    "modalSessionRunning=", "currentEventType=", "currentEventTimestamp=",
                    "menuTracking=", "dragInferred=", "pressedMouseButtons=",
                    "windowUnderMouse=", "windowUnderMouseIgnoresMouseEvents=",
                    "firstResponder=NSTextView", "hostconstraints=swallowed:37600",
                    "menuBegin=", "menuEnd=", "rightMouseDown=", "attachedSheet=", "capture="] {
            XCTAssertTrue(line.contains(key), key)
        }
        XCTAssertTrue(line.contains("INPUT-STATE"))
        XCTAssertTrue(InputStateRecord.line(snap, reason: "suspect", at: Date(), capture: "x")
            .contains("INPUT-DEAD-SUSPECT"))
    }

    func testDetectorTriggersAfterThresholdWithinWindow() {
        var d = InputDeadDetector()
        for i in 0..<4 { XCTAssertFalse(d.mouseDown(at: Double(i))) }
        XCTAssertTrue(d.mouseDown(at: 4))
    }

    func testDetectorIgnoresSlowClicksAndResetsOnActivity() {
        var d = InputDeadDetector()
        for i in 0..<10 { XCTAssertFalse(d.mouseDown(at: Double(i) * 10)) }
        var e = InputDeadDetector()
        for i in 0..<4 { _ = e.mouseDown(at: Double(i)) }
        e.activity()
        XCTAssertFalse(e.mouseDown(at: 4))
    }

    func testDetectorRateLimits() {
        var d = InputDeadDetector()
        var fired = 0
        for i in 0..<30 where d.mouseDown(at: Double(i)) { fired += 1 }
        XCTAssertEqual(fired, 1)
        XCTAssertTrue((0..<5).map { d.mouseDown(at: 200 + Double($0)) }.contains(true))
    }

    func testRouteMatchesInputStateOnly() {
        XCTAssertTrue(WindowDiagnosticRoute.isInputState(URL(string: "commandem://diagnostics/input-state")!))
        XCTAssertFalse(WindowDiagnosticRoute.isInputState(URL(string: "commandem://diagnostics/capture-window")!))
    }
}

extension InputDiagnosticsTests {
    @MainActor
    func testManualRecordPersistsWhileUtilityIsBlocked() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: root) }

        let parent = root.appendingPathComponent("diagnostics")
        try FileManager.default.createDirectory(at: parent, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        let existing = parent.appendingPathComponent("input-state.log")
        try Data("existing\n".utf8).write(to: existing)
        try FileManager.default.setAttributes([.posixPermissions: 0o644], ofItemAtPath: existing.path)

        let utility = DispatchQueue(label: "input-diagnostics-fixture-utility", qos: .utility)
        let resume = DispatchSemaphore(value: 0)
        var resumed = false
        defer { if !resumed { resume.signal() } }
        utility.async { resume.wait() }
        let start = ContinuousClock.now
        let result = await withCheckedContinuation { continuation in
            InputDiagnostics().record(reason: "manual", capture: false, supportDirectory: root, utility: utility) {
                continuation.resume(returning: $0)
            }
        }
        XCTAssertLessThan(ContinuousClock.now - start, .milliseconds(2200))
        let log = try result.get()
        let lines = try String(contentsOf: log, encoding: .utf8).split(separator: "\n")
        XCTAssertEqual(lines.count, 2)
        XCTAssertEqual(lines.first, "existing")
        XCTAssertTrue(lines.last?.contains("utility:timed-out") == true)
        XCTAssertTrue(lines.last?.contains("main:timed-out") == false)
        for field in ["userInitiated:", "background:", "execPerf:", "task:", "threads=", "oldestCapture="] {
            XCTAssertTrue(lines.last?.contains(field) == true, field)
        }
        resumed = true
        resume.signal()
        await withCheckedContinuation { continuation in
            utility.async { continuation.resume() }
        }
        XCTAssertEqual(try String(contentsOf: log, encoding: .utf8).split(separator: "\n").count, 2)
    }

    func testRenderLogRotationRetainsOnePreviousGeneration() throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: root) }
        let current = root.appendingPathComponent("render_storms.log")
        let previous = current.appendingPathExtension("previous")
        try Data("older".utf8).write(to: previous)
        try Data("oversized".utf8).write(to: current)

        RenderWatch.rotateIfNeeded(current, maxBytes: 4)
        RenderWatch.appendAtomically(Data("new".utf8), to: current)
        RenderWatch.rotateIfNeeded(current, maxBytes: 4)

        XCTAssertEqual(try String(contentsOf: previous, encoding: .utf8), "oversized")
        XCTAssertEqual(try String(contentsOf: current, encoding: .utf8), "new")
    }

    @MainActor
    func testManualRecordReportsAnAppendFailure() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        let obstruction = root.appendingPathComponent("diagnostics/input-state.log")
        try FileManager.default.createDirectory(at: obstruction, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let result = await withCheckedContinuation { continuation in
            InputDiagnostics().record(reason: "manual", capture: false, supportDirectory: root) {
                continuation.resume(returning: $0)
            }
        }
        if case .success = result { XCTFail("A refused append must reach the manual route as a failure") }
        XCTAssertTrue(try FileManager.default.contentsOfDirectory(atPath: obstruction.path).isEmpty)
    }
}
