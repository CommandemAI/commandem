import XCTest
@testable import CommandemMenuBar

// SwarmsModel decode tests, against REAL `swarm ls|show|report --json`
// output shapes (captured from a seeded internal/swarm record driven
// through the actual CLI dispatch -- cmd/commandem's TestSwarmShowJSONDerivesStatus
// pattern -- not hand-guessed), per the contract-resilience doctrine every
// wire decode in this app follows (ContextDoc/RunTimelineDoc precedent).
final class SwarmsModelTests: XCTestCase {
    // MARK: `swarm ls --json`

    private func listFixture() -> Data {
        Data("""
        {"swarms":[{"id":"sw-1792573076-cae9937257a4","name":"dep-audit-payments","origin":"conduct","status":"running","verdict":"incomplete","worker_counts":{"by_state":{"launched":2,"pending":1,"removed":0},"by_phase":{"executing":2},"passed":0,"failed":0,"killed":0,"pending":1,"removed":0,"ungraded":0,"unverified":0,"cost_usd":0,"cost_label":"estimate","turns":0,"in_tokens":0,"out_tokens":0,"duration_s":0},"created_at":"2026-10-21T08:37:56.83672Z","goal":"Audit dependencies across the payments group and fix one high finding each"},{"id":"sw-1792573076-15ca97354411","name":"security-header-broadcast","origin":"broadcast","status":"finished","verdict":"partial","worker_counts":{"by_state":{"launched":3,"pending":0,"removed":1},"by_phase":{"done":2,"killed":1},"passed":1,"failed":1,"killed":1,"pending":0,"removed":1,"ungraded":0,"unverified":0,"cost_usd":2.17,"cost_label":"estimate","turns":11,"in_tokens":18000,"out_tokens":4200,"duration_s":295},"created_at":"2026-10-21T05:57:56.83672Z","ended_at":"2026-10-21T06:57:56.83672Z","goal":"Add a security header to every project in the oss-launch group"},{"id":"sw-1792573076-439cd6de6900","name":"dep-audit-run","origin":"template","status":"abandoned","verdict":"fail","worker_counts":{"by_state":{"launched":0,"pending":1,"removed":0},"by_phase":{},"passed":0,"failed":0,"killed":0,"pending":1,"removed":0,"ungraded":0,"unverified":0,"cost_usd":0,"cost_label":"estimate","turns":0,"in_tokens":0,"out_tokens":0,"duration_s":0},"created_at":"2026-10-21T02:57:56.83672Z","goal":"Run the dep-audit template against the oss-launch group"}]}
        """.utf8)
    }

    func testDecodeListEnvelope() {
        let rows = SwarmsModel.decodeList(listFixture())
        XCTAssertEqual(rows?.count, 3)
        XCTAssertEqual(rows?[0].id, "sw-1792573076-cae9937257a4")
        XCTAssertEqual(rows?[0].displayName, "dep-audit-payments")
        XCTAssertEqual(rows?[0].status, "running")
        XCTAssertEqual(rows?[0].worker_counts?.pending, 1)
        // ended_at is omitted (omitempty) for a still-running swarm.
        XCTAssertNil(rows?[0].ended_at)
        XCTAssertEqual(rows?[1].ended_at, "2026-10-21T06:57:56.83672Z")
    }

    func testListRowIsTerminal() {
        let rows = SwarmsModel.decodeList(listFixture())!
        XCTAssertFalse(rows[0].isTerminal, "running must not read as terminal")
        XCTAssertTrue(rows[1].isTerminal, "finished must read as terminal")
        XCTAssertTrue(rows[2].isTerminal, "abandoned must read as terminal")
    }

