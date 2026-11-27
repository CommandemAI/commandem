import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Contracts for the History pane's turn-list document conversion.
///
/// The turn list was a `ForEach` over an UNBOUNDED collection (a long session
/// carries hundreds of turns), each row a nested VStack>HStack -- the shape the
/// chat transcript had before it became a TextKit document and measured 229x.
/// The pre-existing per-row fold bounded each turn's CONTENT but never the row
/// COUNT, and a row count is itself a cost (the diff pane proved that: four
/// row-count caps failed, and making each row cheaper made it 3x worse).
///
/// These pin BOTH caps, because either alone leaves a hole, plus the read-only
/// affordances the rows carried.
final class HistoryDocTests: XCTestCase {

    private func turn(_ role: String, _ text: String, _ ts: String = "") -> CommandemSessions.Turn {
        CommandemSessions.Turn(role: role, text: text, ts: ts)
    }
    private func doc(_ turns: [CommandemSessions.Turn])
        -> (text: AttributedString, hiddenTurns: Int) {
        HistoryPaneView.historyDocText(turns, time: { _ in "12:34" })
    }

    func testShortSessionRendersEveryTurnInOrder() {
        let d = doc([turn("user", "first question"), turn("assistant", "first answer")])
        let s = String(d.text.characters)
        XCTAssertEqual(d.hiddenTurns, 0)
        let q = s.range(of: "first question"), a = s.range(of: "first answer")
        XCTAssertNotNil(q); XCTAssertNotNil(a)
        XCTAssertTrue(q!.lowerBound < a!.lowerBound, "chronological order survives the reversal")
    }

    func testRoleAndTimestampSurviveAsAttributedRuns() {
        let d = doc([turn("user", "hi", "2026-08-18T12:34:00Z")])
        let s = String(d.text.characters)
        XCTAssertTrue(s.contains("USER"), "the role label is kept")
        XCTAssertTrue(s.contains("12:34"), "and its timestamp")
        XCTAssertTrue(d.text.runs.contains { $0.foregroundColor == .blue },
                      "a user turn keeps its color -- per-run attributes, not a lost affordance")
        XCTAssertTrue(d.text.runs.contains { $0.font == .caption2 },
                      "the two type sizes the rows used both survive")
    }

    func testPerTurnFoldStillBoundsOnePastedFile() {
        let fat = String(repeating: "p", count: 200_000)
        let d = doc([turn("user", fat)])
        let s = String(d.text.characters)
        XCTAssertLessThan(s.count, DisplaySlice.rowCap + 200,
                          "one enormous turn is folded, exactly as the row did")
        XCTAssertTrue(s.contains("Resume in Chat for the full turn"),
                      "and the escape to the full text is still offered")
        XCTAssertTrue(s.contains("200000 characters"), "with the honest size")
    }

    func testTotalBudgetBoundsTheTURNCOUNTNotJustEachTurn() {
        // The hole a per-row fold alone leaves: 500 folded turns is ~3MB in a
        // single Text -- the wedge rebuilt inside the fix.
        let many = (0..<500).map { turn($0 % 2 == 0 ? "user" : "assistant",
                                        String(repeating: "x", count: 5000)) }
        let d = doc(many)
        XCTAssertLessThan(String(d.text.characters).count, DisplaySlice.cap + DisplaySlice.rowCap,
                          "one Text never lays out more than the one-pass budget")
        XCTAssertGreaterThan(d.hiddenTurns, 0, "and the drop is reported, never silent")
    }

    func testTheTailSurvivesBecauseASessionIsReadFromItsNewestEnd() {
        let many = (0..<500).map { turn("user", "turn \($0) " + String(repeating: "x", count: 5000)) }
        let d = doc(many)
        let s = String(d.text.characters)
        XCTAssertTrue(s.contains("turn 499"), "the newest turn is always visible")
        XCTAssertFalse(s.contains("turn 0 "), "the oldest is what gets dropped")
    }

    func testMonstrousTurnsStillPaintSeveralRatherThanAnEmptyPane() {
        // Why an empty pane is impossible here, stated as a test rather than
        // assumed: the per-turn fold is SMALLER than the total budget, so the
        // worst case is a handful of maximally-folded turns, never zero. (The
        // builder's "always paint one" guard is belt-and-braces for a future
        // cap change, not what saves this case.) Painting nothing would read
        // as "this session is empty", which is a lie.
        XCTAssertLessThan(DisplaySlice.rowCap, DisplaySlice.cap)
        let monstrous = (0..<50).map { _ in turn("user", String(repeating: "y", count: 500_000)) }
        let d = doc(monstrous)
        XCTAssertFalse(String(d.text.characters).isEmpty, "never an empty pane")
        XCTAssertGreaterThanOrEqual(50 - d.hiddenTurns, DisplaySlice.cap / (DisplaySlice.rowCap * 2),
                                    "several turns paint even when every one folds at the cap")
        XCTAssertGreaterThan(d.hiddenTurns, 0, "and the remainder is reported")
    }

    func testEmptySessionIsEmptyNotACrash() {
        let d = doc([])
        XCTAssertTrue(String(d.text.characters).isEmpty)
        XCTAssertEqual(d.hiddenTurns, 0)
    }
}
