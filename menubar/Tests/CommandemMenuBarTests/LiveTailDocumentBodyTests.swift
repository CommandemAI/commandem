import AppKit
import SwiftUI
import UniformTypeIdentifiers
import XCTest
@testable import CommandemMenuBar

/// Group B of the 2026-11-13 re-audit: the live tail (the newest rows) draws through the document builder,
/// sits at the document's spacing, and a thinking flush costs a bounded amount.
/// Each behaviour test was seen red against the pre-fix behaviour (see the commit body for the output).
@MainActor
final class LiveTailDocumentBodyTests: XCTestCase {
    override func setUp() {
        super.setUp()
        HarnessLookSwitch.note = .shipped; HarnessLookSwitch.think = .shipped
    }
    override func tearDown() {
        HarnessLookSwitch.note = .shipped; HarnessLookSwitch.think = .shipped; HarnessLookSwitch.tailBodies = .document
        TranscriptDoc.stepLinesMemoEnabled = true
        TranscriptFragmentHost.fullWritesForTesting = false
        super.tearDown()
    }

    private func style(_ preset: ChatStylePreset, _ colour: ChatColourLevel, dark: Bool = true) -> TranscriptDoc.Style {
        var s = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        s.apply(look: Snapshot.chatLook(for: preset, colour: colour))
        s.colour = colour; s.dark = dark
        return s
    }

    private func msg(_ role: String, _ text: String, at seconds: TimeInterval = 0) -> CommandemChat.ChatMessage {
        var m = CommandemChat.ChatMessage(role: role, text: text)
        m.timestamp = Date(timeIntervalSince1970: 1_800_000_000 + seconds)
        return m
    }

    private func note(_ body: String, at seconds: TimeInterval) -> CommandemChat.ChatMessage {
        var m = msg("user", ChatAutomaticReason.operatorNote.wirePrefix + "[operator from @coord-lane] " + body, at: seconds)
        m.automaticReason = .operatorNote
        return m
    }

    private let everyBlock = """
    The reader is fixed. The check lives in `AppUpdateWatch.swift`.

    ```swift
    func isStale(_ launch: Date) -> Bool { true }
    ```

    > The owner asked for one batch.

    > [!WARNING]
    > The soak run has not been repeated.

    | Check | Result |
    |---|---|
    | Focused tests | passed |

    What is left:

    - regenerate the CLI reference
    - rerun the soak

    ```diff
    - let maxCol: CGFloat = 260
    + let budget = style.measure
    ```
    """

    private func laid(_ text: NSAttributedString, _ style: TranscriptDoc.Style, width: CGFloat = 700) -> NSTextView {
        let tv = TranscriptFragmentHost.makeTextView()
        (tv.layoutManager as? BubbleLayoutManager)?.bubbleVerticalPad = 5 * style.densityScale
        (tv.textContainer as? TranscriptBubbleTextContainer)?.lane = style.rowLook.lane
        tv.frame = NSRect(x: 0, y: 0, width: width, height: 10)
        tv.textStorage?.setAttributedString(text)
        tv.textContainer?.size = NSSize(width: width, height: CGFloat.greatestFiniteMagnitude)
        tv.layoutManager?.ensureLayout(for: tv.textContainer!)
        return tv
    }

    private func baseline(_ tv: NSTextView, at char: Int) -> CGFloat {
        let lm = tv.layoutManager!
        let g = lm.glyphIndexForCharacter(at: char)
        return lm.lineFragmentRect(forGlyphAt: g, effectiveRange: nil).minY + lm.location(forGlyphAt: g).y
    }

    private func printNativeSeam(_ messages: [CommandemChat.ChatMessage], style: TranscriptDoc.Style, label: String) {
        guard ProcessInfo.processInfo.environment["COMMANDEM_TAIL_LAYOUT_DIAGNOSTICS"] == "1" else { return }
        func report(_ name: String, _ text: NSAttributedString) {
            guard text.length > 0 else { print("TAIL_NATIVE \(label) \(name) empty"); return }
            let tv = laid(text, style)
            let layout = tv.layoutManager!, container = tv.textContainer!
            let used = layout.usedRect(for: container)
            let first = text.attribute(.paragraphStyle, at: 0, effectiveRange: nil) as? NSParagraphStyle
            let last = text.attribute(.paragraphStyle, at: text.length - 1, effectiveRange: nil) as? NSParagraphStyle
            var lines: [String] = []
            layout.enumerateLineFragments(forGlyphRange: NSRange(location: 0, length: layout.numberOfGlyphs)) { rect, _, _, glyphs, _ in
                lines.append("g\(glyphs.location):y\(rect.minY):h\(rect.height)")
            }
            print("TAIL_NATIVE \(label) \(name) chars=\(text.length) used=\(NSStringFromRect(used)) extra=\(NSStringFromRect(layout.extraLineFragmentRect)) firstBefore=\(first?.paragraphSpacingBefore ?? -1) lastAfter=\(last?.paragraphSpacing ?? -1) lines=\(lines.joined(separator: ","))")
        }
        report("document", TranscriptDoc.buildWithRanges(messages, style: style, newMarker: nil,
            policy: .init(canRetry: false, expanded: [], expandedTools: [])).text)
        for (index, message) in messages.prefix(2).enumerated() {
            let single = TranscriptFragmentHost.Single(grouped: ChatTranscriptView.tailGrouped(messages, at: index, boundary: nil))
            let raw = TranscriptFragmentHost.fragment([message], style: style, expanded: [], expandedRuns: [], single: single)
            let hosted = TranscriptFragmentHost.hosted(raw)
            report("row\(index)-raw", raw)
            report("row\(index)-hosted-trail\(hosted.trail)", hosted.text)
            if raw.string.hasSuffix("\n") {
                report("row\(index)-minus-one-LF", raw.attributedSubstring(from: NSRange(location: 0, length: raw.length - 1)))
            }
            if hosted.text.length > 0 {
                let noLead = NSMutableAttributedString(attributedString: raw)
                let paragraph = (noLead.string as NSString).paragraphRange(for: NSRange(location: 0, length: 0))
                if let old = noLead.attribute(.paragraphStyle, at: 0, effectiveRange: nil) as? NSParagraphStyle {
                    let zero = old.mutableCopy() as! NSMutableParagraphStyle; zero.paragraphSpacingBefore = 0
                    noLead.addAttribute(.paragraphStyle, value: zero, range: paragraph)
                    report("row\(index)-zero-leading-before", noLead)
                }
            }
        }
    }

    // MARK: B4, bodies

    /// The tail's row and the settled document draw a message with the SAME attributed text, under every
    /// look and colour level: the row asks the function the document's build loop calls.
    func testATailMessageIsTheDocumentsOwnFragmentUnderEveryLookAndColourLevel() throws {
        let displayed = [msg("user", "Show me every block type.", at: 0), msg("assistant", everyBlock, at: 20),
                         msg("assistant", "And one more thing.", at: 40), msg("user", "Thanks.", at: 60)]
        for preset in [ChatStylePreset.conversation, .console, .page] {
            for colour in [ChatColourLevel.off, .calm, .balanced, .vivid] {
                for dark in [true, false] {
                    let s = style(preset, colour, dark: dark)
                    let doc = TranscriptDoc.buildWithRanges(displayed, style: s, newMarker: nil,
                        policy: .init(canRetry: false, expanded: [], expandedTools: []))
                    for (i, m) in displayed.enumerated() {
                        let name = "\(preset)/\(colour)/\(dark ? "dark" : "light")/row \(i)"
                        let context = try XCTUnwrap(ChatTranscriptView.tailDocContext(displayed, at: i, boundary: nil, style: s),
                                                    name + ": the tail must draw this row through the document builder")
                        let tail = TranscriptFragmentHost.fragment([m], style: s, expanded: [], expandedRuns: [], single: context)
                        let settled = doc.text.attributedSubstring(from: try XCTUnwrap(doc.ranges[m.id]))
                        XCTAssertTrue(tail.isEqual(to: settled), name + ": the tail and the document differ")
                    }
                }
            }
        }
    }

