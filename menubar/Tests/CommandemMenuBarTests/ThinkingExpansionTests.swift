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

    func testExpansionIsMessageScopedAndClearlyLabelled() {
        let first = thinking(String(repeating: "first step ", count: 90) + "FIRST-END")
        let second = thinking(String(repeating: "second step ", count: 90) + "SECOND-END")
        let document = render([first, second], expanded: [first.id])
        XCTAssertTrue(document.string.contains("FIRST-END"))
        XCTAssertFalse(document.string.contains("SECOND-END"))
        XCTAssertTrue(document.string.contains("Show full thinking"))
        XCTAssertTrue(document.string.contains("Collapse thinking"))
        XCTAssertEqual(messageLinks(document).compactMap { TranscriptDoc.parseLink($0.0)?.action }, ["fold", "fold"])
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
