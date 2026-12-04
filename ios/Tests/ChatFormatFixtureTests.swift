import XCTest
@testable import Commandem

/// Holds iOS to the shared chat formatting fixture (contract/chat-format-fixture.*,
/// Mission m-c47aba14): the fixture's markdown goes through the same transcript
/// parser the chat bubble uses, and every element the JSON names must come out
/// as that block with that content. Changing a fixture expectation fails this.
/// It is a host unit test (no simulator, no window).
final class ChatFormatFixtureTests: XCTestCase {
    private func contract(_ name: String) -> URL {
        URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("contract").appendingPathComponent(name)
    }

    private func load() throws -> (md: String, elements: [[String: Any]], forbidden: [String]) {
        let md = try String(contentsOf: contract("chat-format-fixture.md"), encoding: .utf8)
        let data = try Data(contentsOf: contract("chat-format-fixture.json"))
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        let elements = try XCTUnwrap(json["elements"] as? [[String: Any]])
        let forbidden = try XCTUnwrap(json["forbidden_in_rendered_text"] as? [String])
        return (md, elements, forbidden)
    }

    func testEveryFixtureElementRendersAsItsBlock() throws {
        let (md, elements, forbidden) = try load()
        let blocks = MobileTranscriptParser.blocks(md)
        let preview = MobilePreviewText.plain(md)
        XCTAssertFalse(elements.isEmpty, "the fixture names no elements")

        for element in elements {
            let kind = try XCTUnwrap(element["kind"] as? String)
            switch kind {
            case "heading":
                let level = try XCTUnwrap(element["level"] as? Int)
                let text = try XCTUnwrap(element["text"] as? String)
                XCTAssertTrue(blocks.contains { $0.kind == .heading(level: level) && $0.text == text },
                              "no level \(level) heading \"\(text)\"")
            case "bold", "italic", "inline_code", "link":
                let text = try XCTUnwrap(element["text"] as? String)
                XCTAssertTrue(preview.contains(text), "\(kind) text \"\(text)\" missing from the rendered text")
            case "code_block":
                let language = element["language"] as? String
                let text = try XCTUnwrap(element["text"] as? String)
                XCTAssertTrue(blocks.contains { $0.kind == .code(language: language) && $0.text == text },
                              "no \(language ?? "plain") code block \"\(text)\"")
            case "ordered_list":
                let items = try XCTUnwrap(element["items"] as? [String])
                XCTAssertTrue(blocks.contains { $0.kind == .numberedList(start: 1, items: items) },
                              "no numbered list \(items)")
            case "unordered_list":
                let items = try XCTUnwrap(element["items"] as? [String])
                XCTAssertTrue(blocks.contains { $0.kind == .bulletList(items) }, "no bullet list \(items)")
            case "table":
                let header = try XCTUnwrap(element["header"] as? [String])
                let rows = try XCTUnwrap(element["rows"] as? [[String]])
                XCTAssertTrue(blocks.contains { $0.kind == .table(header: header, rows: rows) },
                              "no table \(header) \(rows)")
            case "options":
                let items = try XCTUnwrap(element["items"] as? [String])
                let multi = (element["multi"] as? Bool) ?? false
                let fence = multi ? "options-multi" : "options"
                let block = blocks.first { $0.kind == .code(language: fence) }
                XCTAssertNotNil(block, "no \(fence) fence")
                XCTAssertEqual(MobileTranscriptParser.optionLines(block?.text ?? ""), items)
            default:
                XCTFail("the fixture has an element kind this test does not know: \(kind)")
            }
        }

        for marker in forbidden {
            XCTAssertFalse(preview.contains(marker), "\"\(marker)\" leaked into the rendered text: \(preview)")
        }
    }
}
