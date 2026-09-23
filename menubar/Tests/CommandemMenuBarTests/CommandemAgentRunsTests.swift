import XCTest
@testable import CommandemMenuBar

// Tests for CommandemAgentRuns: phase predicates + JSON decoding from
// `commandem queue --json`. These are pure data shapes -- no process
// spawning, no UI -- so the entire surface is covered here.
final class CommandemAgentRunsTests: XCTestCase {

    // MARK: - Phase predicates

    func testIsAwaitingApprovalCoversBothPhaseSpellings() {
        // The Go side emits "awaiting-approval" in the runtime path
        // and "planned" on the legacy synchronous ask path; both are
        // user-actionable.
        let a = run(phase: "awaiting-approval")
        XCTAssertTrue(a.isAwaitingApproval)
        let p = run(phase: "planned")
        XCTAssertTrue(p.isAwaitingApproval)
    }

    func testIsAwaitingApprovalRejectsOtherPhases() {
        for phase in ["queued", "planning", "executing", "waiting_quota", "running",
                      "done", "failed", "killed"] {
            XCTAssertFalse(run(phase: phase).isAwaitingApproval,
                           "phase \(phase) is not awaiting-approval")
        }
    }

    func testIsInFlightCoversLiveRuns() {
        for phase in ["planning", "executing", "waiting_quota", "running"] {
            XCTAssertTrue(run(phase: phase).isInFlight,
                          "phase \(phase) should be in-flight")
        }
    }

    func testIsInFlightExcludesTerminalAndQueued() {
        for phase in ["queued", "awaiting-approval", "planned",
                      "done", "failed", "killed"] {
            XCTAssertFalse(run(phase: phase).isInFlight,
                           "phase \(phase) is not in-flight")
        }
    }

    func testIsTerminalCoversAllEndStates() {
        for phase in ["done", "failed", "killed"] {
            XCTAssertTrue(run(phase: phase).isTerminal,
                          "phase \(phase) should be terminal")
        }
    }

    func testIsTerminalExcludesActiveAndQueued() {
        for phase in ["queued", "awaiting-approval", "planned",
                      "planning", "executing", "waiting_quota", "running"] {
            XCTAssertFalse(run(phase: phase).isTerminal,
                           "phase \(phase) is not terminal")
        }
    }

    // MARK: - JSON decoding

    func testDecodeRunFromQueueJSON() throws {
        // Shape mirrors what `commandem queue --json` emits per run.
        let json = """
        {
          "run_id":"170000000abcdef0",
          "project":"Commandem",
          "task":"tidy a comment",
          "mode":"plan",
          "phase":"queued",
          "unattended":true,
          "pid":12345,
          "enqueued_at":"2026-05-21T10:00:00Z"
        }
        """.data(using: .utf8)!
        let r = try JSONDecoder().decode(CommandemAgentRuns.Run.self, from: json)
        XCTAssertEqual(r.runID, "170000000abcdef0")
        XCTAssertEqual(r.project, "Commandem")
        XCTAssertEqual(r.task, "tidy a comment")
        XCTAssertEqual(r.mode, "plan")
        XCTAssertEqual(r.phase, "queued")
        XCTAssertEqual(r.unattended, true)
        XCTAssertEqual(r.pid, 12345)
        XCTAssertEqual(r.id, r.runID, "Identifiable id must equal runID")
    }

    func testDecodeRunOmitsOptionalFields() throws {
        // Many fields are `omitempty` on the Go side -- decoding must
        // not require them. Phase + run_id + project + task are the
        // load-bearing minimum.
        let json = """
        {"run_id":"x","project":"P","task":"t","phase":"done"}
        """.data(using: .utf8)!
        let r = try JSONDecoder().decode(CommandemAgentRuns.Run.self, from: json)
        XCTAssertEqual(r.runID, "x")
        XCTAssertNil(r.mode)
        XCTAssertNil(r.pid)
        XCTAssertNil(r.startedAt)
    }

    func testDecodeListEmptyAndPopulated() throws {
        // `commandem queue --json` returns [] when empty -- the most
        // common case at first launch.
        let empty = try JSONDecoder().decode(
            [CommandemAgentRuns.Run].self, from: "[]".data(using: .utf8)!)
        XCTAssertEqual(empty.count, 0)
        let two = try JSONDecoder().decode(
            [CommandemAgentRuns.Run].self,
            from: """
            [{"run_id":"a","project":"P","task":"t","phase":"queued"},
             {"run_id":"b","project":"Q","task":"u","phase":"done"}]
            """.data(using: .utf8)!)
        XCTAssertEqual(two.count, 2)
        XCTAssertEqual(two[0].runID, "a")
        XCTAssertEqual(two[1].phase, "done")
    }

    // MARK: - helpers

    private func run(phase: String) -> CommandemAgentRuns.Run {
        // Minimal-fixture builder for predicate tests; the other
        // fields don't matter for isInFlight/isTerminal/etc.
        let json = """
        {"run_id":"x","project":"P","task":"t","phase":"\(phase)"}
        """.data(using: .utf8)!
        return try! JSONDecoder().decode(CommandemAgentRuns.Run.self, from: json)
    }
}
