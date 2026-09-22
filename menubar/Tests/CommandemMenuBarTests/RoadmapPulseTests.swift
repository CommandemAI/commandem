import XCTest
@testable import CommandemMenuBar

/// The PM read of a roadmap.
///
/// Every number here is DERIVED from what the roadmap already stores, which is
/// the property worth protecting: a status number a human has to maintain by
/// hand is wrong within a week, so if any of these ever needs its own stored
/// field, that is the signal the design went wrong rather than a feature.
final class RoadmapPulseTests: XCTestCase {

    private func mission(_ status: String, campaign: String? = nil,
                       tasks: [RoadmapTask]? = nil) -> RoadmapMission {
        RoadmapMission(title: "p-\(status)", status: status, note: nil,
                     campaign: campaign, tasks: tasks)
    }

    private func campaign(_ title: String, status: String? = nil,
                           due: String? = nil) -> RoadmapCampaign {
        RoadmapCampaign(title: title, why: nil, status: status, due: due,
                         missions_done: nil, missions_total: nil)
    }

    private let today = RoadmapPulse.isoDay("2026-08-19")!

    func testCountsByStatus() {
        let p = RoadmapPulse.compute(
            missions: [mission("now"), mission("now"), mission("next"),
                     mission("done"), mission("done"), mission("later")],
            campaigns: [], today: today)
        XCTAssertEqual(p.inFlight, 2)
        XCTAssertEqual(p.queued, 1)
        XCTAssertEqual(p.shipped, 2)
        XCTAssertEqual(p.later, 1)
        XCTAssertEqual(p.openTotal, 4)
    }

    /// An unknown status must land somewhere rather than vanish -- a mission
    /// that exists but is counted nowhere is the worst outcome for a summary
    /// whose whole job is "nothing is unaccounted for".
    func testUnknownStatusIsStillCounted() {
        let p = RoadmapPulse.compute(missions: [mission("blocked"), mission("")],
                                     campaigns: [], today: today)
        XCTAssertEqual(p.later, 2)
        XCTAssertEqual(p.openTotal, 2)
    }

    func testWipWarningTripsOnlyAboveTheSoftLimit() {
        let at = RoadmapPulse.compute(
            missions: Array(repeating: mission("now"), count: RoadmapPulse.wipSoftLimit),
            campaigns: [], today: today)
        XCTAssertFalse(at.wipOver, "at the limit is not over it")
        let over = RoadmapPulse.compute(
            missions: Array(repeating: mission("now"), count: RoadmapPulse.wipSoftLimit + 1),
            campaigns: [], today: today)
        XCTAssertTrue(over.wipOver)
    }

    func testOverdueAndDueSoonUseTheInjectedToday() {
        let p = RoadmapPulse.compute(
            missions: [],
            campaigns: [campaign("Late", due: "2026-08-01"),
                         campaign("Soon", due: "2026-08-22"),
                         campaign("Far", due: "2026-12-01")],
            today: today)
        XCTAssertEqual(p.overdue, ["Late"])
        XCTAssertEqual(p.dueSoon, ["Soon"])
        XCTAssertEqual(p.atRisk, 2)
    }

    /// A campaign already done is never at risk, however old its due date --
    /// otherwise a healthy roadmap accumulates permanent false alarms and the
    /// risk number becomes something people learn to ignore.
    func testDoneCampaignsAreNeverAtRisk() {
        let p = RoadmapPulse.compute(
            missions: [],
            campaigns: [campaign("Shipped", status: "done", due: "2020-01-01")],
            today: today)
        XCTAssertTrue(p.overdue.isEmpty)
        XCTAssertEqual(p.atRisk, 0)
    }

    func testCampaignsWithNoOrMalformedDueDateAreIgnored() {
        let p = RoadmapPulse.compute(
            missions: [],
            campaigns: [campaign("None"), campaign("Empty", due: ""),
                         campaign("Junk", due: "someday"),
                         campaign("Partial", due: "2026-08")],
            today: today)
        XCTAssertEqual(p.atRisk, 0, "an unparseable date is not a risk signal")
    }

    func testUnanchoredCountsOpenMissionsWithNoCampaign() {
        let p = RoadmapPulse.compute(
            missions: [mission("now", campaign: "Goal"), mission("now"),
                     mission("next", campaign: "  "), mission("done")],
            campaigns: [], today: today)
        XCTAssertEqual(p.unanchored, 2, "whitespace is not a campaign, and done missions do not count")
    }

    func testTaskProgressCoversInFlightMissions() {
        let p = RoadmapPulse.compute(
            missions: [mission("now", tasks: [RoadmapTask(title: "a", done: true, state: nil),
                                          RoadmapTask(title: "b", done: false, state: nil)]),
                     mission("next", tasks: [RoadmapTask(title: "c", done: true, state: nil)])],
            campaigns: [], today: today)
        XCTAssertEqual(p.taskTotal, 2, "only in-flight missions contribute")
        XCTAssertEqual(p.taskDone, 1)
    }

    // MARK: headline priority

    func testHeadlineLeadsWithOverdueOverEverythingElse() {
        let p = RoadmapPulse.compute(
            missions: Array(repeating: mission("now"), count: 9),
            campaigns: [campaign("Launch", due: "2026-01-01")],
            today: today)
        XCTAssertEqual(p.headline, "Launch is past its due date",
                       "risk outranks overload when both are true")
    }

    func testHeadlineFallsToWipWhenNothingIsOverdue() {
        let p = RoadmapPulse.compute(
            missions: Array(repeating: mission("now"), count: 7),
            campaigns: [], today: today)
        XCTAssertEqual(p.headline, "7 missions in flight — more than one person can carry")
    }

    func testHeadlineNamesAnIdleRoadmapWithAQueue() {
        let p = RoadmapPulse.compute(missions: [mission("next"), mission("next")],
                                     campaigns: [], today: today)
        XCTAssertEqual(p.headline, "Nothing in flight — 2 queued and ready to start")
    }

    /// Silence is a feature: a healthy roadmap says nothing, so the line keeps
    /// its meaning on the day it does speak.
    func testHealthyRoadmapHasNoHeadline() {
        let p = RoadmapPulse.compute(
            missions: [mission("now"), mission("next"), mission("done")],
            campaigns: [campaign("Later", due: "2027-01-01")],
            today: today)
        XCTAssertNil(p.headline)
    }

    func testShippedFractionIsSafeOnAnEmptyRoadmap() {
        let p = RoadmapPulse.compute(missions: [], campaigns: [], today: today)
        XCTAssertEqual(p.shippedFraction, 0)
        XCTAssertNil(p.headline)
    }

    func testShippedFractionCountsOnlyMissions() {
        let p = RoadmapPulse.compute(
            missions: [mission("done"), mission("done"), mission("now"), mission("next")],
            campaigns: [], today: today)
        XCTAssertEqual(p.shippedFraction, 0.5, accuracy: 0.001)
    }
}
