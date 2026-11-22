import AppKit
import XCTest
@testable import CommandemMenuBar

/// Design review 14: the colour layer's deterministic pieces. Everything here
/// is attributes, paragraph styles or drawing in the document; none of it adds
/// a per-row view.
@MainActor
final class ChatColourLayerTests: XCTestCase {

    private func style(_ level: ChatColourLevel, dark: Bool = true) -> TranscriptDoc.Style {
        var s = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Claude")
        s.colour = level
        s.dark = dark
        s.showStamp = false
        return s
    }

    // MARK: Tool families

    func testToolFamilyMapping() {
        for n in ["Read", "Grep", "Glob", "WebFetch", "WebSearch"] { XCTAssertEqual(ToolFamily.of(n), .look, n) }
        for n in ["Edit", "Write", "MultiEdit", "NotebookEdit"] { XCTAssertEqual(ToolFamily.of(n), .change, n) }
        for n in ["Bash", "Task"] { XCTAssertEqual(ToolFamily.of(n), .act, n) }
        // Unknown and non-Claude tool names stay on the neutral gear.
        for n in ["shell", "apply_patch", "run_shell_command", "SomethingNew"] { XCTAssertEqual(ToolFamily.of(n), .other, n) }
        XCTAssertEqual(ToolFamily.look.glyph, "\u{25C7}")
        XCTAssertEqual(ToolFamily.change.glyph, "\u{270E}")
        XCTAssertEqual(ToolFamily.act.glyph, "\u{276F}")
        XCTAssertEqual(ToolFamily.other.glyph, "\u{2699}")
        XCTAssertEqual(ToolFamily.verb("Read"), "Read")
        XCTAssertEqual(ToolFamily.verb("Grep"), "Searched")
        XCTAssertEqual(ToolFamily.verb("WebFetch"), "Fetched")
        XCTAssertEqual(ToolFamily.verb("Edit"), "Edited")
        XCTAssertEqual(ToolFamily.verb("Write"), "Wrote")
        XCTAssertEqual(ToolFamily.verb("Bash"), "Ran")
        XCTAssertNil(ToolFamily.verb("apply_patch"), "an unmapped tool keeps its raw name")
    }

    func testOnlyAFailedOutcomeIsRedAndANeutralExitStaysMeta() {
        XCTAssertEqual(ToolOutcome.failed.token, .bad)
        XCTAssertEqual(ToolOutcome.ok.token, .good)
        XCTAssertEqual(ToolOutcome.running.token, .info)
        XCTAssertEqual(ToolOutcome.neutral("exit 1").token, .meta, "an ordinary non-zero exit is not an alarm")
        XCTAssertEqual(ToolOutcome.neutral("exit 1").mark, "exit 1")
    }

    private func toolMessage(_ name: String, input: String = "", error: Bool = false) -> CommandemChat.ChatMessage {
        var m = CommandemChat.ChatMessage(role: "tool", text: "", toolID: UUID().uuidString, toolName: name)
        m.toolInput = input
        m.toolResult = error ? "boom" : "ok"
        m.toolError = error
        return m
    }

    func testToolRowColoursOnlyTheMarkAtCalmAndAddsFamilyHuesAtBalanced() throws {
        let failed = toolMessage("Bash", input: "go test", error: true)
        for level in [ChatColourLevel.calm, .balanced] {
            let s = style(level)
            let f = TranscriptDoc.fragment(failed, style: s)
            let ns = f.string as NSString
            let mark = ns.range(of: "\u{2715}")
            let markColour = try XCTUnwrap(f.attribute(.foregroundColor, at: mark.location, effectiveRange: nil) as? NSColor)
            XCTAssertEqual(markColour, s.palette.color(.bad), "\(level): the mark is bad")
            let target = ns.range(of: "go test")
            let targetColour = try XCTUnwrap(f.attribute(.foregroundColor, at: target.location, effectiveRange: nil) as? NSColor)
            XCTAssertNotEqual(targetColour, s.palette.color(.bad), "\(level): the target is never red")
            XCTAssertEqual(targetColour, s.palette.color(.meta))
        }
        let s = style(.balanced)
        let f = TranscriptDoc.fragment(toolMessage("Read", input: ""), style: s)
        XCTAssertTrue(f.string.hasPrefix("\u{25C7} Read"), f.string)
        let glyph = try XCTUnwrap(f.attribute(.foregroundColor, at: 0, effectiveRange: nil) as? NSColor)
        XCTAssertEqual(glyph, s.palette.color(.toolLook))
        // Calm keeps the original gear row.
        XCTAssertTrue(TranscriptDoc.fragment(toolMessage("Read"), style: style(.calm)).string.hasPrefix("\u{2699} Read"))
    }