    /// The document's block drawing really is in the tail's fragment (the treatment is delivered): a code
    /// card, a quote, an alert with its label, a table and a diff card, and no raw alert marker.
    func testTheTailFragmentCarriesTheDocumentsBlocks() throws {
        let displayed = [msg("user", "Show me."), msg("assistant", everyBlock, at: 20)]
        let s = style(.console, .vivid)
        let context = try XCTUnwrap(ChatTranscriptView.tailDocContext(displayed, at: 1, boundary: nil, style: s))
        let text = TranscriptFragmentHost.fragment([displayed[1]], style: s, expanded: [], expandedRuns: [], single: context)
        var kinds: [String] = []
        text.enumerateAttribute(TranscriptDoc.blockAttr, in: NSRange(location: 0, length: text.length)) { v, _, _ in
            if let block = v as? BlockDecoration { kinds.append("\(block.kind)") }
        }
        XCTAssertTrue(kinds.contains { $0.contains("code") }, "code cards: \(Set(kinds))")
        XCTAssertFalse(text.string.contains("[!WARNING]"), "an alert is drawn, not printed raw")
        XCTAssertTrue(text.string.contains("Warning"))
        XCTAssertFalse(text.string.contains("```"))
        XCTAssertFalse(text.string.contains("|---|"), "a table is drawn, not printed raw")
    }

    func testTheTailTakesGroupingAndTheExchangeHairlineFromTheDocumentRule() throws {
        let displayed = [msg("user", "one", at: 0), msg("assistant", "reply", at: 10), msg("assistant", "more", at: 20),
                         msg("user", "two", at: 30)]
        let console = style(.console, .balanced)
        let second = try XCTUnwrap(ChatTranscriptView.tailDocContext(displayed, at: 2, boundary: nil, style: console))
        XCTAssertTrue(second.grouped); XCTAssertFalse(second.headerShown)
        let user = try XCTUnwrap(ChatTranscriptView.tailDocContext(displayed, at: 3, boundary: nil, style: console))
        XCTAssertTrue(user.rule, "Console draws the exchange hairline above a user turn that follows a reply")
        XCTAssertFalse(try XCTUnwrap(ChatTranscriptView.tailDocContext(displayed, at: 3, boundary: nil,
                                                                      style: style(.conversation, .balanced))).rule)
        XCTAssertFalse(try XCTUnwrap(ChatTranscriptView.tailDocContext(displayed, at: 2, boundary: 2, style: console)).grouped,
                       "the New divider starts a group")
        // Rows the document does not draw as a message keep their own renderer.
        var tool = msg("tool", ""); tool.toolName = "Bash"
        XCTAssertNil(ChatTranscriptView.tailDocContext([tool], at: 0, boundary: nil, style: console))
        XCTAssertNil(ChatTranscriptView.tailDocContext([msg("system", "x")], at: 0, boundary: nil, style: console))
        HarnessLookSwitch.tailBodies = .rows
        XCTAssertNil(ChatTranscriptView.tailDocContext(displayed, at: 1, boundary: nil, style: console),
                     "the harness switch restores the row renderer for the probe's baseline arm")
    }

    // MARK: B5, spacing

    /// Lays the rows out the way the transcript's stack does (row spacing, each hosted fragment's slot) and
    /// returns the baseline of `needle` in each row, in the stack's coordinates.
    private func tailBaselines(_ displayed: [CommandemChat.ChatMessage], needles: [String],
                               _ s: TranscriptDoc.Style) throws -> [CGFloat] {
        let spacing = ChatTranscriptView.tailRowSpacing * s.densityScale
        var top: CGFloat = 0
        var out: [CGFloat] = []
        for (i, m) in displayed.enumerated() {
            let single = TranscriptFragmentHost.Single(grouped: ChatTranscriptView.tailGrouped(displayed, at: i, boundary: nil))
            let ready = TranscriptFragmentHost.hosted(
                TranscriptFragmentHost.fragment([m], style: s, expanded: [], expandedRuns: [], single: single))
            let tv = laid(ready.text, s)
            tv.textContainerInset = .zero
            let insets = TranscriptFragmentHost.slotInsets(density: s.densityScale, underFragment: true)
            let height = try XCTUnwrap(TranscriptFragmentHost.height(tv, width: 700, trail: ready.trail,
                                                                    bottomRoom: TranscriptFragmentHost.bottomRoom(density: s.densityScale), leading: ready.leading))
            if ProcessInfo.processInfo.environment["COMMANDEM_TAIL_LAYOUT_DIAGNOSTICS"] == "1", let lm = tv.layoutManager {
                let lastBottom = lm.lineFragmentRect(forGlyphAt: lm.numberOfGlyphs - 1, effectiveRange: nil).maxY
                print("TAIL_FRACTION requestedLeading=\(ready.leading) inset=\(tv.textContainerInset.height) nativeOrigin=\(tv.textContainerOrigin.y) lastRealBottom=\(lastBottom) height=\(height) stack=\(spacing) slotTop=\(insets.top) slotBottom=\(insets.bottom)")
            }
            if i > 0 { top += spacing }
            top += insets.top
            let at = (ready.text.string as NSString).range(of: needles[i]).location
            guard at != NSNotFound else { throw XCTSkip("INSTRUMENT: \(needles[i]) is not in the hosted text: \(ready.text.string)") }
            out.append(top + tv.textContainerOrigin.y + baseline(tv, at: at))
            top += height + insets.bottom
        }
        return out
    }

    private func documentBaselines(_ displayed: [CommandemChat.ChatMessage], needles: [String],
                                   _ s: TranscriptDoc.Style) -> [CGFloat] {
        let doc = TranscriptDoc.buildWithRanges(displayed, style: s, newMarker: nil,
            policy: .init(canRetry: false, expanded: [], expandedTools: []))
        let tv = laid(doc.text, s)
        return needles.map { needle in
            let at = (doc.text.string as NSString).range(of: needle).location
            XCTAssertNotEqual(at, NSNotFound, needle)
            return at == NSNotFound ? 0 : baseline(tv, at: at)
        }
    }

    /// Consecutive status notes are one compact group in BOTH paths: the distance from one note's line to
    /// the next is the same in the tail as in the document (it was about 36pt against the document's
    /// line pitch, from an empty last line per text view plus the stack's spacing).
    func testConsecutiveStatusNotesSitAsFarApartInTheTailAsInTheDocument() throws {
        let notes = [note("Status: build is green.", at: 0), note("Status: tests are green.", at: 30),
                     note("Status: snapshots rendered.", at: 60)]
        // The banner capitalises the first word, so the needles start at its second letter.
        let needles = ["uild is green", "ests are green", "napshots rendered"]
        for preset in [ChatStylePreset.conversation, .console, .page] {
            let s = style(preset, .vivid)
            printNativeSeam(notes, style: s, label: "status-\(preset)")
            let doc = documentBaselines(notes, needles: needles, s)
            let tail = try tailBaselines(notes, needles: needles, s)
            for i in 1..<notes.count {
                let d = doc[i] - doc[i - 1], t = tail[i] - tail[i - 1]
                XCTAssertEqual(t, d, accuracy: 0.01, "\(preset): status note \(i) pitch tail \(t) vs document \(d)")
            }
            print("TAIL_SPACING status \(preset) document=\(doc[1] - doc[0]) tail=\(tail[1] - tail[0])")
        }
    }

    /// Note cards, and a note after an ordinary message, keep the document's distance too.
    func testNoteCardsSitAsFarApartInTheTailAsInTheDocument() throws {
        let cards = [note("The reader is merged and pages.", at: 0), note("Handoff: the table fixes are yours.", at: 30),
                     note("One more point about the soak run.", at: 60)]
        let needles = ["reader is merged", "table fixes are yours", "about the soak run"]
        for preset in [ChatStylePreset.conversation, .console, .page] {
            let s = style(preset, .vivid)
            printNativeSeam(cards, style: s, label: "card-\(preset)")
            let doc = documentBaselines(cards, needles: needles, s)
            let tail = try tailBaselines(cards, needles: needles, s)
            for i in 1..<cards.count {
                XCTAssertEqual(tail[i] - tail[i - 1], doc[i] - doc[i - 1], accuracy: 0.001, "\(preset): card \(i)")
            }
            print("TAIL_SPACING card \(preset) document=\(doc[1] - doc[0]) tail=\(tail[1] - tail[0])")
        }
    }

