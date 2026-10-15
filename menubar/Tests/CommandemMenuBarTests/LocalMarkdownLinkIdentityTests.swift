import Foundation
import XCTest
@testable import CommandemMenuBar

/// Pure handler/Markdown identity controls. No NSApplication, NSWorkspace,
/// window, URL opener, filesystem fixture, provider, or preference access.
/// Root must run this XCTest selector serially; table order is explicit.
/// Passing these controls says nothing about a rendered physical click.
final class LocalMarkdownLinkIdentityTests: XCTestCase {
    private struct PathCase {
        let id: String
        let expected: String
    }

    /// Expected filename identity is a literal string, independently authored;
    /// no call to localPath, percent decoding, or route logic derives it.
    private static let healthy: [PathCase] = [
        .init(id: "ordinary", expected: "/fixture/links/report.md"),
        .init(id: "space", expected: "/fixture/local links/report name.md"),
        .init(id: "unicode", expected: "/fixture/links/café 東京.md"),
        .init(id: "hash-and-query", expected: "/fixture/links/report #1 ?.md"),
        .init(id: "plus", expected: "/fixture/links/report+name.md"),
    ]

    private static let literalPercent: [PathCase] = [
        .init(id: "literal-percent20", expected: "/fixture/links/report%20name.md"),
        .init(id: "literal-percent2F", expected: "/fixture/links/report%2Fname.md"),
        .init(id: "literal-percent25", expected: "/fixture/links/report%25name.md"),
        .init(id: "literal-percent252F", expected: "/fixture/links/report%252Fname.md"),
        .init(id: "nested-percent25252F", expected: "/fixture/links/report%25252Fname.md"),
        .init(id: "directory-percent2F", expected: "/fixture/literal%2Fdirectory/report.md"),
        .init(id: "mixed-space-unicode-percent", expected: "/fixture/local links/café%20東京%25.md"),
        .init(id: "lowercase-percent2f", expected: "/fixture/links/report%2fname.md"),
        .init(id: "literal-dot-dot-directory", expected: "/fixture/%2e%2e/report.md"),
        .init(id: "nested-dot-dot-directory", expected: "/fixture/%252e%252e/report.md"),
        .init(id: "literal-percent23-percent3F", expected: "/fixture/links/report%23part%3Fquery.md"),
    ]

    private func absoluteDestination(_ item: PathCase,
                                     file: StaticString = #filePath,
                                     line: UInt = #line) throws -> String {
        // Genuine Foundation local URL construction escapes literal percent
        // characters. percentEncodedPath supplies the Markdown transport form;
        // expected identity remains the independent literal string above.
        let local = URL(fileURLWithPath: item.expected)
        let components = try XCTUnwrap(URLComponents(url: local,
            resolvingAgainstBaseURL: false), "Foundation fixture URL components", file: file, line: line)
        let encoded = components.percentEncodedPath
        XCTAssertTrue(encoded.hasPrefix("/"), file: file, line: line)
        XCTAssertFalse(encoded.hasPrefix("//"), file: file, line: line)
        return encoded
    }

    private func requireExactRoute(_ target: URL, item: PathCase, form: String,
                                   file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertEqual(FileLinkOpen.localPath(fromMarkdownURL: target), item.expected,
            "\(item.id) / \(form): preserve the literal local filename", file: file, line: line)
        var callbacks: [String] = []
        let handled = FileLinkOpen.routeMarkdownURL(target) { callbacks.append($0) }
        XCTAssertTrue(handled, "\(item.id) / \(form): admitted local handler", file: file, line: line)
        XCTAssertEqual(callbacks, [item.expected],
            "\(item.id) / \(form): exact filename dispatched once", file: file, line: line)
        print("LOCAL_LINK_IDENTITY case=\(item.id) form=\(form) callback_count=\(callbacks.count)")
    }

    private func requireRenderedRoute(_ target: String, item: PathCase, form: String,
                                      file: StaticString = #filePath, line: UInt = #line) {
        let source = "[Fixture local identity](<\(target)>)"
        let rendered = MarkdownText.inlineMarkdown(source)
        let links = rendered.runs.compactMap(\.link)
        XCTAssertEqual(links.count, 1,
            "\(item.id) / \(form): actual production Markdown must expose exactly one URL run",
            file: file, line: line)
        guard links.count == 1 else { return }
        requireExactRoute(links[0], item: item, form: form, file: file, line: line)
    }

    func testHealthyFoundationLocalURLIdentity() throws {
        for item in Self.healthy {
            requireExactRoute(URL(fileURLWithPath: item.expected), item: item, form: "foundation-file")
            let target = try XCTUnwrap(URL(string: try absoluteDestination(item)))
            requireExactRoute(target, item: item, form: "foundation-absolute")
        }
    }

    func testLiteralPercentFoundationFileURLIdentity() {
        for item in Self.literalPercent {
            requireExactRoute(URL(fileURLWithPath: item.expected), item: item, form: "foundation-file")
        }
    }

    func testLiteralPercentFoundationAbsoluteURLIdentity() throws {
        for item in Self.literalPercent {
            let target = try XCTUnwrap(URL(string: try absoluteDestination(item)))
            XCTAssertNil(target.scheme, "The absolute Markdown transport fixture is genuinely schemeless")
            requireExactRoute(target, item: item, form: "foundation-absolute")
        }
    }

