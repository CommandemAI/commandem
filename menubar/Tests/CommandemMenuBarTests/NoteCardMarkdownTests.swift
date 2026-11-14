import AppKit
import XCTest
@testable import CommandemMenuBar

/// Notes between agents in the shipped look: the body is real markdown, long notes fold, the kind label is
/// read tolerantly, every button does something, and the card seals so restored history keeps paging.
@MainActor
final class NoteCardMarkdownTests: XCTestCase {
    override func setUp() { super.setUp(); HarnessLookSwitch.note = .shipped; HarnessLookSwitch.think = .shipped }
    override func tearDown() { HarnessLookSwitch.note = .shipped; HarnessLookSwitch.think = .shipped; super.tearDown() }

    private func style(_ preset: ChatStylePreset = .conversation, dark: Bool = true) -> TranscriptDoc.Style {
        var s = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        s.apply(look: Snapshot.chatLook(for: preset, colour: .vivid))
        s.colour = .vivid; s.dark = dark
        return s
    }

    private func note(_ body: String, queued: Bool = false, reply: Bool = true) -> CommandemChat.ChatMessage {
        var text = ChatAutomaticReason.operatorNote.wirePrefix + "[operator from @coord-lane] " + body
        if reply {
            text += "\n\n(To reply to @coord-lane only: commandem announce --to @coord-lane --yes -- Commandem \"<your reply>\"; its current lane address is codex@8a60477f-1111-2222-3333-444455556666)"
        }
        var m = CommandemChat.ChatMessage(role: "user", text: text)
        m.automaticReason = .operatorNote
        m.queued = queued
        return m
    }

    private func build(_ m: CommandemChat.ChatMessage, expanded: Bool = false,
                       preset: ChatStylePreset = .conversation) -> NSAttributedString {
        TranscriptDoc.buildWithRanges([m], style: style(preset), newMarker: nil,
            policy: .init(canRetry: false, expanded: expanded ? [m.id] : [], expandedTools: [])).text
    }

    private func attribute<T>(_ key: NSAttributedString.Key, of needle: String, in text: NSAttributedString) -> T? {
        let r = (text.string as NSString).range(of: needle)
        guard r.location != NSNotFound else { return nil }
        return text.attribute(key, at: r.location, effectiveRange: nil) as? T
    }

    private func buttons(_ text: NSAttributedString) -> [(title: String, action: String)] {
        var out: [(String, String)] = []
        text.enumerateAttribute(.link, in: NSRange(location: 0, length: text.length)) { v, r, _ in
            guard let url = v as? URL, let hit = TranscriptDoc.parseLink(url),
                  text.attribute(TranscriptDoc.bandAttr, at: r.location, effectiveRange: nil) is BandDecoration else { return }
            out.append((text.attributedSubstring(from: r).string.trimmingCharacters(in: .whitespacesAndNewlines.union(.init(charactersIn: "\u{00A0}"))), hit.action))
        }
        return out
    }

    // MARK: B2, the body is markdown

    private let structured = """
    The reader is merged. Two things are left:

    1. Regenerate the **CLI reference**.
    2. Fix the stale check at `AppUpdateWatch.swift:140` and see docs/testing.md.

    Line one of the summary
    Line two of the summary

    ```bash
    go test ./internal/journal/...
    ```
    """

    /// Red before the change: the body was one plain string, so the markers printed literally and nothing
    /// was bold, a list, code or a link.
    func testTheBodyIsBuiltByTheMessageMarkdownBuilder() {
        // Opened: this note is longer than the fold, and the fence is past it.
        let text = build(note(structured), expanded: true)
        let s = text.string
        XCTAssertFalse(s.contains("**"), "bold markers are drawn, not printed")
        XCTAssertFalse(s.contains("```"), "a fence is a code card, not three backticks")
        let bold: NSFont? = attribute(.font, of: "CLI reference", in: text)
        XCTAssertTrue(bold?.fontDescriptor.symbolicTraits.contains(.bold) == true, "bold text is bold")
        XCTAssertTrue(s.contains("1. Regenerate") && s.contains("2. Fix"), "the list keeps its markers")
        let code: NSFont? = attribute(.font, of: "go test ./internal/journal/...", in: text)
        XCTAssertTrue(code?.isFixedPitch == true, "the fence is monospaced")
        let card: BlockDecoration? = attribute(TranscriptDoc.blockAttr, of: "go test ./internal/journal/...", in: text)
        XCTAssertEqual(card?.kind, .code)
        XCTAssertNotNil(card?.bandLead, "the code card is clipped to the note card, not the pane")
        XCTAssertTrue(s.contains("Line one of the summary\nLine two of the summary"), "single line breaks are kept")
        XCTAssertNotNil(attribute(TranscriptDoc.bubbleAttr, of: "CLI reference", in: text) as BubbleDecoration?,
                        "the body sits inside the card")
    }

