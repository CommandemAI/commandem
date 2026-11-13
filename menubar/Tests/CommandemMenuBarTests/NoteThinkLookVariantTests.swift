import AppKit
import XCTest
@testable import CommandemMenuBar

/// Design variants for agent notes and thinking runs (ChatNoteLookVariants.swift). Harness-only: every
/// test restores the switch, and the default (`today`) must render exactly as before.
@MainActor
final class NoteThinkLookVariantTests: XCTestCase {
    override func tearDown() {
        HarnessLookSwitch.note = .shipped; HarnessLookSwitch.think = .shipped; HarnessLookSwitch.expandAllRuns = false
        TranscriptPalette.sabotageNoteInkForTesting = false
        super.tearDown()
    }

    private func style(dark: Bool = true, preset: ChatStylePreset = .conversation) -> TranscriptDoc.Style {
        var s = TranscriptDoc.Style(bodySize: 14, designName: "System")
        s.colour = .vivid
        s.dark = dark
        let look = Snapshot.chatLook(for: preset, colour: .vivid)
        s.apply(look: look)
        return s
    }

    private func build(_ messages: [CommandemChat.ChatMessage], note: NoteLookVariant = .today,
                       think: ThinkLookVariant = .today, expandAll: Bool = false,
                       dark: Bool = true, preset: ChatStylePreset = .conversation) -> TranscriptDoc.BuiltDocument {
        HarnessLookSwitch.note = note; HarnessLookSwitch.think = think; HarnessLookSwitch.expandAllRuns = expandAll
        var s = style(dark: dark, preset: preset)
        s.noteLook = note; s.thinkLook = think
        return TranscriptDoc.buildWithRanges(messages, style: s, newMarker: nil)
    }

    // MARK: palette contrast

    private func palettes() -> [TranscriptPalette] {
        var out: [TranscriptPalette] = []
        for dark in [true, false] {
            for status in [StatusPaletteStyle.standard, .colorBlind, .stoplight] {
                out.append(TranscriptPalette(.init(dark: dark, accent: TranscriptPalette.defaultAccent(dark: dark), status: status)))
            }
            for accent in ["#ff0066", "#ffee00", "#00ffcc"] {
                out.append(TranscriptPalette(.init(dark: dark, accent: NSColor(hex: accent)!)))
            }
        }
        return out
    }

    func testEveryNoteAndThinkingColourUseIsAAInEveryPalette() {
        for p in palettes() {
            XCTAssertEqual(TranscriptPalette.noteContrastViolations(p), [], "dark=\(p.dark) key=\(p.key)")
        }
    }

    /// A check must be able to fail: with every ink swapped for a mid grey the same check reports many
    /// violations, in both appearances.
    func testContrastCheckIsSeenRedWithADeliberatelyBadColour() {
        TranscriptPalette.sabotageNoteInkForTesting = true
        for dark in [true, false] {
            let p = TranscriptPalette(.init(dark: dark, accent: TranscriptPalette.defaultAccent(dark: dark)))
            let bad = TranscriptPalette.noteContrastViolations(p)
            XCTAssertGreaterThan(bad.count, 20, "sabotaged ink must fail the check (dark=\(dark)): \(bad.count)")
        }
        TranscriptPalette.sabotageNoteInkForTesting = false
        XCTAssertEqual(TranscriptPalette.noteContrastViolations(palettes()[0]), [])
    }

    // MARK: kind and caps

    func testKindIsReadFromALeadingLabelOnly() {
        XCTAssertEqual(OperatorNoteKind.classify("Handoff: the docs").kind, .handoff)
        XCTAssertEqual(OperatorNoteKind.classify("Handoff: the docs").body, "The docs")
        XCTAssertEqual(OperatorNoteKind.classify("status:  green").kind, .status)
        XCTAssertEqual(OperatorNoteKind.classify("The status: green").kind, .note)
        XCTAssertEqual(OperatorNoteKind.classify("Archive summary").body, "Archive summary")
    }

    func testNoteCapsFoldLongBodiesAndKeepShortOnes() {
        XCTAssertFalse(NoteLookCaps.shouldFold("short"))
        XCTAssertTrue(NoteLookCaps.shouldFold(String(repeating: "word ", count: 200)))
        XCTAssertTrue(NoteLookCaps.shouldFold((0..<10).map(String.init).joined(separator: "\n")))
        XCTAssertLessThanOrEqual(NoteLookCaps.preview(String(repeating: "word ", count: 400)).count, NoteLookCaps.foldChars)
    }

    // MARK: document builder, one test per variant

