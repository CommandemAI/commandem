import Foundation
import XCTest

// Copy rules for user-facing strings in ios/Sources. Each test failed on the
// tree it was written against (five em-dashes, one stale screen name).
final class SourceCopyLintTests: XCTestCase {
    func testNoEmDashInAnyStringLiteral() throws {
        var hits: [String] = []
        for (name, text) in try IOSSourceTree.swiftSources() {
            for literal in SwiftStringLiterals.scan(text) where literal.text.contains("\u{2014}") {
                hits.append("\(name):\(literal.line): \(literal.text)")
            }
        }
        XCTAssertEqual(hits, [], "em-dashes are not allowed in user-facing strings")
    }

    func testScannerSeesLiteralsAndSkipsComments() {
        let source = """
        // comment with \u{2014} dash
        let a = "plain" // trailing \u{2014} comment
        let b = "has \u{2014} dash"
        let c = "escaped \\" quote \u{2014} still inside"
        /* block \u{2014} comment */ let d = "url http://x//y"
        let e = \"\"\"
            multi \u{2014} line
            \"\"\"
        """
        let dashed = SwiftStringLiterals.scan(source).filter { $0.text.contains("\u{2014}") }
        XCTAssertEqual(dashed.map(\.line), [3, 4, 7])
        XCTAssertTrue(SwiftStringLiterals.scan(source).contains { $0.text == "url http://x//y" })
    }

    func testSetupCopyDoesNotNameTheRemovedHomeScreen() throws {
        let hits = try IOSSourceTree.swiftSources().flatMap { name, text in
            SwiftStringLiterals.scan(text).filter { $0.text.contains("Commandem Home") }
                .map { "\(name):\($0.line)" }
        }
        XCTAssertEqual(hits, [], "Home was merged into Bridge; the phone must not send people to it")
    }

    // Raw error text never reaches a user-facing string. localizedDescription,
    // String(describing: error) and "\(error)" interpolation read like
    // "The operation couldn't be completed. (NSURLErrorDomain error -1004.)";
    // route through MobileReadFailure. Log-only lines are exempt.
    func testNoRawErrorTextInAnySource() throws {
        let logMarkers = ["NSLog", "os_log", "print(", "mobileChatLog", "logger.", "Logger"]
        let patterns = [".localizedDescription", "String(describing: error", "String(describing: err",
                        "\\(error)", "\\(err)", "\\(e)", "\\(error.", "\\(error as"]
        var offenders: [String] = []
        for source in try IOSSourceTree.swiftSources() where source.name != "MobileReadFailure.swift" {
            for (n, raw) in source.text.split(separator: "\n", omittingEmptySubsequences: false).enumerated() {
                let line = raw.trimmingCharacters(in: .whitespaces)
                if line.hasPrefix("//") || logMarkers.contains(where: { line.contains($0) }) { continue }
                if patterns.contains(where: { line.contains($0) }) { offenders.append("\(source.name):\(n + 1)") }
            }
        }
        XCTAssertEqual(offenders, [], "raw error text must go through MobileReadFailure")
    }
}

/// A small Swift lexer: yields each string literal's content with its line,
/// ignoring line and block comments. Enough for copy lints; it does not
/// expand interpolation or raw-string delimiters.
enum SwiftStringLiterals {
    struct Literal {
        let line: Int
        let text: String
    }

    static func scan(_ source: String) -> [Literal] {
        var out: [Literal] = []
        let chars = Array(source)
        var index = 0
        var line = 1
        func peek(_ offset: Int) -> Character? {
            index + offset < chars.count ? chars[index + offset] : nil
        }
        while index < chars.count {
            let ch = chars[index]
            if ch == "\n" { line += 1; index += 1; continue }
            if ch == "/" && peek(1) == "/" {
                while index < chars.count && chars[index] != "\n" { index += 1 }
                continue
            }
            if ch == "/" && peek(1) == "*" {
                index += 2
                while index < chars.count && !(chars[index] == "*" && peek(1) == "/") {
                    if chars[index] == "\n" { line += 1 }
                    index += 1
                }
                index += 2
                continue
            }
            guard ch == "\"" else { index += 1; continue }
            let multiline = peek(1) == "\"" && peek(2) == "\""
            index += multiline ? 3 : 1
            var text = ""
            var literalLine = line
            while index < chars.count {
                let current = chars[index]
                if current == "\\" {
                    text.append(current)
                    if let next = peek(1) { text.append(next) }
                    index += 2
                    continue
                }
                if multiline {
                    if current == "\"" && peek(1) == "\"" && peek(2) == "\"" { index += 3; break }
                    if current == "\n" {
                        // Report each line of a multi-line literal on its own line.
                        if !text.isEmpty { out.append(Literal(line: literalLine, text: text)) }
                        text = ""
                        line += 1
                        literalLine = line
                        index += 1
                        continue
                    }
                } else if current == "\"" || current == "\n" {
                    if current == "\"" { index += 1 }
                    break
                }
                text.append(current)
                index += 1
            }
            if !text.isEmpty || !multiline { out.append(Literal(line: literalLine, text: text)) }
        }
        return out
    }
}
