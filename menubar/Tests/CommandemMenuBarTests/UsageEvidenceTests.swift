import XCTest
@testable import CommandemMenuBar

final class UsageEvidenceTests: XCTestCase {
    func testFailedReceiptReadIsUnknownAndNamesItsCause() throws {
        let r = try XCTUnwrap(UsageTokens.decode(#"{"receipts":{"evidence":"partial","in_window":0,"notes":["read receipts: fixture permission denied"]}}"#))
        XCTAssertEqual(UsageTiles.make(r)[2].value, "unknown")
        let lines = UsageNotices.lines(r).joined(separator: "\n")
        XCTAssertTrue(lines.contains("Receipt")); XCTAssertTrue(lines.contains("permission denied"))
    }
    func testPartialArchiveKeepsUnreadableAndParseLossEvidence() throws {
        let r = try XCTUnwrap(UsageTokens.decode(#"{"all_agents":{"evidence":"partial","coverage":[{"provider":"claude","profile":"work","evidence":"reported","partial":true,"files_unreadable":2,"lines_skipped":3,"gaps":["Fixture format not supported"]}]}}"#))
        let lines = UsageNotices.lines(r).joined(separator: "\n")
        XCTAssertTrue(lines.contains("2 unreadable")); XCTAssertTrue(lines.contains("3 usage records"))
        XCTAssertTrue(lines.contains("Fixture format not supported")); XCTAssertTrue(lines.contains("lower bound"))
    }
    func testTruncatedReceiptSliceIsNotACompleteCount() throws {
        for (count, expected) in [(0, "unknown"), (2, "at least 2")] {
            let data = try JSONSerialization.data(withJSONObject: ["receipts": ["evidence": "reported", "truncated": true, "in_window": count]])
            let r = try JSONDecoder().decode(UsageTokens.Report.self, from: data)
            XCTAssertEqual(UsageTiles.make(r)[2].value, expected)
        }
    }
    func testHealthyZeroAndPositivePartialReceiptCountsStayDistinct() throws {
        let healthy = try XCTUnwrap(UsageTokens.decode(#"{"receipts":{"evidence":"reported","in_window":0}}"#))
        XCTAssertEqual(UsageTiles.make(healthy)[2].value, "0")
        XCTAssertFalse(UsageNotices.lines(healthy).contains { $0.contains("Receipt") })
        let partial = try XCTUnwrap(UsageTokens.decode(#"{"receipts":{"evidence":"partial","in_window":5,"notes":["one source unavailable"]}}"#))
        XCTAssertEqual(UsageTiles.make(partial)[2].value, "at least 5")
    }
}
