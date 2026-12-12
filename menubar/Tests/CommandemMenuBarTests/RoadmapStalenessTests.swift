import XCTest
@testable import CommandemMenuBar

/// A refetch must actually reach the screen.
///
/// TWO FIELD REPORTS, one root cause: "the reload button doesn't seem to be
/// working", and missions an agent completes never moving to done. Both were
/// the roadmap's document memo. `dataGen` is the memo's key; the full pane's
/// applyPayload updated the DATA and left the generation alone, so every
/// memoized document -- campaigns, the open editor, the done tail -- kept
/// serving its previous build. The data was fresh and the pixels were not.
///
/// These pin the key's CONTRACT rather than the loader's internals, because
/// the loader is @State-bound and the contract is what actually matters: a
/// changed generation must change every document key.
final class RoadmapStalenessTests: XCTestCase {

    /// The companion keeps one view identity while selection changes. A late
    /// Acme Web subprocess result must therefore be rejected after Sampletool is
    /// activated, even if the subprocess itself ignored task cancellation.
    func testProjectSwitchRejectsPreviousProjectsResult() {
        var fence = RoadmapLoadFence()
        let webApp = fence.activate("Acme Web")
        let sampletool = fence.activate("Sampletool")

        XCTAssertFalse(fence.accepts(webApp),
                       "a previous project's roadmap must never enter the active view")
        XCTAssertTrue(fence.accepts(sampletool))
        XCTAssertNil(fence.request(for: "Acme Web"),
                     "late mutation work from the old view must not start another load")
    }

    func testNewerReloadAndCancellationInvalidateOlderResults() {
        var fence = RoadmapLoadFence()
        _ = fence.activate("Sampletool")
        let first = fence.request(for: "Sampletool")!
        let second = fence.request(for: "Sampletool")!

        XCTAssertFalse(fence.accepts(first), "the latest reload owns the visible state")
        XCTAssertTrue(fence.accepts(second))
        XCTAssertFalse(fence.accepts(second, cancelled: true),
                       "a cancelled task cannot publish even when its generation is current")
    }

    func testGenerationChangesEveryDocumentKey() {
        // Campaigns (site 1), done tail (site 3), open editor (editorKey).
        XCTAssertNotEqual(RoadmapView.genKey(1, 1, 0), RoadmapView.genKey(2, 1, 0),
                          "milestones must rebuild on a new generation")
        XCTAssertNotEqual(RoadmapView.genKey(1, 3, 0), RoadmapView.genKey(2, 3, 0),
                          "the done tail must rebuild on a new generation")
        XCTAssertNotEqual(RoadmapView.editorKey(generation: 1, selected: nil, slot: .head, count: 8),
                          RoadmapView.editorKey(generation: 2, selected: nil, slot: .head, count: 8),
                          "the open editor must rebuild on a new generation")
    }

    /// Distinct SITES must not collide at the same generation, or one
    /// section's document would be served for another (the head/tail class).
    func testSitesStayDistinctWithinAGeneration() {
        let keys = Set([
            RoadmapView.genKey(7, 1, 0),
            RoadmapView.genKey(7, 3, 0),
            RoadmapView.editorKey(generation: 7, selected: nil, slot: .head, count: 8),
            RoadmapView.editorKey(generation: 7, selected: nil, slot: .tail, count: 8),
        ])
        XCTAssertEqual(keys.count, 4, "every document site needs its own key")
    }

    /// And the memo honours it end to end: same key serves the cache, a new
    /// generation rebuilds.
    func testMemoRebuildsOnlyOnGenerationChange() {
        var builds = 0
        func doc(_ gen: Int) -> String {
            DocMemo.doc("test.staleness", key: RoadmapView.genKey(gen, 1, 0)) {
                builds += 1
                return NSAttributedString(string: "generation \(gen)")
            }.string
        }
        XCTAssertEqual(doc(1), "generation 1")
        XCTAssertEqual(doc(1), "generation 1")
        XCTAssertEqual(builds, 1, "same generation must serve the cache")
        XCTAssertEqual(doc(2), "generation 2",
                       "a bumped generation must produce the NEW document -- not bumping it is "
                       + "exactly what made Reload look broken")
        XCTAssertEqual(builds, 2)
    }

    /// Field reproduction, 2026-09-27: after Nimbus had populated the global
    /// campaigns memo, a freshly mounted Sampleform roadmap reached the same local
    /// generation. Its missions were Sampleform's, but its campaign document was
    /// the cached Nimbus document. Equal generations in different views are
    /// normal, so project identity belongs in the memo site.
    func testEqualGenerationsDoNotShareDocumentsAcrossProjects() {
        DocMemo.resetForTesting()
        let key = RoadmapView.genKey(2, 1, 0)
        let pathem = RoadmapView.memoSite(project: "Nimbus", document: "campaigns")
        let sampleform = RoadmapView.memoSite(project: "Sampleform", document: "campaigns")

        _ = DocMemo.doc(pathem, key: key) {
            NSAttributedString(string: "A power-user Finder replacement")
        }
        let visible = DocMemo.doc(sampleform, key: key) {
            NSAttributedString(string: "Every eligible payout captured, hands-off")
        }

        XCTAssertNotEqual(pathem, sampleform)
        XCTAssertEqual(visible.string, "Every eligible payout captured, hands-off",
                       "Sampleform must not render Nimbus's equal-generation campaign document")
    }
}
