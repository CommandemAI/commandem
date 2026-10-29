import XCTest
@testable import CommandemMenuBar

/// CampaignTabRow.rows: the pure model behind each Campaigns-tab row (title/
/// status/why/theater/progress/in-flight missions). Tested independent of
/// SwiftUI -- a plain function over (campaigns, display, missions) -- the
/// same "test the model, not the view" shape CampaignsDocTests already used
/// for the older document rendering.
final class CampaignTabRowModelTests: XCTestCase {

    private func campaign(_ title: String, status: String = "now", why: String? = nil,
                          theater: String? = nil, done: Int? = nil, total: Int? = nil,
                          pinned: Bool? = nil, stableID: String? = nil) -> RoadmapCampaign {
        RoadmapCampaign(stableID: stableID, title: title, why: why, status: status,
                        due: nil, theater: theater, missions_done: done, missions_total: total,
                        pinned: pinned)
    }

    private func mission(_ title: String, status: String, campaign: String) -> RoadmapMission {
        RoadmapMission(title: title, status: status, note: nil, campaign: campaign, tasks: nil)
    }

    func testMapsAllFields() {
        let rows = CampaignTabRow.rows(
            [campaign("Ship publicly", status: "now", why: "get it out the door",
                      theater: "clients", done: 2, total: 3, pinned: true)],
            display: [0], missions: [])
        XCTAssertEqual(rows.count, 1)
        let row = rows[0]
        XCTAssertEqual(row.index, 0)
        XCTAssertEqual(row.title, "Ship publicly")
        XCTAssertEqual(row.status, "now")
        XCTAssertEqual(row.why, "get it out the door")
        XCTAssertEqual(row.theater, "clients")
        XCTAssertEqual(row.missionsDone, 2)
        XCTAssertEqual(row.missionsTotal, 3)
        XCTAssertTrue(row.pinned)
    }

    func testMissingOptionalFieldsDefaultSafely() {
        let rows = CampaignTabRow.rows([campaign("Unscoped goal", status: "later")],
                                       display: [0], missions: [])
        let row = rows[0]
        XCTAssertNil(row.why)
        XCTAssertNil(row.theater, "absent theater must not fabricate a value")
        XCTAssertEqual(row.missionsDone, 0)
        XCTAssertEqual(row.missionsTotal, 0)
        XCTAssertFalse(row.pinned)
    }

    func testUnsetStatusDefaultsToNext() {
        var c = campaign("No status")
        c.status = nil
        let rows = CampaignTabRow.rows([c], display: [0], missions: [])
        XCTAssertEqual(rows[0].status, "next")
    }

    func testIDPrefersStableIDOverPositionalFallback() {
        let rows = CampaignTabRow.rows([campaign("Titled", stableID: "cmp-123")],
                                       display: [0], missions: [])
        XCTAssertEqual(rows[0].id, "cmp-123")
    }

    func testIDFallsBackToIndexAndTitleWhenStableIDAbsent() {
        let rows = CampaignTabRow.rows([campaign("Titled")], display: [0], missions: [])
        XCTAssertEqual(rows[0].id, "0#Titled")
    }

    /// Out-of-range display indices are skipped rather than crashing --
    /// `display` is computed separately from `campaigns` (RoadmapView.
    /// campaignDisplay sorts by status), so a stale ordering must degrade the
    /// same way CampaignsDocTests' testStaleDisplayIndicesAreSkipped pins for
    /// the document rendering.
    func testStaleDisplayIndicesAreSkipped() {
        let rows = CampaignTabRow.rows([campaign("Only one")], display: [0, 5, -1], missions: [])
        XCTAssertEqual(rows.count, 1)
        XCTAssertEqual(rows[0].title, "Only one")
    }

    func testDisplayOrderIsPreserved() {
        let campaigns = [campaign("First"), campaign("Second"), campaign("Third")]
        let rows = CampaignTabRow.rows(campaigns, display: [2, 0, 1], missions: [])
        XCTAssertEqual(rows.map(\.title), ["Third", "First", "Second"])
    }

    // MARK: in-flight missions

    func testInFlightMissionsAreTheNowOnesAlignedToThisCampaign() {
        let missions = [
            mission("Public README pass", status: "now", campaign: "Ship publicly"),
            mission("Later thing", status: "next", campaign: "Ship publicly"),
            mission("Unrelated", status: "now", campaign: "Other goal"),
            mission("Already shipped", status: "done", campaign: "Ship publicly"),
        ]
        let rows = CampaignTabRow.rows([campaign("Ship publicly")], display: [0], missions: missions)
        let row = rows[0]
        XCTAssertEqual(row.inFlight.map(\.title), ["Public README pass"])
        XCTAssertEqual(row.inFlight[0].index, 0, "index addresses the ORIGINAL missions array")
        XCTAssertEqual(row.queuedCount, 1, "the queued next/later remainder is a count, not named")
    }

    /// Caps at 3 "now" missions named, same as campaignsDoc's own card. The
    /// "queued" count is the non-"now" remainder (next/later), NOT a count of
    /// "now" missions beyond the cap -- matching the pre-existing behavior
    /// `campaignsDoc`'s card already had (a 4th+ "now" mission is simply not
    /// named OR counted, inherited rather than introduced here).
    func testCapsInFlightMissionsAtThreeNamedPlusAQueuedRemainder() {
        var missions = (0..<5).map { mission("Now task \($0)", status: "now", campaign: "Big goal") }
        missions += [mission("Later task", status: "next", campaign: "Big goal")]
        let rows = CampaignTabRow.rows([campaign("Big goal")], display: [0], missions: missions)
        XCTAssertEqual(rows[0].inFlight.count, 3, "named list is capped at 3")
        XCTAssertEqual(rows[0].queuedCount, 1, "only the one non-\"now\" mission counts as queued")
    }

    func testNoAlignedMissionsMeansEmptyInFlightAndZeroQueued() {
        let rows = CampaignTabRow.rows([campaign("Lonely goal")], display: [0],
                                       missions: [mission("Unrelated", status: "now", campaign: "Other")])
        XCTAssertTrue(rows[0].inFlight.isEmpty)
        XCTAssertEqual(rows[0].queuedCount, 0)
    }

    // MARK: Equatable

    func testRowsWithIdenticalDataAreEqual() {
        let a = CampaignTabRow.rows([campaign("Same")], display: [0], missions: [])[0]
        let b = CampaignTabRow.rows([campaign("Same")], display: [0], missions: [])[0]
        XCTAssertEqual(a, b)
    }

    func testRowsDifferingOnlyInTheaterAreNotEqual() {
        let a = CampaignTabRow.rows([campaign("Same", theater: "clients")], display: [0], missions: [])[0]
        let b = CampaignTabRow.rows([campaign("Same", theater: "internal")], display: [0], missions: [])[0]
        XCTAssertNotEqual(a, b)
    }
}