    /// File references read as code and are links the transcript routes to the file opener.
    func testFileReferencesAreCodeAndLinks() {
        let root = "/tmp/commandem-note-refs-fixture"
        NoteFileRefs.store(.init(["menubar/Sources/AppUpdateWatch.swift", "docs/testing.md", "README.md"]), root: root)
        defer { NoteFileRefs.resetForTesting() }
        let m = note(structured)
        let text = TranscriptDoc.buildWithRanges([m], style: style().inProject(root), newMarker: nil,
            policy: .init(canRetry: false, expanded: [m.id], expandedTools: [])).text
        for (shown, payload) in [("AppUpdateWatch.swift:140", "AppUpdateWatch.swift:140"), ("docs/testing.md", "docs/testing.md")] {
            let font: NSFont? = attribute(.font, of: shown, in: text)
            XCTAssertTrue(font?.isFixedPitch == true, shown + " reads as code")
            let url: URL? = attribute(.link, of: shown, in: text)
            XCTAssertEqual(url?.scheme, "commandem-chat"); XCTAssertEqual(url?.host, "fileref")
            let index = Int(url?.pathComponents.filter { $0 != "/" }.first ?? "")
            XCTAssertEqual(index.flatMap(TranscriptDoc.copyPayload), payload)
        }
        XCTAssertNil(attribute(.link, of: "go test ./internal/journal/...", in: text) as URL?,
                     "a path inside a command is part of the command")
        XCTAssertEqual(TranscriptDoc.fileRefPath("AppUpdateWatch.swift:140"), "AppUpdateWatch.swift")
        XCTAssertEqual(TranscriptDoc.fileRefPath("internal/rules/bucket.go:12-40"), "internal/rules/bucket.go")
        XCTAssertEqual(TranscriptDoc.fileRefPath("docs/testing.md"), "docs/testing.md")
        let prose = NSMutableAttributedString(string: "version 1.2 and e.g. this, not files; README.md is.")
        TranscriptDoc.linkFileRefs(prose, link: .linkColor, base: .systemFont(ofSize: 13), root: root)
        var links: [String] = []
        prose.enumerateAttribute(.link, in: NSRange(location: 0, length: prose.length)) { v, r, _ in
            if v != nil { links.append(prose.attributedSubstring(from: r).string) }
        }
        XCTAssertEqual(links, ["README.md"], "ordinary words with dots are not files")
    }

    func testFileReferenceRankingPrefersTheNamedPath() {
        let files = ["menubar/Sources/CommandemMenuBar/AppUpdateWatch.swift", "old/AppUpdateWatch.swift",
                     "docs/testing.md", "menubar/NotAppUpdateWatch.swift"]
        XCTAssertEqual(NoteFileRefs.rank(files, for: "AppUpdateWatch.swift"),
                       ["old/AppUpdateWatch.swift", "menubar/Sources/CommandemMenuBar/AppUpdateWatch.swift"])
        XCTAssertEqual(NoteFileRefs.rank(files, for: "CommandemMenuBar/AppUpdateWatch.swift").first,
                       "menubar/Sources/CommandemMenuBar/AppUpdateWatch.swift")
        XCTAssertEqual(NoteFileRefs.rank(files, for: "Missing.swift"), [])
    }

    // MARK: fold

