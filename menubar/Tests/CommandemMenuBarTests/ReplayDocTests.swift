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
        XCTAssertEqual(snapshot?.transcript_trace?.identity.provider, "codex")
        XCTAssertEqual(snapshot?.transcript_trace?.identity.profile, "work")
        XCTAssertEqual(snapshot?.transcript_trace?.session_id, "session-1")

        let trace = String(ReplayDoc.traceInspectorText(snapshot!)!.characters)
        for expected in ["Codex @ work", "Session · session-1", "Messages OBSERVED", "Tools UNAVAILABLE", "Results UNAVAILABLE", "Gap · tools"] {
            XCTAssertTrue(trace.contains(expected), "missing \(expected) in \(trace)")
        }
    }

    func testTranscriptLookupFailureRemainsVisibleWithoutAnArchiveTrace() {
        let data = Data(#"""
        {"run":{"run_id":"r2","project":"Commandem","phase":"failed"},"events":[],"limits":[
          {"code":"transcript_unavailable","detail":"receipt session s2 is not readable under codex@work; receipt metadata was not projected as transcript evidence"},
          {"code":"legacy_run_no_manifest","detail":"unrelated context limit"}
        ]}
        """#.utf8)
        let snapshot = ReplayDoc.decode(data)!
        let trace = String(ReplayDoc.traceInspectorText(snapshot)!.characters)
        XCTAssertTrue(trace.contains("TRACE UNAVAILABLE"))
        XCTAssertTrue(trace.contains("Lookup · transcript_unavailable"))
        XCTAssertFalse(trace.contains("legacy_run_no_manifest"), "the Trace inspector must not absorb unrelated Replay limits")
    }

    func testTranscriptFidelityInspectorIsBounded() {
        let gaps = (0..<12).map { #"{"area":"area\#($0)","reason":"missing evidence"}"# }.joined(separator: ",")
        let limits = (0..<12).map { #"{"code":"transcript_limit_\#($0)","detail":"missing archive evidence"}"# }.joined(separator: ",")
        let json = #"{"run":{"run_id":"r3","project":"Commandem","phase":"done"},"transcript_trace":{"schema_version":1,"identity":{"provider":"gemini","profile":"default"},"session_id":"s3","fidelity":{"messages":"degraded","tools":"unavailable","results":"unavailable"},"gaps":[\#(gaps)],"events":[]},"events":[],"limits":[\#(limits)]}"#
        let snapshot = ReplayDoc.decode(Data(json.utf8))!
        let trace = String(ReplayDoc.traceInspectorText(snapshot)!.characters)
        XCTAssertTrue(trace.contains("8 more trace gap(s)"))
        XCTAssertTrue(trace.contains("8 more transcript lookup limit(s)"))
        XCTAssertLessThan(trace.count, 1_500)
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
