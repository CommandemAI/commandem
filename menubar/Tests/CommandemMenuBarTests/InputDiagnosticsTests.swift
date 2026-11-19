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
                    "firstResponder=NSTextView", "hostconstraints=swallowed:37600", "capture="] {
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