    func testALongNoteFoldsAfterAboutEightLinesAndOpens() {
        let lines = (1...14).map { "Point \($0): something the next lane needs to know." }.joined(separator: "\n")
        let m = note(lines)
        let folded = build(m)
        XCTAssertTrue(folded.string.contains("Point 8:") && !folded.string.contains("Point 9:"), folded.string)
        XCTAssertTrue(buttons(folded).contains { $0.title == "Show full note" && $0.action == "fold" })
        let open = build(m, expanded: true)
        XCTAssertTrue(open.string.contains("Point 14:"))
        XCTAssertTrue(buttons(open).contains { $0.title == "Show less" && $0.action == "fold" })
        XCTAssertFalse(buttons(build(note("Short and complete."))).contains { $0.action == "fold" }, "a short note has no fold control")
    }

    func testAWallOfTextFoldsToAGlanceAndAHugeNoteIsCappedWhenOpen() {
        let wall = String(repeating: "The coordinator wrote one very long paragraph with no breaks at all. ", count: 60)
        let m = note(wall)
        XCTAssertLessThan(build(m).length, NoteLookCaps.foldChars + 600, "folded, a wall of text is a glance")
        XCTAssertTrue(buttons(build(m)).contains { $0.title == "Show full note" })
        let huge = note(String(repeating: "A line of a very long note.\n", count: 600))
        let open = build(huge, expanded: true)
        XCTAssertLessThan(open.length, NoteLookCaps.expandedChars + 1_200, "a read cap is not a render cap")
        XCTAssertTrue(open.string.contains("more characters not shown"))
    }

    func testAFoldNeverLeavesACodeFenceOpen() {
        let body = "Run this:\n```bash\n" + (1...30).map { "echo step \($0)" }.joined(separator: "\n") + "\n```\nThen tell me."
        let preview = NoteLookCaps.preview(body)
        XCTAssertFalse(preview.components(separatedBy: "```").count.isMultiple(of: 2), "fences are balanced: \(preview)")
        let fenceFirst = "```bash\n" + (1...30).map { "echo step \($0)" }.joined(separator: "\n") + "\n```"
        XCTAssertFalse(NoteLookCaps.preview(fenceFirst).components(separatedBy: "```").count.isMultiple(of: 2))
        XCTAssertFalse(build(note(body)).string.contains("```"))
    }

    // MARK: B3, the kind label

    func testTheKindLabelIsReadTolerantlyAndOnlyWhenItLeads() {
        let cases: [(String, OperatorNoteKind, String)] = [
            ("Handoff: the docs", .handoff, "The docs"),
            ("handoff:the docs", .handoff, "The docs"),
            ("HANDOFF : the docs", .handoff, "The docs"),
            ("Hand-off: the docs", .handoff, "The docs"),
            ("Hand off: the docs", .handoff, "The docs"),
            ("**Handoff:** the docs", .handoff, "The docs"),
            ("**Handoff**: the docs", .handoff, "The docs"),
            ("## Status: green", .status, "Green"),
            ("  status:  green", .status, "Green"),
            ("Status update: build 41 is green", .status, "Build 41 is green"),
            ("_Status_: green", .status, "Green"),
            ("\nStatus: green", .status, "Green"),
        ]
        for (input, kind, body) in cases {
            let parsed = OperatorNoteKind.classify(input)
            XCTAssertEqual(parsed.kind, kind, input)
            XCTAssertEqual(parsed.body, body, input)
        }
        for plain in ["The status: green", "Status quo is fine: carry on", "Statuses: many", "Handoffs: two today",
                      "Status:", "Handoff:   ", "Archive summary", "A long first sentence. Status: green", ""] {
            let parsed = OperatorNoteKind.classify(plain)
            XCTAssertEqual(parsed.kind, .note, plain)
            XCTAssertEqual(parsed.body, plain, "an ordinary note is untouched: " + plain)
        }
    }

    func testAStatusNoteIsOneQuietLineInPlainWords() {
        let text = build(note("Status: build **41** is green; see `make ci-local`. The full suite is queued."))
        XCTAssertTrue(text.string.contains("Build 41 is green; see make ci-local."), text.string)
        XCTAssertTrue(text.string.contains("\u{25BE} Expand"))
        XCTAssertEqual(text.string.components(separatedBy: "\n").filter { !$0.isEmpty }.count, 1, "one line until opened")
    }

