import AppKit
import XCTest
@testable import CommandemMenuBar

/// Contract tests for the TextKit settled-transcript surface (phase 146
/// endgame): the document builder is pure + cached, so the parts a wedge or
/// a drift could silently break are pinned here -- fold honored, tool rows
/// one-line, dividers placed by the same logic the row path uses, the doc
/// key stable per content, the split math bounded.
final class TranscriptDocTests: XCTestCase {

    private var style: TranscriptDoc.Style { .init(bodySize: 13, designName: "System") }

    private func msg(_ role: String, _ text: String) -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: role, text: text)
    }

    func testToolRowIsOneLineSummary() {
        var m = CommandemChat.ChatMessage(role: "tool", text: "", toolID: "t1", toolName: "Bash")
        m.toolInput = "go test ./..."
        m.toolResult = "ok"
        let s = TranscriptDoc.fragment(m, style: style).string
        XCTAssertTrue(s.contains("⚙ Bash"))
        XCTAssertTrue(s.contains("✓"))
        XCTAssertLessThanOrEqual(s.filter { $0 == "\n" }.count, 2,
                                 "a settled tool row is a summary line, never the result body")
        XCTAssertFalse(s.contains("ok\n"), "the tool RESULT body must not render in the doc")
    }

    func testRunningAgentRowShowsSubagentProgressUntilResult() {
        var m = CommandemChat.ChatMessage(role: "tool", text: "", toolID: "t1", toolName: "Agent")
        m.toolInput = #"{"description":"audit","subagent_type":"general-purpose"}"#
        m.toolProgress = "Bash: Running ls /tmp (2 tools, 1m 5s)"
        let running = TranscriptDoc.fragment(m, style: style).string
        XCTAssertTrue(running.contains("Running ls /tmp (2 tools, 1m 5s)"), running)
        var changed = m
        changed.toolProgress = "Read: x"
        XCTAssertNotEqual(TranscriptDoc.docKey([m], style: style, newMarker: nil),
                          TranscriptDoc.docKey([changed], style: style, newMarker: nil),
                          "a progress change must invalidate the cached document")
        m.toolResult = "done"
        XCTAssertFalse(TranscriptDoc.fragment(m, style: style).string.contains("Running ls /tmp"),
                       "progress disappears once the result lands")
    }

    func testDeclinedQuestionIsNeutralNotRed() {
        var m = CommandemChat.ChatMessage(role: "tool", text: "", toolID: "t2",
                                        toolName: "AskUserQuestion")
        m.toolResult = "declined"
        m.toolError = true
        let s = TranscriptDoc.fragment(m, style: style).string
        XCTAssertTrue(s.contains("?"), "declined question renders neutral (parity with toolRow)")
    }

    func testFoldContractHonored() {
        let long = String(repeating: "line of content\n", count: 400)
        let s = TranscriptDoc.fragment(msg("assistant", long), style: style).string
        XCTAssertTrue(s.contains("… folded"), "over-fold content names its elision")
        XCTAssertLessThan(s.count, long.count, "the doc renders the folded preview, not the full text")
    }

    // The elision line IS the expand affordance (owner report 2026-08-28:
    // folds were un-expandable -- the hover bar is flaky and the inline action
    // line is opt-in, so the doc's folded messages had no working toggle).
    // Pin BOTH halves: the folded fragment carries a "Show full message" link
    // routing the "fold" action for that message id, and a policy-expanded
    // build renders the full body plus a "Fold" link back.
    func testFoldedElisionLineCarriesExpandLink() {
        let long = String(repeating: "line of content\n", count: 400)
        let m = msg("assistant", long)
        let frag = TranscriptDoc.fragment(m, style: style)
        XCTAssertTrue(frag.string.contains("Show full message"),
                      "the elision line must carry the expand affordance")
        var foundLink = false
        frag.enumerateAttribute(.link, in: NSRange(location: 0, length: frag.length)) { v, _, _ in
            guard let url = v as? URL, let hit = TranscriptDoc.parseLink(url) else { return }
            if hit.action == "fold" && hit.id == m.id { foundLink = true }
        }
        XCTAssertTrue(foundLink, "the expand link must route fold/<message-id> through parseLink")

        // Expanded via policy: full body + a fold-back link.
        let policy = TranscriptDoc.ActionPolicy(canRetry: false,
                                                expanded: [m.id], expandedTools: [])
        let doc = TranscriptDoc.build([m], style: style, newMarker: nil, policy: policy)
        XCTAssertGreaterThan(doc.string.count, long.count / 2,
                             "an expanded over-fold body renders in full")
        XCTAssertTrue(doc.string.contains("Fold"),
                      "an expanded body must carry the fold-back affordance")
        XCTAssertFalse(doc.string.contains("… folded"),
                       "an expanded body must not still show the elision note")
    }

    func testRoleHeadersPresent() {
        // The header now OPENS with a tinted role dot (the avatar the rows
        // never had), so the assertion is "dot then name", not hasPrefix.
        let u = TranscriptDoc.fragment(msg("user", "hi"), style: style).string
        let a = TranscriptDoc.fragment(msg("assistant", "yo"), style: style).string
        XCTAssertTrue(u.hasPrefix("\u{25CF} You"), "user header: role dot then name, got \(u.prefix(12))")
        XCTAssertTrue(a.hasPrefix("\u{25CF} Assistant"), "assistant header: role dot then name")
    }

    func testUserTurnsCarryABubbleAndAssistantTurnsACard() {
        // The decoration contract: every user/assistant body range is tagged,
        // and the two roles are distinguishable -- a bubble that silently
        // stopped being tagged would render as bare text with no test failing.
        func deco(_ role: String) -> BubbleDecoration? {
            let f = TranscriptDoc.fragment(msg(role, "some body text"), style: style)
            var found: BubbleDecoration?
            f.enumerateAttribute(TranscriptDoc.bubbleAttr,
                                 in: NSRange(location: 0, length: f.length)) { v, _, _ in
                if let d = v as? BubbleDecoration { found = d }
            }
            return found
        }
        XCTAssertEqual(deco("user")?.isUser, true, "a user turn is tagged as a bubble")
        XCTAssertEqual(deco("assistant")?.isUser, false, "an assistant turn is tagged as a card")
    }

    func testCodeFencesGetTheirOwnBlockDecorationInsideTheBubble() {
        // A separate key on purpose: sharing bubbleAttr would split the message
        // run and shatter one bubble into three.
        let f = TranscriptDoc.fragment(msg("assistant", "text\n\n```swift\nlet x = 1\n```\n"),
                                       style: style)
        var blocks = 0
        f.enumerateAttribute(TranscriptDoc.blockAttr,
                             in: NSRange(location: 0, length: f.length)) { v, _, _ in
            if v is BlockDecoration { blocks += 1 }
        }
        XCTAssertEqual(blocks, 1, "the fence is one drawn card")
        var bubbles = 0
        f.enumerateAttribute(TranscriptDoc.bubbleAttr,
                             in: NSRange(location: 0, length: f.length)) { v, _, _ in
            if v is BubbleDecoration { bubbles += 1 }
        }
        XCTAssertEqual(bubbles, 1, "and the message is still ONE bubble around it")
    }

    func testNewDividerPlacedByMarker() {
        var a = msg("user", "old")
        a.timestamp = Date(timeIntervalSince1970: 100)
        var b = msg("assistant", "new")
        b.timestamp = Date(timeIntervalSince1970: 200)
        let doc = TranscriptDoc.build([a, b], style: style,
                                      newMarker: Date(timeIntervalSince1970: 150)).string
        XCTAssertTrue(doc.contains("New"), "the marker between the two messages renders a New divider")
        let noMarker = TranscriptDoc.build([a, b], style: style, newMarker: nil).string
        XCTAssertFalse(noMarker.contains("── New ──"))
    }

    func testResumedSeamRendersInsideDoc() {
        var a = msg("user", "old"); a.historical = true
        let b = msg("assistant", "live")
        let doc = TranscriptDoc.build([a, b], style: style, newMarker: nil).string
        XCTAssertTrue(doc.contains("resumed session"))
    }

    func testDocKeyStableAndContentSensitive() {
        let a = [msg("user", "one"), msg("assistant", "two")]
        let k1 = TranscriptDoc.docKey(a, style: style, newMarker: nil)
        let k2 = TranscriptDoc.docKey(a, style: style, newMarker: nil)
        XCTAssertEqual(k1, k2, "identical content must not rebuild the storage")
        var grown = a
        var t = grown[1]; t.text += " more"; grown[1] = t
        XCTAssertNotEqual(k1, TranscriptDoc.docKey(grown, style: style, newMarker: nil))
        var toolDone = a
        var m = CommandemChat.ChatMessage(role: "tool", text: "", toolID: "t", toolName: "Bash")
        toolDone.append(m)
        let k3 = TranscriptDoc.docKey(toolDone, style: style, newMarker: nil)
        m.toolResult = "landed"
        toolDone[toolDone.count - 1] = m
        XCTAssertNotEqual(k3, TranscriptDoc.docKey(toolDone, style: style, newMarker: nil),
                          "a tool result landing must rebuild the doc")
    }

    func testResolveInlineMapsIntentsToConcreteFonts() {
        let a = MarkdownText.inlineMarkdown("plain **bold** and `code`")
        let out = TranscriptDoc.resolveInline(a, base: NSFont.systemFont(ofSize: 13))
        var sawBold = false, sawMono = false
        out.enumerateAttribute(.font, in: NSRange(location: 0, length: out.length)) { v, _, _ in
            guard let f = v as? NSFont else { return }
            if NSFontManager.shared.traits(of: f).contains(.boldFontMask) { sawBold = true }
            if f.fontDescriptor.symbolicTraits.contains(.monoSpace) { sawMono = true }
        }
        XCTAssertTrue(sawBold, "strong intent must resolve to a bold NSFont (TextKit renders no intents)")
        XCTAssertTrue(sawMono, "code intent must resolve to a mono NSFont")
    }

    /// Tables render as REAL COLUMNS now, not as an ASCII grid.
    ///
    /// This test previously asserted the mono grid's dashed rule, and it was
    /// right to fail when that grid was replaced (owner: "table formatting
    /// looks bad still" -- space padding only aligns in monospace and re-wraps
    /// into nonsense at narrow widths). Updated to pin the NEW contract rather
    /// than deleted, so the coverage survives the redesign.
    func testMarkdownTableRendersAsAlignedColumns() {
        let text = """
        | file | status |
        | --- | --- |
        | a.swift | done |
        """
        let out = NSMutableAttributedString()
        TranscriptDoc.appendMarkdown(text, into: out, style: style)
        XCTAssertTrue(out.string.contains("a.swift"), "table content renders")
        XCTAssertTrue(out.string.contains("file") && out.string.contains("status"))
        XCTAssertFalse(out.string.contains("----"),
                       "the dashed ASCII rule is gone -- the rule is a cell border")
        XCTAssertEqual(TableBlocks.cells(out).count, 4, "columns are real text-table cells")
    }

    func testCodeBlockGetsSyntaxColorRuns() {
        let out = NSMutableAttributedString()
        // MULTI-line on purpose. A one-line fence takes the compact branch
        // (code + copy chip, no header), so asserting the language label on a
        // single-line block tested a path that by design never draws one --
        // which is exactly how this test went stale: `oneLineFence` compaction
        // landed after it was written, and it kept naming a label the compact
        // branch deliberately omits. The label belongs to the header branch,
        // so the fixture has to reach the header branch.
        TranscriptDoc.appendMarkdown("```swift\nlet x = 1\nlet y = 2\n```", into: out, style: style)
        var colors = Set<NSColor>()
        out.enumerateAttribute(.foregroundColor, in: NSRange(location: 0, length: out.length)) { v, _, _ in
            if let c = v as? NSColor { colors.insert(c) }
        }
        XCTAssertGreaterThan(colors.count, 1, "syntax coloring survives into the doc")
        XCTAssertTrue(out.string.contains("SWIFT"), "the language label renders")
    }

    /// The sibling branch, pinned so the two cannot silently merge: a SHORT
    /// single-line fence renders compact, with no language header (a 9pt label
    /// above one line of code is taller than the code it labels).
    func testOneLineFenceRendersCompactWithNoLanguageHeader() {
        let out = NSMutableAttributedString()
        TranscriptDoc.appendMarkdown("```swift\nlet x = 1\n```", into: out, style: style)
        XCTAssertTrue(out.string.contains("let x = 1"), "the code itself still renders")
        XCTAssertFalse(out.string.contains("SWIFT"),
                       "a one-line fence is compact -- no language header")
    }

    func testSettledSplitMath() {
        let few = (0..<4).map { _ in msg("user", "hi") }
        XCTAssertEqual(ChatTranscriptView.settledSplit(few), 0,
                       "short transcripts stay fully SwiftUI (all affordances)")
        let many = (0..<20).map { _ in msg("user", "hi") }
        XCTAssertEqual(ChatTranscriptView.settledSplit(many),
                       20 - ChatTranscriptView.liveTailCount)

        var withImage = many
        withImage[3].toolImages = [ChatImageReference(
            id: "img", path: "/tmp/image.png", mediaType: "image/png", sizeBytes: 42)]
        XCTAssertEqual(ChatTranscriptView.settledSplit(withImage), ChatTranscriptView.settledSplit(many),
            "image presence does not extend the interactive SwiftUI tail")
    }

    /// REGRESSION (2026-08-15): the transcript body reads `displayed[split]`
    /// when labelling the doc/rows seam. That is only in range while at least
    /// one SwiftUI row exists -- an invariant held ACCIDENTALLY by
    /// liveTailCount being a hard-coded 6. The moment the tail count could
    /// reach 0 (a measurement knob, but equally a future product choice of a
    /// fully doc-hosted transcript) the app crashed on launch with an
    /// index-out-of-range, which surfaced only as a harness "NO-PID".
    ///
    /// The guard is `split < displayed.count`. This test pins the INVARIANT
    /// the guard protects, for every tail count, so the crash cannot return.
    func testSettledSplitNeverIndexesPastEnd() {
        for count in [0, 1, 2, 5, 6, 7, 20, 60] {
            let msgs = (0..<count).map { _ in msg("user", "hi") }
            let split = ChatTranscriptView.settledSplit(msgs)
            XCTAssertGreaterThanOrEqual(split, 0, "split is never negative (count=\(count))")
            XCTAssertLessThanOrEqual(split, msgs.count,
                                     "split never exceeds the window (count=\(count))")
            // The seam label reads displayed[split - 1] AND displayed[split];
            // both are legal ONLY under these two conditions together.
            if split > 0 && split < msgs.count {
                XCTAssertNotNil(msgs[safeIdx: split - 1])
                XCTAssertNotNil(msgs[safeIdx: split])
            }
            // The crash case: split == count means the doc owns the whole
            // window, so there is NO row to seam against and the body must not
            // index there.
            if split == msgs.count {
                XCTAssertNil(msgs[safeIdx: split],
                             "no element past the end when the doc owns the window (count=\(count))")
            }
        }
    }
}

private extension Array {
    subscript(safeIdx i: Int) -> Element? {
        (i >= 0 && i < count) ? self[i] : nil
    }
}
