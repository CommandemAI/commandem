import XCTest
import AppKit
@testable import CommandemMenuBar

/// OWNER REPORT 2026-10-15 ("when i select text it doesn't 'normally' select
/// text the way that would be expected", with a screenshot of the settled
/// chat transcript): a multi-paragraph drag-selection painted as ONE
/// fixed-width rectangle -- a short first paragraph's highlight matched its
/// own line, but a longer wrapped paragraph below it highlighted only that
/// SAME narrow width, with several trailing words on each wrapped line
/// sitting visibly outside the blue band. Standard Cocoa text selection
/// flows per visual line, each fill at least as wide as that line's own
/// glyphs; it never collapses a multi-line selection to one shared width.
///
/// MECHANISM (convicted by tracing a real draw pass, COMMANDEM_TRACE_SELECTION
/// during triage -- see the fix commit for the trace transcript): both
/// settled-transcript renderers (TranscriptDocView, the DEFAULT renderer for
/// everything but the live tail, and AppKitTranscriptView, the opt-in
/// document chat) share ONE `BubbleLayoutManager` (ChatTranscriptDoc.swift).
/// `fillBackgroundRectArray` is an NSLayoutManager override, so AppKit routes
/// EVERY background fill through it -- not just the `.backgroundColor`
/// attribute runs (inline code, option chips) its doc comment names, but
/// also the text view's own SELECTION highlight, since `super.drawBackground`
/// calls `self.fillBackgroundRectArray` (dynamic dispatch) for the selected
/// range too.
///
/// Its `rectArray` argument is NOT one rect per visual line: for a
/// multi-line selection, AppKit merges every CONSECUTIVE fully-selected line
/// into one tall "ribbon" rect (continuous highlighting instead of stacked
/// stripes) -- only a genuinely partial line (the selection's own first/last
/// line, when it doesn't reach the margin) gets its own rect. The override's
/// per-fill matching, `used.first(where: { $0.intersects(fill) })`, assumed
/// a 1:1 fill-to-line correspondence (true for the inline-code case this
/// clamp was built for, where a short run never spans more than one line)
/// and clamped the WHOLE ribbon -- however many lines tall -- to the width
/// of the FIRST line `used` happened to list that it touched. A short first
/// paragraph followed by a longer wrapped one reproduces exactly the
/// reported shape: the ribbon covering both clamps to the short paragraph's
/// width, so every wrapped line below it highlights too narrow, with text
/// spilling past the blue band's right edge, until the selection's own true
/// (unmerged) last line.
///
/// Reproduced here end to end: real NSTextView, real BubbleLayoutManager, a
/// selection spanning a short paragraph then a wrapping one, rendered to an
/// offscreen bitmap and read back pixel by pixel so the assertion is about
/// what actually gets PAINTED, not a reimplementation of the logic under
/// test.
@MainActor
final class TranscriptSelectionHighlightProbeTests: XCTestCase {

    private let containerWidth: CGFloat = 300

    private struct Fixture {
        let tv: NSTextView
        let storage: NSTextStorage
        let shortLineRect: NSRect   // ground truth: paragraph 1's own glyph extent
        let wrappedLineRect: NSRect // ground truth: a middle wrapped line of paragraph 2
    }

    /// A real (invisible-glyph) NSTextView over the production
    /// `BubbleLayoutManager`, laid out exactly the way a chat message's
    /// merged prose paragraphs are joined ("\n\n", MarkdownText.mergeSegments)
    /// -- a short one-line paragraph, then a paragraph long enough to wrap
    /// several times in a narrow column. Foreground color is CLEAR so a pixel
    /// scan can never confuse glyph ink with the selection fill.
    private func makeFixture() -> Fixture? {
        let storage = NSTextStorage()
        let lm = BubbleLayoutManager()
        let container = NSTextContainer(size: NSSize(width: containerWidth, height: CGFloat.greatestFiniteMagnitude))
        container.lineFragmentPadding = 0
        container.widthTracksTextView = true
        storage.addLayoutManager(lm)
        lm.addTextContainer(container)

        let tv = NSTextView(frame: NSRect(x: 0, y: 0, width: containerWidth, height: 400),
                            textContainer: container)
        tv.isEditable = false
        tv.isSelectable = true
        tv.drawsBackground = true
        tv.backgroundColor = .white
        tv.textContainerInset = .zero
        // Opaque, unambiguous fill: the exact color doesn't matter to the
        // mechanism under test, only that it is trivially distinguishable
        // from the white page background in a pixel scan.
        tv.selectedTextAttributes = [.backgroundColor: NSColor.blue]

        let short = "Short line here."
        let longA = "This paragraph is deliberately long enough that it wraps across "
            + "several lines in a narrow column so the fixture exercises real "
            + "multi line selection geometry for the probe test fixture."
        let full = short + "\n\n" + longA
        storage.setAttributedString(NSAttributedString(string: full, attributes: [
            .font: NSFont.systemFont(ofSize: 13),
            .foregroundColor: NSColor.clear,
        ]))
        lm.ensureLayout(for: container)

        let text = storage.string as NSString
        let shortRange = text.range(of: short)
        guard shortRange.location != NSNotFound else { return nil }
        let shortGlyph = lm.glyphIndexForCharacter(at: shortRange.location)
        var eff = NSRange()
        let shortRect = lm.lineFragmentUsedRect(forGlyphAt: shortGlyph, effectiveRange: &eff)

        // A point partway into paragraph 2, past its first wrap, to land on
        // one of its MIDDLE (fully-wrapped) lines.
        let longAStart = text.range(of: longA).location
        guard longAStart != NSNotFound else { return nil }
        let midCharIndex = longAStart + 70
        let midGlyph = lm.glyphIndexForCharacter(at: midCharIndex)
        var eff2 = NSRange()
        let wrappedRect = lm.lineFragmentUsedRect(forGlyphAt: midGlyph, effectiveRange: &eff2)

        return Fixture(tv: tv, storage: storage, shortLineRect: shortRect, wrappedLineRect: wrappedRect)
    }

