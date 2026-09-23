import XCTest
import AppKit
@testable import CommandemMenuBar

/// Roadmap phase cards visibly OVERLAPPED (owner, 2026-09-06: "there's still
/// overlapping in the roadmap"). Mechanism: the card rect was unioned from LINE
/// FRAGMENT rects, and a fragment includes the paragraph's spacing -- so each
/// card already reached into the gap separating it from the next, and the draw
/// pass outset it a further 1pt. This lays real text out through TextKit and
/// asserts the geometry directly, because the class has recurred and prose in a
/// comment is not a guard.
final class CardOverlapTests: XCTestCase {

    /// Builds two cards separated by the 7pt blank line the roadmap uses, lays
    /// them out, and returns each card's drawn rect.
    private func cardRects(paragraphSpacing: CGFloat) -> [NSRect] {
        let storage = NSTextStorage()
        let layout = DecoratedLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 400, height: CGFloat.greatestFiniteMagnitude))
        container.lineFragmentPadding = 0
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)

        let doc = NSMutableAttributedString()
        for i in 0..<2 {
            let start = doc.length
            let ps = NSMutableParagraphStyle()
            ps.paragraphSpacing = paragraphSpacing
            ps.paragraphSpacingBefore = paragraphSpacing
            doc.append(NSAttributedString(string: "Phase \(i) title\nA task line\n", attributes: [
                .font: NSFont.systemFont(ofSize: 12),
                .paragraphStyle: ps,
            ]))
            DocDecor.applyCard(doc,
                               CardDecoration(fill: .white, stroke: .gray, edge: .blue),
                               range: NSRange(location: start, length: doc.length - start))
            // the separator the roadmap appends OUTSIDE the card range
            doc.append(NSAttributedString(string: "\n", attributes: [.font: NSFont.systemFont(ofSize: 7)]))
        }
        storage.setAttributedString(doc)
        layout.ensureLayout(for: container)

        var rects: [NSRect] = []
        storage.enumerateAttribute(DocDecor.cardAttr,
                                   in: NSRange(location: 0, length: storage.length)) { v, range, _ in
            guard v is CardDecoration else { return }
            let glyphs = layout.glyphRange(forCharacterRange: range, actualCharacterRange: nil)
            var frags = NSRect.zero, used = NSRect.zero
            layout.enumerateLineFragments(forGlyphRange: glyphs) { frag, usedRect, _, _, _ in
                frags = frags.isEmpty ? frag : frags.union(frag)
                used = used.isEmpty ? usedRect : used.union(usedRect)
            }
            // Calls the PRODUCTION formulas, not copies.
            guard let box = DocDecor.cardBox(frags: frags, used: used) else { return }
            rects.append(DocDecor.cardDrawBox(box))
        }
        return rects
    }

    /// THE REAL CONTRACT, and the one that IS falsifiable: a card's box must
    /// take its height from the USED rects, never the fragments -- a fragment
    /// includes the paragraph's spacing, and that spacing exists to SEPARATE
    /// cards, so painting it is painting into the gap.
    ///
    /// Measured on this fixture: fragments span y=0..35 while used spans
    /// y=0..33, i.e. the 5pt/2pt paragraphSpacing lands inside the fragment.
    /// This asserts cardBox tracks the smaller one. Verified to FAIL when the
    /// old `height: frags.height` formula is restored.
    func testCardBoxExcludesParagraphSpacing() {
        let (frags, used) = unions(paragraphSpacing: 6)
        XCTAssertGreaterThan(frags.height, used.height + 1,
                             "fixture must actually carry paragraph spacing")
        guard let box = DocDecor.cardBox(frags: frags, used: used) else {
            return XCTFail("no card box")
        }
        XCTAssertEqual(box.height, used.height, accuracy: 0.01,
                       "card height must come from used rects, not fragments")
        XCTAssertLessThan(box.height, frags.height,
                          "card is painting its own paragraph spacing -- the gap it needs")
        // width still fragment-derived, so the column stays uniform
        XCTAssertEqual(box.width, frags.width, accuracy: 0.01)
    }

    /// Adjacent cards must not intersect. Weaker than the above (the 7pt
    /// separator absorbs the spacing in this fixture, so it passes either way)
    /// -- kept as a direct statement of the user-visible symptom, not as the
    /// primary guard.
    func testAdjacentCardsDoNotOverlap() {
        for spacing in [CGFloat(0), 2, 5, 10] {
            let r = cardRects(paragraphSpacing: spacing)
            XCTAssertEqual(r.count, 2, "expected two cards (spacing=\(spacing))")
            guard r.count == 2 else { continue }
            XCTAssertFalse(r[0].intersects(r[1]),
                           "cards overlap at paragraphSpacing=\(spacing): \(r[0]) vs \(r[1])")
        }
    }

    func testCardsShareAUniformWidth() {
        let r = cardRects(paragraphSpacing: 5)
        guard r.count == 2 else { return XCTFail("expected two cards") }
        XCTAssertEqual(r[0].width, r[1].width, accuracy: 0.5, "ragged card widths")
    }

    /// The top stroke must live inside TextKit's glyph damage rectangle. A
    /// centred 1pt stroke whose path starts 0.5pt below `box.minY` reaches the
    /// boundary exactly; the former -1pt outset crossed it and was clipped.
    func testTopBorderStaysInsideDrawableRange() {
        let box = NSRect(x: 0, y: 10, width: 400, height: 42)
        let drawn = DocDecor.cardDrawBox(box)
        XCTAssertEqual(drawn.minY - 0.5, box.minY, accuracy: 0.001)
        XCTAssertGreaterThan(drawn.width, 0)
    }

    /// The first card's raw unions, for the contract assertion above.
    private func unions(paragraphSpacing: CGFloat) -> (NSRect, NSRect) {
        let storage = NSTextStorage()
        let layout = DecoratedLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 400, height: CGFloat.greatestFiniteMagnitude))
        container.lineFragmentPadding = 0
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)
        let doc = NSMutableAttributedString()
        let ps = NSMutableParagraphStyle(); ps.paragraphSpacing = paragraphSpacing
        doc.append(NSAttributedString(string: "Phase title\nA task line\n", attributes: [
            .font: NSFont.systemFont(ofSize: 12), .paragraphStyle: ps,
        ]))
        DocDecor.applyCard(doc, CardDecoration(fill: .white, stroke: .gray, edge: .blue),
                           range: NSRange(location: 0, length: doc.length))
        storage.setAttributedString(doc)
        layout.ensureLayout(for: container)
        let glyphs = layout.glyphRange(forCharacterRange: NSRange(location: 0, length: storage.length),
                                       actualCharacterRange: nil)
        var frags = NSRect.zero, used = NSRect.zero
        layout.enumerateLineFragments(forGlyphRange: glyphs) { f, u, _, _, _ in
            frags = frags.isEmpty ? f : frags.union(f)
            used = used.isEmpty ? u : used.union(u)
        }
        return (frags, used)
    }
}
