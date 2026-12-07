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

    /// The settled message-view document is a HoverTextView now, with no
    /// latest-message fallback wired: an empty-selection Cmd-C is a no-op.
    /// The control (a plain TranscriptTextView, the pre-change class) clears
    /// the pasteboard on the same input, so this check can fail.
    func testSettledMessageViewEmptyCopyLeavesThePasteboardAlone() {
        func run(_ tv: NSTextView) -> String? {
            tv.string = "abc"
            NSPasteboard.general.clearContents()
            NSPasteboard.general.setString("previous", forType: .string)
            tv.setSelectedRange(NSRange(location: 0, length: 0))
            tv.copy(nil)
            return NSPasteboard.general.string(forType: .string)
        }
        XCTAssertEqual(run(TranscriptDocView.HistoryMountTextView(frame: .zero)), "previous")
        XCTAssertNotEqual(run(TranscriptTextView(frame: .zero)), "previous",
                          "control: the old class clears the pasteboard on an empty copy")
    }
}

// Phase 385: the wide-table browse chip -- the fold class ported to width.
@MainActor
final class WideTableChipTests: XCTestCase {
    private var style: TranscriptDoc.Style { .init(bodySize: 14, designName: "System") }

    private func wideTable() -> MarkdownText.ParsedTable {
        // 8 columns of real words: natural width far past tableWideBudget.
        MarkdownText.ParsedTable(
            headers: ["capability", "commandem", "claude code", "cursor", "devin", "conductor", "vibe kanban", "notes"],
            alignments: Array(repeating: .leading, count: 8),
            rows: [["fleet view", "yes", "no", "no", "no", "partial", "partial",
                    "a single-repo agent cannot tell you which of 44 repos is broken"]])
    }

    func testWideTableGetsTheChipWithLinkRuns() {
        let mid = UUID()
        let doc = TranscriptDoc.tableDoc(wideTable(), style: style, message: mid, ordinal: 2)
        let s = doc.string
        XCTAssertTrue(s.contains("Open full table"), s)
        // One copy control (2026-11-13): the table chip, on the Open full table line.
        XCTAssertTrue(s.contains("Copy\u{00A0}table") && !s.contains("Copy markdown"), s)
        // The links carry the ordinal + message id the dispatch re-parses.
        var found: [String] = []
        doc.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let u = v as? URL { found.append(u.absoluteString) }
        }
        XCTAssertTrue(found.contains("commandem-msg://table-2/\(mid.uuidString)"), "\(found)")
        XCTAssertTrue(found.contains { $0.hasPrefix("commandem-chat://copyblock/") }, "\(found)")
        // Narrow columns keep their headers whole; only the wide notes column gives way.
        for header in ["capability", "commandem", "claude code", "vibe kanban"] { XCTAssertTrue(s.contains(header), header) }
    }

    func testNarrowTableGetsNoChip() {
        let small = MarkdownText.ParsedTable(
            headers: ["a", "b"], alignments: [.leading, .leading], rows: [["1", "2"]])
        let doc = TranscriptDoc.tableDoc(small, style: style, message: UUID(), ordinal: 0)
        XCTAssertFalse(doc.string.contains("Open full table"), doc.string)
    }

    func testNoMessageIDNoChipEvenWhenWide() {
        // Fixture/legacy call sites without a message id stay chip-free.
        let doc = TranscriptDoc.tableDoc(wideTable(), style: style)
        XCTAssertFalse(doc.string.contains("Open full table"))
    }

    func testTableMarkdownRoundTrips() {
        let src = """
        | name | count | note |
        | --- | ---: | :---: |
        | alpha | 3 | first |
        | beta \\| pipe | 12 | second |
        """
        guard let tbl = TranscriptDoc.tableAt(src, ordinal: 0) else {
            return XCTFail("fixture did not parse as a table")
        }
        let md = TranscriptDoc.tableMarkdown(tbl)
        guard let again = TranscriptDoc.tableAt(md, ordinal: 0) else {
            return XCTFail("regenerated markdown did not re-parse:\n\(md)")
        }
        XCTAssertEqual(again.headers, tbl.headers)
        XCTAssertEqual(again.rows, tbl.rows)
        XCTAssertEqual(again.alignments, tbl.alignments)
    }

    func testTableAtFindsTheNthTable() {
        let text = """
        intro prose

        | a | b |
        | --- | --- |
        | 1 | 2 |

        middle prose

        | x | y |
        | --- | --- |
        | 9 | 8 |
        """
        XCTAssertEqual(TranscriptDoc.tableAt(text, ordinal: 0)?.headers, ["a", "b"])
        XCTAssertEqual(TranscriptDoc.tableAt(text, ordinal: 1)?.headers, ["x", "y"])
        XCTAssertNil(TranscriptDoc.tableAt(text, ordinal: 2))
    }
}
