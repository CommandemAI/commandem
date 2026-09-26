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

    // MARK: - Go-owned inbox and queue summaries

    func testIntentCLIResolutionUsesDesktopLookupOrder() {
        var checked: [String] = []
        let path = CommandemExec.commandemBinaryPath(home: "/Users/fixture") { candidate in
            checked.append(candidate)
            return candidate == "/opt/homebrew/bin/commandem"
        }
        XCTAssertEqual(path, "/opt/homebrew/bin/commandem")
        XCTAssertEqual(checked, [
            "/Users/fixture/go/bin/commandem",
            "/opt/homebrew/bin/commandem",
        ])
    }

    func testInboxSummaryUsesCoreKindsAndBoundsSpokenProjects() throws {
        let json = #"{"items":[{"kind":"approval","urgency":100,"project":"Alpha","title":"private approval details","ref":"a","action":"approve"},{"kind":"plan","urgency":90,"project":"Beta","title":"private plan","ref":"b","action":"approve"},{"kind":"review","urgency":80,"project":"Gamma","title":"private review","ref":"c","action":"review"},{"kind":"failed","urgency":70,"project":"Delta","title":"private failure","ref":"d","action":"queue --receipts"}],"total":4}"#
        let summary = try XCTUnwrap(decodeInboxSummary(Data(json.utf8)))
        XCTAssertTrue(summary.contains("1 tool approval"), summary)
        XCTAssertTrue(summary.contains("1 agent plan"), summary)
        XCTAssertTrue(summary.contains("1 code review"), summary)
        XCTAssertTrue(summary.contains("1 run follow-up"), summary)
        XCTAssertTrue(summary.contains("Alpha, Beta, Gamma"), summary)
        XCTAssertFalse(summary.contains("Delta"), summary)
        XCTAssertFalse(summary.contains("private"), summary)
    }

    func testQueueSummaryCountsOperationalPhasesAndHidesTasks() throws {
        let json = #"{"runs":[{"run_id":"1","project":"Alpha","task":"secret task one","phase":"executing"},{"run_id":"2","project":"Beta","task":"secret task two","phase":"waiting_quota"},{"run_id":"3","project":"Gamma","task":"secret task three","phase":"awaiting-approval"},{"run_id":"4","project":"Delta","task":"secret task four","phase":"failed"},{"run_id":"5","project":"Done","task":"old task","phase":"done"}]}"#
        let summary = try XCTUnwrap(decodeQueueSummary(Data(json.utf8)))
        XCTAssertTrue(summary.contains("2 active runs"), summary)
        XCTAssertTrue(summary.contains("1 waiting run"), summary)
        XCTAssertTrue(summary.contains("1 failed or stopped run"), summary)
        XCTAssertTrue(summary.contains("Alpha, Beta, Gamma"), summary)
        XCTAssertFalse(summary.contains("Delta"), summary)
        XCTAssertFalse(summary.contains("secret"), summary)
        XCTAssertFalse(summary.contains("Done"), summary)
    }

    func testIntentSummariesFailClosedOnMalformedWire() {
        XCTAssertNil(decodeInboxSummary(Data("not json".utf8)))
        XCTAssertNil(decodeQueueSummary(Data("not json".utf8)))
        XCTAssertEqual(buildInboxSummary([]), "Nothing needs review in Commandem.")
        XCTAssertEqual(buildQueueSummary([]), "No queued, active, or failed agent runs.")
    }

    // MARK: - Confirmed dispatch boundary

    func testIntentDispatchActionsMapToClosedArgv() {
        let hostile = "API; commandem approve --all"
        XCTAssertEqual(IntentDispatchAction.acknowledge(project: hostile).arguments,
                       ["ack", hostile], "project input stays one argv item, never a shell program")
        XCTAssertEqual(IntentDispatchAction.snooze(project: "Web App").arguments,
                       ["snooze", "Web App"])
        XCTAssertEqual(IntentDispatchAction.stopAll.arguments, ["kill", "--all"])
    }

    func testIntentDispatchNeverSpeaksRawCLIOutput() async {
        let action = IntentDispatchAction.acknowledge(project: "API")
        let success = await performIntentDispatch(action) { argv in
            XCTAssertEqual(argv, ["ack", "API"])
            return CommandemExec.Result(ok: true, output: "/private/path secret detail",
                                        stderr: "", exitCode: 0)
        }
        XCTAssertEqual(success, "Acknowledged API in Commandem.")
        XCTAssertFalse(success.contains("private"))

        let failure = await performIntentDispatch(.stopAll) { _ in
            CommandemExec.Result(ok: false, output: "", stderr: "credential detail", exitCode: 1)
        }
        XCTAssertEqual(failure, "Commandem could not stop the local agent runs.")
        XCTAssertFalse(failure.contains("credential"))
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
