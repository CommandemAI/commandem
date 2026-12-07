import AppKit
import XCTest
@testable import CommandemMenuBar

/// Owner report: in a narrowed Admiral tab a 3-column table (#, What, Proposed action) gave (owner request) about half the
/// width, ran the "What" and "Proposed action" headers together, and cut every row to one column. The chat
/// document is built once and reflows on pane resize, so a table's columns must be decided by TextKit at layout
/// time from the container's current width, never baked into the cached document.
///
/// These are layout assertions on the REAL text stack (BubbleLayoutManager + TranscriptBubbleTextContainer)
/// laid out at two widths, not a golden: headers must not overlap, the short columns stay short, and the long
/// cell wraps instead of ending in an ellipsis.
@MainActor
final class ChatTableReflowTests: XCTestCase {
    private let source = """
    | # | What | Proposed action |
    |---|---|---|
    | 1 | Stale install after a relaunch | Compare the running app's start time with the installed bundle before debugging again, then relaunch to update |
    | 2 | Flaky table layout | Recompute column widths from the live width on every layout pass and wrap the long cells |
    """
    private let longCell = "Compare the running app's start time with the installed bundle before debugging again, then relaunch to update"

    private struct Laid {
        let string: String
        let rects: [String: NSRect]
        let longLines: Int
        let longRect: NSRect
        let width: CGFloat
    }

    private func layout(width: CGFloat) -> Laid {
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        style.colour = .off
        let out = NSMutableAttributedString()
        TranscriptDoc.appendMarkdown(source, into: out, style: style, message: UUID())
        let storage = NSTextStorage(attributedString: out)
        let lm = BubbleLayoutManager()
        let tc = TranscriptBubbleTextContainer(size: NSSize(width: width, height: .greatestFiniteMagnitude))
        tc.lineFragmentPadding = 0
        storage.addLayoutManager(lm)
        lm.addTextContainer(tc)
        lm.ensureLayout(for: tc)
        let ns = storage.string as NSString
        func rect(_ r: NSRange) -> NSRect {
            lm.boundingRect(forGlyphRange: lm.glyphRange(forCharacterRange: r, actualCharacterRange: nil), in: tc)
        }
        var rects: [String: NSRect] = [:]
        for header in ["#", "What", "Proposed action"] {
            let r = ns.range(of: header)
            XCTAssertNotEqual(r.location, NSNotFound, "header \(header) is in the document")
            rects[header] = rect(r)
        }
        let lr = ns.range(of: longCell)
        var lines = 0
        if lr.location != NSNotFound {
            let glyphs = lm.glyphRange(forCharacterRange: lr, actualCharacterRange: nil)
            lm.enumerateLineFragments(forGlyphRange: glyphs) { _, _, _, _, _ in lines += 1 }
        }
        return Laid(string: out.string, rects: rects, longLines: lines,
                    longRect: lr.location == NSNotFound ? .zero : rect(lr), width: width)
    }

    private func assertSound(_ l: Laid, _ label: String, file: StaticString = #filePath, line: UInt = #line) {
        let h = l.rects["#"]!, w = l.rects["What"]!, p = l.rects["Proposed action"]!
        XCTAssertFalse(l.string.contains("\u{2026}"), "\(label): no cell is cut with an ellipsis", file: file, line: line)
        XCTAssertTrue(l.string.contains(longCell), "\(label): the long cell keeps its whole text", file: file, line: line)
        for (name, r) in [("#", h), ("What", w), ("Proposed action", p)] {
            XCTAssertLessThanOrEqual(r.maxX, l.width + 0.5, "\(label): header \(name) stays inside the pane", file: file, line: line)
        }
        XCTAssertLessThanOrEqual(h.maxX, w.minX, "\(label): # and What do not overlap", file: file, line: line)
        XCTAssertLessThan(w.maxX + 4, p.minX, "\(label): What and Proposed action headers are distinct with a gap", file: file, line: line)
        XCTAssertLessThan(abs(h.midY - w.midY), 4, "\(label): the headers share one row", file: file, line: line)
        XCTAssertLessThan(abs(w.midY - p.midY), 4, "\(label): the headers share one row", file: file, line: line)
        XCTAssertLessThan(w.minX, l.width * 0.30, "\(label): the numeric column is sized to its content, not to half the pane", file: file, line: line)
        XCTAssertGreaterThanOrEqual(l.longRect.minX, p.minX - 1, "\(label): the long cell sits in its own column", file: file, line: line)
        XCTAssertLessThanOrEqual(l.longRect.maxX, l.width + 0.5, "\(label): the long cell stays inside the pane", file: file, line: line)
    }

    func testTableReflowsBetweenWideAndNarrowPane() {
        let wide = layout(width: 700), narrow = layout(width: 400)
        assertSound(wide, "700pt")
        assertSound(narrow, "400pt")
        XCTAssertGreaterThan(narrow.longLines, 1, "400pt: the long cell wraps over several lines")
        XCTAssertGreaterThanOrEqual(narrow.longLines, wide.longLines, "a narrower pane never wraps less")
        XCTAssertLessThan(narrow.rects["Proposed action"]!.minX, wide.rects["Proposed action"]!.minX + 1,
                          "the text column starts no further right in the narrow pane")
    }

