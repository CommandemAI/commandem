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
        _ = DocMemo.doc("milestones", key: 1) { self.doc("M") }
        let phases = DocMemo.doc("phases", key: 1) { self.doc("P") }
        XCTAssertEqual(phases.string, "P", "same key, different surface -- must not share an entry")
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

    private func phase(_ title: String, _ status: String, note: String? = nil,
                       milestone: String? = nil, tasks: [RoadmapTask]? = nil) -> RoadmapPhase {
        RoadmapPhase(title: title, status: status, note: note, milestone: milestone, tasks: tasks)
    }

    /// Each of these is a field a builder RENDERS. If any is missing from the
    /// key, editing it leaves the old document on screen -- the exact failure
    /// this cache risks, and it would look like the app ignoring you.
    func testEveryRenderedFieldChangesTheKey() {
        let base = [phase("Title", "now", note: "n", milestone: "M",
                          tasks: [RoadmapTask(title: "t", done: false, state: nil)])]
        let ms = [RoadmapMilestone(title: "M", why: "w", status: "now", due: "2026-01-01",
                                   phases_done: 1, phases_total: 2)]
        let k = RoadmapView.docKey(phases: base, milestones: ms, order: [0], selected: nil)

        let cases: [(String, Int)] = [
            ("title", RoadmapView.docKey(phases: [phase("Other", "now", note: "n", milestone: "M",
                                                        tasks: base[0].tasks)],
                                         milestones: ms, order: [0], selected: nil)),
            ("status", RoadmapView.docKey(phases: [phase("Title", "next", note: "n", milestone: "M",
                                                         tasks: base[0].tasks)],
                                          milestones: ms, order: [0], selected: nil)),
            ("note", RoadmapView.docKey(phases: [phase("Title", "now", note: "changed", milestone: "M",
                                                       tasks: base[0].tasks)],
                                        milestones: ms, order: [0], selected: nil)),
            ("milestone", RoadmapView.docKey(phases: [phase("Title", "now", note: "n", milestone: "Z",
                                                            tasks: base[0].tasks)],
                                             milestones: ms, order: [0], selected: nil)),
            ("task state", RoadmapView.docKey(
                phases: [phase("Title", "now", note: "n", milestone: "M",
                               tasks: [RoadmapTask(title: "t", done: true, state: nil)])],
                milestones: ms, order: [0], selected: nil)),
            ("selection", RoadmapView.docKey(phases: base, milestones: ms, order: [0], selected: 0)),
            ("order", RoadmapView.docKey(phases: base, milestones: ms, order: [], selected: nil)),
            ("milestone status", RoadmapView.docKey(
                phases: base,
                milestones: [RoadmapMilestone(title: "M", why: "w", status: "done", due: "2026-01-01",
                                              phases_done: 1, phases_total: 2)],
                order: [0], selected: nil)),
            ("milestone progress", RoadmapView.docKey(
                phases: base,
                milestones: [RoadmapMilestone(title: "M", why: "w", status: "now", due: "2026-01-01",
                                              phases_done: 2, phases_total: 2)],
                order: [0], selected: nil)),
        ]
        for (what, other) in cases {
            XCTAssertNotEqual(k, other, "editing \(what) must invalidate the memo, or the change "
                              + "never reaches the screen")
        }
    }

    func testIdenticalContentKeysIdentically() {
        let a = [phase("T", "now", note: "n")]
        let b = [phase("T", "now", note: "n")]
        XCTAssertEqual(RoadmapView.docKey(phases: a, milestones: [], order: [0], selected: nil),
                       RoadmapView.docKey(phases: b, milestones: [], order: [0], selected: nil),
                       "unchanged content must HIT the cache -- otherwise the memo buys nothing")
    }
}
