import AppKit
import XCTest
@testable import CommandemMenuBar

/// Decorations must be drawn whole, not per draw batch.
///
/// FIELD ARTIFACTS (owner screenshots, 2026-08-21): a roadmap phase card whose
/// border stopped partway down while its note kept going, and a stray rounded
/// block beside a chat bubble. Same cause: drawBackground(forGlyphRange:) is
/// called PER BATCH and enumerateAttribute(in:) clips runs to the range you
/// pass, so a decoration spanning a batch boundary was painted as two partial
/// rects. It only appears on decorations tall enough to straddle a batch,
/// which is why long notes and long messages showed it and short ones never
/// did -- and why no fixture caught it.
final class DecorationRangeTests: XCTestCase {

    private func storage(_ text: String, key: NSAttributedString.Key,
                         range: NSRange) -> NSTextStorage {
        let ts = NSTextStorage(string: text)
        ts.addAttribute(key, value: NSNumber(value: 1), range: range)
        return ts
    }

    /// A run asked for through a CLIPPED window must expand to its real extent.
    func testClippedRunExpandsToFullRange() {
        let key = NSAttributedString.Key("testDeco")
        let text = String(repeating: "line of text\n", count: 40)
        let deco = NSRange(location: 10, length: 300)
        let ts = storage(text, key: key, range: deco)

        // Simulate a draw batch that covers only the middle of the decoration.
        let batch = NSRange(location: 100, length: 50)
        var clippedSeen: NSRange?
        ts.enumerateAttribute(key, in: batch) { v, r, _ in
            if v != nil { clippedSeen = r }
        }
        XCTAssertEqual(clippedSeen, batch,
                       "precondition: enumerateAttribute clips to the batch -- this is the trap")

        let full = fullAttributeRange(ts, key, clippedSeen!)
        XCTAssertEqual(full, deco,
                       "the drawn rect must cover the WHOLE decoration; covering only the batch "
                       + "is what produced a half-drawn card and an orphan bubble block")
    }

    /// Expanding must be idempotent when the batch already covers the run --
    /// the common case must not change behaviour.
    func testUnclippedRunIsUnchanged() {
        let key = NSAttributedString.Key("testDeco")
        let deco = NSRange(location: 5, length: 20)
        let ts = storage(String(repeating: "x", count: 100), key: key, range: deco)
        XCTAssertEqual(fullAttributeRange(ts, key, deco), deco)
    }

    /// And a range at or past the end must not trap.
    func testOutOfBoundsDegradesSafely() {
        let key = NSAttributedString.Key("testDeco")
        let ts = storage("short", key: key, range: NSRange(location: 0, length: 5))
        let past = NSRange(location: 99, length: 1)
        XCTAssertEqual(fullAttributeRange(ts, key, past), past,
                       "a range past the end returns unchanged rather than trapping")
    }
}
