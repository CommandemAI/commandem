import XCTest
@testable import CommandemMenuBar

/// Holds the Mac chat renderer to the shared chat formatting fixture
/// (contract/chat-format-fixture.*, Mission m-c47aba14): the fixture markdown
/// goes through MarkdownText's block parser and segment merge, the code every
/// chat bubble uses, and each element the JSON names must come out as that
/// block with that content. Changing a fixture expectation fails this. A pure
/// unit test: no window, no app launch.
final class ChatFormatFixtureTests: XCTestCase {
    private func contract(_ name: String) -> URL {
        URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("contract").appendingPathComponent(name)
    }

    private func load() throws -> (md: String, elements: [[String: Any]], forbidden: [String]) {
        let md = try String(contentsOf: contract("chat-format-fixture.md"), encoding: .utf8)
        let data = try Data(contentsOf: contract("chat-format-fixture.json"))
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        return (md,
                try XCTUnwrap(json["elements"] as? [[String: Any]]),
                try XCTUnwrap(json["forbidden_in_rendered_text"] as? [String]))
    }

    func testEveryFixtureElementRendersAsItsBlock() throws {
        let (md, elements, forbidden) = try load()
        let blocks = MarkdownText.parseBlocks(from: md)
        XCTAssertFalse(elements.isEmpty, "the fixture names no elements")

        var rendered = ""
        for segment in MarkdownText.mergeSegments(blocks, scale: 1) {
            switch segment {
            case .text(let a): rendered += String(a.characters) + "\n"
            case .code(let s, _): rendered += s + "\n"
            case .table(let t): rendered += (t.headers + t.rows.flatMap { $0 }).joined(separator: " ") + "\n"
            case .rule, .image: break
            }
        }

        for element in elements {
            let kind = try XCTUnwrap(element["kind"] as? String)
            switch kind {
            case "heading":
                let level = try XCTUnwrap(element["level"] as? Int)
                let text = try XCTUnwrap(element["text"] as? String)
                XCTAssertTrue(blocks.contains { if case .heading(let l, let t) = $0 { return l == level && t == text }; return false },
                              "no level \(level) heading \"\(text)\"")
            case "bold", "italic", "inline_code", "link":
                let text = try XCTUnwrap(element["text"] as? String)
                XCTAssertTrue(rendered.contains(text), "\(kind) text \"\(text)\" missing from the rendered text")
            case "code_block":
                let language = element["language"] as? String
                let text = try XCTUnwrap(element["text"] as? String)
                XCTAssertTrue(blocks.contains { if case .code(let s, let l) = $0 { return s == text && l == language }; return false },
                              "no \(language ?? "plain") code block \"\(text)\"")
            case "ordered_list", "unordered_list":
                let items = try XCTUnwrap(element["items"] as? [String])
                let ordered = kind == "ordered_list"
                XCTAssertTrue(blocks.contains {
                    guard case .list(let list) = $0, list.map(\.body) == items else { return false }
                    return list.allSatisfy { ($0.marker.first?.isNumber ?? false) == ordered }
                }, "no \(kind) \(items)")
            case "table":
                let header = try XCTUnwrap(element["header"] as? [String])
                let rows = try XCTUnwrap(element["rows"] as? [[String]])
                XCTAssertTrue(blocks.contains { if case .table(let t) = $0 { return t.headers == header && t.rows == rows }; return false },
                              "no table \(header) \(rows)")
            case "options":
                let items = try XCTUnwrap(element["items"] as? [String])
                let multi = (element["multi"] as? Bool) ?? false
                let fence = blocks.compactMap { b -> String? in
                    if case .code(let s, let l) = b, MarkdownText.optionsFenceKind(l) == multi { return s }
                    return nil
                }.first
                XCTAssertNotNil(fence, "no options fence (multi: \(multi))")
                let lines = (fence ?? "").split(separator: "\n").map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
                XCTAssertEqual(lines, items)
            default:
                XCTFail("the fixture has an element kind this test does not know: \(kind)")
            }
        }

        // Fenced code keeps its own text; the forbidden markers are about prose, lists
        // and tables, so check them on everything except code content.
        var prose = ""
        for segment in MarkdownText.mergeSegments(blocks, scale: 1) {
            switch segment {
            case .text(let a): prose += String(a.characters) + "\n"
            case .table(let t): prose += (t.headers + t.rows.flatMap { $0 }).joined(separator: " ") + "\n"
            default: break
            }
        }
        for marker in forbidden {
            XCTAssertFalse(prose.contains(marker), "\"\(marker)\" leaked into the rendered text: \(prose)")
        }
    }
}
