import AppKit
import XCTest
@testable import CommandemMenuBar

/// Cross-provider parity for chat STEP CONDENSING (TranscriptDoc.toolRunHeads).
///
/// Trigger: owner report 2026-10-30, "why is codex not condensing steps
/// similarly to claude? does our uniformity check include this?" -- the
/// provider-parity contract (internal/providerparity) had NO transcript-
/// presentation surface, so a provider-specific regression here had nothing
/// gating it.
///
/// Mechanism, CONVICTED against real Go mapping code AND a real transcript
/// (see ChatTranscriptDoc.swift's `toolRunNarrationCap` doc comment for the
/// redacted event-type-sequence evidence, extracted via the existing codex
/// history reader shape, never raw text): every provider's adapter in
/// internal/agents normalizes its own wire format into the SAME ChatEvent
/// shape (`Event: "thinking"|"tool"|"message"`) before it ever reaches this
/// Swift pipeline --
///   - claude:  internal/agents/chat.go (thinking_delta / tool_use mapping)
///   - codex:   internal/agents/agentproxy.go (codexAgent.MapEvent,
///              item.completed -> reasoning/agent_message/tool)
///   - gemini:  internal/agents/acpengine.go (agent_thought_chunk -> Event
///              "thinking"; tool_call -> Event "tool") for the watched ACP
///              path; internal/agents/agentproxy.go (geminiAgent.MapEvent)
///              for the unwatched headless path, which emits no reasoning
///              event at all
///   - local:   internal/agents/providertools.go (thinking/tool emit)
/// so the FOLD predicate (TranscriptDoc.toolRunHeads) never needs, and
/// never has, a provider check. These fixtures feed each provider's own
/// KNOWN interleaving shape through the real Swift receive pipeline
/// (CommandemChat.handle, historical replay -> flushHistory, the same path
/// a resumed session takes) and assert the SAME fold result -- the parity
/// claim internal/providerparity's `transcript_condensing` surface records.
final class ChatTranscriptCondensingParityTests: XCTestCase {
    private var style: TranscriptDoc.Style { .init(bodySize: 13, designName: "System") }

    private func historicalEvent(_ json: String, ts: String) -> Data {
        // Splice a ts + historical:true into a minimal, FLAT (single-level)
        // event body so replay ordering is deterministic (parseEventTS
        // falls back to "now" otherwise, which races across rapid handle()
        // calls in one test). Every fixture below is a flat JSON object, so
        // dropping its one trailing "}" and appending the two fields is
        // unambiguous (no nested object to confuse with the real close).
        precondition(json.hasSuffix("}"), "fixture must be a flat JSON object: \(json)")
        let spliced = String(json.dropLast()) + ",\"historical\":true,\"ts\":\"\(ts)\"}"
        return Data(spliced.utf8)
    }

    /// Drives ONE provider-shaped turn (five tool calls, a reasoning/
    /// thinking step, and a short narration message, all sandwiched the way
    /// that provider's own adapter is known to interleave them) through the
    /// real CommandemChat receive pipeline and returns the settled messages
    /// (dropping the leading `hello`, which produces no ChatMessage).
    @MainActor private func replay(provider: String, events: [String]) -> [CommandemChat.ChatMessage] {
        let chat = CommandemChat()
        chat.handle(Data("{\"event\":\"hello\",\"provider\":\"\(provider)\"}".utf8))
        for (i, e) in events.enumerated() {
            chat.handle(historicalEvent(e, ts: String(format: "2026-10-30T00:00:%02dZ", i)))
        }
        chat.flushHistory()
        return chat.messages
    }

    private func toolEvent(_ id: String) -> String {
        #"{"event":"tool","tool":"Bash","tool_id":"\#(id)","tool_input":"x"}"#
    }

    private func foldedStepLine(_ messages: [CommandemChat.ChatMessage]) -> String {
        TranscriptDoc.build(messages, style: style, newMarker: nil,
                            policy: .init(canRetry: false, expanded: [], expandedTools: [])).string
    }