    // MARK: B4, no dead controls

    /// Every button on every card state routes to an action a renderer handles.
    func testEveryNoteButtonHasAHandler() {
        let handled = OperatorNoteCard.actionNames.union(["fold"])
        let long = (1...14).map { "Point \($0)." }.joined(separator: "\n")
        for m in [note("Short."), note(long), note("Status: green."), note("Handoff: yours."), note(long, queued: true),
                  note("No reply route.", reply: false)] {
            for expanded in [false, true] {
                for b in buttons(build(m, expanded: expanded)) {
                    XCTAssertTrue(handled.contains(b.action), "\(b.title) -> \(b.action) has no handler")
                }
            }
        }
        let queued = build(note("Handoff: yours.", queued: true))
        XCTAssertTrue(queued.string.contains("queued"))
        XCTAssertFalse(buttons(queued).contains { ["Send", "Discard"].contains($0.title) },
                       "a queued note has no send or discard here: the transcript never had one")
    }

    func testTheDefaultRendererRoutesNoteButtonsAndNeverLeaksADocumentLink() {
        let coordinator = TranscriptDocView.Coordinator()
        var seen: [String] = []
        coordinator.onNoteAction = { action, _ in seen.append(action); return true }
        var refs: [String] = []
        coordinator.onOpenFileRef = { refs.append($0) }
        let view = NSTextView()
        view.delegate = coordinator
        let id = UUID()
        for action in ["notereply", "notecopy", "notetab"] {
            XCTAssertTrue(coordinator.textView(view, clickedOnLink: TranscriptDoc.linkURL(action: action, message: id), at: 0))
        }
        XCTAssertEqual(seen, ["notereply", "notecopy", "notetab"])
        XCTAssertTrue(coordinator.textView(view, clickedOnLink: TranscriptDoc.linkURL(action: "some-future-action", message: id), at: 0),
                      "an unknown document link is consumed, never handed to the OS")
        let payload = TranscriptDoc.registerCopyPayload("AppUpdateWatch.swift:140")
        XCTAssertTrue(coordinator.textView(view, clickedOnLink: URL(string: "commandem-chat://fileref/\(payload)")!, at: 0))
        XCTAssertEqual(refs, ["AppUpdateWatch.swift:140"])
        var opened: [URL] = []
        let saved = LinkOpen.system
        LinkOpen.system = LinkOpen.System(open: { url, _, _, _ in opened.append(url) },
            handler: { _ in nil }, ask: { _ in .cancel }, notice: { _ in })
        defer { LinkOpen.system = saved }
        XCTAssertTrue(coordinator.textView(view, clickedOnLink: URL(string: "https://example.com")!, at: 0),
                      "a web link is opened by the router, never by the text view's default handler")
        XCTAssertEqual(opened.map(\.absoluteString), ["https://example.com"])
    }

    func testReplyPrefillsTheComposerThroughTheSharedHandler() {
        var drafts: [String] = []
        let actions = ChatRowActions(copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { drafts.append($0) }, resend: { _ in }, retry: {}, toggleTool: { _ in }, openFile: { _ in })
        let m = note("Handoff: yours.")
        XCTAssertTrue(OperatorNoteCard.perform("notereply", message: m, actions: actions))
        XCTAssertEqual(drafts.count, 1)
        XCTAssertTrue(drafts.first?.contains("@coord-lane") == true)
        XCTAssertFalse(OperatorNoteCard.perform("notereply", message: note("No route.", reply: false), actions: actions))
        XCTAssertFalse(OperatorNoteCard.perform("notetab", message: m, actions: actions), "no open tab, no action")
        XCTAssertFalse(OperatorNoteCard.perform("fold", message: m, actions: actions))
    }

    // MARK: the envelope and the reply route