    private func notesOnly() -> [CommandemChat.ChatMessage] {
        Snapshot.noteLookFixture().filter { $0.role == "user" && $0.automaticReason == .operatorNote }
    }

    private func decorations(_ built: TranscriptDoc.BuiltDocument) -> [BubbleDecoration.Treatment] {
        var out: [BubbleDecoration.Treatment] = []
        built.text.enumerateAttribute(TranscriptDoc.bubbleAttr, in: NSRange(location: 0, length: built.text.length)) { v, _, _ in
            if let d = v as? BubbleDecoration { out.append(d.treatment) }
        }
        return out
    }

    private func buttonTitles(_ text: NSAttributedString) -> [String] {
        var titles: [String] = []
        text.enumerateAttribute(TranscriptDoc.bandAttr, in: NSRange(location: 0, length: text.length)) { v, r, _ in
            guard v is BandDecoration, text.attribute(.link, at: r.location, effectiveRange: nil) != nil else { return }
            titles.append(text.attributedSubstring(from: r).string.trimmingCharacters(in: .whitespacesAndNewlines.union(.init(charactersIn: "\u{00A0}"))))
        }
        return titles
    }

    func testTodayRendersTheLegacyNoteCardUnchanged() {
        let built = build(notesOnly())
        XCTAssertTrue(built.text.string.contains("note \u{00B7}"), "today keeps the 'note ·' caption")
        XCTAssertTrue(built.text.string.contains("Show reply command"))
        XCTAssertEqual(buttonTitles(built.text), [], "today draws no pill buttons")
    }

    func testN1MessageLikeDrawsABubbleOrRailWithViaNoteChipAndRealButtons() {
        let conv = build(notesOnly(), note: .message, preset: .conversation)
        XCTAssertTrue(conv.text.string.contains("via note"))
        XCTAssertTrue(decorations(conv).contains(.soft), "Conversation draws the note as a soft bubble")
        XCTAssertTrue(buttonTitles(conv.text).contains("Reply"))
        XCTAssertTrue(buttonTitles(conv.text).contains("Copy reply command"))
        XCTAssertFalse(conv.text.string.contains("Show reply command"))
        let page = build(notesOnly(), note: .message, preset: .page)
        XCTAssertTrue(decorations(page).contains(.rule), "Page draws a rail instead of a bubble")
        XCTAssertFalse(decorations(page).contains(.soft))
    }

    func testN2CardHasHeaderKindChipFooterAndFoldsPastTheCap() {
        let built = build(notesOnly(), note: .card)
        let s = built.text.string
        XCTAssertTrue(decorations(built).contains(.stripe), "a tinted block with a left rule")
        XCTAssertTrue(s.contains("Codex") && s.contains("Claude"), "agent shown beside the lane name")
        for kind in ["note", "handoff", "status"] { XCTAssertTrue(s.contains(kind), kind) }
        XCTAssertTrue(buttonTitles(built.text).contains("Show full note"), "the long note folds")
        XCTAssertFalse(buttonTitles(built.text).contains("Send"), "no dead Send or Discard on a queued note")
        XCTAssertTrue(s.contains("queued"))
        XCTAssertFalse(s.contains(String(repeating: "Detail 9", count: 1)), "folded body drops the tail")
    }

    func testN3StatusNotesAreOneLineBannersAndOtherKindsKeepTheCard() {
        let built = build(notesOnly(), note: .dispatch)
        let s = built.text.string
        XCTAssertTrue(s.contains("\u{25BE} Expand"))
        XCTAssertEqual(s.components(separatedBy: "\u{25BE} Expand").count - 1, 3, "three status notes, three banners")
        XCTAssertTrue(decorations(built).contains(.stripe), "note and handoff kinds are full cards")
        XCTAssertTrue(decorations(built).contains(.rule), "banners carry a rule")
        let status = notesOnly().filter { OperatorNoteCard.card(for: $0).map { OperatorNoteKind.classify($0.message).kind == .status } == true }
        let quiet = build(status, note: .dispatch).text.length
        let loud = build(status, note: .card).text.length
        XCTAssertLessThan(quiet, loud, "dispatch is quieter than the card for status chatter")
    }

    private func thinking() -> [CommandemChat.ChatMessage] {
        Snapshot.noteLookFixture().filter { $0.role == "thinking" }
    }

    func testTodayStacksRestoredThinkingWithOneHeaderEach() {
        let built = build(thinking())
        XCTAssertEqual(built.text.string.components(separatedBy: "Thinking").count - 1, 8)
    }

