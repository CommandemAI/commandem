import XCTest

@testable import CommandemMenuBar

// PreviewSliceTests pins the Files-pane display cap -- the fix for the
// 2026-07-25 auto-sampled hangs (4/5 pane=detail:Files): the read cap bounds
// IO, but the RENDERED Text is what layout re-measures per proposal under the
// nested splits, so the slice is the hang budget.
final class PreviewSliceTests: XCTestCase {

    func testSmallContentPassesThrough() {
        let s = "hello\nworld\n"
        let r = FilesPaneView.previewSlice(s)
        XCTAssertEqual(r.shown, s)
        XCTAssertFalse(r.truncated)
    }

    func testAtCapPassesThrough() {
        let s = String(repeating: "a", count: FilesPaneView.previewDisplayCap)
        let r = FilesPaneView.previewSlice(s)
        XCTAssertEqual(r.shown.count, s.count)
        XCTAssertFalse(r.truncated)
    }

    func testOversizeIsSlicedOnALineBoundary() {
        // 2x the cap of 40-char lines: the slice must be bounded, truncated,
        // and end exactly at a line boundary (no dangling partial line).
        let line = String(repeating: "x", count: 39) + "\n"
        let s = String(repeating: line, count: (FilesPaneView.previewDisplayCap * 2) / line.count)
        let r = FilesPaneView.previewSlice(s)
        XCTAssertTrue(r.truncated)
        XCTAssertLessThanOrEqual(r.shown.count, FilesPaneView.previewDisplayCap)
        XCTAssertFalse(r.shown.hasSuffix("\n"), "cut lands BEFORE the boundary newline")
        XCTAssertTrue(r.shown.allSatisfy { $0 == "x" || $0 == "\n" })
        // Every retained line is intact (39 x's), so nothing was cut mid-line.
        XCTAssertTrue(r.shown.split(separator: "\n").allSatisfy { $0.count == 39 })
    }

    func testOneGiantLineStillBounded() {
        // No newline anywhere: fall back to a hard cut -- bounded beats pretty.
        let s = String(repeating: "y", count: FilesPaneView.previewDisplayCap * 3)
        let r = FilesPaneView.previewSlice(s)
        XCTAssertTrue(r.truncated)
        XCTAssertEqual(r.shown.count, FilesPaneView.previewDisplayCap)
    }

    func testMultibyteContentNeverSplitsARune() {
        // String.prefix is Character-based, so a rune can't split; pin it
        // anyway against a future byte-based "optimization".
        let s = String(repeating: "日本語テキスト\n", count: FilesPaneView.previewDisplayCap / 4)
        let r = FilesPaneView.previewSlice(s)
        XCTAssertTrue(r.truncated)
        XCTAssertNotNil(r.shown.data(using: .utf8))
        XCTAssertTrue(r.shown.split(separator: "\n").allSatisfy { $0 == "日本語テキスト" })
    }
}