    // CLAUDE's own documented shape: one thinking block, then consecutive
    // tool_use blocks, with narration (if any) only at a turn boundary --
    // i.e. the control case this fix must leave unchanged.
    @MainActor func testClaudeShapedTurnFoldsIntoOneRun() {
        let messages = replay(provider: "claude", events: [
            #"{"event":"message","role":"user","text":"fix the bug"}"#,
            #"{"event":"thinking","text":"the fixture seeds a stale cache"}"#,
        ] + (1...5).map { toolEvent("claude-t\($0)") } + [
            #"{"event":"message","role":"assistant","text":"Fixed: the seed now matches the fixture."}"#,
        ])
        let heads = TranscriptDoc.toolRunHeads(messages)
        XCTAssertEqual(Set(heads.values).count, 1, "claude: one run spans the thinking + five tool calls")
        XCTAssertTrue(foldedStepLine(messages).contains("5 steps"), "claude: one combined summary")
    }

    // CODEX's own documented shape (internal/agents/agentproxy.go's
    // codexAgent.MapEvent): reasoning before most tool calls, and short
    // assistant narration genuinely sandwiched between tool calls within
    // one task -- the shape measured against the real session.
    @MainActor func testCodexShapedTurnFoldsIntoOneRunDespiteNarration() {
        let messages = replay(provider: "codex", events: [
            #"{"event":"message","role":"user","text":"fix the bug"}"#,
            #"{"event":"message","role":"assistant","text":"I'll start by looking at the failing test."}"#,
            toolEvent("codex-t1"),
            #"{"event":"thinking","text":"the fixture seeds a stale cache"}"#,
            toolEvent("codex-t2"),
            #"{"event":"message","role":"assistant","text":"That confirms it; updating the seed now."}"#,
            toolEvent("codex-t3"),
            toolEvent("codex-t4"),
            toolEvent("codex-t5"),
            #"{"event":"message","role":"assistant","text":"Fixed: the seed now matches the fixture."}"#,
        ])
        let heads = TranscriptDoc.toolRunHeads(messages)
        XCTAssertEqual(Set(heads.values).count, 1,
                       "codex: the reasoning + narration no longer fragment the run (the owner's report)")
        let toolHeadCount = heads.filter { messages[$0.key].role == "tool" }.count
        XCTAssertEqual(toolHeadCount, 5, "codex: all five tool calls belong to the one run")
        let folded = foldedStepLine(messages)
        XCTAssertTrue(folded.contains("5 steps"), "codex: one combined summary, matching claude's shape")
        XCTAssertTrue(folded.contains("That confirms it; updating the seed now."),
                      "codex: the sandwiched narration still displays inline")
        XCTAssertTrue(folded.contains("Fixed: the seed now matches the fixture."),
                      "codex: the final answer is never hidden")
    }

    // GEMINI's ACP shape (internal/agents/acpengine.go): agent_thought_chunk
    // maps to the same "thinking" event name as every other provider.
    @MainActor func testGeminiShapedTurnFoldsIntoOneRun() {
        let messages = replay(provider: "gemini", events: [
            #"{"event":"message","role":"user","text":"fix the bug"}"#,
            toolEvent("gemini-t1"),
            #"{"event":"thinking","text":"checking the fixture"}"#,
            toolEvent("gemini-t2"),
            toolEvent("gemini-t3"),
            toolEvent("gemini-t4"),
            toolEvent("gemini-t5"),
            #"{"event":"message","role":"assistant","text":"Fixed: the seed now matches the fixture."}"#,
        ])
        let heads = TranscriptDoc.toolRunHeads(messages)
        XCTAssertEqual(Set(heads.values).count, 1, "gemini: one run spans the thinking + five tool calls")
        XCTAssertTrue(foldedStepLine(messages).contains("5 steps"), "gemini: one combined summary")
    }

    // LOCAL's shared tool-proposal shape (internal/agents/providertools.go):
    // the same "tool"/"thinking" event names, no provider-specific wrinkle.
    @MainActor func testLocalShapedTurnFoldsIntoOneRun() {
        let messages = replay(provider: "local", events: [
            #"{"event":"message","role":"user","text":"fix the bug"}"#,
        ] + (1...5).map { toolEvent("local-t\($0)") } + [
            #"{"event":"message","role":"assistant","text":"Fixed: the seed now matches the fixture."}"#,
        ])
        let heads = TranscriptDoc.toolRunHeads(messages)
        XCTAssertEqual(Set(heads.values).count, 1, "local: one run spans the five tool calls")
        XCTAssertTrue(foldedStepLine(messages).contains("5 steps"), "local: one combined summary")
    }

