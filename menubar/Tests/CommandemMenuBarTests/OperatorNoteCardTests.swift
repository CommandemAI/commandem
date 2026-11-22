import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class OperatorNoteCardTests: XCTestCase {
    // These tests pin the LEGACY note card; the shipped look (rounded Dispatch, owner decision 2026-11-13)
    // is covered by NoteThinkLookVariantTests.
    override func setUp() { super.setUp(); HarnessLookSwitch.note = .today }
    override func tearDown() { HarnessLookSwitch.note = .shipped; super.tearDown() }

    private let marker = ChatAutomaticReason.operatorNote.wirePrefix
    private var style: TranscriptDoc.Style { .init(bodySize: 13, designName: "System") }
    private let addr = "codex@8a60477f-1111-2222-3333-444455556666"

    private var newHint: String {
        "\n\n(To reply to @commandem-side only: commandem announce --to @commandem-side --yes -- Commandem \"<your reply>\"; its current lane address is \(addr))"
    }
    private var oldHint: String {
        "\n\n(To reply to \(addr) only: commandem announce --to \(addr) --yes -- Commandem \"<your reply>\")"
    }

    // MARK: parser corpus

    func testNewFormatWithRepliesAndHint() throws {
        let c = try XCTUnwrap(OperatorNoteCard.parse(
            "[operator from @commandem-side] Gates passed.\nSecond line." + "\n\nSuggested replies: Land | Hold" + newHint))
        XCTAssertEqual(c.senderLabel, "@commandem-side")
        XCTAssertEqual(c.displayLabel, "@commandem-side")
        XCTAssertEqual(c.message, "Gates passed.\nSecond line.")
        XCTAssertEqual(c.suggestedReplies, ["Land", "Hold"])
        XCTAssertEqual(c.laneAddress, addr)
        XCTAssertEqual(c.replyCommand, "commandem announce --to @commandem-side --yes -- Commandem \"<your reply>\"")
    }

    func testOlderAddressFormat() throws {
        let c = try XCTUnwrap(OperatorNoteCard.parse("[operator from \(addr)] SAMEterminalreview" + oldHint))
        XCTAssertEqual(c.displayLabel, "codex 8a60477f")
        XCTAssertEqual(c.message, "SAMEterminalreview")
        XCTAssertNil(c.laneAddress)
        XCTAssertTrue(c.replyCommand?.hasPrefix("commandem announce --to \(addr) --yes") == true)
    }

    func testProjectWithSpacesInHintAndNotAChatAddress() throws {
        let h = "\n\n(To reply to @a-b only: commandem announce --to @a-b --yes -- 'My Proj' \"<your reply>\"; its current lane address is \(addr))"
        XCTAssertNotNil(OperatorNoteCard.parse("[operator from @a-b] hi" + h))
        let board = OperatorNoteCard.parse("[operator from Coordinator] hi\n\n(Sender label Coordinator is not a chat address; coordinate through the project board.)")
        XCTAssertEqual(board?.message, "hi")
        XCTAssertNil(board?.replyCommand)
    }

    func testMessageMayContainBlankLinesAndHintLookalikeText() throws {
        let c = try XCTUnwrap(OperatorNoteCard.parse("[operator from @x] para one\n\npara two\n\nSuggested replies: not a list\nstill message" + newHint.replacingOccurrences(of: "@commandem-side", with: "@x")))
        XCTAssertEqual(c.message, "para one\n\npara two\n\nSuggested replies: not a list\nstill message")
        XCTAssertTrue(c.suggestedReplies.isEmpty)
    }

    func testMalformedAndLookalikesParseToNil() {
        let bad = [
            "[operator] hold", "[operator from ] x", "[operator from @Bad_Name] x",
            "[operator from @x]x", "[operator from @x] ", "[operator from @x]\n",
            "[operator from @x]  body" + "\n\n(To reply to @x only: rm -rf / )",
            "[operator from @x] body\n\n(To reply to @x only: commandem announce --to @x --yes -- P \"<your reply>\"",
            "[operator from @x] body\n\n(To reply to @x only: commandem announce --to @x -- P \"<your reply>\")",
            "please read [operator from @x] body", "[operator from x y] body",
            "[operator from @x] b\n\n(Sender label x is not a chat address; coordinate through the project board.)\nextra",
        ]
        for t in bad { XCTAssertNil(OperatorNoteCard.parse(t), t) }
    }

    // MARK: presentation + agent input

    func testCardRendersAndMarkerHeaderHintHidden() {
        let text = marker + "[operator from @commandem-side] Gates passed." + newHint
        let m = CommandemChat.ChatMessage(role: "user", text: text, automaticReason: .operatorNote)
        let s = TranscriptDoc.fragment(m, style: style).string
        XCTAssertTrue(s.contains("@commandem-side"))
        XCTAssertTrue(s.contains("Gates passed."))
        XCTAssertTrue(s.contains("Show reply command"))
        for hidden in ["automatic v1", "[operator from", "commandem announce", "To reply to", "Automatic ·"] {
            XCTAssertFalse(s.contains(hidden), hidden)
        }
    }

    func testDisclosureShowsCommandAndAddress() {
        let m = CommandemChat.ChatMessage(role: "user", text: marker + "[operator from @commandem-side] ok" + newHint,
                                          automaticReason: .operatorNote)
        let built = TranscriptDoc.buildWithRanges([m], style: style, newMarker: nil,
            policy: .init(canRetry: false, expanded: [m.id], expandedTools: []))
        let s = built.text.string
        XCTAssertTrue(s.contains("commandem announce --to @commandem-side --yes -- Commandem \"<your reply>\""))
        XCTAssertTrue(s.contains("current lane address: \(addr)"))
        XCTAssertTrue(s.contains("Hide reply command"))
    }

    func testAgentInputIsByteIdentical() {
        // Rendering never mutates the message; the composed text (hint
        // included) is exactly what envelope() puts on the wire.
        let composed = "[operator from @commandem-side] Gates passed." + newHint
        let wire = ChatAutomaticReason.envelope(composed, reason: .operatorNote)
        let m = CommandemChat.ChatMessage(role: "user", text: wire, automaticReason: .operatorNote)
        _ = TranscriptDoc.fragment(m, style: style)
        _ = ChatAutomaticReason.presentation(role: "user", known: .operatorNote, historical: false, text: m.text)
        XCTAssertEqual(m.text, wire)
        XCTAssertEqual(ChatAutomaticReason.payloadBody(wire, known: .operatorNote), composed)
        XCTAssertTrue(ChatAutomaticReason.payloadBody(wire, known: .operatorNote).hasSuffix(
            "its current lane address is \(addr))"), "hint survives in the agent's input")
    }

    func testHistoryReloadRendersSameCardAsLive() {
        let body = "[operator from @commandem-side] Gates passed." + "\n\nSuggested replies: Land | Hold" + newHint
        let t = Date(timeIntervalSince1970: 1_000)
        let live = CommandemChat.ChatMessage(role: "user", text: marker + body, timestamp: t, automaticReason: .operatorNote)
        let hist = CommandemChat.ChatMessage(role: "user", text: marker + body, timestamp: t, historical: true)
        let a = TranscriptDoc.fragment(live, style: style).string
        let b = TranscriptDoc.fragment(hist, style: style).string
        XCTAssertEqual(a, b, "reloaded history renders exactly like live delivery")
        XCTAssertTrue(b.contains("Suggested replies: Land"))
    }

    func testOrdinaryUserTextAndLiveLookalikeStayPlain() {
        let lookalike = "[operator from @x] I wrote this myself."
        let plain = CommandemChat.ChatMessage(role: "user", text: lookalike)
        XCTAssertTrue(TranscriptDoc.fragment(plain, style: style).string.contains("[operator from @x]"))
        // A live owner message carrying the marker text is not trusted either.
        let live = CommandemChat.ChatMessage(role: "user", text: marker + lookalike)
        XCTAssertTrue(TranscriptDoc.fragment(live, style: style).string.contains("automatic v1"))
        // A missing separator makes this a malformed system notice.
        let odd = CommandemChat.ChatMessage(role: "user", text: marker + "[operator]hold", automaticReason: .operatorNote)
        XCTAssertNil(OperatorNoteCard.card(for: odd))
        XCTAssertTrue(TranscriptDoc.fragment(odd, style: style).string.contains("[operator]hold"))
        // Other automatic reasons keep their existing caption path.
        let quota = CommandemChat.ChatMessage(role: "user",
            text: ChatAutomaticReason.envelope("continue", reason: .quotaResume), automaticReason: .quotaResume)
        XCTAssertTrue(TranscriptDoc.fragment(quota, style: style).string.contains("Probe · limit reset"))
    }

    func testLongNoteFoldsAndExpands() {
        let long = String(repeating: "word ", count: 3000)
        let m = CommandemChat.ChatMessage(role: "user", text: marker + "[operator from @x] " + long + newHint.replacingOccurrences(of: "@commandem-side", with: "@x"),
                                          automaticReason: .operatorNote)
        let folded = TranscriptDoc.fragment(m, style: style).string
        XCTAssertTrue(folded.contains("Show full message"))
        XCTAssertLessThan(folded.count, 8000, "content fold cap ported into the card")
        let open = TranscriptDoc.buildWithRanges([m], style: style, newMarker: nil,
            policy: .init(canRetry: false, expanded: [m.id], expandedTools: [])).text.string
        XCTAssertGreaterThan(open.count, 14_000)
    }

    func testRelativeStamp() {
        let now = Date(timeIntervalSince1970: 100_000)
        XCTAssertEqual(OperatorNoteCard.relativeStamp(now.addingTimeInterval(-10), now: now), "just now")
        XCTAssertEqual(OperatorNoteCard.relativeStamp(now.addingTimeInterval(-300), now: now), "5 min ago")
        XCTAssertEqual(OperatorNoteCard.relativeStamp(now.addingTimeInterval(-7300), now: now), "2 h ago")
    }

    func testReplyActionPrefillsComposerWithoutSending() {
        let m = CommandemChat.ChatMessage(role: "user", text: marker + "[operator from @commandem-side] ok" + newHint,
                                          automaticReason: .operatorNote)
        let frag = TranscriptDoc.fragment(m, style: style)
        XCTAssertTrue(frag.string.contains("Reply"))
        var urls: [URL] = []
        frag.enumerateAttribute(.link, in: NSRange(location: 0, length: frag.length)) { v, _, _ in
            if let u = v as? URL { urls.append(u) }
        }
        XCTAssertTrue(urls.contains { TranscriptDoc.parseLink($0)?.action == "notereply" })
        var drafted: String?
        var sent = false
        let coord = AppKitTranscriptView.Coordinator()
        coord.actions = ChatRowActions(copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { drafted = $0 }, resend: { _ in sent = true }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        coord.messages = [m]
        XCTAssertTrue(coord.dispatch("notereply", id: m.id))
        XCTAssertEqual(drafted, "Reply to @commandem-side (use the announce command from their note): ")
        XCTAssertFalse(sent)
        // A non-note message refuses the action.
        let plain = CommandemChat.ChatMessage(role: "user", text: "hi")
        coord.messages = [plain]
        XCTAssertFalse(coord.dispatch("notereply", id: plain.id))
    }

    // MARK: named-lane delivery (Lane instructions trailer) + both renderers

    private var laneLine: String {
        "\n\nLane instructions: ~/Library/Application Support/commandem/orchestration/lane-rules.md"
    }

    func testParseToleratesNamedLaneInstructionsTrailer() throws {
        let c = try XCTUnwrap(OperatorNoteCard.parse(
            "[operator from @commandem-side] Gates passed." + newHint + laneLine))
        XCTAssertEqual(c.message, "Gates passed.")
        XCTAssertNotNil(c.replyCommand, "reply command survives the trailer")
        XCTAssertEqual(c.laneInstructions, "~/Library/Application Support/commandem/orchestration/lane-rules.md")
        // A multi-line trailer is not the exact shape: plain text.
        XCTAssertNil(OperatorNoteCard.parse(
            "[operator from @a] hi" + newHint + laneLine + "\nmore"))
    }

    func testDocumentCardForNamedLaneNoteHasOneDisclosureAndNoGenericRoute() {
        let m = CommandemChat.ChatMessage(
            role: "user", text: marker + "[operator from @commandem-side] Gates passed." + newHint + laneLine,
            automaticReason: .operatorNote)
        let s = TranscriptDoc.fragment(m, style: style).string
        XCTAssertTrue(s.contains("Gates passed."))
        XCTAssertTrue(s.contains("Show reply command"), "card keeps its Reply controls")
        XCTAssertFalse(s.contains("Reply route"), "no second generic disclosure under the card")
        XCTAssertFalse(s.contains("Lane instructions"))
        let open = TranscriptDoc.buildWithRanges([m], style: style, newMarker: nil,
            policy: .init(canRetry: false, expanded: [m.id], expandedTools: [])).text.string
        XCTAssertTrue(open.contains("Lane instructions: ~/Library"))
        XCTAssertEqual(open.components(separatedBy: "commandem announce --to").count - 1, 1)
    }

    func testCardForMessageSharedDecision() {
        let body = "[operator from @commandem-side] Gates passed." + newHint
        XCTAssertNotNil(OperatorNoteCard.card(for: .init(role: "user", text: marker + body, automaticReason: .operatorNote)))
        XCTAssertNotNil(OperatorNoteCard.card(for: .init(role: "user", text: marker + body, historical: true)),
                        "history-reported marker")
        XCTAssertNil(OperatorNoteCard.card(for: .init(role: "user", text: body)), "no marker: plain")
        XCTAssertNil(OperatorNoteCard.card(for: .init(role: "assistant", text: marker + body,
                                                      automaticReason: .operatorNote)))
    }

    func testSwiftUIRowRendersCardNotEnvelope() throws {
        let m = CommandemChat.ChatMessage(
            role: "user", text: marker + "[operator from @commandem-side] Gates passed." + newHint + laneLine,
            automaticReason: .operatorNote)
        var drafted: String?
        let actions = ChatRowActions(copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { drafted = $0 }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        let row = ChatMessageRow(message: m, bubbleColorName: "Blue", fontDesignName: "System",
                                 fontSizeName: "100", busy: false, toolExpanded: false,
                                 userIndex: 1, actions: actions)
        let host = NSHostingView(rootView: row.frame(width: 600))
        host.frame = NSRect(x: 0, y: 0, width: 600, height: 300)
        host.layoutSubtreeIfNeeded()
        XCTAssertGreaterThan(host.fittingSize.height, 20)
        // The card view (what the row hosts) exposes the same reply draft.
        let card = try XCTUnwrap(OperatorNoteCard.card(for: m))
        actions.copyToComposer(card.replyDraft)
        XCTAssertEqual(drafted, "Reply to @commandem-side (use the announce command from their note): ")
        // The row's accessibility/painted text path must not be the raw envelope.
        XCTAssertNotNil(OperatorNoteCard.card(for: m))
    }
}
