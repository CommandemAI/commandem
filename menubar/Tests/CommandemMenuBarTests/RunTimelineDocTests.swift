import XCTest
@testable import CommandemMenuBar

// Probe tests for the phase-382 run-observability timeline: the decode
// contract against the real `queue --timeline --json` shape, the lane
// grouping + receipt join in the document, the grade badge, and the render
// caps (a read cap is not a render cap -- the doc must bound its own rows).
final class RunTimelineDocTests: XCTestCase {

    private func fixtureJSON() -> Data {
        Data("""
        {"timeline":[
          {"run":{"run_id":"1699999999-abcdef012345","project":"beacon","task":"add the parser","phase":"done","kind":"conduct"},
           "receipt":{"turns":7,"cost_usd":1.25,"duration_s":90,"verify_fails":2,"branch":"orch-beacon-1","graded":"pass"}},
          {"run":{"run_id":"r2","project":"pathem","task":"tidy","phase":"failed","kind":"conduct"},
           "receipt":{"turns":3,"cost_usd":0.4,"graded":"fail"}},
          {"run":{"run_id":"r3","project":"leakcheck","task":"solo run","phase":"executing"}}
        ]}
        """.utf8)
    }

    func testDecodeTimelineEnvelope() {
        let rows = RunTimelineDoc.decode(fixtureJSON())
        XCTAssertEqual(rows?.count, 3)
        XCTAssertEqual(rows?[0].run.project, "beacon")
        XCTAssertEqual(rows?[0].receipt?.turns, 7)
        // A run with no receipt decodes (nil), never drops the pane.
        XCTAssertNil(rows?[2].receipt)
    }

    func testDocTextJoinsReceiptAndBadgesGrade() {
        let rows = RunTimelineDoc.decode(fixtureJSON())!
        let (doc, hidden) = RunTimelineDoc.docText(rows)
        let s = String(doc.characters)
        XCTAssertEqual(hidden, 0)
        // Lane grouping by kind; the receiptless run lands in "single".
        XCTAssertTrue(s.contains("conduct lanes"), s)
        XCTAssertTrue(s.contains("single lanes"), s)
        // The receipt join: duration, turns, cost, verify-rejects, branch.
        for want in ["beacon", "90s", "7t", "$1.25", "2↺verify", "orch-beacon-1"] {
            XCTAssertTrue(s.contains(want), "missing \(want) in\n\(s)")
        }
        // The phase-383 grade badges draw review to a failed branch check.
        XCTAssertTrue(s.contains("✓check"), s)
        XCTAssertTrue(s.contains("✗check-FAILED"), s)
    }

    func testRowBudgetCapsTheDocument() {
        // Build more rows than the budget; the doc must bound itself and say so.
        var rows: [RunTimelineDoc.Row] = []
        let one = RunTimelineDoc.decode(fixtureJSON())![0]
        for _ in 0..<(RunTimelineDoc.maxRows + 25) { rows.append(one) }
        let (doc, hidden) = RunTimelineDoc.docText(rows)
        XCTAssertEqual(hidden, 25)
        XCTAssertTrue(String(doc.characters).contains("25 older run(s) not shown"))
    }

    func testTaskSliceBoundsALongTask() {
        var row = RunTimelineDoc.decode(fixtureJSON())![0]
        let long = String(repeating: "x", count: 500)
        row = RunTimelineDoc.Row(
            run: .init(run_id: row.run.run_id, project: row.run.project,
                       task: long, phase: row.run.phase, kind: row.run.kind),
            receipt: row.receipt)
        let (doc, _) = RunTimelineDoc.docText([row])
        let s = String(doc.characters)
        XCTAssertFalse(s.contains(long), "unbounded task text reached the document")
        XCTAssertTrue(s.contains(String(repeating: "x", count: RunTimelineDoc.taskSlice) + "…"))
    }
}

extension RunTimelineDocTests {
    // Phase 388.6: the A2A bus rides the timeline JSON as an additive "bus"
    // key and renders as its own lane, honestly labeled project-keyed.
    func testBusLaneDecodesAndRenders() {
        let json = Data("""
        {"timeline":[],"bus":[
          {"ts":"2026-09-11T02:05:27Z","event":"delivered","to_project":"beacon","from_project":"pathem"},
          {"ts":"2026-09-11T02:04:00Z","event":"staged","to_project":"beacon","from_project":"pathem"},
          {"ts":"2026-09-11T01:00:00Z","event":"expired","to_project":"leakcheck"}
        ]}
        """.utf8)
        let bus = RunTimelineDoc.decodeBus(json)
        XCTAssertEqual(bus.count, 3)
        let (doc, _) = RunTimelineDoc.docText([], bus: bus)
        let s = String(doc.characters)
        for want in ["A2A bus (recent, project-keyed)", "02:05", "delivered",
                     "pathem → beacon", "expired"] {
            XCTAssertTrue(s.contains(want), "missing \(want) in\n\(s)")
        }
        // An event with no from_project labels the operator, never blanks.
        XCTAssertTrue(s.contains("operator → leakcheck"), s)
        // Absent bus key -> empty, no lane rendered (older CLI compatibility).
        XCTAssertTrue(RunTimelineDoc.decodeBus(Data(#"{"timeline":[]}"#.utf8)).isEmpty)
    }
}