    // MARK: Step summary

    func testStepSummaryNamesFamiliesInPlainWordsAndOnlyTheFailureIsRed() {
        let names = Array(repeating: "Read", count: 4) + Array(repeating: "Edit", count: 2)
            + Array(repeating: "Bash", count: 3)
        let segs = StepSummary.segments(toolNames: names, failed: 1)
        XCTAssertEqual(StepSummary.plain(segs),
            "\u{25C7} Read 4 files  \u{00B7}  \u{270E} Edited 2  \u{00B7}  \u{276F} Ran 3 commands  \u{00B7}  \u{2715} 1 failed")
        XCTAssertEqual(segs.filter { $0.token == .bad }.map(\.text), ["1 failed"])
        XCTAssertEqual(segs.first?.token, .toolLook)
        XCTAssertEqual(StepSummary.plain(StepSummary.segments(toolNames: ["Read"], failed: 0)), "\u{25C7} Read 1 file")
        XCTAssertEqual(StepSummary.plain(StepSummary.segments(toolNames: ["Grep", "Read"], failed: 0)), "\u{25C7} Looked up 2")
        XCTAssertEqual(StepSummary.plain(StepSummary.segments(toolNames: ["Bash", "Task"], failed: 0)),
                       "\u{276F} Ran 1 command, Started 1 agent")
        XCTAssertEqual(StepSummary.plain(StepSummary.segments(toolNames: ["apply_patch", "apply_patch"], failed: 0)),
                       "\u{2699} apply_patch \u{00D7}2")
    }

    func testFoldedRunLineRendersThatSummaryAndNeverReddensTheWholeLabel() throws {
        var msgs = [CommandemChat.ChatMessage(role: "user", text: "go")]
        msgs += [toolMessage("Read", input: "a.go"), toolMessage("Read", input: "b.go"),
                 toolMessage("Edit", input: "a.go"), toolMessage("Bash", input: "go test", error: true)]
        let s = style(.balanced)
        let doc = TranscriptDoc.build(msgs, style: s, newMarker: nil)
        let text = doc.string as NSString
        XCTAssertTrue(text.contains("Read 2 files"), doc.string)
        let failed = text.range(of: "1 failed")
        XCTAssertNotEqual(failed.location, NSNotFound)
        let bad = try XCTUnwrap(doc.attribute(.foregroundColor, at: failed.location, effectiveRange: nil) as? NSColor)
        XCTAssertEqual(bad, s.palette.color(.bad))
        let read = text.range(of: "Read 2 files")
        let ink = try XCTUnwrap(doc.attribute(.foregroundColor, at: read.location, effectiveRange: nil) as? NSColor)
        XCTAssertEqual(ink, s.palette.color(.meta), "the words stay meta")
        // Off-surface: the original "N steps" wording and red-label behaviour.
        var off = style(.off)
        off.colour = .off
        XCTAssertTrue(TranscriptDoc.build(msgs, style: off, newMarker: nil).string.contains("steps"))
    }

    // MARK: Callouts

    func testCalloutTriggersAreDeterministic() {
        let blocks = MarkdownText.cachedBlocks("Which one?\n\n```options\nA\nB\n```\n\nafterwards")
        XCTAssertTrue(Callout.precedesOptions(blocks, at: 0))
        XCTAssertFalse(Callout.precedesOptions(blocks, at: 1))
        XCTAssertFalse(Callout.precedesOptions(MarkdownText.cachedBlocks("Hello?\n\n```go\nx\n```"), at: 0),
                       "an ordinary code fence is not a choice")
        XCTAssertEqual(Callout.alertKind("[!NOTE]\nbody"), "NOTE")
        XCTAssertEqual(Callout.alertKind("> [!WARNING]\nbody"), "WARNING")
        XCTAssertEqual(Callout.alertKind("[!important] x"), nil, "the marker is its own line")
        XCTAssertNil(Callout.alertKind("a plain quote"))
        XCTAssertTrue(Callout.endsWithQuestion("Shall I proceed?"))
        XCTAssertFalse(Callout.endsWithQuestion("Done."))
    }

    private func calloutRanges(_ f: NSAttributedString) -> [NSRange] {
        var out: [NSRange] = []
        f.enumerateAttribute(TranscriptDoc.blockAttr, in: NSRange(location: 0, length: f.length)) { v, r, _ in
            if let d = v as? BlockDecoration, d.kind == .callout { out.append(r) }
        }
        return out
    }

