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
                        retry: Bool = true, regen: Bool = true) -> TranscriptDoc.ActionPolicy {
        .init(canRetry: retry, canRegenerate: regen, expanded: expanded, expandedTools: tools)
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
        XCTAssertEqual(aa, ["copy", "reply", "retry", "regenerate"])
    }

    func testRetryAndRegenerateFollowThePolicyNotTheRole() {
        let a = msg("assistant", "answer")
        let none = links(TranscriptDoc.actionLine(a, style: style,
                                                  policy: policy(retry: false, regen: false))).map(\.0)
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

    func testToolRowsGetExpandAndOpenFileOnlyWhenThereIsSomethingToShow() {
        var bare = msg("tool", "")
        bare.toolName = "Bash"
        XCTAssertNil(TranscriptDoc.toolActionLine(bare, style: style, policy: policy()),
                     "no result and no path = no controls, rather than dead ones")

        var rich = msg("tool", "")
        rich.toolName = "Read"
        rich.toolResult = "file contents"
        rich.filePath = "/tmp/x.swift"
        let acts = links(TranscriptDoc.toolActionLine(rich, style: style, policy: policy())!).map(\.0)
        XCTAssertEqual(acts, ["tool", "open"])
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
        let handled: Set<String> = ["copy", "reply", "edit", "resend", "retry",
                                    "regenerate", "open", "fold", "tool"]
        let u = msg("user", "u"), a = msg("assistant", "a")
        var t = msg("tool", ""); t.toolName = "Read"; t.toolResult = "r"; t.filePath = "/tmp/f"
        var emitted = Set<String>()
        emitted.formUnion(links(TranscriptDoc.actionLine(u, style: style, policy: policy())).map(\.0))
        emitted.formUnion(links(TranscriptDoc.actionLine(a, style: style, policy: policy())).map(\.0))
        emitted.formUnion(links(TranscriptDoc.toolActionLine(t, style: style, policy: policy())!).map(\.0))
        let fat = msg("assistant", String(repeating: "x", count: 40_000))
        emitted.formUnion(links(TranscriptDoc.actionLine(fat, style: style, policy: policy())).map(\.0))
        XCTAssertTrue(emitted.isSubset(of: handled),
                      "unhandled action(s): \(emitted.subtracting(handled).sorted())")
    }
}
