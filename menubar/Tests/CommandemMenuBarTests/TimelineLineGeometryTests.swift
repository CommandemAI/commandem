import AppKit
import XCTest
@testable import CommandemMenuBar

/// The Thinking timeline's vertical line. Owner screenshot: a one-step group drew a stub above and below
/// its only dot, because the line spanned the whole step list whatever the step count. The rule: no line for
/// one step; otherwise from the centre of the first dot to the centre of the last dot, wrapped text or not.
/// The live tail draws the same document block, so this one geometry serves both.
@MainActor
final class TimelineLineGeometryTests: XCTestCase {
    func testSpanIsNilForOneDotAndFirstToLastCentreOtherwise() {
        XCTAssertNil(BubbleLayoutManager.timelineLineSpan(dotCentres: []))
        XCTAssertNil(BubbleLayoutManager.timelineLineSpan(dotCentres: [40]))
        let s = BubbleLayoutManager.timelineLineSpan(dotCentres: [40, 58, 90])
        XCTAssertEqual(s?.top, 40); XCTAssertEqual(s?.bottom, 90)
    }

    private struct Laid { let storage: NSTextStorage; let layout: BubbleLayoutManager; let tv: NSTextView }

    private func lay(_ messages: [CommandemChat.ChatMessage], width: CGFloat = 520) -> Laid {
        _ = NSApplication.shared
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        style.apply(look: Snapshot.chatLook(for: .conversation, colour: .vivid))
        style.colour = .vivid; style.dark = true
        let built = TranscriptDoc.buildWithRanges(messages, style: style, newMarker: nil)
        let storage = NSTextStorage(attributedString: built.text)
        let layout = BubbleLayoutManager()
        storage.addLayoutManager(layout)
        let container = TranscriptBubbleTextContainer(size: NSSize(width: width, height: .greatestFiniteMagnitude))
        container.lane = style.rowLook.lane
        container.widthTracksTextView = true
        layout.addTextContainer(container)
        let tv = NSTextView(frame: NSRect(x: 0, y: 0, width: width, height: 700), textContainer: container)
        layout.ensureLayout(for: container)
        return Laid(storage: storage, layout: layout, tv: tv)
    }

    private func think(_ t: String) -> CommandemChat.ChatMessage { CommandemChat.ChatMessage(role: "thinking", text: t) }
    private func say(_ t: String) -> CommandemChat.ChatMessage { CommandemChat.ChatMessage(role: "assistant", text: t) }

    /// The list range of the group that contains `marker`, and the lines (fragment rects) of each step.
    private func group(_ l: Laid, containing marker: String) throws -> NSRange {
        let at = (l.storage.string as NSString).range(of: marker).location
        XCTAssertNotEqual(at, NSNotFound, marker)
        return try XCTUnwrap(l.layout.bubbleRange(containing: at))
    }

    /// Independent expectation: the dot glyph's ink centre above its baseline, from the attributed string's
    /// device metrics, against the baseline TextKit laid out for the paragraph's first line.
    private func dotCentre(_ l: Laid, at character: Int) -> CGFloat {
        let font = l.storage.attribute(.font, at: character, effectiveRange: nil) as! NSFont
        let ch = (l.storage.string as NSString).substring(with: NSRange(location: character, length: 1))
        let ink = NSAttributedString(string: ch, attributes: [.font: font])
            .boundingRect(with: .zero, options: [.usesDeviceMetrics])
        let g = l.layout.glyphIndexForCharacter(at: character)
        let baseline = l.layout.lineFragmentRect(forGlyphAt: g, effectiveRange: nil).minY + l.layout.location(forGlyphAt: g).y
        // usesDeviceMetrics: origin.y is the ink's bottom relative to the baseline (negative below it), y up.
        return baseline - (ink.origin.y + ink.height / 2)
    }

    /// Independent x of a dot's ink centre: the laid-out glyph origin plus the ink's centre from device metrics.
    private func dotCentreX(_ l: Laid, at character: Int) -> CGFloat {
        let font = l.storage.attribute(.font, at: character, effectiveRange: nil) as! NSFont
        let ch = (l.storage.string as NSString).substring(with: NSRange(location: character, length: 1))
        let ink = NSAttributedString(string: ch, attributes: [.font: font])
            .boundingRect(with: .zero, options: [.usesDeviceMetrics])
        let g = l.layout.glyphIndexForCharacter(at: character)
        return l.layout.lineFragmentRect(forGlyphAt: g, effectiveRange: nil).minX
            + l.layout.location(forGlyphAt: g).x + ink.origin.x + ink.width / 2
    }

