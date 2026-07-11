import XCTest
@testable import CommandemMenuBar

// Tests for CommandemStream's contextual attentionReason. The
// notification body depends on this turning a snapshot row into a
// short, actionable phrase ("finished (<log>)", "agent plan ready
// for review", etc.) so each branch deserves a pin.
final class CommandemStreamTests: XCTestCase {

    func testReasonFinishedLongRun() {
        // running_pid is nil (process exited) AND last_completion is
        // set (the run completed) -- the case the user's earlier #9
        // brainstorm item was specifically after.
        let p = project(name: "Acme Research",
                        runningPID: nil,
                        lastCompletion: "s130_25yr_results.log")
        XCTAssertEqual(reason(in: [p], for: "Acme Research"),
                       "finished (s130_25yr_results.log)")
    }

    func testReasonStillRunningIsNotFinished() {
        // running_pid present -> the job is still in flight. The
        // notification reason must NOT say "finished" -- that bait
        // would mislead the user into thinking it's done.
        let p = project(name: "X", runningPID: 12345,
                        lastCompletion: "older.log")
        XCTAssertNotEqual(reason(in: [p], for: "X"),
                          "finished (older.log)")
    }

    func testReasonAgentPlanned() {
        let p = project(name: "P", agentPhase: "planned")
        XCTAssertEqual(reason(in: [p], for: "P"),
                       "agent plan ready for review")
    }

    func testReasonAgentAwaitingApproval() {
        // The wire value is "awaiting-approval" (hyphen). This test used
        // to feed "awaiting_approval" (underscore) and passed only because
        // the code under test shared the same typo -- the drift the
        // WireVocab contract test now prevents.
        let p = project(name: "P", agentPhase: "awaiting-approval")
        XCTAssertEqual(reason(in: [p], for: "P"),
                       "agent awaiting approval")
    }

    func testReasonGhSinglePR() {
        let p = project(name: "P", awaitingReview: 1)
        XCTAssertEqual(reason(in: [p], for: "P"),
                       "has a PR awaiting your review")
    }

    func testReasonGhMultiplePRs() {
        let p = project(name: "P", awaitingReview: 4)
        XCTAssertEqual(reason(in: [p], for: "P"),
                       "has 4 PRs awaiting your review")
    }

    func testReasonCheckFailing() {
        let p = project(name: "P", checkOK: false)
        XCTAssertEqual(reason(in: [p], for: "P"), "check failing")
    }

    func testReasonExplicitError() {
        let p = project(name: "P", error: "compile broke")
        XCTAssertEqual(reason(in: [p], for: "P"),
                       "error: compile broke")
    }

    func testReasonUnknownProjectFallsBack() {
        // A snapshot might lag the attention_enter event; the project
        // could briefly not be in model.projects. The fallback to
        // "needs attention" preserves the old behavior.
        XCTAssertEqual(reason(in: [], for: "Not-In-Snapshot"),
                       "needs attention")
    }

    func testReasonNoSpecificSignalFallsBack() {
        // No PRs, no agent, no last_completion, checkOK==true -- the
        // attention came from somewhere we don't categorize. Generic
        // "needs attention" is the safe default.
        let p = project(name: "P", checkOK: true)
        XCTAssertEqual(reason(in: [p], for: "P"), "needs attention")
    }

    // MARK: - decoder shape pins

    func testStreamEnvelopeDecodesEvent() throws {
        let json = #"{"event":"snapshot","ts":"2026-05-21T00:00:00Z"}"#
            .data(using: .utf8)!
        struct E: Decodable { let event: String }
        let e = try JSONDecoder().decode(E.self, from: json)
        XCTAssertEqual(e.event, "snapshot")
    }

    func testDecodeClaudeWaitingInput() throws {
        let json = """
        {"name":"X","working_dir":"/tmp/X",\
        "claude":{"session_count":2,"waiting_input":true}}
        """.data(using: .utf8)!
        let p = try JSONDecoder().decode(CommandemProject.self, from: json)
        XCTAssertEqual(p.claude?.waitingInput, true)
    }

    func testDecodeClaudeWaitingInputAbsent() throws {
        let json = """
        {"name":"X","working_dir":"/tmp/X",\
        "claude":{"session_count":2}}
        """.data(using: .utf8)!
        let p = try JSONDecoder().decode(CommandemProject.self, from: json)
        XCTAssertNil(p.claude?.waitingInput)
    }

    // MARK: - helpers

    private func project(name: String,
                         runningPID: Int? = nil,
                         lastCompletion: String? = nil,
                         checkOK: Bool? = nil,
                         error: String? = nil,
                         awaitingReview: Int? = nil,
                         agentPhase: String? = nil) -> CommandemProject {
        // Hand-build the JSON since CommandemProject's init isn't
        // exposed; keep the test fixture in lockstep with the
        // Decodable shape that ships.
        var fields: [String] = [
            "\"name\":\"\(name)\"",
            "\"working_dir\":\"/tmp/\(name)\"",
        ]
        if let runningPID { fields.append("\"running_pid\":\(runningPID)") }
        if let lastCompletion {
            fields.append("\"last_completion\":\"\(lastCompletion)\"")
        }
        if let checkOK { fields.append("\"check_ok\":\(checkOK)") }
        if let error { fields.append("\"error\":\"\(error)\"") }
        if let n = awaitingReview {
            fields.append(#""gh":{"open_prs":0,"my_open_prs":0,"awaiting_my_review":\#(n)}"#)
        }
        if let phase = agentPhase {
            fields.append(#""agent":{"task":"t","phase":"\#(phase)","run_id":"r"}"#)
        }
        let json = "{" + fields.joined(separator: ",") + "}"
        return try! JSONDecoder().decode(
            CommandemProject.self, from: json.data(using: .utf8)!)
    }

    private func reason(in projects: [CommandemProject], for project: String) -> String {
        // attentionReason is fileprivate to CommandemStream; we route
        // through a shim that mirrors the production decision tree
        // (cross-checked by hand against CommandemStream.swift). Any
        // drift is a bug -- the shim's comment names that contract.
        return CommandemStreamTestShim.attentionReason(
            projects: projects, project: project)
    }
}
