import XCTest
@testable import CommandemMenuBar

final class UsagePartialCostTests: XCTestCase {
    func testPartialMissionCostIsDisclosedInTheRowAndDocument() throws {
        let r = try XCTUnwrap(UsageTokens.decode(#"{"receipts":{"by_mission":[{"mission_ref":"P::m-12345678","title":"Delivery","runs":2,"runs_without_cost":1,"cost_usd":2,"turns":99,"duration_s":400}]}}"#))
        let row = try XCTUnwrap(UsageTable.rows(.mission, report: r).first)
        XCTAssertEqual(row.cost, 2)
        XCTAssertTrue(row.detail.hasPrefix("Partial cost: 1 of 2 runs"))
        let doc = String(UsageTableDoc.attributed(rows: [row], dimension: .mission).characters)
        XCTAssertTrue(doc.contains("Partial cost"), "the document must disclose the partial price beside the amount")
    }
    func testCompleteAndUnknownMissionCostsStayDistinct() throws {
        let r = try XCTUnwrap(UsageTokens.decode(#"{"receipts":{"by_mission":[{"mission_ref":"P::m-11111111","runs":1,"runs_without_cost":0,"cost_usd":2},{"mission_ref":"P::m-22222222","runs":1,"runs_without_cost":1}]}}"#))
        let rows = UsageTable.rows(.mission, report: r)
        XCTAssertFalse(rows[0].detail.contains("Partial cost")); XCTAssertEqual(rows[0].cost, 2)
        XCTAssertNil(rows[1].cost)
    }
}
