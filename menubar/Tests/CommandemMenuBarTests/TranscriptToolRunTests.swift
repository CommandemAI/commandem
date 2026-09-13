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
        let pair = [msg("user", "hi")] + (0..<2).map { _ in tool() } + [msg("assistant", "done")]
        XCTAssertEqual(TranscriptDoc.toolRunHeads(pair).count, 2,
                       "two calls consolidate (owner: fold the not-useful runs too)")
        let single = [msg("user", "hi"), tool(), msg("assistant", "done")]
        XCTAssertTrue(TranscriptDoc.toolRunHeads(single).isEmpty,
                      "a single call keeps its own row: one line folded into one line buys nothing")
    }

    func testFoldedRunRendersOneSummaryLineAndExpands() {
        let run = (0..<4).map { _ in tool() } + [tool("Read")]
        let messages = [msg("user", "go")] + run + [msg("assistant", "ok")]
        let folded = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                         policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(folded.string.contains("5 steps"), "one summary line")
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

/// Owner follow-up (screenshot, 2026-09-13): thinking rows between tool
/// calls must NOT break the block -- one stretch of work folds to ONE line.
extension TranscriptToolRunTests {
    func testThinkingBetweenToolCallsChainsIntoOneBlock() {
        let block = (0..<3).map { _ in tool() } + [msg("thinking", "hm")]
            + (0..<2).map { _ in tool() }
        let messages = [msg("user", "go")] + block + [msg("assistant", "ok")]
        let heads = TranscriptDoc.toolRunHeads(messages)
        XCTAssertEqual(Set(heads.values).count, 1, "one block, not three")
        XCTAssertEqual(heads.count, 6, "all six rows (5 tools + 1 thought) fold together")
        let folded = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                         policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(folded.string.contains("6 steps"), "steps = every consolidated row")
        XCTAssertTrue(folded.string.contains("1 thought"), "thoughts are named")
        XCTAssertEqual(folded.string.components(separatedBy: "\u{2699}").count - 1, 1,
                       "exactly one summary line")
        XCTAssertFalse(folded.string.contains("\u{2733} Thinking"),
                       "no stray thinking header between folded groups")
    }

    func testThinkingRowsAloneNeverFoldAndDontLowerTheBar() {
        let messages = [msg("user", "go"), msg("thinking", "a"), msg("thinking", "b"),
                        msg("thinking", "c"), msg("thinking", "d"), msg("assistant", "ok")]
        XCTAssertTrue(TranscriptDoc.toolRunHeads(messages).isEmpty,
                      "a pure thinking run keeps its own quiet headers")
        let one = [msg("user", "go"), msg("thinking", "a"), tool(), msg("assistant", "ok")]
        XCTAssertTrue(TranscriptDoc.toolRunHeads(one).isEmpty,
                      "a thought must not push a single tool call over the fold threshold")
    }
}

/// The pref: collapsed by default; off keeps every row (owner ask).
extension TranscriptToolRunTests {
    func testFoldStepsOffKeepsEveryRow() {
        let messages = [msg("user", "go")] + (0..<5).map { _ in tool() } + [msg("assistant", "ok")]
        var st = style; st.foldSteps = false
        let open = TranscriptDoc.build(messages, style: st, newMarker: nil,
                                       policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertEqual(open.string.components(separatedBy: "\u{2699}").count - 1, 5,
                       "pref off: every step keeps its own row")
        XCTAssertFalse(open.string.contains("steps"), "no summary line when unfolded")
        XCTAssertTrue(ChatAppearancePrefs.foldSteps, "collapsed is the shipped default")
    }
}