    // The parity claim itself: every provider above folds to the SAME
    // "5 steps" shape for the logically identical five-tool-call turn, and
    // none of them ever hides the final answer. This is the one assertion
    // that is actually ABOUT cross-provider parity, not just one provider's
    // own correctness.
    // PAGED-HISTORY coverage (owner screenshot 2026-10-30, "why is a resumed
    // Codex chat's paged OLDER history never condensing" -- the owner's
    // follow-up question after the LIVE-path fix above, naming the gap in
    // the providerparity surface's own coverage: this file previously
    // exercised only the LIVE replay shape (event "tool"/"thinking"/
    // "message"), never the SEPARATE paged shape codex's disk-backed
    // history reader produces (event "history_activity",
    // historyActivityKind "tool_call"/"tool_output"/"thinking" --
    // internal/sources/codex/history_page.go). The two shapes are mapped
    // by different Swift predicates (`isToolRunMember`/`isRunPassThrough`
    // in ChatTranscriptDoc.swift), so a fix to one does not imply the
    // other works -- this extension is that missing coverage.
    private func historyActivityMessage(_ kind: String, toolName: String = "",
                                        toolInput: String = "", text: String = "")
        -> CommandemChat.ChatMessage {
        var m = CommandemChat.ChatMessage(role: "history_activity", text: text, historical: true)
        m.historyActivityKind = kind
        m.historyPartial = true
        m.toolName = toolName
        m.toolInput = toolInput
        m.sourceID = UUID().uuidString
        m.recordRevision = "r1"
        return m
    }

    func testPagedCodexHistoryFoldsTheSameLogicalTurnAsTheLiveShape() {
        let messages: [CommandemChat.ChatMessage] = [
            CommandemChat.ChatMessage(role: "user", text: "go"),
            historyActivityMessage("tool_call", toolName: "exec", toolInput: "pwd"),
            historyActivityMessage("tool_output", text: "ok"),
            historyActivityMessage("thinking", text: "plan the steps"),
            historyActivityMessage("tool_call", toolName: "send_message",
                toolInput: #"{"target":"queue","message":"ack"}"#),
            historyActivityMessage("tool_output", text: "ok"),
            CommandemChat.ChatMessage(role: "assistant", text: "Done."),
        ]
        let heads = TranscriptDoc.toolRunHeads(messages)
        XCTAssertEqual(Set(heads.values).count, 1,
                       "paged history: one run spans both tool calls and the sandwiched thinking")
        let folded = foldedStepLine(messages)
        XCTAssertTrue(folded.contains("2 steps"),
                      "paged history: the two logical tool calls fold to one summary, matching every " +
                      "live-shape provider's parity claim above")
        XCTAssertTrue(folded.contains("Done."), "paged history: the final answer is never hidden")
    }

    @MainActor func testEveryProviderFoldsTheSameLogicalTurnIdentically() {
        let scenarios: [(String, [String])] = [
            ("claude", [#"{"event":"message","role":"user","text":"go"}"#,
                        #"{"event":"thinking","text":"plan the steps"}"#]
                        + (1...5).map { toolEvent("p-claude-\($0)") }
                        + [#"{"event":"message","role":"assistant","text":"Done."}"#]),
            ("codex", [#"{"event":"message","role":"user","text":"go"}"#,
                       toolEvent("p-codex-1"),
                       #"{"event":"thinking","text":"plan the steps"}"#,
                       toolEvent("p-codex-2"),
                       #"{"event":"message","role":"assistant","text":"Narrating a bit."}"#,
                       toolEvent("p-codex-3"), toolEvent("p-codex-4"), toolEvent("p-codex-5"),
                       #"{"event":"message","role":"assistant","text":"Done."}"#]),
            ("gemini", [#"{"event":"message","role":"user","text":"go"}"#]
                        + (1...5).map { toolEvent("p-gemini-\($0)") }
                        + [#"{"event":"message","role":"assistant","text":"Done."}"#]),
            ("local", [#"{"event":"message","role":"user","text":"go"}"#]
                        + (1...5).map { toolEvent("p-local-\($0)") }
                        + [#"{"event":"message","role":"assistant","text":"Done."}"#]),
        ]
        for (provider, events) in scenarios {
            let messages = replay(provider: provider, events: events)
            let heads = TranscriptDoc.toolRunHeads(messages)
            XCTAssertEqual(Set(heads.values).count, 1, "\(provider): exactly one combined run")
            let folded = foldedStepLine(messages)
            XCTAssertTrue(folded.contains("5 steps"), "\(provider): five-call summary, matching every other provider")
            XCTAssertTrue(folded.contains("Done."), "\(provider): the final answer is never hidden")
        }
    }
}
