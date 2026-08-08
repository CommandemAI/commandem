import XCTest
@testable import CommandemMenuBar

// Markdown table layout. Reported against a real file (mids-capstone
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
}
