import CodeEditSourceEditor
import CommandemLanguages
import SwiftTreeSitter
import XCTest

// Stage 2 languages: a sample file in each yields keyword (or tag / property), string and comment
// captures that the editor colors, and an unknown extension still falls back to plain text.
final class EditorStage2LanguageTests: XCTestCase {
    private static let rows: [(String, String, String, [String])] = [
        ("go", "main.go", "// greet\nfunc main() {\n\ts := \"hi\"\n\tprintln(s)\n}\n", ["keyword", "string", "comment"]),
        ("swift", "a.swift", "// c\nlet s = \"x\"\nfunc f() -> String { return s }\n", ["keyword", "string", "comment"]),
        ("python", "a.py", "# c\ndef f():\n    return \"x\"\n", ["keyword", "string", "comment"]),
        ("javascript", "a.js", "// c\nfunction f() { return \"x\" }\n", ["keyword", "string", "comment"]),
        ("typescript", "a.ts", "// c\nfunction f(): string { return \"x\" }\n", ["keyword", "string", "comment"]),
        ("yaml", "a.yaml", "# c\nkey: \"x\"\nlist:\n  - 1\n", ["comment", "string", "property"]),
        ("html", "a.html", "<!-- c -->\n<div class=\"a\">x</div>\n", ["comment", "tag", "string"]),
        ("rust", "a.rs", "// c\nfn main() { let s = \"x\"; }\n", ["keyword", "string", "comment"]),
        ("bash", "a.sh", "# c\nif [ -f x ]; then echo \"y\"; fi\n", ["keyword", "string", "comment"]),
        ("css", "a.css", "/* c */\n@media screen { a { color: \"x\"; } }\n", ["comment", "string", "property"])
    ]

    /// The color family of a capture the editor recognizes, or nil.
    private func family(_ name: String) -> String? {
        guard let c = CaptureName.fromString(name) else { return nil }
        switch c {
        case .keyword, .keywordFunction, .keywordReturn, .conditional, .repeat, .include: return "keyword"
        case .string: return "string"
        case .comment: return "comment"
        case .property: return "property"
        case .tag: return "tag"
        default: return nil
        }
    }

    func testEachShippedLanguageColorsItsSample() throws {
        for (name, file, source, expected) in Self.rows {
            let language = CodeLanguage.detectLanguageFrom(url: URL(fileURLWithPath: "/tmp/\(file)"))
            XCTAssertNotEqual(language, .default, "\(name): \(file) fell back to plain text")
            guard let grammar = language.language else { XCTFail("\(name): no grammar"); continue }
            let ns = source as NSString
            let parser = Parser()
            try parser.setLanguage(grammar)
            let tree = try XCTUnwrap(parser.parse(source), name)
            let query = try XCTUnwrap(TreeSitterModel.shared.query(for: language.id), "\(name): query failed to compile")
            let captures = query.execute(node: try XCTUnwrap(tree.rootNode), in: tree)
                .resolve(with: .init(textProvider: { range, _ in
                    range.upperBound <= ns.length ? ns.substring(with: range) : nil
                }))
                .flatMap { $0.captures }
            let families = Set(captures.compactMap { $0.name }.compactMap(family))
            for kind in expected {
                XCTAssertTrue(families.contains(kind), "\(name): no \(kind) capture the editor colors; got \(families)")
            }
        }
    }

    func testUnknownExtensionStaysPlainText() {
        for file in ["notes.xyz", "data.unknownext", "README", "x.cfg123"] {
            let language = CodeLanguage.detectLanguageFrom(url: URL(fileURLWithPath: "/tmp/\(file)"))
            XCTAssertEqual(language, .default, file)
            XCTAssertNil(language.language, file)
        }
    }
}
