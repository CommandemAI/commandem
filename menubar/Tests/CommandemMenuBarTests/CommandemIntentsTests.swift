import XCTest
@testable import CommandemMenuBar

// Tests for the Shortcuts / App Intents integration: cache reading,
// attention bucketing, and summary string formatting. The intents
// read snapshot-cache.json directly (no CommandemModel), so the
// bucketing logic is duplicated from CommandemModel and must stay in
// lockstep -- these tests pin the decision tree.
final class CommandemIntentsTests: XCTestCase {

    // MARK: - intentIsAttention

    func testAttentionOnError() {
        let p = cached("X", error: "kaboom")
        XCTAssertTrue(intentIsAttention(p))
    }

    func testAttentionOnPRAwaitingReview() {
        let p = cached("X", awaitingReview: 2)
        XCTAssertTrue(intentIsAttention(p))
    }

    func testAttentionOnAgentPlanned() {
        let p = cached("X", agentPhase: "planned")
        XCTAssertTrue(intentIsAttention(p))
    }

    func testAttentionOnAgentAwaitingApproval() {
        let p = cached("X", agentPhase: "awaiting-approval")
        XCTAssertTrue(intentIsAttention(p))
    }

    func testAttentionOnPeriodicCheckFailing() {
        let p = cached("X", isPeriodic: true, checkOK: false)
        XCTAssertTrue(intentIsAttention(p))
    }

    func testNoAttentionOnPeriodicCheckPassing() {
        let p = cached("X", isPeriodic: true, checkOK: true)
        XCTAssertFalse(intentIsAttention(p))
    }

    func testAttentionOnFinishedLongRun() {
        let p = cached("X", lastCompletion: "results.log")
        XCTAssertTrue(intentIsAttention(p))
    }

    func testNoAttentionOnRunningPID() {
        let p = cached("X", runningPID: 123)
        XCTAssertFalse(intentIsAttention(p))
    }

    func testNoAttentionOnIdleProject() {
        let p = cached("X")
        XCTAssertFalse(intentIsAttention(p))
    }

    // MARK: - intentIsActive

    func testActiveOnWaitingInput() {
        let p = cached("X", waitingInput: true)
        XCTAssertTrue(intentIsActive(p))
    }

    func testActiveOnVSCodeOpen() {
        let p = cached("X", vscodeOpen: true)
        XCTAssertTrue(intentIsActive(p))
    }

    func testActiveOnRunningPID() {
        let p = cached("X", runningPID: 42)
        XCTAssertTrue(intentIsActive(p))
    }

    func testNotActiveOnPeriodicPassing() {
        let p = cached("X", isPeriodic: true, checkOK: true)
        XCTAssertFalse(intentIsActive(p))
    }

    func testNotActiveOnIdle() {
        let p = cached("X")
        XCTAssertFalse(intentIsActive(p))
    }

    // MARK: - buildStatusSummary

    func testSummaryEmpty() {
        XCTAssertEqual(buildStatusSummary([]), "No projects registered.")
    }

    func testSummaryAllIdle() {
        let ps = [cached("A"), cached("B"), cached("C")]
        XCTAssertEqual(buildStatusSummary(ps), "3 idle")
    }

    func testSummaryOneAttention() {
        let ps = [
            cached("API", error: "down"),
            cached("Web"),
            cached("Docs"),
        ]
        let s = buildStatusSummary(ps)
        XCTAssertTrue(s.contains("1 needs attention"), "got: \(s)")
        XCTAssertTrue(s.contains("API"), "got: \(s)")
        XCTAssertTrue(s.contains("2 idle"), "got: \(s)")
    }

    func testSummaryMultipleAttention() {
        let ps = [
            cached("API", error: "down"),
            cached("Auth", isPeriodic: true, checkOK: false),
            cached("Web"),
        ]
        let s = buildStatusSummary(ps)
        XCTAssertTrue(s.contains("2 need attention"), "got: \(s)")
        XCTAssertTrue(s.contains("API"), "got: \(s)")
        XCTAssertTrue(s.contains("Auth"), "got: \(s)")
        XCTAssertTrue(s.contains("1 idle"), "got: \(s)")
    }

    func testSummaryMixedBuckets() {
        let ps = [
            cached("API", error: "fail"),
            cached("Web", runningPID: 1),
            cached("Docs"),
        ]
        let s = buildStatusSummary(ps)
        XCTAssertTrue(s.contains("1 needs attention"), "got: \(s)")
        XCTAssertTrue(s.contains("1 active"), "got: \(s)")
        XCTAssertTrue(s.contains("1 idle"), "got: \(s)")
    }

