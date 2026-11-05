import XCTest
@testable import CommandemMenuBar

final class UsageNumericTruthTests: XCTestCase {
    func testMissingAndMalformedTotalsAreUnknownButReportedZeroIsZero() throws {
        for total in ["{}", "{\"tokens\":\"many\",\"cache_read_share\":\"half\"}"] {
            let r = try XCTUnwrap(UsageTokens.decode("{\"all_agents\":{\"total\":\(total)}}"))
            XCTAssertNil(r.allAgents?.total?.tokens as Int64?)
            XCTAssertEqual(UsageTiles.make(r)[0].value, "unknown")
            XCTAssertEqual(UsageTiles.make(r)[1].value, "unknown")
        }
        let known = try XCTUnwrap(UsageTokens.decode(#"{"all_agents":{"total":{"tokens":0,"cache_read_share":0}}}"#))
        XCTAssertEqual(UsageTiles.make(known)[0].value, "0")
    }
    func testMalformedRowNumbersDoNotBecomeMeasuredZero() throws {
        let r = try XCTUnwrap(UsageTokens.decode(#"{"all_agents":{"by_project":[{"project":"P","tokens":"many","events":"lots"}],"by_model":[{"provider":"codex","model":"m"}],"by_account":[{"provider":"claude","profile":"work"}]},"receipts":{"evidence":"reported"}}"#))
        for dim in [UsageDimension.project, .model, .account] {
            let row = try XCTUnwrap(UsageTable.rows(dim, report: r).first)
            XCTAssertNil(row.tokens); XCTAssertTrue(row.detail.lowercased().contains("unknown"))
        }
        XCTAssertEqual(UsageTiles.make(r)[2].value, "unknown")
    }
    func testMalformedDailyValuesDoNotDrawAZeroDay() throws {
        let r = try XCTUnwrap(UsageTokens.decode(#"{"all_agents":{"daily":[{"day":"2026-11-05","tokens":"unknown","cache_read_tokens":0,"by_agent":[{"provider":"claude","tokens":"unknown","cache_read_tokens":0}]}]}}"#))
        XCTAssertTrue(UsageChart.days(r.allAgents?.daily ?? [], period: .all, tz: "UTC",
            now: ISO8601DateFormatter().date(from: "2026-11-05T12:00:00Z")!).isEmpty)
    }
}
