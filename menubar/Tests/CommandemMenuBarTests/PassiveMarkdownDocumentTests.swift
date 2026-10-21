import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class PassiveMarkdownDocumentTests: XCTestCase {
    private func assertPassive(_ text: NSAttributedString, file: StaticString = #filePath, line: UInt = #line) {
        text.enumerateAttributes(in: NSRange(location: 0, length: text.length)) { attributes, _, _ in
            XCTAssertNil(attributes[.link], file: file, line: line)
            XCTAssertNil(attributes[.attachment], file: file, line: line)
        }
        XCTAssertLessThanOrEqual(text.length, DisplaySlice.cap, file: file, line: line)
    }

    func testHeadingAndEmphasisBecomeNativeFontsWithoutActiveAttributes() {
        let result = PassiveMarkdownDocument.render("# Heading\n\n**strong** and *emphasis*")
        XCTAssertEqual(result.attributed.string, "Heading\n\nstrong and emphasis")
        let text = result.attributed.string as NSString
        let heading = result.attributed.attribute(.font, at: 0, effectiveRange: nil) as? NSFont
        let strong = result.attributed.attribute(.font, at: text.range(of: "strong").location, effectiveRange: nil) as? NSFont
        let emphasis = result.attributed.attribute(.font, at: text.range(of: "emphasis").location, effectiveRange: nil) as? NSFont
        XCTAssertEqual(heading?.pointSize, 22)
        XCTAssertTrue(strong?.fontDescriptor.symbolicTraits.contains(.bold) == true)
        XCTAssertTrue(emphasis?.fontDescriptor.symbolicTraits.contains(.italic) == true)
        XCTAssertEqual(result.hiddenCharacters, 0)
        assertPassive(result.attributed)
    }

    func testLinksKeepLabelsAndDestinationsIncludingDangerousSchemesAsText() {
        let source = "[web](https://example.invalid/page) [local](file:///synthetic/never-read) [script](javascript:sentinel) [custom](commandem:sentinel)"
        let result = PassiveMarkdownDocument.render(source)
        XCTAssertEqual(result.attributed.string,
                       "web (https://example.invalid/page) local (file:///synthetic/never-read) script (javascript:sentinel) custom (commandem:sentinel)")
        assertPassive(result.attributed)
    }

    func testInlineStandaloneAndReferenceImagesRenderOnlyAltText() {
        let source = """
        ![standalone](https://example.invalid/never-fetch.png)

        before ![local](/synthetic/never-read.png) and ![relative](../never-read.png) after

        ![reference][picture]

        [picture]: https://example.invalid/reference.png
        """
        let result = PassiveMarkdownDocument.render(source)
        XCTAssertTrue(result.attributed.string.hasPrefix("standalone\n\nbefore local and relative after"))
        XCTAssertTrue(result.attributed.string.contains("\n\nreference\n\n"))
        XCTAssertFalse(result.attributed.string.contains("never-fetch"))
        XCTAssertFalse(result.attributed.string.contains("never-read"))
        // Reference definitions stay visibly literal; they never become loads.
        XCTAssertTrue(result.attributed.string.contains("[picture]: https://example.invalid/reference.png"))
        assertPassive(result.attributed)
        XCTAssertEqual(PassiveMarkdownDocument.render("![one](one.png) ![two](two.png)").attributed.string,
                       "one two")
    }

    func testRawHTMLAndMDXRemainVisibleLiteralSource() {
        let source = "<script src=\"https://example.invalid/never-fetch.js\">sentinel()</script>\n<Component value={dangerousCall()} />\n<img src=\"file:///synthetic/never-read\">"
        let result = PassiveMarkdownDocument.render(source)
        XCTAssertEqual(result.attributed.string, source)
        assertPassive(result.attributed)
        let block = "<div>\n# literal heading\n\n**literal emphasis**\n</div>"
        XCTAssertEqual(PassiveMarkdownDocument.render(block).attributed.string, block)
        XCTAssertEqual(PassiveMarkdownDocument.render("{a * b * c}").attributed.string, "{a * b * c}")
    }

    func testCodeIsLiteralEvenWhenItContainsImageLinksHTMLAndOptions() {
        let code = "![alt](https://example.invalid/never-fetch) [label](commandem:never-run) <script>sentinel()</script> **literal**"
        let fenced = PassiveMarkdownDocument.render("```html\n" + code + "\n```")
        XCTAssertEqual(fenced.attributed.string, code)
        let inline = PassiveMarkdownDocument.render("before `" + code + "` after")
        XCTAssertEqual(inline.attributed.string, "before " + code + " after")
        let font = inline.attributed.attribute(.font, at: 7, effectiveRange: nil) as? NSFont
        XCTAssertTrue(font?.isFixedPitch == true)
        assertPassive(fenced.attributed)
        assertPassive(inline.attributed)
    }

    func testReferenceLinksIncludeResolvedDestinationsAndKeepUnknownFormsLiteral() {
        let source = "[label][key] [key][] [key] [unknown][absent]\n\n[key]: https://example.invalid/destination"
        let result = PassiveMarkdownDocument.render(source)
        XCTAssertTrue(result.attributed.string.hasPrefix(
            "label (https://example.invalid/destination) key (https://example.invalid/destination) key (https://example.invalid/destination) [unknown][absent]"))
        assertPassive(result.attributed)
    }

    func testMalformedDelimitersAndEscapedSyntaxRemainReadable() {
        for source in ["[broken](", "![broken](/missing", "`unterminated", "[unclosed", "![unclosed"] {
            let result = PassiveMarkdownDocument.render(source)
            XCTAssertEqual(result.attributed.string, source)
            assertPassive(result.attributed)
        }
        XCTAssertEqual(PassiveMarkdownDocument.render("\\[literal\\] and \\*stars\\*").attributed.string,
                       "[literal] and *stars*")
    }

    func testBalancedDestinationsAndAngleWrappedURLsArePassive() {
        let result = PassiveMarkdownDocument.render("[nested](docs/topic(one).md) [angle](<https://example.invalid/a> \"title\")")
        XCTAssertEqual(result.attributed.string, "nested (docs/topic(one).md) angle (https://example.invalid/a)")
        assertPassive(result.attributed)
    }

    func testListsTablesAndQuotesKeepContentInOneBoundedDocument() {
        let result = PassiveMarkdownDocument.render("- first\n- second\n\n> quote\n\n| Name | Value |\n| --- | --- |\n| item | [link](target.md) |")
        XCTAssertTrue(result.attributed.string.contains("• first\n• second"))
        XCTAssertTrue(result.attributed.string.contains("│ quote"))
        XCTAssertTrue(result.attributed.string.contains("Name\tValue\nitem\tlink (target.md)"))
        assertPassive(result.attributed)
    }

    func testInputCapExcludesTheTailBeforeReferenceResolution() {
        let source = "[label][late]\n" + String(repeating: "x", count: DisplaySlice.cap) + "\n[late]: https://example.invalid/must-not-be-parsed"
        let slice = DisplaySlice.head(source)
        let result = PassiveMarkdownDocument.render(source)
        XCTAssertEqual(result.attributed.string, String(slice.shown))
        XCTAssertEqual(result.hiddenCharacters, slice.hidden)
        XCTAssertFalse(result.attributed.string.contains("must-not-be-parsed"))
        assertPassive(result.attributed)
    }

    func testReferenceExpansionCannotExceedTheOutputBudget() {
        let target = String(repeating: "x", count: 12_000)
        let source = String(repeating: "[label][r] ", count: 100) + "\n\n[r]: https://example.invalid/" + target
        let result = PassiveMarkdownDocument.render(source)
        XCTAssertTrue(result.attributed.string.hasPrefix("label (https://example.invalid/"))
        XCTAssertGreaterThan(result.hiddenCharacters, 0)
        assertPassive(result.attributed)
    }

    func testUnicodeIsNotSplitAndHugeSingleGraphemesCannotDefeatPhysicalBudget() {
        let unicode = "🙂 e\u{301} 日本語"
        XCTAssertEqual(PassiveMarkdownDocument.render(unicode).attributed.string, unicode)
        let emoji = PassiveMarkdownDocument.render(String(repeating: "🙂", count: DisplaySlice.cap))
        XCTAssertEqual(emoji.attributed.string.count, DisplaySlice.cap / 2)
        XCTAssertEqual(emoji.hiddenCharacters, DisplaySlice.cap / 2)
        XCTAssertFalse(emoji.attributed.string.unicodeScalars.contains { $0.value == 0xFFFD })
        assertPassive(emoji.attributed)
        let combining = "e" + String(repeating: "\u{301}", count: DisplaySlice.cap * 2)
        let result = PassiveMarkdownDocument.render(combining)
        XCTAssertEqual(result.attributed.string, "")
        XCTAssertEqual(result.hiddenCharacters, 1)
        assertPassive(result.attributed)
    }

    func testAdversarialOpenersFallBackToBoundedLiteralText() {
        let source = String(repeating: "[", count: DisplaySlice.cap)
        let result = PassiveMarkdownDocument.render(source)
        XCTAssertEqual(result.attributed.string, source)
        assertPassive(result.attributed)
    }

    func testPassiveAttributeWitnessDiscriminatesAnActiveSharedInlineLink() {
        // Calibration only: no view is instantiated and no URL is opened.
        // The shared inline parser is intentionally active; this projection
        // must make a different result for the same synthetic source.
        let source = "[sentinel](https://example.invalid/never-open)"
        let shared = MarkdownText.inlineMarkdown(source)
        XCTAssertTrue(shared.runs.contains { $0.link != nil })
        let passive = PassiveMarkdownDocument.render(source)
        XCTAssertEqual(passive.attributed.string, "sentinel (https://example.invalid/never-open)")
        assertPassive(passive.attributed)
    }
func testBackslashesBeforeOrdinaryLettersRemainLiteralWhilePunctuationEscapesWork() {
    for source in ["\\q", "C:\\docs", "C:\\notes\\file.md"] {
        let result = PassiveMarkdownDocument.render(source)
        // Predicted candidate RED: inline consumes every backslash followed
        // by a character, producing q, C:docs, and C:notesfile.md respectively.
        XCTAssertEqual(result.attributed.string, source)
        assertPassive(result.attributed)
    }
    // Healthy opposite: recognized punctuation escapes must still be consumed.
    let escaped = PassiveMarkdownDocument.render("\\*literal\\* and \\[label\\]")
    XCTAssertEqual(escaped.attributed.string, "*literal* and [label]")
    assertPassive(escaped.attributed)
}

    func testMultilineMDXExpressionsAndCommentsKeepMarkdownLookingSourceLiteral() {
    for source in [
        "{/*\n# literal heading\n**literal emphasis**\n*/}",
        "{\n# literal heading\nvalue: **literal emphasis**\n}",
    ] {
        let result = PassiveMarkdownDocument.render(source)
        // Predicted candidate RED: block parsing precedes the inline '{'
        // fallback, removes the heading marker/emphasis, and inserts blank
        // block separators. The original expression/comment must stay visible.
        XCTAssertEqual(result.attributed.string, source)
        assertPassive(result.attributed)
    }
    // Healthy opposite: ordinary Markdown still receives native formatting.
    let markdown = PassiveMarkdownDocument.render("# Heading\n\n**strong**")
    XCTAssertEqual(markdown.attributed.string, "Heading\n\nstrong")
    let heading = markdown.attributed.attribute(.font, at: 0, effectiveRange: nil) as? NSFont
    XCTAssertEqual(heading?.pointSize, 22)
    assertPassive(markdown.attributed)
}

    func testCRLFHTMLBlockAndInlineMDXAreLiteral() {
        let block = "intro\r\n\r\n<div>\r\n# literal heading\r\n</div>"
        XCTAssertEqual(PassiveMarkdownDocument.render(block).attributed.string,
                       "intro\n\n<div>\r\n# literal heading\r\n</div>")
        let inline = "before {value: **literal**} after"
        XCTAssertEqual(PassiveMarkdownDocument.render(inline).attributed.string, inline)
    }

}
