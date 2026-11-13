import XCTest
@testable import CommandemMenuBar

// Probe tests for SwarmLiveDoc (S14 -- the live page's per-worker link
// runs), the SwarmListDocTests/RoadmapDocProbeTests pattern: the link
// round trip, which actions show for which worker state, and that the
// plain (no-links) rendering stays byte-identical when the doc builder
// is given nothing to decorate.
final class SwarmLiveDocTests: XCTestCase {
    // MARK: link round trip

    func testWorkerActionURLRoundTrips() {
        let url = SwarmLiveDoc.workerActionURL(swarm: "sw-1", worker: "w1", action: .kill)
        XCTAssertNotNil(url)
        let hit = SwarmLiveDoc.parseWorkerAction(url!)
        XCTAssertEqual(hit?.swarm, "sw-1")
        XCTAssertEqual(hit?.worker, "w1")
        XCTAssertEqual(hit?.action, .kill)
    }

    func testParseWorkerActionRejectsForeignURLs() {
        // SwarmListDoc's own navigation link has a different host ("swarm",
        // not "swarm-worker") -- the two schemes must never collide.
        XCTAssertNil(SwarmLiveDoc.parseWorkerAction(SwarmListDoc.linkURL("sw-1")!))
        XCTAssertNil(SwarmLiveDoc.parseWorkerAction(URL(string: "https://example.com/w1")!))
    }

    func testParseWorkerActionRejectsAnUnknownAction() {
        var comps = URLComponents()
        comps.scheme = "commandem"; comps.host = "swarm-worker"; comps.path = "/w1"
        comps.queryItems = [URLQueryItem(name: "swarm", value: "sw-1"), URLQueryItem(name: "action", value: "nope")]
        XCTAssertNil(SwarmLiveDoc.parseWorkerAction(comps.url!))
    }

    // MARK: per-state action gating (design doc section 9's affordance ledger)

    func testLaunchedExecutingWorkerOffersSteerBudgetKillAndOpenRun() {
        let line = SwarmLiveDoc.actionsLine(swarm: "sw-1", workerID: "w1", state: "launched", phase: "executing", runID: "r-1")
        XCTAssertNotNil(line)
        let s = String(line!.characters)
        for want in ["[Open run]", "[Steer]", "[Budget]", "[Kill]"] {
            XCTAssertTrue(s.contains(want), "missing \(want) in\n\(s)")
        }
        XCTAssertFalse(s.contains("[Remove]"), "a launched worker must not offer Remove (use Kill)")
    }

    // A worker's roster STATE never reverts from "launched" once it
    // launches, even long after its run finishes -- so a FINISHED worker
    // (phase done/failed/killed) must offer ONLY [Open run], not the live
    // controls, even though its state still reads "launched". This is the
    // real-world case S13's own fixture hit: `swarm show`'s workers never
    // flip back to anything else on completion.
    func testFinishedButStillLaunchedWorkerOffersOnlyOpenRun() {
        for phase in ["done", "failed", "killed"] {
            let line = SwarmLiveDoc.actionsLine(swarm: "sw-1", workerID: "w1", state: "launched", phase: phase, runID: "r-1")
            XCTAssertNotNil(line, "phase \(phase)")
            let s = String(line!.characters)
            XCTAssertTrue(s.contains("[Open run]"), "phase \(phase) missing [Open run] in\n\(s)")
            for mustNotHave in ["[Steer]", "[Budget]", "[Kill]", "[Remove]"] {
                XCTAssertFalse(s.contains(mustNotHave), "phase \(phase) must not offer \(mustNotHave)")
            }
        }
    }

    // An unknown/empty phase (no live snapshot joined yet) is treated
    // optimistically as still live -- a worker that just launched may not
    // have a phase recorded on the very first poll.
    func testLaunchedWorkerWithUnknownPhaseIsTreatedAsLive() {
        let line = SwarmLiveDoc.actionsLine(swarm: "sw-1", workerID: "w1", state: "launched", phase: nil, runID: "r-1")
        XCTAssertNotNil(line)
        XCTAssertTrue(String(line!.characters).contains("[Kill]"))
    }

    func testPendingWorkerOffersOnlyRemove() {
        let line = SwarmLiveDoc.actionsLine(swarm: "sw-1", workerID: "w3", state: "pending", phase: nil, runID: nil)
        XCTAssertNotNil(line)
        let s = String(line!.characters)
        XCTAssertTrue(s.contains("[Remove]"))
        for mustNotHave in ["[Steer]", "[Budget]", "[Kill]", "[Open run]"] {
            XCTAssertFalse(s.contains(mustNotHave), "pending worker must not offer \(mustNotHave)")
        }
    }

