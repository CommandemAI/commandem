import XCTest
@testable import CommandemMenuBar

// Tests for MarkdownText: the block parser + the process-wide cache.
// Every chat bubble routes through parseBlocks once per text (cached
// after first parse), so correctness here matters for 150+
// historical messages on every chat-resume.
final class MarkdownTextTests: XCTestCase {

    func testParsePlainProse() {
        let blocks = MarkdownText.parseBlocks(from: "hello world")
        XCTAssertEqual(blocks.count, 1)
        guard case .prose(let s) = blocks[0] else {
            return XCTFail("expected prose; got \(blocks[0])")
        }
        XCTAssertEqual(s, "hello world")
    }

    func testParseAtxHeadings() {
        let blocks = MarkdownText.parseBlocks(from: "# one\n## two\n### three\n")
        XCTAssertEqual(blocks.count, 3)
        guard case .heading(let lvl1, let t1) = blocks[0] else { return XCTFail() }
        XCTAssertEqual(lvl1, 1)
        XCTAssertEqual(t1, "one")
        guard case .heading(let lvl2, _) = blocks[1] else { return XCTFail() }
        XCTAssertEqual(lvl2, 2)
    }

    func testParseFencedCodeBlock() {
        let blocks = MarkdownText.parseBlocks(from: """
        ```
        func foo() {}
        ```
        """)
        XCTAssertEqual(blocks.count, 1)
        guard case .code(let s, _) = blocks[0] else {
            return XCTFail("expected code; got \(blocks[0])")
        }
        XCTAssertEqual(s, "func foo() {}")
    }

    func testParseFencedCodeBlockWithLanguage() {
        let blocks = MarkdownText.parseBlocks(from: "```go\nfunc main() {}\n```")
        XCTAssertEqual(blocks.count, 1)
        guard case .code(let s, let lang) = blocks[0] else {
            return XCTFail("expected code; got \(blocks[0])")
        }
        XCTAssertEqual(s, "func main() {}")
        XCTAssertEqual(lang, "go")
    }

    func testParseFencedCodeBlockNoLanguage() {
        let blocks = MarkdownText.parseBlocks(from: "```\nplain\n```")
        guard case .code(_, let lang) = blocks[0] else { return XCTFail() }
        XCTAssertNil(lang)
    }

    func testParseUnterminatedFenceStillRendersAsCode() {
        // A streaming-in-progress code block has no closing fence
        // yet; MarkdownText must surface it as .code so live
        // streaming looks right.
        let blocks = MarkdownText.parseBlocks(from: "```\nfoo")
        XCTAssertEqual(blocks.count, 1)
        guard case .code(let s, _) = blocks[0] else {
            return XCTFail("unterminated fence must still be code")
        }
        XCTAssertEqual(s, "foo")
    }

    func testParseBulletList() {
        let blocks = MarkdownText.parseBlocks(from: "- one\n- two\n- three\n")
        XCTAssertEqual(blocks.count, 1)
        guard case .list(let items) = blocks[0] else { return XCTFail() }
        XCTAssertEqual(items.count, 3)
        XCTAssertEqual(items[0].body, "one")
        XCTAssertEqual(items[0].marker, "•")
    }

    func testParseOrderedList() {
        let blocks = MarkdownText.parseBlocks(from: "1. one\n2. two\n")
        guard case .list(let items) = blocks[0] else { return XCTFail() }
        XCTAssertEqual(items.count, 2)
        XCTAssertEqual(items[0].marker, "1.")
        XCTAssertEqual(items[1].marker, "2.")
    }

    func testParseBlockquote() {
        let blocks = MarkdownText.parseBlocks(from: "> quoted text\n")
        guard case .quote(let s) = blocks[0] else { return XCTFail() }
        XCTAssertEqual(s, "quoted text")
    }

    func testParseHorizontalRule() {
        let blocks = MarkdownText.parseBlocks(from: "hello\n\n---\n\nafter")
        let rules = blocks.filter {
            if case .rule = $0 { return true }
            return false
        }
        XCTAssertEqual(rules.count, 1)
    }

    func testCachedBlocksConsistentAcrossCalls() {
        // Same input -> same output. (The cache's hit/miss isn't
        // observable from here, but identity-of-output is what
        // matters for layout correctness.)
        let text = "# Heading\n\nProse paragraph."
        let a = MarkdownText.cachedBlocks(text)
        let b = MarkdownText.cachedBlocks(text)
        XCTAssertEqual(a.count, b.count)
        for (x, y) in zip(a, b) {
            switch (x, y) {
            case (.prose(let s1), .prose(let s2)): XCTAssertEqual(s1, s2)
            case (.heading(let l1, let t1), .heading(let l2, let t2)):
                XCTAssertEqual(l1, l2); XCTAssertEqual(t1, t2)
            case (.rule, .rule): break
            default: break
            }
        }
    }

