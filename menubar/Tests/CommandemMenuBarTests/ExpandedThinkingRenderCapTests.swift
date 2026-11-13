import AppKit
import XCTest
@testable import CommandemMenuBar

/// Explicit expansion changes display detail, never the stored reasoning record.
/// A one-megabyte update must not become one unbounded TextKit layout or hash.
@MainActor
final class ExpandedThinkingRenderCapTests: XCTestCase {
    private var style: TranscriptDoc.Style {
        var value = TranscriptDoc.Style(bodySize: 13, designName: "System", agentName: "Codex")
        value.thinkLook = .timeline
        return value
    }

    private func expanded(_ message: CommandemChat.ChatMessage) -> NSAttributedString {
        TranscriptDoc.thinkRunFragment([message], head: message.id, open: true,
                                      expanded: [message.id], style: style)
    }

    func testExpandedOneMegabyteStepHasABoundedDisplayAndRetainsItsSource() {
        let source = "EXPANDED-BEGIN " + String(repeating: "x", count: 1_048_576) + " EXPANDED-END"
        let message = CommandemChat.ChatMessage(role: "thinking", text: source)
        let fragment = expanded(message)
        XCTAssertTrue(fragment.string.contains("EXPANDED-BEGIN"))
        XCTAssertLessThanOrEqual(fragment.length, NoteLookCaps.thinkScanChars + 512,
                                 "explicit expansion must retain a finite one-pass TextKit budget")
        XCTAssertFalse(fragment.string.contains("EXPANDED-END"))
        XCTAssertTrue(fragment.string.contains("more text not shown"),
                      "a display cap must be named rather than silently hiding stored text")
        XCTAssertEqual(message.text, source)
    }

    func testManyShortExpandedLinesAlsoStayWithinTheDisplayBudget() {
        let source = "FIRST-LINE\n" + String(repeating: "reasoning line\n", count: 80_000) + "LAST-LINE"
        let message = CommandemChat.ChatMessage(role: "thinking", text: source)
        let fragment = expanded(message)
        XCTAssertTrue(fragment.string.contains("FIRST-LINE"))
        XCTAssertLessThanOrEqual(fragment.length, NoteLookCaps.thinkScanChars + 512)
        XCTAssertFalse(fragment.string.contains("LAST-LINE"))
        XCTAssertEqual(message.text, source)
    }

    func testExpandedUnicodeAndLongCombiningSequencesHaveABoundedUTF16Display() {
        let sources = [
            String(repeating: "👩🏽‍💻", count: 70_000) + "UNICODE-END",
            "e" + String(repeating: "\u{0301}", count: 600_000) + "COMBINING-END",
        ]
        for source in sources {
            let message = CommandemChat.ChatMessage(role: "thinking", text: source)
            let fragment = expanded(message)
            XCTAssertGreaterThan(source.utf8.count, 1_000_000)
            XCTAssertLessThanOrEqual(fragment.length, NoteLookCaps.thinkScanChars + 512,
                                     "a UTF-8 scanner budget must also bound TextKit's UTF-16 input")
            XCTAssertTrue(fragment.string.contains("more text not shown"))
            XCTAssertFalse(fragment.string.contains("UNICODE-END"))
            XCTAssertFalse(fragment.string.contains("COMBINING-END"))
            XCTAssertEqual(message.text, source)
        }
    }

    func testThinkingScanWindowIsByteBoundedAndNeverSplitsAUnicodeScalar() {
        let source = String(repeating: "a\u{0301}🙂", count: 40_000)
        let message = CommandemChat.ChatMessage(role: "thinking", text: source)
        for fromEnd in [false, true] {
            let scanned = TranscriptDoc.thinkingScanSource(message, fromEnd: fromEnd)
            XCTAssertTrue(scanned.clipped)
            XCTAssertLessThanOrEqual(scanned.source.utf8.count, NoteLookCaps.thinkScanChars)
            XCTAssertFalse(scanned.source.contains("\u{FFFD}"), "display clipping must preserve valid Unicode scalars")
            let bytes = Array(scanned.source.utf8)
            let expected = fromEnd ? Array(source.utf8.suffix(bytes.count)) : Array(source.utf8.prefix(bytes.count))
            XCTAssertEqual(bytes, expected, "the bounded scan must remain an exact source window")
        }
    }