    // MARK: through the real message path (indents are applied there)

    private let small = "| Step | Notes |\n|---|---|\n| Build | The build passes on this machine and the focused set is green as of this morning. |\n| Test | ok |\n\nAFTER-TABLE"

    private func messageLayout(_ markdown: String, width: CGFloat) -> (text: NSAttributedString, lm: NSLayoutManager, storage: NSTextStorage) {
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        style.apply(look: Snapshot.chatLook(for: .conversation, colour: .vivid))
        style.colour = .vivid; style.dark = true
        let text = TranscriptDoc.buildWithRanges([CommandemChat.ChatMessage(role: "assistant", text: markdown)],
                                                 style: style, newMarker: nil).text
        let storage = NSTextStorage(attributedString: text)
        let lm = NSLayoutManager()
        let tc = NSTextContainer(size: NSSize(width: width, height: CGFloat.greatestFiniteMagnitude))
        tc.lineFragmentPadding = 0
        storage.addLayoutManager(lm); lm.addTextContainer(tc); lm.ensureLayout(for: tc)
        return (text, lm, storage)
    }

    private func edges(_ needle: String, _ laid: (text: NSAttributedString, lm: NSLayoutManager, storage: NSTextStorage)) -> (rect: NSRect, used: NSRect) {
        let r = (laid.text.string as NSString).range(of: needle)
        let g = laid.lm.glyphIndexForCharacter(at: r.location)
        return (laid.lm.lineFragmentRect(forGlyphAt: g, effectiveRange: nil), laid.lm.lineFragmentUsedRect(forGlyphAt: g, effectiveRange: nil))
    }

    /// Red before: the message pass put headIndent 12 and tailIndent -12 on every cell paragraph, so a
    /// 37pt short column had 9pt of text: "Build" ran one letter per line and every row grew by about 40pt.
    func testShortColumnCellKeepsItsTextWidthInAMessage() {
        let laid = messageLayout(small, width: 760)
        let build = edges("Build", laid), test = edges("Test", laid)
        XCTAssertGreaterThan(build.used.width, 25, "the whole word sits on the line, not one letter")
        XCTAssertLessThan(test.rect.minY - build.rect.minY, 30, "a one-line row is about one line tall, not 60pt")
    }

    /// The lane inset moves to the table's margin, not the cell paragraphs, and raising it is idempotent.
    func testLaneInsetIsATableMarginAndIsIdempotent() throws {
        let laid = messageLayout(small, width: 760)
        let r = (laid.text.string as NSString).range(of: "Build")
        let ps = try XCTUnwrap(laid.text.attribute(.paragraphStyle, at: r.location, effectiveRange: nil) as? NSParagraphStyle)
        let table = try XCTUnwrap((ps.textBlocks.first as? NSTextTableBlock)?.table)
        XCTAssertEqual(ps.headIndent, 0, "no indent on the cell paragraph")
        XCTAssertGreaterThanOrEqual(table.width(for: .margin, edge: .minX), TranscriptDoc.bubbleInset)
        XCTAssertTrue(TranscriptDoc.insetTable(ps, lead: 16, trail: 16), "the operator-note summary pass insets a table the same way")
        XCTAssertEqual(table.width(for: .margin, edge: .minX), 16)
        XCTAssertTrue(TranscriptDoc.insetTable(ps, lead: 12, trail: 12))
        XCTAssertEqual(table.width(for: .margin, edge: .minX), 16, "never lowered")
        XCTAssertFalse(TranscriptDoc.insetTable(NSParagraphStyle.default, lead: 16, trail: 16), "prose is left to its indents")
    }
}

/// Text-table cells of a built chat document (the table is real NSTextTable blocks, laid out by TextKit).
enum TableBlocks {
    static func cells(_ text: NSAttributedString) -> [NSTextTableBlock] {
        var out: [NSTextTableBlock] = []
        text.enumerateAttribute(.paragraphStyle, in: NSRange(location: 0, length: text.length)) { v, _, _ in
            if let b = (v as? NSParagraphStyle)?.textBlocks.first as? NSTextTableBlock { out.append(b) }
        }
        return out
    }
    static func headerRule(_ text: NSAttributedString) -> NSColor? {
        cells(text).first { $0.startingRow == 0 && $0.width(for: .border, edge: .maxY) > 0 }?.borderColor(for: .maxY)
    }
    /// Background alpha per row (one entry per row that has a fill).
    static func fillAlphaByRow(_ text: NSAttributedString) -> [Int: CGFloat] {
        var out: [Int: CGFloat] = [:]
        for b in cells(text) { if let c = b.backgroundColor { out[b.startingRow] = c.alphaComponent } }
        return out
    }
}
