import XCTest
@testable import CommandemMenuBar

final class ReceiptReportTests: XCTestCase {
    func testGroupDecodesUnknownReportingStateAndTotals() throws {
        let data = Data(#"""
        {
          "agent":"unknown","account":"unknown","model":"sonnet","effort":"unknown",
          "attribution":"unknown","runs":3,"cost_usd":1.25,
          "cost_reported_runs":1,"cost_unknown_runs":2,"turns":4,
          "input_tokens":1200,"output_tokens":300,"token_reported_runs":1,"token_unknown_runs":2,
          "duration_s":90,"completed":1,"verify_fails":0,"quota_exhausted":1
        }
        """#.utf8)
        let group = try JSONDecoder().decode(ReceiptGroupJSON.self, from: data)
        XCTAssertEqual(group.attribution, "unknown")
        XCTAssertEqual(group.cost_unknown_runs, 2)
        XCTAssertEqual(group.token_unknown_runs, 2)
        XCTAssertEqual(group.input_tokens, 1_200)
        XCTAssertEqual(group.quota_exhausted, 1)
        XCTAssertTrue(group.displayLabel.contains("unknown"))
        XCTAssertEqual(group.shortLabel, "sonnet")
    }

    func testReceiptDrillDownMatchesAllSelectedDimensions() throws {
        let receiptData = Data(#"""
        {
          "project":"P","task":"ship","kind":"runner","agent":"codex",
          "account":"work","model":"gpt-6-astra","effort":"high","reason":"done",
          "finished_at":"2026-09-25T12:00:00Z"
        }
        """#.utf8)
        let groupData = Data(#"""
        {
          "agent":"codex","account":"work","model":"gpt-6-astra","effort":"high",
          "attribution":"complete","runs":1,"cost_usd":0,
          "cost_reported_runs":0,"cost_unknown_runs":1,"turns":1,
          "input_tokens":0,"output_tokens":0,"token_reported_runs":0,"token_unknown_runs":1,
          "duration_s":1,"completed":1,"verify_fails":0,"quota_exhausted":0
        }
        """#.utf8)
        let receipt = try JSONDecoder().decode(ReceiptJSON.self, from: receiptData)
        let group = try JSONDecoder().decode(ReceiptGroupJSON.self, from: groupData)
        XCTAssertTrue(receipt.matches(group: group))

        let otherData = Data(String(decoding: groupData, as: UTF8.self)
            .replacingOccurrences(of: "\"work\"", with: "\"personal\"").utf8)
        let other = try JSONDecoder().decode(ReceiptGroupJSON.self, from: otherData)
        XCTAssertFalse(receipt.matches(group: other))
    }

    func testLegacyReceiptMatchesExplicitUnknownGroup() throws {
        let receipt = try JSONDecoder().decode(ReceiptJSON.self, from: Data(#"""
        {
          "project":"P","task":"legacy","kind":"runner","model":null,
          "reason":"done","finished_at":"2026-09-25T12:00:00Z"
        }
        """#.utf8))
        let group = try JSONDecoder().decode(ReceiptGroupJSON.self, from: Data(#"""
        {
          "agent":"unknown","account":"unknown","model":"unknown","effort":"unknown",
          "attribution":"unknown","runs":1,"cost_usd":0,
          "cost_reported_runs":0,"cost_unknown_runs":1,"turns":0,
          "input_tokens":0,"output_tokens":0,"token_reported_runs":0,"token_unknown_runs":1,
          "duration_s":0,"completed":1,"verify_fails":0,"quota_exhausted":0
        }
        """#.utf8))
        XCTAssertTrue(receipt.matches(group: group))
        XCTAssertEqual(receipt.costLabel, "Cost not reported")
        XCTAssertEqual(group.shortLabel, "Legacy / unknown")
    }

    func testCodexEstimateShownAndLabelledNeverZero() throws {
        func decode(_ extra: String) throws -> ReceiptJSON {
            try JSONDecoder().decode(ReceiptJSON.self, from: Data("""
            {"project":"P","task":"t","kind":"autopilot","agent":"codex","model":"gpt-6-sol",
             "reason":"done","finished_at":"2026-09-25T12:00:00Z","in_tokens":1000000 \(extra)}
            """.utf8))
        }
        XCTAssertEqual(try decode(#","est_cost_usd":2.0,"est_state":"estimated""#).costLabel,
                       "Cost not reported; about $2.00 at list price (estimate)")
        XCTAssertEqual(try decode(#","est_state":"cache_split_unknown""#).costLabel,
                       "Cost not reported (no estimate: cache split not recorded)")
        XCTAssertEqual(try decode(#","est_state":"unknown_model""#).costLabel,
                       "Cost not reported (no estimate: model price unknown)")
    }

    // MARK: - timestamp zero-time guard
    //
    // AppendReceipt (internal/agents/receipt.go) always stamps a real
    // FinishedAt before writing, so this is defensive rather than observed
    // in the wild -- but `FinishedAt time.Time` has no `omitempty` at all,
    // meaning a hand-edited or corrupted receipts.jsonl line, or a future
    // caller that forgets to stamp it, would otherwise render as a
    // reformatted "0001-01-01 00:00" instead of reading as unknown. RED
    // before the fix: timestamp parsed finished_at with no guard at all, so
    // the zero stamp formatted as a real (if nonsensical) MM-dd HH:mm.
    private func receipt(finishedAt: String) throws -> ReceiptJSON {
        try JSONDecoder().decode(ReceiptJSON.self, from: Data("""
        {"project":"P","task":"t","kind":"runner","reason":"done","finished_at":"\(finishedAt)"}
        """.utf8))
    }

    func testTimestampIsDashesForGoZeroFinishedAt() throws {
        let r = try receipt(finishedAt: "0001-01-01T00:00:00Z")
        XCTAssertEqual(r.timestamp, "--",
                       "a zero finished_at must read as unknown, not a reformatted zero date")
    }

    func testTimestampFormatsARealFinishedAt() throws {
        // `timestamp` renders in the machine's LOCAL time zone (receiptTimeFmt
        // carries no explicit .timeZone, matching its pre-existing behavior --
        // this test only changed the PARSE side); compute the expectation the
        // same way rather than assuming UTC passthrough, so this doesn't flake
        // on a non-UTC CI/dev machine.
        let r = try receipt(finishedAt: "2026-09-25T12:00:00Z")
        let expectedFmt = DateFormatter()
        expectedFmt.dateFormat = "MM-dd HH:mm"
        let date = try XCTUnwrap(ISODateCache.parse("2026-09-25T12:00:00Z"))
        XCTAssertEqual(r.timestamp, expectedFmt.string(from: date))
    }

    func testTimestampFallsBackToRawPrefixForGenuinelyMalformedButRealYearStamp() throws {
        // A real-looking year that still fails to parse (corruption, not a
        // placeholder) keeps the OLD diagnostic fallback -- only the
        // zero-year case gets the new "--" treatment.
        let r = try receipt(finishedAt: "2026-13-99T99:99:99Z")
        XCTAssertEqual(r.timestamp, String("2026-13-99T99:99:99Z".prefix(16)))
    }

    // MARK: - trust-field decode (Mission m-fed79cd3)
    //
    // The JSON below is BYTE-FOR-BYTE what `json.MarshalIndent` produced for
    // a real `agents.Receipt{...}` (internal/agents/receipt.go) carrying a
    // gatecontract.GateResult, an EvaluationReceipt, and a
    // BrowserVerificationReceipt -- generated via a throwaway Go test run
    // against the real types and pasted here, not hand-guessed, so a field
    // rename on the Go side would make this fixture stop matching reality
    // (the two sides can still drift silently since nothing re-derives this
    // automatically, but the shape was real at authoring time).
    func testReceiptDecodesTrustFieldsFromRealGoFixture() throws {
        let data = Data(#"""
        {
          "agent": "claude",
          "gate": {
            "format": "commandem.gate.result",
            "schema_version": 1,
            "contract_id": "c-1",
            "contract_revision": "1",
            "run_id": "run-1",
            "status": "passed",
            "aggregation": "all",
            "claims": [
              {
                "claim_id": "claim-1",
                "statement": "The build passes.",
                "status": "passed",
                "checks": null
              }
            ],
            "limitations": [
              "Does not prove production behavior."
            ],
            "started_at": "2026-10-21T00:00:00Z",
            "finished_at": "2026-10-21T00:05:00Z"
          },
          "evaluations": [
            {
              "provider": "claude",
              "model": "sonnet",
              "status": "passed",
              "pass": true,
              "reasoning": "looks right",
              "evaluated_at": "2026-10-21T00:06:00Z"
            }
          ],
          "project": "Commandem",
          "task": "ship feature",
          "kind": "autopilot",
          "model": "sonnet",
          "effort": "high",
          "reason": "verified",
          "turns": 5,
          "cost_usd": 1.23,
          "duration_s": 90,
          "browser_verification": {
            "url": "http://localhost:3000",
            "status_code": 200,
            "passed": true,
            "network_scope": "loopback"
          },
          "branch": "agent/claude-trustdecode",
          "diff_stat": " 2 files changed",
          "run_id": "run-1",
          "session_id": "sess-1",
          "graded": "pass",
          "grade_detail": "go build && go test passed",
          "finished_at": "2026-10-21T00:10:00Z"
        }
        """#.utf8)
        let r = try JSONDecoder().decode(ReceiptJSON.self, from: data)

        XCTAssertEqual(r.gate?.status, "passed")
        XCTAssertEqual(r.gate?.aggregation, "all")
        XCTAssertEqual(r.gate?.claims?.count, 1)
        XCTAssertEqual(r.gate?.claims?.first?.claim_id, "claim-1")
        XCTAssertEqual(r.gate?.claims?.first?.statement, "The build passes.")
        XCTAssertEqual(r.gate?.claims?.first?.status, "passed")
        XCTAssertEqual(r.gate?.limitations, ["Does not prove production behavior."])

        XCTAssertEqual(r.evaluations?.count, 1)
        XCTAssertEqual(r.evaluations?.first?.provider, "claude")
        XCTAssertEqual(r.evaluations?.first?.model, "sonnet")
        XCTAssertEqual(r.evaluations?.first?.status, "passed")
        XCTAssertEqual(r.evaluations?.first?.pass, true)
        XCTAssertEqual(r.evaluations?.first?.reasoning, "looks right")

        XCTAssertEqual(r.browser_verification?.url, "http://localhost:3000")
        XCTAssertEqual(r.browser_verification?.status_code, 200)
        XCTAssertEqual(r.browser_verification?.passed, true)
        XCTAssertEqual(r.browser_verification?.network_scope, "loopback")

        XCTAssertEqual(r.graded, "pass")
        // vacuous_verify / tests_restored are omitempty on the Go side and
        // absent from this real fixture (a clean, non-vacuous, non-tampered
        // run) -- they must decode as nil, not a fabricated false/0.
        XCTAssertNil(r.vacuous_verify)
        XCTAssertNil(r.tests_restored)
        // mission_ref doesn't exist on agents.Receipt yet (a parallel Go lane
        // adds it); absent here too, and must decode as nil rather than fail
        // the whole receipt.
        XCTAssertNil(r.mission_ref)
    }

    // A receipt with vacuous_verify/tests_restored/mission_ref PRESENT --
    // simulating the parallel Go lane's mission_ref addition landing, and a
    // tampered/vacuous run -- decodes those non-omitted values too.
    func testReceiptDecodesVacuousTestsRestoredAndMissionRefWhenPresent() throws {
        let data = Data(#"""
        {
          "project": "P", "task": "t", "kind": "autopilot", "reason": "verify-failed",
          "vacuous_verify": true, "tests_restored": 2, "mission_ref": "Commandem@m-fed79cd3",
          "finished_at": "2026-10-21T00:10:00Z"
        }
        """#.utf8)
        let r = try JSONDecoder().decode(ReceiptJSON.self, from: data)
        XCTAssertEqual(r.vacuous_verify, true)
        XCTAssertEqual(r.tests_restored, 2)
        XCTAssertEqual(r.mission_ref, "Commandem@m-fed79cd3")
    }

    // A LEGACY receipt -- written before any trust field existed -- must
    // decode cleanly with every trust field nil, never a decode failure
    // (contract-resilience doctrine: decoders degrade, never blank the
    // whole receipt over one missing optional field).
    func testLegacyReceiptWithNoTrustFieldsDecodesAllNil() throws {
        let data = Data(#"""
        {"project":"P","task":"legacy","kind":"runner","reason":"done","finished_at":"2026-09-25T12:00:00Z"}
        """#.utf8)
        let r = try JSONDecoder().decode(ReceiptJSON.self, from: data)
        XCTAssertNil(r.gate)
        XCTAssertNil(r.evaluations)
        XCTAssertNil(r.browser_verification)
        XCTAssertNil(r.vacuous_verify)
        XCTAssertNil(r.tests_restored)
        XCTAssertNil(r.graded)
        XCTAssertNil(r.mission_ref)
    }
}