    func testT1CollapsesTheRunToOneLineAndOpensToOneRuleList() {
        let closed = build(thinking(), think: .collapsed)
        XCTAssertEqual(closed.text.string.components(separatedBy: "Thinking").count - 1, 1)
        XCTAssertTrue(closed.text.string.contains("8 steps"))
        XCTAssertTrue(closed.text.string.contains("last: Processing profile"))
        let open = build(thinking(), think: .collapsed, expandAll: true)
        XCTAssertEqual(open.text.string.components(separatedBy: "Thinking").count - 1, 1)
        XCTAssertTrue(open.text.string.contains("Waiting on profile closure"))
        XCTAssertEqual(decorations(open), [.rule])
        XCTAssertEqual(open.ranges.count, 8, "every member maps to the run block")
    }

    func testT2TimelineIsOneBlockWithDotsAndCapsTheClosedSteps() {
        let closed = build(thinking(), think: .timeline)
        XCTAssertEqual(closed.text.string.components(separatedBy: "Thinking").count - 1, 1)
        XCTAssertEqual(closed.text.string.components(separatedBy: "\u{25CF}").count - 1, 1, "one emphasised latest dot")
        XCTAssertTrue(closed.text.string.contains("5 more"))
        XCTAssertEqual(decorations(closed), [.hairline])
        let open = build(thinking(), think: .timeline, expandAll: true)
        XCTAssertFalse(open.text.string.contains(" more\n"))
    }

    func testVariantsKeepTheSettledTranscriptOneDocumentWithNoViews() {
        for note in NoteLookVariant.allCases {
            for think in ThinkLookVariant.allCases {
                let built = build(Snapshot.noteLookFixture(), note: note, think: think)
                var attachments = 0
                built.text.enumerateAttribute(.attachment, in: NSRange(location: 0, length: built.text.length)) { v, _, _ in
                    if let a = v as? NSTextAttachment { XCTAssertNotNil(a.image); attachments += 1 }
                }
                XCTAssertNil(built.text.string.range(of: "<view>"))
            }
        }
    }

    // MARK: saved steps inline

    private func savedExpandedText(think: ThinkLookVariant) -> NSAttributedString {
        build(Snapshot.savedActivityFixture(), think: think, expandAll: true).text
    }

    func testSavedSummariesGainAnInlineDisclosureAndTodayKeepsTheWindowLabel() {
        let today = build(Snapshot.savedActivityFixture()).text.string
        XCTAssertTrue(today.contains("View saved steps") && today.contains("View saved activity"))
        let t1 = build(Snapshot.savedActivityFixture(), think: .collapsed).text.string
        XCTAssertTrue(t1.contains("Show steps") && !t1.contains("View saved"))
    }

    func testSavedRunsExpandInlineWithCapsAndAWindowTail() {
        for think in [ThinkLookVariant.shipped, .collapsed] {
            let text = savedExpandedText(think: think)
            let s = text.string
            XCTAssertTrue(s.contains("Saved steps") && s.contains("Saved reasoning"), "\(think)")
            XCTAssertTrue(s.contains("exec  \u{00A0}go build ./...\u{00A0}"), "the FIRST entries show, commands as code chips")
            XCTAssertTrue(s.contains("\u{21B3} exit 0"), "outputs show exit and first line")
            XCTAssertTrue(s.contains("exit 1 FAIL"), "a failed command says FAIL")
            XCTAssertTrue(s.contains("12 saved steps") && s.contains("Show all 12 in a window"),
                          "the first fixture has twelve call/output pairs, counted as steps")
            XCTAssertTrue(s.contains("25 saved steps") && s.contains("Show all 25 in a window"),
                          "the second fixture has twenty-five call/output pairs")
            XCTAssertFalse(s.contains("Show all 24 in a window") || s.contains("Show all 50 in a window"),
                           "reader totals use the header's step unit, never raw record totals")
            XCTAssertTrue(s.contains("Show all 9 in a window"), "the reader is always one click away: a capped line needs it too")
            XCTAssertFalse(s.contains("\n0 more"), "nothing hidden, nothing counted")
            XCTAssertFalse(s.contains("earlier line"), "one phrasing for hidden entries")
            var windowLinks = 0
            text.enumerateAttribute(.link, in: NSRange(location: 0, length: text.length)) { v, _, _ in
                if let u = v as? URL, u.absoluteString.contains("toolrunwindow") { windowLinks += 1 }
            }
            XCTAssertEqual(windowLinks, 3)
            XCTAssertLessThan(text.length, 6_000, "three expanded runs, each inside its folded allowance")
        }
    }

