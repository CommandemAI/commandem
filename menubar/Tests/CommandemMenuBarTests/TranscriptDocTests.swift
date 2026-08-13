import AppKit
import XCTest
@testable import CommandemMenuBar

/// Contract tests for the TextKit settled-transcript surface (phase 146
/// endgame): the document builder is pure + cached, so the parts a wedge or
/// a drift could silently break are pinned here -- fold honored, tool rows
/// one-line, dividers placed by the same logic the row path uses, the doc
/// key stable per content, the split math bounded.
final class TranscriptDocTests: XCTestCase {

    private var style: TranscriptDoc.Style { .init(bodySize: 13, designName: "System") }

    private func msg(_ role: String, _ text: String) -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: role, text: text)
    }

    func testToolRowIsOneLineSummary() {
        var m = CommandemChat.ChatMessage(role: "tool", text: "", toolID: "t1", toolName: "Bash")
        m.toolInput = "go test ./..."
        m.toolResult = "ok"
        let s = TranscriptDoc.fragment(m, style: style).string
        XCTAssertTrue(s.contains("⚙ Bash"))
        XCTAssertTrue(s.contains("✓"))
        XCTAssertLessThanOrEqual(s.filter { $0 == "\n" }.count, 2,
                                 "a settled tool row is a summary line, never the result body")
        XCTAssertFalse(s.contains("ok\n"), "the tool RESULT body must not render in the doc")
    }

    func testDeclinedQuestionIsNeutralNotRed() {
        var m = CommandemChat.ChatMessage(role: "tool", text: "", toolID: "t2",
                                        toolName: "AskUserQuestion")
        m.toolResult = "declined"
        m.toolError = true
        let s = TranscriptDoc.fragment(m, style: style).string
        XCTAssertTrue(s.contains("?"), "declined question renders neutral (parity with toolRow)")
    }

    func testFoldContractHonored() {
        let long = String(repeating: "line of content\n", count: 400)
        let s = TranscriptDoc.fragment(msg("assistant", long), style: style).string
        XCTAssertTrue(s.contains("… folded"), "over-fold content names its elision")
        XCTAssertLessThan(s.count, long.count, "the doc renders the folded preview, not the full text")
    }

    func testRoleHeadersPresent() {
        XCTAssertTrue(TranscriptDoc.fragment(msg("user", "hi"), style: style).string.hasPrefix("You"))
        XCTAssertTrue(TranscriptDoc.fragment(msg("assistant", "yo"), style: style).string.hasPrefix("Claude"))
    }

    func testNewDividerPlacedByMarker() {
        var a = msg("user", "old")
        a.timestamp = Date(timeIntervalSince1970: 100)
        var b = msg("assistant", "new")
        b.timestamp = Date(timeIntervalSince1970: 200)
        let doc = TranscriptDoc.build([a, b], style: style,
                                      newMarker: Date(timeIntervalSince1970: 150)).string
        XCTAssertTrue(doc.contains("New"), "the marker between the two messages renders a New divider")
        let noMarker = TranscriptDoc.build([a, b], style: style, newMarker: nil).string
        XCTAssertFalse(noMarker.contains("── New ──"))
    }

    func testResumedSeamRendersInsideDoc() {
        var a = msg("user", "old"); a.historical = true
        let b = msg("assistant", "live")
        let doc = TranscriptDoc.build([a, b], style: style, newMarker: nil).string
        XCTAssertTrue(doc.contains("resumed session"))
    }

    func testDocKeyStableAndContentSensitive() {
        let a = [msg("user", "one"), msg("assistant", "two")]
        let k1 = TranscriptDoc.docKey(a, style: style, newMarker: nil)
        let k2 = TranscriptDoc.docKey(a, style: style, newMarker: nil)
        XCTAssertEqual(k1, k2, "identical content must not rebuild the storage")
        var grown = a
        var t = grown[1]; t.text += " more"; grown[1] = t
        XCTAssertNotEqual(k1, TranscriptDoc.docKey(grown, style: style, newMarker: nil))
        var toolDone = a
        var m = CommandemChat.ChatMessage(role: "tool", text: "", toolID: "t", toolName: "Bash")
        toolDone.append(m)
        let k3 = TranscriptDoc.docKey(toolDone, style: style, newMarker: nil)
        m.toolResult = "landed"
        toolDone[toolDone.count - 1] = m
        XCTAssertNotEqual(k3, TranscriptDoc.docKey(toolDone, style: style, newMarker: nil),
                          "a tool result landing must rebuild the doc")
    }

    func testResolveInlineMapsIntentsToConcreteFonts() {
        let a = MarkdownText.inlineMarkdown("plain **bold** and `code`")
        let out = TranscriptDoc.resolveInline(a, base: NSFont.systemFont(ofSize: 13))
        var sawBold = false, sawMono = false
        out.enumerateAttribute(.font, in: NSRange(location: 0, length: out.length)) { v, _, _ in
            guard let f = v as? NSFont else { return }
            if NSFontManager.shared.traits(of: f).contains(.boldFontMask) { sawBold = true }
            if f.fontDescriptor.symbolicTraits.contains(.monoSpace) { sawMono = true }
        }
        XCTAssertTrue(sawBold, "strong intent must resolve to a bold NSFont (TextKit renders no intents)")
        XCTAssertTrue(sawMono, "code intent must resolve to a mono NSFont")
    }

    func testMarkdownTableRendersAsMonoGrid() {
        let text = """
        | file | status |
        | --- | --- |
        | a.swift | done |
        """
        let out = NSMutableAttributedString()
        TranscriptDoc.appendMarkdown(text, into: out, style: style)
        XCTAssertTrue(out.string.contains("a.swift"), "table content renders")
        XCTAssertTrue(out.string.contains("----"),
                      "the mono grid's header rule is present")
    }

    func testCodeBlockGetsSyntaxColorRuns() {
        let out = NSMutableAttributedString()
        TranscriptDoc.appendMarkdown("```swift\nlet x = 1\n```", into: out, style: style)
        var colors = Set<NSColor>()
        out.enumerateAttribute(.foregroundColor, in: NSRange(location: 0, length: out.length)) { v, _, _ in
            if let c = v as? NSColor { colors.insert(c) }
        }
        XCTAssertGreaterThan(colors.count, 1, "syntax coloring survives into the doc")
        XCTAssertTrue(out.string.contains("SWIFT"), "the language label renders")
    }

    func testSettledSplitMath() {
        let few = (0..<4).map { _ in msg("user", "hi") }
        XCTAssertEqual(ChatTranscriptView.settledSplit(few), 0,
                       "short transcripts stay fully SwiftUI (all affordances)")
        let many = (0..<20).map { _ in msg("user", "hi") }
        XCTAssertEqual(ChatTranscriptView.settledSplit(many),
                       20 - ChatTranscriptView.liveTailCount)
    }
}