    func testQuestionBeforeOptionsGetsACalloutAtEveryLevelButAQuestionMarkAloneOnlyAtVivid() {
        let withOptions = CommandemChat.ChatMessage(role: "assistant",
            text: "Which approach do you prefer\n\n```options\nOne\nTwo\n```\n")
        let plainQuestion = CommandemChat.ChatMessage(role: "assistant", text: "Intro.\n\nShall we continue?")
        for level in [ChatColourLevel.calm, .balanced, .vivid] {
            XCTAssertEqual(calloutRanges(TranscriptDoc.fragment(withOptions, style: style(level))).count, 1, "\(level)")
        }
        XCTAssertEqual(calloutRanges(TranscriptDoc.fragment(plainQuestion, style: style(.balanced))).count, 0,
                       "the question-mark heuristic is not deterministic, so not below Vivid")
        XCTAssertEqual(calloutRanges(TranscriptDoc.fragment(plainQuestion, style: style(.vivid))).count, 1)
        XCTAssertEqual(calloutRanges(TranscriptDoc.fragment(withOptions, style: style(.off))).count, 0)
        let alert = CommandemChat.ChatMessage(role: "assistant", text: "> [!WARNING]\n> be careful here\n")
        XCTAssertEqual(calloutRanges(TranscriptDoc.fragment(alert, style: style(.calm))).count, 1)
    }

    // MARK: Status words (strict, Vivid only)

    func testStatusWordMatchingIsStrict() {
        func tokens(_ t: String, _ c: StatusWords.Context) -> [String] {
            StatusWords.runs(in: t, context: c).map { (t as NSString).substring(with: $0.range) }
        }
        XCTAssertEqual(tokens("Build PASSED and TODO remains", .prose), ["PASSED", "TODO"])
        XCTAssertEqual(tokens("this is an error in the middle", .prose), [], "mid-sentence lower case stays ink")
        XCTAssertEqual(tokens("Tests: passed", .prose), ["passed"], "after a colon at line end")
        XCTAssertEqual(tokens("passed the review quickly", .listItem), ["passed"], "first word of a list item")
        XCTAssertEqual(tokens("We passed", .listItem), [])
        XCTAssertEqual(tokens("failed", .tableCell), ["failed"])
        XCTAssertEqual(tokens("failed twice", .tableCell), [], "only a WHOLE cell")
        XCTAssertEqual(tokens("\u{2713} done \u{2715} no", .prose), ["\u{2713}", "\u{2715}"])
        let tok = StatusWords.runs(in: "FAILED and PASSED", context: .prose).map(\.token)
        XCTAssertEqual(tok, [.bad, .good])
        XCTAssertTrue(StatusWords.runs(in: String(repeating: "PASS ", count: 5000), context: .prose).isEmpty,
                      "a block over the cap is skipped")
        XCTAssertLessThanOrEqual(StatusWords.runs(in: String(repeating: "OK ", count: 500), context: .prose).count, 60)
    }

    func testStatusWordsAreColouredOnlyAtVivid() throws {
        let m = CommandemChat.ChatMessage(role: "assistant", text: "The run was PASSED today.")
        func colour(_ level: ChatColourLevel) throws -> NSColor {
            let f = TranscriptDoc.fragment(m, style: style(level))
            let r = (f.string as NSString).range(of: "PASSED")
            return try XCTUnwrap(f.attribute(.foregroundColor, at: r.location, effectiveRange: nil) as? NSColor)
        }
        XCTAssertEqual(try colour(.balanced), NSColor.labelColor)
        XCTAssertEqual(try colour(.vivid), style(.vivid).palette.color(.good))
    }

    func testInlineCodeIsNeverTintedByStatusWordsOrFigures() throws {
        let m = CommandemChat.ChatMessage(role: "assistant", text: "Run `ERROR` and `12ms` then ERROR took 12ms.")
        let s = style(.vivid)
        let f = TranscriptDoc.fragment(m, style: s)
        let ns = f.string as NSString
        func ink(_ r: NSRange) throws -> NSColor {
            try XCTUnwrap(f.attribute(.foregroundColor, at: r.location, effectiveRange: nil) as? NSColor)
        }
        let codeError = ns.range(of: "ERROR"), codeFigure = ns.range(of: "12ms")
        let proseError = ns.range(of: "ERROR", options: [], range: NSRange(location: codeError.upperBound, length: ns.length - codeError.upperBound))
        XCTAssertNotEqual(try ink(codeError), s.palette.color(.bad), "ERROR inside backticks stays code ink")
        XCTAssertNotEqual(try ink(codeFigure), s.palette.color(.synNumber), "12ms inside backticks stays code ink")
        XCTAssertEqual(try ink(proseError), s.palette.color(.bad), "the same word in prose is tinted")
    }

