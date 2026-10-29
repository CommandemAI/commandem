import ProjectNewsContract
import XCTest
@testable import CommandemMenuBar

/// The owner-requested filtering options (2026-10-20): an exclusive All /
/// Features / Needs-attention selection, a "show maintenance" toggle, and
/// an optional per-project scope on the Home feed. Client-side only -- a
/// parallel Go lane is adding matching CLI flags, but this filter works
/// entirely off already-decoded/classified events, so these tests never
/// depend on that lane.
final class ActivitySignificanceFilterTests: XCTestCase {

    // -- ActivitySignificanceFilter.admits: the shared admission rule --

    func testAllAdmitsEverythingWhenMaintenanceIsShown() {
        for s: ActivitySignificance in [.feature, .maintenance, .attention] {
            XCTAssertTrue(ActivitySignificanceFilter.all.admits(s, showMaintenance: true))
        }
    }

    func testAllExcludesOnlyMaintenanceWhenTheToggleIsOff() {
        XCTAssertTrue(ActivitySignificanceFilter.all.admits(.feature, showMaintenance: false))
        XCTAssertTrue(ActivitySignificanceFilter.all.admits(.attention, showMaintenance: false))
        XCTAssertFalse(ActivitySignificanceFilter.all.admits(.maintenance, showMaintenance: false))
    }

    func testFeaturesAndAttentionAreEachASingleClassificationRegardlessOfTheToggle() {
        for showMaintenance in [true, false] {
            XCTAssertTrue(ActivitySignificanceFilter.features.admits(.feature, showMaintenance: showMaintenance))
            XCTAssertFalse(ActivitySignificanceFilter.features.admits(.attention, showMaintenance: showMaintenance))
            XCTAssertFalse(ActivitySignificanceFilter.features.admits(.maintenance, showMaintenance: showMaintenance))
            XCTAssertTrue(ActivitySignificanceFilter.attention.admits(.attention, showMaintenance: showMaintenance))
            XCTAssertFalse(ActivitySignificanceFilter.attention.admits(.feature, showMaintenance: showMaintenance))
            XCTAssertFalse(ActivitySignificanceFilter.attention.admits(.maintenance, showMaintenance: showMaintenance))
        }
    }

    // -- ActivityFeedView.applySignificanceFilter (Home feed) --

    private func ev(_ kind: String, project: String = "p", ok: Bool? = nil,
                    title: String = "t") -> CommandemActivity.Event {
        CommandemActivity.Event(id: UUID().uuidString, kind: kind, project: project,
                                ts: "2026-10-20T12:00:00Z", title: title, detail: nil,
                                ok: ok, url: nil, comments: nil)
    }

    func testDefaultFilterIsANoOpByteIdenticalToPreFilterBehavior() {
        // "All" + maintenance shown + no project scope must never narrow the
        // feed relative to what `visible()` already produced -- upgrading
        // to this feature must not silently hide anything by default.
        let events = [ev("commit", title: "docs: a"), ev("commit", title: "feat: b"),
                      ev("run", ok: false, title: "autopilot stalled")]
        let out = ActivityFeedView.applySignificanceFilter(events, filter: .all, showMaintenance: true, project: "")
        XCTAssertEqual(out, events)
    }

    func testFeaturesFilterExcludesMaintenanceAndAttention() {
        let events = [ev("commit", title: "docs: a"), ev("commit", title: "feat: b"),
                      ev("run", ok: false, title: "autopilot stalled")]
        let out = ActivityFeedView.applySignificanceFilter(events, filter: .features, showMaintenance: true, project: "")
        XCTAssertEqual(out.map(\.title), ["feat: b"])
    }

    func testAttentionFilterShowsOnlyAttention() {
        let events = [ev("commit", title: "docs: a"),
                      ev("run", ok: false, title: "autopilot stalled"),
                      ev("deploy", ok: true, title: "deployed v1")]
        let out = ActivityFeedView.applySignificanceFilter(events, filter: .attention, showMaintenance: true, project: "")
        XCTAssertEqual(out.map(\.title), ["autopilot stalled"])
    }

    func testShowMaintenanceOffHidesMaintenanceEvenUnderAll() {
        let events = [ev("commit", title: "docs: a"), ev("commit", title: "feat: b")]
        let out = ActivityFeedView.applySignificanceFilter(events, filter: .all, showMaintenance: false, project: "")
        XCTAssertEqual(out.map(\.title), ["feat: b"])
    }

    func testProjectScopeFiltersToExactlyOneProject() {
        let events = [ev("commit", project: "Commandem", title: "feat: a"),
                      ev("commit", project: "Beacon", title: "feat: b")]
        let out = ActivityFeedView.applySignificanceFilter(events, filter: .all, showMaintenance: true, project: "Beacon")
        XCTAssertEqual(out.map(\.project), ["Beacon"])
    }

    func testEmptyProjectScopeMeansEveryProject() {
        let events = [ev("commit", project: "Commandem"), ev("commit", project: "Beacon")]
        let out = ActivityFeedView.applySignificanceFilter(events, filter: .all, showMaintenance: true, project: "")
        XCTAssertEqual(out.count, 2)
    }

    func testProjectScopeComposesWithSignificanceFilter() {
        let events = [ev("commit", project: "Commandem", title: "docs: a"),
                      ev("commit", project: "Commandem", title: "feat: a"),
                      ev("commit", project: "Beacon", title: "feat: b")]
        let out = ActivityFeedView.applySignificanceFilter(events, filter: .features, showMaintenance: true, project: "Commandem")
        XCTAssertEqual(out.map(\.title), ["feat: a"])
    }

    // -- ActivitySignificanceFilter.filterProjectNewsRows (Roadmap region) --

    func testFilterProjectNewsRowsUsesTheSameAdmissionRule() throws {
        // group_count/group_oldest_ts (per event) and stale_runs_dropped
        // (top level) are REQUIRED fields on the generated contract
        // (Mission: m-6719091c); 0/"" is the "ungrouped"/"nothing dropped"
        // sentinel a real response sends.
        let data = try JSONSerialization.data(withJSONObject: [
            "project": "p", "snapshot_id": "s1", "observed_from": "2026-10-20T00:00:00Z",
            "observed_at": "2026-10-20T00:00:01Z", "refresh_ms": 15_000,
            "coverage": "recent_retained_snapshot", "older": "not_supported",
            "limit": 5, "git_commit_limit": 10, "count": 2, "stale_runs_dropped": 0, "events": [
                ["id": "1", "kind": "commit", "project": "p", "ts": "2026-10-20T00:00:00Z", "title": "docs: a",
                 "group_count": 0, "group_oldest_ts": ""],
                ["id": "2", "kind": "commit", "project": "p", "ts": "2026-10-20T00:00:00Z", "title": "feat: b",
                 "group_count": 0, "group_oldest_ts": ""],
            ],
        ])
        let response = try JSONDecoder().decode(ProjectNewsResponse.self, from: data)
        let snapshot = ProjectNewsSnapshot(response: response)
        let out = ActivitySignificanceFilter.features.filterProjectNewsRows(snapshot.rows, showMaintenance: true)
        XCTAssertEqual(out.map(\.event.title), ["feat: b"])
    }
}
