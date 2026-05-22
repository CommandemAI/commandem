import XCTest
@testable import PolarisMenuBar

// Tests for the extracted pure-logic functions in PolarisDialogs:
// palette matching, agent phase colors, project dot color / status
// label, and activity event tones. No SwiftUI, no model -- just the
// decision trees the views delegate to.
final class PolarisDialogsTests: XCTestCase {

    // MARK: - paletteMatch

    func testPaletteMatchEmptyQueryMatchesAnything() {
        XCTAssertTrue(paletteMatch(title: "Go to polaris", query: ""))
        XCTAssertTrue(paletteMatch(title: "", query: ""))
    }

    func testPaletteMatchSingleTokenSubstring() {
        XCTAssertTrue(paletteMatch(title: "Go to polaris", query: "pol"))
        XCTAssertTrue(paletteMatch(title: "Go to polaris", query: "go"))
    }

    func testPaletteMatchIsCaseInsensitive() {
        // The query is expected to be pre-lowercased by the caller
        // (CommandPaletteView.filtered does this). The title is
        // lowercased inside paletteMatch.
        XCTAssertTrue(paletteMatch(title: "Go to Polaris", query: "polaris"))
        XCTAssertTrue(paletteMatch(title: "GO TO POLARIS", query: "polaris"))
    }

    func testPaletteMatchMultipleTokensAllMustMatch() {
        // Both tokens present.
        XCTAssertTrue(paletteMatch(title: "polaris - Open in claude", query: "polaris claude"))
        // Second token missing.
        XCTAssertFalse(paletteMatch(title: "polaris - Open in claude", query: "polaris vscode"))
    }

    func testPaletteMatchNoMatchReturnsEmpty() {
        XCTAssertFalse(paletteMatch(title: "Go to polaris", query: "beacon"))
    }

    func testPaletteMatchTokenOrderDoesNotMatter() {
        XCTAssertTrue(paletteMatch(title: "beacon - Run", query: "run beacon"))
        XCTAssertTrue(paletteMatch(title: "beacon - Run", query: "beacon run"))
    }

    // MARK: - agentPhaseColor

    func testAgentPhaseColorQueued() {
        XCTAssertEqual(agentPhaseColor("queued"), .secondary)
    }

    func testAgentPhaseColorLivePhases() {
        for phase in ["planning", "executing", "running"] {
            XCTAssertEqual(agentPhaseColor(phase), .blue,
                           "\(phase) should be blue")
        }
    }

    func testAgentPhaseColorAwaitingPhases() {
        XCTAssertEqual(agentPhaseColor("awaiting-approval"), .orange)
        XCTAssertEqual(agentPhaseColor("planned"), .orange)
    }

    func testAgentPhaseColorDone() {
        XCTAssertEqual(agentPhaseColor("done"), .green)
    }

    func testAgentPhaseColorTerminalFailure() {
        XCTAssertEqual(agentPhaseColor("failed"), .red)
        XCTAssertEqual(agentPhaseColor("killed"), .red)
    }

    func testAgentPhaseColorUnknownFallsToSecondary() {
        XCTAssertEqual(agentPhaseColor("mystery"), .secondary)
    }

    // MARK: - projectDotColor + projectStatusLabel

    func testProjectDotColorCheckFailing() {
        let p = proj("X", checkOK: false)
        XCTAssertEqual(projectDotColor(p), .orange)
        XCTAssertEqual(projectStatusLabel(p), "needs attention")
    }

    func testProjectDotColorError() {
        let p = proj("X", error: "kaboom")
        XCTAssertEqual(projectDotColor(p), .orange)
        XCTAssertEqual(projectStatusLabel(p), "needs attention")
    }

    func testProjectDotColorRunningPID() {
        let p = proj("X", runningPID: 123)
        XCTAssertEqual(projectDotColor(p), .blue)
        XCTAssertEqual(projectStatusLabel(p), "active")
    }

    func testProjectDotColorVSCodeOpen() {
        let p = proj("X", vscodeOpen: true)
        XCTAssertEqual(projectDotColor(p), .blue)
        XCTAssertEqual(projectStatusLabel(p), "active")
    }

    func testProjectDotColorIdle() {
        let p = proj("X")
        XCTAssertEqual(projectDotColor(p), .secondary)
        XCTAssertEqual(projectStatusLabel(p), "idle")
    }

    // MARK: - activityEventTone

    func testEventToneDetailOKTrue() {
        let (color, icon) = activityEventTone(event: "anything", detailOK: true)
        XCTAssertEqual(color, .green)
        XCTAssertEqual(icon, "checkmark.circle.fill")
    }

    func testEventToneDetailOKFalse() {
        let (color, icon) = activityEventTone(event: "anything", detailOK: false)
        XCTAssertEqual(color, .red)
        XCTAssertEqual(icon, "xmark.octagon.fill")
    }

    func testEventToneCheckFailed() {
        let (color, icon) = activityEventTone(event: "check_failed", detailOK: nil)
        XCTAssertEqual(color, .red)
        XCTAssertEqual(icon, "xmark.octagon.fill")
    }

    func testEventToneRecovered() {
        let (color, icon) = activityEventTone(event: "check_recovered", detailOK: nil)
        XCTAssertEqual(color, .green)
        XCTAssertEqual(icon, "checkmark.circle.fill")
    }

    func testEventToneFinished() {
        let (color, icon) = activityEventTone(event: "long_run_finished", detailOK: nil)
        XCTAssertEqual(color, .orange)
        XCTAssertEqual(icon, "flag.fill")
    }

    func testEventToneAgent() {
        let (color, icon) = activityEventTone(event: "agent_planning", detailOK: nil)
        XCTAssertEqual(color, .blue)
        XCTAssertEqual(icon, "brain")
    }

    func testEventToneEnqueue() {
        let (color, icon) = activityEventTone(event: "enqueue_task", detailOK: nil)
        XCTAssertEqual(color, .blue)
        XCTAssertEqual(icon, "brain")
    }

    func testEventToneFallback() {
        let (color, icon) = activityEventTone(event: "something_mundane", detailOK: nil)
        XCTAssertEqual(color, .secondary)
        XCTAssertEqual(icon, "circle.fill")
    }

    func testEventToneDetailOverridesKeyword() {
        // detail.ok = true should win even when the event string
        // contains "fail".
        let (color, _) = activityEventTone(event: "check_failed", detailOK: true)
        XCTAssertEqual(color, .green)
    }

    // MARK: - helper

    private func proj(_ name: String,
                      runningPID: Int? = nil,
                      checkOK: Bool? = nil,
                      error: String? = nil,
                      vscodeOpen: Bool? = nil) -> PolarisProject {
        var fields = [
            "\"name\":\"\(name)\"",
            "\"working_dir\":\"/tmp/\(name)\"",
        ]
        if let runningPID { fields.append("\"running_pid\":\(runningPID)") }
        if let checkOK { fields.append("\"check_ok\":\(checkOK)") }
        if let error { fields.append("\"error\":\"\(error)\"") }
        if let vscodeOpen { fields.append("\"vscode_open\":\(vscodeOpen)") }
        let json = "{" + fields.joined(separator: ",") + "}"
        return try! JSONDecoder().decode(
            PolarisProject.self, from: json.data(using: .utf8)!)
    }
}
