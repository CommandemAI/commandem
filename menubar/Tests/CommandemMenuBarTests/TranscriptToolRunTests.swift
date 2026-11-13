import AppKit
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

    func testThinkingRowShowsContentAndExpandsLongThoughts() {
        // The LEGACY row (`ThinkLookVariant.today`); the Timeline's counterparts are in ThinkingTimelineExpansionTests.
        HarnessLookSwitch.think = .today; defer { HarnessLookSwitch.think = .shipped }
        // Owner: "i want to SEE the thinking messages displayed" -- a short
        // thought renders WHOLE, no arrow, nothing hidden.
        let think = msg("thinking", "the user wants X, so I should check Y first")
        let messages = [msg("user", "go"), think, msg("assistant", "ok")]
        let folded = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                         policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(folded.string.contains("Thinking"), "the header names the row kind")
        XCTAssertTrue(folded.string.contains("check Y first"), "short thoughts display whole")
        // A LONG thought previews at a word boundary and expands in place.
        // 150 reps clears the 1,200-char fold threshold (sized to fit a
        // real Codex reasoning summary, ~440-550 chars median, whole) with
        // comfortable margin -- this fixture must stay a genuinely LONG
        // thought, not a realistic one.
        let long = msg("thinking", Array(repeating: "reason step", count: 150).joined(separator: " ")
            + " FINAL-CONCLUSION")
        let msgs2 = [msg("user", "go"), long, msg("assistant", "ok")]
        let preview = TranscriptDoc.build(msgs2, style: style, newMarker: nil,
                                          policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(preview.string.contains("reason step"), "the preview is visible content")
        XCTAssertFalse(preview.string.contains("FINAL-CONCLUSION"), "the tail waits behind the arrow")
        let open = TranscriptDoc.build(msgs2, style: style, newMarker: nil,
                                       policy: .init(canRetry: false, expanded: [],
                                                     expandedTools: [long.id]))
        XCTAssertTrue(open.string.contains("FINAL-CONCLUSION"), "arrowhead expands in place")
    }

    func testThinkingPresentationUsesBulletedItalicUpdatesWithoutRawBoldMarkers() {
        let stored = "**Inspecting the parser**\n\n**Designing the fix**"
        XCTAssertEqual(ThinkingPresentation.title, "Thinking")
        XCTAssertEqual(ThinkingPresentation.text(stored),
                       "• Inspecting the parser\n• Designing the fix")
        XCTAssertEqual(ThinkingPresentation.text("**One compact update**"),
                       "One compact update", "a single update remains prose")
        XCTAssertEqual(ThinkingPresentation.text("- **Existing item**\n- plain item"),
                       "- Existing item\n- plain item", "existing list structure is preserved")
        XCTAssertEqual(ThinkingPresentation.text("**Heading**\n\nordinary explanation"),
                       "Heading\n\nordinary explanation",
                       "mixed reasoning paragraphs are not guessed into a list")
        XCTAssertEqual(ThinkingPresentation.text("```md\n**literal code**\n```\n**summary**"),
                       "```md\n**literal code**\n```\nsummary",
                       "fenced code remains byte-exact")
        XCTAssertEqual(ThinkingPresentation.text("literal **** separator"),
                       "literal **** separator", "literal stars are not guessed away")
        XCTAssertEqual(ThinkingPresentation.text("unclosed **marker"),
                       "unclosed **marker", "incomplete Markdown remains visible")

        // The Timeline (shipped): every provider-authored update is visible, markers stripped, on one step.
        let timeline = TranscriptDoc.build([msg("user", "go"), msg("thinking", stored), msg("assistant", "ok")],
            style: style, newMarker: nil, policy: .init(canRetry: false, expanded: [], expandedTools: [])).string
        XCTAssertTrue(timeline.contains("Inspecting the parser \u{00B7} Designing the fix"), timeline)
        XCTAssertFalse(timeline.contains("**"), "the Timeline hides Markdown delimiters too")

        // The LEGACY row (`ThinkLookVariant.today`): bulleted, italic.
        HarnessLookSwitch.think = .today; defer { HarnessLookSwitch.think = .shipped }
        let thought = msg("thinking", stored)
        let rendered = TranscriptDoc.build(
            [msg("user", "go"), thought, msg("assistant", "ok")],
            style: style,
            newMarker: nil,
            policy: .init(canRetry: false, expanded: [], expandedTools: [])
        )
        XCTAssertTrue(rendered.string.contains("Inspecting the parser"))
        XCTAssertEqual(rendered.string.components(separatedBy: "•").count - 1, 2,
                       "each provider-authored update has a visible bullet")
        XCTAssertFalse(rendered.string.contains("**"), "settled rows hide Markdown delimiters")
        let range = (rendered.string as NSString).range(of: "Inspecting the parser")
        let font = rendered.attribute(.font, at: range.location, effectiveRange: nil) as? NSFont
        XCTAssertTrue(font?.fontDescriptor.symbolicTraits.contains(.italic) == true,
                      "thinking summaries render as italics")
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

    @MainActor func testAdjacentCodexSummaryBlocksGetParagraphBoundaries() {
        let chat = CommandemChat()
        chat.handle(Data(#"{"event":"hello","provider":"codex"}"#.utf8))
        chat.handle(Data(#"{"event":"thinking","text":"**Inspecting the parser**"}"#.utf8))
        chat.handle(Data(#"{"event":"thinking","text":"**Designing the fix**"}"#.utf8))
        chat.handle(Data(#"{"event":"message","role":"assistant","text":"answer"}"#.utf8))

        let thought = chat.messages.first { $0.role == "thinking" }
        XCTAssertEqual(thought?.text, "**Inspecting the parser**\n\n**Designing the fix**")
    }

    @MainActor func testThinkingTokenFragmentsRemainByteExact() {
        let chat = CommandemChat()
        chat.handle(Data(#"{"event":"thinking","text":"weigh"}"#.utf8))
        chat.handle(Data(#"{"event":"thinking","text":"ing options"}"#.utf8))
        chat.handle(Data(#"{"event":"message","role":"assistant","text":"answer"}"#.utf8))

        let thought = chat.messages.first { $0.role == "thinking" }
        XCTAssertEqual(thought?.text, "weighing options")
    }

    @MainActor func testHistoricalThinkingReplaysIntoTheRecord() {
        let chat = CommandemChat()
        chat.handle(Data(#"{"event":"thinking","text":"replayed reasoning","historical":true,"ts":"2026-09-13T09:00:00Z"}"#.utf8))
        chat.flushHistory()
        XCTAssertTrue(chat.messages.contains { $0.role == "thinking" && $0.historical },
                      "a resumed session keeps its thinking rows")
    }

    @MainActor func testHistoricalCodexSummaryBoundaryIsRepaired() {
        let chat = CommandemChat()
        chat.handle(Data(#"{"event":"hello","provider":"codex"}"#.utf8))
        chat.handle(Data(#"{"event":"thinking","text":"**First****Second**","historical":true,"ts":"2026-09-13T09:00:00Z"}"#.utf8))
        chat.flushHistory()
        XCTAssertTrue(chat.messages.contains {
            $0.role == "thinking" && $0.text == "**First**\n\n**Second**"
        })
    }

    func testThinkingBoundaryRepairDoesNotAlterOtherProvidersMarkdown() {
        let text = "literal **** separator"
        XCTAssertEqual(CommandemChat.readableThinkingText(text, provider: "claude"), text)
    }

    @MainActor func testActualProviderKeepsLiveAndSettledThinkingByteExactOutsideCodex() async throws {
        for provider in ["claude", "gemini", "antigravity", "local"] {
            let chat = CommandemChat()
            defer { chat.stop() }
            chat.handle(Data("{\"event\":\"hello\",\"provider\":\"\(provider)\"}".utf8))
            XCTAssertEqual(chat.thinkingProvider, provider)
            chat.handle(Data(#"{"event":"thinking","text":"literal **** separator"}"#.utf8))
            let deadline = Date().addingTimeInterval(4)
            while chat.thinking.isEmpty && Date() < deadline {
                try await Task.sleep(nanoseconds: 20_000_000)
            }
            XCTAssertEqual(chat.thinking, "literal **** separator", provider)
            chat.handle(Data(#"{"event":"message","role":"assistant","text":"answer"}"#.utf8))
            XCTAssertTrue(chat.messages.contains {
                $0.role == "thinking" && $0.text == "literal **** separator"
            }, provider)
        }
    }
}

/// Design round-trip RESOLVED (owner, 2026-09-13, second calibration):
/// thinking is MEANINGFUL and displays separately; only tool noise folds.
///
/// REFINED 2026-10-30 (owner: "why is codex not condensing steps similarly
/// to claude?"): thinking's own RENDERING is UNCHANGED by this refinement --
/// it still always shows its own visible row, never absorbed into a
/// summary -- but it no longer fragments the surrounding tool run into two
/// partial folds. See toolRunHeads'/toolRunNarrationCap's doc comments for
/// the full trigger/evidence/mechanism.
extension TranscriptToolRunTests {
    func testThinkingDoesNotBreakTheRunButStillDisplaysBetweenFolds() {
        let block = (0..<3).map { _ in tool() } + [msg("thinking", "the pivotal idea")]
            + (0..<2).map { _ in tool() }
        let messages = [msg("user", "go")] + block + [msg("assistant", "ok")]
        let heads = TranscriptDoc.toolRunHeads(messages)
        XCTAssertEqual(Set(heads.values).count, 1,
                       "the thought no longer splits the run into two folds (parity fix)")
        XCTAssertEqual(heads.count, 6,
                       "the five tool rows AND the thinking row between them share one run")
        let folded = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                         policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(folded.string.contains("the pivotal idea"),
                      "the thought still DISPLAYS inline, never absorbed into the summary")
        XCTAssertTrue(folded.string.contains("5 steps"),
                      "one combined summary spans the thought")
        XCTAssertFalse(folded.string.contains("3 steps"), "no longer splits into a partial summary")
        XCTAssertFalse(folded.string.contains("2 steps"), "no longer splits into a partial summary")
        XCTAssertFalse(folded.string.contains("1 thought"),
                       "summaries never counted thoughts, before or after this fix")
    }

    func testThinkingRowsNeverFoldAndDontLowerTheBar() {
        let messages = [msg("user", "go"), msg("thinking", "a"), msg("thinking", "b"),
                        msg("thinking", "c"), msg("thinking", "d"), msg("assistant", "ok")]
        XCTAssertTrue(TranscriptDoc.toolRunHeads(messages).isEmpty,
                      "thinking rows are content, never fold material")
        let one = [msg("user", "go"), msg("thinking", "a"), tool(), msg("assistant", "ok")]
        XCTAssertTrue(TranscriptDoc.toolRunHeads(one).isEmpty,
                      "a thought must not push a single tool call over the fold threshold")
    }
}

/// Cross-agent condensing parity (owner report 2026-10-30: "why is codex not
/// condensing steps similarly to claude? does our uniformity check include
/// this?"). CONVICTED mechanism: Codex (`internal/agents/agentproxy.go`'s
/// `codexAgent.MapEvent`, `item.completed`/`agent_message` -> `Event:
/// "message", Role: "assistant"`) narrates in short bursts between tool
/// calls within one turn far more than Claude does; the old `toolRunHeads`
/// broke a run on ANY non-tool row, so every narrated step read as its own
/// 1-tool run -- always below `toolRunFoldThreshold` -- and nothing
/// condensed. These fixtures use the SAME normalized `ChatMessage` shape
/// every provider's event mapping already produces (`role == "tool"` /
/// `"thinking"` / `"assistant"`), so the fix is agent-neutral by
/// construction: there is no provider check anywhere in `toolRunHeads`.
extension TranscriptToolRunTests {
    // RED before the fix: the old `toolRunHeads` broke on ANY assistant
    // row, so this read as two 2-tool runs (one shy of the old "5 steps"
    // read Claude would get for the same shape without the narration).
    // GREEN after: the short, sandwiched narration continues the run, so
    // it folds exactly as if the narration were never there -- the actual
    // parity fix.
    func testShortSandwichedNarrationContinuesTheRunLikeClaude() {
        let narration = msg("assistant", "Now I'll check the other file.") // 31 chars, well under the cap
        let messages = [msg("user", "go")]
            + (0..<2).map { _ in tool() } + [narration] + (0..<3).map { _ in tool() }
            + [msg("assistant", "Done.")]
        let heads = TranscriptDoc.toolRunHeads(messages)
        XCTAssertEqual(Set(heads.values).count, 1,
                       "the narration no longer splits the run into two folds")
        XCTAssertEqual(heads.count, 6, "five tool rows plus the narration row between them")
        let folded = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                         policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(folded.string.contains("5 steps"), "one combined summary across the narration")
        XCTAssertTrue(folded.string.contains("Now I'll check the other file."),
                      "the narration still displays inline, never hidden")
        XCTAssertFalse(folded.string.contains("2 steps") || folded.string.contains("3 steps"),
                       "no longer splits into two partial summaries")
    }

    // A real multi-task Codex-shaped transcript: reasoning AND short
    // narration both interleaved between tool calls in the SAME task,
    // matching the redacted event-type sequence measured against a real
    // session (see toolRunNarrationCap's doc comment). All five tool
    // calls across the whole task must fold into one run.
    func testCodexShapedReasoningAndNarrationBothContinueOneRun() {
        let messages = [msg("user", "fix the bug")]
            + [msg("assistant", "I'll start by looking at the failing test.")] // preamble, no tool before it
            + [tool(), msg("thinking", "the fixture seeds a stale cache"), tool()]
            + [msg("assistant", "That confirms it; updating the seed now.")] // sandwiched narration
            + [tool(), msg("thinking", ""), tool(), tool()]
            + [msg("assistant", "Fixed: the seed now matches the fixture.")] // trailing final answer
        let heads = TranscriptDoc.toolRunHeads(messages)
        XCTAssertEqual(Set(heads.values).count, 1, "one run spans the whole task")
        let toolHeadCount = heads.filter { messages[$0.key].role == "tool" }.count
        XCTAssertEqual(toolHeadCount, 5, "all five tool calls belong to the one run")
        let folded = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                         policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(folded.string.contains("5 steps"), "the whole task folds into one summary")
        XCTAssertTrue(folded.string.contains("I'll start by looking at the failing test."),
                      "the preamble (before any tool call) still displays on its own")
        XCTAssertTrue(folded.string.contains("That confirms it; updating the seed now."),
                      "the sandwiched narration still displays inline")
        XCTAssertTrue(folded.string.contains("Fixed: the seed now matches the fixture."),
                      "the final answer is NEVER hidden")
    }

    // A LONG assistant message (over the cap) breaks the run even when it
    // sits between two tool calls -- never hide content long enough to
    // plausibly BE the answer, matching the real session's measured
    // trailing-answer range (348-2303 chars) rather than the sandwiched
    // range (174-581 chars).
    func testLongNarrationStillBreaksTheRunEvenWhenSandwiched() {
        let long = msg("assistant", String(repeating: "x", count: TranscriptDoc.toolRunNarrationCap + 1))
        let messages = [msg("user", "go")] + (0..<2).map { _ in tool() } + [long]
            + (0..<2).map { _ in tool() } + [msg("assistant", "ok")]
        let heads = TranscriptDoc.toolRunHeads(messages)
        XCTAssertEqual(Set(heads.values).count, 2,
                       "a narration over the cap still splits the run in two")
    }

    // A trailing final answer (after the LAST tool call, nothing tool-shaped
    // follows) must never fold even if it happens to be short -- position
    // excludes it independently of length, by construction.
    func testShortTrailingFinalAnswerNeverFoldsRegardlessOfLength() {
        let shortFinal = msg("assistant", "Done.")
        let messages = [msg("user", "go")] + (0..<3).map { _ in tool() } + [shortFinal]
        let heads = TranscriptDoc.toolRunHeads(messages)
        XCTAssertEqual(heads.count, 3, "only the three tool rows fold; the final answer is excluded")
        XCTAssertNil(heads[messages.count - 1], "the trailing final answer is never a run member")
        let folded = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                         policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(folded.string.contains("Done."), "the final answer always renders, never folded")
    }

    // A real user message between tool calls still breaks the run --
    // unaffected by this fix, same as before.
    func testUserMessageStillBreaksTheRun() {
        let messages = [msg("user", "go")] + (0..<2).map { _ in tool() }
            + [msg("user", "wait, check this too")] + (0..<2).map { _ in tool() } + [msg("assistant", "ok")]
        let heads = TranscriptDoc.toolRunHeads(messages)
        XCTAssertEqual(Set(heads.values).count, 2, "a user message still splits the run")
    }

    // A tool result carrying an image still breaks the run -- unaffected,
    // same guard the original design already had.
    func testImageBearingToolStillBreaksTheRun() {
        var withImage = tool()
        withImage.toolImages = [ChatImageReference(id: "img1", path: "/tmp/shot.png",
                                                    mediaType: "image/png", sizeBytes: 1024)]
        let messages = [msg("user", "go")] + (0..<2).map { _ in tool() } + [withImage]
            + (0..<2).map { _ in tool() } + [msg("assistant", "ok")]
        let heads = TranscriptDoc.toolRunHeads(messages)
        XCTAssertEqual(Set(heads.values).count, 2, "an image-bearing tool row still splits the run")
    }

    // An error becomes role == "system" (internal/agents/chat.go's error
    // path; see toolRunHeads' doc comment) -- it was never a run member or
    // a pass-through candidate, so it still breaks the run unaffected.
    func testSystemErrorMessageStillBreaksTheRun() {
        let messages = [msg("user", "go")] + (0..<2).map { _ in tool() }
            + [msg("system", "This reply's context was too large to send.")]
            + (0..<2).map { _ in tool() } + [msg("assistant", "ok")]
        let heads = TranscriptDoc.toolRunHeads(messages)
        XCTAssertEqual(Set(heads.values).count, 2, "a system error row still splits the run")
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

/// Neutral-vs-alarm tool-failure styling (CLAUDE.md's 2026-10-13 evidence
/// note + the owner's literal field report: a collapsed group reading
/// "⚙ 6 steps · Bash ×6 · 1 failed" when in fact ONE grep call exited 1 and
/// nothing else was wrong). An ordinary non-zero exit (or a missing PATH
/// binary) must never read as a "failed" step, in either the collapsed
/// group header or a single un-folded row; a real blocked/denied/sandbox/
/// timeout/error failure must keep the alarm treatment.
extension TranscriptToolRunTests {
    private func failingTool(_ name: String = "Bash", result: String, failureKind: String) -> CommandemChat.ChatMessage {
        var m = tool(name)
        m.toolResult = result
        m.toolError = true
        m.failureKind = failureKind
        return m
    }

    // The owner's exact report: 6 Bash steps, one an ordinary `grep` with no
    // match (exit 1), nothing else wrong. The collapsed header must NOT say
    // "failed" at all.
    func testFoldedHeaderOmitsFailedForAnOrdinaryExitOnlyGroup() {
        var calls = (0..<6).map { _ in tool() }
        calls[0] = failingTool(result: "Exit code 1\nno matches", failureKind: "exit")
        let messages = [msg("user", "go")] + calls + [msg("assistant", "ok")]
        let folded = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                         policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(folded.string.contains("6 steps"), "folds as usual")
        XCTAssertFalse(folded.string.contains("failed"),
                       "an ordinary non-zero exit must not read as a failed step")
    }

    // The same shape, but the failing call is a REAL guardrail denial: the
    // header must still say "1 failed".
    func testFoldedHeaderShowsFailedForARealDenial() {
        var calls = (0..<6).map { _ in tool() }
        calls[0] = failingTool(result: "Permission to use Bash with command git remote -v has been denied.",
                               failureKind: "blocked")
        let messages = [msg("user", "go")] + calls + [msg("assistant", "ok")]
        let folded = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                         policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(folded.string.contains("6 steps"), "folds as usual")
        XCTAssertTrue(folded.string.contains("1 failed"), "a real guardrail denial still reads as failed")
    }

    // A failed detail WITHOUT a classification (an adapter that hasn't
    // been taught to classify yet) must stay alarming -- fail-safe, never
    // silently read as benign.
    func testFoldedHeaderCountsAnUnclassifiedFailureAsFailed() {
        var calls = (0..<6).map { _ in tool() }
        calls[0] = failingTool(result: "something went wrong", failureKind: "")
        let messages = [msg("user", "go")] + calls + [msg("assistant", "ok")]
        let folded = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                         policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(folded.string.contains("1 failed"), "unclassified failures default to alarming")
    }

    func testIsNeutralToolFailureJudgesOnlyExitNotFoundAndUsageBenign() {
        var m = tool()
        m.toolError = true
        for neutral in ["exit", "not_found", "usage"] {
            m.failureKind = neutral
            XCTAssertTrue(m.isNeutralToolFailure, "\(neutral) should be judged benign")
        }
        // "usage" (2026-10-14 follow-up): the harness's own sleep-chain
        // guard and non-Bash tool precondition rejections. An UNKNOWN kind
        // (never taught to this classifier) must still stay alarming --
        // fail-safe, same as an empty failureKind.
        for alarming in ["blocked", "denied", "sandbox", "timeout", "error", "", "totally-unrecognized-kind"] {
            m.failureKind = alarming
            XCTAssertFalse(m.isNeutralToolFailure, "\(alarming) must stay alarming")
        }
        m.toolError = false
        m.failureKind = "exit"
        XCTAssertFalse(m.isNeutralToolFailure, "a successful call is never a neutral FAILURE")
    }

    func testExitLabelParsesClaudeAndGoExitCodePrefixes() {
        XCTAssertEqual(CommandemChat.ChatMessage.exitLabel("Exit code 1\nsome output"), "exit 1")
        XCTAssertEqual(CommandemChat.ChatMessage.exitLabel("Command failed: exit status 2\nx"), "exit 2")
        XCTAssertEqual(CommandemChat.ChatMessage.exitLabel("no marker here"), "exit")
        XCTAssertEqual(CommandemChat.ChatMessage.exitLabel(nil), "exit")
    }

    // A single (un-folded) tool row renders its OWN mark via buildFragment,
    // a separate code path from the collapsed-group header above -- both
    // must agree.
    func testSingleRowRendersNeutralExitLabelNotTheAlarmMark() {
        let m = failingTool(result: "Exit code 1\nno matches", failureKind: "exit")
        let messages = [msg("user", "go"), m, msg("assistant", "ok")]
        let doc = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                      policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(doc.string.contains("exit 1"), "a neutral failure shows a short exit label")
        XCTAssertFalse(doc.string.contains("\u{2715}"), "not the red alarm mark")
    }

    func testSingleRowRendersTheAlarmMarkForARealDenial() {
        let m = failingTool(result: "Permission denied by project policy.", failureKind: "blocked")
        let messages = [msg("user", "go"), m, msg("assistant", "ok")]
        let doc = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                      policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(doc.string.contains("\u{2715}"), "a real denial keeps the alarm mark")
    }

    // 2026-10-14 follow-up (owner: "i still see the red bash commands for
    // simple operations like read"): the harness's own sleep-chain guard
    // and non-Bash tool precondition rejections (failureKind "usage") must
    // render exactly like an ordinary exit -- neutral, "retried" label, no
    // alarm mark, and no "failed" in a folded group's header.
    func testFoldedHeaderOmitsFailedForAHarnessUsageOnlyGroup() {
        var calls = (0..<6).map { _ in tool() }
        calls[0] = failingTool(
            result: "<tool_use_error>Blocked: sleep 45 followed by: tail -3 log.txt.</tool_use_error>",
            failureKind: "usage")
        let messages = [msg("user", "go")] + calls + [msg("assistant", "ok")]
        let folded = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                         policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(folded.string.contains("6 steps"), "folds as usual")
        XCTAssertFalse(folded.string.contains("failed"),
                       "the harness's own sleep-chain guard must not read as a failed step")
    }

    func testSingleRowRendersRetriedLabelForUsageFailureNotTheAlarmMark() {
        let m = failingTool(result: "File has not been read yet. Read it first.", failureKind: "usage")
        let messages = [msg("user", "go"), m, msg("assistant", "ok")]
        let doc = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                      policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(doc.string.contains("retried"), "a usage precondition rejection shows the retried label")
        XCTAssertFalse(doc.string.contains("\u{2715}"), "not the red alarm mark")
    }

    func testNeutralLabelPicksRetriedForUsageAndExitParseOtherwise() {
        XCTAssertEqual(CommandemChat.ChatMessage.neutralLabel(failureKind: "usage", text: "Blocked: sleep 45..."),
                       "retried")
        XCTAssertEqual(CommandemChat.ChatMessage.neutralLabel(failureKind: "exit", text: "Exit code 1\nx"),
                       "exit 1")
        XCTAssertEqual(CommandemChat.ChatMessage.neutralLabel(failureKind: "not_found", text: "command not found"),
                       "exit")
    }
}

/// Rebuilt Codex history wall-of-noise fix (owner report, 2026-10-29): a
/// resumed session's saved rollout replays dozens of empty `thinking`
/// activity records (Codex stores reasoning as `encrypted_content` only for
/// most turns), each of which used to print its own
/// "Saved reasoning / This source record contains no display
/// text." line and bury the real assistant messages. These records fold the
/// same way a tool-call run folds, but unconditionally (even a single one).
extension TranscriptToolRunTests {
    private func emptyThinking() -> CommandemChat.ChatMessage {
        var m = CommandemChat.ChatMessage(role: "history_activity", text: "", historical: true)
        m.historyActivityKind = "thinking"
        m.historyPartial = true
        m.sourceID = UUID().uuidString
        m.recordRevision = "r1"
        return m
    }

    private func historyActivity(_ kind: String, toolName: String = "", toolInput: String = "",
                                 text: String = "") -> CommandemChat.ChatMessage {
        var m = CommandemChat.ChatMessage(role: "history_activity", text: text, historical: true)
        m.historyActivityKind = kind
        m.historyPartial = true
        m.toolName = toolName
        m.toolInput = toolInput
        m.sourceID = UUID().uuidString
        m.recordRevision = "r1"
        return m
    }

    func testConsecutiveEmptyThinkingRecordsFoldToOneQuietLine() {
        let run = (0..<5).map { _ in emptyThinking() }
        let messages = [msg("user", "go")] + run + [msg("assistant", "done")]
        let heads = TranscriptDoc.thinkingRunHeads(messages)
        XCTAssertEqual(heads.count, 5, "all five empty records belong to one run")
        XCTAssertEqual(Set(heads.values), [run[0].id], "keyed by the head row")
        let doc = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                      policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(doc.string.contains("5 reasoning steps"), "one summary line names the count")
        XCTAssertFalse(doc.string.contains("This source record contains no display text."),
                       "the old per-record filler line must never appear")
        XCTAssertEqual(doc.string.components(separatedBy: "reasoning step").count - 1, 1,
                       "exactly one fold line, not one per record")
    }

    // Unlike a single tool call (which keeps its own row -- "fold one row
    // into one row buys nothing"), a single empty-thinking record ALSO
    // folds: there is nothing more to show even unfolded.
    func testSingleEmptyThinkingRecordAlsoFoldsUnlikeToolRuns() {
        let messages = [msg("user", "go"), emptyThinking(), msg("assistant", "done")]
        let heads = TranscriptDoc.thinkingRunHeads(messages)
        XCTAssertEqual(heads.count, 1)
        let doc = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                      policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(doc.string.contains("1 reasoning step"), "singular, not \"1 reasoning steps\"")
        XCTAssertFalse(doc.string.contains("This source record contains no display text."))
    }

    func testEmptyThinkingRunBreaksAtNewMarkerBoundary() {
        let run = (0..<4).map { _ in emptyThinking() }
        var messages = [msg("user", "go")] + run + [msg("assistant", "done")]
        // messages: [0]=user [1..4]=the run [5]=assistant. Space timestamps
        // 10s apart and plant the marker so the boundary lands INSIDE the
        // run (between indices 2 and 3), the case that actually exercises
        // the split -- not merely at the run's natural start.
        let base = messages[0].timestamp
        for i in 0..<messages.count { messages[i].timestamp = base.addingTimeInterval(Double(i) * 10) }
        let marker = base.addingTimeInterval(25)
        let boundary = ChatTranscriptView.firstNewBoundary(messages, marker: marker)
        XCTAssertEqual(boundary, 3, "sanity: the marker lands mid-run, not at the run's own start")
        let heads = TranscriptDoc.thinkingRunHeads(messages, boundary: boundary ?? -1)
        // The boundary index must never be swallowed into a run as a hidden
        // non-head member -- it starts its OWN run instead (mirrors
        // toolRunHeads' "Runs break at the New-marker boundary" contract).
        XCTAssertEqual(heads[boundary!], messages[boundary!].id)
        XCTAssertEqual(heads[1], messages[1].id, "the first sub-run (indices 1-2) keeps its own head")
        XCTAssertNotEqual(heads[1], heads[boundary!], "the boundary splits one run into two")
    }

    // Real thinking WITH text is completely unaffected: it still displays
    // its own content (never folded into the empty-run summary).
    func testEmptyThinkingFoldNeverAbsorbsThinkingWithRealText() {
        let messages = [msg("user", "go"), emptyThinking(),
                        msg("thinking", "a real thought"), emptyThinking(),
                        msg("assistant", "done")]
        // msg("thinking", ...) is role == "thinking" (the LIVE thinking role),
        // not role == "history_activity" -- isEmptyThinking only matches the
        // historical activity kind, so it cannot be absorbed by construction.
        let heads = TranscriptDoc.thinkingRunHeads(messages)
        XCTAssertEqual(heads.count, 2, "only the two empty history_activity records fold")
        let doc = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                      policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(doc.string.contains("a real thought"))
    }

    // End-to-end reproduction of the owner's excerpt: empty thinking steps,
    // an exec tool call with a huge heredoc, an encrypted send_message call,
    // a raw JSON tool output, and two real assistant messages buried among
    // them. The real messages must be trivially findable afterward, the
    // Fernet token and the heredoc body must never appear unexpanded, and
    // the old per-record filler line must be gone entirely.
    //
    // UPDATED (owner screenshot 2026-10-30, "why is a resumed Codex chat's
    // paged older history never condensing"): the tool_call/tool_output
    // pairs in this SAME fixture used to each render their own standalone
    // "Tool call: ... (partial history)" / "Saved tool output"
    // row -- condensing never reached them (see `isToolRunMember`'s doc
    // comment). They now fold into one combined step group, same as the
    // live-tool-run fold; the per-call "Encrypted agent message to ..."
    // summary moves behind that fold's expand arrow instead of always
    // showing, exactly like a live Bash command's input hides behind
    // "N steps" until expanded.
    @MainActor
    func testRealisticMixedCodexHistoryDoesNotBuryRealMessages() {
        // Pins the LEGACY look: the retained-inline-key refusal is the window-route policy (owner decision 2026-11-13).
        HarnessLookSwitch.think = .today; defer { HarnessLookSwitch.think = .shipped }
        let token = "gAAAAABq42Nh" + String(repeating: "Q", count: 120)
        let heredoc = "text(await tools.exec_command({cmd:\"python3 - <<'EOF'\n"
            + String(repeating: "print('line')\n", count: 200) + "EOF\"}))"
        let messages: [CommandemChat.ChatMessage] = [
            msg("user", "please reconcile the queue and report back"),
            emptyThinking(), emptyThinking(), emptyThinking(),
            historyActivity("tool_call", toolName: "exec", toolInput: heredoc),
            historyActivity("tool_output", text: #"{"chunk_id":1,"exit_code":0,"output":"done\nmore"}"#),
            emptyThinking(),
            historyActivity("tool_call", toolName: "send_message",
                toolInput: #"{"target":"queue_reconcile","message":"\#(token)"}"#),
            historyActivity("tool_output", text: #"{"chunk_id":2,"output":"ack"}"#),
            msg("assistant", "Reconciled the queue; 12 stale entries were removed."),
            msg("user", "thanks, anything else to flag?"),
            msg("assistant", "No, everything else checked out clean."),
        ]
        let firstToolCall = messages[4]
        let heads = TranscriptDoc.toolRunHeads(messages)
        XCTAssertEqual(heads.filter { $0.value == firstToolCall.id }.count, 5,
                       "the two tool_call/tool_output pairs, plus the thinking record sandwiched " +
                       "between them, fold into one run spanning indices 4...8")
        let doc = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                      policy: .init(canRetry: false, expanded: [], expandedTools: []))
        let text = doc.string
        XCTAssertTrue(text.contains("Reconciled the queue; 12 stale entries were removed."))
        XCTAssertTrue(text.contains("No, everything else checked out clean."))
        XCTAssertFalse(text.contains("This source record contains no display text."))
        XCTAssertFalse(text.contains(token), "the Fernet token must never appear, folded or not")
        XCTAssertFalse(text.contains("gAAAAA"))
        XCTAssertFalse(text.contains("print('line')"), "the heredoc body stays collapsed by default")
        XCTAssertTrue(text.contains("4 reasoning steps"),
                      "the three leading and one interleaved reasoning records fold together")
        XCTAssertFalse(text.contains("1 reasoning step"),
                       "the interleaved record must not become a separate encrypted singleton")
        XCTAssertTrue(text.contains("2 saved steps"), "the two tool invocations fold into one condensed step group")
        XCTAssertFalse(text.contains("Saved tool call: exec"),
                       "a folded tool_call no longer renders its own standalone title")
        XCTAssertFalse(text.contains("Saved tool output"),
                       "a folded tool_output no longer renders its own standalone title")
        XCTAssertFalse(text.contains("Encrypted agent message to queue_reconcile"),
                       "the per-call summary hides behind the fold, like any other tool run, until expanded")

        // Saved groups use bounded details; live tool groups retain inline expansion.
        let expanded = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                           policy: .init(canRetry: false, expanded: [], expandedTools: [],
                                                         expandedRuns: [firstToolCall.id]))
        XCTAssertFalse(expanded.string.contains("Encrypted agent message to queue_reconcile"),
                       "A retained inline key cannot bypass saved details")
        let detailRows = TranscriptDoc.savedRunDetailsMessages(firstToolCall.id, messages: messages, newMarker: nil)
        XCTAssertEqual(detailRows?.map(\.id), Array(messages[1...8]).map(\.id))
        let detail = detailRows.flatMap { SavedToolDetails.Fragment(messages: $0, initialRecordID: firstToolCall.id) }
        XCTAssertTrue(detail?.records.contains { $0.summary.contains("Encrypted agent message") } == true)
        XCTAssertFalse(detail?.records.contains { ($0.excerpt ?? "").contains(token) } == true)
    }

    @MainActor
    func testShippedCollapsedMixedCodexHistoryDoesNotBuryRealMessages() {
        let priorThink = HarnessLookSwitch.think
        HarnessLookSwitch.think = .shipped; defer { HarnessLookSwitch.think = priorThink }
        let token = "gAAAAABq42Nh" + String(repeating: "Q", count: 120)
        let heredoc = "text(await tools.exec_command({cmd:\"python3 - <<'EOF'\n"
            + String(repeating: "print('line')\n", count: 200) + "EOF\"}))"
        let messages: [CommandemChat.ChatMessage] = [
            msg("user", "please reconcile the queue and report back"),
            emptyThinking(), emptyThinking(), emptyThinking(),
            historyActivity("tool_call", toolName: "exec", toolInput: heredoc),
            historyActivity("tool_output", text: #"{"chunk_id":1,"exit_code":0,"output":"done\nmore"}"#),
            emptyThinking(),
            historyActivity("tool_call", toolName: "send_message",
                toolInput: #"{"target":"queue_reconcile","message":"\#(token)"}"#),
            historyActivity("tool_output", text: #"{"chunk_id":2,"output":"ack"}"#),
            msg("assistant", "Reconciled the queue; 12 stale entries were removed."),
            msg("user", "thanks, anything else to flag?"),
            msg("assistant", "No, everything else checked out clean."),
        ]
        let doc = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                      policy: .init(canRetry: false, expanded: [], expandedTools: []))
        let text = doc.string
        XCTAssertTrue(text.contains("Reconciled the queue; 12 stale entries were removed."))
        XCTAssertTrue(text.contains("No, everything else checked out clean."))
        XCTAssertFalse(text.contains("This source record contains no display text."))
        XCTAssertFalse(text.contains(token), "the Fernet token must never appear, folded or not")
        XCTAssertFalse(text.contains("gAAAAA"))
        XCTAssertFalse(text.contains("print('line')"), "the heredoc body stays collapsed by default")
        XCTAssertFalse(text.contains("Saved tool call: exec"))
        XCTAssertFalse(text.contains("Saved tool output"))
        XCTAssertFalse(text.contains("Encrypted agent message to queue_reconcile"))
        XCTAssertTrue(text.contains("saved step"), "the tool records fold into a saved-steps summary: " + text)
        XCTAssertTrue(text.contains("Show steps"), "the shipped summary offers Show steps: " + text)
        XCTAssertTrue(text.contains("reasoning step"), "the reasoning records fold into a summary: " + text)
    }

    // The literal owner trigger, isolated: a resumed Codex chat's PAGED
    // OLDER history alternated tool_call/tool_output/thinking one row per
    // step, forever -- never condensed, even though f4edd38ef folds the
    // LIVE equivalent (role == "tool"/"thinking"/"assistant"). RED on
    // current main (before this fix): `toolRunHeads` never groups these
    // rows at all, because `isToolRunMember`/`isRunPassThrough` only ever
    // matched `role == "tool"/"thinking"/"assistant"` -- a paged-history
    // row's role is the synthetic "history_activity"
    // (`ChatHistoryRows.message()`), so it could never become a run member
    // or a pass-through candidate regardless of its `historyActivityKind`.
    // GREEN after: the two tool calls fold into one condensed group and the
    // real final answer stays visible, unhidden.
    func testPagedCodexHistoryToolCallsCondenseLikeLiveToolRuns() {
        let messages: [CommandemChat.ChatMessage] = [
            msg("user", "go"),
            historyActivity("tool_call", toolName: "exec", toolInput: "pwd"),
            historyActivity("tool_output", text: "Script completed"),
            historyActivity("thinking", text: "**Drafting the reply**"),
            historyActivity("tool_call", toolName: "send_message",
                toolInput: #"{"target":"/root/queue","message":"gAAAAAredacted"}"#),
            historyActivity("tool_output", text: "Tool output"),
            msg("assistant", "All done."),
        ]
        let heads = TranscriptDoc.toolRunHeads(messages)
        XCTAssertEqual(Set(heads.values).count, 1,
                       "RED on current main: paged-history rows never become run members at all, " +
                       "so each prints its own row forever")
        let doc = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                      policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(doc.string.contains("2 saved steps"), "the two tool calls fold into one condensed group")
        XCTAssertTrue(doc.string.contains("exec"), "the folded label names the tools that ran")
        XCTAssertTrue(doc.string.contains("send_message"))
        XCTAssertFalse(doc.string.contains("Saved tool call: exec"))
        XCTAssertFalse(doc.string.contains("Saved tool output"))
        XCTAssertTrue(doc.string.contains("Drafting the reply"),
                      "the sandwiched thinking row still displays inline, never absorbed")
        XCTAssertTrue(doc.string.contains("All done."), "the real final answer stays visible")
    }

    // Owner report 2026-10-30/31, exact shape: a condensed "⚙ 12 steps" tool
    // run, THEN six consecutive "Saved reasoning / **...**" rows
    // printed one per row (raw, unstripped markdown bold), THEN an assistant
    // message, then more such rows. CONVICTED mechanism: `thinkingRunHeads`
    // (then still `emptyThinkingRunHeads`) only ever folded EMPTY thinking
    // records -- a run of READABLE ones had real text, so `isEmptyThinking`
    // excluded every member and the run simply never formed. RED on current
    // main: each of the six rows is its own 1-member "run" (heads.isEmpty);
    // GREEN after: all six fold into one "6 reasoning steps" group.
    func testSixConsecutiveReadableThinkingRowsCondenseToOneReasoningGroup() {
        let topics = ["Checking source documentation", "Checking SSH alias configuration",
                      "Reviewing the deploy script", "Confirming the target host",
                      "Validating the rollback plan", "Drafting the final summary"]
        let run = topics.map { historyActivity("thinking", text: "**\($0)**") }
        let messages = [msg("user", "deploy the latest build")] + run
            + [msg("assistant", "Deployed successfully; rollback plan is in place.")]
        let heads = TranscriptDoc.thinkingRunHeads(messages)
        XCTAssertEqual(Set(heads.values).count, 1,
                       "RED on current main: readable thinking rows never fold at all, " +
                       "so six in a row print six separate rows")
        XCTAssertEqual(heads.count, 6, "all six readable thinking records belong to the one run")
        let doc = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                      policy: .init(canRetry: false, expanded: [], expandedTools: []))
        let text = doc.string
        XCTAssertTrue(text.contains("6 reasoning steps"), "one combined summary line names the count")
        XCTAssertEqual(text.components(separatedBy: "Saved reasoning").count - 1, 0,
                       "the per-row title is not repeated six times -- folded into the summary instead")
        XCTAssertFalse(text.contains("**"), "no literal, unstripped markdown bold markers survive the fold")
        XCTAssertTrue(text.contains("Deployed successfully; rollback plan is in place."),
                      "the real narration/answer stays visible, never folded")
    }

    // The shipped counterparts of the two legacy tests around this one: a saved run expands IN PLACE, in
    // plain text (no literal asterisks), an encrypted payload stays a summary and its token never prints,
    // and a heredoc body never prints either (one capped line per record).
    @MainActor
    func testShippedSavedRunsExpandInPlaceInPlainTextAndNeverPrintSecretsOrBodies() {
        let run = [historyActivity("thinking", text: "**Checking source documentation**"),
                   historyActivity("thinking", text: "**Checking SSH alias configuration**")]
        let reasoning = [msg("user", "go")] + run + [msg("assistant", "done")]
        let open = TranscriptDoc.build(reasoning, style: style, newMarker: nil,
            policy: .init(canRetry: false, expanded: [], expandedTools: [], expandedRuns: [run[0].id])).string
        XCTAssertTrue(open.contains("Saved reasoning"))
        XCTAssertTrue(open.contains("Checking source documentation") && open.contains("Checking SSH alias configuration"))
        XCTAssertFalse(open.contains("**"), "markdown bold markers never show literally")

        let token = "gAAAAABq42Nh" + String(repeating: "Q", count: 120)
        let heredoc = "text(await tools.exec_command({cmd:\"python3 - <<'EOF'\n"
            + String(repeating: "print('line')\n", count: 200) + "EOF\"}))"
        let call = historyActivity("tool_call", toolName: "exec", toolInput: heredoc)
        let tools: [CommandemChat.ChatMessage] = [
            msg("user", "please reconcile the queue"), call,
            historyActivity("tool_output", text: #"{"chunk_id":1,"exit_code":0,"output":"done\nmore"}"#),
            historyActivity("tool_call", toolName: "send_message",
                toolInput: #"{"target":"queue_reconcile","message":"\#(token)"}"#),
            historyActivity("tool_output", text: #"{"chunk_id":2,"output":"ack"}"#),
            msg("assistant", "Reconciled the queue."),
        ]
        let expanded = TranscriptDoc.build(tools, style: style, newMarker: nil,
            policy: .init(canRetry: false, expanded: [], expandedTools: [], expandedRuns: [call.id])).string
        XCTAssertTrue(expanded.contains("Saved steps"), expanded)
        XCTAssertTrue(expanded.contains("Encrypted agent message to queue_reconcile"), "the per-call summary shows once expanded")
        XCTAssertFalse(expanded.contains(token), "the Fernet token must never appear, folded or not")
        XCTAssertFalse(expanded.contains("gAAAAA"))
        XCTAssertLessThanOrEqual(expanded.components(separatedBy: "print('line')").count - 1, 12,
                                 "one capped line per record: the heredoc body is not dumped")
        XCTAssertTrue(expanded.contains("Reconciled the queue."))
        XCTAssertTrue(expanded.contains("in a window"), "the reader stays the route to the full records")
    }

    // Saved reasoning uses the same bounded details resource, while its main
    // document header remains compact and live thinking keeps inline expansion.
    @MainActor
    func testSavedReadableThinkingDetailsShowsPlainTextNotLiteralAsterisks() {
        // Pins the LEGACY look (owner decision 2026-11-13: saved runs expand in place, live thinking is a
        // timeline). The window route and the old thinking groups remain under HarnessLookSwitch.think == .today.
        HarnessLookSwitch.think = .today; defer { HarnessLookSwitch.think = .shipped }
        let run = [historyActivity("thinking", text: "**Checking source documentation**"),
                   historyActivity("thinking", text: "**Checking SSH alias configuration**")]
        let messages = [msg("user", "go")] + run + [msg("assistant", "done")]
        let head = run[0].id
        let collapsed = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                            policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertFalse(collapsed.string.contains("Checking source documentation"),
                       "collapsed: individual content hides behind the fold")
        let expanded = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                           policy: .init(canRetry: false, expanded: [], expandedTools: [],
                                                         expandedRuns: [head]))
        XCTAssertFalse(expanded.string.contains("Checking source documentation"))
        let detailRows = TranscriptDoc.savedRunDetailsMessages(head, messages: messages, newMarker: nil)
        XCTAssertEqual(detailRows?.map(\.id), run.map(\.id))
        let detail = detailRows.flatMap { SavedToolDetails.Fragment(messages: $0, initialRecordID: head) }
        XCTAssertTrue(detail?.records.contains { $0.summary.contains("Checking source documentation") } == true)
        XCTAssertTrue(detail?.records.contains { $0.summary.contains("Checking SSH alias configuration") } == true)
        XCTAssertFalse(detail?.records.contains { $0.summary.contains("**") || ($0.excerpt ?? "").contains("**") } == true)
    }

    // A SINGLE readable thinking row does NOT fold -- unlike the all-empty
    // case, it has real content, and the owner's own 2026-09-13 decision
    // ("i want to see the thinking messages displayed... separated from the
    // other steps") already established thinking shows its own visible row
    // by default. Folding one row into one row buys nothing (the same bar
    // `toolRunHeads` already holds live tool runs to).
    func testSingleReadableThinkingRowStaysItsOwnRowUnlikeARun() {
        let messages = [msg("user", "go"), historyActivity("thinking", text: "**Just one thought**"),
                        msg("assistant", "done")]
        let heads = TranscriptDoc.thinkingRunHeads(messages)
        XCTAssertTrue(heads.isEmpty, "a single readable thinking row keeps its own row")
        let doc = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                      policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(doc.string.contains("Just one thought"), "still displays inline, markers stripped")
        XCTAssertFalse(doc.string.contains("**"), "markdown bold markers never show literally")
        XCTAssertFalse(doc.string.contains("reasoning steps"), "a lone row never reads as a fold summary")
    }

    // A mixed run (empty + readable, consecutive) folds as ONE group the
    // moment either sub-rule is satisfied, matching "the same compact
    // treatment as encrypted reasoning" for the whole adjacent block.
    func testMixedEmptyAndReadableThinkingRunFoldsTogether() {
        let messages = [msg("user", "go"), emptyThinking(), emptyThinking(),
                        historyActivity("thinking", text: "**A real thought at last**"),
                        msg("assistant", "done")]
        let heads = TranscriptDoc.thinkingRunHeads(messages)
        XCTAssertEqual(Set(heads.values).count, 1, "the empty pair and the readable row fold as one run")
        XCTAssertEqual(heads.count, 3)
        let doc = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                      policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(doc.string.contains("3 reasoning steps"), "one combined count across the mix")
    }
}
