import XCTest
@testable import CommandemMenuBar

/// `commandem observe --json` decode resilience. The Go side omits empty lists
/// (`omitempty`) and may emit `null` for a nil slice; a Swift decoder that
/// requires those keys failed the WHOLE snapshot because of one row, and the
/// Monitor read "unavailable" on real data (516 signals, one gate result).
final class MonitorObserveDecodeTests: XCTestCase {
    /// A REAL gate signal captured from `commandem observe --json` on
    /// 2026-11-04 (receipt gate result with no `evidence` and no
    /// `protected_inputs` keys).
    static let realGateSignal = #"{"id": "receipt:1793828387-1dc7c776376b", "source": "receipts", "kind": "receipt", "state": "gate-rejected", "severity": "critical", "summary": "README: remove the stale roadmap phase range README.md says the roadmap is 'milestones M1-M3, phases 0-7', but commandem.toml lists phases up to 10 at HEAD (and more in uncommitted...", "evidence": "gate readme-roadmap-range rejected: 1 claim(s); revision sha256:dc6dbabcf86c43a369083761a66fbf2cf6d6a7a36851cdbb1fd92a021b362d11", "observed_at": "2026-11-04T21:40:46.743133Z", "fresh_until": "2026-11-11T21:40:46.743133Z", "stale": false, "unconfirmed": false, "ages_out_at": "2026-11-11T21:40:46.743133Z", "effective_severity": "critical", "project": "Project7", "account": "default", "correlation_key": "project:Project7", "references": [{"kind": "receipt", "id": "1793828387-1dc7c776376b"}, {"kind": "run", "id": "1793828387-1dc7c776376b"}, {"kind": "contract", "id": "sha256:dc6dbabcf86c43a369083761a66fbf2cf6d6a7a36851cdbb1fd92a021b362d11"}], "actions": ["open"], "gate": {"format": "commandem.gate.result", "schema_version": 1, "contract_id": "readme-roadmap-range", "contract_revision": "sha256:dc6dbabcf86c43a369083761a66fbf2cf6d6a7a36851cdbb1fd92a021b362d11", "run_id": "1793828387-1dc7c776376b", "status": "rejected", "aggregation": "all", "preflight": {"contract_revision": "sha256:dc6dbabcf86c43a369083761a66fbf2cf6d6a7a36851cdbb1fd92a021b362d11", "check_set_hash": "sha256:4fb02acc632f414d7f81574711b8c2fea347717b8bd212ef821585f3d69150ca", "status": "passed", "finished_at": "2026-11-04T21:39:34.978183Z"}, "claims": [{"claim_id": "completion", "statement": "README.md states no 'phases 0-N' range with N below the highest 'Phase N' title in commandem.toml, and still links commandem.toml.", "status": "rejected", "checks": [{"check_id": "readme-range-check", "check_hash": "sha256:28e0f01b019cfa4a50c7cf93f9eb806e901e784a02759e496b69b9090fa8817f", "status": "rejected", "exit_code": 1, "duration_ms": 35, "evidence_ids": ["readme-text"]}]}], "limitations": ["A pass proves only that the README states no too-low phase range and still names commandem.toml. It does not prove the new wording is accurate or well written, and deleting the range sentence also passes.", "The highest phase is read from commandem.toml in the directory the check runs in; the main checkout (uncommitted roadmap) and a HEAD worktree can differ."], "started_at": "2026-11-04T21:40:46.613465Z", "finished_at": "2026-11-04T21:40:46.649378Z"}}"#

    private func snapshot(_ signals: [String]) -> Data {
        Data(("{\"schema_version\":1,\"generation\":\"g\",\"generated_at\":\"2026-11-04T22:00:00Z\",\"signals\":["
              + signals.joined(separator: ",") + "],\"sources\":{}}").utf8)
    }

    func testRealGateSignalWithOmittedEmptyListsDecodes() throws {
        let s = try JSONDecoder().decode(CommandemMonitor.Signal.self, from: Data(Self.realGateSignal.utf8))
        let gate = try XCTUnwrap(s.gate)
        XCTAssertEqual(gate.status, "rejected")
        XCTAssertEqual(gate.claims.count, 1)
        XCTAssertEqual(gate.claims[0].checks.count, 1)
        XCTAssertEqual(gate.claims[0].checks[0].evidenceIDs, ["readme-text"])
        XCTAssertTrue(gate.evidence.isEmpty)
        XCTAssertTrue(gate.protectedInputs.isEmpty)
    }

    func testOneMalformedRowDropsOneRowNotTheSnapshot() throws {
        let broken = #"{"source":"runs","kind":"run"}"#   // no id, state, ...
        let snap = try JSONDecoder().decode(
            CommandemMonitor.Snapshot.self,
            from: snapshot([Self.realGateSignal, broken, Self.realGateSignal.replacingOccurrences(
                of: "receipt:1793828387-1dc7c776376b", with: "receipt:second")]))
        XCTAssertEqual(snap.signals.map(\.id), ["receipt:1793828387-1dc7c776376b", "receipt:second"])
    }

    func testAMalformedGateDropsTheGateNotTheSignal() throws {
        let badGate = Self.realGateSignal.replacingOccurrences(of: "\"contract_id\": \"readme-roadmap-range\", ", with: "")
        let s = try JSONDecoder().decode(CommandemMonitor.Signal.self, from: Data(badGate.utf8))
        XCTAssertNil(s.gate)
        XCTAssertEqual(s.kind, "receipt")
    }

    func testNullListsDecodeAsEmpty() throws {
        let nulls = Self.realGateSignal
            .replacingOccurrences(of: "\"actions\": [\"open\"]", with: "\"actions\": null")
            .replacingOccurrences(of: "\"limitations\": [", with: "\"limitations\": null, \"x\": [")
        let s = try JSONDecoder().decode(CommandemMonitor.Signal.self, from: Data(nulls.utf8))
        XCTAssertTrue(s.actions.isEmpty)
        XCTAssertEqual(s.gate?.limitations, [])
        let delta = #"{"schema_version":1,"base_generation":"a","generation":"b","generated_at":"2026-11-04T22:00:00Z","upsert":null,"remove":null,"sources":{}}"#
        let d = try JSONDecoder().decode(CommandemMonitor.Delta.self, from: Data(delta.utf8))
        XCTAssertTrue(d.upsert.isEmpty); XCTAssertTrue(d.remove.isEmpty)
    }
}