    func testAnExpandedStepBelowTheBudgetStillShowsItsWholeStoredUpdate() {
        let source = "FIRST-THOUGHT " + String(repeating: "reasoning step ", count: 800) + "FINAL-THOUGHT"
        let message = CommandemChat.ChatMessage(role: "thinking", text: source)
        let fragment = expanded(message)
        XCTAssertLessThan(source.count, NoteLookCaps.thinkScanChars)
        XCTAssertTrue(fragment.string.contains("FIRST-THOUGHT"))
        XCTAssertTrue(fragment.string.contains("FINAL-THOUGHT"))
        XCTAssertFalse(fragment.string.contains("more text not shown"))
        XCTAssertTrue(fragment.string.contains("Show less"))
        XCTAssertEqual(message.text, source)
    }

    func testExpandedTailKeyReadsOnlyItsBoundedDisplayedSource() {
        let priorMemo = TranscriptDoc.stepLinesMemoEnabled
        defer { TranscriptDoc.stepLinesMemoEnabled = priorMemo }
        TranscriptDoc.stepLinesMemoEnabled = true
        let source = String(repeating: "a", count: 1_048_576)
        let original = CommandemChat.ChatMessage(role: "thinking", text: source)
        var hiddenEdit = original
        hiddenEdit.text = String(source.prefix(100_000)) + "b" + String(source.dropFirst(100_001))
        let beforeScans = TranscriptDoc.stepScansForTesting
        let originalFragment = expanded(original)
        XCTAssertEqual(TranscriptDoc.stepScansForTesting, beforeScans + 1)
        let hiddenFragment = expanded(hiddenEdit)
        XCTAssertEqual(TranscriptDoc.stepScansForTesting, beforeScans + 1,
                       "an unchanged bounded expanded source must reuse its settled-step memo")
        XCTAssertEqual(originalFragment.string, hiddenFragment.string,
                       "an edit outside the display budget cannot change drawn text")
        let key = TranscriptFragmentHost.key([original], style: style,
                                             expanded: [original.id], expandedRuns: [original.id])
        XCTAssertEqual(key, TranscriptFragmentHost.key([hiddenEdit], style: style,
                                                        expanded: [original.id], expandedRuns: [original.id]),
                       "do not hash the megabyte outside an expanded step's display budget")
        var visibleEdit = original
        visibleEdit.text = String(source.prefix(500)) + "b" + String(source.dropFirst(501))
        XCTAssertNotEqual(originalFragment.string, expanded(visibleEdit).string,
                          "the memo must not hide a same-size edit inside displayed source")
        XCTAssertEqual(TranscriptDoc.stepScansForTesting, beforeScans + 2)
        XCTAssertNotEqual(key, TranscriptFragmentHost.key([visibleEdit], style: style,
                                                           expanded: [original.id], expandedRuns: [original.id]),
                          "a changed displayed character must invalidate the fragment")
    }
    func testLegacyExpandedThinkingKeyStillIncludesItsWholeDisplayedSource() {
        let source = String(repeating: "a", count: 200_000)
        let original = CommandemChat.ChatMessage(role: "thinking", text: source)
        var edited = original
        edited.text = String(source.prefix(100_000)) + "b" + String(source.dropFirst(100_001))
        var legacy = style
        legacy.thinkLook = .today
        XCTAssertNotEqual(TranscriptFragmentHost.key([original], style: legacy,
                                                     expanded: [original.id], expandedRuns: [original.id]),
                          TranscriptFragmentHost.key([edited], style: legacy,
                                                     expanded: [original.id], expandedRuns: [original.id]),
                          "the legacy full-source row must not reuse the bounded timeline key")
    }

}
