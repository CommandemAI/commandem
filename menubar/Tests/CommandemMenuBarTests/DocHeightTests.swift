import XCTest
import AppKit
@testable import CommandemMenuBar

/// The roadmap's open phases were drawn ON TOP of the "Done" header and its
/// rows -- reported three times before it was localized. The cause was not
/// decoration geometry (two earlier fixes looked there and missed) but the
/// DOCUMENT HEIGHT CONTRACT: sizeThatFits ignored textContainerInset in both
/// dimensions, each error under-reporting height, so SwiftUI overlapped the
/// next sibling.
final class DocHeightTests: XCTestCase {

    private func makeDoc(_ text: NSAttributedString) -> (NSLayoutManager, NSTextContainer) {
        let storage = NSTextStorage(attributedString: text)
        let lm = DecoratedLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude))
        container.lineFragmentPadding = 0
        storage.addLayoutManager(lm)
        lm.addTextContainer(container)
        return (lm, container)
    }

    /// A long wrapping document, like a roadmap phase list.
    private func longDoc() -> NSAttributedString {
        let out = NSMutableAttributedString()
        for i in 0..<12 {
            out.append(NSAttributedString(
                string: "#\(i) A phase title long enough that it wraps across more than one line at the widths this pane actually uses in the app.\n",
                attributes: [.font: NSFont.systemFont(ofSize: 12)]))
        }
        return out
    }

    /// THE REGRESSION GUARD: the reported height must include the vertical
    /// inset AND be measured at the inset-reduced width. Verified to FAIL on
    /// the old formula (`usedRect(at: fullWidth).height`, no inset added).
    func testFittedHeightAccountsForContainerInset() {
        let inset = NSSize(width: 8, height: 6)
        let width: CGFloat = 420
        let (lm, container) = makeDoc(longDoc())

        let reported = DecoratedDocInlineView.fittedHeight(lm, container, width: width, inset: inset)

        // What the OLD formula produced: full width, no inset added.
        container.size = NSSize(width: width, height: CGFloat.greatestFiniteMagnitude)
        lm.ensureLayout(for: container)
        let old = ceil(lm.usedRect(for: container).height)

        XCTAssertGreaterThan(reported, old,
            "height must exceed the inset-blind measurement, or siblings overlap")
        XCTAssertGreaterThanOrEqual(reported - old, inset.height * 2,
            "at minimum the 12pt vertical inset must be reclaimed (got \(reported - old))")
    }

    /// The width error is the one that SCALES -- it adds a line per paragraph
    /// that wraps differently. Narrower measurement must never be shorter.
    func testNarrowerRenderWidthIsNotUnderMeasured() {
        let inset = NSSize(width: 8, height: 6)
        let width: CGFloat = 300
        let (lm, container) = makeDoc(longDoc())
        let reported = DecoratedDocInlineView.fittedHeight(lm, container, width: width, inset: inset)

        // The height the view ACTUALLY needs when it renders at width-2*inset.
        container.size = NSSize(width: width - inset.width * 2, height: CGFloat.greatestFiniteMagnitude)
        lm.ensureLayout(for: container)
        let actual = ceil(lm.usedRect(for: container).height) + inset.height * 2

        XCTAssertEqual(reported, actual, accuracy: 0.5,
            "reported height must equal what the view needs at its real render width")
    }

    /// Degenerate widths must not produce a negative container.
    func testTinyWidthDoesNotGoNegative() {
        let (lm, container) = makeDoc(longDoc())
        let h = DecoratedDocInlineView.fittedHeight(lm, container, width: 4,
                                                    inset: NSSize(width: 8, height: 6))
        XCTAssertGreaterThan(h, 0)
        XCTAssertGreaterThan(container.size.width, 0, "container width clamped to a positive value")
    }
}
