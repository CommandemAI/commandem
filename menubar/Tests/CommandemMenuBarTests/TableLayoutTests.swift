import XCTest
@testable import CommandemMenuBar

// Markdown table layout. Reported against a real file (demo-capstone
// docs/audit-findings.md): the first column rendered enormously wide even
// though its cells are 2-character ids ("C1"). The file was fine -- the
// frozen-column layout gave column 0 no width cap, so SwiftUI sized it from
// proposals distorted by a 400-character neighbour.
final class TableLayoutTests: XCTestCase {

    private func parseFirstTable(_ md: String) -> MarkdownText.ParsedTable? {
        for block in MarkdownText.parseBlocks(from: md) {
            if case .table(let t) = block { return t }
        }
        return nil
    }

    // The shape that triggered the bug: a tiny id column beside a huge prose
    // column. Both must survive parsing intact -- a mis-parse would ALSO
    // explain a wide column, so this rules that out.
    func testTinyIDColumnBesideHugeProseColumnParsesCleanly() throws {
        let prose = String(repeating: "gait is a biometric identifier. ", count: 12)
        let md = """
        | # | Finding | Hit by |
        |---|---|---|
        | C1 | \(prose) | Biostat |
        | C2 | short one | Judge |
        """
        let t = try XCTUnwrap(parseFirstTable(md))
        XCTAssertEqual(t.headers.count, 3)
        XCTAssertEqual(t.rows.count, 2)
        XCTAssertEqual(t.rows[0][0], "C1", "id column must not absorb the prose cell")
        XCTAssertGreaterThan(t.rows[0][1].count, 300, "prose cell lost content")
        XCTAssertEqual(t.rows[1][0], "C2")
    }

    // A cell containing a pipe must not shift columns -- that would put prose
    // into column 0 and produce the reported symptom for a different reason.
    func testEscapedPipeDoesNotShiftColumns() throws {
        let md = """
        | # | Finding |
        |---|---|
        | C1 | a \\| b |
        """
        let t = try XCTUnwrap(parseFirstTable(md))
        XCTAssertEqual(t.rows[0][0], "C1")
    }

    // Ragged rows (fewer cells than headers) must not misalign the id column.
    func testShortRowKeepsIDInColumnZero() throws {
        let md = """
        | # | Finding | Hit by |
        |---|---|---|
        | C1 | only two cells |
        """
        let t = try XCTUnwrap(parseFirstTable(md))
        XCTAssertEqual(t.rows[0][0], "C1")
    }

    // -- columnWidths: the strike-3 contract ------------------------------
    // The hand-rolled table's invariant: widths are CONCRETE and their sum
    // never exceeds the available width (when it's past the tiny floors), so
    // no column can be squeezed below the width its wrapped height was
    // measured at. That squeeze is exactly what overlapped column 3 in the
    // 2026-08-09 ~600pt-pane screenshot.

    func testColumnWidthsFitAvailableWidth() {
        for available in [400.0, 600.0, 900.0] as [CGFloat] {
            for cols in 2...5 {
                let w = MarkdownText.TableBlockView.columnWidths(available: available, columns: cols)
                XCTAssertEqual(w.count, cols)
                XCTAssertLessThanOrEqual(w.reduce(0, +), available + 0.5,
                    "\(cols) cols at \(available)pt must fit -- overflow re-creates the squeeze")
                for width in w { XCTAssertGreaterThanOrEqual(width, 40, "unreadable column") }
            }
        }
    }

    func testLabelColumnBiasAndCaps() {
        let w = MarkdownText.TableBlockView.columnWidths(available: 600, columns: 3)
        XCTAssertLessThan(w[0], w[1], "label column keeps its compact bias")
        XCTAssertLessThanOrEqual(w[0], MarkdownText.TableBlockView.labelColumnMaxWidth)
        // Wide container: prose columns cap out rather than growing forever.
        let wide = MarkdownText.TableBlockView.columnWidths(available: 3000, columns: 3)
        XCTAssertLessThanOrEqual(wide[1], MarkdownText.TableBlockView.proseColumnMaxWidth)
        // Equal widths across prose columns = structural cross-row alignment.
        XCTAssertEqual(wide[1], wide[2])
    }

    func testColumnWidthsEdgeCases() {
        XCTAssertEqual(MarkdownText.TableBlockView.columnWidths(available: 600, columns: 0), [])
        XCTAssertEqual(MarkdownText.TableBlockView.columnWidths(available: 600, columns: 1),
                       [min(600, MarkdownText.TableBlockView.proseColumnMaxWidth)])
        // Pre-measure frame (width unknown): caps as the fallback, replaced
        // by real geometry within a frame.
        let pre = MarkdownText.TableBlockView.columnWidths(available: 0, columns: 3)
        XCTAssertEqual(pre, [MarkdownText.TableBlockView.labelColumnMaxWidth,
                             MarkdownText.TableBlockView.proseColumnMaxWidth,
                             MarkdownText.TableBlockView.proseColumnMaxWidth])
    }
}
