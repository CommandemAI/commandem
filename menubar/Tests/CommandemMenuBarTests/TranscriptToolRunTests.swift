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
extension TranscriptToolRunTests {
    func testThinkingSeparatesRunsAndDisplaysBetweenFolds() {
        let block = (0..<3).map { _ in tool() } + [msg("thinking", "the pivotal idea")]
            + (0..<2).map { _ in tool() }
        let messages = [msg("user", "go")] + block + [msg("assistant", "ok")]
        let heads = TranscriptDoc.toolRunHeads(messages)
        XCTAssertEqual(Set(heads.values).count, 2,
                       "the thought splits the tools into two folds")
        XCTAssertEqual(heads.count, 5, "only the five tool rows fold")
        let folded = TranscriptDoc.build(messages, style: style, newMarker: nil,
                                         policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(folded.string.contains("the pivotal idea"),
                      "the thought is DISPLAYED between the folds, not absorbed")
        XCTAssertTrue(folded.string.contains("3 steps") && folded.string.contains("2 steps"),
                      "fold - thought - fold reads as narrative")
        XCTAssertFalse(folded.string.contains("1 thought"),
                       "summaries no longer count thoughts")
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
/// "Thinking (partial history) / This source record contains no display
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
        let heads = TranscriptDoc.emptyThinkingRunHeads(messages)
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
        let heads = TranscriptDoc.emptyThinkingRunHeads(messages)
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
        let heads = TranscriptDoc.emptyThinkingRunHeads(messages, boundary: boundary ?? -1)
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
        let heads = TranscriptDoc.emptyThinkingRunHeads(messages)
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
    func testRealisticMixedCodexHistoryDoesNotBuryRealMessages() {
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
        XCTAssertTrue(text.contains("3 reasoning steps"), "the three empty thinking records fold together")
        XCTAssertTrue(text.contains("Encrypted agent message to queue_reconcile"))
    }
}