    func testAHostedFragmentKeepsClosedParagraphMetricsWithoutSizingTheExtraLine() throws {
        let s = style(.conversation, .vivid)
        let fragment = TranscriptFragmentHost.fragment([note("Status: build is green.", at: 0)], style: s, expanded: [], expandedRuns: [])
        let ready = TranscriptFragmentHost.hosted(fragment)
        let first = try XCTUnwrap(fragment.attribute(.paragraphStyle, at: 0, effectiveRange: nil) as? NSParagraphStyle)
        XCTAssertEqual(ready.leading, first.paragraphSpacingBefore)
        XCTAssertEqual(ready.text.string, "\n" + fragment.string, "only one display spacer precedes the unchanged closed body")
        XCTAssertEqual(ready.text.length, fragment.length + 1)
        let expected = NSMutableAttributedString(attributedString: fragment)
        let paragraph = first.mutableCopy() as! NSMutableParagraphStyle
        paragraph.paragraphSpacingBefore = 0
        expected.addAttribute(.paragraphStyle, value: paragraph,
            range: (expected.string as NSString).paragraphRange(for: NSRange(location: 0, length: 0)))
        let body = ready.text.attributedSubstring(from: NSRange(location: 1, length: fragment.length))
        XCTAssertTrue(body.isEqual(to: expected), "every original attribute/ID/link is retained except the relocated first leading")
        for key in [TranscriptDoc.bubbleAttr, TranscriptDoc.blockAttr, TranscriptDoc.bandAttr, .link, .attachment] {
            XCTAssertNil(ready.text.attribute(key, at: 0, effectiveRange: nil), "spacer has no content decoration or action")
        }
        XCTAssertTrue(ready.text.string.hasSuffix("\n"), "the real terminal LF remains")
        XCTAssertTrue(TranscriptFragmentHost.hosted(ready.text).text.isEqual(to: ready.text), "hosting is idempotent")
        let tv = laid(ready.text, s)
        tv.textContainerInset = .zero
        XCTAssertEqual(tv.textContainerOrigin.y, 0)
        let lm = try XCTUnwrap(tv.layoutManager), container = try XCTUnwrap(tv.textContainer)
        XCTAssertGreaterThan(lm.extraLineFragmentRect.height, 0, "native empty-line opposite is delivered")
        let lastLine = lm.lineFragmentRect(forGlyphAt: lm.numberOfGlyphs - 1, effectiveRange: nil)
        let height = try XCTUnwrap(TranscriptFragmentHost.height(tv, width: 700, trail: ready.trail, bottomRoom: 0))
        XCTAssertEqual(height, ceil(lastLine.maxY - ready.leading) + ready.leading)
        XCTAssertLessThan(height, lm.usedRect(for: container).height,
                          "the empty native extra line is excluded, without deleting the real newline")
        XCTAssertEqual(TranscriptFragmentHost.hosted(NSAttributedString(string: "\n\n")).text.length, 0)
    }

    func testEmbeddedLeadingUsesActualFractionalTextKitAdvanceAndZeroNativeOrigin() throws {
        let s = style(.console, .balanced)
        let raw = TranscriptFragmentHost.fragment([note("Status: fractional marker is green.", at: 0)],
            style: s, expanded: [], expandedRuns: [])
        let ready = TranscriptFragmentHost.hosted(raw)
        XCTAssertEqual(ready.leading, 7.5, accuracy: 0.01, "INSTRUMENT: actual Console authored fraction")
        let embedded = laid(ready.text, s)
        let withoutLeading = NSMutableAttributedString(attributedString: raw)
        let paragraph = try XCTUnwrap(raw.attribute(.paragraphStyle, at: 0, effectiveRange: nil) as? NSParagraphStyle)
            .mutableCopy() as! NSMutableParagraphStyle
        paragraph.paragraphSpacingBefore = 0
        withoutLeading.addAttribute(.paragraphStyle, value: paragraph,
            range: (withoutLeading.string as NSString).paragraphRange(for: NSRange(location: 0, length: 0)))
        let plain = laid(withoutLeading, s)
        let a = (ready.text.string as NSString).range(of: "marker").location
        let b = (withoutLeading.string as NSString).range(of: "marker").location
        XCTAssertNotEqual(a, NSNotFound); XCTAssertNotEqual(b, NSNotFound)
        guard a != NSNotFound, b != NSNotFound else { return }
        XCTAssertEqual(embedded.textContainerInset, .zero)
        XCTAssertEqual(embedded.textContainerOrigin, .zero)
        let layout = try XCTUnwrap(embedded.layoutManager)
        XCTAssertEqual(layout.lineFragmentRect(forGlyphAt: 0, effectiveRange: nil).height,
                       ready.leading, accuracy: 0.01, "actual spacer line must retain the half point")
        XCTAssertEqual(baseline(embedded, at: a) - baseline(plain, at: b), ready.leading, accuracy: 0.01,
                       "native authored text advances exactly once, without an inset/origin rounding loss")
        let room = TranscriptFragmentHost.bottomRoom(density: s.densityScale)
        let embeddedHeight = try XCTUnwrap(TranscriptFragmentHost.height(embedded, width: 700, trail: 0, bottomRoom: room,
                                                                        leading: ready.leading))
        let plainHeight = try XCTUnwrap(TranscriptFragmentHost.height(plain, width: 700, trail: 0, bottomRoom: room))
        XCTAssertEqual(embeddedHeight - plainHeight, ready.leading, accuracy: 0.01,
                       "slot includes the native fraction once and preserves the same bottom room")
        XCTAssertEqual(raw.string, withoutLeading.string)
        XCTAssertTrue(ready.text.string.hasSuffix("\n"))
    }

    func testHostedMarkerDoesNotEnterNativeSelectAllExportOrModelCopy() throws {
        let s = style(.conversation, .vivid)
        let message = note("Owned native selected body.\n\nSecond paragraph.", at: 0)
        let original = message.text
        let raw = TranscriptFragmentHost.fragment([message], style: s, expanded: [], expandedRuns: [])
        let ready = TranscriptFragmentHost.hosted(raw)
        let view = laid(ready.text, s)
        let board = NSPasteboard.withUniqueName()
        defer { board.releaseGlobally() }
        func export() throws -> String {
            board.clearContents()
            let formats = view.writablePasteboardTypes
            XCTAssertFalse(formats.isEmpty, "actual native formats, never a forced unsupported string type")
            XCTAssertTrue(view.writeSelection(to: board, types: formats))
            let values = board.readObjects(forClasses: [NSAttributedString.self], options: nil)
            XCTAssertEqual(values?.count, 1)
            return try XCTUnwrap(values?.first as? NSAttributedString).string
        }
        let partial = (view.string as NSString).range(of: "native selected body")
        XCTAssertNotEqual(partial.location, NSNotFound)
        view.setSelectedRange(partial)
        XCTAssertEqual(try export(), "native selected body", "opposed actual partial-selection export")
        view.selectAll(nil)
        let selected = view.selectedRange()
        XCTAssertEqual(selected, NSRange(location: 0, length: ready.text.length))
        XCTAssertEqual(try export(), raw.string, "display-only spacer must not become copied content; real terminal LF stays")
        XCTAssertEqual(view.selectedRange(), selected, "native export preserves the actual selection")
        XCTAssertEqual(view.string, ready.text.string, "export never mutates hosted storage")
        var copied: [String] = []
        let actions = ChatRowActions(copy: { copied.append($0) }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {}, toggleTool: { _ in }, openFile: { _ in })
        ChatMessageMenu.perform(.copy, message: message, contextTurn: nil, actions: actions)
        XCTAssertEqual(copied, [OperatorNoteCard.readableCopy(message)])
        XCTAssertEqual(message.text, original)
    }

