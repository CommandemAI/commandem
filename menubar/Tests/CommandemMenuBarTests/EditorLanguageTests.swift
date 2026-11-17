import XCTest
@testable import CommandemLanguages
import SwiftTreeSitter

// The editor's language layer (menubar/LanguageSupport): detection by file
// extension, plain-text fallback, and that each shipped grammar loads and its
// highlight query yields the capture names the editor colours.
final class EditorLanguageTests: XCTestCase {
    private func detect(_ name: String) -> CodeLanguage {
        .detectLanguageFrom(url: URL(fileURLWithPath: "/tmp/\(name)"))
    }

    /// Distinct capture names a language's highlight query produces over `source`.
    private func captureNames(_ language: CodeLanguage, _ source: String) throws -> Set<String> {
        let ns = source as NSString
        let parser = Parser()
        try parser.setLanguage(try XCTUnwrap(language.language, "no grammar for \(language.tsName)"))
        let tree = try XCTUnwrap(parser.parse(source))
        let query = try XCTUnwrap(TreeSitterModel.shared.query(for: language.id), "query failed for \(language.tsName)")
        let cursor = query.execute(node: try XCTUnwrap(tree.rootNode), in: tree)
        let captures = cursor
            .resolve(with: .init(textProvider: { range, _ in
                range.upperBound <= ns.length ? ns.substring(with: range) : nil
            }))
            .flatMap { $0.captures }
        return Set(captures.compactMap { $0.name })
    }

    func testDetectionByExtension() {
        XCTAssertEqual(detect("a.json").id, .json)
        XCTAssertEqual(detect("Cargo.toml").id, .toml)
        XCTAssertEqual(detect("README.md").id, .markdown)
        XCTAssertEqual(detect("notes.markdown").id, .markdown)
        XCTAssertEqual(detect("UPPER.JSON").id, .json, "extension match is case-insensitive")
    }

    func testHintDetectionMatchesTheWrapper() {
        // CommandemSourceEditor turns a hint like "toml" into buffer.<hint>.
        for (hint, id) in [("toml", TreeSitterLanguage.toml), ("md", .markdown), ("json", .json)] {
            XCTAssertEqual(CodeLanguage.detectLanguageFrom(url: URL(fileURLWithPath: "buffer.\(hint)")).id, id, hint)
        }
    }

    func testUnshippedAndExtensionlessFilesFallBackToPlainText() {
        for name in ["page.unknownext", "Makefile", "Dockerfile", "LICENSE", "x.unknown"] {
            let language = detect(name)
            XCTAssertEqual(language, .default, name)
            XCTAssertNil(language.language, "plain text has no grammar: \(name)")
            XCTAssertNil(TreeSitterModel.shared.query(for: language.id), name)
        }
    }

    func testEveryShippedLanguageHasGrammarQueryAndComments() throws {
        XCTAssertEqual(Set(CodeLanguage.allLanguages.map(\.id)), [.json, .toml, .markdown, .go, .swift, .python, .javascript, .jsx, .typescript, .tsx, .yaml, .html, .rust, .bash, .css])
        for language in CodeLanguage.allLanguages {
            XCTAssertNotNil(language.language, language.tsName)
            XCTAssertNotNil(TreeSitterModel.shared.query(for: language.id), language.tsName)
        }
        XCTAssertEqual(CodeLanguage.toml.lineCommentString, "#")
        XCTAssertEqual(CodeLanguage.json.lineCommentString, "//")
    }

    func testTomlCapturesKeepTheEditorColours() throws {
        let names = try captureNames(.toml, """
        # c
        [project]
        name = "x"
        retries = 3
        active = true
        """)
        XCTAssertTrue(names.isSuperset(of: ["comment", "property", "string", "number"]), "\(names)")
        // The three deliberate edits to the upstream query: keys are property
        // (not type), and booleans are not the coloured `boolean` capture.
        XCTAssertFalse(names.contains("type"), "bare keys must stay property-coloured")
        XCTAssertFalse(names.contains("boolean"), "booleans stay uncoloured, as before")
        XCTAssertTrue(names.contains("constant.builtin"))
    }

    func testJsonCaptures() throws {
        let names = try captureNames(.json, #"{"a": 1, "b": [true, null], "c": "x"}"#)
        XCTAssertTrue(names.isSuperset(of: ["string", "number"]), "\(names)")
    }

    func testMarkdownCapturesAndFencedJsonInjection() throws {
        let names = try captureNames(.markdown, "# Title\n\n```json\n{\"a\": 1}\n```\n")
        XCTAssertTrue(names.contains("text.title"), "\(names)")
        XCTAssertTrue(names.contains("injection.content"), "injections query must be loaded: \(names)")
        XCTAssertTrue(CodeLanguage.markdown.additionalHighlights?.contains("injections") == true)
    }

    func testTagFilterIdentifiersExist() {
        // The vendored editor's tag filter names these by id; all have grammars now.
        for language in [CodeLanguage.html, .javascript, .typescript, .jsx, .tsx] {
            XCTAssertNotNil(language.language, language.tsName)
        }
        XCTAssertEqual(TreeSitterLanguage(rawValue: "markdown_inline"), .markdownInline)
        XCTAssertEqual(TreeSitterLanguage(rawValue: "go"), .go)
    }

    func testCaptureAliasesMapUpstreamNamesAndLeaveStringsAndCommentsAlone() {
        let query = """
        ; @function.call in a comment stays
        (call function: (identifier) @function.call)
        ("@media" @keyword.import)
        ((string) @string.regexp (#match? @string.regexp "@attribute"))
        (a) @injection.content (b) @local.scope (c) @punctuation.bracket
        """
        let out = CaptureAliases.normalize(query)
        XCTAssertTrue(out.contains("; @function.call in a comment stays"))
        XCTAssertTrue(out.contains("(identifier) @function)"), out)
        XCTAssertTrue(out.contains("\"@media\" @include"), out)
        XCTAssertTrue(out.contains("@string (#match? @string \"@attribute\""), out)
        XCTAssertTrue(out.contains("@injection.content") && out.contains("@local.scope"))
        XCTAssertTrue(out.contains("@punctuation.bracket"), "unmapped names are left alone")
    }
}
