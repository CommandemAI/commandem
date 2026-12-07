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
            // The columns are laid out by TextKit at the container's width: the widest cell wraps instead of
            // being cut, so its whole text is always in the document.
            XCTAssertTrue(drawn.string.contains(evidence), "\(preset): the evidence cell keeps its whole text")
            XCTAssertFalse(drawn.string.contains("\u{2026}"), "\(preset): nothing is cut with an ellipsis")
            if natural + 18 * gaps > TranscriptDoc.tableWideBudget {
                XCTAssertTrue(drawn.string.contains("Open full table"), "a wide table keeps the recovery route")
            }
            XCTAssertTrue(drawn.string.contains("review the render"))
            XCTAssertTrue(drawn.string.contains("redraw as one strip"))
        }
    }
}
