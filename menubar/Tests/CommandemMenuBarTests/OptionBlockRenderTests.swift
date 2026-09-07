import XCTest
@testable import CommandemMenuBar

/// The ```options renderer shipped WRONG TWICE before this test existed, both
/// times because `.backgroundColor` fills the whole LINE FRAGMENT (the container
/// width), so a long option painted as a ragged full-width bar that read as
/// highlighted text rather than a choice. These assertions pin the shape of the
/// output so that class cannot come back silently.
final class OptionBlockRenderTests: XCTestCase {

    private func render(_ body: String, multi: Bool) -> NSAttributedString {
        TranscriptDoc.optionChips(body, style: TranscriptDoc.Style(bodySize: 13, designName: "default"), multi: multi)
    }

    /// THE REGRESSION GUARD: no run may carry a background fill.
    func testNoBackgroundFillAnywhere() {
        for multi in [false, true] {
            let s = render("Alpha option that is quite long indeed\nBeta\nGamma", multi: multi)
            s.enumerateAttribute(.backgroundColor, in: NSRange(location: 0, length: s.length)) { v, r, _ in
                XCTAssertNil(v, "background fill at \(r) (multi=\(multi)) floods the line fragment -- the shipped bug")
            }
        }
    }

    func testSingleSelectIsANumberedList() {
        let s = render("Alpha\nBeta\nGamma", multi: false).string
        XCTAssertTrue(s.contains("Pick one"), "missing the header: \(s)")
        XCTAssertTrue(s.contains("1. Alpha"), "not numbered: \(s)")
        XCTAssertTrue(s.contains("2. Beta"))
        XCTAssertTrue(s.contains("3. Gamma"))
    }

    func testMultiSelectRendersCheckboxesAndAnAction() {
        let s = render("Alpha\nBeta", multi: true).string
        XCTAssertTrue(s.contains("Pick any"), "missing the multi header: \(s)")
        XCTAssertTrue(s.contains("\u{2610}"), "no unchecked box: \(s)")
        XCTAssertTrue(s.contains("check one or more"), "no send action: \(s)")
    }

    /// Every row must be tappable, or the whole affordance is decorative.
    func testEveryOptionRowIsALink() {
        for multi in [false, true] {
            let s = render("Alpha\nBeta", multi: multi)
            var linked = 0
            s.enumerateAttribute(.link, in: NSRange(location: 0, length: s.length)) { v, _, _ in
                if v != nil { linked += 1 }
            }
            XCTAssertGreaterThanOrEqual(linked, 2, "options not tappable (multi=\(multi))")
        }
    }

    /// Bullets/enumerators the agent may include are stripped, matching the Go
    /// parser, so "- Alpha" never renders as "1. - Alpha".
    func testStripsAgentBulletsAndEnumerators() {
        let s = render("- Alpha\n2) Beta\n* Gamma", multi: false).string
        XCTAssertTrue(s.contains("1. Alpha"), s)
        XCTAssertTrue(s.contains("2. Beta"), s)
        XCTAssertTrue(s.contains("3. Gamma"), s)
        XCTAssertFalse(s.contains("- Alpha"), "bullet leaked through: \(s)")
    }

    /// OWNER 2026-09-06: "there should be line spacing after the choices and
    /// it's not really obvious that a choice can be selected."
    /// The affordance is now THREE things, each pinned: an instruction in the
    /// header, a per-row button outline, and a trailing chevron.
    func testEachOptionRowCarriesItsOwnButtonDecoration() {
        let s = render("Alpha\nBeta\nGamma", multi: false)
        var chips: [ObjectIdentifier] = []
        s.enumerateAttribute(TranscriptDoc.blockAttr,
                             in: NSRange(location: 0, length: s.length)) { v, _, _ in
            if let d = v as? BlockDecoration, d.kind == .option {
                chips.append(ObjectIdentifier(d))
            }
        }
        XCTAssertEqual(Set(chips).count, 3,
                       "each option needs its OWN decoration instance or the rows fuse into one chip")
    }

    func testHeaderNamesTheAffordance() {
        XCTAssertTrue(render("Alpha\nBeta", multi: false).string.contains("tap one"),
                      "single-select header must say what to do")
        XCTAssertTrue(render("Alpha\nBeta", multi: true).string.contains("tap to check"),
                      "multi-select header must say what to do")
    }

    func testBlockEndsWithBreathingRoom() {
        for multi in [false, true] {
            let s = render("Alpha\nBeta", multi: multi).string
            XCTAssertTrue(s.hasSuffix("\n\n"),
                          "no trailing blank line after the choices (multi=\(multi)): \(s.debugDescription)")
        }
    }

    /// The chip is a STROKE drawn in drawBackground, never a text background --
    /// testNoBackgroundFillAnywhere already guards the fill, this guards that we
    /// did not quietly reintroduce one while adding the button look.
    func testChipsAreDecorationsNotTextBackgrounds() {
        let s = render("A very long option that would smear across the whole pane if filled", multi: false)
        s.enumerateAttribute(.backgroundColor, in: NSRange(location: 0, length: s.length)) { v, r, _ in
            XCTAssertNil(v, "background fill at \(r) -- the line-fragment flood bug")
        }
    }

    /// OWNER 2026-09-07: "why isn't there a line space after the code block or
    /// table" -- prose ran flush against the card's bottom edge. All THREE
    /// block kinds must close with a blank line; the options block had this
    /// fix and the other two did not, so they are asserted together.
    func testEveryBlockKindEndsWithABlankLine() {
        let style = TranscriptDoc.Style(bodySize: 13, designName: "default")
        let cases: [(String, String)] = [
            ("code fence", "```bash\nnpm test\n```\n"),
            ("table", "| a | b |\n| --- | --- |\n| 1 | 2 |\n"),
            ("options", "```options\nAlpha\nBeta\n```\n"),
        ]
        for (name, md) in cases {
            let out = NSMutableAttributedString()
            TranscriptDoc.appendMarkdown(md, into: out, style: style)
            XCTAssertTrue(out.string.hasSuffix("\n\n"),
                          "\(name) does not close with a blank line: \(out.string.debugDescription)")
        }
    }

    /// The spacer must be a real blank LINE, never paragraphSpacing on the
    /// block's last paragraph -- a decorated block draws its card from the line
    /// fragments, so spacing there would grow the card instead of separating it.
    func testSpacerIsABlankLineNotParagraphSpacing() {
        let sp = TranscriptDoc.blockSpacer()
        XCTAssertEqual(sp.string, "\n")
        let ps = sp.attribute(.paragraphStyle, at: 0, effectiveRange: nil) as? NSParagraphStyle
        XCTAssertEqual(ps?.paragraphSpacing ?? 0, 0,
                       "spacer carries paragraphSpacing -- that inflates the card it should separate")
    }
}
