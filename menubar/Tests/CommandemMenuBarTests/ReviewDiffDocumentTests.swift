import AppKit
import XCTest
@testable import CommandemMenuBar

/// Lane B of the Review redesign (spec 5B): render caps with banners, NSColor only, one document per region.
final class ReviewDiffDocumentTests: XCTestCase {
    private func file(lines: Int, prefix: String = "+") -> BranchDiffFile {
        let body = (1...lines).map { "\(prefix)line\($0)" }.joined(separator: "\n")
        return BranchDiffFile(path: "big.go", status: "M", additions: lines, patch: "@@ -0,0 +1,\(lines) @@\n" + body)
    }

    func testThe2001stLineIsDroppedWithABanner() {
        // patch = 1 hunk header + 2000 added lines = 2001 lines: the last added line (line2000) must go.
        let s = ReviewDiffDocument.file(file(lines: 2000), mode: .unified, dark: true).string
        XCTAssertTrue(s.contains("+line1999"))
        XCTAssertFalse(s.contains("+line2000"), "the 2001st patch line is dropped")
        XCTAssertTrue(s.contains("Showing 2000 of 2001 lines. Open in editor."))
    }

    func testExactlyTheCapHasNoBanner() {
        let s = ReviewDiffDocument.file(file(lines: 1999), mode: .unified, dark: true).string
        XCTAssertTrue(s.contains("+line1999"))
        XCTAssertFalse(s.contains("Showing"))
    }

    func testA20kCharLineIsClippedTo501() {
        let long = "+" + String(repeating: "x", count: 20_000)
        let doc = BranchDiffFile(path: "w.txt", additions: 1, patch: "@@ -0,0 +1 @@\n" + long)
        let lines = ReviewDiffDocument.file(doc, mode: .unified, dark: false).string.components(separatedBy: "\n")
        XCTAssertEqual(lines.map(\.count).max(), 501, "500 characters then an ellipsis")
        XCTAssertTrue(lines.contains { $0.hasSuffix("\u{2026}") })
    }

    func testBinaryFileSaysSoAndShowsNoPatch() {
        let s = ReviewDiffDocument.file(BranchDiffFile(path: "logo.png", binary: true, patch: "GARBAGE"), mode: .unified, dark: true).string
        XCTAssertTrue(s.contains("Binary file, no text diff"))
        XCTAssertFalse(s.contains("GARBAGE"))
    }

    func testReaderTruncationPrintsItsOwnBanner() {
        let f = BranchDiffFile(path: "a", patch: "@@ -1 +1 @@\n+x", truncated: true)
        XCTAssertTrue(ReviewDiffDocument.file(f, mode: .unified, dark: true).string.contains("cut short by the reader"))
    }

    func testDiffColorsAreNSColorAndAddedLinesAreGreen() {
        let doc = ReviewDiffDocument.file(BranchDiffFile(path: "a", patch: "@@ -1 +1 @@\n-old\n+new"), mode: .unified, dark: true)
        let text = doc.string as NSString
        let add = text.range(of: "+new")
        let del = text.range(of: "-old")
        XCTAssertEqual(doc.attribute(.foregroundColor, at: add.location, effectiveRange: nil) as? NSColor, NSColor.systemGreen)
        XCTAssertEqual(doc.attribute(.foregroundColor, at: del.location, effectiveRange: nil) as? NSColor, NSColor.systemRed)
        XCTAssertNotNil(doc.attribute(.backgroundColor, at: add.location, effectiveRange: nil) as? NSColor)
    }

    private func item(_ n: Int) -> ReviewListItem {
        ReviewListItem(id: "i\(n)", project: "P\(n)", headline: "H\(n)", age: "1m", stat: "1 file", trustState: n == 1 ? "verified" : nil)
    }

    func testItemsAreCappedAt200WithABanner() {
        let s = ReviewDiffDocument.items((1...201).map(item), selected: nil).string
        XCTAssertTrue(s.contains("P200"))
        XCTAssertFalse(s.contains("P201"))
        XCTAssertTrue(s.contains("Showing 200 of 201 items."))
        XCTAssertFalse(ReviewDiffDocument.items((1...200).map(item), selected: nil).string.contains("Showing"))
    }

    func testOnlyTheSelectedItemCarriesTheSelectionBackground() {
        let doc = ReviewDiffDocument.items([item(1), item(2)], selected: "i2")
        let text = doc.string as NSString
        let first = text.range(of: "P1"), second = text.range(of: "P2")
        XCTAssertNil(doc.attribute(.backgroundColor, at: first.location, effectiveRange: nil))
        XCTAssertNotNil(doc.attribute(.backgroundColor, at: second.location, effectiveRange: nil))
    }

    func testFilesAreCappedAt300WithABanner() {
        let files = (1...301).map { BranchDiffFile(path: "f\($0).go", additions: 1) }
        let s = ReviewDiffDocument.files(files, selected: 0).string
        XCTAssertTrue(s.contains("f300.go"))
        XCTAssertFalse(s.contains("f301.go"))
        XCTAssertTrue(s.contains("Showing 300 of 301 files."))
    }

    func testSelectedFileIsHighlighted() {
        let doc = ReviewDiffDocument.files([BranchDiffFile(path: "a.go"), BranchDiffFile(path: "b.go")], selected: 1)
        let text = doc.string as NSString
        XCTAssertNil(doc.attribute(.backgroundColor, at: text.range(of: "a.go").location, effectiveRange: nil))
        XCTAssertNotNil(doc.attribute(.backgroundColor, at: text.range(of: "b.go").location, effectiveRange: nil))
    }
}