    func testSummaryAllAttention() {
        let ps = [
            cached("A", error: "x"),
            cached("B", error: "y"),
        ]
        let s = buildStatusSummary(ps)
        XCTAssertTrue(s.contains("2 need attention"), "got: \(s)")
        XCTAssertFalse(s.contains("active"), "got: \(s)")
        XCTAssertFalse(s.contains("idle"), "got: \(s)")
    }

    // MARK: - Cache JSON decoding

    func testDecodeCachedProjectMinimal() {
        let json = """
        {"name":"foo","working_dir":"/tmp/foo"}
        """
        let p = try! JSONDecoder().decode(
            CachedProject.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(p.name, "foo")
        XCTAssertEqual(p.workingDir, "/tmp/foo")
        XCTAssertNil(p.isPeriodic)
        XCTAssertNil(p.checkOK)
        XCTAssertNil(p.error)
        XCTAssertNil(p.runningPID)
        XCTAssertNil(p.lastCompletion)
        XCTAssertNil(p.gh)
        XCTAssertNil(p.agent)
        XCTAssertNil(p.claude)
        XCTAssertNil(p.vscodeOpen)
    }

    func testDecodeCachedProjectFull() {
        let json = """
        {
          "name": "api",
          "working_dir": "/code/api",
          "is_periodic": true,
          "check_ok": false,
          "error": "timeout",
          "running_pid": 999,
          "last_completion": "log.txt",
          "gh": {"awaiting_my_review": 3},
          "agent": {"phase": "planned"},
          "claude": {"waiting_input": true},
          "vscode_open": true
        }
        """
        let p = try! JSONDecoder().decode(
            CachedProject.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(p.name, "api")
        XCTAssertEqual(p.isPeriodic, true)
        XCTAssertEqual(p.checkOK, false)
        XCTAssertEqual(p.error, "timeout")
        XCTAssertEqual(p.runningPID, 999)
        XCTAssertEqual(p.lastCompletion, "log.txt")
        XCTAssertEqual(p.gh?.awaitingMyReview, 3)
        XCTAssertEqual(p.agent?.phase, "planned")
        XCTAssertEqual(p.claude?.waitingInput, true)
        XCTAssertEqual(p.vscodeOpen, true)
    }

    func testDecodeCacheEntryWithProjects() {
        // CacheEntry is file-private, so we test the array-in-object
        // structure indirectly: CachedProject decodability is tested
        // above; here we verify the bucketing on a mixed set.
        let ps = [cached("a"), cached("b", error: "fail")]
        let s = buildStatusSummary(ps)
        XCTAssertTrue(s.contains("1 needs attention"), "got: \(s)")
        XCTAssertTrue(s.contains("1 idle"), "got: \(s)")
    }

    // MARK: - Helpers

    private func cached(
        _ name: String,
        isPeriodic: Bool? = nil,
        checkOK: Bool? = nil,
        error: String? = nil,
        runningPID: Int? = nil,
        lastCompletion: String? = nil,
        awaitingReview: Int? = nil,
        agentPhase: String? = nil,
        waitingInput: Bool? = nil,
        vscodeOpen: Bool? = nil
    ) -> CachedProject {
        var fields = [
            "\"name\":\"\(name)\"",
            "\"working_dir\":\"/tmp/\(name)\"",
        ]
        if let v = isPeriodic { fields.append("\"is_periodic\":\(v)") }
        if let v = checkOK { fields.append("\"check_ok\":\(v)") }
        if let v = error { fields.append("\"error\":\"\(v)\"") }
        if let v = runningPID { fields.append("\"running_pid\":\(v)") }
        if let v = lastCompletion {
            fields.append("\"last_completion\":\"\(v)\"")
        }
        if let n = awaitingReview {
            fields.append(#""gh":{"awaiting_my_review":\#(n)}"#)
        }
        if let p = agentPhase {
            fields.append(#""agent":{"phase":"\#(p)"}"#)
        }
        if let w = waitingInput {
            fields.append(#""claude":{"waiting_input":\#(w)}"#)
        }
        if let v = vscodeOpen { fields.append("\"vscode_open\":\(v)") }
        let json = "{" + fields.joined(separator: ",") + "}"
        return try! JSONDecoder().decode(
            CachedProject.self, from: json.data(using: .utf8)!)
    }
}
