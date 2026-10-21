import XCTest
@testable import CommandemMenuBar

// Tests for the extracted pure-logic functions in CommandemDialogs:
// palette matching, agent phase colors, project dot color / status
// label, and activity event tones. No SwiftUI, no model -- just the
// decision trees the views delegate to.
final class CommandemDialogsTests: XCTestCase {

    // MARK: - paletteMatch

    func testPaletteMatchEmptyQueryMatchesAnything() {
        XCTAssertTrue(paletteMatch(title: "Go to commandem", query: ""))
        XCTAssertTrue(paletteMatch(title: "", query: ""))
    }

    func testPaletteMatchSingleTokenSubstring() {
        XCTAssertTrue(paletteMatch(title: "Go to commandem", query: "com"))
        XCTAssertTrue(paletteMatch(title: "Go to commandem", query: "go"))
    }

    func testPaletteMatchIsCaseInsensitive() {
        // The query is expected to be pre-lowercased by the caller
        // (CommandPaletteView.filtered does this). The title is
        // lowercased inside paletteMatch.
        XCTAssertTrue(paletteMatch(title: "Go to Commandem", query: "commandem"))
        XCTAssertTrue(paletteMatch(title: "GO TO COMMANDEM", query: "commandem"))
    }

    func testPaletteMatchMultipleTokensAllMustMatch() {
        // Both tokens present.
        XCTAssertTrue(paletteMatch(title: "commandem - Open in claude", query: "commandem claude"))
        // Second token missing.
        XCTAssertFalse(paletteMatch(title: "commandem - Open in claude", query: "commandem vscode"))
    }

    func testPaletteMatchNoMatchReturnsEmpty() {
        XCTAssertFalse(paletteMatch(title: "Go to commandem", query: "beacon"))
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
        for phase in ["planning", "executing", "waiting_quota", "running"] {
            XCTAssertEqual(agentPhaseColor(phase), .blue,
                           "\(phase) should be blue")
        }
    }

    func testAgentPhaseColorAwaitingPhases() {
        XCTAssertEqual(agentPhaseColor("awaiting-approval"), .orange)
        XCTAssertEqual(agentPhaseColor("planned"), .orange)
    }

    // Mission m-fed79cd3 fix: a bare `.done` phase carries no verification
    // evidence, so it must NOT presume the confident green a receipt's
    // actual gate/test result earns -- the exact done/verified collapse
    // this Mission's design doc convicted. Updated from the old
    // `XCTAssertEqual(agentPhaseColor("done"), .green)` (which pinned the
    // bug: EVERY `.done` run rendered the same green regardless of whether
    // anything was ever evaluated).
    func testAgentPhaseColorDoneWithNoTrustIsQuietNotGreen() {
        XCTAssertEqual(agentPhaseColor("done"), TrustGlyph.forTrust(MissionTrustVocab.ungated.rawValue).color)
        XCTAssertNotEqual(agentPhaseColor("done"), .green)
    }

    func testAgentPhaseColorDoneWithVerifiedTrustIsGreen() {
        XCTAssertEqual(agentPhaseColor("done", trust: MissionTrustVocab.verified.rawValue), StatusPalette.good)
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
                      vscodeOpen: Bool? = nil) -> CommandemProject {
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
            CommandemProject.self, from: json.data(using: .utf8)!)
    }
}
