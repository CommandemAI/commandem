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
}
