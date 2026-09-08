import AppKit
import XCTest
@testable import CommandemMenuBar

/// Table rendering and the copy affordances.
@MainActor
final class TableAndCopyTests: XCTestCase {

    private var style: TranscriptDoc.Style { .init(bodySize: 14, designName: "System") }

    private func table() -> MarkdownText.ParsedTable {
        MarkdownText.ParsedTable(
            headers: ["file", "change"],
            alignments: [.leading, .trailing],
            rows: [["ChatTranscriptViews.swift", "overlay footer"],
                   ["MarkdownText.swift", "merged runs"]])
    }

    /// Columns come from TAB STOPS, not space padding. The old mono grid only
    /// aligned if every glyph was the same width and re-wrapped into nonsense
    /// at narrow widths.
    func testTableUsesTabStopsNotSpacePadding() {
        let doc = TranscriptDoc.tableDoc(table(), style: style)
        let s = doc.string
        XCTAssertTrue(s.contains("file\tchange"),
                      "cells must be tab-separated so tab stops can align them")
        XCTAssertFalse(s.contains("---"),
                       "the header rule is an underline attribute, not a row of dashes")
        // Every row paragraph carries stops for all but the last column.
        var sawStops = false
        doc.enumerateAttribute(.paragraphStyle,
                               in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let ps = v as? NSParagraphStyle, !ps.tabStops.isEmpty { sawStops = true }
        }
        XCTAssertTrue(sawStops, "no tab stops means no columns")
    }

    /// GFM column alignment survives. The mono grid threw it away, and a
    /// right-aligned numeric column is the whole reason the syntax exists.
    func testColumnAlignmentIsHonoured() {
        let doc = TranscriptDoc.tableDoc(table(), style: style)
        var alignments: Set<NSTextAlignment> = []
        doc.enumerateAttribute(.paragraphStyle,
                               in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            guard let ps = v as? NSParagraphStyle else { return }
            for t in ps.tabStops { alignments.insert(t.alignment) }
        }
        XCTAssertTrue(alignments.contains(.right),
                      "a trailing-aligned column must produce a right tab stop")
    }

    /// And the table is copyable as TSV -- the format that pastes into a
    /// spreadsheet or back into markdown intact.
    func testTableOffersACopyControl() {
        TranscriptDoc.resetCopyPayloads()
        let doc = TranscriptDoc.tableDoc(table(), style: style)
        XCTAssertTrue(doc.string.contains("Copy\u{00A0}table") || doc.string.contains("Copy table"))
        var payload: String?
        doc.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            guard let u = v as? URL, u.host == "copyblock",
                  let i = Int(u.pathComponents.filter({ $0 != "/" }).first ?? "") else { return }
            payload = TranscriptDoc.copyPayload(i)
        }
        XCTAssertEqual(payload,
                       "file\tchange\nChatTranscriptViews.swift\toverlay footer\nMarkdownText.swift\tmerged runs",
                       "the copy payload must be the WHOLE table as TSV, headers included")
    }

    /// ⌘C with nothing selected copies the newest message; a real selection
    /// always wins.
    func testEmptySelectionCopyFallsBackToLatestMessage() {
        let tv = HoverTextView(frame: .zero)
        tv.string = "hello world"
        tv.latestMessageText = { "the newest message" }
        NSPasteboard.general.clearContents()

        tv.setSelectedRange(NSRange(location: 0, length: 0))
        tv.copy(nil)
        XCTAssertEqual(NSPasteboard.general.string(forType: .string), "the newest message",
                       "no selection copies the latest message")

        tv.setSelectedRange(NSRange(location: 0, length: 5))
        tv.copy(nil)
        XCTAssertEqual(NSPasteboard.general.string(forType: .string), "hello",
                       "a real selection must always win over the fallback")
    }

    /// No message to fall back to = ordinary behaviour, not an empty clipboard.
    func testEmptyCopyWithNoMessagesDoesNothingSurprising() {
        let tv = HoverTextView(frame: .zero)
        tv.string = "abc"
        tv.latestMessageText = { nil }
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString("previous", forType: .string)
        tv.setSelectedRange(NSRange(location: 0, length: 0))
        tv.copy(nil)
        XCTAssertEqual(NSPasteboard.general.string(forType: .string), "previous",
                       "an empty copy must not clear what was already on the pasteboard")
    }
}
