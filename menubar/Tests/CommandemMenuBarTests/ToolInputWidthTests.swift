import XCTest
@testable import CommandemMenuBar

/// The tool row must never let a long input dictate the pane's width.
///
/// FIELD BUG (2026-08-21 screenshot): a grep one-liner rendered as a single
/// unwrapped line that ran past the chat pane and across the roadmap
/// companion beside it -- and worse, the composer stopped accepting input,
/// because the pane's usable width had been pushed out from under it.
///
/// The row already had `.lineLimit(1)`, which is exactly the trap: line limit
/// bounds the lines DRAWN, never the Text's ideal WIDTH. The settled document
/// had always capped this string (buildFragment, 80 chars); the live row never
/// did, which is why the bug only ever appeared mid-turn.
final class ToolInputWidthTests: XCTestCase {

    func testLongInputIsBounded() {
        let long = "echo \"=== ingest handler ===\"; " + String(repeating: "grep -n json:deckstring ", count: 40)
        let out = ChatMessageRow.toolInputPreview(long)
        XCTAssertLessThanOrEqual(out.count, ChatMessageRow.toolInputPreviewCap + 1,
                                 "an uncapped preview is what asked the layout for hundreds of "
                                 + "points of width and broke the pane")
        XCTAssertTrue(out.contains("\u{2026}"), "truncation must be visible, not silent")
    }

    /// Middle truncation, because the head names the program and the tail
    /// names the target -- both matter more than the middle.
    func testTruncationKeepsBothEnds() {
        let s = "START" + String(repeating: "x", count: 400) + "END"
        let out = ChatMessageRow.toolInputPreview(s)
        XCTAssertTrue(out.hasPrefix("START"), "the head names the program")
        XCTAssertTrue(out.hasSuffix("END"), "the tail names the target")
    }

    /// A short input is passed through untouched -- the cap must not add
    /// ellipses to things that fit.
    func testShortInputUnchanged() {
        XCTAssertEqual(ChatMessageRow.toolInputPreview("go test ./..."), "go test ./...")
    }

    /// A multi-line heredoc must not silently render as its first line only:
    /// newlines are flattened so the row shows it IS one long command.
    func testNewlinesAreFlattenedNotHidden() {
        let out = ChatMessageRow.toolInputPreview("cat <<EOF\nline two\nline three\nEOF")
        XCTAssertFalse(out.contains("\n"), "a newline in a one-line row hides the rest")
        XCTAssertTrue(out.contains("line two"), "flattening must preserve content, not drop it")
    }
}
