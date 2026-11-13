import ProjectNewsContract
import XCTest
@testable import CommandemMenuBar

/// ProjectNewsLastRead's coalescing contract -- the direct mirror of
/// ChatLastReadTests (Mission: m-6719091c): the same render-storm risk
/// (a per-render UserDefaults write re-invalidates every @AppStorage
/// property in CommandemWindowView) applies here too, so the marker must be
/// written RARELY (coalesced) while reads stay correct within the session.
@MainActor
final class ProjectNewsLastReadTests: XCTestCase {

    private let proj = "test-newslastread-project-\(UUID().uuidString)"
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-news-lastread-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
        ProjectNewsLastRead.resetForTesting()
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        ProjectNewsLastRead.resetForTesting()
        super.tearDown()
    }

    /// An unvisited project reads nil -- "never looked", not a fabricated
    /// epoch-zero timestamp.
    func testNeverViewedReadsNil() {
        XCTAssertNil(ProjectNewsLastRead.get(proj))
    }

    /// The render property: a burst of markViewed calls (e.g. a tab
    /// re-selection storm) must not become a burst of defaults writes.
    func testABurstOfMarksWritesDefaultsOnce() {
        let t0 = Date()
        for i in 0..<50 {
            ProjectNewsLastRead.markViewed(proj, at: t0.addingTimeInterval(Double(i)))
        }
        let stored = defaults.double(forKey: "commandem.newsLastRead.\(proj)")
        XCTAssertEqual(stored, t0.timeIntervalSince1970, accuracy: 0.001,
                       "50 marks must leave the FIRST write on disk, not the 50th")
    }

    /// The correctness property: reads prefer the in-memory value.
    func testReadSeesTheLatestValueEvenThoughDiskDoesNot() {
        let t0 = Date()
        ProjectNewsLastRead.markViewed(proj, at: t0)
        let newest = t0.addingTimeInterval(120)
        ProjectNewsLastRead.markViewed(proj, at: newest)
        XCTAssertEqual(ProjectNewsLastRead.get(proj)?.timeIntervalSince1970 ?? 0,
                       newest.timeIntervalSince1970, accuracy: 0.001)
        XCTAssertEqual(defaults.double(forKey: "commandem.newsLastRead.\(proj)"),
                       t0.timeIntervalSince1970, accuracy: 0.001,
                       "...while disk still holds the coalesced value")
    }

    func testFlushPersistsThePendingValue() {
        let t0 = Date()
        ProjectNewsLastRead.markViewed(proj, at: t0)
        let newest = t0.addingTimeInterval(300)
        ProjectNewsLastRead.markViewed(proj, at: newest)
        ProjectNewsLastRead.flush(proj)
        XCTAssertEqual(defaults.double(forKey: "commandem.newsLastRead.\(proj)"),
                       newest.timeIntervalSince1970, accuracy: 0.001)
    }

    func testFlushAllPersistsEveryProject() {
        let a = "test-newslastread-a", b = "test-newslastread-b"
        defer {
            for p in [a, b] { defaults.removeObject(forKey: "commandem.newsLastRead.\(p)") }
        }
        let t = Date()
        ProjectNewsLastRead.markViewed(a, at: t)
        ProjectNewsLastRead.markViewed(a, at: t.addingTimeInterval(60))
        ProjectNewsLastRead.markViewed(b, at: t.addingTimeInterval(90))
        ProjectNewsLastRead.flushAll()
        XCTAssertEqual(defaults.double(forKey: "commandem.newsLastRead.\(a)"),
                       t.addingTimeInterval(60).timeIntervalSince1970, accuracy: 0.001)
        XCTAssertEqual(defaults.double(forKey: "commandem.newsLastRead.\(b)"),
                       t.addingTimeInterval(90).timeIntervalSince1970, accuracy: 0.001)
    }

    func testReadFallsBackToDiskWhenNothingIsPending() {
        let t = Date().addingTimeInterval(-500)
        defaults.set(t.timeIntervalSince1970, forKey: "commandem.newsLastRead.\(proj)")
        XCTAssertEqual(ProjectNewsLastRead.get(proj)?.timeIntervalSince1970 ?? 0,
                       t.timeIntervalSince1970, accuracy: 0.001)
    }

    /// WRITE-ON-VIEW-ONLY (coordinator requirement, Mission: m-6719091c):
    /// nothing in this unit ever calls markViewed as a SIDE EFFECT of a mere
    /// read -- get() must be side-effect-free, repeatable, and never itself
    /// advance the marker. This is the pure-logic half of "written only when
    /// the News tab is viewed, never on render"; RoadmapView's own call
    /// sites (selectTab / beginProject) are the other half, which this unit
    /// cannot reach without a full SwiftUI mount.
    func testReadingTheMarkerRepeatedlyNeverAdvancesIt() {
        let t0 = Date()
        ProjectNewsLastRead.markViewed(proj, at: t0)
        for _ in 0..<25 { _ = ProjectNewsLastRead.get(proj) }
        XCTAssertEqual(ProjectNewsLastRead.get(proj)?.timeIntervalSince1970 ?? 0,
                       t0.timeIntervalSince1970, accuracy: 0.001,
                       "a read must never itself be a write")
    }
}

/// ProjectNewsBadge: pure logic, no SwiftUI/UserDefaults, matching the
/// CLAUDE.md-cited "badge-count model tests" requirement directly.
final class ProjectNewsBadgeTests: XCTestCase {
    private func row(_ id: String, kind: String = "commit", title: String, ts: String,
                     ok: Bool? = nil, significance: String? = nil) -> ProjectNewsRow {
        ProjectNewsRow(id: .init(snapshot: "s", index: Int(id) ?? 0),
            event: ProjectNewsEventFixture.make(id: id, kind: kind, project: "p", ts: ts,
                title: title, ok: ok, url: nil, significance: significance))
    }

