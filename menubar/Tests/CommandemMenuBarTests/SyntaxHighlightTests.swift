import XCTest
@testable import CommandemMenuBar
import SwiftUI

// Tests for SyntaxHighlight: the regex-based syntax coloring engine
// used by code blocks in MarkdownText and the file viewer. Exercises
// language dispatch, token recognition, overlap priority, cache
// consistency, and the plain-text fallback for unknown languages.
//
// Tests call the internal highlight(code:language:isDark:) overload
// to bypass NSApp.effectiveAppearance (the xctest runner has no
// NSApplication). isDark is pinned to true; the highlighting logic
// is palette-independent -- only the color values change.
//
// Tests inspect the resulting AttributedString's foregroundColor
// attribute runs rather than asserting exact color values (which
// vary by light/dark appearance). The key invariant is: recognized
// tokens have foregroundColor set, unrecognized spans do not.
final class SyntaxHighlightTests: XCTestCase {

    // MARK: - Helpers

    /// Shorthand: call highlight with isDark pinned to true.
    private func hl(_ code: String, language: String?) -> AttributedString {
        SyntaxHighlight.highlight(code: code, language: language, isDark: true)
    }

    /// Count how many distinct foregroundColor runs exist in an
    /// AttributedString (runs where foregroundColor is non-nil).
    private func coloredRunCount(_ attr: AttributedString) -> Int {
        var count = 0
        for run in attr.runs {
            if run.foregroundColor != nil { count += 1 }
        }
        return count
    }

    /// Return true if any run in the AttributedString has a
    /// foregroundColor set.
    private func hasAnyColor(_ attr: AttributedString) -> Bool {
        coloredRunCount(attr) > 0
    }

    /// Extract the plain text of colored runs (for verifying which
    /// tokens got highlighted).
    private func coloredTexts(_ attr: AttributedString) -> [String] {
        var result = [String]()
        for run in attr.runs {
            if run.foregroundColor != nil {
                result.append(String(attr[run.range].characters))
            }
        }
        return result
    }

    // MARK: - Unknown / nil language -> plain text

    func testNilLanguageProducesPlainText() {
        let result = hl("func hello() {}", language: nil)
        XCTAssertFalse(hasAnyColor(result),
            "nil language should produce uncolored plain text")
        XCTAssertEqual(String(result.characters), "func hello() {}")
    }

    func testUnknownLanguageProducesPlainText() {
        let result = hl("func hello() {}", language: "brainfuck")
        XCTAssertFalse(hasAnyColor(result),
            "unknown language should produce uncolored plain text")
        XCTAssertEqual(String(result.characters), "func hello() {}")
    }

    func testEmptyCodeReturnsEmptyAttributedString() {
        let result = hl("", language: "go")
        XCTAssertEqual(String(result.characters), "")
    }

    // MARK: - Go highlighting

