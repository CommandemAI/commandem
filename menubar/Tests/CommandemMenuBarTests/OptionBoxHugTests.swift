import XCTest
import AppKit
@testable import CommandemMenuBar

/// A multi-line `options` chip drew its border to the FULL column width, so the
/// outline ran past the short second line (owner 2026-09-10: "the border
/// extends past the line on multi-line options"). Cause: the `.option` draw
/// case sized its box from `rect(for:)`, which unions per-line ENCLOSING rects,
/// and a wrapped first line's enclosing rect reaches the container's right edge.
/// The fix sizes the box from `bubblePath(...).bounds` -- per-line USED rects,
/// the same hug the message bubbles already use. This lays real text out
/// through TextKit and asserts the geometry, because a comment is not a guard
/// and this exact class has shipped as full-width bars before.
final class OptionBoxHugTests: XCTestCase {

    /// Lay out a two-line option in a NARROW container and return the two box
    /// candidates for the option range: the OLD enclosing-union rect and the
    /// NEW tight bubblePath bounds.
    private func boxes(containerWidth: CGFloat) -> (old: NSRect, new: NSRect, container: CGFloat)? {
        let storage = NSTextStorage()
        let lm = BubbleLayoutManager()
        let container = NSTextContainer(size: NSSize(width: containerWidth,
                                                     height: .greatestFiniteMagnitude))
        container.lineFragmentPadding = 0
        storage.addLayoutManager(lm)
        lm.addTextContainer(container)

        // A label long enough to wrap in a ~220pt column, with a SHORT last
        // line -- the shape that exposed the bug.
        let label = "Fix it: pin the app chat to its own live session id and stop the reset x"
        let ps = NSMutableParagraphStyle()
        ps.headIndent = 30; ps.firstLineHeadIndent = 30; ps.tailIndent = -14
        let s = NSMutableAttributedString(string: label + "\n", attributes: [
            .font: NSFont.systemFont(ofSize: 12),
            .paragraphStyle: ps,
        ])
        let range = TranscriptDoc.trimmedTrailingNewlines(
            s.string, NSRange(location: 0, length: s.length))
        s.addAttribute(TranscriptDoc.blockAttr,
                       value: BlockDecoration(kind: .option), range: range)
        storage.setAttributedString(s)
        lm.ensureLayout(for: container)

        let origin = NSPoint.zero
        guard let old = lm.rect(for: range, in: container, origin: origin, dx: -6, dy: -3),
              let path = lm.bubblePath(for: range, in: container, origin: origin, dx: -6, dy: -3)
        else { return nil }
        return (old, path.bounds, containerWidth)
    }

    /// THE CONTRACT: the option box must hug the widest LINE, never the column.
    /// Asserted against the container width, and against the old formula which
    /// this fixture must show reaching the edge (so the guard is known to bite).
    func testMultiLineOptionBoxHugsTheTextNotTheColumn() {
        guard let b = boxes(containerWidth: 220) else { return XCTFail("no layout") }
        // Fixture sanity: the label actually wraps, so there are >1 lines and
        // the OLD box reaches (near) the right edge -- the bug it reproduces.
        XCTAssertGreaterThan(b.old.maxX, b.container - 20,
                             "fixture must reproduce the full-width box (old path)")
        // The FIX: the tight box ends well short of the column's right edge,
        // because the short last line pulls the used-rect union in.
        XCTAssertLessThan(b.new.maxX, b.old.maxX - 8,
                          "option box must hug the text, not span the column")
        // And it must not be wider than the container (never draws past the pane).
        XCTAssertLessThanOrEqual(b.new.maxX, b.container + 0.5)
    }
}
