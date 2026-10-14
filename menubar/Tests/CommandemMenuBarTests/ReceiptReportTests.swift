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
}