    func testGoKeywordsHighlighted() {
        let code = "func main() { return nil }"
        let result = hl(code, language: "go")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains("func"), "Go keyword 'func' should be colored")
        XCTAssertTrue(texts.contains("return"), "Go keyword 'return' should be colored")
        XCTAssertTrue(texts.contains("nil"), "Go keyword 'nil' should be colored")
    }

    func testGoStringHighlighted() {
        let code = """
        var s = "hello world"
        """
        let result = hl(code, language: "go")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains("var"), "Go keyword 'var' should be colored")
        XCTAssertTrue(texts.contains(where: { $0.contains("hello world") }),
            "Go string literal should be colored")
    }

    func testGoRawStringHighlighted() {
        let code = "var s = `raw string`"
        let result = hl(code, language: "go")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains(where: { $0.contains("raw string") }),
            "Go raw string (backtick) should be colored")
    }

    func testGoCommentHighlighted() {
        let code = "// this is a comment\nfunc foo() {}"
        let result = hl(code, language: "go")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains(where: { $0.contains("this is a comment") }),
            "Go line comment should be colored")
    }

    func testGoBlockCommentHighlighted() {
        let code = "/* block */ func foo() {}"
        let result = hl(code, language: "go")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains(where: { $0.contains("block") }),
            "Go block comment should be colored")
    }

    func testGoNumberHighlighted() {
        let code = "var x = 42"
        let result = hl(code, language: "go")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains("42"), "Go number literal should be colored")
    }

    func testGoTypeHighlighted() {
        let code = "var x string = \"hi\""
        let result = hl(code, language: "go")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains("string"), "Go type 'string' should be colored")
    }

    // MARK: - Swift highlighting

    func testSwiftKeywordsHighlighted() {
        let code = "let x = guard else { return }"
        let result = hl(code, language: "swift")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains("let"), "Swift keyword 'let' should be colored")
        XCTAssertTrue(texts.contains("guard"), "Swift keyword 'guard' should be colored")
        XCTAssertTrue(texts.contains("return"), "Swift keyword 'return' should be colored")
    }

    func testSwiftTypeHighlighted() {
        let code = "var name: String = \"\""
        let result = hl(code, language: "swift")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains("String"), "Swift type 'String' should be colored")
    }

    // MARK: - Python highlighting

    func testPythonKeywordsHighlighted() {
        let code = "def foo():\n    return None"
        let result = hl(code, language: "python")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains("def"), "Python keyword 'def' should be colored")
        XCTAssertTrue(texts.contains("return"), "Python keyword 'return' should be colored")
        XCTAssertTrue(texts.contains("None"), "Python keyword 'None' should be colored")
    }

    func testPythonCommentHighlighted() {
        let code = "# a comment\nx = 1"
        let result = hl(code, language: "python")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains(where: { $0.contains("a comment") }),
            "Python comment should be colored")
    }

    func testPythonTripleQuoteStringHighlighted() {
        let code = "s = \"\"\"triple\nquoted\"\"\""
        let result = hl(code, language: "python")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains(where: { $0.contains("triple") }),
            "Python triple-quoted string should be colored")
    }

    func testPyAliasMatchesPython() {
        let code = "def foo(): pass"
        let pyResult = hl(code, language: "py")
        let pythonResult = hl(code, language: "python")
        let pyTexts = coloredTexts(pyResult)
        let pythonTexts = coloredTexts(pythonResult)
        XCTAssertEqual(pyTexts.sorted(), pythonTexts.sorted(),
            "'py' alias should produce same highlighting as 'python'")
    }

    // MARK: - JavaScript / TypeScript highlighting

    func testJavaScriptKeywordsHighlighted() {
        let code = "const x = async function() { return await null; }"
        let result = hl(code, language: "javascript")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains("const"), "JS keyword 'const' should be colored")
        XCTAssertTrue(texts.contains("async"), "JS keyword 'async' should be colored")
        XCTAssertTrue(texts.contains("function"), "JS keyword 'function' should be colored")
    }

    func testJSAliasesShareRules() {
        let code = "const x = 42;"
        let aliases = ["js", "typescript", "ts", "jsx", "tsx"]
        let jsTexts = coloredTexts(hl(code, language: "javascript"))
        for alias in aliases {
            let aliasTexts = coloredTexts(hl(code, language: alias))
            XCTAssertEqual(aliasTexts.sorted(), jsTexts.sorted(),
                "'\(alias)' should produce same highlighting as 'javascript'")
        }
    }

    func testJSTemplateLiteralHighlighted() {
        let code = "const s = `template ${x} string`"
        let result = hl(code, language: "js")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains(where: { $0.contains("template") }),
            "JS template literal should be colored")
    }

    // MARK: - Bash / shell highlighting

    func testBashKeywordsHighlighted() {
        let code = "if [ -f file ]; then\n  export FOO=bar\nfi"
        let result = hl(code, language: "bash")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains("if"), "Bash keyword 'if' should be colored")
        XCTAssertTrue(texts.contains("then"), "Bash keyword 'then' should be colored")
        XCTAssertTrue(texts.contains("export"), "Bash keyword 'export' should be colored")
        XCTAssertTrue(texts.contains("fi"), "Bash keyword 'fi' should be colored")
    }

    func testShellAliasesShareRules() {
        let code = "if true; then echo ok; fi"
        let bashTexts = coloredTexts(hl(code, language: "bash"))
        for alias in ["sh", "shell", "zsh"] {
            let aliasTexts = coloredTexts(hl(code, language: alias))
            XCTAssertEqual(aliasTexts.sorted(), bashTexts.sorted(),
                "'\(alias)' should produce same highlighting as 'bash'")
        }
    }

    // MARK: - JSON highlighting

    func testJSONStringAndLiteralsHighlighted() {
        let code = """
        {"key": "value", "flag": true, "count": 42, "empty": null}
        """
        let result = hl(code, language: "json")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains(where: { $0.contains("key") }),
            "JSON string key should be colored")
        XCTAssertTrue(texts.contains("true"), "JSON literal 'true' should be colored")
        XCTAssertTrue(texts.contains("null"), "JSON literal 'null' should be colored")
        XCTAssertTrue(texts.contains("42"), "JSON number should be colored")
    }

    // MARK: - SQL highlighting

    func testSQLKeywordsHighlighted() {
        let code = "SELECT name FROM users WHERE id = 1"
        let result = hl(code, language: "sql")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains("SELECT"), "SQL keyword 'SELECT' should be colored")
        XCTAssertTrue(texts.contains("FROM"), "SQL keyword 'FROM' should be colored")
        XCTAssertTrue(texts.contains("WHERE"), "SQL keyword 'WHERE' should be colored")
    }

    func testSQLCaseInsensitiveKeywords() {
        let code = "select name from users"
        let result = hl(code, language: "sql")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains("select"), "SQL keyword 'select' (lowercase) should be colored")
    }

    // MARK: - TOML highlighting

    func testTOMLHighlighted() {
        let code = "[section]\nkey = \"value\"\nflag = true\ncount = 42"
        let result = hl(code, language: "toml")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains(where: { $0.contains("section") }),
            "TOML section header should be colored")
        XCTAssertTrue(texts.contains("true"), "TOML boolean should be colored")
    }

    // MARK: - YAML highlighting

    func testYAMLHighlighted() {
        let code = "name: hello\nflag: true\ncount: 42"
        let result = hl(code, language: "yaml")
        XCTAssertTrue(hasAnyColor(result), "YAML should have colored tokens")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains("true"), "YAML keyword 'true' should be colored")
    }

    func testYMLAliasMatchesYAML() {
        let code = "key: value\nflag: true"
        let yamlTexts = coloredTexts(hl(code, language: "yaml"))
        let ymlTexts = coloredTexts(hl(code, language: "yml"))
        XCTAssertEqual(yamlTexts.sorted(), ymlTexts.sorted(),
            "'yml' alias should produce same highlighting as 'yaml'")
    }

    // MARK: - Token priority (earlier rules win)

    func testCommentTakesPriorityOverKeywordInside() {
        // "func" inside a comment should NOT be separately colored
        // as a keyword -- the comment rule fires first and claims
        // the range.
        let code = "// func inside comment"
        let result = hl(code, language: "go")
        let texts = coloredTexts(result)
        // The whole comment should be one colored run, not broken
        // into comment + keyword + comment.
        let commentRuns = texts.filter { $0.contains("func") }
        XCTAssertEqual(commentRuns.count, 1,
            "keyword inside comment should not produce a separate colored run")
        // The single run should be the full comment, not just "func".
        XCTAssertTrue(commentRuns[0].count > "func".count,
            "the colored run containing 'func' should be the whole comment, not just the keyword")
    }

    func testStringTakesPriorityOverKeywordInside() {
        let code = "var s = \"return nil\""
        let result = hl(code, language: "go")
        let texts = coloredTexts(result)
        // "return" and "nil" inside the string should not be
        // separately highlighted as keywords.
        let keywordRunsInsideString = texts.filter {
            $0 == "return" || $0 == "nil"
        }
        XCTAssertTrue(keywordRunsInsideString.isEmpty,
            "keywords inside a string literal should not get separate keyword coloring")
    }

    // MARK: - Different languages produce different output

    func testDifferentLanguagesProduceDifferentHighlighting() {
        // "def" is a Python keyword but not a Go keyword.
        // "func" is a Go keyword but not a Python keyword.
        let code = "def func class"
        let goResult = hl(code, language: "go")
        let pyResult = hl(code, language: "python")
        let goTexts = Set(coloredTexts(goResult))
        let pyTexts = Set(coloredTexts(pyResult))
        XCTAssertTrue(goTexts.contains("func"),
            "Go should highlight 'func'")
        XCTAssertFalse(goTexts.contains("def"),
            "Go should NOT highlight 'def'")
        XCTAssertTrue(pyTexts.contains("def"),
            "Python should highlight 'def'")
        XCTAssertFalse(pyTexts.contains("func"),
            "Python should NOT highlight 'func'")
    }

    // MARK: - Cache behavior

    func testCacheReturnsConsistentResults() {
        // Calling highlight twice with the same input should
        // produce identical output (the second call hits cache).
        let code = "func main() { return 42 }"
        let a = hl(code, language: "go")
        let b = hl(code, language: "go")
        XCTAssertEqual(String(a.characters), String(b.characters),
            "cached result should have identical text")
        XCTAssertEqual(coloredRunCount(a), coloredRunCount(b),
            "cached result should have identical colored run count")
        XCTAssertEqual(coloredTexts(a), coloredTexts(b),
            "cached result should have identical colored tokens")
    }

    func testCacheDistinguishesDifferentCode() {
        let a = hl("func foo() {}", language: "go")
        let b = hl("var x = 1", language: "go")
        XCTAssertNotEqual(String(a.characters), String(b.characters))
        // Both should be highlighted, but with different tokens.
        XCTAssertTrue(hasAnyColor(a))
        XCTAssertTrue(hasAnyColor(b))
        XCTAssertNotEqual(coloredTexts(a), coloredTexts(b))
    }

    func testCacheDistinguishesDifferentLanguages() {
        let code = "def foo(): pass"
        let py = hl(code, language: "python")
        let go = hl(code, language: "go")
        // Python highlights "def" and "pass"; Go highlights neither.
        XCTAssertTrue(hasAnyColor(py), "Python should color tokens")
        XCTAssertNotEqual(coloredTexts(py), coloredTexts(go),
            "different languages should produce different coloring for the same code")
    }

    func testCacheDistinguishesDarkAndLight() {
        // The same code+language with different isDark should be
        // cached separately and may produce different colors.
        let code = "func main() {}"
        let dark = SyntaxHighlight.highlight(code: code, language: "go", isDark: true)
        let light = SyntaxHighlight.highlight(code: code, language: "go", isDark: false)
        // Both should highlight the same tokens.
        XCTAssertEqual(coloredTexts(dark).sorted(), coloredTexts(light).sorted(),
            "dark and light should highlight the same tokens")
        // But they should be independently cached (verified by the
        // fact that both calls return results without crashing and
        // with correct token sets).
        XCTAssertTrue(hasAnyColor(dark))
        XCTAssertTrue(hasAnyColor(light))
    }

    // MARK: - Edge cases

    func testCodeWithNoRecognizedTokensProducesNoColor() {
        // Variable names / identifiers that aren't keywords or types
        // should not be colored.
        let code = "foobar bazqux"
        let result = hl(code, language: "go")
        XCTAssertFalse(hasAnyColor(result),
            "unrecognized identifiers should not be colored")
    }

    func testMultilineCodeHighlightedCorrectly() {
        let code = """
        package main

        import "fmt"

        // Entry point
        func main() {
            fmt.Println("hello")
        }
        """
        let result = hl(code, language: "go")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains("package"), "multi-line: 'package' should be colored")
        XCTAssertTrue(texts.contains("import"), "multi-line: 'import' should be colored")
        XCTAssertTrue(texts.contains("func"), "multi-line: 'func' should be colored")
        XCTAssertTrue(texts.contains(where: { $0.contains("Entry point") }),
            "multi-line: comment should be colored")
        XCTAssertTrue(texts.contains(where: { $0.contains("hello") }),
            "multi-line: string should be colored")
    }

    func testEscapedQuotesInStringHandled() {
        let code = #"var s = "he said \"hello\"""#
        let result = hl(code, language: "go")
        let texts = coloredTexts(result)
        XCTAssertTrue(texts.contains(where: { $0.contains("he said") }),
            "string with escaped quotes should be colored as one run")
    }

    func testPlainTextPreservedExactly() {
        // Regardless of coloring, the full text must be preserved.
        let code = "func main() {\n\treturn 42\n}\n"
        let result = hl(code, language: "go")
        XCTAssertEqual(String(result.characters), code,
            "highlighting must not alter the underlying text")
    }
}
