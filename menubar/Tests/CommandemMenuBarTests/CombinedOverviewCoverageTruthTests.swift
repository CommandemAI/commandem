import XCTest
@testable import CommandemMenuBar

final class CombinedOverviewCoverageTruthTests: XCTestCase {
    private func tile(_ total: Int, coverage: String, evidence: String = "reported") -> OverviewTile {
        let json = """
        {"all_agents":{"total":{"tokens":\(total)},"by_agent":[],"coverage":[\(coverage)],
        "evidence":"\(evidence)","cache":{"files_pending":0}}}
        """
        return OverviewTiles.tokens30d(OverviewTokensParse.parse(Data(json.utf8)))
    }

    func testPartialRecordedCoverageSurvivesTheOverviewTile() {
        let cases = [
            (#"{"provider":"claude","profile":"work","evidence":"reported","partial":true,"files_unreadable":2}"#, "2 unreadable transcripts"),
            (#"{"provider":"claude","evidence":"reported","lines_skipped":3}"#, "3 usage records could not be parsed"),
            (#"{"provider":"claude","evidence":"reported","partial":true,"gaps":["archive inventory incomplete"]}"#, "archive inventory incomplete"),
            (#"{"provider":"claude","evidence":"reported","partial":true}"#, "some records were not counted")
        ]
        for (coverage, cause) in cases {
            let positive = tile(42, coverage: coverage)
            XCTAssertEqual(positive.value, "42+", cause)
            XCTAssertTrue(positive.detail?.contains(cause) == true, cause)
            XCTAssertTrue(positive.help?.contains("lower bound") == true, cause)
            XCTAssertFalse(positive.detail?.contains("Pending: 0") == true, cause)
            let zero = tile(0, coverage: coverage)
            XCTAssertEqual(zero.value, "Unknown", cause)
            XCTAssertTrue(zero.unknown, cause)
            XCTAssertTrue(zero.detail?.contains(cause) == true, cause)
        }
    }

    func testHealthyCompleteCoverageKeepsMeasuredPositiveAndZero() {
        let coverage = #"{"provider":"claude","evidence":"reported","files_unreadable":0,"lines_skipped":0}"#
        XCTAssertEqual(tile(42, coverage: coverage).value, "42")
        XCTAssertEqual(tile(0, coverage: coverage).value, "None")
        XCTAssertFalse(tile(0, coverage: coverage).unknown)
        let noDirectory = #"{"provider":"claude","evidence":"none_found","gaps":["no archive directory for this home"]}"#
        XCTAssertEqual(tile(0, coverage: noDirectory).value, "None")
        XCTAssertEqual(tile(42, coverage: noDirectory).value, "42")
    }
}
