import AppKit
import XCTest
@testable import CommandemMenuBar

/// Design review 11 section 4 and review 14 defects: fixes every chat look needs.
@MainActor
final class ChatSharedFixesTests: XCTestCase {

    private func emptyThinking(steps: Int = 1) -> CommandemChat.ChatMessage {
        var m = CommandemChat.ChatMessage(role: "history_activity", text: "", historical: true)
        m.historyActivityKind = "thinking"
        m.stepCount = steps
        return m
    }

    // MARK: Empty reasoning record

    func testEmptyThinkingIsAQuietLineNotAHeading() {
        let m = emptyThinking()
        XCTAssertTrue(ChatHistoryRows.isEmptyThinking(m))
        let line = ChatHistoryRows.quietReasoningLine(m)
        XCTAssertEqual(line, "\u{1F4AD} 1 reasoning step")
        XCTAssertEqual(ChatHistoryRows.quietReasoningLine(emptyThinking(steps: 3)), "\u{1F4AD} 3 reasoning steps")
        XCTAssertNotEqual(line, ChatHistoryRows.activityTitle(m), "it must not reuse the heading title")
    }

    func testDocumentFragmentForAnEmptyThinkingRecordHasNoHeadingTitle() {
        let style = TranscriptDoc.Style(bodySize: 14, designName: "System")
        let text = ChatHistoryDocument.fragment(emptyThinking(), style: style, expanded: false).string
        XCTAssertFalse(text.contains("Reasoning step\n"), "the standalone heading is gone")
        XCTAssertTrue(text.contains("reasoning step"))
        XCTAssertFalse(text.contains("Saved"), "no saved-activity chrome around an empty record")
    }

    func testEmptyThinkingThenAnswerFixtureNeverPrintsTheHeadingBeforeTheAnswer() {
        // The reviewed capture: [empty thinking, answer]. Neither renderer may put
        // the capitalised heading directly above the answer's sender header.
        let answer = CommandemChat.ChatMessage(role: "assistant", text: "Done.")
        let style = TranscriptDoc.Style(bodySize: 14, designName: "System")
        let built = TranscriptDoc.build([CommandemChat.ChatMessage(role: "user", text: "go"),
                                         emptyThinking(), answer], style: style, newMarker: nil)
        XCTAssertFalse(built.string.contains("Reasoning step\n"))
    }

    // MARK: One empty state

    func testEmptyStateIsOneLayoutWithTheSpecifiedCopy() {
        let fresh = TranscriptEmptyCopy.make(loading: false, isResume: false, agent: "Claude",
                                             project: "Exampleapp", canResumeLatest: true)
        XCTAssertEqual(fresh.title, "Claude \u{00B7} Exampleapp")
        XCTAssertEqual(fresh.hint, "Type below to start. / for commands, drop an image to attach.")
        XCTAssertTrue(fresh.showsResumeLatest)
        XCTAssertEqual(fresh.resumeTitle, "Resume latest session")

        let noSession = TranscriptEmptyCopy.make(loading: false, isResume: false, agent: "Claude",
                                                 project: "Exampleapp", canResumeLatest: false)
        XCTAssertFalse(noSession.showsResumeLatest, "at most one button, and only when a session exists")

        let loading = TranscriptEmptyCopy.make(loading: true, isResume: true, agent: "Claude",
                                               project: "Exampleapp", canResumeLatest: true)
        XCTAssertEqual(loading.hint, "Loading conversation\u{2026}")
        XCTAssertEqual(loading.title, fresh.title, "loading shares the layout and the title")
        XCTAssertFalse(loading.showsResumeLatest)

        let resumed = TranscriptEmptyCopy.make(loading: false, isResume: true, agent: "Claude",
                                               project: "Exampleapp", canResumeLatest: false)
        XCTAssertEqual(resumed.hint, "This session has no saved messages. Send one to continue it.")
    }

    func testEmptyStateTitleDropsTheIdentityName() {
        // "Chat with First" came from AgentIdentityPrefs.name; the title now
        // names the engine and project only.
        let c = TranscriptEmptyCopy.make(loading: false, isResume: false, agent: "Codex",
                                         project: "Harbor", canResumeLatest: false)
        XCTAssertFalse(c.title.contains("Chat with"))
        XCTAssertFalse(c.title.contains(AgentIdentityPrefs.name))
    }

    // MARK: History dimming and timestamps

    func testReplayedHistoryNoLongerDimsTheWholeRow() {
        // The whole-row 0.55 took white text on green to ~1.7:1. Only the header dims.
        XCTAssertGreaterThanOrEqual(ChatMessageRow.historicalHeaderOpacity, 0.8 - 0.0001)
        XCTAssertLessThan(ChatMessageRow.historicalHeaderOpacity, 1)
    }

    func testDocumentTimestampUsesTheLegibleMetaToken() throws {
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System")
        style.colour = .calm
        style.showSender = true
        style.showStamp = true
        var m = CommandemChat.ChatMessage(role: "assistant", text: "hello")
        m.timestamp = Date(timeIntervalSince1970: 1_700_000_000)
        let f = TranscriptDoc.fragment(m, style: style)
        let ns = f.string as NSString
        // The header is "<dot> Name  <stamp>"; read the colour at the stamp.
        let nameEnd = ns.range(of: "Assistant").upperBound
        let colour = try XCTUnwrap(f.attribute(.foregroundColor, at: nameEnd + 2, effectiveRange: nil) as? NSColor)
        XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(colour, style.palette.background), 4.5)
        XCTAssertNotEqual(colour, NSColor.tertiaryLabelColor)
    }
}
