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
}