    func testTheInlineCapFitsTheFoldedRunAllowance() {
        XCTAssertLessThanOrEqual(NoteLookCaps.savedInlineChars, SavedHistoryReadingUnits.foldedRunAllowance,
                                 "an expanded run must fit what its folded unit is charged in the reading budget")
    }

    func testTheShippedDefaultIsTimelineForThinkingAndCollapsedForSavedRuns() {
        XCTAssertEqual(TranscriptDoc.Style(bodySize: 14, designName: "System").thinkLook, .shipped)
        HarnessLookSwitch.think = .shipped
        var s = style(); s.thinkLook = .shipped
        HarnessLookSwitch.expandAllRuns = false
        let live = TranscriptDoc.buildWithRanges(thinking(), style: s, newMarker: nil)
        XCTAssertEqual(decorations(live), [.hairline], "live thinking is the timeline")
        HarnessLookSwitch.expandAllRuns = true
        let saved = TranscriptDoc.buildWithRanges(Snapshot.savedActivityFixture(), style: s, newMarker: nil)
        XCTAssertTrue(decorations(saved).contains(.rule), "saved runs are the T1 list behind a rule")
        XCTAssertFalse(decorations(saved).contains(.hairline))
    }

    /// Foreground colour of the first run whose text starts with `prefix`.
    private func ink(_ text: NSAttributedString, startingWith prefix: String) -> NSColor? {
        let r = (text.string as NSString).range(of: prefix)
        guard r.location != NSNotFound else { return nil }
        return text.attribute(.foregroundColor, at: r.location, effectiveRange: nil) as? NSColor
    }

    func testFailedCommandsUseTheBadColourAndPassesFollowTheColourLevel() {
        func built(_ level: ChatColourLevel) -> (NSAttributedString, TranscriptPalette) {
            HarnessLookSwitch.think = .shipped; HarnessLookSwitch.expandAllRuns = true
            var s = style(); s.colour = level; s.thinkLook = .shipped
            return (TranscriptDoc.buildWithRanges(Snapshot.savedActivityFixture(secondTurn: false), style: s, newMarker: nil).text, s.palette)
        }
        for level in ChatColourLevel.selectable {
            let (text, pal) = built(level)
            let fail = ink(text, startingWith: "exit 1"), pass = ink(text, startingWith: "exit 0")
            XCTAssertEqual(fail, pal.noteInk(.bad, on: pal.background), "\(level): failure uses the bad colour")
            XCTAssertNotEqual(fail, pass)
            if level == .calm { XCTAssertEqual(pass, pal.noteInk(.meta, on: pal.background), "Calm keeps passes quiet") }
            else { XCTAssertEqual(pass, pal.noteInk(.good, on: pal.background), "\(level): passes use the ok colour") }
        }
        // Seen red: with every note ink sabotaged to grey the failure is NOT the bad colour.
        TranscriptPalette.sabotageNoteInkForTesting = true
        let (text, pal) = built(.vivid)
        XCTAssertNotEqual(ink(text, startingWith: "exit 1"), TranscriptPalette(.init(dark: true, accent: .systemBlue)).color(.bad))
        _ = pal
    }

    func testCommandsUseTheCodeStyleAndTheLatestEntryIsEmphasised() {
        HarnessLookSwitch.think = .shipped; HarnessLookSwitch.expandAllRuns = true
        var s = style(); s.colour = .vivid; s.thinkLook = .shipped
        let text = TranscriptDoc.buildWithRanges(Snapshot.savedActivityFixture(secondTurn: false), style: s, newMarker: nil).text
        let r = (text.string as NSString).range(of: "go build ./...")
        let font = text.attribute(.font, at: r.location, effectiveRange: nil) as? NSFont
        XCTAssertTrue(font?.isFixedPitch == true, "commands are monospaced")
        XCTAssertNotNil(text.attribute(TranscriptDoc.bandAttr, at: r.location, effectiveRange: nil), "inside a code chip")
        XCTAssertEqual(ink(text, startingWith: "go build ./..."), s.palette.noteInk(.codeInk, on: s.palette.codeChipFill))
    }

    func testCollapsedSavedRunsBuildTheSameDocumentAsBefore() {
        let collapsed = build(Snapshot.savedActivityFixture(), think: .collapsed).text.string
        XCTAssertFalse(collapsed.contains("Saved steps"))
        XCTAssertFalse(collapsed.contains("go build"), "collapsed shows no step text")
    }

    // MARK: the history seal

    private func sealsCleanly(_ text: NSAttributedString, _ what: String) {
        let sealed = ChatHistoryViewport.sealNativeBodyReporting(text)
        XCTAssertNotNil(sealed.sealed, "\(what): \(sealed.rejection ?? "")")
    }

