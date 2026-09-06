import XCTest
@testable import CommandemMenuBar

/// A one-line command fence used to render as a pane-wide, TWO-line grey box:
/// a right-aligned header row carrying nothing but the Copy chip, then the
/// command on the line below (owner screenshot 2026-09-06, "why is this text
/// box like this? ... why is it split across 2 lines?"). The card's rect is the
/// union of its lines' used rects, so a far-right chip plus a far-left command
/// spans the whole column. These assertions pin the compact shape.
final class CodeFenceRenderTests: XCTestCase {

    private func render(_ md: String) -> NSAttributedString {
        let out = NSMutableAttributedString()
        TranscriptDoc.appendMarkdown(md, into: out,
                                     style: TranscriptDoc.Style(bodySize: 13, designName: "default"))
        return out
    }

    /// THE REGRESSION GUARD: for a one-liner the copy control sits on the SAME
    /// line as the command, so the card is one line tall.
    func testOneLineFenceKeepsTheCopyChipOnTheCommandLine() {
        let doc = render("```\nnpm i -g @openai/codex@latest\n```")
        let line = doc.string.split(separator: "\n").first(where: { $0.contains("npm i -g") })
        XCTAssertNotNil(line, "command line missing: \(doc.string.debugDescription)")
        XCTAssertTrue(line!.contains("Copy"),
                      "copy control landed on its own line -- the shipped bug: \(doc.string.debugDescription)")
    }

    /// A multi-line block keeps the header bar (language left, copy right).
    func testMultiLineFenceKeepsTheHeaderRow() {
        let doc = render("```\ncd /tmp\nls -la\nmake install\n```").string
        let header = doc.split(separator: "\n").first(where: { $0.contains("Copy") })
        XCTAssertNotNil(header)
        XCTAssertFalse(header!.contains("cd /tmp"), "header merged into the code: \(doc.debugDescription)")
        XCTAssertTrue(header!.contains("BASH"), "no inferred language label: \(doc.debugDescription)")
    }

    func testInfersShellForAnUnlabeledCommand() {
        XCTAssertEqual(TranscriptDoc.inferFenceLanguage("npm i -g @openai/codex@latest"), "bash")
        XCTAssertEqual(TranscriptDoc.inferFenceLanguage("$ git status"), "bash")
        XCTAssertEqual(TranscriptDoc.inferFenceLanguage("{\"a\": 1}"), "json")
    }

    /// Conservative by design: an unrecognized block stays unlabeled rather
    /// than being mislabeled.
    func testDoesNotGuessAtArbitraryText() {
        XCTAssertNil(TranscriptDoc.inferFenceLanguage("the quick brown fox"))
        XCTAssertNil(TranscriptDoc.inferFenceLanguage("func main() {}"))
    }

    /// A long single line wraps, which would drag a trailing chip into the
    /// middle of the card, so it keeps the header layout.
    func testLongSingleLineFallsBackToTheHeader() {
        XCTAssertNil(TranscriptDoc.oneLineFence(String(repeating: "x", count: 120)))
        XCTAssertNil(TranscriptDoc.oneLineFence("a\nb"))
        XCTAssertEqual(TranscriptDoc.oneLineFence("  go test ./...\n"), "go test ./...")
    }
}
