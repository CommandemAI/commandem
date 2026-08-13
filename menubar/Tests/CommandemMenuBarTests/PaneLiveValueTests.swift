import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Contracts for the live-value bridge (the field-day wedge fix): the pane
/// gets the box's value only once it matches the pane's identity, and the
/// identity-only key really does ignore every volatile field.
final class PaneLiveValueTests: XCTestCase {

    private func project(_ name: String, checkOK: Bool = true) -> CommandemProject {
        let obj: [String: Any] = ["name": name, "working_dir": "/tmp/\(name)",
                                  "check_ok": checkOK, "bucket": "active"]
        let data = try! JSONSerialization.data(withJSONObject: obj)
        return try! JSONDecoder().decode(CommandemProject.self, from: data)
    }

    func testLiveValuePrefersBoxOnceIdentityMatches() {
        let initial = project("alpha")
        let fresher = project("alpha", checkOK: false)
        XCTAssertEqual(PaneRoot<Text>.liveValue(boxed: fresher, initial: initial).checkOK,
                       false, "a caught-up box delivers the live value")
    }

    func testLiveValueFallsBackAcrossAProjectSwitch() {
        let initial = project("beta")
        let stale = project("alpha")
        XCTAssertEqual(PaneRoot<Text>.liveValue(boxed: stale, initial: initial).name,
                       "beta", "a box still holding the PREVIOUS project must not leak into the new pane")
        let unseeded: CommandemProject? = nil
        XCTAssertEqual(PaneRoot<Text>.liveValue(boxed: unseeded, initial: initial).name,
                       "beta", "an unseeded box falls back to the captured initial")
    }
    // The write gate: the box updates exactly when the OLD volatile key would
    // have remounted -- and never on tick-only churn (the census regression
    // the first version of this fix shipped and caught).
    func testDisplayDeltaIgnoresTickChurn() {
        let a = project("alpha")
        var obj: [String: Any] = ["name": "alpha", "working_dir": "/tmp/alpha",
                                  "check_ok": true, "bucket": "active",
                                  "running_elapsed": "42s",
                                  "last_action_summary": "edited a file"]
        let data = try! JSONSerialization.data(withJSONObject: obj)
        let ticked = try! JSONDecoder().decode(CommandemProject.self, from: data)
        XCTAssertFalse(CommandemWindowView.paneDisplayDelta(a, ticked),
                       "elapsed/summary churn must not write the box")
        XCTAssertTrue(CommandemWindowView.paneDisplayDelta(a, project("alpha", checkOK: false)),
                      "a check flip must write the box (the pane displays it)")
        let none: CommandemProject? = nil
        XCTAssertTrue(CommandemWindowView.paneDisplayDelta(none, a))
        XCTAssertFalse(CommandemWindowView.paneDisplayDelta(none, none))
    }

}
