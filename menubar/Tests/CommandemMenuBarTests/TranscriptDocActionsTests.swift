import AppKit
import XCTest
@testable import CommandemMenuBar

/// Contracts for STAGE 2 of the document transcript: per-message actions as
/// LINK RUNS.
///
/// WHY THIS SHAPE. The campaign's one measured escape from the freeze class is
/// removing SwiftUI layout from the scrolled region (229x, AppKitTranscript
/// ProbeTests), and the objection to shipping it was always the same and always
/// correct: a document cannot hold an action bar. It can -- `DiffDoc` already
/// keeps per-hunk Stage/Discard this way. A link run is an ATTRIBUTE on a range
/// of text, so per-message targeting costs no layout at all, and NSTextView
/// hands back the click with its character index.
///
/// These pin the two halves that could silently rot: the URL contract (a typo
/// leaves a dead control that still LOOKS like a control) and the policy that
/// decides which actions a message offers.
final class TranscriptDocActionsTests: XCTestCase {

    private let style = TranscriptDoc.Style(bodySize: 13, designName: "System")

    private func msg(_ role: String, _ text: String) -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: role, text: text)
    }
    private func policy(expanded: Set<UUID> = [], tools: Set<UUID> = [],
                        retry: Bool = true, rewind: Bool = true) -> TranscriptDoc.ActionPolicy {
        .init(canRetry: retry, canRewind: rewind, expanded: expanded, expandedTools: tools)
    }
    private func links(_ s: NSAttributedString) -> [(String, UUID)] {
        var out: [(String, UUID)] = []
        s.enumerateAttribute(.link, in: NSRange(location: 0, length: s.length)) { v, _, _ in
            if let u = v as? URL, let hit = TranscriptDoc.parseLink(u) { out.append((hit.action, hit.id)) }
        }
        return out
    }

    func testLinkURLRoundTrips() {
        let id = UUID()
        let url = TranscriptDoc.linkURL(action: "copy", message: id)
        let back = TranscriptDoc.parseLink(url)
        XCTAssertEqual(back?.action, "copy")
        XCTAssertEqual(back?.id, id, "a typo here is a control that looks live and does nothing")
    }

    func testInfoDotsCarryDifferentMessageIDsEvenForIdenticalReplies() throws {
        var first = msg("assistant", "Same reply")
        var second = msg("assistant", "Same reply")
        first.timestamp = Date(timeIntervalSince1970: 1_700_000_000)
        second.timestamp = first.timestamp.addingTimeInterval(3600)
        var shown = style
        shown.showInfoDot = true
        let doc = TranscriptDoc.build([first, second], style: shown, newMarker: nil)
        XCTAssertEqual(links(doc).filter { $0.0 == "info" }.map { $0.1 }, [first.id, second.id],
                       "MESSAGE_INFO_LINK_TARGETS")
    }

    func testInfoDotPreferenceInvalidatesTheFragmentAndGroupedMessagesStayGrouped() {
        let m = msg("assistant", "Same reply")
        var shown = style
        shown.showInfoDot = true
        let plain = TranscriptDoc.fragmentKey(m, style: shown)
        var without = shown
        without.showInfoDot = false
        XCTAssertNotEqual(plain, TranscriptDoc.fragmentKey(m, style: without), "MESSAGE_INFO_FRAGMENT_PREF")
        let document = TranscriptDoc.build([m, msg("assistant", "Second reply")], style: shown, newMarker: nil)
        XCTAssertEqual(links(document).filter { $0.0 == "info" }.map { $0.1 }, [m.id],
                       "The second, grouped message keeps its existing header-free layout")
    }

    func testForeignURLsAreRejectedNotMisread() {
        XCTAssertNil(TranscriptDoc.parseLink(URL(string: "https://example.com")!))
        XCTAssertNil(TranscriptDoc.parseLink(URL(string: "commandem-msg://copy/not-a-uuid")!))
    }

    func testUserMessageOffersEditAndResendAssistantOffersRetry() {
        let u = msg("user", "do the thing")
        let a = msg("assistant", "did the thing")
        let ua = links(TranscriptDoc.actionLine(u, style: style, policy: policy())).map(\.0)
        let aa = links(TranscriptDoc.actionLine(a, style: style, policy: policy())).map(\.0)
        XCTAssertEqual(ua, ["copy", "reply", "edit", "resend"])
        // Regenerate REMOVED 2026-09-06 (owner: never used it, and a mis-click
        // beside Copy forked a 28k-line session into a blank-rendering branch
        // that read as data loss). Asserted as ABSENT so it cannot creep back:
        // the rewind engine it called is still live behind Edit, which is the
        // deliberate, chosen path.
        XCTAssertEqual(aa, ["copy", "reply", "retry"])
        XCTAssertFalse(aa.contains("regenerate"),
                       "Regenerate was removed on purpose -- do not re-add it to the action line")
    }

    /// 607.6: editAndRewind (ChatActions.swift) already degrades to a plain
    /// resend for an agent without "fork" or an ephemeral privacy mode, but
    /// the link used to say "Edit" regardless -- so the presentation implied
    /// a session-branching rewind that silently never happened. The label
    /// must disclose the degradation before the click, the same way Fork's
    /// composer menu item already says "Fork unavailable for this agent".
    func testEditLabelDisclosesWhenRewindWillDegradeToAResend() {
        let u = msg("user", "do the thing")
        let canRewindDoc = TranscriptDoc.actionLine(u, style: style, policy: policy(rewind: true))
        let cannotRewindDoc = TranscriptDoc.actionLine(u, style: style, policy: policy(rewind: false))
        XCTAssertTrue(canRewindDoc.string.contains("Edit"))
        XCTAssertFalse(canRewindDoc.string.contains("Edit (resend)"))
        XCTAssertTrue(cannotRewindDoc.string.contains("Edit (resend)"),
                      "an agent without the fork capability must say up front that editing resends, not rewinds")
        // The underlying action code never changes -- editAndRewind's own
        // degrade-to-resend logic is the mechanism; only the label disclosing
        // it up front is new. A dispatch-vocabulary rename must still catch
        // this link the same as the "Edit" one.
        XCTAssertEqual(links(cannotRewindDoc).map(\.0), ["copy", "reply", "edit", "resend"])
    }

    func testRetryFollowsThePolicyNotTheRole() {
        let a = msg("assistant", "answer")
        let none = links(TranscriptDoc.actionLine(a, style: style,
                                                  policy: policy(retry: false))).map(\.0)
        XCTAssertEqual(none, ["copy", "reply"], "a busy turn must not offer a retry it cannot honour")
    }

    func testAFoldedMessageOffersTheExpandAffordanceTheDocumentUsedToDrop() {
        let fat = msg("assistant", String(repeating: "x", count: 40_000))
        XCTAssertTrue(ChatMessageRow.shouldFold(fat.text))
        let collapsed = links(TranscriptDoc.actionLine(fat, style: style, policy: policy())).map(\.0)
        XCTAssertTrue(collapsed.contains("fold"))
        // And the label flips, so the control says what it will do.
        let openText = TranscriptDoc.actionLine(fat, style: style, policy: policy()).string
        let shutText = TranscriptDoc.actionLine(fat, style: style,
                                                policy: policy(expanded: [fat.id])).string
        XCTAssertTrue(openText.contains("Show full message"))
        XCTAssertTrue(shutText.contains("Fold"))
    }

    func testExpandingAFoldedMessageActuallyRendersTheRest() {
        let fat = msg("assistant", String(repeating: "y", count: 40_000))
        let folded = TranscriptDoc.build([fat], style: style, newMarker: nil, policy: policy())
        let open = TranscriptDoc.build([fat], style: style, newMarker: nil,
                                       policy: policy(expanded: [fat.id]))
        XCTAssertGreaterThan(open.length, folded.length * 2,
                             "expansion is real content, not just a relabelled link")
        XCTAssertTrue(folded.string.contains("folded"))
    }

    func testToolRowsGetInlineOpenAndExpandOnlyWhenThereIsSomethingToShow() {
        var bare = msg("tool", "")
        bare.toolName = "Bash"
        let bareDoc = TranscriptDoc.build([bare], style: style, newMarker: nil, policy: policy())
        XCTAssertTrue(links(bareDoc).isEmpty,
                      "no result and no path = no controls, rather than dead ones")

        var rich = msg("tool", "")
        rich.toolName = "Read"
        rich.toolResult = "file contents"
        rich.filePath = "/tmp/x.swift"
        // The filename itself is the OPEN link; the ▾ arrowhead is the expand
        // toggle -- both INLINE on the tool row (owner: "filenames underlined
        // instead of an open-file link ... expand as a down arrow").
        let acts = Set(links(TranscriptDoc.build([rich], style: style, newMarker: nil,
                                                 policy: policy())).map(\.0))
        XCTAssertEqual(acts, ["open", "tool"])
    }

    func testExpandedToolResultIsRenderedAndCapped() {
        var t = msg("tool", "")
        t.toolName = "Bash"
        t.toolResult = String(repeating: "z", count: 200_000)
        let open = TranscriptDoc.build([t], style: style, newMarker: nil,
                                       policy: policy(tools: [t.id]))
        XCTAssertTrue(open.string.contains("zzz"), "expansion shows the result")
        XCTAssertLessThan(open.length, DisplaySlice.rowCap + 500,
                          "a 200KB tool dump is capped -- a read cap is not a render cap")
        XCTAssertTrue(open.string.contains("more chars"), "and the elision is named")
    }

    func testNoPolicyMeansNoActionRunsAtAll() {
        // The settled-region contract: those messages have live SwiftUI rows
        // elsewhere, and two action bars for one message is worse than none.
        let doc = TranscriptDoc.build([msg("user", "hi"), msg("assistant", "yo")],
                                      style: style, newMarker: nil, policy: nil)
        XCTAssertTrue(links(doc).isEmpty)
    }

    func testEveryActionInTheLineIsHandledByTheCoordinatorVocabulary() {
        // Guards the seam that a rename would silently break: a link the
        // coordinator does not switch on renders as a control and does nothing.
        // "regenerate" is deliberately ABSENT: the coordinator no longer
        // switches on it, so listing it here would let a re-added control look
        // handled when it is not.
        let handled: Set<String> = ["copy", "reply", "edit", "resend", "retry",
                                    "open", "fold", "tool"]
        let u = msg("user", "u"), a = msg("assistant", "a")
        var t = msg("tool", ""); t.toolName = "Read"; t.toolResult = "r"; t.filePath = "/tmp/f"
        var emitted = Set<String>()
        emitted.formUnion(links(TranscriptDoc.actionLine(u, style: style, policy: policy())).map(\.0))
        emitted.formUnion(links(TranscriptDoc.actionLine(a, style: style, policy: policy())).map(\.0))
        emitted.formUnion(links(TranscriptDoc.build([t], style: style, newMarker: nil, policy: policy())).map(\.0))
        let fat = msg("assistant", String(repeating: "x", count: 40_000))
        emitted.formUnion(links(TranscriptDoc.actionLine(fat, style: style, policy: policy())).map(\.0))
        XCTAssertTrue(emitted.isSubset(of: handled),
                      "unhandled action(s): \(emitted.subtracting(handled).sorted())")
    }
}