    // MARK: Diff

    func testDiffLinesClassifyAndColour() throws {
        XCTAssertEqual(TranscriptDoc.diffLineKind("+added"), .add)
        XCTAssertEqual(TranscriptDoc.diffLineKind("-removed"), .del)
        XCTAssertEqual(TranscriptDoc.diffLineKind("+++ b/file.go"), .file)
        XCTAssertEqual(TranscriptDoc.diffLineKind("--- a/file.go"), .file)
        XCTAssertEqual(TranscriptDoc.diffLineKind("@@ -1,2 +1,3 @@"), .hunk)
        XCTAssertEqual(TranscriptDoc.diffLineKind(" context"), .context)
        let src = "--- a/f.go\n+++ b/f.go\n@@ -1 +1 @@\n-old\n+new\n context"
        let s = style(.balanced)
        let out = TranscriptDoc.paletteCode(src, language: "diff", style: s)
        func ink(_ needle: String) throws -> NSColor {
            let r = (out.string as NSString).range(of: needle)
            return try XCTUnwrap(out.attribute(.foregroundColor, at: r.location, effectiveRange: nil) as? NSColor)
        }
        XCTAssertEqual(try ink("+new"), s.palette.color(.diffAdd))
        XCTAssertEqual(try ink("-old"), s.palette.color(.diffDel))
        XCTAssertEqual(try ink("context"), NSColor.labelColor)
        // The file line is a pill (own attribute), the +/- lines have no band below Vivid.
        let file = (out.string as NSString).range(of: "+++ b/f.go")
        XCTAssertEqual((out.attribute(TranscriptDoc.bandAttr, at: file.location, effectiveRange: nil) as? BandDecoration)?.kind, .pill)
        let added = (out.string as NSString).range(of: "+new")
        XCTAssertNil(out.attribute(TranscriptDoc.bandAttr, at: added.location, effectiveRange: nil))
        let vivid = TranscriptDoc.paletteCode(src, language: "diff", style: style(.vivid))
        XCTAssertEqual((vivid.attribute(TranscriptDoc.bandAttr, at: added.location, effectiveRange: nil) as? BandDecoration)?.kind, .line)
        // Calm: no diff colouring at all.
        let calm = TranscriptDoc.paletteCode(src, language: "diff", style: style(.calm))
        XCTAssertEqual(calm.attribute(.foregroundColor, at: added.location, effectiveRange: nil) as? NSColor, NSColor.labelColor)
    }

    // MARK: Rail, answer suffix, table band

    private func decorations(_ f: NSAttributedString) -> [BubbleDecoration] {
        var out: [BubbleDecoration] = []
        f.enumerateAttribute(TranscriptDoc.bubbleAttr, in: NSRange(location: 0, length: f.length)) { v, _, _ in
            if let d = v as? BubbleDecoration { out.append(d) }
        }
        return out
    }

    func testRailOnlyAtBalancedUpAndOnlyForDocumentLooks() {
        let agent = CommandemChat.ChatMessage(role: "assistant", text: "reply")
        var look = TranscriptLookPrefs.Values()
        look.userFill = .stripe; look.measure = 640; look.column = .centered
        for (level, expectRail) in [(ChatColourLevel.calm, false), (.balanced, true), (.vivid, true)] {
            var s = style(level); s.apply(look: look); s.colour = level
            XCTAssertEqual(decorations(TranscriptDoc.fragment(agent, style: s)).first?.rail != nil, expectRail, "\(level)")
        }
        // A bubble look draws no rail (a rail beside a bubble is two systems).
        var bubble = style(.balanced)
        var conv = TranscriptLookPrefs.Values(); conv.userFill = .tint; conv.agentFill = .soft; conv.measure = 680
        bubble.apply(look: conv); bubble.colour = .balanced
        XCTAssertNil(decorations(TranscriptDoc.fragment(agent, style: bubble)).first?.rail)
    }