    func testEveryNewDecorationAndTreatmentSealsCleanly() {
        for treatment in [BubbleDecoration.Treatment.soft, .rule, .stripe, .hairline, .accentCard, .accentLine] {
            let t = NSAttributedString(string: "x", attributes: [TranscriptDoc.bubbleAttr:
                BubbleDecoration(fill: .systemBlue, isUser: false, treatment: treatment)])
            sealsCleanly(t, "treatment \(treatment)")
        }
        let pill = NSAttributedString(string: "x", attributes: [TranscriptDoc.bandAttr:
            BandDecoration(kind: .pill, color: .systemBlue, alpha: 0.2)])
        sealsCleanly(pill, "pill band")
    }

    /// The seal accepts the plain text/decorations; an avatar attachment is the known exception today
    /// (it is not in the seal's value set). This pins WHICH variants produce attachment-free documents so a
    /// chosen variant's seal story is explicit: the thinking and saved variants contain none.
    func testThinkingAndSavedVariantDocumentsSealWholeUnderEveryLook() {
        for preset in ChatStylePreset.allCases {
            for think in [ThinkLookVariant.collapsed, .timeline] {
                for expand in [false, true] {
                    let built = build(thinking() + Snapshot.savedActivityFixture(), think: think, expandAll: expand,
                                      preset: preset)
                    sealsCleanly(built.text, "\(preset.name) \(think) expand=\(expand)")
                }
            }
        }
    }

    // The note cards' seal story is pinned in NoteCardMarkdownTests (every look, folded and open) and end to
    // end in RestoredHistoryAppKitPagingTests: the avatar is a NoteAvatarAttachment, which the seal admits.

    // MARK: shipped note (Dispatch, rounded)

    func testShippedNotesAreRoundedCardsAndQuietStatusLinesWithLargeAvatars() {
        XCTAssertEqual(TranscriptDoc.Style(bodySize: 14, designName: "System").noteLook, .shipped)
        for preset in [ChatStylePreset.conversation, .console, .page] {
            let built = build(notesOnly(), note: .shipped, preset: preset)
            let s = built.text.string
            XCTAssertTrue(decorations(built).contains(.accentCard), "\(preset.name): notes are tinted cards")
            XCTAssertTrue(decorations(built).contains(.accentLine), "\(preset.name): status notes are one quiet line")
            XCTAssertFalse(decorations(built).contains(.stripe), "no square full-height bar")
            XCTAssertEqual(s.components(separatedBy: "\u{25BE} Expand").count - 1, 3)
            for kind in ["note", "handoff", "status", "queued"] { XCTAssertTrue(s.contains(kind), kind) }
            XCTAssertFalse(s.contains("\u{2014}"), "no em-dashes in user-facing strings")
            let titles = buttonTitles(built.text)
            for t in ["Reply", "Copy reply command", "Show full note"] { XCTAssertTrue(titles.contains(t), "\(preset.name) \(t)") }
            for t in ["Send", "Discard"] { XCTAssertFalse(titles.contains(t), "\(preset.name): \(t) had no handler and is gone") }
            XCTAssertTrue(s.contains("Suggested replies: Land it"))
            var widths: Set<CGFloat> = []
            built.text.enumerateAttribute(.attachment, in: NSRange(location: 0, length: built.text.length)) { v, _, _ in
                if let a = v as? NSTextAttachment { widths.insert(a.bounds.width) }
            }
            XCTAssertTrue(widths.contains(OperatorNoteAvatar.cardSide), "\(preset.name): 30pt avatar on cards: \(widths)")
            XCTAssertTrue(widths.contains(20), "banners use a smaller avatar")
        }
        // Bubble looks hug like an agent bubble (a lane width is set); document looks take the column.
        func intrinsic(_ preset: ChatStylePreset) -> [CGFloat?] {
            var out: [CGFloat?] = []
            let b = build(notesOnly(), note: .shipped, preset: preset)
            b.text.enumerateAttribute(TranscriptDoc.bubbleAttr, in: NSRange(location: 0, length: b.text.length)) { v, _, _ in
                if let d = v as? BubbleDecoration, d.treatment == .accentCard { out.append(d.intrinsicTextWidth) }
            }
            return out
        }
        XCTAssertTrue(intrinsic(.conversation).allSatisfy { $0 != nil }, "Conversation: bubble width")
        XCTAssertTrue(intrinsic(.page).allSatisfy { $0 == nil } && intrinsic(.console).allSatisfy { $0 == nil }, "document looks: column")
    }
}