/// Contracts for the chat header: grouping, the two independent prefs, and the
/// decoration-bleed fix -- all from owner reports on 2026-08-19.
final class TranscriptHeaderTests: XCTestCase {

    private func msg(_ role: String, _ text: String, at t: TimeInterval) -> CommandemChat.ChatMessage {
        var m = CommandemChat.ChatMessage(role: role, text: text)
        m.timestamp = Date(timeIntervalSince1970: t)
        return m
    }
    private let style = TranscriptDoc.Style(bodySize: 13, designName: "System", agentName: "Codex")

    func testConsecutiveSameSpeakerTurnsGroup() {
        // "weird how it says who sent the message repeatedly" -- the fix.
        let a = msg("assistant", "one", at: 1000)
        let b = msg("assistant", "two", at: 1100)      // +100s, same speaker
        XCTAssertTrue(TranscriptDoc.continuesPrevious(a, b))
    }

    func testGroupingBreaksOnSpeakerChangeAndOnTime() {
        XCTAssertFalse(TranscriptDoc.continuesPrevious(msg("user", "q", at: 1000),
                                                       msg("assistant", "a", at: 1010)),
                       "a change of speaker always starts a new block")
        XCTAssertFalse(TranscriptDoc.continuesPrevious(msg("assistant", "one", at: 1000),
                                                       msg("assistant", "later", at: 1000 + 600)),
                       "a ten-minute gap is a new block, not a continuation")
        XCTAssertFalse(TranscriptDoc.continuesPrevious(msg("tool", "", at: 1000),
                                                       msg("tool", "", at: 1010)),
                       "tool rows are not conversational turns")
    }