    func testHostedMarkerIsExcludedFromDirectNativeFormatsAndMultipleSelections() throws {
        let s = style(.conversation, .vivid)
        let paragraph = NSMutableParagraphStyle(); paragraph.paragraphSpacingBefore = 7.5
        // A real body-leading LF is content. Only the separately tagged spacer may be omitted.
        let raw = NSAttributedString(string: "\nHeader alpha\n\nBody beta\n", attributes: [
            .font: NSFont.systemFont(ofSize: 14), .paragraphStyle: paragraph])
        let ready = TranscriptFragmentHost.hosted(raw)
        XCTAssertEqual(ready.text.string, "\n" + raw.string)
        let view = laid(ready.text, s), reference = laid(raw, s)
        view.selectAll(nil)
        let advertised = view.writablePasteboardTypes
        print("HOSTED-DIRECT-FORMATS " + advertised.map(\.rawValue).joined(separator: ","))
        let plain = try XCTUnwrap(advertised.first { type in
            type == .string || type.rawValue == "NSStringPboardType"
                || UTType(type.rawValue)?.conforms(to: .plainText) == true
        }, "INSTRUMENT: native view must advertise a supported plain-text format")
        var formats: [(NSPasteboard.PasteboardType, Bool)] = [(plain, true)]
        if let rtf = advertised.first(where: { $0 == .rtf || $0.rawValue == "NSRTFPboardType" }) {
            formats.append((rtf, false))
        }
        let board = NSPasteboard.withUniqueName()
        defer { board.releaseGlobally() }
        func write(_ target: NSTextView, type: NSPasteboard.PasteboardType, plain: Bool) throws -> String {
            board.clearContents()
            // NSTextView's single-type API requires the type to be declared by its caller.
            board.declareTypes([type], owner: nil)
            XCTAssertTrue(target.writeSelection(to: board, type: type), "actual single-type native export")
            if plain {
                let values = board.readObjects(forClasses: [NSString.self], options: nil)
                XCTAssertEqual(values?.count, 1)
                return try XCTUnwrap(values?.first as? String)
            }
            let values = board.readObjects(forClasses: [NSAttributedString.self], options: nil)
            XCTAssertEqual(values?.count, 1)
            return try XCTUnwrap(values?.first as? NSAttributedString).string
        }
        let alpha = (raw.string as NSString).range(of: "alpha")
        let beta = (raw.string as NSString).range(of: "beta")
        for (format, isPlain) in formats {
            view.setSelectedRange(NSRange(location: alpha.location + 1, length: alpha.length))
            XCTAssertEqual(try write(view, type: format, plain: isPlain), "alpha", "healthy nonmarker selection")
            view.selectAll(nil)
            let all = view.selectedRanges
            XCTAssertEqual(try write(view, type: format, plain: isPlain), raw.string,
                           "single-type Select All preserves legitimate body LF, excludes only tagged display LF")
            XCTAssertEqual(view.selectedRanges, all)
            // One selection contains the marker plus the first source paragraph; another selects beta.
            let first = NSRange(location: 0, length: NSMaxRange(alpha) + 1)
            view.selectedRanges = [NSValue(range: first), NSValue(range: NSRange(location: beta.location + 1, length: beta.length))]
            reference.selectedRanges = [NSValue(range: NSRange(location: 0, length: NSMaxRange(alpha))), NSValue(range: beta)]
            let selections = view.selectedRanges
            let expected = try write(reference, type: format, plain: isPlain)
            XCTAssertEqual(try write(view, type: format, plain: isPlain), expected,
                           "native multiselection content equals the unmarked native reference")
            XCTAssertEqual(view.selectedRanges, selections)
            // A marker-only selection is not new copied content and cannot replace the board with a phantom LF.
            view.setSelectedRange(NSRange(location: 0, length: 1))
            board.clearContents(); board.declareTypes([format], owner: nil)
            XCTAssertFalse(view.writeSelection(to: board, type: format), "marker-only native export refuses")
            XCTAssertNil(board.data(forType: format), "no native payload is written for display-only selection")
            XCTAssertEqual(view.selectedRange(), NSRange(location: 0, length: 1))
        }
        XCTAssertEqual(view.string, ready.text.string)
        XCTAssertEqual(reference.string, raw.string)
    }

    // MARK: B6, the cost of a thinking flush

    private func run(_ settled: Int, thinking: String) -> [CommandemChat.ChatMessage] {
        let rows = (0..<settled).map { i -> CommandemChat.ChatMessage in
            msg("thinking", "Settled thought \(i): " + String(repeating: "checking the reader and the seal. ", count: 14), at: Double(i))
        }
        return StreamingTail.timelineRun(settled: rows, thinking: thinking, provider: "claude")
    }

    /// A flush replaces only the step that moved: the header and the settled steps keep their characters
    /// and their layout, and the result is exactly what a full rebuild would have written.
    func testAThinkingFlushRewritesOnlyTheStepThatMoved() throws {
        let s = style(.conversation, .vivid)
        let tv = TranscriptFragmentHost.makeTextView()
        let storage = try XCTUnwrap(tv.textStorage)
        var thought = "First I read the audit."
        let settled = run(6, thinking: thought).dropLast()
        func flush() -> (TranscriptFragmentHost.Write, NSAttributedString) {
            let rows = Array(settled) + StreamingTail.timelineRun(settled: [], thinking: thought, provider: "claude")
            let ready = TranscriptFragmentHost.hosted(TranscriptFragmentHost.fragment(rows, style: s, expanded: [], expandedRuns: []))
            return (TranscriptFragmentHost.write(ready.text, to: storage), ready.text)
        }
        XCTAssertEqual(flush().0, .full, "the first write installs everything")
        var writes: [TranscriptFragmentHost.Write] = []
        for extra in [" Then the link choke point.", " Then the file references.", " Then the tail bodies."] {
            thought += extra
            let (how, expected) = flush()
            writes.append(how)
            // An incremental write must leave exactly what a full rebuild installs (attributes fixed alike).
            let fresh = NSTextStorage(attributedString: expected)
            fresh.ensureAttributesAreFixed(in: NSRange(location: 0, length: fresh.length))
            storage.ensureAttributesAreFixed(in: NSRange(location: 0, length: storage.length))
            XCTAssertEqual(storage.string, expected.string)
            XCTAssertTrue(storage.isEqual(to: fresh), "an incremental write must equal a full rebuild")
        }
        let nativeText = storage.string as NSString
        let heading = nativeText.range(of: "Thinking").location
        XCTAssertNotEqual(heading, NSNotFound, "the actual thinking header is still present")
        guard heading != NSNotFound else { return }
        let header = nativeText.range(of: "\n", options: [],
            range: NSRange(location: heading, length: nativeText.length - heading)).location
        XCTAssertNotEqual(header, NSNotFound)
        for how in writes {
            guard case .tail(let from) = how else { return XCTFail("a flush rewrote the whole block: \(writes)") }
            XCTAssertGreaterThan(from, header, "the header and the settled steps are left alone")
        }
        XCTAssertEqual(flush().0, .unchanged, "nothing moved, nothing written")
        // The hairline is still ONE decoration over the whole list.
        let listStart = header + 1
        var effective = NSRange(location: 0, length: 0)
        let decoration = storage.attribute(TranscriptDoc.bubbleAttr, at: listStart, longestEffectiveRange: &effective,
                                           in: NSRange(location: 0, length: storage.length))
        XCTAssertNotNil(decoration as? BubbleDecoration)
        XCTAssertTrue(storage.string.hasSuffix("\n"), "the closed native paragraph is retained")
        XCTAssertEqual(NSMaxRange(effective), storage.length - 1,
                       "one decoration excludes only the final LF, matching the document builder")
        XCTAssertNil(storage.attribute(TranscriptDoc.bubbleAttr, at: storage.length - 1, effectiveRange: nil))
    }

    /// A settled step is scanned once; a flush scans the thought in progress and nothing else.
    func testAFlushScansOnlyTheThoughtInProgress() {
        let s = style(.conversation, .vivid)
        let settled = Array(run(40, thinking: "x").dropLast())
        func build(_ thought: String) {
            let rows = settled + StreamingTail.timelineRun(settled: [], thinking: thought, provider: "claude")
            _ = TranscriptFragmentHost.fragment(rows, style: s, expanded: [], expandedRuns: [])
        }
        build("warm the memo")
        let before = TranscriptDoc.stepScansForTesting
        for i in 0..<10 { build("the thought grows \(i)") }
        XCTAssertEqual(TranscriptDoc.stepScansForTesting - before, 10,
                       "ten flushes scan ten thoughts in progress, not the settled steps again")
        TranscriptDoc.stepLinesMemoEnabled = false
        let off = TranscriptDoc.stepScansForTesting
        build("without the memo")
        XCTAssertEqual(TranscriptDoc.stepScansForTesting - off, NoteLookCaps.timelineClosedSteps,
                       "the control: without the memo every drawn step is scanned")
    }

