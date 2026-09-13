import XCTest
@testable import CommandemMenuBar

/// A refetch must actually reach the screen.
///
/// TWO FIELD REPORTS, one root cause: "the reload button doesn't seem to be
/// working", and phases an agent completes never moving to done. Both were
/// the roadmap's document memo. `dataGen` is the memo's key; the full pane's
/// applyPayload updated the DATA and left the generation alone, so every
/// memoized document -- milestones, the open editor, the done tail -- kept
/// serving its previous build. The data was fresh and the pixels were not.
///
/// These pin the key's CONTRACT rather than the loader's internals, because
/// the loader is @State-bound and the contract is what actually matters: a
/// changed generation must change every document key.
final class RoadmapStalenessTests: XCTestCase {

    func testGenerationChangesEveryDocumentKey() {
        // Milestones (site 1), done tail (site 3), open editor (editorKey).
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
}
