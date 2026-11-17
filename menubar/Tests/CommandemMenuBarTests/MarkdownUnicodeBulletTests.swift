import XCTest
@testable import CommandemMenuBar

/// Audit #2: agents (Codex) emit "•" bullets; they must parse as list items
/// exactly like "-" lists, and ordinary prose that merely contains the glyph
/// must not.
final class MarkdownUnicodeBulletTests: XCTestCase {
    private func items(_ text: String) -> [MarkdownText.ListItem]? {
        let blocks = MarkdownText.parseBlocksUncapped(from: text)
        guard blocks.count == 1, case .list(let l) = blocks[0] else { return nil }
        return l
    }

    func testEachUnicodeMarkerIsAListWithTheSameMarkerAsDash() {
        for m in ["-", "\u{2022}", "\u{25E6}", "\u{2023}"] {
            let l = items("\(m) one\n\(m) two")
            XCTAssertEqual(l?.map(\.body), ["one", "two"], "marker \(m)")
            XCTAssertEqual(l?.map(\.marker), ["\u{2022}", "\u{2022}"], "marker \(m)")
        }
    }

    func testNestedUnicodeBulletsKeepIndent() {
        let l = items("\u{2022} top\n  \u{25E6} child\n\u{2022} next")
        XCTAssertEqual(l?.map(\.indent), [0, 1, 0])
        XCTAssertEqual(l?.map(\.body), ["top", "child", "next"])
    }

    func testBulletMidSentenceIsNotAList() {
        guard case .prose = MarkdownText.parseBlocksUncapped(from: "Use the \u{2022} glyph for lists")[0] else {
            return XCTFail("mid-sentence bullet became a list")
        }
    }

    func testBulletWithoutSpaceAndInlineBulletsStayProse() {
        for t in ["\u{2022}nospace", "\u{2022} a \u{2022} b"] {
            XCTAssertNil(items(t), t)
        }
    }
}
