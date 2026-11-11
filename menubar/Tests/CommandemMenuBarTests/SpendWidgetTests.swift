import XCTest
@testable import CommandemMenuBar

final class SpendWidgetTests: XCTestCase {
    func testFixtureRolesAndUsageLink() {
        let doc = SpendWidgetDocument.render(HomeFleetFixture().spend)
        let text = String(doc.characters)
        for key in ["Codex@work", "$0.42 reported", "1 run(s) unknown", "Claude archive list-price estimates", "sonnet", "24 turns", "$1.25", "Role worker", "18 turns", "$0.85"] { XCTAssertTrue(text.contains(key), key) }
        XCTAssertEqual(doc.runs.compactMap(\.link), [HomeWidgetLink.url("spend", 0, "usage")])
    }
    func testRoutingCounts() throws {
        let rows = try JSONDecoder().decode(SpendWidgetEnvelope.self,
            from: Data(#"{"demotions":4,"escalations":2}"#.utf8))
        let text = String(SpendWidgetDocument.render(rows).characters)
        XCTAssertTrue(text.contains("Requests demoted · 4 (7d)"))
        XCTAssertTrue(text.contains("Turns escalated · 2 (7d)"))
    }
    func testDelegatedEdits() throws {
        let data = Data(#"{"delegated_edits":12}"#.utf8)
        let rows = try JSONDecoder().decode(SpendWidgetEnvelope.self, from: data)
        XCTAssertTrue(String(SpendWidgetDocument.render(rows).characters).contains("Delegated edits · 12 (7d)"))
    }
    func testOptionalRolesAndCadence() throws {
        let raw = #"{"by_model":[{"model":"sonnet","turns":3,"est_cost_usd":0.2}]}"#
        let rows = try JSONDecoder().decode(SpendWidgetEnvelope.self, from: Data(raw.utf8))
        XCTAssertNil(rows.by_role)
        XCTAssertTrue(String(SpendWidgetDocument.render(rows).characters).contains("sonnet"))
        XCTAssertEqual((0...12).filter { SpendWidgetDocument.shouldRefresh(slowTick: $0) }, [0, 4, 8, 12])
        let roles = try JSONDecoder().decode(SpendWidgetEnvelope.self, from: Data(#"{"by_model":null,"by_role":[{"key":"research","turns":2,"est_cost_usd":0}]}"#.utf8))
        XCTAssertTrue(String(SpendWidgetDocument.render(roles).characters).contains("Role research"))
    }

    func testProviderProfileCostsPreserveReportedPartialAndUnknown() throws {
        let raw = #"""
        {
          "providers":[
            {"identity":{"provider":"codex","profile":"work"},"runs":2,
             "cost":{"evidence":"reported","usd":0.25,"reported_runs":1,"unknown_runs":1,"partial":true}},
            {"identity":{"provider":"gemini","profile":"default"},"runs":1,
             "cost":{"evidence":"unknown","reported_runs":0,"unknown_runs":1}}
          ],
          "by_model":[]
        }
        """#
        let rows = try JSONDecoder().decode(SpendWidgetEnvelope.self, from: Data(raw.utf8))
        let text = String(SpendWidgetDocument.render(rows).characters)
        XCTAssertTrue(text.contains("Codex@work · $0.25 reported · 1 run(s) unknown"))
        XCTAssertTrue(text.contains("Gemini@default · cost not reported · 1 run(s)"))
        XCTAssertFalse(text.contains("Gemini@default · $0.00"))
    }

    func testCodexEstimateAppearsBesideNotReported() throws {
        let raw = #"""
        {"providers":[{"identity":{"provider":"codex","profile":"default"},"runs":2,
          "cost":{"evidence":"unknown","reported_runs":0,"unknown_runs":2,"est_usd":5.5}}],"by_model":[]}
        """#
        let rows = try JSONDecoder().decode(SpendWidgetEnvelope.self, from: Data(raw.utf8))
        let text = String(SpendWidgetDocument.render(rows).characters)
        XCTAssertTrue(text.contains("Codex@default · cost not reported (about $5.50 at list price (estimate)) · 2 run(s)"))
    }
}
