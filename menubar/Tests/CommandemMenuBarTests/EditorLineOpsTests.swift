import XCTest
@testable import CommandemMenuBar

// Verifies the pure line transforms behind the minor-edit-parity editor commands
// (duplicate-line, move-line up/down). The transform is the verifiable half; the
// keyboard wiring needs a live click-through.
final class EditorLineOpsTests: XCTestCase {
    func testDuplicateInsertsCopyBelowAndFollowsCaret() {
        let r = EditorLineOps.duplicate("a\nb\nc", line: 2)
        XCTAssertEqual(r.text, "a\nb\nb\nc")
        XCTAssertEqual(r.cursorLine, 3)  // caret follows to the copy
    }

    func testDuplicateFirstAndLastLine() {
        XCTAssertEqual(EditorLineOps.duplicate("x\ny", line: 1).text, "x\nx\ny")
        XCTAssertEqual(EditorLineOps.duplicate("x\ny", line: 2).text, "x\ny\ny")
    }

    func testMoveUpSwapsWithLineAbove() {
        let r = EditorLineOps.moveUp("a\nb\nc", line: 2)
        XCTAssertEqual(r.text, "b\na\nc")
        XCTAssertEqual(r.cursorLine, 1)
    }

    func testMoveDownSwapsWithLineBelow() {
        let r = EditorLineOps.moveDown("a\nb\nc", line: 2)
        XCTAssertEqual(r.text, "a\nc\nb")
        XCTAssertEqual(r.cursorLine, 3)
    }

    func testMoveUpAtTopIsNoOp() {
        let r = EditorLineOps.moveUp("a\nb", line: 1)
        XCTAssertEqual(r.text, "a\nb")
        XCTAssertEqual(r.cursorLine, 1)
    }

    func testMoveDownAtBottomIsNoOp() {
        let r = EditorLineOps.moveDown("a\nb", line: 2)
        XCTAssertEqual(r.text, "a\nb")
        XCTAssertEqual(r.cursorLine, 2)
    }

    func testOutOfRangeLineIsNoOp() {
        XCTAssertEqual(EditorLineOps.duplicate("a", line: 9).text, "a")
        XCTAssertEqual(EditorLineOps.moveDown("a", line: 0).text, "a")
    }

    // Go-to-line is the one editor command CodeEditSourceEditor ships nothing
    // for. Resolution is pure so the CLAMP contract is pinned without a live
    // editor: an out-of-range number is the END of the file, not an error.
    func testResolveGoToLineClampsRatherThanRejecting() {
        let text = "a\nb\nc"   // 3 lines
        XCTAssertEqual(EditorLineOps.resolveGoToLine(text, input: "2"), 2)
        XCTAssertEqual(EditorLineOps.resolveGoToLine(text, input: "1"), 1)
        XCTAssertEqual(EditorLineOps.resolveGoToLine(text, input: "3"), 3)
        // Past the end clamps to the last line -- "9999" means "the bottom",
        // and bouncing it back as an error would be a pointless dead end.
        XCTAssertEqual(EditorLineOps.resolveGoToLine(text, input: "9999"), 3)
        // Surrounding whitespace is a typo, not a refusal.
        XCTAssertEqual(EditorLineOps.resolveGoToLine(text, input: "  2 "), 2)
    }

    func testResolveGoToLineRejectsUnusableInput() {
        let text = "a\nb\nc"
        // nil means "leave the caret alone" -- never jump somewhere arbitrary.
        XCTAssertNil(EditorLineOps.resolveGoToLine(text, input: ""))
        XCTAssertNil(EditorLineOps.resolveGoToLine(text, input: "   "))
        XCTAssertNil(EditorLineOps.resolveGoToLine(text, input: "abc"))
        XCTAssertNil(EditorLineOps.resolveGoToLine(text, input: "0"))
        XCTAssertNil(EditorLineOps.resolveGoToLine(text, input: "-4"))
    }

    func testResolveGoToLineHandlesAnEmptyBuffer() {
        // An empty document still has line 1; count must never clamp to 0.
        XCTAssertEqual(EditorLineOps.resolveGoToLine("", input: "5"), 1)
        XCTAssertEqual(EditorLineOps.resolveGoToLine("", input: "1"), 1)
    }
}
