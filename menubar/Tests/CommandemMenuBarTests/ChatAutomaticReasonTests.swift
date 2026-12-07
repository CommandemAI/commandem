import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatAutomaticReasonTests: XCTestCase {
    private let prefix = "⟳ commandem automatic v1: operator_note\n\n"
    private let body = "[operator] synthetic exact original note."
    /// A note body with no "[operator]" header: the caption-only plain bubble. A bare "[operator]" header on
    /// this provenance is a system notice card now (SystemNoticeCardTests).
    private let plainBody = "synthetic exact original note."
    private var style: TranscriptDoc.Style { .init(bodySize: 13, designName: "System") }

    func testClosedTenReasonsRoundTripExactSuffix() {
        let expected = ["operator_note", "idle_continue", "quota_resume", "context_retry", "reconnect",
                        "restored_message", "provider_retry", "routed_message", "deferred_message", "restart_brief"]
        for raw in expected {
            let reason = ChatAutomaticReason(rawValue: raw)
            XCTAssertNotNil(reason)
            let wire = ChatAutomaticReason.envelope(body, reason: reason)
            XCTAssertEqual(wire, "⟳ commandem automatic v1: " + raw + "\n\n" + body)
            XCTAssertEqual(ChatAutomaticReason.reportedMarker(wire)?.reason, reason)
            XCTAssertEqual(ChatAutomaticReason.reportedMarker(wire)?.body, body)
        }
        XCTAssertEqual(ChatAutomaticReason.envelope(body, reason: nil), body)
    }

    func testUnknownTruncatedInteriorAndBlankDoNotDecode() {
        for wire in ["⟳ commandem automatic v2: operator_note\n\n" + body,
                     "⟳ commandem automatic v1: unknown_reason\n\n" + body,
                     "⟳ commandem automatic v1: operator_note\n" + body,
                     "literal before " + prefix + body, prefix, prefix + " \n\t"] {
            XCTAssertNil(ChatAutomaticReason.reportedMarker(wire), wire)
        }
    }

    func testExactlyOneOuterMarkerPreservesLiteralNestedSuffix() {
        let original = prefix + body
        let wire = ChatAutomaticReason.envelope(original, reason: .operatorNote)
        XCTAssertEqual(wire, prefix + original)
        XCTAssertEqual(ChatAutomaticReason.reportedMarker(wire)?.body, original)
        let shown = ChatAutomaticReason.presentation(role: "user", known: nil, historical: true, text: wire)
        XCTAssertEqual(shown.body, original, "Never recursively strip an owner's literal marker suffix")
        XCTAssertTrue(shown.reportedByReplayMarker)
    }

    func testLiveOwnerMarkerLookalikeRemainsLiteralButReplayReportsUnverified() {
        let wire = prefix + body
        let owner = ChatAutomaticReason.presentation(role: "user", known: nil, historical: false, text: wire)
        XCTAssertNil(owner.caption)
        XCTAssertEqual(owner.body, wire)
        let replay = ChatAutomaticReason.presentation(role: "user", known: nil, historical: true, text: wire)
        XCTAssertEqual(replay.caption, "Automatic · operator note (reported, unverified)")
        XCTAssertEqual(replay.body, body)
        XCTAssertTrue(replay.reportedByReplayMarker)
    }

    func testAssistantAndSystemLiteralMarkersNeverChangeBodyOrOrigin() {
        let wire = prefix + body
        for role in ["assistant", "system"] {
            for historical in [false, true] {
                let shown = ChatAutomaticReason.presentation(role: role, known: .operatorNote,
                    historical: historical, text: wire)
                XCTAssertNil(shown.caption)
                XCTAssertEqual(shown.body, wire)
                XCTAssertFalse(shown.reportedByReplayMarker)
            }
        }
        var assistant = CommandemChat.ChatMessage(role: "assistant", text: wire, historical: true)
        let literal = TranscriptDoc.fragment(assistant, style: style).string
        XCTAssertTrue(literal.contains("⟳ commandem automatic v1: operator_note"))
        XCTAssertTrue(literal.contains(body), "Assistant literal body survives the actual document renderer")
        XCTAssertFalse(literal.contains("reported, unverified"))
        assistant.automaticReason = .operatorNote
        XCTAssertEqual(TranscriptDoc.fragment(assistant, style: style).string, literal)
    }

    func testAutomaticCaptionSurvivesHiddenSenderAndGroupedArgumentExactlyOnce() {
        let m = CommandemChat.ChatMessage(role: "user", text: prefix + plainBody, automaticReason: .operatorNote)
        var hidden = style
        hidden.showSender = false
        let rendered = TranscriptDoc.fragment(m, style: hidden, grouped: true).string
        XCTAssertEqual(rendered.components(separatedBy: "Automatic · operator note").count - 1, 1)
        XCTAssertTrue(rendered.contains(plainBody))
        XCTAssertFalse(rendered.contains(prefix))
    }

    func testReasonAndReplayStatusParticipateInCacheAndGrouping() {
        var m = CommandemChat.ChatMessage(role: "user", text: prefix + body)
        let ordinary = TranscriptDoc.fragmentKey(m, style: style)
        m.automaticReason = .operatorNote
        XCTAssertNotEqual(TranscriptDoc.fragmentKey(m, style: style), ordinary)
        m.automaticReason = nil
        m.historical = true
        XCTAssertNotEqual(TranscriptDoc.fragmentKey(m, style: style), ordinary)
        let previous = CommandemChat.ChatMessage(role: "user", text: "Owner instruction")
        XCTAssertFalse(TranscriptDoc.continuesPrevious(previous, m))
        let assistant = CommandemChat.ChatMessage(role: "assistant", text: prefix + body, historical: true)
        XCTAssertTrue(TranscriptDoc.continuesPrevious(assistant, assistant),
                      "Assistant grouping must not be influenced by a display-only marker literal")
    }

    func testCompactIdlePresentationKeepsBudgetWithoutRepeatingAutomaticLabel() {
        for body in ["⟳ auto-continue: implementation (3 left)", "⟳ auto-continue (3 left): synthetic custom"] {
            let shown = ChatAutomaticReason.presentation(role: "user", known: .idleContinue,
                historical: false, text: ChatAutomaticReason.envelope(body, reason: .idleContinue))
            XCTAssertEqual(shown.caption, "Probe · idle")
            XCTAssertEqual(shown.accessibilityCaption, "Automatic message from a probe: idle continuation")
            XCTAssertTrue(shown.body.contains("3 left"))
            XCTAssertFalse(shown.body.contains("auto-continue"))
        }
    }
}

