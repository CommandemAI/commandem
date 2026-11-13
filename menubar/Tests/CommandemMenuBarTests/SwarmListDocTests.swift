import XCTest
@testable import CommandemMenuBar

// Probe tests for SwarmListDoc, the swarm-list-as-ONE-document builder
// (render doctrine: a scrolled region renders as a document, never a stack
// of composed rows -- RunTimelineDocTests/RoadmapDocProbeTests pattern).
// Covers the link-run round trip (name -> commandem://swarm/<id> -> back),
// status/verdict text, the row budget, the goal slice, and the read-only
// detail builder over both a bare Record and a joined Report.
final class SwarmListDocTests: XCTestCase {
    private func row(id: String, name: String = "", status: String = "running",
                     verdict: String = "incomplete", goal: String = "",
                     counts: SwarmsModel.WorkerCounts = .empty) -> SwarmsModel.ListRow {
        SwarmsModel.ListRow(id: id, name: name.isEmpty ? nil : name, origin: "conduct",
                           status: status, verdict: verdict, worker_counts: counts,
                           created_at: "2026-10-21T00:00:00Z", goal: goal.isEmpty ? nil : goal)
    }

    // MARK: link round trip

    func testLinkURLRoundTripsTheSwarmID() {
        let url = SwarmListDoc.linkURL("sw-1792573076-cae9937257a4")
        XCTAssertNotNil(url)
        XCTAssertEqual(SwarmListDoc.swarmID(from: url!), "sw-1792573076-cae9937257a4")
    }

    func testSwarmIDRejectsAForeignScheme() {
        XCTAssertNil(SwarmListDoc.swarmID(from: URL(string: "https://example.com/swarm/x")!))
        XCTAssertNil(SwarmListDoc.swarmID(from: URL(string: "commandem://project/x")!))
    }

    func testDocTextEmitsALinkPerRow() {
        let rows = [row(id: "sw-1", name: "dep-audit")]
        let (doc, _) = SwarmListDoc.docText(rows)
        var found: URL?
        for run in doc.runs {
            if let link = run.link { found = link; break }
        }
        XCTAssertEqual(found.flatMap(SwarmListDoc.swarmID), "sw-1")
    }

    // MARK: content

    func testDocTextShowsNameStatusVerdictCountsAndGoal() {
        var counts = SwarmsModel.WorkerCounts.empty
        counts.passed = 2; counts.failed = 1; counts.pending = 3; counts.killed = 1
        let rows = [row(id: "sw-1", name: "dep-audit-payments", status: "running",
                       verdict: "incomplete", goal: "Audit dependencies", counts: counts)]
        let (doc, hidden) = SwarmListDoc.docText(rows)
        let s = String(doc.characters)
        XCTAssertEqual(hidden, 0)
        for want in ["dep-audit-payments", "running", "incomplete", "2 done", "1 failed", "3 waiting", "1 stopped", "Audit dependencies"] {
            XCTAssertTrue(s.contains(want), "missing \(want) in\n\(s)")
        }
    }

    func testDisplayNameFallsBackToIDInTheDocument() {
        let rows = [row(id: "sw-nameless")]
        let (doc, _) = SwarmListDoc.docText(rows)
        XCTAssertTrue(String(doc.characters).contains("sw-nameless"))
    }

    // Coordinator review: a bare "no swarms yet" said nothing about what a
    // swarm IS or how to start one -- this pins both halves (definition +
    // the exact commands) so the copy can't regress to a content-free line.
    func testEmptyListRendersAnExplicitEmptyState() {
        let (doc, hidden) = SwarmListDoc.docText([])
        XCTAssertEqual(hidden, 0)
        let s = String(doc.characters)
        XCTAssertTrue(s.contains("No squadrons yet"))
        XCTAssertTrue(s.contains("bounded group of agent workers"), "must explain what a squadron is")
        for cmd in ["conduct", "orchestrate --goal", "recipe run --execute", "swarm run"] {
            XCTAssertTrue(s.contains(cmd), "missing launch path \(cmd) in\n\(s)")
        }
    }

    // MARK: caps (a read cap is not a render cap)

    func testRowBudgetCapsTheDocument() {
        let rows = (0..<(SwarmListDoc.maxRows + 7)).map { row(id: "sw-\($0)") }
        let (doc, hidden) = SwarmListDoc.docText(rows)
        XCTAssertEqual(hidden, 7)
        XCTAssertTrue(String(doc.characters).contains("7 older squadron(s) not shown"))
    }

