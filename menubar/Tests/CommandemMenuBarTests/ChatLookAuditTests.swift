import AppKit
import XCTest
@testable import CommandemMenuBar

/// Regression tests for the pre-merge audit of the chat look (batch 22, NO-GO). Each of these was run
/// against the unfixed tree first and seen red; the failure it produced is named beside it.
@MainActor
final class ChatLookAuditTests: XCTestCase {
    override func tearDown() {
        HarnessLookSwitch.note = .shipped; HarnessLookSwitch.think = .shipped; HarnessLookSwitch.expandAllRuns = false
        super.tearDown()
    }

    private func style(_ preset: ChatStylePreset = .conversation, colour: ChatColourLevel = .vivid) -> TranscriptDoc.Style {
        var s = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        s.apply(look: Snapshot.chatLook(for: preset, colour: colour))
        s.colour = colour
        s.noteLook = .shipped; s.thinkLook = .shipped
        return s
    }

    private func build(_ messages: [CommandemChat.ChatMessage], expandAll: Bool = false, expandedRuns: Set<UUID> = [],
                       expanded: Set<UUID> = [], style s: TranscriptDoc.Style? = nil) -> TranscriptDoc.BuiltDocument {
        HarnessLookSwitch.expandAllRuns = expandAll
        defer { HarnessLookSwitch.expandAllRuns = false }
        return TranscriptDoc.buildWithRanges(messages, style: s ?? style(), newMarker: nil,
            policy: .init(canRetry: false, expanded: expanded, expandedTools: [], expandedRuns: expandedRuns))
    }

    private func thinking(_ text: String, historical: Bool = false) -> CommandemChat.ChatMessage {
        var m = CommandemChat.ChatMessage(role: "thinking", text: text)
        m.historical = historical
        return m
    }

    private func saved(_ kind: String, text: String = "", tool: String = "", input: String = "", error: Bool = false,
                       _ n: Int) -> CommandemChat.ChatMessage {
        var m = CommandemChat.ChatMessage(role: "history_activity", text: text)
        m.historical = true; m.historyPartial = true; m.historyActivityKind = kind
        m.toolName = tool; m.toolInput = input; m.historyReportedError = error
        m.sourceID = "audit-source-\(n)"; m.recordRevision = "r1"
        return m
    }

    private func treatments(_ text: NSAttributedString) -> [BubbleDecoration.Treatment] {
        var out: [BubbleDecoration.Treatment] = []
        text.enumerateAttribute(TranscriptDoc.bubbleAttr, in: NSRange(location: 0, length: text.length)) { v, _, _ in
            if let d = v as? BubbleDecoration { out.append(d.treatment) }
        }
        return out
    }

    private func links(_ text: NSAttributedString, action: String) -> [(id: UUID, title: String)] {
        var out: [(UUID, String)] = []
        text.enumerateAttribute(.link, in: NSRange(location: 0, length: text.length)) { v, r, _ in
            guard let url = v as? URL, let hit = TranscriptDoc.parseLink(url), hit.action == action else { return }
            out.append((hit.id, text.attributedSubstring(from: r).string))
        }
        return out
    }

    // MARK: A2, the agent-start row

    /// Red before the fix: the row read "Agent  agent: Audit ..." at Off and Calm and
    /// "Started  agent: Audit ..." (two spaces) at Balanced and Vivid.
    func testAgentRowReadsStartedAgentAtEveryColourLevel() {
        var m = CommandemChat.ChatMessage(role: "tool", text: "")
        m.toolName = "Agent"
        m.toolInput = #"{"description":"Audit Open With commits","subagent_type":"fable","prompt":"Pre-mortem"}"#
        m.toolResult = "done"
        for level in [ChatColourLevel.off, .calm, .balanced, .vivid] {
            let text = build([m], style: style(colour: level)).text.string
            XCTAssertTrue(text.contains("Started agent: Audit Open With commits (fable)"), "\(level): \(text)")
            XCTAssertFalse(text.contains("{\""), "\(level): raw arguments stay out of the collapsed row")
            XCTAssertFalse(text.contains("Agent  "), "\(level): the tool name is not printed beside the phrase")
        }
        // A new id: the fragment cache keys a tool row by id, and a real row's arguments never change.
        var bare = m; bare.id = UUID(); bare.toolInput = "{not json"
        for level in [ChatColourLevel.off, .vivid] {
            let text = build([bare], style: style(colour: level)).text.string
            XCTAssertTrue(text.contains("Agent"), "\(level): missing fields fall back to the tool name: \(text)")
            XCTAssertFalse(text.contains("{not json"), "\(level): \(text)")
        }
    }

