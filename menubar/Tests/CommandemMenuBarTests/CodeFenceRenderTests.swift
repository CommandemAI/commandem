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

    /// The copy chip must be an ATOMIC run: it carries a `.backgroundColor`,
    /// and TextKit breaks a line at any ordinary space, so a space INSIDE the
    /// label lets the pill split across two lines -- and the fill then paints
    /// across the remainder of the first line fragment, which reads as a stray
    /// text selection (owner screenshot 2026-09-08). Every label must therefore
    /// join its words with NBSP.
    func testCopyChipLabelHasNoBreakableSpace() {
        for md in ["```\ncd /tmp\n```",                      // one-line card
                   "```\ncd /tmp\nls -la\nmake install\n```",  // header card
                   "| a | b |\n| --- | --- |\n| 1 | 2 |"] {   // table chip
            let doc = render(md)
            // Find the chip by what MAKES it breakable: the run that carries a
            // background fill and the copy link. Asserting on the run (not on a
            // slice of the flattened string) is what keeps this non-vacuous --
            // a string scan that stops at a space can never observe one.
            var found = 0
            doc.enumerateAttribute(.backgroundColor, in: NSRange(location: 0, length: doc.length)) {
                value, range, _ in
                guard value != nil,
                      let url = doc.attribute(.link, at: range.location, effectiveRange: nil) as? URL,
                      url.absoluteString.contains("copyblock") else { return }
                found += 1
                let chip = (doc.string as NSString).substring(with: range)
                XCTAssertFalse(chip.contains(" "),
                               "breakable space inside the copy chip: \(chip.debugDescription)")
            }
            XCTAssertEqual(found, 1, "expected exactly one copy chip in \(md.debugDescription)")
        }
    }

    /// THE CAP GUARD. The one-line card TRAILS the chip on the code's own line,
    /// so the cap has to budget for code + separator + chip -- not for the code
    /// alone. It did not: at 88 the code already filled the pane, so a 66-char
    /// line still wrapped the pill (the reported bug). Verified RED at the old
    /// cap of 88; a guard never seen red is not known to work.
    func testOneLineCapLeavesRoomForTheChipItTrails() {
        XCTAssertLessThanOrEqual(
            TranscriptDoc.oneLineFenceCap + TranscriptDoc.oneLineChipBudget, 88,
            "code + chip must fit where the code alone used to")

        // The exact line from the owner's screenshot: 66 characters, accepted
        // by the old cap, and it wrapped. It must take the header layout now.
        let reported = "five_hour: 0.09  |  seven_day: 0.97   \u{2190} live, from a headless call"
        XCTAssertEqual(reported.count, 66, "fixture drifted from the reported line")
        XCTAssertNil(TranscriptDoc.oneLineFence(reported),
                     "a line this long cannot also carry a trailing chip")

        // ...while the short command the compact card exists for still gets it.
        XCTAssertNotNil(TranscriptDoc.oneLineFence("npm i -g @openai/codex@latest"))
    }
}