    func testGoalSliceBoundsALongGoal() {
        let long = String(repeating: "x", count: 500)
        let rows = [row(id: "sw-1", goal: long)]
        let (doc, _) = SwarmListDoc.docText(rows)
        let s = String(doc.characters)
        XCTAssertFalse(s.contains(long), "unbounded goal text reached the document")
        XCTAssertTrue(s.contains(String(repeating: "x", count: SwarmListDoc.textSlice) + "…"))
    }

    // MARK: selection identity

    func testSelectedRowIsMarkedInTheDocument() {
        let rows = [row(id: "sw-1", name: "a"), row(id: "sw-2", name: "b")]
        let (doc, _) = SwarmListDoc.docText(rows, selectedID: "sw-2")
        var underlined: Set<String> = []
        for run in doc.runs where run.underlineStyle != nil {
            underlined.insert(String(doc[run.range].characters))
        }
        XCTAssertEqual(underlined, ["b"])
    }

    // MARK: detail (read-only: workers, phases, verdict, receipts totals)

    func testDetailTextWithNoSelectionIsAnExplicitPrompt() {
        let text = SwarmListDoc.detailText(record: nil, report: nil)
        XCTAssertTrue(String(text.characters).contains("Select a squadron"))
    }

    func testDetailTextFromRecordShowsRosterAndLiveWorkers() {
        var record = SwarmsModel.Record(id: "sw-1")
        record.name = "dep-audit-payments"
        record.origin = "conduct"
        record.goal = "Audit dependencies across the payments group"
        record.status = "running"
        record.verdict = "incomplete"
        record.workers = [SwarmsModel.Worker(id: "w1", project: "Pathem", surface: "local",
                                            task: "Audit go.mod", state: "launched")]
        record.live_workers = [SwarmsModel.ReportWorker(id: "w1", project: "Pathem", surface: "local",
                                                        task: "Audit go.mod", state: "launched",
                                                        phase: "executing", passed: false)]
        let s = String(SwarmListDoc.detailText(record: record, report: nil).characters)
        for want in ["dep-audit-payments", "sw-1", "Audit dependencies across the payments group",
                     "running", "incomplete", "w1", "Pathem", "executing"] {
            XCTAssertTrue(s.contains(want), "missing \(want) in\n\(s)")
        }
    }

    func testDetailTextPrefersReportTotalsAndItemsOverBareRecord() {
        var totals = SwarmsModel.WorkerCounts.empty
        totals.passed = 1; totals.failed = 1; totals.cost_usd = 2.17; totals.turns = 11
        var report = SwarmsModel.Report(id: "sw-2")
        report.name = "security-header-broadcast"
        report.origin = "broadcast"
        report.status = "finished"
        report.verdict = "partial"
        report.wall_time_s = 3600
        report.totals = totals
        report.workers = [
            SwarmsModel.ReportWorker(id: "w1", project: "Commandem", surface: "local",
                                     task: "Add CSP header", state: "launched", phase: "done",
                                     reason: "verified", cost_usd: 1.42, turns: 6, graded: "pass",
                                     passed: true),
            SwarmsModel.ReportWorker(id: "w2", project: "Pathem", surface: "local",
                                     task: "Add CSP header", state: "launched", phase: "done",
                                     cost_usd: 0.65, turns: 4, graded: "fail",
                                     grade_detail: "npm test failed", passed: false),
        ]
        report.items = ["w2: gate needs review (grade fail, verify failures 0)"]
        let s = String(SwarmListDoc.detailText(record: nil, report: report).characters)
        for want in ["security-header-broadcast", "finished", "partial", "passed 1", "failed 1",
                     "$2.1700", "turns 11", "Commandem", "Pathem", "grade: fail", "npm test failed",
                     "Needs owner", "gate needs review"] {
            XCTAssertTrue(s.contains(want), "missing \(want) in\n\(s)")
        }
    }

    func testDetailTextWithNoWorkersSaysSo() {
        var record = SwarmsModel.Record(id: "sw-empty")
        record.status = "launching"
        record.verdict = "incomplete"
        let s = String(SwarmListDoc.detailText(record: record, report: nil).characters)
        XCTAssertTrue(s.contains("No workers yet."))
    }
}
