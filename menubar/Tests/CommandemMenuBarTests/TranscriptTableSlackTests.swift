import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class TranscriptTableSlackTests: XCTestCase {
    /// The reviewed screenshot uses each preset's real font/zoom, not a common 14pt fixture font.
    /// A wide cell gets room before optional inter-column whitespace is allowed to clip it.
    func testReviewedEvidenceCellUsesAvailableLaneBeforeTruncating() throws {
        let source = try XCTUnwrap(Snapshot.blocksFixture(settled: false).first { $0.role == "assistant" }).text
        let tables = MarkdownText.parseBlocksUncapped(from: source).compactMap { block -> MarkdownText.ParsedTable? in
            if case .table(let table) = block { return table }
            return nil
        }
        let table = try XCTUnwrap(tables.first { $0.headers.contains("Evidence") })
        let evidence = "mounted reader pages with notes in restored history"
        XCTAssertTrue(table.rows.contains { $0.contains(evidence) }, "INSTRUMENT: exact reviewed cell")
        for preset in [ChatStylePreset.conversation, .console, .page] {
            let values = preset.values
            let look = Snapshot.chatLook(for: preset, colour: .vivid)
            let style = TranscriptDoc.Style.chat(fontSizeName: values.size, designName: values.design,
                bubbleName: values.color, agentName: "Codex", look: look, dark: false, accentName: "system")
            let font = style.body, bold = NSFontManager.shared.convert(font, toHaveTrait: .boldFontMask)
            var widths = table.headers.map { $0.size(withAttributes: [.font: bold]).width }
            for row in table.rows {
                for (i, text) in row.enumerated() where i < widths.count {
                    widths[i] = max(widths[i], text.size(withAttributes: [.font: font]).width)
                }
            }
            let natural = widths.reduce(0, +), gaps = CGFloat(max(0, widths.count - 1))
            let lane = TranscriptDoc.tableLaneBudget(style)
            print("TABLE_SLACK look=\(preset) font=\(font.fontName) size=\(font.pointSize) widths=\(widths) natural=\(natural) lane=\(lane) roomy=\(natural + 18 * gaps) compact=\(natural + 8 * gaps)")
            let drawn = TranscriptDoc.tableDoc(table, style: style, message: UUID())
            if natural + 8 * gaps <= lane {
                XCTAssertTrue(drawn.string.contains(evidence),
                    "\(preset): consume available whitespace before cutting the widest text cell: \(drawn.string)")
            } else {
                // The measured Page lane is 628pt; all natural cells plus readable 8pt gutters
                // need646.12pt. Full text cannot fit there, but optional whitespace must give way first.
                let paragraphs = drawn.string.components(separatedBy: "\n")
                let reviewedRow = try XCTUnwrap(paragraphs.first { $0.hasPrefix("Note cards\t") })
                let cells = reviewedRow.components(separatedBy: "\t")
                XCTAssertEqual(cells.count, table.headers.count)
                let availableEvidence = lane - 8 * gaps - (natural - widths[3])
                let used = try XCTUnwrap(cells.indices.contains(3) ? cells[3] : nil)
                    .size(withAttributes: [.font: font]).width
                let finalGlyphRoom = "M".size(withAttributes: [.font: font]).width
                XCTAssertGreaterThanOrEqual(used, availableEvidence - finalGlyphRoom,
                    "\(preset): only glyph rounding may remain unused in the widest column")
                XCTAssertTrue(drawn.string.contains("Open full table"), "the true width limit keeps the recovery route")
            }
            XCTAssertTrue(drawn.string.contains("review the render"))
            XCTAssertTrue(drawn.string.contains("redraw as one strip"))
        }
    }
}
