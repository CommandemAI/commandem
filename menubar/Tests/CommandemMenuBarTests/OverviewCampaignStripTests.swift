import XCTest
@testable import CommandemMenuBar

/// Mission m-8ec4342f: Campaign progress strip on the project Bridge Overview.
final class OverviewCampaignStripTests: XCTestCase {
    private func rows(_ json: String) -> [OverviewCampaignRow] {
        struct Env: Decodable { var campaigns: [RoadmapCampaign] }
        let env = try! JSONDecoder().decode(Env.self, from: Data(json.utf8))
        return env.campaigns.map(OverviewCampaignRow.init)
    }
    private func c(_ title: String, _ status: String, done: Int?, total: Int?, due: String? = nil) -> String {
        func n(_ v: Int?) -> String { v.map(String.init) ?? "null" }
        let d = due.map { "\"\($0)\"" } ?? "null"
        return #"{"title":"\#(title)","status":"\#(status)","missions_done":\#(n(done)),"missions_total":\#(n(total)),"due":\#(d)}"#
    }
    private func strip(_ items: [String]) -> OverviewCampaignStrip {
        guard case .ok(let s) = OverviewCampaigns.build(.ok(rows(#"{"campaigns":[\#(items.joined(separator: ","))]}"#))) else {
            XCTFail("expected a strip"); return OverviewCampaignStrip(rows: [], activeCount: 0, totalCount: 0)
        }
        return s
    }

    func testBarsComeFromFixtureJSON() {
        let s = strip([c("Ship v1", "now", done: 66, total: 72, due: "2026-12-01")])
        XCTAssertEqual(s.rows.count, 1)
        XCTAssertEqual(s.rows[0].title, "Ship v1")
        XCTAssertEqual(try XCTUnwrap(s.rows[0].fraction), 66.0 / 72.0, accuracy: 0.0001)
        XCTAssertEqual(s.rows[0].progressLine, "66 of 72 Missions")
        XCTAssertEqual(s.rows[0].dueLine, "Due 2026-12-01")
    }

    func testUnknownTotalsDrawNoBarAndNoZero() {
        let s = strip([c("A", "now", done: nil, total: nil), c("C", "now", done: 3, total: nil)])
        XCTAssertEqual(s.rows.count, 2, "totals not reported cannot prove a Campaign finished")
        XCTAssertTrue(s.rows.allSatisfy { $0.fraction == nil })
        XCTAssertEqual(s.rows[0].progressLine, "Missions not reported")
        XCTAssertNil(s.rows[0].dueLine)
    }

    func testCompletedCampaignsNeverRender() {
        let s = strip([c("Done by status", "done", done: 1, total: 9), c("Closed", "closed", done: 1, total: 9),
                       c("Archived", "archived", done: 1, total: 9), c("All missions done", "now", done: 9, total: 9),
                       c("No missions", "now", done: 0, total: 0), c("Live", "now", done: 2, total: 9)])
        XCTAssertEqual(s.rows.map(\.title), ["Live"])
        XCTAssertEqual(s.activeCount, 1)
        XCTAssertEqual(s.totalCount, 6)
        XCTAssertNil(s.emptyLine)
    }

    func testOnlyActiveCampaignsShowAndCapIsThree() {
        let s = strip((1...5).map { (i: Int) in c("N\(i)", "now", done: i, total: 10) } + [c("Old", "done", done: 9, total: 9), c("Later", "later", done: 0, total: 4)])
        XCTAssertEqual(s.rows.count, 3)
        XCTAssertEqual(s.activeCount, 6)
        XCTAssertEqual(s.totalCount, 7)
        XCTAssertEqual(s.rows.map(\.title), ["N1", "N2", "N3"])
        XCTAssertEqual(OverviewCampaigns.cap, 3)
    }

    func testNoSecondAtRiskDefinitionInTheStrip() throws {
        // Plan's At risk is PlanDeadline over board cards; the strip must not
        // print its own figure or a "not reported" placeholder per row.
        let dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        let text = try String(contentsOf: dir.appendingPathComponent("OverviewCampaignStrip.swift"), encoding: .utf8)
        XCTAssertFalse(text.contains("atRiskLine"))
        XCTAssertFalse(text.contains("At risk:"))
        XCTAssertFalse(text.contains("PlanDeadline"), "no copied or approximated at-risk rule")
    }

    func testEmptyStates() {
        let none = strip([])
        XCTAssertEqual(none.emptyLine, "No Campaigns yet")
        let idle = strip([c("Old", "done", done: 9, total: 9)])
        XCTAssertEqual(idle.emptyLine, "No active Campaigns")
        XCTAssertNil(strip([c("A", "now", done: 1, total: 2)]).emptyLine)
    }

    func testUnreadRoadmapIsUnavailableNotEmpty() {
        let r = OverviewCampaigns.build(.unavailable("The roadmap is still loading"))
        XCTAssertEqual(r.reason, "The roadmap is still loading")
    }

    func testLinkTargetIsPlansCampaignsTab() throws {
        XCTAssertNil(OverviewDestination.campaigns.windowCommand)
        let dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        let text = try String(contentsOf: dir.appendingPathComponent("RoadmapView.swift"), encoding: .utf8)
        XCTAssertTrue(text.contains("case .campaigns: openRoadmapTab(.campaigns)"))
    }

    func testModelCarriesTheStripFromInputs() {
        var inputs = ProjectOverviewSnapshotData.samples(now: Date())[0].inputs
        inputs.campaigns = .ok(rows(#"{"campaigns":[\#(c("Ship", "now", done: 1, total: 4))]}"#))
        let m = ProjectOverviewModel.make(inputs, now: Date())
        XCTAssertEqual(m.campaigns.value?.rows.first?.title, "Ship")
    }
}