// NEW actual document-header regression baseline; independent of pixel fixture drawing.
extension ChatAutomaticReasonTests {
    func testAutomaticVisibleCaptionWithHiddenSenderSeparatesActualTimestamp() throws {
        // Epoch 0 is ChatMessage.noTimestamp ("no recorded time", dde86b1db),
        // which renders no stamp by design; use a real recorded time.
        let m = CommandemChat.ChatMessage(role: "user", text: prefix + plainBody,
            timestamp: Date(timeIntervalSince1970: 1_800_000_000), automaticReason: .operatorNote)
        var hidden = style
        hidden.showSender = false
        hidden.showStamp = true
        let rendered = TranscriptDoc.fragment(m, style: hidden).string
        let header = try XCTUnwrap(rendered.split(separator: "\n", maxSplits: 1).first,
                                  "INSTRUMENT_INVALID: actual document header absent")
        let stamp = ChatMessageRow.chatTimestamp(m.timestamp)
        XCTAssertFalse(stamp.isEmpty, "INSTRUMENT_INVALID: actual formatter stamp absent")
        print("AUTOMATIC_REASON_STAMP_BASELINE admitted=true stamp=true sender=false")
        XCTAssertEqual(String(header), "● Automatic · operator note  " + stamp,
                       "AUTOMATIC_REASON_HEADER_MUST_SEPARATE_VISIBLE_CAPTION_AND_STAMP")
    }

    func testAutomaticVisibleCaptionWithoutStampRemainsExactHeader() throws {
        let m = CommandemChat.ChatMessage(role: "user", text: prefix + plainBody, automaticReason: .operatorNote)
        var hidden = style
        hidden.showSender = false
        hidden.showStamp = false
        let rendered = TranscriptDoc.fragment(m, style: hidden).string
        let header = try XCTUnwrap(rendered.split(separator: "\n", maxSplits: 1).first,
                                  "INSTRUMENT_INVALID: actual unstamped document header absent")
        print("AUTOMATIC_REASON_STAMP_BASELINE admitted=true stamp=false sender=false")
        XCTAssertEqual(String(header), "● Automatic · operator note")
    }
}