    func testHealthyRenderedMarkdownIdentity() throws {
        for item in Self.healthy {
            requireRenderedRoute(try absoluteDestination(item), item: item, form: "markdown-absolute")
            requireRenderedRoute(URL(fileURLWithPath: item.expected).absoluteString,
                                 item: item, form: "markdown-file")
        }
    }

    func testLiteralPercentRenderedMarkdownIdentity() throws {
        for item in Self.literalPercent {
            requireRenderedRoute(try absoluteDestination(item), item: item, form: "markdown-absolute")
            requireRenderedRoute(URL(fileURLWithPath: item.expected).absoluteString,
                                 item: item, form: "markdown-file")
        }
    }

    func testExternalAndRelativeOppositesRemainUnrouted() throws {
        let targets: [(String, String)] = [
            ("http", "http://example.invalid/fixture/report%2520name.md"),
            ("https", "https://example.invalid/fixture/report%252Fname.md"),
            ("custom", "fixture-custom://open/fixture/report%2525.md"),
            ("commandem", "commandem://roadmap/fixture/520"),
            ("relative", "relative/report%2520name.md"),
            ("remote-file", "file://remote.invalid/fixture/report%252Fname.md"),
        ]
        for (name, raw) in targets {
            let target = try XCTUnwrap(URL(string: raw))
            XCTAssertNil(FileLinkOpen.localPath(fromMarkdownURL: target), name)
            var callbacks: [String] = []
            XCTAssertFalse(FileLinkOpen.routeMarkdownURL(target) { callbacks.append($0) }, name)
            XCTAssertTrue(callbacks.isEmpty, "\(name): refusal cannot invoke local action")

            let rendered = MarkdownText.inlineMarkdown("[Fixture opposite](<\(raw)>)")
            let links = rendered.runs.compactMap(\.link)
            XCTAssertEqual(links.count, 1, "\(name): opposite must be delivered through real Markdown parser")
            guard links.count == 1 else { continue }
            XCTAssertNil(FileLinkOpen.localPath(fromMarkdownURL: links[0]), name)
            XCTAssertFalse(FileLinkOpen.routeMarkdownURL(links[0]) { callbacks.append($0) }, name)
            XCTAssertTrue(callbacks.isEmpty, "\(name): rendered opposite cannot invoke local action")
            print("LOCAL_LINK_IDENTITY opposite=\(name) callback_count=\(callbacks.count)")
        }
    }

    func testOrdinaryDotSegmentNormalizationIsPreserved() throws {
        let expected = PathCase(id: "dot-normalization", expected: "/fixture/links/report.md")
        let raw = "/fixture/links/nested/../report.md"
        requireExactRoute(try XCTUnwrap(URL(string: raw)), item: expected, form: "foundation-absolute")
        requireRenderedRoute(raw, item: expected, form: "markdown-absolute")
    }

    /// Supplemental parity criteria, authored before its separate baseline.
    /// Literal expected paths come from URL component boundaries and ordinary
    /// file-base resolution; no old implementation is used as an oracle.
    func testExistingEncodedPathEdgeParityIsPreserved() throws {
        let cases: [(id: String, raw: String, expected: String)] = [
            ("encoded-slash-absolute", "/fixture/links/nested%2Freport.md",
             "/fixture/links/nested/report.md"),
            ("encoded-slash-file", "file:///fixture/links/nested%2Freport.md",
             "/fixture/links/nested/report.md"),
            ("localhost-file", "file://localhost/fixture/links/report%20name.md",
             "/fixture/links/report name.md"),
            ("query-and-fragment", "/fixture/links/report.md?ignored=value#ignored",
             "/fixture/links/report.md"),
            ("literal-semicolon", "/fixture/links/report;v=1.md",
             "/fixture/links/report;v=1.md"),
            ("encoded-semicolon", "file:///fixture/links/report%3Bv=1.md",
             "/fixture/links/report;v=1.md"),
            ("trailing-directory-slash", "/fixture/links/folder/",
             "/fixture/links/folder"),
        ]
        for item in cases {
            let target = try XCTUnwrap(URL(string: item.raw), item.id)
            requireExactRoute(target,
                item: PathCase(id: item.id, expected: item.expected),
                form: "foundation-edge-parity")
        }

        // The input really retains a file base URL. Its independently written
        // absolute representation verifies fixture construction; route receives
        // the original based URL, not that absoluteURL or its decoded path.
        let base = URL(fileURLWithPath: "/fixture/base", isDirectory: true)
        let relative = try XCTUnwrap(URL(string: "nested/report%20name.md", relativeTo: base))
        XCTAssertEqual(relative.baseURL, base)
        XCTAssertEqual(relative.relativeString, "nested/report%20name.md")
        XCTAssertEqual(relative.absoluteURL.absoluteString,
                       "file:///fixture/base/nested/report%20name.md")
        requireExactRoute(relative,
            item: PathCase(id: "file-base-relative", expected: "/fixture/base/nested/report name.md"),
            form: "foundation-based-edge-parity")
    }
}