    func testSenderAndTimestampAreIndependentlySuppressible() {
        let m = msg("assistant", "body", at: 1000)
        func header(sender: Bool, stamp: Bool) -> String {
            var st = style; st.showSender = sender; st.showStamp = stamp
            let full = TranscriptDoc.fragment(m, style: st).string
            return String(full.prefix(while: { $0 != "\n" }))
        }
        XCTAssertTrue(header(sender: true, stamp: true).contains("Codex"))
        XCTAssertFalse(header(sender: false, stamp: true).contains("Codex"),
                       "sender off removes the name but keeps the stamp line")
        XCTAssertTrue(header(sender: true, stamp: false).contains("Codex"))
        // Both off: no header line at all -- the body starts the fragment.
        XCTAssertEqual(header(sender: false, stamp: false), "body",
                       "with both suppressed the turn opens with its content")
    }

    func testGroupedTurnsCarryNoHeaderEvenWithPrefsOn() {
        let a = msg("assistant", "one", at: 1000)
        let b = msg("assistant", "two", at: 1050)
        let doc = TranscriptDoc.build([a, b], style: style, newMarker: nil).string
        XCTAssertEqual(doc.components(separatedBy: "Codex").count - 1, 1,
                       "one header for the block, not one per message")
    }

    func testADecorationNeverIncludesItsTrailingNewline() {
        // The bleed that painted a gray band across the paragraph BELOW every
        // code card: a trailing newline's glyph lives on the next line, so its
        // used rect joins the union.
        let text = "abc\n\n"
        let r = TranscriptDoc.trimmedTrailingNewlines(text, NSRange(location: 0, length: 5))
        XCTAssertEqual(r, NSRange(location: 0, length: 3))
        XCTAssertEqual(TranscriptDoc.trimmedTrailingNewlines("\n", NSRange(location: 0, length: 1)),
                       NSRange(location: 0, length: 0), "an all-newline range decorates nothing")
    }
}