    /// The key reads a fixed-size sample of each row, and only the rows a block can draw.
    func testTheKeyIsCheapIdentityNotTheFullText() {
        let s = style(.conversation, .vivid)
        let long = String(repeating: "a", count: 200_000)
        var a = msg("thinking", long), b = a
        b.text = String(long.dropLast(1)) + "b"
        XCTAssertNotEqual(TranscriptFragmentHost.key([a], style: s, expanded: [], expandedRuns: []),
                          TranscriptFragmentHost.key([b], style: s, expanded: [], expandedRuns: []), "the end is sampled")
        b = a; b.text += "more"
        XCTAssertNotEqual(TranscriptFragmentHost.key([a], style: s, expanded: [], expandedRuns: []),
                          TranscriptFragmentHost.key([b], style: s, expanded: [], expandedRuns: []), "the length is read")
        // A bounded scan still covers every character the renderer can consume. A same-length
        // mutation inside that source window must invalidate both the fragment key and memo.
        let visible = String(repeating: "a", count: 1000)
        a.text = visible; b = a
        var chars = Array(visible); chars[500] = "z"; b.text = String(chars)
        XCTAssertNotEqual(TranscriptFragmentHost.key([a], style: s, expanded: [], expandedRuns: []),
                          TranscriptFragmentHost.key([b], style: s, expanded: [], expandedRuns: []))
        let before = TranscriptDoc.thinkLines(a, lineChars: 1200, maxLines: 3).lines
        let after = TranscriptDoc.thinkLines(b, lineChars: 1200, maxLines: 3).lines
        XCTAssertNotEqual(before, after, "a memo entry cannot conceal an edit inside rendered source")
        a.text = "short"
        XCTAssertNotEqual(TranscriptFragmentHost.key([a], style: s, expanded: [], expandedRuns: []),
                          TranscriptFragmentHost.key([a], style: s, expanded: [a.id], expandedRuns: []))
        XCTAssertNotEqual(TranscriptFragmentHost.key([a], style: s, expanded: [], expandedRuns: []),
                          TranscriptFragmentHost.key([a], style: s, expanded: [], expandedRuns: [], single: .init(grouped: true)))
        // A long run: rows older than the block can draw are covered by the count alone.
        var rows = (0..<200).map { msg("thinking", "step \($0)") }
        let base = TranscriptFragmentHost.key(rows, style: s, expanded: [], expandedRuns: [])
        rows[0].text = "changed, but never drawn"
        XCTAssertEqual(TranscriptFragmentHost.key(rows, style: s, expanded: [], expandedRuns: []), base)
        rows[199].text = "the newest step moved"
        XCTAssertNotEqual(TranscriptFragmentHost.key(rows, style: s, expanded: [], expandedRuns: []), base)
        rows.append(msg("thinking", "one more"))
        XCTAssertNotEqual(TranscriptFragmentHost.key(rows, style: s, expanded: [], expandedRuns: []), base)
    }
    func testHomogeneousThinkingFragmentEqualsTheFullDocumentAcrossLooksAndExpansions() {
        let rows = run(20, thinking: "Fresh line one\nFresh line two")
        for preset in [ChatStylePreset.conversation, .console, .page] {
            for open in [false, true] {
                for all in [false, true] {
                    let s = style(preset, .vivid)
                    let runs: Set<UUID> = open ? [rows[5].id] : []
                    let expanded: Set<UUID> = all ? [TranscriptDoc.allStepsKey(rows[0].id)] : []
                    let actual = TranscriptFragmentHost.fragment(rows, style: s, expanded: expanded, expandedRuns: runs)
                    let expected = TranscriptDoc.buildWithRanges(rows, style: s, newMarker: nil,
                        policy: .init(canRetry: false, expanded: expanded, expandedTools: [], expandedRuns: runs)).text
                    XCTAssertTrue(actual.isEqual(to: expected), "\(preset) open=\(open) all=\(all)")
                }
            }
        }
    }