    func testDisplayNameFallsBackToID() {
        let json = Data(#"{"swarms":[{"id":"sw-x","origin":"conduct","status":"running","verdict":"incomplete","created_at":"2026-10-21T00:00:00Z"}]}"#.utf8)
        let rows = SwarmsModel.decodeList(json)
        XCTAssertEqual(rows?[0].displayName, "sw-x", "an empty/absent name must fall back to the id")
    }

    // An empty registry (`swarm ls --json` with no swarms) decodes to an
    // empty array, never nil -- the real empty-state response.
    func testDecodeListEmpty() {
        let rows = SwarmsModel.decodeList(Data(#"{"swarms":[]}"#.utf8))
        XCTAssertEqual(rows, [])
    }

    // MARK: `swarm show --json`

    func testDecodeShowRunningWithLiveWorkers() {
        let json = Data("""
        {"swarm":{"schema_version":1,"id":"sw-1792573076-cae9937257a4","name":"dep-audit-payments","origin":"conduct","goal":"Audit dependencies across the payments group and fix one high finding each","status":"running","caps":{"max_turns":30,"max_budget_usd":8,"fanout":4},"verify":"go build ./... \\u0026\\u0026 go test ./...","workers":[{"id":"w1","project":"Pathem","surface":"local","role":"worker","agent":"claude","model":"sonnet","effort":"medium","task":"Audit go.mod/go.sum for known CVEs and patch the highest severity one","state":"launched","run_id":"r-a1","branch":"agent/swarm-a-w1","added_at":"2026-10-21T08:37:56.83672Z"},{"id":"w3","project":"leakcheck","surface":"local","role":"worker","agent":"codex","model":"gpt-5","effort":"high","task":"Audit Cargo.toml for known CVEs and patch the highest severity one","state":"pending","added_at":"2026-10-21T08:37:56.83672Z"}],"events":[{"at":"2026-10-21T08:37:56.83672Z","kind":"created","detail":"conduct","actor":"owner"}],"created_at":"2026-10-21T08:37:56.83672Z","verdict":"incomplete","live_workers":[{"id":"w1","project":"Pathem","surface":"local","role":"worker","agent":"claude","model":"sonnet","effort":"medium","task":"Audit go.mod/go.sum for known CVEs and patch the highest severity one","verify":"go build ./... \\u0026\\u0026 go test ./...","state":"launched","run_id":"r-a1","branch":"agent/swarm-a-w1","added_at":"2026-10-21T08:37:56.83672Z","phase":"executing","finished_at":"0001-01-01T00:00:00Z","passed":false,"ungraded":false,"unverified":false},{"id":"w3","project":"leakcheck","surface":"local","role":"worker","agent":"codex","model":"gpt-5","effort":"high","task":"Audit Cargo.toml for known CVEs and patch the highest severity one","verify":"go build ./... \\u0026\\u0026 go test ./...","state":"pending","added_at":"2026-10-21T08:37:56.83672Z","phase":"","finished_at":"0001-01-01T00:00:00Z","passed":false,"ungraded":false,"unverified":false}]}}
        """.utf8)
        let rec = SwarmsModel.decodeShow(json)
        XCTAssertEqual(rec?.id, "sw-1792573076-cae9937257a4")
        XCTAssertEqual(rec?.caps?.max_turns, 30)
        XCTAssertEqual(rec?.caps?.max_budget_usd, 8)
        XCTAssertEqual(rec?.workers?.count, 2)
        XCTAssertEqual(rec?.workers?[0].run_id, "r-a1")
        XCTAssertEqual(rec?.events?.first?.kind, "created")
        XCTAssertEqual(rec?.live_workers?.count, 2)
        XCTAssertEqual(rec?.live_workers?[0].phase, "executing")
        // A pending worker has no run yet: phase decodes present-but-empty
        // (the Go side always emits `phase`, even zero-valued).
        XCTAssertEqual(rec?.live_workers?[1].phase, "")
        XCTAssertEqual(rec?.verdict, "incomplete")
    }

    func testDecodeShowAbandonedWithTemplateRef() {
        let json = Data("""
        {"swarm":{"schema_version":1,"id":"sw-1792573076-439cd6de6900","name":"dep-audit-run","origin":"template","goal":"Run the dep-audit template against the oss-launch group","template":{"name":"dep-audit","version":2,"revision":"abc123"},"status":"abandoned","caps":{},"workers":[{"id":"w1","project":"demo-app","surface":"local","task":"audit","state":"pending","added_at":"2026-10-21T02:57:56.83672Z"}],"events":[{"at":"2026-10-21T02:57:56.83672Z","kind":"created","detail":"template","actor":"owner"}],"created_at":"2026-10-21T02:57:56.83672Z","verdict":"fail","live_workers":[{"id":"w1","project":"demo-app","surface":"local","task":"audit","state":"pending","added_at":"2026-10-21T02:57:56.83672Z","phase":"","finished_at":"0001-01-01T00:00:00Z","passed":false,"ungraded":false,"unverified":false}]}}
        """.utf8)
        let rec = SwarmsModel.decodeShow(json)
        XCTAssertEqual(rec?.status, "abandoned")
        XCTAssertEqual(rec?.template?.name, "dep-audit")
        XCTAssertEqual(rec?.template?.version, 2)
        XCTAssertEqual(rec?.template?.revision, "abc123")
        // Caps present but every field omitted (no caps set at launch) --
        // the object decodes, not nil, with every inner field nil.
        XCTAssertNotNil(rec?.caps)
        XCTAssertNil(rec?.caps?.max_turns)
        XCTAssertEqual(rec?.workers?.first?.role, nil, "role is omitempty and genuinely absent here")
    }

    // MARK: `swarm report --json`

    func testDecodeReportFinishedMixedVerdict() {
        let json = Data("""
        {"report":{"id":"sw-1792573076-15ca97354411","name":"security-header-broadcast","origin":"broadcast","goal":"Add a security header to every project in the oss-launch group","status":"finished","verdict":"partial","created_at":"2026-10-21T05:57:56.83672Z","ended_at":"2026-10-21T06:57:56.83672Z","wall_time_s":3600,"notes":[],"totals":{"by_state":{"launched":3,"pending":0,"removed":1},"by_phase":{"done":2,"killed":1},"passed":1,"failed":1,"killed":1,"pending":0,"removed":1,"ungraded":0,"unverified":0,"cost_usd":2.17,"cost_label":"estimate","turns":11,"in_tokens":18000,"out_tokens":4200,"duration_s":295},"workers":[{"id":"w1","project":"Commandem","surface":"local","role":"worker","agent":"claude","model":"sonnet","effort":"medium","task":"Add Content-Security-Policy header to the web server","verify":"go test ./...","state":"launched","run_id":"r-b1","branch":"agent/swarm-b-w1","added_at":"2026-10-21T05:57:56.83672Z","phase":"done","reason":"verified","cost_usd":1.42,"turns":6,"duration_s":180,"in_tokens":12000,"out_tokens":3000,"graded":"pass","diff_stat":"+12 -3","finished_at":"2026-10-21T06:57:56.83672Z","passed":true,"ungraded":false,"unverified":false},{"id":"w2","project":"Pathem","surface":"local","role":"worker","agent":"gemini","model":"gemini-2.5-pro","effort":"medium","task":"Add Content-Security-Policy header to the web server","verify":"npm test","state":"launched","run_id":"r-b2","branch":"agent/swarm-b-w2","added_at":"2026-10-21T05:57:56.83672Z","phase":"done","cost_usd":0.65,"turns":4,"duration_s":95,"in_tokens":6000,"out_tokens":1200,"graded":"fail","grade_detail":"npm test failed: 2 tests","diff_stat":"+4 -1","finished_at":"2026-10-21T06:57:56.83672Z","passed":false,"ungraded":false,"unverified":false},{"id":"w4","project":"leakcheck","surface":"node-studio","role":"worker","agent":"claude","model":"sonnet","effort":"medium","task":"Add Content-Security-Policy header to the web server","state":"removed","added_at":"2026-10-21T05:57:56.83672Z","phase":"","finished_at":"0001-01-01T00:00:00Z","passed":false,"ungraded":false,"unverified":false}],"items":["w2: gate needs review (grade fail, verify failures 0)"],"events":[{"at":"2026-10-21T05:57:56.83672Z","kind":"created","detail":"broadcast","actor":"owner"}]}}
        """.utf8)
        let rep = SwarmsModel.decodeReport(json)
        XCTAssertEqual(rep?.verdict, "partial")
        XCTAssertEqual(rep?.totals?.passed, 1)
        XCTAssertEqual(rep?.totals?.failed, 1)
        XCTAssertEqual(rep?.totals?.killed, 1)
        XCTAssertEqual(rep?.totals?.cost_usd, 2.17)
        XCTAssertEqual(rep?.workers?.count, 3)
        XCTAssertEqual(rep?.workers?[0].passed, true)
        XCTAssertEqual(rep?.workers?[1].graded, "fail")
        XCTAssertEqual(rep?.workers?[2].state, "removed")
        XCTAssertEqual(rep?.items, ["w2: gate needs review (grade fail, verify failures 0)"])
    }

    // MARK: resilience (contract-resilience doctrine: an unknown/dropped
    // field must degrade one value, never blank the whole decode)

    func testUnknownTopLevelKeyIsTolerated() {
        let json = Data(#"{"swarms":[{"id":"sw-1","origin":"conduct","status":"running","verdict":"incomplete","created_at":"2026-10-21T00:00:00Z","some_future_field":{"nested":true}}],"a_future_envelope_key":1}"#.utf8)
        let rows = SwarmsModel.decodeList(json)
        XCTAssertEqual(rows?.count, 1)
        XCTAssertEqual(rows?[0].id, "sw-1")
    }

    // A row missing `worker_counts` entirely (a hypothetical future Go
    // drift -- today the field is always emitted) must decode the REST of
    // the row rather than fail the whole array; the renderer already
    // treats a nil worker_counts as `.empty` (SwarmListDoc.rowText).
    func testMissingWorkerCountsDegradesToNilRatherThanFailingTheRow() {
        let json = Data(#"{"swarms":[{"id":"sw-1","origin":"conduct","status":"running","verdict":"incomplete","created_at":"2026-10-21T00:00:00Z"}]}"#.utf8)
        let rows = SwarmsModel.decodeList(json)
        XCTAssertEqual(rows?.count, 1)
        XCTAssertEqual(rows?[0].id, "sw-1")
        XCTAssertNil(rows?[0].worker_counts)
    }

    func testMalformedEnvelopeDecodesNilNotCrash() {
        XCTAssertNil(SwarmsModel.decodeList(Data("not json".utf8)))
        XCTAssertNil(SwarmsModel.decodeShow(Data("{}".utf8)))
        XCTAssertNil(SwarmsModel.decodeReport(Data("{}".utf8)))
    }

    // MARK: control argv (S14 -- argv-exact, the CommandemDispatchArgsTests
    // precedent). Each is pinned against a REAL `commandem swarm ...`
    // invocation verified by hand against a seeded record (steer/budget/
    // add/kill/remove/stop/report --md), not guessed from the usage
    // strings alone.
    func testStopArgs() {
        XCTAssertEqual(SwarmsModel.stopArgs("sw-1"), ["swarm", "stop", "sw-1", "--json"])
    }

    func testKillArgs() {
        XCTAssertEqual(SwarmsModel.killArgs("sw-1", worker: "w1"),
                       ["swarm", "kill", "sw-1", "--worker", "w1", "--json"])
    }

    func testRemoveArgs() {
        XCTAssertEqual(SwarmsModel.removeArgs("sw-1", worker: "w3"),
                       ["swarm", "remove", "sw-1", "--worker", "w3", "--json"])
    }

    func testSteerArgsTargetsOneWorker() {
        XCTAssertEqual(SwarmsModel.steerArgs("sw-1", worker: "w1", message: "hold off on the migration"),
                       ["swarm", "steer", "sw-1", "--worker", "w1", "hold off on the migration", "--yes", "--json"])
    }

    func testSteerArgsTargetsAllWhenWorkerIsNilOrEmpty() {
        XCTAssertEqual(SwarmsModel.steerArgs("sw-1", worker: nil, message: "pause"),
                       ["swarm", "steer", "sw-1", "pause", "--yes", "--json"])
        XCTAssertEqual(SwarmsModel.steerArgs("sw-1", worker: "", message: "pause"),
                       ["swarm", "steer", "sw-1", "pause", "--yes", "--json"])
    }

    func testBudgetArgsOneWorkerBothFields() {
        XCTAssertEqual(SwarmsModel.budgetArgs("sw-1", worker: "w1", maxBudgetUSD: "12", maxTurns: "30"),
                       ["swarm", "budget", "sw-1", "--worker", "w1", "--max-budget-usd", "12", "--max-turns", "30", "--yes", "--json"])
    }

    func testBudgetArgsAllWorkersOneFieldOmitsTheOther() {
        XCTAssertEqual(SwarmsModel.budgetArgs("sw-1", worker: nil, maxBudgetUSD: nil, maxTurns: "15"),
                       ["swarm", "budget", "sw-1", "--max-turns", "15", "--yes", "--json"])
        XCTAssertEqual(SwarmsModel.budgetArgs("sw-1", worker: nil, maxBudgetUSD: "9.5", maxTurns: nil),
                       ["swarm", "budget", "sw-1", "--max-budget-usd", "9.5", "--yes", "--json"])
    }

    func testAddArgsWithAndWithoutVerify() {
        XCTAssertEqual(SwarmsModel.addArgs("sw-1", project: "Commandem", task: "patch the thing", verify: nil),
                       ["swarm", "add", "sw-1", "Commandem", "patch the thing", "--yes", "--json"])
        XCTAssertEqual(SwarmsModel.addArgs("sw-1", project: "Commandem", task: "patch the thing", verify: "go test ./..."),
                       ["swarm", "add", "sw-1", "Commandem", "patch the thing", "--verify", "go test ./...", "--yes", "--json"])
    }

    func testReportMarkdownArgs() {
        XCTAssertEqual(SwarmsModel.reportMarkdownArgs("sw-1"), ["swarm", "report", "sw-1", "--md"])
    }

    func testControlErrorSummaryTakesTheFirstLine() {
        let result = CommandemExec.Result(ok: false,
            output: "", stderr: "commandem: swarm budget: above the caps\nsecond line", exitCode: 1)
        XCTAssertEqual(SwarmsModel.controlErrorSummary(result), "commandem: swarm budget: above the caps")
    }
}
