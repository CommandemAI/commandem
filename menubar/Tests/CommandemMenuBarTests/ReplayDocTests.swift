import XCTest
@testable import CommandemMenuBar

final class ReplayDocTests: XCTestCase {
    private let fixture = Data(#"""
    {
      "run":{"run_id":"r1","project":"Commandem","phase":"done"},
      "events":[
        {"id":"e1","seq":1,"ts":"2026-09-23T12:00:00Z","source":"agents","kind":"phase","actor":"commandem","grade":"observed","relation":"structural","summary":"run queued","redacted":false},
        {"id":"e2","seq":2,"ts":"2026-09-23T12:00:01Z","source":"gate","kind":"gate_claim","actor":"verifier","parent":"e1","grade":"reconstructed","relation":"evidence-for","summary":"tests pass — passed","redacted":false}
      ],
      "limits":[{"code":"legacy_run_no_manifest","detail":"no context manifest"}],
      "truncated":false
    }
    """#.utf8)

    func testDecodeAndRenderCausalGrades() {
        let snapshot = ReplayDoc.decode(fixture)
        XCTAssertEqual(snapshot?.events.count, 2)
        let text = String(ReplayDoc.docText(snapshot!).characters)
        for expected in ["Replay · Commandem · done", "OBSERVED", "RECONSTRUCTED", "evidence-for", "legacy_run_no_manifest"] {
            XCTAssertTrue(text.contains(expected), "missing \(expected) in \(text)")
        }
    }

    func testSummaryIsBounded() {
        let snapshot = ReplayDoc.decode(fixture)!
        XCTAssertLessThan(String(ReplayDoc.docText(snapshot).characters).count, 1_000)
    }
}