    /// Every dot's character index in a group (each step paragraph starts with its dot).
    private func dots(_ l: Laid, in r: NSRange) -> [Int] {
        let s = l.storage.string as NSString
        var out: [Int] = [], at = r.location
        while at < NSMaxRange(r) {
            let p = s.paragraphRange(for: NSRange(location: at, length: 0))
            if let u = s.substring(with: NSRange(location: p.location, length: 1)).unicodeScalars.first,
               TranscriptDoc.timelineDotScalars.contains(u) { out.append(p.location) }
            at = max(NSMaxRange(p), at + 1)
        }
        return out
    }

    func testLinePassesThroughTheCentreOfEveryDotAtBothScales() throws {
        let long = "WRAP-LAST " + String(repeating: "a long thought that keeps going and going ", count: 8)
        let l = lay([say("a"), think("STEP-A first"), think("STEP-B second"), think("STEP-C third"),
                     say("b"), think("STEP-D"), think(long), say("c")], width: 360)
        for marker in ["STEP-A", "STEP-D"] {
            let r = try group(l, containing: marker)
            let ds = dots(l, in: r)
            XCTAssertGreaterThanOrEqual(ds.count, 2)
            for scale: CGFloat in [1, 2] {
                let line = try XCTUnwrap(l.layout.timelineLineRect(for: r, origin: .zero, scale: scale))
                for d in ds {
                    XCTAssertEqual(dotCentreX(l, at: d), line.midX, accuracy: 0.5,
                                   "dot at \(d) (\(marker), scale \(scale)) is off the line")
                }
            }
        }
    }

    func testLineCoversWholeDevicePixelsAtBothScales() {
        for scale: CGFloat in [1, 2] {
            for c in [12.5, 12.3, 12.9, 13.0, 9.2, 15.76] as [CGFloat] {
                let x = BubbleLayoutManager.snappedLineX(centre: c, scale: scale)
                XCTAssertEqual(x * scale, (x * scale).rounded(), accuracy: 0.0001, "left edge on a device pixel, c=\(c) scale=\(scale)")
                XCTAssertEqual((x + 1) * scale, ((x + 1) * scale).rounded(), accuracy: 0.0001, "right edge too")
                XCTAssertEqual(x + 0.5, c, accuracy: 0.5, "stays on the dot's centre to within a device pixel")
            }
        }
    }

    func testOneStepGroupDrawsNoLine() throws {
        let l = lay([say("a"), think("ONLY-STEP reading the journal"), say("b")])
        let r = try group(l, containing: "ONLY-STEP")
        XCTAssertNil(l.layout.timelineLineRect(for: r, origin: .zero, scale: 1), "one dot, no line")
    }

    func testThreeStepGroupRunsFromFirstDotCentreToLastDotCentre() throws {
        let l = lay([say("a"), think("STEP-A first"), think("STEP-B second"), think("STEP-C third"), say("b")])
        let r = try group(l, containing: "STEP-A")
        let line = try XCTUnwrap(l.layout.timelineLineRect(for: r, origin: .zero, scale: 1))
        let s = l.storage.string as NSString
        // Each step's dot is the character just before its text (dot, tab, text).
        let first = dotCentre(l, at: s.range(of: "STEP-A").location - 2)
        let last = dotCentre(l, at: s.range(of: "STEP-C").location - 2)
        XCTAssertEqual(line.minY, first, accuracy: 0.75, "starts at the first dot's centre, not above it")
        XCTAssertEqual(line.maxY, last, accuracy: 0.75, "ends at the last dot's centre, not below it")
        XCTAssertEqual(line.width, 1)
    }

    func testWrappedLastStepStillEndsAtItsDotNotItsBottom() throws {
        let long = "WRAP-LAST " + String(repeating: "a long thought that keeps going and going ", count: 8)
        let l = lay([say("a"), think("STEP-A first"), think(long), say("b")], width: 360)
        let r = try group(l, containing: "STEP-A")
        let line = try XCTUnwrap(l.layout.timelineLineRect(for: r, origin: .zero, scale: 1))
        let s = l.storage.string as NSString
        let at = s.range(of: "WRAP-LAST").location
        let g = l.layout.glyphIndexForCharacter(at: at)
        var lines = 0
        l.layout.enumerateLineFragments(forGlyphRange: l.layout.glyphRange(forCharacterRange:
            NSRange(location: at, length: s.length - at), actualCharacterRange: nil)) { _, _, _, _, _ in lines += 1 }
        XCTAssertGreaterThan(lines, 2, "the fixture must wrap")
        XCTAssertEqual(line.maxY, dotCentre(l, at: at - 2), accuracy: 0.75)
        XCTAssertLessThan(line.maxY, l.layout.lineFragmentRect(forGlyphAt: g, effectiveRange: nil).maxY,
                          "inside the wrapped step's first line")
    }
}
