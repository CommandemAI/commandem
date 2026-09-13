import XCTest
@testable import CommandemMenuBar

/// Collapsed tool-call runs (owner 2026-09-13: "condense blocks of them into
/// a collapsed message") + thinking rows kept in history.
final class TranscriptToolRunTests: XCTestCase {
    private func tool(_ name: String = "Bash") -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: "tool", text: "", toolID: UUID().uuidString,
                                  toolName: name, toolInput: "x", filePath: "")
    }
    private func msg(_ role: String, _ text: String) -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: role, text: text)
    }
    private var style: TranscriptDoc.Style { .init(bodySize: 13, designName: "System") }

    func testRunsAtThresholdFoldBelowThresholdDoNot() {
        let long = [msg("user", "hi")] + (0..<5).map { _ in tool() } + [msg("assistant", "done")]
        let heads = TranscriptDoc.toolRunHeads(long)
        XCTAssertEqual(heads.count, 5, "all five rows belong to the run")
        XCTAssertEqual(Set(heads.values), [long[1].id], "keyed by the head row")
        let short = [msg("user", "hi")] + (0..<3).map { _ in tool() } + [msg("assistant", "done")]
        XCTAssertTrue(TranscriptDoc.toolRunHeads(short).isEmpty,
                      "three tool calls are signal, not noise")
    }

    func testFoldedRunRendersOneSummaryLineAndExpands() {
        let run = (0..<4).map { _ in tool() } + [tool("Read")]
        let messages = [msg("user", "go")] + run + [msg("assistant", "ok")]
        let folded = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                         policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(folded.string.contains("5 tool calls"), "one summary line")
        XCTAssertTrue(folded.string.contains("Bash \u{00D7}4"), "per-tool counts")
        XCTAssertEqual(folded.string.components(separatedBy: "\u{2699}").count - 1, 1,
                       "folded: exactly one gear glyph, not one per row")
        let open = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                       policy: .init(canRetry: false, expanded: [], expandedTools: [],
                                                     expandedRuns: [run[0].id]))
        XCTAssertGreaterThan(open.string.components(separatedBy: "\u{2699}").count - 1, 4,
                             "expanded: the individual rows render")
    }

    func testThinkingRowRendersCollapsedHeaderAndExpandsInPlace() {
        let think = msg("thinking", "the user wants X, so I should check Y first")
        let messages = [msg("user", "go"), think, msg("assistant", "ok")]
        let folded = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                         policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(folded.string.contains("Thinking"), "a quiet header line")
        XCTAssertFalse(folded.string.contains("check Y first"), "content folded by default")
        let open = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                       policy: .init(canRetry: false, expanded: [],
                                                     expandedTools: [think.id]))
        XCTAssertTrue(open.string.contains("check Y first"), "arrowhead expands in place")
    }

    @MainActor func testLiveThinkingCommitsIntoHistoryBeforeTheReply() {
        let chat = CommandemChat()
        chat.handle(Data(#"{"event":"thinking","text":"weigh the options"}"#.utf8))
        chat.handle(Data(#"{"event":"message","role":"assistant","text":"answer"}"#.utf8))
        let roles = chat.messages.map(\.role)
        guard let t = roles.firstIndex(of: "thinking"), let a = roles.firstIndex(of: "assistant") else {
            return XCTFail("expected thinking + assistant rows, got \(roles)")
        }
        XCTAssertLessThan(t, a, "reasoning lands before the reply it produced")
        XCTAssertEqual(chat.messages[t].text, "weigh the options")
    }

    @MainActor func testHistoricalThinkingReplaysIntoTheRecord() {
        let chat = CommandemChat()
        chat.handle(Data(#"{"event":"thinking","text":"replayed reasoning","historical":true,"ts":"2026-09-13T09:00:00Z"}"#.utf8))
        chat.flushHistory()
        XCTAssertTrue(chat.messages.contains { $0.role == "thinking" && $0.historical },
                      "a resumed session keeps its thinking rows")
    }
}
