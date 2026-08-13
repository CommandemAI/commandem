import XCTest
@testable import CommandemMenuBar

/// Contract tests for the split diff's one-Text columns (phase 146, the
/// 2026-08-13 detail:Diff wedge): both sides must emit EXACTLY one text line
/// per row so the columns stay row-aligned by construction, and the render
/// cap must bound what one line typesets.
final class SplitColumnTests: XCTestCase {

    private func row(_ id: Int, left: SplitDiffCell, right: SplitDiffCell) -> SplitDiffRow {
        SplitDiffRow(id: id, left: left, right: right)
    }

    func testOneLinePerRowKeepsColumnsAligned() {
        let rows = [
            row(0, left: .init(lineNumber: 1, text: "old line", kind: .removed),
                right: .init(lineNumber: nil, text: "", kind: .blank)),
            row(1, left: .init(lineNumber: nil, text: "", kind: .blank),
                right: .init(lineNumber: 1, text: "new line", kind: .added)),
            row(2, left: .init(lineNumber: 2, text: "ctx", kind: .context),
                right: .init(lineNumber: 2, text: "ctx", kind: .context)),
        ]
        let left = String(SplitDiffView.columnText(rows: rows, side: .left).characters)
        let right = String(SplitDiffView.columnText(rows: rows, side: .right).characters)
        XCTAssertEqual(left.filter { $0 == "\n" }.count, rows.count - 1,
                       "left column: one text line per row, exactly")
        XCTAssertEqual(right.filter { $0 == "\n" }.count, rows.count - 1,
                       "right column: one text line per row, exactly")
        XCTAssertTrue(left.contains("old line"))
        XCTAssertTrue(right.contains("new line"))
    }

    func testLineNumbersPadIntoTheGutter() {
        let rows = [row(0, left: .init(lineNumber: 42, text: "x", kind: .context),
                        right: .init(lineNumber: 42, text: "x", kind: .context))]
        let left = String(SplitDiffView.columnText(rows: rows, side: .left).characters)
        XCTAssertTrue(left.hasPrefix("42    "), "the number pads to a fixed-width gutter")
    }

    func testMonsterLineIsCappedNotTypeset() {
        // Belt (cell init) and suspenders (columnText) both cap; the column
        // line must never exceed the render cap regardless of which fired.
        let rows = [row(0, left: .init(lineNumber: 1,
                                       text: String(repeating: "m", count: 5000),
                                       kind: .context),
                        right: .init(lineNumber: nil, text: "", kind: .blank))]
        let left = String(SplitDiffView.columnText(rows: rows, side: .left).characters)
        XCTAssertLessThanOrEqual(left.count, DiffText.maxLineChars + 10,
                                 "a minified line must not typeset past the cap")
        XCTAssertTrue(left.contains("\u{2026}"), "truncation is visible, never silent")
    }

    func testColorRunsFollowKind() {
        let rows = [
            row(0, left: .init(lineNumber: 1, text: "gone", kind: .removed),
                right: .init(lineNumber: 1, text: "here", kind: .added)),
        ]
        let left = SplitDiffView.columnText(rows: rows, side: .left)
        let hasRed = left.runs.contains { $0.foregroundColor == StatusPalette.bad }
        XCTAssertTrue(hasRed, "a removed line carries the removal color run")
        let right = SplitDiffView.columnText(rows: rows, side: .right)
        let hasGreen = right.runs.contains { $0.foregroundColor == StatusPalette.good }
        XCTAssertTrue(hasGreen, "an added line carries the addition color run")
    }
}
