import XCTest
@testable import CommandemMenuBar

/// `.backgroundColor` is filled PER LINE FRAGMENT, and a run that WRAPS is
/// filled out to the fragment edges -- which span the whole text container,
/// while a bubble is drawn around the text's USED width. On a right-aligned
/// user bubble that put a grey band left of the bubble border (owner screenshot
/// 2026-09-08). This is the third appearance of the one hazard: the `.option`
/// chip shipped as ragged full-width bars twice, and the code-fence copy chip
/// smeared its fill across a line for it too.
final class BackgroundFillClampTests: XCTestCase {

    func testClampsAFillToTheLineGlyphs() {
        // The reported shape: AppKit wants to fill the whole fragment (x 0-500)
        // while the glyphs on that line occupy only x 120-500.
        let fill = NSRect(x: 0, y: 40, width: 500, height: 18)
        let used = NSRect(x: 120, y: 40, width: 380, height: 18)
        let r = BubbleLayoutManager.clampFill(fill, toLineUsed: used)
        XCTAssertEqual(r.minX, 120, accuracy: 0.01, "fill still starts left of the glyphs")
        XCTAssertEqual(r.maxX, 500, accuracy: 0.01)
        XCTAssertEqual(r.height, 18, accuracy: 0.01, "clamping must not change the row height")
    }

    /// The common case -- a code span that does NOT wrap -- must be untouched,
    /// or the fix would silently delete inline-code highlighting instead of
    /// bounding it. That failure would LOOK like success in a screenshot.
    func testLeavesAFillThatAlreadyHugsItsGlyphs() {
        let fill = NSRect(x: 200, y: 0, width: 60, height: 18)
        let used = NSRect(x: 120, y: 0, width: 380, height: 18)
        XCTAssertEqual(BubbleLayoutManager.clampFill(fill, toLineUsed: used), fill)
    }

    /// A fill entirely outside the glyphs is pure fragment padding: drop it
    /// rather than draw a stray band somewhere else.
    func testDropsAFillWithNoOverlap() {
        let fill = NSRect(x: 0, y: 0, width: 100, height: 18)
        let used = NSRect(x: 300, y: 0, width: 200, height: 18)
        XCTAssertTrue(BubbleLayoutManager.clampFill(fill, toLineUsed: used).isEmpty)
    }

    /// Clamping is horizontal only -- the caller passes the fill's own vertical
    /// extent, so a line's reported height never rewrites the row.
    func testClampIsHorizontalOnly() {
        let fill = NSRect(x: 0, y: 10, width: 500, height: 20)
        let used = NSRect(x: 100, y: 10, width: 300, height: 20)
        let r = BubbleLayoutManager.clampFill(fill, toLineUsed: used)
        XCTAssertEqual(r.minY, 10, accuracy: 0.01)
        XCTAssertEqual(r.height, 20, accuracy: 0.01)
    }
}