    func testRemovedWorkerOffersOnlyOpenRun() {
        // "removed" is the third closed WorkerState vocab value -- a
        // finished-and-removed-from-the-roster worker still has a run worth
        // opening, but no live control makes sense for it.
        let line = SwarmLiveDoc.actionsLine(swarm: "sw-1", workerID: "w2", state: "removed", phase: "done", runID: "r-2")
        XCTAssertNotNil(line)
        let s = String(line!.characters)
        XCTAssertTrue(s.contains("[Open run]"))
        for mustNotHave in ["[Steer]", "[Budget]", "[Kill]", "[Remove]"] {
            XCTAssertFalse(s.contains(mustNotHave), "removed worker must not offer \(mustNotHave)")
        }
    }

    func testPendingWorkerWithNoRunAndNothingElseReturnsNilWhenStateIsUnknown() {
        XCTAssertNil(SwarmLiveDoc.actionsLine(swarm: "sw-1", workerID: "w9", state: nil, phase: nil, runID: nil))
        XCTAssertNil(SwarmLiveDoc.actionsLine(swarm: "sw-1", workerID: "w9", state: "", phase: nil, runID: nil))
    }

    // MARK: docText wrapper

    func testDocTextFallsBackToThePlainPromptWithNoSelection() {
        let s = String(SwarmLiveDoc.docText(record: nil, report: nil).characters)
        XCTAssertTrue(s.contains("Select a squadron"))
    }

    func testDocTextDecoratesEachWorkerWithItsOwnLinks() {
        var record = SwarmsModel.Record(id: "sw-1")
        record.name = "dep-audit"
        record.status = "running"
        record.verdict = "incomplete"
        record.workers = [
            SwarmsModel.Worker(id: "w1", project: "Commandem", surface: "local", task: "t1", state: "launched", run_id: "r-1"),
            SwarmsModel.Worker(id: "w3", project: "beacon", surface: "local", task: "t3", state: "pending"),
        ]
        record.live_workers = [
            SwarmsModel.ReportWorker(id: "w1", project: "Commandem", surface: "local", task: "t1",
                                     state: "launched", run_id: "r-1", phase: "executing", passed: false),
        ]
        let s = String(SwarmLiveDoc.docText(record: record, report: nil).characters)
        XCTAssertTrue(s.contains("[Kill]"), "launched worker w1 must offer Kill")
        XCTAssertTrue(s.contains("[Remove]"), "pending worker w3 must offer Remove")
    }

    // The real-world shape a finished swarm's report carries (every worker
    // still "launched", phases done/fail/killed): no [Kill]/[Steer]/
    // [Budget] anywhere, only [Open run] per worker that has a run.
    func testFinishedSwarmReportOffersNoLiveControlsOnlyOpenRun() {
        var report = SwarmsModel.Report(id: "sw-2")
        report.status = "finished"; report.verdict = "partial"
        report.workers = [
            SwarmsModel.ReportWorker(id: "w1", project: "Commandem", surface: "local", task: "t1",
                                     state: "launched", run_id: "r-1", phase: "done", passed: true),
            SwarmsModel.ReportWorker(id: "w2", project: "Pathem", surface: "local", task: "t2",
                                     state: "launched", run_id: "r-2", phase: "killed", passed: false),
        ]
        let s = String(SwarmLiveDoc.docText(record: nil, report: report).characters)
        XCTAssertEqual(s.components(separatedBy: "[Open run]").count - 1, 2, "both finished workers should offer Open run")
        for mustNotHave in ["[Steer]", "[Budget]", "[Kill]", "[Remove]"] {
            XCTAssertFalse(s.contains(mustNotHave), "a finished swarm must not offer \(mustNotHave) anywhere")
        }
    }

    // A document with no selected swarm must still carry no link runs at
    // all, matching SwarmListDoc.detailText's own nil-closure behavior --
    // the fallback is reused verbatim, not re-derived.
    func testDocTextByteIdenticalToPlainDetailTextWhenNoWorkersExist() {
        var record = SwarmsModel.Record(id: "sw-empty")
        record.status = "launching"
        record.verdict = "incomplete"
        let plain = SwarmListDoc.detailText(record: record, report: nil)
        let decorated = SwarmLiveDoc.docText(record: record, report: nil)
        XCTAssertEqual(String(plain.characters), String(decorated.characters))
    }
}
