import XCTest
@testable import CommandemMenuBar

/// A plain click ANYWHERE on an option chip must load that option, exactly as a
/// click on its number/chevron does, while a click-and-drag still selects the
/// label text (owner: "why do i need to click the numbers instead of anywhere
/// within the options as if they're buttons on a website or app?").
///
/// The click-vs-drag gesture itself lives in HoverTextView.mouseDown (a live
/// mouse event, not unit-testable in isolation); its pure core --
/// "given the character at a clicked index, fire which option URL, or none" --
/// is TranscriptDoc.optionURLForPlainClick, pinned here.
final class OptionChipClickTests: XCTestCase {

    private func render(_ body: String, multi: Bool) -> NSAttributedString {
        TranscriptDoc.optionChips(body,
                                  style: TranscriptDoc.Style(bodySize: 13, designName: "default"),
                                  multi: multi)
    }

    /// The index of the FIRST character of `needle` in the document string.
    private func index(of needle: String, in s: NSAttributedString) -> Int {
        let r = (s.string as NSString).range(of: needle)
        XCTAssertNotEqual(r.location, NSNotFound, "fixture missing '\(needle)': \(s.string)")
        return r.location
    }

    // MARK: - Fires on a plain click in the LABEL

    func testPlainClickInLabelResolvesThatRowsOption() {
        let doc = render("Alpha\nBeta\nGamma", multi: false)
        // A character INSIDE the "Beta" label -- deliberately not the marker.
        let betaIdx = index(of: "Beta", in: doc)
        // Sanity: the label itself carries no link (that is why the click had
        // to be wired at all).
        XCTAssertNil(doc.attribute(.link, at: betaIdx, effectiveRange: nil),
                     "label should be plain text, not a link")
        guard let url = TranscriptDoc.optionURLForPlainClick(in: doc, at: betaIdx) else {
            return XCTFail("a plain click in the label must resolve the option URL")
        }
        XCTAssertEqual(url.scheme, "commandem-chat")
        XCTAssertEqual(url.host, "option")
        // And it must resolve to THIS row's payload, not a neighbour's.
        let payloadIdx = Int(url.pathComponents.filter { $0 != "/" }.first ?? "")
        XCTAssertEqual(payloadIdx.flatMap(TranscriptDoc.copyPayload), "Beta",
                       "clicking the Beta row loaded the wrong option")
    }

    func testPlainClickAcrossEveryRowLoadsTheMatchingOption() {
        let doc = render("Alpha\nBeta\nGamma", multi: false)
        for label in ["Alpha", "Beta", "Gamma"] {
            let idx = index(of: label, in: doc)
            let url = TranscriptDoc.optionURLForPlainClick(in: doc, at: idx)
            let payload = url?.pathComponents.filter { $0 != "/" }.first
                .flatMap { Int($0) }.flatMap(TranscriptDoc.copyPayload)
            XCTAssertEqual(payload, label, "row '\(label)' did not resolve to its own payload")
        }
    }

    // MARK: - Does NOT double-fire on the marker/chevron link

    func testClickOnMarkerLinkReturnsNil() {
        let doc = render("Alpha\nBeta", multi: false)
        // "1. " -- the marker run, which carries the link. The link machinery
        // already fires it, so the plain-click resolver must decline.
        let markerIdx = index(of: "1. ", in: doc)
        XCTAssertNotNil(doc.attribute(.link, at: markerIdx, effectiveRange: nil),
                        "the marker must be a link (that is the primary tap target)")
        XCTAssertNil(TranscriptDoc.optionURLForPlainClick(in: doc, at: markerIdx),
                     "firing on the marker too would double-fire the option")
    }

    // MARK: - Does NOT fire outside an option block

    func testClickInHeaderReturnsNil() {
        let doc = render("Alpha\nBeta", multi: false)
        // The "Pick one" instruction header is not an option row.
        let headerIdx = index(of: "Pick one", in: doc)
        XCTAssertNil(TranscriptDoc.optionURLForPlainClick(in: doc, at: headerIdx),
                     "the header is not an option and must not fire")
    }

    func testOutOfRangeIndexReturnsNil() {
        let doc = render("Alpha", multi: false)
        XCTAssertNil(TranscriptDoc.optionURLForPlainClick(in: doc, at: -1))
        XCTAssertNil(TranscriptDoc.optionURLForPlainClick(in: doc, at: doc.length))
        XCTAssertNil(TranscriptDoc.optionURLForPlainClick(in: doc, at: doc.length + 5))
    }

    // MARK: - Multi-select rows resolve the TOGGLE url

    func testPlainClickInMultiLabelResolvesTheToggle() {
        let doc = render("Alpha\nBeta", multi: true)
        let idx = index(of: "Alpha", in: doc)
        XCTAssertNil(doc.attribute(.link, at: idx, effectiveRange: nil),
                     "multi label should also be plain selectable text")
        guard let url = TranscriptDoc.optionURLForPlainClick(in: doc, at: idx) else {
            return XCTFail("a plain click in a multi-select label must resolve the toggle URL")
        }
        XCTAssertEqual(url.scheme, "commandem-chat")
        XCTAssertEqual(url.host, "optiontoggle",
                       "a multi-select row must toggle its checkbox, not load-and-clear")
    }
}