    func testTheCardHidesTheEnvelopeAndTheReplyHint() {
        let s = build(note("Gates passed.")).string
        XCTAssertTrue(s.contains("@coord-lane"), s)
        XCTAssertTrue(s.contains("Gates passed."), s)
        for hidden in ["[operator from", "To reply to", "commandem announce"] {
            XCTAssertFalse(s.contains(hidden), hidden + " must not show: " + s)
        }
    }

    func testAnOpenedCardShowsTheReplyCommandAndTheLaneAddress() {
        let open = build(note("ok"), expanded: true).string
        XCTAssertTrue(open.contains("commandem announce --to @coord-lane --yes -- Commandem \"<your reply>\""), open)
        XCTAssertTrue(open.contains("current lane address: codex@8a60477f"), open)
        XCTAssertFalse(build(note("ok")).string.contains("commandem announce"))
    }

    func testAnOpenedNamedLaneCardShowsItsLaneInstructionsOnce() throws {
        let base = note("ok")
        var m = CommandemChat.ChatMessage(role: "user",
            text: base.text + "\n\nLane instructions: ~/Library/Application Support/Commandem/lanes/coord-lane.md")
        m.automaticReason = .operatorNote
        let card = try XCTUnwrap(OperatorNoteCard.card(for: m))
        XCTAssertNotNil(card.laneInstructions)
        let open = build(m, expanded: true).string
        XCTAssertTrue(open.contains("Lane instructions: ~/Library"), open)
        XCTAssertEqual(open.components(separatedBy: "commandem announce --to").count - 1, 1, open)
        XCTAssertFalse(open.contains("Reply route"), open)
    }

    func testARestoredNoteDrawsTheSameCardAsALiveOne() {
        let live = note("Gates passed.")
        var restored = CommandemChat.ChatMessage(role: "user", text: live.text, timestamp: live.timestamp, historical: true)
        restored.automaticReason = nil
        XCTAssertEqual(build(live).string, build(restored).string, "reloaded history renders exactly like live delivery")
    }

    // MARK: B1, the seal

    func testShippedNoteCardsSealUnderEveryLookAndAForeignAttachmentStillRefuses() {
        let notes = Snapshot.noteLookFixture().filter { OperatorNoteCard.card(for: $0) != nil }
        XCTAssertGreaterThan(notes.count, 6, "INSTRUMENT_INVALID: the fixture must hold note cards")
        for preset in ChatStylePreset.allCases {
            for expandAll in [false, true] {
                let built = TranscriptDoc.buildWithRanges(notes, style: style(preset), newMarker: nil,
                    policy: .init(canRetry: false, expanded: expandAll ? Set(notes.map(\.id)) : [], expandedTools: []))
                var avatars = 0
                built.text.enumerateAttribute(.attachment, in: NSRange(location: 0, length: built.text.length)) { v, _, _ in
                    if v is NoteAvatarAttachment { avatars += 1 }
                }
                XCTAssertGreaterThan(avatars, 0, "INSTRUMENT_INVALID: the cards must carry avatars (\(preset.name))")
                // Seal note by note: the whole fixture is larger than one reading window by design.
                for m in notes {
                    let one = TranscriptDoc.buildWithRanges([m], style: style(preset), newMarker: nil,
                        policy: .init(canRetry: false, expanded: expandAll ? [m.id] : [], expandedTools: [])).text
                    guard one.length <= HistoryReadingWindow.maximumPaintedCost else { continue }
                    let seal = ChatHistoryViewport.sealNativeBodyReporting(one)
                    XCTAssertNotNil(seal.sealed, "\(preset.name) expanded=\(expandAll): \(seal.rejection ?? "")")
                }
            }
        }
        let foreign = NSMutableAttributedString(string: "x")
        let attachment = NSTextAttachment()
        attachment.image = NSImage(size: NSSize(width: 4, height: 4))
        foreign.append(NSAttributedString(attachment: attachment))
        let refused = ChatHistoryViewport.sealNativeBodyReporting(foreign)
        XCTAssertNil(refused.sealed, "only the note avatar type is admitted")
        XCTAssertTrue((refused.rejection ?? "").contains("NSTextAttachment"), refused.rejection ?? "")
    }
}
