import XCTest
@testable import CommandemMenuBar

// Pins DiffText's RENDER cap -- the "a read cap is not a render cap" lesson
// (FilesPaneView.previewDisplayCap) applied to the diff renderer after the
// first `make soak` run reproduced the field freeze here (2026-08-09: two
// 5.5s HANGs in pane=detail:Diff; the hang sample bottomed in 1377 CoreText
// typesetting frames under ~20 nested stack/flex-frame levels). The hang
// budget is what a single pass LAYS OUT, so the cap must bound BOTH
// dimensions: row count AND bytes per row. The soak is the runtime guard for
// the recursion class; this pins the deterministic contract it relies on.
@MainActor
final class DiffRenderCapTests: XCTestCase {

    func testRowCountIsCapped() {
        let raw = Array(repeating: "+ short line", count: DiffText.maxLines * 5)
            .joined(separator: "\n")
        let d = DiffText.displayLines(raw)
        XCTAssertEqual(d.lines.count, DiffText.maxLines)
        XCTAssertEqual(d.total, DiffText.maxLines * 5,
                       "the banner must still report the TRUE total")
    }

    func testLineLengthIsCapped() {
        // The killer shape: one minified/generated line. Typesetting it in
        // full, re-measured by the pane's proposal fan-out, is the wedge.
        let monster = "+" + String(repeating: "x", count: 40_000)
        let d = DiffText.displayLines(monster + "\nshort")
        XCTAssertEqual(d.lines.count, 2)
        XCTAssertLessThanOrEqual(d.lines[0].count, DiffText.maxLineChars + 1,
                                 "a rendered diff line must be sliced to the display cap (+ellipsis)")
        XCTAssertTrue(d.lines[0].hasSuffix("…"),
                      "truncation must be visible, not silent")
        XCTAssertEqual(d.lines[1], "short", "lines under the cap pass through untouched")
    }

    func testTotalLayoutBudgetIsBounded() {
        // The product of the two caps is the single-pass layout budget. Keep
        // it under ~256KB of text: the FilesPaneView precedent (48KB for one
        // Text) scaled for per-row Texts, which SwiftUI can skip individually.
        // Raising either cap past this budget needs a `make soak` pass to
        // justify it, not just a green unit suite.
        XCTAssertLessThanOrEqual(DiffText.maxLines * (DiffText.maxLineChars + 1), 262_144)
    }

    func testEmptyAndSmallDiffsUntouched() {
        XCTAssertEqual(DiffText.displayLines("").lines, [""])
        let d = DiffText.displayLines("+a\n-b\n c")
        XCTAssertEqual(d.lines, ["+a", "-b", " c"])
        XCTAssertEqual(d.total, 3)
    }

    // The second soak run's lesson: independent caps COMPOSE MULTIPLICATIVELY.
    // The per-DiffText row cap times the hunk-count cap still allowed ~24k
    // Texts in one pass (60 hunks x 400 rows); the GLOBAL hunk line budget is
    // what actually bounds the pane.
    func testHunkLineBudgetIsGlobal() {
        // Many small hunks: fit until the budget is spent.
        let small = Array(repeating: 30, count: 100)
        let n = HunkStagingView.budgetedHunkCount(lineCounts: small)
        XCTAssertEqual(n, HunkStagingView.lineBudget / 30,
                       "small hunks should pack exactly up to the budget")
        // One monster hunk: still shown (never an empty pane), and its COST
        // is what DiffText will actually render (the 400-row clamp), so a
        // small following hunk still fits the remaining budget.
        XCTAssertEqual(HunkStagingView.budgetedHunkCount(lineCounts: [100_000, 50]), 2)
        // A worst case can no longer exceed budget + one clamped hunk.
        let monsterAll = Array(repeating: 100_000, count: 60)
        let shown = HunkStagingView.budgetedHunkCount(lineCounts: monsterAll)
        XCTAssertEqual(shown, 1, "monster hunks must not stack past the budget")
        XCTAssertLessThanOrEqual(HunkStagingView.lineBudget, 1000,
                                 "raising the global budget needs a `make soak` pass, not just green units")
    }
}