    func testAgentSummaryFormatter() {
        let args = #"{"description":"Audit Open With commits","subagent_type":"fable","prompt":"x"}"#
        XCTAssertEqual(ToolFamily.agentSummary(name: "Agent", input: args), "Started agent: Audit Open With commits (fable)")
        XCTAssertEqual(ToolFamily.agentSummary(name: "Task", input: #"{"description":"Only this"}"#), "Started agent: Only this")
        XCTAssertEqual(ToolFamily.agentSummary(name: "Task", input: #"{"subagent_type":"fable"}"#), "Started agent (fable)")
        XCTAssertEqual(ToolFamily.agentSummary(name: "Agent", input: ""), "Agent")
        XCTAssertNil(ToolFamily.agentSummary(name: "Bash", input: args))
    }

    // MARK: A3, inline expansion against the reading budget

    /// One restored turn: two readable reasoning records, then `pairs` command and output records.
    private func savedTurn(_ seed: Int, pairs: Int) -> [CommandemChat.ChatMessage] {
        var out: [CommandemChat.ChatMessage] = []
        let longLine = String(repeating: "weighing the next step against the plan ", count: 4)
        for k in 0..<2 {
            out.append(saved("thinking", text: (0..<12).map { "Step \($0): " + longLine }.joined(separator: "\n"), seed * 1000 + k))
        }
        for k in 0..<pairs {
            out.append(saved("tool_call", tool: "exec", input: "go test ./pkg\(k)/... -run " + String(repeating: "TestCase", count: 14),
                             seed * 1000 + 10 + 2 * k))
            out.append(saved("tool_output", text: "{\"exit_code\":0,\"output\":\"ok  commandem/pkg\(k) 0.4s\"}", seed * 1000 + 11 + 2 * k))
        }
        return out
    }

    private func conversation(_ n: Int, chars: Int) -> [CommandemChat.ChatMessage] {
        (0..<n).map { i in
            var m = CommandemChat.ChatMessage(role: i.isMultiple(of: 2) ? "user" : "assistant",
                text: "ROW-\(i) " + String(repeating: "Owned saved paragraph.\n", count: max(1, chars / 23)))
            m.historical = true; m.sourceID = "audit-row-\(i)"; m.recordRevision = "r1"
            return m
        }
    }

    /// A document the reading window would select (its unit costs fit the budget) must still seal with every
    /// saved run expanded in place. Red before the fix: reason=over-painted-cost, because one expansion
    /// printed several thousand characters against the 1,024 a folded run is budgeted.
    func testAReadingWindowStillSealsWithEverySavedRunExpanded() throws {
        var messages: [CommandemChat.ChatMessage] = []
        let rows = conversation(28, chars: 92)
        messages += rows[0..<10]
        messages += savedTurn(1, pairs: 24)
        messages += rows[10..<20]
        messages += savedTurn(2, pairs: 24)
        messages += rows[20...]
        let entries = SavedHistoryReadingUnits.entries(messages)
        XCTAssertTrue(SavedHistoryReadingUnits.bounded(entries), "INSTRUMENT_INVALID: the fixture must be a window the reader would paint")
        let units = SavedHistoryReadingUnits.make(entries).reduce(0) { $0 + $1.cost }
        XCTAssertGreaterThan(units, 10_000, "INSTRUMENT_INVALID: the window must sit near its budget (\(units))")

        let closed = build(messages)
        XCTAssertNotNil(ChatHistoryViewport.sealNativeBody(closed.text), "INSTRUMENT_INVALID: the folded window seals")
        XCTAssertTrue(closed.sourceProjection.isBoundedReadingDocument)
        XCTAssertFalse(closed.text.string.contains("Saved steps"))

        let open = build(messages, expandAll: true)
        XCTAssertTrue(open.text.string.contains("Saved steps") && open.text.string.contains("Saved reasoning"),
                      "INSTRUMENT_INVALID: the runs must actually be expanded")
        let seal = ChatHistoryViewport.sealNativeBodyReporting(open.text)
        XCTAssertNotNil(seal.sealed, "expanded window refused: \(seal.rejection ?? "-") length=\(open.text.length)")
        XCTAssertTrue(open.sourceProjection.isBoundedReadingDocument, "length=\(open.text.length)")
    }

    /// Each expanded run fits the allowance its folded unit already reserves in the reading budget.
    func testAnExpandedSavedRunFitsItsFoldedAllowance() {
        let turn = savedTurn(3, pairs: 30)
        let s = style()
        let tools = TranscriptDoc.savedInlineFragment(turn.filter { $0.historyActivityKind != "thinking" }, head: turn[2].id, tools: true, style: s)
        let reasoning = TranscriptDoc.savedInlineFragment(turn.filter { $0.historyActivityKind == "thinking" }, head: turn[0].id, tools: false, style: s)
        XCTAssertLessThanOrEqual(tools.length, 1_024, "saved steps")
        XCTAssertLessThanOrEqual(reasoning.length, 1_024, "saved reasoning")
        XCTAssertFalse(links(tools, action: "toolrunwindow").isEmpty, "the reader stays the route to the rest")
        XCTAssertFalse(links(reasoning, action: "toolrunwindow").isEmpty, "reasoning lines past the cap need the reader too")
    }

    // MARK: A4, hidden steps and failures

    /// Red before the fix: "5 more" was plain text with no link.
    func testTheNMoreLineOfATimelineOpensIt() {
        let run = (0..<8).map { thinking("Thought number \($0)") }
        let closed = build(run).text
        let r = (closed.string as NSString).range(of: "5 more")
        XCTAssertNotEqual(r.location, NSNotFound, closed.string)
        guard r.location != NSNotFound else { return }
        let url = closed.attribute(.link, at: r.location, effectiveRange: nil) as? URL
        XCTAssertEqual(url.flatMap(TranscriptDoc.parseLink)?.action, "toolrun", "N more must open the run")
        let open = build(run, expandedRuns: [run[0].id]).text.string
        for i in 0..<8 { XCTAssertTrue(open.contains("Thought number \(i)"), "step \(i) shows once opened") }
    }

    /// Red before the fix: every line of every step was printed (60 lines here), each up to 160 characters.
    func testTimelineStepsCapTheirLines() {
        let wall = (0..<60).map { "Line \($0) " + String(repeating: "of a very long thought ", count: 6) }.joined(separator: "\n")
        let run = [thinking(wall), thinking(wall), thinking(wall)]
        let closed = build(run).text
        XCTAssertLessThan(closed.length, 2_000, "three closed steps stay a glance")
        XCTAssertFalse(closed.string.contains("Line 30 "), "lines past the per-step cap are not drawn")
        let open = build(run, expandedRuns: [run[0].id]).text
        XCTAssertLessThan(open.length, 12_000, "an opened run is still capped")
    }

    /// Red before the fix: a lone thinking row drew the legacy tertiary "Thinking" header, not the timeline.
    func testALoneThinkingRowIsATimelineOfOne() {
        let built = build([thinking("Only thought")])
        XCTAssertEqual(treatments(built.text), [.hairline])
        XCTAssertTrue(built.text.string.contains("1 step"), built.text.string)
        XCTAssertTrue(built.text.string.contains("Only thought"))
    }

    /// Red before the fix: a failure with no exit code was red text and nothing else.
    func testAFailureWithoutAnExitCodeSaysSoInWords() {
        let run = [saved("tool_call", tool: "exec", input: "cat /etc/secret", 1),
                   saved("tool_output", text: "permission denied", error: true, 2),
                   saved("tool_call", tool: "exec", input: "ls", 3),
                   saved("tool_output", text: "{\"exit_code\":0,\"output\":\"ok\"}", 4)]
        for level in [ChatColourLevel.off, .calm, .vivid] {
            let text = build(run, expandAll: true, style: style(colour: level)).text.string
            XCTAssertTrue(text.contains("Saved steps"), "INSTRUMENT_INVALID \(level): \(text)")
            XCTAssertTrue(text.contains("failed"), "\(level): a failure reads as one without colour: \(text)")
        }
    }
}
