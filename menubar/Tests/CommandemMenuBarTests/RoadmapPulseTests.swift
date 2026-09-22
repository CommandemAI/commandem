import XCTest
@testable import CommandemMenuBar

/// The PM read of a roadmap.
///
/// Every number here is DERIVED from what the roadmap already stores, which is
/// the property worth protecting: a status number a human has to maintain by
/// hand is wrong within a week, so if any of these ever needs its own stored
/// field, that is the signal the design went wrong rather than a feature.
final class RoadmapPulseTests: XCTestCase {

    private func phase(_ status: String, milestone: String? = nil,
                       tasks: [RoadmapTask]? = nil) -> RoadmapPhase {
        RoadmapPhase(title: "p-\(status)", status: status, note: nil,
                     milestone: milestone, tasks: tasks)
    }

    private func milestone(_ title: String, status: String? = nil,
                           due: String? = nil) -> RoadmapMilestone {
        RoadmapMilestone(title: title, why: nil, status: status, due: due,
                         phases_done: nil, phases_total: nil)
    }

    private let today = RoadmapPulse.isoDay("2026-08-19")!

    func testCountsByStatus() {
        let p = RoadmapPulse.compute(
            phases: [phase("now"), phase("now"), phase("next"),
                     phase("done"), phase("done"), phase("later")],
            milestones: [], today: today)
        XCTAssertEqual(p.inFlight, 2)
        XCTAssertEqual(p.queued, 1)
        XCTAssertEqual(p.shipped, 2)
        XCTAssertEqual(p.later, 1)
        XCTAssertEqual(p.openTotal, 4)
    }

    /// An unknown status must land somewhere rather than vanish -- a phase
    /// that exists but is counted nowhere is the worst outcome for a summary
    /// whose whole job is "nothing is unaccounted for".
    func testUnknownStatusIsStillCounted() {
        let p = RoadmapPulse.compute(phases: [phase("blocked"), phase("")],
                                     milestones: [], today: today)
        XCTAssertEqual(p.later, 2)
        XCTAssertEqual(p.openTotal, 2)
    }

    func testWipWarningTripsOnlyAboveTheSoftLimit() {
        let at = RoadmapPulse.compute(
            phases: Array(repeating: phase("now"), count: RoadmapPulse.wipSoftLimit),
            milestones: [], today: today)
        XCTAssertFalse(at.wipOver, "at the limit is not over it")
        let over = RoadmapPulse.compute(
            phases: Array(repeating: phase("now"), count: RoadmapPulse.wipSoftLimit + 1),
            milestones: [], today: today)
        XCTAssertTrue(over.wipOver)
    }

    func testOverdueAndDueSoonUseTheInjectedToday() {
        let p = RoadmapPulse.compute(
            phases: [],
            milestones: [milestone("Late", due: "2026-08-01"),
                         milestone("Soon", due: "2026-08-22"),
                         milestone("Far", due: "2026-12-01")],
            today: today)
        XCTAssertEqual(p.overdue, ["Late"])
        XCTAssertEqual(p.dueSoon, ["Soon"])
        XCTAssertEqual(p.atRisk, 2)
    }

    /// A milestone already done is never at risk, however old its due date --
    /// otherwise a healthy roadmap accumulates permanent false alarms and the
    /// risk number becomes something people learn to ignore.
    func testDoneMilestonesAreNeverAtRisk() {
        let p = RoadmapPulse.compute(
            phases: [],
            milestones: [milestone("Shipped", status: "done", due: "2020-01-01")],
            today: today)
        XCTAssertTrue(p.overdue.isEmpty)
        XCTAssertEqual(p.atRisk, 0)
    }

    func testMilestonesWithNoOrMalformedDueDateAreIgnored() {
        let p = RoadmapPulse.compute(
            phases: [],
            milestones: [milestone("None"), milestone("Empty", due: ""),
                         milestone("Junk", due: "someday"),
                         milestone("Partial", due: "2026-08")],
            today: today)
        XCTAssertEqual(p.atRisk, 0, "an unparseable date is not a risk signal")
    }

    func testUnanchoredCountsOpenPhasesWithNoMilestone() {
        let p = RoadmapPulse.compute(
            phases: [phase("now", milestone: "Goal"), phase("now"),
                     phase("next", milestone: "  "), phase("done")],
            milestones: [], today: today)
        XCTAssertEqual(p.unanchored, 2, "whitespace is not a milestone, and done phases do not count")
    }

    func testTaskProgressCoversInFlightPhases() {
        let p = RoadmapPulse.compute(
            phases: [phase("now", tasks: [RoadmapTask(title: "a", done: true, state: nil),
                                          RoadmapTask(title: "b", done: false, state: nil)]),
                     phase("next", tasks: [RoadmapTask(title: "c", done: true, state: nil)])],
            milestones: [], today: today)
        XCTAssertEqual(p.taskTotal, 2, "only in-flight phases contribute")
        XCTAssertEqual(p.taskDone, 1)
    }

    // MARK: headline priority

    func testHeadlineLeadsWithOverdueOverEverythingElse() {
        let p = RoadmapPulse.compute(
            phases: Array(repeating: phase("now"), count: 9),
            milestones: [milestone("Launch", due: "2026-01-01")],
            today: today)
        XCTAssertEqual(p.headline, "Launch is past its due date",
                       "risk outranks overload when both are true")
    }

    func testHeadlineFallsToWipWhenNothingIsOverdue() {
        let p = RoadmapPulse.compute(
            phases: Array(repeating: phase("now"), count: 7),
            milestones: [], today: today)
        XCTAssertEqual(p.headline, "7 missions in flight — more than one person can carry")
    }

    func testHeadlineNamesAnIdleRoadmapWithAQueue() {
        let p = RoadmapPulse.compute(phases: [phase("next"), phase("next")],
                                     milestones: [], today: today)
        XCTAssertEqual(p.headline, "Nothing in flight — 2 queued and ready to start")
    }

    /// Silence is a feature: a healthy roadmap says nothing, so the line keeps
    /// its meaning on the day it does speak.
    func testHealthyRoadmapHasNoHeadline() {
        let p = RoadmapPulse.compute(
            phases: [phase("now"), phase("next"), phase("done")],
            milestones: [milestone("Later", due: "2027-01-01")],
            today: today)
        XCTAssertNil(p.headline)
    }

    func testShippedFractionIsSafeOnAnEmptyRoadmap() {
        let p = RoadmapPulse.compute(phases: [], milestones: [], today: today)
        XCTAssertEqual(p.shippedFraction, 0)
        XCTAssertNil(p.headline)
    }

    func testShippedFractionCountsOnlyPhases() {
        let p = RoadmapPulse.compute(
            phases: [phase("done"), phase("done"), phase("now"), phase("next")],
            milestones: [], today: today)
        XCTAssertEqual(p.shippedFraction, 0.5, accuracy: 0.001)
    }
}
