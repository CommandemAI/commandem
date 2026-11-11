import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ThinkingExpansionTests: XCTestCase {
    private let style = TranscriptDoc.Style(bodySize: 13, designName: "System", agentName: "Codex")

    private func thinking(_ text: String) -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: "thinking", text: text)
    }

    private func render(_ messages: [CommandemChat.ChatMessage], expanded: Set<UUID> = []) -> NSAttributedString {
        TranscriptDoc.build(messages, style: style, newMarker: nil,
                            policy: .init(canRetry: false, expanded: expanded, expandedTools: []))
    }

    private func messageLinks(_ document: NSAttributedString) -> [(URL, Int)] {
        var links: [(URL, Int)] = []
        document.enumerateAttribute(.link, in: NSRange(location: 0, length: document.length)) { value, range, _ in
            if let url = value as? URL, TranscriptDoc.parseLink(url) != nil {
                links.append((url, range.location))
            }
        }
        return links
    }

    func testActualThinkingLinkExpandsAndCollapsesEntireStoredUpdate() throws {
        let text = "FIRST-THOUGHT " + String(repeating: "reasoning step ", count: 800) + "FINAL-THOUGHT"
        let message = thinking(text)
        let original = message.text
        var expanded: Set<UUID> = []
        var callbacks: [UUID] = []
        let coordinator = TranscriptDocView.Coordinator()
        coordinator.onToggleFold = { id in
            callbacks.append(id)
            if expanded.contains(id) { expanded.remove(id) }
            else { expanded.insert(id) }
        }
        let view = NSTextView()
        view.delegate = coordinator
        view.textStorage?.setAttributedString(render([message]))
        XCTAssertTrue(view.string.contains("FIRST-THOUGHT"))
        XCTAssertFalse(view.string.contains("FINAL-THOUGHT"))
        let firstLink = try XCTUnwrap(messageLinks(try XCTUnwrap(view.textStorage)).first)
        XCTAssertTrue(coordinator.textView(view, clickedOnLink: firstLink.0, at: firstLink.1))
        XCTAssertEqual(callbacks, [message.id], "a consumed link is not a successful expansion")
        XCTAssertEqual(expanded, [message.id])

        view.textStorage?.setAttributedString(render([message], expanded: expanded))
        XCTAssertTrue(view.string.contains("FIRST-THOUGHT"))
        XCTAssertTrue(view.string.contains("FINAL-THOUGHT"), "explicit expansion must pass the old 6,000-character cap")
        XCTAssertFalse(view.string.contains("more chars"))
        let secondLink = try XCTUnwrap(messageLinks(try XCTUnwrap(view.textStorage)).first)
        XCTAssertTrue(coordinator.textView(view, clickedOnLink: secondLink.0, at: secondLink.1))
        XCTAssertEqual(callbacks, [message.id, message.id])
        XCTAssertTrue(expanded.isEmpty)
        view.textStorage?.setAttributedString(render([message], expanded: expanded))
        XCTAssertFalse(view.string.contains("FINAL-THOUGHT"))
        XCTAssertEqual(message.text, original, "display expansion never edits the stored update")
    }

    func testShortThinkingRendersWholeWithoutADeadExpansionControl() {
        let message = thinking("One complete short update.")
        let document = render([message])
        XCTAssertTrue(document.string.contains(message.text))
        XCTAssertTrue(messageLinks(document).isEmpty)
    }

    /// Codex emits a reasoning summary for only ~5% of its reasoning items
    /// (the rest are encrypted-only, nothing Commandem can show), and across
    /// 12 recent real sessions those summaries measured ~440-550 chars
    /// median, max ~1,670. At the old 280-char cap essentially every real
    /// Codex summary got cut to a preview + "Show full thinking" -- the
    /// reported bug. This fixture sits at the measured median so it is a
    /// realistic Codex thought, not a synthetic edge case.
    func testCodexStyleSummaryRendersWholeWithoutEllipsisOrFoldLink() {
        let summary = """
        I'll start by looking at the failing test to understand what the \
        assertion expects, then trace it back through the handler to see \
        where the mismatch actually originates. The stack trace points at \
        the serializer, but that's probably just where the bad value \
        surfaces rather than where it's produced, so I should check the \
        caller's inputs first before assuming the serializer itself is at \
        fault here. Once I know which side owns the invariant, I can write \
        a narrower fix instead of patching the symptom at the boundary.
        """
        XCTAssertTrue((440...560).contains(summary.count),
                      "fixture should sit at the measured Codex median (~440-550 chars), got \(summary.count)")
        let document = render([thinking(summary)])
        XCTAssertTrue(document.string.contains(summary))
        XCTAssertFalse(document.string.contains("\u{2026}"), "a full-length Codex summary must not show an ellipsis preview")
        XCTAssertTrue(messageLinks(document).isEmpty, "a full-length Codex summary must not show a dead fold link")
    }

    func testExpansionIsMessageScopedAndClearlyLabelled() {
        // Sized comfortably above the fold threshold (each repeated unit is
        // ~11-12 chars; 150 reps clears 1,200 chars even before the
        // "-END" suffix) so this still exercises folding after the cap was
        // raised to fit a real Codex summary whole.
        let first = thinking(String(repeating: "first step ", count: 150) + "FIRST-END")
        let second = thinking(String(repeating: "second step ", count: 150) + "SECOND-END")
        // Separated by a reply: strictly adjacent thinking rows now share one
        // group line (liveThinkingRunHeads); per-row folds are the property here.
        let reply = CommandemChat.ChatMessage(role: "assistant", text: "ok")
        let document = render([first, reply, second], expanded: [first.id])
        XCTAssertTrue(document.string.contains("FIRST-END"))
        XCTAssertFalse(document.string.contains("SECOND-END"))
        XCTAssertTrue(document.string.contains("Show full thinking"))
        XCTAssertTrue(document.string.contains("Collapse thinking"))
        XCTAssertEqual(messageLinks(document).compactMap { TranscriptDoc.parseLink($0.0)?.action }, ["fold", "fold"])
    }

    /// The same message-scoped fold, for rows INSIDE an opened thinking group.
    func testExpansionStaysMessageScopedInsideAnOpenedGroup() {
        let first = thinking(String(repeating: "first step ", count: 150) + "FIRST-END")
        let second = thinking(String(repeating: "second step ", count: 150) + "SECOND-END")
        let document = TranscriptDoc.build([first, second], style: style, newMarker: nil,
            policy: .init(canRetry: false, expanded: [first.id], expandedTools: [], expandedRuns: [first.id]))
        XCTAssertTrue(document.string.contains("FIRST-END"))
        XCTAssertFalse(document.string.contains("SECOND-END"))
        XCTAssertEqual(messageLinks(document).compactMap { TranscriptDoc.parseLink($0.0)?.action },
                       ["toolrun", "fold", "fold"])
    }

    func testToolResultKeepsItsSeparateActionAndRenderCap() {
        var tool = CommandemChat.ChatMessage(role: "tool", text: "", toolID: "fixture-tool", toolName: "Bash")
        tool.toolResult = String(repeating: "x", count: 20_000) + "TOOL-END"
        let document = TranscriptDoc.build([tool], style: style, newMarker: nil,
                                          policy: .init(canRetry: false, expanded: [], expandedTools: [tool.id]))
        XCTAssertFalse(document.string.contains("TOOL-END"))
        XCTAssertTrue(document.string.contains("more chars"))
        XCTAssertEqual(messageLinks(document).compactMap { TranscriptDoc.parseLink($0.0)?.action }, ["tool"])
    }
}