    /// Render the text view's current state (including its selection) into
    /// an offscreen bitmap.
    private func bitmap(_ tv: NSTextView) -> NSBitmapImageRep? {
        // Geometry below is in points, so request one pixel per point instead
        // of inheriting a Retina display's scale from the cache allocator.
        guard let rep = NSBitmapImageRep(bitmapDataPlanes: nil,
            pixelsWide: Int(tv.bounds.width), pixelsHigh: Int(tv.bounds.height),
            bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
            colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0) else { return nil }
        rep.size = tv.bounds.size
        tv.cacheDisplay(in: tv.bounds, to: rep)
        return rep
    }

    /// The highlighted pixel run on bitmap row `y`: [minX, maxX] of pixels
    /// that differ from pure white. Glyph ink is fully transparent, so the
    /// ONLY other paint source on this canvas is the selection fill.
    private func highlightExtent(_ rep: NSBitmapImageRep, y: Int) -> (minX: Int, maxX: Int)? {
        guard y >= 0, y < rep.pixelsHigh else { return nil }
        var minX: Int?
        var maxX: Int?
        for x in 0..<rep.pixelsWide {
            guard let c = rep.colorAt(x: x, y: y) else { continue }
            if c.redComponent < 0.98 || c.greenComponent < 0.98 || c.blueComponent < 0.98 {
                if minX == nil { minX = x }
                maxX = x
            }
        }
        guard let mn = minX, let mx = maxX else { return nil }
        return (mn, mx)
    }

    /// NSTextView is a FLIPPED view (top-left origin, y increases downward),
    /// which already matches NSBitmapImageRep row addressing -- no flip math
    /// needed converting a layout-space rect's midY into a bitmap row.
    private func bitmapRow(for rect: NSRect) -> Int { Int(rect.midY) }

    func testMultiParagraphSelectionHighlightTracksEachLineNotJustTheFirst() throws {
        guard let fx = makeFixture() else { return XCTFail("fixture text not found") }
        // Fixture sanity: the two probed lines really do differ in width, so
        // a passing assertion below is not vacuous.
        XCTAssertGreaterThan(fx.wrappedLineRect.width, fx.shortLineRect.width + 20,
                             "fixture sanity: the wrapped line must be wider than the short line")

        fx.tv.selectedRange = NSRange(location: 0, length: fx.storage.length)
        guard let rep = bitmap(fx.tv) else { return XCTFail("could not render offscreen") }
        XCTAssertEqual(rep.pixelsWide, Int(fx.tv.bounds.width), "The point-indexed pixel probe requires a 1x bitmap")
        XCTAssertEqual(rep.pixelsHigh, Int(fx.tv.bounds.height), "The point-indexed pixel probe requires a 1x bitmap")

        guard let shortHi = highlightExtent(rep, y: bitmapRow(for: fx.shortLineRect)) else {
            return XCTFail("expected a highlighted run on the short paragraph's own row")
        }
        guard let wrappedHi = highlightExtent(rep, y: bitmapRow(for: fx.wrappedLineRect)) else {
            return XCTFail("expected a highlighted run on the wrapped paragraph's own row")
        }
        print("selection-probe: shortLineRect=\(fx.shortLineRect) wrappedLineRect=\(fx.wrappedLineRect) "
            + "shortHi=\(shortHi) wrappedHi=\(wrappedHi)")

        // THE CONTRACT: a fully-selected wrapped line's highlight must reach
        // at least as far as that line's OWN glyphs extend -- the minimum any
        // correct flowed-selection implementation owes (whether it hugs the
        // text exactly or extends further to the margin, it can never fall
        // SHORT of the line's own content). A mechanism that clamps every
        // line to the FIRST line's width violates this for every paragraph
        // after the first.
        let tolerance: CGFloat = 3
        XCTAssertGreaterThanOrEqual(CGFloat(wrappedHi.maxX), fx.wrappedLineRect.maxX - tolerance,
            "RED on main: the wrapped paragraph's highlight must reach its own line's text extent, "
            + "not fall back to the short paragraph's narrower width")
    }
}
