import AppKit
import XCTest
@testable import CommandemMenuBar

/// The document memo, and the one risk it introduces.
///
/// Memoizing turned the roadmap's per-tick cost from 71us PER PHASE into
/// ~4.5us total: the pane rebuilt its whole attributed string on every body
/// evaluation, for content that changes a couple of times an hour. The owner
/// put it exactly right -- "it's literally fixed most of the time and
/// scrolling the roadmap window shouldn't trigger a crash".
///
/// The hazard a cache adds is a STALE document: an edit that does not change
/// the key would leave the old text on screen, which is worse than slow
/// because it makes the app look like it lost your work. So the tests here are
/// mostly about invalidation, not about speed.
final class DocMemoTests: XCTestCase {

    override func setUp() { super.setUp(); DocMemo.resetForTesting() }
    override func tearDown() { DocMemo.resetForTesting(); super.tearDown() }

    private func doc(_ s: String) -> NSAttributedString { NSAttributedString(string: s) }

    func testTheSameKeyReturnsTheCachedDocumentWithoutRebuilding() {
        var builds = 0
        let a = DocMemo.doc("site", key: 1) { builds += 1; return self.doc("first") }
        let b = DocMemo.doc("site", key: 1) { builds += 1; return self.doc("second") }
        XCTAssertEqual(builds, 1, "a repeat render must not rebuild")
        XCTAssertEqual(a.string, "first")
        XCTAssertEqual(b.string, "first", "the cached value is returned, not a fresh build")
    }

    func testAChangedKeyRebuilds() {
        _ = DocMemo.doc("site", key: 1) { self.doc("old") }
        let updated = DocMemo.doc("site", key: 2) { self.doc("new") }
        XCTAssertEqual(updated.string, "new", "an edit must reach the screen -- a stale document "
                       + "is worse than a slow one, because it looks like lost work")
    }

    func testSitesDoNotCollide() {
        _ = DocMemo.doc("campaigns", key: 1) { self.doc("M") }
        let missions = DocMemo.doc("missions", key: 1) { self.doc("P") }
        XCTAssertEqual(missions.string, "P", "same key, different surface -- must not share an entry")
    }

    func testThePairVariantCachesAndInvalidatesToo() {
        var builds = 0
        _ = DocMemo.pair("done", key: 7) { builds += 1; return (AttributedString("a"), 3) }
        let again = DocMemo.pair("done", key: 7) { builds += 1; return (AttributedString("b"), 9) }
        XCTAssertEqual(builds, 1)
        XCTAssertEqual(again.hidden, 3)
        let fresh = DocMemo.pair("done", key: 8) { (AttributedString("c"), 5) }
        XCTAssertEqual(fresh.hidden, 5)
    }

    // MARK: the key must cover everything the builders read

    private func mission(_ title: String, _ status: String, note: String? = nil,
                       campaign: String? = nil, tasks: [RoadmapTask]? = nil) -> RoadmapMission {
        RoadmapMission(title: title, status: status, note: note, campaign: campaign, tasks: tasks)
    }

    /// Each of these is a field a builder RENDERS. If any is missing from the
    /// key, editing it leaves the old document on screen -- the exact failure
    /// this cache risks, and it would look like the app ignoring you.
    func testEveryRenderedFieldChangesTheKey() {
        let base = [mission("Title", "now", note: "n", campaign: "M",
                          tasks: [RoadmapTask(title: "t", done: false, state: nil)])]
        let ms = [RoadmapCampaign(title: "M", why: "w", status: "now", due: "2026-01-01",
                                   missions_done: 1, missions_total: 2)]
        let k = RoadmapView.docKey(missions: base, campaigns: ms, order: [0], selected: nil)

        let cases: [(String, Int)] = [
            ("title", RoadmapView.docKey(missions: [mission("Other", "now", note: "n", campaign: "M",
                                                        tasks: base[0].tasks)],
                                         campaigns: ms, order: [0], selected: nil)),
            ("status", RoadmapView.docKey(missions: [mission("Title", "next", note: "n", campaign: "M",
                                                         tasks: base[0].tasks)],
                                          campaigns: ms, order: [0], selected: nil)),
            ("note", RoadmapView.docKey(missions: [mission("Title", "now", note: "changed", campaign: "M",
                                                       tasks: base[0].tasks)],
                                        campaigns: ms, order: [0], selected: nil)),
            ("campaign", RoadmapView.docKey(missions: [mission("Title", "now", note: "n", campaign: "Z",
                                                            tasks: base[0].tasks)],
                                             campaigns: ms, order: [0], selected: nil)),
            ("task state", RoadmapView.docKey(
                missions: [mission("Title", "now", note: "n", campaign: "M",
                               tasks: [RoadmapTask(title: "t", done: true, state: nil)])],
                campaigns: ms, order: [0], selected: nil)),
            ("selection", RoadmapView.docKey(missions: base, campaigns: ms, order: [0], selected: 0)),
            ("order", RoadmapView.docKey(missions: base, campaigns: ms, order: [], selected: nil)),
            ("campaign status", RoadmapView.docKey(
                missions: base,
                campaigns: [RoadmapCampaign(title: "M", why: "w", status: "done", due: "2026-01-01",
                                              missions_done: 1, missions_total: 2)],
                order: [0], selected: nil)),
            ("campaign progress", RoadmapView.docKey(
                missions: base,
                campaigns: [RoadmapCampaign(title: "M", why: "w", status: "now", due: "2026-01-01",
                                              missions_done: 2, missions_total: 2)],
                order: [0], selected: nil)),
        ]
        for (what, other) in cases {
            XCTAssertNotEqual(k, other, "editing \(what) must invalidate the memo, or the change "
                              + "never reaches the screen")
        }
    }

    func testIdenticalContentKeysIdentically() {
        let a = [mission("T", "now", note: "n")]
        let b = [mission("T", "now", note: "n")]
        XCTAssertEqual(RoadmapView.docKey(missions: a, campaigns: [], order: [0], selected: nil),
                       RoadmapView.docKey(missions: b, campaigns: [], order: [0], selected: nil),
                       "unchanged content must HIT the cache -- otherwise the memo buys nothing")
    }
}
