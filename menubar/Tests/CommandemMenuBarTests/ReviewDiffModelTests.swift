import XCTest
@testable import CommandemMenuBar

/// Lane B of the Review redesign (spec 5B). Pure reducer tests: no window, no view.
final class ReviewDiffModelTests: XCTestCase {
    private let ids = ["a", "b", "c"]

    func testNextItemSelectsTheFirstWhenNothingIsSelected() {
        let r = ReviewDiffModel.reduce(ReviewSelection(), key: .nextItem, itemIDs: ids, fileCount: 2)
        XCTAssertEqual(r.item, "a")
    }

    func testJAtTheLastItemStays() {
        let r = ReviewDiffModel.reduce(ReviewSelection(item: "c", file: 1), key: .nextItem, itemIDs: ids, fileCount: 3)
        XCTAssertEqual(r.item, "c")
        XCTAssertEqual(r.file, 1, "staying put must not reset the file")
    }

    func testKAtTheFirstItemStays() {
        let r = ReviewDiffModel.reduce(ReviewSelection(item: "a"), key: .prevItem, itemIDs: ids, fileCount: 1)
        XCTAssertEqual(r.item, "a")
    }

    func testMovingItemResetsTheFile() {
        let r = ReviewDiffModel.reduce(ReviewSelection(item: "a", file: 2), key: .nextItem, itemIDs: ids, fileCount: 4)
        XCTAssertEqual(r.item, "b")
        XCTAssertEqual(r.file, 0)
    }

    func testFileKeysClampAtBothEnds() {
        var s = ReviewSelection(item: "a", file: 0)
        s = ReviewDiffModel.reduce(s, key: .prevFile, itemIDs: ids, fileCount: 3)
        XCTAssertEqual(s.file, 0)
        s = ReviewDiffModel.reduce(s, key: .nextFile, itemIDs: ids, fileCount: 3)
        s = ReviewDiffModel.reduce(s, key: .nextFile, itemIDs: ids, fileCount: 3)
        s = ReviewDiffModel.reduce(s, key: .nextFile, itemIDs: ids, fileCount: 3)
        XCTAssertEqual(s.file, 2, "n stops at the last file")
    }

    func testNoFilesKeepsFileZero() {
        let r = ReviewDiffModel.reduce(ReviewSelection(item: "a", file: 0), key: .nextFile, itemIDs: ids, fileCount: 0)
        XCTAssertEqual(r.file, 0)
    }

    func testSelectionWhoseItemIsGoneFallsToTheFirst() {
        let r = ReviewDiffModel.reduce(ReviewSelection(item: "merged-away", file: 3), key: .nextItem, itemIDs: ids, fileCount: 5)
        XCTAssertEqual(r.item, "a")
        XCTAssertEqual(r.file, 0)
    }

    func testEmptyListClearsTheSelection() {
        let r = ReviewDiffModel.reduce(ReviewSelection(item: "a", file: 1), key: .nextItem, itemIDs: [], fileCount: 0)
        XCTAssertNil(r.item)
    }

    func testViewKeysSetOnlyTheMode() {
        let s = ReviewSelection(item: "b", file: 1, mode: .unified)
        let split = ReviewDiffModel.reduce(s, key: .split, itemIDs: ids, fileCount: 2)
        XCTAssertEqual(split, ReviewSelection(item: "b", file: 1, mode: .split))
        XCTAssertEqual(ReviewDiffModel.reduce(split, key: .unified, itemIDs: ids, fileCount: 2), s)
    }

    func testBranchDiffDecodesTheVerbShape() throws {
        let json = #"{"branch_diff":{"project":"Harbor","branch":"agent/x","base_oid":"a1","head_oid":"b2","merge_base_found":true,"stat":"1 file changed","files":[{"path":"a.go","old_path":"","status":"M","binary":false,"additions":2,"deletions":1,"patch":"@@ -1 +1 @@\n-a\n+b","truncated":false}],"truncated":false,"total_files":1,"error":""}}"#
        let d = try XCTUnwrap(BranchDiff.decode(Data(json.utf8)))
        XCTAssertEqual(d.files.first?.path, "a.go")
        XCTAssertEqual(d.total_files, 1)
        XCTAssertNil(BranchDiff.decode(Data(#"{"other":1}"#.utf8)))
    }
}