    /// Never viewed (since: nil): every non-maintenance row counts, even a
    /// row with no recognizable significance at all (an unclassified commit
    /// defaults to .feature per ActivitySignificance.fromConventionalCommit).
    func testNeverViewedCountsEveryNonMaintenanceRow() {
        let rows = [
            row("0", title: "feat: ship the thing", ts: "2026-10-20T16:00:00Z"),
            row("1", title: "docs: update the README", ts: "2026-10-20T15:00:00Z"),
            row("2", kind: "run", title: "autopilot verified", ts: "2026-10-20T14:00:00Z", ok: true),
        ]
        XCTAssertEqual(ProjectNewsBadge.unreadCount(rows, since: nil), 2,
                       "the maintenance docs row must not count; the other two must")
    }

    /// Viewed at a point in the middle: only rows strictly newer count.
    func testOnlyRowsNewerThanTheMarkerCount() {
        let since = ActivityFeedView.parseISO("2026-10-20T15:00:00Z")!
        let rows = [
            row("0", title: "feat: ship the thing", ts: "2026-10-20T16:00:00Z"),   // after
            row("1", title: "feat: an older feature", ts: "2026-10-20T14:00:00Z"), // before
            row("2", title: "feat: exactly at the marker", ts: "2026-10-20T15:00:00Z"), // at
        ]
        XCTAssertEqual(ProjectNewsBadge.unreadCount(rows, since: since), 1,
                       "strictly after the marker only -- at/before do not count as new")
    }

    /// An unparseable timestamp counts as unread rather than being silently
    /// dropped (CLAUDE.md: "never silently hide").
    func testUnparseableTimestampCountsAsUnread() {
        let since = Date()
        let rows = [row("0", title: "feat: malformed timestamp", ts: "not-a-real-timestamp")]
        XCTAssertEqual(ProjectNewsBadge.unreadCount(rows, since: since), 1)
    }

    func testEmptyRowsCountZero() {
        XCTAssertEqual(ProjectNewsBadge.unreadCount([], since: nil), 0)
        XCTAssertEqual(ProjectNewsBadge.unreadCount([], since: Date()), 0)
    }

    /// Respects Go's own `significance` field directly (Mission: m-6719091c
    /// -- the duplicate-classifier fix): a commit Go already classified as
    /// maintenance must not count, even though its title alone would
    /// otherwise classify as .feature via the local heuristic fallback.
    func testRespectsGoReportedSignificanceOverTheLocalHeuristic() {
        let rows = [row("0", title: "feat: this looks like a feature", ts: "2026-10-20T16:00:00Z",
                        significance: "maintenance")]
        XCTAssertEqual(ProjectNewsBadge.unreadCount(rows, since: nil), 0,
                       "Go's own significance must win over the title heuristic")
    }

    // MARK: dividerIndex

    func testDividerIndexIsNilWhenEveryRowIsNewerThanSince() {
        let since = ActivityFeedView.parseISO("2026-10-20T10:00:00Z")!
        let rows = [row("0", title: "a", ts: "2026-10-20T16:00:00Z"),
                    row("1", title: "b", ts: "2026-10-20T15:00:00Z")]
        XCTAssertNil(ProjectNewsBadge.dividerIndex(rows, since: since),
                     "nothing to separate -- every row is unread")
    }

    func testDividerIndexIsNilWhenEveryRowPredatesSince() {
        let since = ActivityFeedView.parseISO("2026-10-20T20:00:00Z")!
        let rows = [row("0", title: "a", ts: "2026-10-20T16:00:00Z"),
                    row("1", title: "b", ts: "2026-10-20T15:00:00Z")]
        XCTAssertNil(ProjectNewsBadge.dividerIndex(rows, since: since),
                     "nothing to separate -- every row predates the marker")
    }

    func testDividerIndexLandsAtTheFirstRowAtOrOlderThanSince() {
        let since = ActivityFeedView.parseISO("2026-10-20T15:00:00Z")!
        let rows = [row("0", title: "a", ts: "2026-10-20T17:00:00Z"),  // newer
                    row("1", title: "b", ts: "2026-10-20T16:00:00Z"),  // newer
                    row("2", title: "c", ts: "2026-10-20T15:00:00Z"),  // at -- the boundary
                    row("3", title: "d", ts: "2026-10-20T14:00:00Z")]  // older
        XCTAssertEqual(ProjectNewsBadge.dividerIndex(rows, since: since), 2)
    }
}

/// A tiny fixture constructor for the generated, decoder-only ProjectNewsEvent
/// (it has no public memberwise initializer -- only `init(from decoder:)` --
/// so tests build one via the SAME JSON round trip the real app uses).
enum ProjectNewsEventFixture {
    static func make(id: String, kind: String, project: String, ts: String, title: String,
                     ok: Bool?, url: String?, significance: String?) -> ProjectNewsEvent {
        var dict: [String: Any] = ["id": id, "kind": kind, "project": project, "ts": ts, "title": title,
                                    "group_count": 0, "group_oldest_ts": ""]
        if let ok { dict["ok"] = ok }
        if let url { dict["url"] = url }
        if let significance { dict["significance"] = significance }
        let data = try! JSONSerialization.data(withJSONObject: dict)
        return try! JSONDecoder().decode(ProjectNewsEvent.self, from: data)
    }
}
