import XCTest
import AppKit
@testable import CommandemMenuBar

/// The roadmap's open missions were drawn ON TOP of the "Done" header and its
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

    /// A long wrapping document, like a roadmap mission list.
    private func longDoc() -> NSAttributedString {
        let out = NSMutableAttributedString()
        for i in 0..<12 {
            out.append(NSAttributedString(
                string: "#\(i) A mission title long enough that it wraps across more than one line at the widths this pane actually uses in the app.\n",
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

// Mission 318 closure evidence: the SPLICE's own content. The owner's
// 2026-09-03 screenshot (selected-mission note over the adjacent mission's note,
// narrow companion) predates the 191fb5e3 height fix; this test proves the
// old formula UNDER-REPORTED for exactly the splice's document segments --
// the long-note editorDoc content at companion width -- so the collision
// class the fix closed is the one the mission reported. Static off-screen
// renders were clean (21g, pre-fix) because NSHostingView snapshots do not
// drive the live width-proposal negotiation -- the recorded off-screen
// blind spot, which is why this pins the FORMULA rather than a picture.
extension DocHeightTests {
    func testSpliceSegmentWasUnderMeasuredByTheOldFormula() {
        // The 21g fixture's shape: wrapping titles + paragraph notes.
        let missions = (0..<3).map { i in
            RoadmapMission(
                title: "Open mission \(i): voice commands (transcript to verb, cost-first routing) with a title long enough to wrap",
                status: "now",
                note: "decision \(i): a paragraph of decision history, roots, and incident references long enough to wrap across several lines and stress the document segment's measured height, which is exactly where the note overlap appeared in the field.",
                campaign: nil)
        }
        let doc = RoadmapView.editorDoc(missions: missions, order: [0, 1, 2], selected: nil)
        let storage = NSTextStorage(attributedString: doc)
        let lm = DecoratedLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 0, height: CGFloat.greatestFiniteMagnitude))
        container.lineFragmentPadding = 0
        storage.addLayoutManager(lm)
        lm.addTextContainer(container)

        let inset = NSSize(width: 8, height: 6)
        let companionWidth: CGFloat = 360
        // The OLD formula: full proposed width, no inset accounting.
        container.size = NSSize(width: companionWidth, height: CGFloat.greatestFiniteMagnitude)
        lm.ensureLayout(for: container)
        let oldReported = ceil(lm.usedRect(for: container).height)
        // The SHIPPED formula.
        let fixed = DecoratedDocInlineView.fittedHeight(lm, container,
                                                        width: companionWidth, inset: inset)
        XCTAssertGreaterThan(fixed, oldReported,
            "the splice content is not under-measured by the old formula; the 318 mechanism attribution does not hold")
        // The error must exceed the fixed 12pt inset term -- i.e. the
        // WIDTH-dependent wrapping term (the one that scales with notes) is
        // present for this content, matching the field's many-line overlap.
        XCTAssertGreaterThan(fixed - oldReported, 12,
            "only the constant inset term differs; the wrapping under-measure the field showed is absent")
    }
}
