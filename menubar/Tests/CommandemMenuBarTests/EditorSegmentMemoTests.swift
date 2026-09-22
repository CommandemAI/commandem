import XCTest
@testable import CommandemMenuBar

/// The open-mission editor renders as up to THREE pieces -- a document for the
/// missions above the selection, the live row for the selection, a document for
/// the missions below -- and both documents went through `DocMemo` under the
/// SAME site with a key that did not distinguish them.
///
/// DocMemo holds ONE entry per site by design, so a same-key hit is a hit
/// regardless of what was asked for. Head therefore builds and caches, and
/// tail then "hits" and gets HEAD'S DOCUMENT back: the missions above the
/// selection render twice and the ones below vanish. Silent, and invisible to
/// every existing test because DocMemoTests proves the memo does exactly what
/// it says (same key -> cached value) -- the defect is in the KEY, not the memo.
@MainActor
final class EditorSegmentMemoTests: XCTestCase {

    private func missions(_ n: Int) -> [RoadmapMission] {
        (0..<n).map { RoadmapMission(title: "mission \($0)", status: $0 < 3 ? "now" : "next") }
    }

    /// The two segments must not collide, whatever the memo does internally.
    func testHeadAndTailSegmentsDoNotShareAMemoEntry() {
        let ps = missions(9)
        let selected = 4
        let seg = RoadmapView.openDocSplit(Array(0..<9), selected: selected)
        XCTAssertFalse(seg.head.isEmpty, "fixture must produce a head segment")
        XCTAssertFalse(seg.tail.isEmpty, "fixture must produce a tail segment")

        let head = RoadmapView.editorDoc(missions: ps, order: seg.head, selected: selected)
        let tail = RoadmapView.editorDoc(missions: ps, order: seg.tail, selected: selected)
        XCTAssertNotEqual(head.string, tail.string,
                          "fixture is degenerate: the two segments must differ for this to test "
                          + "anything")

        // Now through the memo, exactly as the view does it.
        let hDoc = DocMemo.doc(RoadmapView.editorSite(slot: .head),
                               key: RoadmapView.editorKey(generation: 1, selected: selected,
                                                          slot: .head,
                                                          count: seg.head.count)) { head }
        let tDoc = DocMemo.doc(RoadmapView.editorSite(slot: .tail),
                               key: RoadmapView.editorKey(generation: 1, selected: selected,
                                                          slot: .tail,
                                                          count: seg.tail.count)) { tail }

        XCTAssertEqual(hDoc.string, head.string, "head segment must render head's missions")
        XCTAssertEqual(tDoc.string, tail.string,
                       "tail segment rendered the HEAD document: the missions above the selected "
                       + "one appear twice and the missions below it disappear")
    }

    /// And the key must still invalidate on the things that change the output.
    func testEditorKeyInvalidatesOnGenerationAndSelection() {
        let a = RoadmapView.editorKey(generation: 1, selected: 4, slot: .head, count: 12)
        XCTAssertNotEqual(a, RoadmapView.editorKey(generation: 2, selected: 4, slot: .head, count: 12),
                          "a roadmap edit must invalidate the segment")
        XCTAssertNotEqual(a, RoadmapView.editorKey(generation: 1, selected: 5, slot: .head, count: 12),
                          "moving the selection re-splits the segments")
        XCTAssertNotEqual(a, RoadmapView.editorKey(generation: 1, selected: 4, slot: .tail, count: 12),
                          "head and tail must never share a key")
        XCTAssertNotEqual(a, RoadmapView.editorKey(generation: 1, selected: 4, slot: .head, count: 42),
                          "'Show N more open missions' grows the slice WITHOUT touching generation "
                          + "or selection; a key blind to the count returns the short cached "
                          + "document and the click does nothing (owner report 2026-09-13)")
    }
}
