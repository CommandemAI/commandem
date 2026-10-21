import XCTest
@testable import CommandemMenuBar

/// `ActivityFeedView.groupedForDisplay` -- the collapse contract for routine
/// maintenance commits/checks. Pinned here so a refactor of the significance
/// heuristic or the grouping loop can't silently regress either the "a run
/// never spans a day/kind boundary" rule or the "never collapse a lone item"
/// rule.
final class ActivityFeedGroupingTests: XCTestCase {
    private func ev(_ kind: String, id: String? = nil, ok: Bool? = nil,
                    title: String = "t", ts: String = "2026-08-19T12:00:00Z") -> CommandemActivity.Event {
        CommandemActivity.Event(id: id ?? UUID().uuidString, kind: kind, project: "p",
                                ts: ts, title: title, detail: nil, ok: ok, url: nil, comments: nil)
    }

    func testConsecutiveMaintenanceCommitsOfTheSameKindAndDayCollapse() {
        let events = [
            ev("commit", id: "1", title: "docs: a", ts: "2026-08-19T12:00:00Z"),
            ev("commit", id: "2", title: "test: b", ts: "2026-08-19T11:00:00Z"),
            ev("commit", id: "3", title: "chore: c", ts: "2026-08-19T10:00:00Z"),
        ]
        let rows = ActivityFeedView.groupedForDisplay(events)
        XCTAssertEqual(rows.count, 1)
        guard case .maintenanceGroup(let kind, let grouped) = rows[0] else {
            return XCTFail("expected a single collapsed group, got \(rows)")
        }
        XCTAssertEqual(kind, "commit")
        XCTAssertEqual(grouped.map(\.id), ["1", "2", "3"])
    }

    func testALoneMaintenanceEventNeverCollapsesByItself() {
        let rows = ActivityFeedView.groupedForDisplay([ev("commit", title: "docs: a")])
        XCTAssertEqual(rows.count, 1)
        guard case .single = rows[0] else { return XCTFail("a lone maintenance event must render as .single") }
    }

    func testAFeatureEventBreaksAMaintenanceRunAndStaysUngrouped() {
        let events = [
            ev("commit", id: "1", title: "docs: a"),
            ev("commit", id: "2", title: "feat: real work"),
            ev("commit", id: "3", title: "docs: b"),
        ]
        let rows = ActivityFeedView.groupedForDisplay(events)
        XCTAssertEqual(rows.count, 3, "feature event must split the run into two separate rows plus itself")
        guard case .single(let mid) = rows[1] else { return XCTFail("feature event must be .single") }
        XCTAssertEqual(mid.id, "2")
    }

    func testADifferentKindBreaksTheRunEvenIfBothAreMaintenance() {
        let events = [
            ev("commit", id: "1", title: "docs: a"),
            ev("check", id: "2", ok: true, title: "still passing"),
            ev("commit", id: "3", title: "docs: b"),
        ]
        let rows = ActivityFeedView.groupedForDisplay(events)
        XCTAssertEqual(rows.count, 3, "a kind change must never be folded into one group")
    }

    func testADayBoundaryBreaksTheRunEvenWithinTheSameKind() {
        let events = [
            ev("commit", id: "1", title: "docs: a", ts: "2026-08-19T23:50:00Z"),
            ev("commit", id: "2", title: "docs: b", ts: "2026-08-18T10:00:00Z"),
        ]
        let rows = ActivityFeedView.groupedForDisplay(events)
        XCTAssertEqual(rows.count, 2, "a maintenance group must never swallow a day separator")
        for row in rows { guard case .single = row else { return XCTFail("each lone-day item stays single") } }
    }

    func testAttentionAndFeatureEventsAreNeverGrouped() {
        let events = [
            ev("run", id: "1", ok: false, title: "autopilot done"),
            ev("run", id: "2", ok: false, title: "autopilot done"),
        ]
        let rows = ActivityFeedView.groupedForDisplay(events)
        XCTAssertEqual(rows.count, 2, "two attention events stay two individually-visible rows")
    }

    func testRowTimestampIsTheGroupsFirstNewestEvent() {
        let events = [ev("commit", id: "1", title: "docs: a", ts: "2026-08-19T12:00:00Z"),
                      ev("commit", id: "2", title: "docs: b", ts: "2026-08-19T10:00:00Z")]
        let rows = ActivityFeedView.groupedForDisplay(events)
        XCTAssertEqual(rows.count, 1)
        XCTAssertEqual(rows[0].ts, "2026-08-19T12:00:00Z")
    }
}
