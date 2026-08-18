import XCTest
@testable import CommandemMenuBar

/// Contracts for the LOG pane's document conversion.
///
/// FIELD EVIDENCE: "it just froze while i was scrolling a log and doing nothing
/// else" (owner, 2026-08-16). The pane was a per-LINE `ForEach` of up to 2000
/// monospaced `Text`s in a `LazyVStack` in a `ScrollView`, live-appended under
/// --follow and force-laid-out top-to-bottom by the scroll-to-end -- the shape
/// measured at 229x (chat transcript) and 40.5x (roadmap) against one document.
///
/// These pin the two things the conversion could get wrong: the display cap
/// (a read cap is not a render cap -- one unbounded string inside a document
/// re-creates the wedge inside the fix) and the honesty of the banner that
/// reports it.
final class LogDocTests: XCTestCase {

    func testShortLogIsWholeAndHidesNothing() {
        let lines = ["one", "two", "", "four"]
        let doc = LogPaneView.logDocText(lines)
        XCTAssertEqual(doc.text, "one\ntwo\n\nfour", "blank lines survive as blank lines")
        XCTAssertEqual(doc.hiddenLines, 0, "no banner when everything fits")
    }

    func testEmptyLogIsEmptyNotACrash() {
        let doc = LogPaneView.logDocText([])
        XCTAssertEqual(doc.text, "")
        XCTAssertEqual(doc.hiddenLines, 0)
    }

    func testTailIsKeptBecauseALogIsReadFromTheEnd() {
        let lines = (0..<8000).map { "line \($0) " + String(repeating: "x", count: 40) }
        let doc = LogPaneView.logDocText(lines)
        XCTAssertTrue(doc.text.hasSuffix(lines.last!),
                      "the newest line is always visible -- a log is read from the end")
        XCTAssertFalse(doc.text.contains("line 0 "), "the oldest is what gets dropped")
    }

    func testDisplayCapBoundsWhatOneTextLaysOut() {
        let lines = (0..<8000).map { "line \($0) " + String(repeating: "x", count: 40) }
        let doc = LogPaneView.logDocText(lines)
        XCTAssertLessThanOrEqual(doc.text.count, DisplaySlice.cap,
                                 "one Text never lays out more than the one-pass budget")
        XCTAssertGreaterThan(doc.hiddenLines, 0, "and the drop is reported, never silent")
    }

    func testHiddenCountIsInLinesAndAddsUp() {
        let lines = (0..<8000).map { "line \($0) " + String(repeating: "x", count: 40) }
        let doc = LogPaneView.logDocText(lines)
        let shownLines = doc.text.isEmpty ? 0 : doc.text.reduce(1) { $1 == "\n" ? $0 + 1 : $0 }
        XCTAssertEqual(shownLines + doc.hiddenLines, lines.count,
                       "shown + hidden accounts for every line the CLI returned")
    }

    func testSliceLandsOnALineBoundary() {
        let lines = (0..<8000).map { "line \($0) " + String(repeating: "x", count: 40) }
        let doc = LogPaneView.logDocText(lines)
        XCTAssertTrue(doc.text.hasPrefix("line "),
                      "the cut is on a newline -- never a half-rendered line")
    }

    func testOneEnormousLineStillCannotBlowTheBudget() {
        // The pathological case the cap exists for: a single 1MB line (a JSON
        // dump, a stack trace) that no line-count limit bounds.
        let doc = LogPaneView.logDocText([String(repeating: "z", count: 1_000_000)])
        XCTAssertLessThanOrEqual(doc.text.count, DisplaySlice.cap)
    }
}
