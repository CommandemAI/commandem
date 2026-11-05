import XCTest
@testable import CommandemMenuBar

final class UsageCountingBasisTests: XCTestCase {
    func testCoreUndatedExplanationSurvivesDecodeAndPresentation() throws {
        let note = "Totals include 1 undated event (11 tokens), omitted from daily bars."
        let data = try JSONSerialization.data(withJSONObject: ["all_agents": ["notes": [note]]])
        let report = try JSONDecoder().decode(UsageTokens.Report.self, from: data)
        XCTAssertEqual(UsageNotices.countingBasis(report), note)
        XCTAssertNil(UsageNotices.countingBasis(UsageFixtures.empty()))
    }
    func testCountingExplanationIsOneBoundedDocument() throws {
        let data = try JSONSerialization.data(withJSONObject: ["all_agents": ["notes": [String(repeating: "x", count: 10000)]]])
        let report = try JSONDecoder().decode(UsageTokens.Report.self, from: data)
        XCTAssertEqual(UsageNotices.countingBasis(report)?.count, 8192)
        XCTAssertTrue(UsageNotices.countingBasis(report)?.hasSuffix("…") == true)
    }
}
