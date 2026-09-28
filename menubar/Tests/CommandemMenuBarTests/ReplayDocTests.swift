import XCTest
@testable import CommandemMenuBar

final class ReplayDocTests: XCTestCase {
    private let fixture = Data(#"""
    {
      "run":{"run_id":"r1","project":"Commandem","phase":"done"},
      "transcript_trace":{"schema_version":1,"identity":{"provider":"codex","profile":"work"},"session_id":"session-1","fidelity":{"messages":"observed","tools":"unavailable","results":"unavailable"},"gaps":[{"area":"tools","reason":"provider archive does not expose tool calls"}],"events":[{"sequence":1,"kind":"prompt","text":"inspect"}]},
      "events":[
        {"id":"e1","seq":1,"ts":"2026-09-23T12:00:00Z","source":"agents","kind":"phase","actor":"commandem","grade":"observed","relation":"structural","summary":"run queued","ref":{"kind":"run","id":"r1"},"redacted":false},
        {"id":"e2","seq":2,"ts":"2026-09-23T12:00:01Z","source":"gate","kind":"gate_claim","actor":"verifier","parent":"e1","grade":"reconstructed","relation":"evidence-for","summary":"tests pass — passed","ref":{"kind":"contract","id":"sha256:g"},"hash":"sha256:g","redacted":false}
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

    func testProviderTraceEnvelopeIsAdditiveToNativeReplayDecoder() {
        let snapshot = ReplayDoc.decode(fixture)
        XCTAssertNotNil(snapshot)
        XCTAssertEqual(snapshot?.events.map(\.id), ["e1", "e2"])
        XCTAssertEqual(snapshot?.limits.first?.code, "legacy_run_no_manifest")
    }

    func testNarrativeLinksAndCausalInspectorUseTheSameEvents() {
        let snapshot = ReplayDoc.decode(fixture)!
        let narrative = ReplayDoc.docText(snapshot, mode: .narrative)
        XCTAssertTrue(String(narrative.characters).contains("verifier recorded gate_claim"))
        XCTAssertTrue(narrative.runs.contains { $0.link?.host == "replay-event" })
        let inspector = String(ReplayDoc.inspectorText(snapshot, event: snapshot.events[1]).characters)
        for expected in ["TRIGGER", "run queued", "OBSERVED EVIDENCE", "contract:sha256:g", "DOWNSTREAM EFFECTS", "CLAIM GRADE"] {
            XCTAssertTrue(inspector.contains(expected), "missing \(expected) in \(inspector)")
        }
    }
}