    func testFinalAnswerOfAClosedTurnGetsTheHeaderSuffixOnce() {
        let u1 = CommandemChat.ChatMessage(role: "user", text: "one")
        let note = CommandemChat.ChatMessage(role: "assistant", text: "looking")
        let t1 = toolMessage("Read"), t2 = toolMessage("Bash")
        let answer = CommandemChat.ChatMessage(role: "assistant", text: "the answer")
        let u2 = CommandemChat.ChatMessage(role: "user", text: "two")
        let msgs = [u1, note, t1, t2, answer, u2]
        XCTAssertEqual(TranscriptDoc.finalAnswerSteps(msgs), [4: 2])
        XCTAssertEqual(TranscriptDoc.finalAnswerSteps([u1, note, t1, answer]), [:], "an open turn is never labelled")
        XCTAssertEqual(TranscriptDoc.finalAnswerSteps([u1, answer, u2]), [:], "no steps, nothing to add")
        let doc = TranscriptDoc.build(msgs, style: style(.balanced), newMarker: nil).string
        XCTAssertEqual(doc.components(separatedBy: "answer \u{00B7} 2 steps").count - 1, 1, doc)
        XCTAssertFalse(TranscriptDoc.build(msgs, style: style(.calm), newMarker: nil).string.contains("answer \u{00B7}"))
    }

    func testTableHeaderBandAndMetaInkAtBalanced() throws {
        let m = CommandemChat.ChatMessage(role: "assistant", text: "| name | state |\n| --- | --- |\n| a | passed |\n| b | failed |\n")
        let s = style(.balanced)
        let f = TranscriptDoc.fragment(m, style: s)
        let r = (f.string as NSString).range(of: "name")
        XCTAssertEqual((f.attribute(TranscriptDoc.bandAttr, at: r.location, effectiveRange: nil) as? BandDecoration)?.kind, .line)
        XCTAssertEqual(f.attribute(.foregroundColor, at: r.location, effectiveRange: nil) as? NSColor, s.palette.color(.meta))
        XCTAssertEqual((f.attribute(TranscriptDoc.bandAttr, at: r.location, effectiveRange: nil) as? BandDecoration)?.isHeader, true)
        let off = TranscriptDoc.fragment(m, style: style(.calm))
        // The header band is structure, not colour: it draws at every level since
        // 8949c2f14 (zebra rows). Only the meta ink belongs to the colour layer.
        let offAt = (off.string as NSString).range(of: "name").location
        XCTAssertEqual((off.attribute(TranscriptDoc.bandAttr, at: offAt, effectiveRange: nil) as? BandDecoration)?.isHeader, true)
        XCTAssertNotEqual(off.attribute(.foregroundColor, at: offAt, effectiveRange: nil) as? NSColor, s.palette.color(.meta),
                          "calm keeps the header in body ink")
    }

    func testListMarkerAndQuoteBarAccentFromBalanced() throws {
        let m = CommandemChat.ChatMessage(role: "assistant", text: "- first\n- second\n\n> quoted\n")
        func marker(_ level: ChatColourLevel) throws -> NSColor {
            let f = TranscriptDoc.fragment(m, style: style(level))
            // The marker sits two characters before the item text ("• first").
            return try XCTUnwrap(f.attribute(.foregroundColor, at: (f.string as NSString).range(of: "first").location - 2, effectiveRange: nil) as? NSColor)
        }
        XCTAssertEqual(try marker(.balanced), style(.balanced).palette.color(.you))
        XCTAssertNotEqual(try marker(.calm), style(.calm).palette.color(.you))
    }

    func testHeadingAccentOnlyAtVivid() throws {
        let m = CommandemChat.ChatMessage(role: "assistant", text: "# Big\n\n### small\n")
        func ink(_ level: ChatColourLevel, _ word: String) throws -> NSColor {
            let f = TranscriptDoc.fragment(m, style: style(level))
            return try XCTUnwrap(f.attribute(.foregroundColor, at: (f.string as NSString).range(of: word).location, effectiveRange: nil) as? NSColor)
        }
        XCTAssertEqual(try ink(.vivid, "Big"), style(.vivid).palette.color(.heading))
        XCTAssertEqual(try ink(.vivid, "small"), NSColor.labelColor, "only H1 and H2 take the accent")
        XCTAssertEqual(try ink(.balanced, "Big"), NSColor.labelColor)
    }

    func testEveryColourLevelBuildsEveryFixtureWithoutAViewOrAnAttachment() {
        // The document rule: attributes only. No NSTextAttachment anywhere.
        let md = "# T\n\n- a\n- b\n\n| a | b |\n| - | - |\n| 1 | OK |\n\n```diff\n+x\n-y\n```\n\n> [!NOTE]\n> hi\n\nQ?\n"
        for level in ChatColourLevel.allCases {
            let f = TranscriptDoc.fragment(CommandemChat.ChatMessage(role: "assistant", text: md), style: style(level))
            var attachments = 0
            f.enumerateAttribute(.attachment, in: NSRange(location: 0, length: f.length)) { v, _, _ in if v != nil { attachments += 1 } }
            XCTAssertEqual(attachments, 0, "\(level)")
        }
    }
}