    private final class SeamWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }

    private func seamTextViews(_ root: NSView) -> [NSTextView] {
        (root as? NSTextView).map { [$0] } ?? root.subviews.flatMap(seamTextViews)
    }

    /// Native source baseline in the owned host's coordinates; no inferred row heights or recreated
    /// stack arithmetic. This includes the actual DocView/fragment origins and SwiftUI-assigned slots.
    private func seamBaseline(_ marker: String, in root: NSView) -> (view: NSTextView, y: CGFloat)? {
        let matches = seamTextViews(root).filter { $0.string.contains(marker) }
        guard matches.count == 1, let tv = matches.first, tv.frame.height > 0,
              let storage = tv.textStorage, let lm = tv.layoutManager, let tc = tv.textContainer else { return nil }
        let range = (storage.string as NSString).range(of: marker)
        guard range.location != NSNotFound else { return nil }
        lm.ensureLayout(for: tc)
        let glyph = lm.glyphIndexForCharacter(at: range.location)
        let line = lm.lineFragmentRect(forGlyphAt: glyph, effectiveRange: nil)
        let location = lm.location(forGlyphAt: glyph)
        let point = NSPoint(x: tv.textContainerOrigin.x + line.minX + location.x,
                            y: tv.textContainerOrigin.y + line.minY + location.y)
        guard tv.visibleRect.contains(point) else { return nil }
        let actual = tv.convert(point, to: root)
        return (tv, root.isFlipped ? actual.y : -actual.y)
    }

    func testMountedSettledPrefixAndLiveTailKeepTheFullDocumentsNotePitchAtTheirSeam() throws {
        try checkMountedNoteSeam(sourceCount: 10)
    }

    /// Orthogonal native phase control: a three-row prefix has a different fractional last-line phase
    /// from four rows. Both keep the same six actual tail notes and strict source-baseline assertions.
    func testMountedOddSettledPrefixAndLiveTailKeepTheFullDocumentsNotePitchAtTheirSeam() throws {
        try checkMountedNoteSeam(sourceCount: 9)
    }

    /// Paint coverage is independent of the source-baseline receiving checks:
    /// the text can align while its actual renderer bubble leaves the NSView.
    func testMountedTailCardPaintFitsItsNativeHostWithoutMovingSourceBaselines() throws {
        try checkMountedNoteSeam(sourceCount: 10, inspectPaint: true)
    }

    /// Exact receiving surface from the six note-spacing screenshot pairs:
    /// two compact statuses, one note and one handoff, compared with those SAME
    /// rows settled by the fixture's six companions. Keep the all-card healthy
    /// opposite separate: it did not deliver the screenshot defect (R46).
    func testExactMixedSnapshotTailCardPaintMatchesItsSettledCounterpart() throws {
        try checkExactMixedSnapshotTailCardPaint()
    }

    func testExactMixedSnapshotNativeBackgroundClipContainsTheCardTop() throws {
        try checkExactMixedSnapshotTailCardPaint(inspectNativeClip: true)
    }

    private func checkExactMixedSnapshotTailCardPaint(inspectNativeClip: Bool = false) throws {
        _ = NSApplication.shared
        let initiallyFrontmost = NSWorkspace.shared.frontmostApplication?.processIdentifier == getpid()
        let suite = "commandem.mixed-note-paint." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        let priorTail = HarnessLookSwitch.tailBodies, priorNotes = HarnessLookSwitch.expandAllNotes
        let priorRuns = HarnessLookSwitch.expandAllRuns
        TestPrefsOverride.active = defaults
        HarnessLookSwitch.tailBodies = .document
        HarnessLookSwitch.expandAllNotes = false; HarnessLookSwitch.expandAllRuns = false
        defer {
            TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite)
            HarnessLookSwitch.tailBodies = priorTail; HarnessLookSwitch.expandAllNotes = priorNotes
            HarnessLookSwitch.expandAllRuns = priorRuns
        }
        let pair = Snapshot.noteSpacingPairFixture()
        let markers = ["Build is green.", "Tests are green.", "The reader is merged and pages.", "The table fixes are yours."]
        XCTAssertEqual(pair.tail.count, 4)
        XCTAssertEqual(Array(pair.document.prefix(4)), pair.tail, "exact same source rows, not a rebuilt approximation")
        XCTAssertEqual(ChatTranscriptView.settledSplit(pair.tail), 0, "all four source notes are actual live-tail rows")
        XCTAssertEqual(ChatTranscriptView.settledSplit(pair.document), 4, "same four notes belong to the actual settled Doc")
        let actions = ChatRowActions(copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {}, toggleTool: { _ in }, openFile: { _ in })
        for (preset, colour) in [(ChatStylePreset.conversation, ChatColourLevel.vivid), (.console, .balanced), (.page, .balanced)] {
            for dark in [true, false] {
                preset.apply(to: defaults)
                let values = preset.values, look = Snapshot.chatLook(for: preset, colour: colour)
                let chats = [CommandemChat(), CommandemChat()]
                let navigations = [ChatHistoryNavigationGate(), ChatHistoryNavigationGate()]
                let rows = [pair.tail, pair.document]
                var hosts: [NSHostingView<AnyView>] = []
                for index in 0..<2 {
                    let project = "mixed-note-paint-" + UUID().uuidString
                    ChatLastRead.set(project, try XCTUnwrap(rows[index].last).timestamp)
                    chats[index].messages = rows[index]; chats[index].connected = true
                    hosts.append(NSHostingView(rootView: AnyView(
                        ChatTranscriptView(project: project, chat: chats[index], bubbleColorName: values.color,
                            fontDesignName: values.design, fontSizeName: values.size, showAllHistory: true,
                            expandedTools: [], findScrollTarget: nil, isResume: false, onShowAllHistory: {},
                            actions: actions, navigation: navigations[index])
                            .equatable()
                            .environment(\.transcriptLook, look)
                            .environment(\.transcriptPalette, TranscriptPalette.current(dark: dark))
                            .environment(\.chatAgentName, "Codex").defaultAppStorage(defaults)
                            .preferredColorScheme(dark ? .dark : .light))))
                }
                let container = NSView(frame: NSRect(x: 0, y: 0, width: 1800, height: 1200))
                for index in 0..<2 {
                    hosts[index].frame = NSRect(x: CGFloat(index * 900), y: 0, width: 900, height: 1200)
                    container.addSubview(hosts[index])
                }
                let window = SeamWindow(contentRect: NSRect(x: -16000, y: -16000, width: 1800, height: 1200),
                                        styleMask: [.borderless], backing: .buffered, defer: false)
                window.isReleasedWhenClosed = false
                window.contentView = container; window.initialFirstResponder = nil
                window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
                window.setIsVisible(true); window.makeFirstResponder(nil)
                defer {
                    navigations.forEach { $0.deactivate() }
                    hosts.forEach { $0.rootView = AnyView(EmptyView()) }
                    window.orderOut(nil); window.contentView = nil; window.close()
                }
                let deadline = Date().addingTimeInterval(3)
                var ys: [[CGFloat]] = [[], []], stable = 0
                repeat {
                    container.layoutSubtreeIfNeeded(); hosts.forEach { $0.layoutSubtreeIfNeeded() }
                    window.displayIfNeeded()
                    let current = hosts.map { host in markers.compactMap { seamBaseline($0, in: host)?.y } }
                    if current.allSatisfy({ $0.count == 4 }), current == ys { stable += 1 } else { stable = 0 }
                    ys = current
                    if stable >= 3 { break }
                    RunLoop.main.run(until: min(deadline, Date().addingTimeInterval(0.01)))
                } while Date() < deadline
                guard stable >= 3, ys.allSatisfy({ $0.count == 4 }) else {
                    throw NSError(domain: "MixedNotePaintInstrument", code: 1, userInfo: [NSLocalizedDescriptionKey:
                        "INSTRUMENT_INVALID: exact mixed fixture source baselines not delivered/stable"])
                }
                let tailStatus = try XCTUnwrap(seamBaseline(markers[0], in: hosts[0]))
                XCTAssertTrue(tailStatus.view === seamBaseline(markers[1], in: hosts[0])?.view,
                    "the exact two statuses use the actual grouped native host")
                let docFirst = try XCTUnwrap(seamBaseline(markers[0], in: hosts[1]))
                for index in 2..<4 {
                    let a = try XCTUnwrap(seamBaseline(markers[index], in: hosts[0]))
                    let r = try XCTUnwrap(seamBaseline(markers[index], in: hosts[1]))
                    XCTAssertTrue(a.view.delegate is TranscriptFragmentHost.Coordinator)
                    XCTAssertTrue(r.view.delegate is TranscriptDocView.Coordinator)
                    XCTAssertTrue(r.view === docFirst.view, "reference is the actual settled four-note Doc")
                    func paint(_ tv: NSTextView) throws -> (rect: NSRect, first: CGFloat, body: CGFloat) {
                        let storage = try XCTUnwrap(tv.textStorage)
                        let lm = try XCTUnwrap(tv.layoutManager as? BubbleLayoutManager)
                        let tc = try XCTUnwrap(tv.textContainer)
                        let at = (storage.string as NSString).range(of: markers[index]).location
                        guard at != NSNotFound else { throw NSError(domain: "MixedNotePaintInstrument", code: 2) }
                        let range = try XCTUnwrap(lm.bubbleRange(containing: at))
                        let path = try XCTUnwrap(lm.bubblePath(for: range, in: tc,
                            origin: tv.textContainerOrigin, dx: -9, dy: -lm.bubbleVerticalPad))
                        func baseline(_ character: Int) -> CGFloat {
                            let glyph = lm.glyphIndexForCharacter(at: character)
                            return lm.lineFragmentRect(forGlyphAt: glyph, effectiveRange: nil).minY
                                + lm.location(forGlyphAt: glyph).y + tv.textContainerOrigin.y
                        }
                        return (path.bounds, baseline(range.location), baseline(at))
                    }
                    let ap = try paint(a.view), rp = try paint(r.view)
                    #if DEBUG
                    if inspectNativeClip {
                        func nativeDraw(_ tv: NSTextView) throws -> BubbleLayoutManager.BackgroundPaintReceipt {
                            let lm = try XCTUnwrap(tv.layoutManager as? BubbleLayoutManager)
                            let at = (tv.string as NSString).range(of: markers[index]).location
                            guard at != NSNotFound else { throw NSError(domain: "MixedNoteClipInstrument", code: 1) }
                            var receipts: [BubbleLayoutManager.BackgroundPaintReceipt] = [], overflow = false
                            let previous = lm.backgroundPaintObserverForTesting
                            lm.backgroundPaintObserverForTesting = { receipt in
                                guard NSLocationInRange(at, receipt.characters) else { return }
                                if receipts.count < 32 { receipts.append(receipt) } else { overflow = true }
                            }
                            defer { lm.backgroundPaintObserverForTesting = previous }
                            // Real NSTextView drawing in its owned native window/context;
                            // never call the layout manager manually or change its clip.
                            tv.needsDisplay = true
                            tv.displayIfNeeded()
                            XCTAssertFalse(overflow, "INSTRUMENT_INVALID: native draw receipt overflow")
                            return try XCTUnwrap(receipts.first,
                                "INSTRUMENT_INVALID: real NSTextView background drawing was not delivered")
                        }
                        let actualDraw = try nativeDraw(a.view), referenceDraw = try nativeDraw(r.view)
                        print("EXACT_MIXED_NATIVE_CLIP look=\(preset) dark=\(dark) index=\(index) actualOrigin=\(NSStringFromPoint(actualDraw.origin)) actualBubble=\(NSStringFromRect(actualDraw.bubble)) actualClip=\(NSStringFromRect(actualDraw.clip)) actualCTM=\(actualDraw.transform) refOrigin=\(NSStringFromPoint(referenceDraw.origin)) refBubble=\(NSStringFromRect(referenceDraw.bubble)) refClip=\(NSStringFromRect(referenceDraw.clip)) refCTM=\(referenceDraw.transform)")
                        XCTAssertLessThanOrEqual(actualDraw.clip.minY, actualDraw.bubble.minY,
                            "native TextKit clip cuts off the tail card's authored upper paint")
                        XCTAssertLessThanOrEqual(referenceDraw.clip.minY, referenceDraw.bubble.minY,
                            "healthy settled card's upper paint fits the actual native drawing clip")
                    }
                    #endif
                    let visible = a.view.visibleRect.intersection(a.view.bounds)
                    var ancestors: [String] = [], ancestor = a.view.superview
                    while let view = ancestor, ancestors.count < 8 {
                        ancestors.append("\(String(reflecting: type(of: view))) frame=\(NSStringFromRect(view.frame)) bounds=\(NSStringFromRect(view.bounds)) masks=\(view.layer?.masksToBounds ?? false)")
                        if view === hosts[0] { break }; ancestor = view.superview
                    }
                    let grouped = ChatTranscriptView.tailGrouped(pair.tail, at: index, boundary: nil)
                    print("EXACT_MIXED_NOTE_PAINT look=\(preset) dark=\(dark) index=\(index) grouped=\(grouped) origin=\(NSStringFromPoint(a.view.textContainerOrigin)) bounds=\(NSStringFromRect(a.view.bounds)) visible=\(NSStringFromRect(visible)) frame=\(NSStringFromRect(a.view.frame)) path=\(NSStringFromRect(ap.rect)) first=\(ap.first) body=\(ap.body) refOrigin=\(NSStringFromPoint(r.view.textContainerOrigin)) refPath=\(NSStringFromRect(rp.rect)) refFirst=\(rp.first) refBody=\(rp.body) topDeficit=\(max(0, visible.minY-ap.rect.minY)) ancestors=\(ancestors.joined(separator: ";"))")
                    XCTAssertGreaterThanOrEqual(ap.rect.minY, visible.minY,
                        "exact screenshot card upper paint must fit actual visible native bounds")
                    XCTAssertLessThanOrEqual(ap.rect.maxY, visible.maxY,
                        "exact screenshot card lower paint fits actual visible native bounds")
                    XCTAssertEqual(ap.first-ap.rect.minY, rp.first-rp.rect.minY, accuracy: 0.01,
                        "independent first-glyph-to-path geometry matches settled card")
                    XCTAssertEqual(ap.body-max(ap.rect.minY,visible.minY), rp.body-rp.rect.minY, accuracy: 0.01,
                        "exact screenshot card visible upper paint room matches settled card")
                    XCTAssertEqual(a.y-ys[0][0], r.y-ys[1][0], accuracy: 0.01,
                        "independent source-body position agrees after aligning first status baselines")
                }
                XCTAssertFalse(window.isKeyWindow); XCTAssertFalse(window.isMainWindow)
                XCTAssertLessThan(window.frame.maxX, 0)
                if !initiallyFrontmost {
                    XCTAssertNotEqual(NSWorkspace.shared.frontmostApplication?.processIdentifier, getpid())
                }
            }
        }
    }

    private func checkMountedNoteSeam(sourceCount: Int, inspectPaint: Bool = false) throws {
        let prefixCount = sourceCount - 6
        _ = NSApplication.shared
        XCTAssertEqual(ChatTranscriptView.liveTailCount, 6, "INSTRUMENT: shipped split is required")
        let initiallyFrontmost = NSWorkspace.shared.frontmostApplication?.processIdentifier == getpid()
        let suite = "commandem.note-seam." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        let priorTail = HarnessLookSwitch.tailBodies, priorNotes = HarnessLookSwitch.expandAllNotes
        let priorRuns = HarnessLookSwitch.expandAllRuns
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite)
            HarnessLookSwitch.tailBodies = priorTail; HarnessLookSwitch.expandAllNotes = priorNotes
            HarnessLookSwitch.expandAllRuns = priorRuns
        }
        HarnessLookSwitch.tailBodies = .document
        HarnessLookSwitch.expandAllNotes = false; HarnessLookSwitch.expandAllRuns = false
        let actions = ChatRowActions(copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {}, toggleTool: { _ in }, openFile: { _ in })
        for cards in [false, true] {
            for preset in [ChatStylePreset.conversation, .console, .page] {
                preset.apply(to: defaults)
                let values = preset.values
                let look = Snapshot.chatLook(for: preset, colour: .vivid)
                let project = "note-seam-" + UUID().uuidString
                let rows = (0..<sourceCount).map { index in
                    note(cards ? "Checkpoint marker\(index) remains visible." : "Status: build marker\(index) is green.", at: Double(index * 30))
                }
                XCTAssertEqual(ChatTranscriptView.settledSplit(rows), cards ? prefixCount : sourceCount,
                               "cards retain exact prefix+six tail; a crossing status run stays in one document")
                ChatLastRead.set(project, try XCTUnwrap(rows.last).timestamp)
                let chat = CommandemChat(); chat.messages = rows; chat.connected = true
                let navigation = ChatHistoryNavigationGate()
                let mixed = NSHostingView(rootView: AnyView(
                    ChatTranscriptView(project: project, chat: chat, bubbleColorName: values.color,
                        fontDesignName: values.design, fontSizeName: values.size, showAllHistory: true,
                        expandedTools: [], findScrollTarget: nil, isResume: false, onShowAllHistory: {}, actions: actions, navigation: navigation)
                        .environment(\.transcriptLook, look)
                        .environment(\.transcriptPalette, TranscriptPalette.current(dark: true))
                        .environment(\.chatAgentName, "Codex").defaultAppStorage(defaults)
                        .preferredColorScheme(.dark)))
                let full = NSHostingView(rootView: AnyView(
                    TranscriptDocView(messages: rows, fontSizeName: values.size, fontDesignName: values.design,
                        newMarker: nil, bubbleColorName: values.color, expandedRuns: [], onToggleRun: nil,
                        historyLeadingInset: Space.md)
                        .environment(\.transcriptLook, look)
                        .environment(\.transcriptPalette, TranscriptPalette.current(dark: true))
                        .environment(\.chatAgentName, "Codex").defaultAppStorage(defaults)
                        .preferredColorScheme(.dark)))
                let container = NSView(frame: NSRect(x: 0, y: 0, width: 1800, height: 1800))
                mixed.frame = NSRect(x: 0, y: 0, width: 900, height: 1800)
                full.frame = NSRect(x: 900, y: 0, width: 900, height: 1800)
                container.addSubview(mixed); container.addSubview(full)
                let window = SeamWindow(contentRect: NSRect(x: -16000, y: -16000, width: 1800, height: 1800),
                                        styleMask: [.borderless], backing: .buffered, defer: false)
                // Swift owns this window. Match the established mounted-fixture lifetime contract.
                window.isReleasedWhenClosed = false
                window.contentView = container; window.initialFirstResponder = nil
                window.appearance = NSAppearance(named: .darkAqua)
                window.setIsVisible(true); window.makeFirstResponder(nil)
                defer {
                    navigation.deactivate() // retire every captured deferred-follow lease FIRST
                    mixed.rootView = AnyView(EmptyView()); full.rootView = AnyView(EmptyView())
                    window.orderOut(nil); window.contentView = nil; window.close()
                }
                let deadline = Date().addingTimeInterval(3)
                var mixedYs: [CGFloat] = [], fullYs: [CGFloat] = [], stable = 0
                repeat {
                    container.layoutSubtreeIfNeeded(); mixed.layoutSubtreeIfNeeded(); full.layoutSubtreeIfNeeded()
                    window.displayIfNeeded()
                    let ms = (0..<sourceCount).compactMap { seamBaseline("marker\($0)", in: mixed)?.y }
                    let fs = (0..<sourceCount).compactMap { seamBaseline("marker\($0)", in: full)?.y }
                    if ms.count == sourceCount, fs.count == sourceCount, ms == mixedYs, fs == fullYs { stable += 1 }
                    else { stable = 0 }
                    mixedYs = ms; fullYs = fs
                    if stable >= 3 { break }
                    RunLoop.main.run(until: min(deadline, Date().addingTimeInterval(0.01)))
                } while Date() < deadline
                guard stable >= 3, mixedYs.count == sourceCount, fullYs.count == sourceCount else {
                    throw NSError(domain: "NoteSeamInstrument", code: 1, userInfo: [NSLocalizedDescriptionKey:
                        "INSTRUMENT_INVALID: native source baselines not delivered/stable sourceCount=\(sourceCount) \(preset) cards=\(cards) mixed=\(mixedYs.count) full=\(fullYs.count)"])
                }
                let prefix = try XCTUnwrap(seamBaseline("marker\(prefixCount - 1)", in: mixed))
                let tail = try XCTUnwrap(seamBaseline("marker\(prefixCount)", in: mixed))
                XCTAssertTrue(prefix.view.window === window && tail.view.window === window)
                if cards {
                    XCTAssertFalse(prefix.view === tail.view, "the actual native document/card-tail seam was delivered")
                    XCTAssertTrue(prefix.view.string.contains("marker0") && !prefix.view.string.contains("marker\(prefixCount)"))
                    XCTAssertFalse(tail.view.string.contains("marker\(prefixCount - 1)"))
                } else {
                    XCTAssertTrue(prefix.view === tail.view,
                                  "the complete immutable status flow stays in the existing actual Doc")
                }
                let owners = seamTextViews(mixed).filter { $0.string.contains("marker") }
                XCTAssertEqual(owners.count, cards ? 7 : 1,
                               "one prefix+six card hosts, or one actual Doc containing every status source row")
                XCTAssertEqual(seamTextViews(full).filter { $0.string.contains("marker") }.count, 1)
                if cards && inspectPaint {
                    func paint(_ measurement: (view: NSTextView, y: CGFloat), marker: String)
                        throws -> (rect: NSRect, firstBaseline: CGFloat) {
                        let tv = measurement.view
                        let storage = try XCTUnwrap(tv.textStorage)
                        let lm = try XCTUnwrap(tv.layoutManager as? BubbleLayoutManager)
                        let tc = try XCTUnwrap(tv.textContainer)
                        let at = (storage.string as NSString).range(of: marker)
                        guard at.location != NSNotFound else {
                            throw NSError(domain: "NotePaintInstrument", code: 1, userInfo: [NSLocalizedDescriptionKey:
                                "INSTRUMENT_INVALID: known source marker absent from actual storage"])
                        }
                        let bubble = try XCTUnwrap(lm.bubbleRange(containing: at.location),
                            "INSTRUMENT_INVALID: actual card must own a renderer bubble")
                        // Exact path method, outsets and native origin used by drawBackground.
                        let path = try XCTUnwrap(lm.bubblePath(for: bubble, in: tc,
                            origin: tv.textContainerOrigin, dx: -9, dy: -lm.bubbleVerticalPad))
                        let glyph = lm.glyphIndexForCharacter(at: bubble.location)
                        let first = lm.lineFragmentRect(forGlyphAt: glyph, effectiveRange: nil).minY
                            + lm.location(forGlyphAt: glyph).y + tv.textContainerOrigin.y
                        return (path.bounds, first)
                    }
                    for index in prefixCount..<sourceCount {
                        let marker = "marker\(index)"
                        let actual = try XCTUnwrap(seamBaseline(marker, in: mixed))
                        let reference = try XCTUnwrap(seamBaseline(marker, in: full))
                        let a = try paint(actual, marker: marker), r = try paint(reference, marker: marker)
                        let visibleTop = max(a.rect.minY, actual.view.bounds.minY)
                        print("MOUNTED_NOTE_PAINT look=\(preset) index=\(index) hostBounds=\(NSStringFromRect(actual.view.bounds)) path=\(NSStringFromRect(a.rect)) nativeOrigin=\(NSStringFromPoint(actual.view.textContainerOrigin)) firstBaseline=\(a.firstBaseline) docPath=\(NSStringFromRect(r.rect)) docFirstBaseline=\(r.firstBaseline) topDeficit=\(max(0, actual.view.bounds.minY - a.rect.minY))")
                        XCTAssertGreaterThanOrEqual(a.rect.minY, actual.view.bounds.minY,
                            "\(preset) card\(index): native bubble top is clipped by its actual host")
                        XCTAssertLessThanOrEqual(a.rect.maxY, actual.view.bounds.maxY,
                            "\(preset) card\(index): native bubble bottom fits the host")
                        XCTAssertEqual(a.firstBaseline - a.rect.minY, r.firstBaseline - r.rect.minY, accuracy: 0.01,
                            "independent control: authored first glyph and bubble geometry match fullDoc")
                        XCTAssertEqual(a.firstBaseline - visibleTop, r.firstBaseline - r.rect.minY, accuracy: 0.01,
                            "\(preset) card\(index): visible top paint room equals fullDoc without moving text")
                    }
                }
                for index in (prefixCount - 1)..<sourceCount {
                    guard let measurement = seamBaseline("marker\(index)", in: mixed),
                          let lm = measurement.view.layoutManager, let tc = measurement.view.textContainer else { continue }
                    let tv = measurement.view
                    let last = lm.lineFragmentRect(forGlyphAt: lm.numberOfGlyphs - 1, effectiveRange: nil)
                    let assigned = tv.convert(tv.bounds, to: mixed)
                    let gap = index + 1 < sourceCount ? mixedYs[index + 1] - mixedYs[index] : 0
                    print("MOUNTED_NOTE_GEOMETRY sourceCount=\(sourceCount) look=\(preset) cards=\(cards) index=\(index) backingScale=\(window.backingScaleFactor) hostFlipped=\(mixed.isFlipped) tvFlipped=\(tv.isFlipped) frame=\(NSStringFromRect(tv.frame)) bounds=\(NSStringFromRect(tv.bounds)) assignedInHost=\(NSStringFromRect(assigned)) containerInset=\(NSStringFromSize(tv.textContainerInset)) nativeOrigin=\(NSStringFromPoint(tv.textContainerOrigin)) usedRect=\(NSStringFromRect(lm.usedRect(for: tc))) lastRealLine=\(NSStringFromRect(last)) emptyExtraLine=\(NSStringFromRect(lm.extraLineFragmentRect)) baseline=\(measurement.y) nextNativePitch=\(gap)")
                }
                for index in [prefixCount - 2, prefixCount - 1, prefixCount] {
                    let actual = mixedYs[index + 1] - mixedYs[index]
                    let expected = fullYs[index + 1] - fullYs[index]
                    print("MOUNTED_NOTE_SEAM sourceCount=\(sourceCount) look=\(preset) cards=\(cards) from=\(index) nativePitch=\(actual) fullDocumentPitch=\(expected) owners=\(owners.count)")
                    XCTAssertEqual(actual, expected, accuracy: 0.01,
                        "\(preset) cards=\(cards) \(index)→\(index + 1): native mixed-region pitch differs")
                }
                XCTAssertFalse(window.isKeyWindow); XCTAssertFalse(window.isMainWindow)
                XCTAssertLessThan(window.frame.maxX, 0)
                if !initiallyFrontmost {
                    XCTAssertNotEqual(NSWorkspace.shared.frontmostApplication?.processIdentifier, getpid(),
                                      "the owned fixture must not activate its process; ambient changes are irrelevant")
                }
            }
        }
    }


    func testAdjacentClosedTailStatusesShareNativeParagraphFlow() {
        let a = note("Status: build is green.", at: 0), b = note("Status: tests are green.", at: 30)
        XCTAssertEqual(ChatTranscriptView.tailStatus([a, b], at: 0, split: 0, boundary: nil), .head([a, b]))
        XCTAssertEqual(ChatTranscriptView.tailStatus([a, b], at: 1, split: 0, boundary: nil), .member)
    }

    func testTailStatusFlowKeepsCardOrdinaryOpenAndNewBoundariesSeparate() {
        let a = note("Status: build is green.", at: 0), b = note("Status: tests are green.", at: 30)
        for middle in [note("The reader is merged.", at: 10), msg("assistant", "An ordinary reply.", at: 10)] {
            let rows = [a, middle, b]
            for index in rows.indices {
                XCTAssertEqual(ChatTranscriptView.tailStatus(rows, at: index, split: 0, boundary: nil), .none)
            }
        }
        XCTAssertEqual(ChatTranscriptView.tailStatus([a, b], at: 0, split: 0, boundary: 1), .none)
        XCTAssertEqual(ChatTranscriptView.tailStatus([a, b], at: 1, split: 0, boundary: 1), .none)
        XCTAssertEqual(ChatTranscriptView.tailStatus([a, b], at: 1, split: 1, boundary: nil), .none,
                       "a group must not reach backwards into the settled prefix")
        XCTAssertEqual(ChatTranscriptView.tailStatus([a, b], at: 0, split: 0, boundary: nil, expanded: [b.id]), .none)
        var queued = b; queued.queued = true
        XCTAssertEqual(ChatTranscriptView.tailStatus([a, queued], at: 0, split: 0, boundary: nil), .none)
    }


    func testAClosedStatusRunCrossingTheSettledCutStaysInOneDocument() {
        XCTAssertEqual(ChatTranscriptView.liveTailCount, 6)
        for count in [9, 10] {
            let rows = (0..<count).map { note("Status: build marker\($0) is green.", at: Double($0 * 30)) }
            XCTAssertEqual(ChatTranscriptView.settledSplit(rows), count,
                           "a closed immutable status flow must not acquire a fractional cross-view seam")
        }
    }

    func testSettledStatusCutHonorsNewCardOrdinaryOpenQueuedAndLegacyBoundaries() {
        let rows = (0..<10).map { note("Status: build marker\($0) is green.", at: Double($0 * 30)) }
        XCTAssertEqual(ChatTranscriptView.settledSplit(rows, boundary: 4), 4, "New at cut remains a real boundary")
        XCTAssertEqual(ChatTranscriptView.settledSplit(rows, boundary: 6), 6, "advance only as far as the next New boundary")
        for middle in [note("The reader is merged.", at: 120), msg("assistant", "An ordinary reply.", at: 120)] {
            var stopped = rows; stopped[4] = middle
            XCTAssertEqual(ChatTranscriptView.settledSplit(stopped), 4)
        }
        XCTAssertEqual(ChatTranscriptView.settledSplit(rows, expanded: [rows[3].id]), 4)
        XCTAssertEqual(ChatTranscriptView.settledSplit(rows, expanded: [rows[4].id]), 4)
        var queued = rows; queued[4].queued = true
        XCTAssertEqual(ChatTranscriptView.settledSplit(queued), 4)
        let prior = HarnessLookSwitch.note
        HarnessLookSwitch.note = .today; defer { HarnessLookSwitch.note = prior }
        XCTAssertEqual(ChatTranscriptView.settledSplit(rows), 4, "legacy renderer retains its original cut")
    }

}