    func testCachedBlocksHandlesDifferentInputsIndependently() {
        let a = MarkdownText.cachedBlocks("# A")
        let b = MarkdownText.cachedBlocks("# B")
        guard case .heading(_, let ta) = a[0],
              case .heading(_, let tb) = b[0] else { return XCTFail() }
        XCTAssertNotEqual(ta, tb)
    }

    func testBlockImageParsing() {
        XCTAssertEqual(MarkdownText.blockImage("![a diagram](images/d.png)")?.src, "images/d.png")
        XCTAssertEqual(MarkdownText.blockImage("![a diagram](images/d.png)")?.alt, "a diagram")
        XCTAssertEqual(MarkdownText.blockImage("![](https://x/y.png)")?.src, "https://x/y.png")
        // A title after the URL is dropped.
        XCTAssertEqual(MarkdownText.blockImage("![alt](/abs.png \"t\")")?.src, "/abs.png")
        XCTAssertNil(MarkdownText.blockImage("not an image"))
        XCTAssertNil(MarkdownText.blockImage("![broken]("))
    }

    func testImageLineBecomesImageBlock() {
        let blocks = MarkdownText.parseBlocks(from: "text\n\n![d](d.png)\n\nmore")
        XCTAssertTrue(blocks.contains { if case .image = $0 { return true }; return false })
    }

    // MARK: - Segment merge (phase 146: runs of textual blocks -> ONE Text)

    private func segments(_ text: String) -> [MarkdownText.Segment] {
        MarkdownText.mergeSegments(MarkdownText.parseBlocks(from: text), scale: 1)
    }

    private func plain(_ seg: MarkdownText.Segment) -> String? {
        if case .text(let a) = seg { return String(a.characters) }
        return nil
    }

    func testConsecutiveTextualBlocksMergeIntoOneSegment() {
        // Prose + heading + list + quote is ONE merged Text: the layout-depth
        // fix is real only if no per-block views survive for textual runs.
        let segs = segments("""
        intro prose

        ## a heading

        - one
        - two

        > quoted
        """)
        XCTAssertEqual(segs.count, 1, "textual blocks must merge into one segment")
        let s = plain(segs[0]) ?? ""
        XCTAssertTrue(s.contains("intro prose"))
        XCTAssertTrue(s.contains("a heading"))
        XCTAssertTrue(s.contains("\u{2022} one\n\u{2022} two"),
                      "list items are lines within the merged run, not per-item views")
        XCTAssertTrue(s.contains("quoted"))
    }

    func testStructuralBlocksSplitTheRun() {
        let segs = segments("""
        before

        ```go
        func main() {}
        ```

        | a | b |
        | --- | --- |
        | 1 | 2 |

        after
        """)
        XCTAssertEqual(segs.count, 4)
        // The parser keeps the paragraph's trailing newline before a fence
        // (pre-existing block content, unchanged by the merge).
        XCTAssertEqual(plain(segs[0]), "before\n")
        guard case .code(let code, let lang) = segs[1] else { return XCTFail("expected code") }
        XCTAssertEqual(code, "func main() {}")
        XCTAssertEqual(lang, "go")
        guard case .table(let tbl) = segs[2] else { return XCTFail("expected table") }
        XCTAssertEqual(tbl.headers, ["a", "b"])
        XCTAssertEqual(plain(segs[3]), "after")
    }

    func testHeadingRunCarriesItsFont() {
        let segs = segments("# big")
        guard case .text(let a) = segs.first else { return XCTFail() }
        let hasFont = a.runs.contains { $0.font != nil }
        XCTAssertTrue(hasFont, "a heading must travel as a font attribute run")
    }

    func testOrderedListMarkersSurvive() {
        let s = plain(segments("1. first\n2. second")[0]) ?? ""
        XCTAssertTrue(s.contains("1. first\n2. second"))
    }

    func testNestedListIndentBecomesLeadingSpaces() {
        let s = plain(segments("- top\n  - nested")[0]) ?? ""
        XCTAssertTrue(s.contains("\u{2022} top\n    \u{2022} nested"),
                      "one indent level renders as four leading spaces")
    }

    func testCachedSegmentsConsistentAcrossCalls() {
        let text = "# H\n\nprose\n\n- item"
        let a = MarkdownText.cachedSegments(text, scale: 1)
        let b = MarkdownText.cachedSegments(text, scale: 1)
        XCTAssertEqual(a.count, b.count)
        XCTAssertEqual(a.count, 1)
    }

    func testRuleSplitsButRendersAsItsOwnSegment() {
        let segs = segments("above\n\n---\n\nbelow")
        XCTAssertEqual(segs.count, 3)
        guard case .rule = segs[1] else { return XCTFail("expected rule segment") }
    }
}
