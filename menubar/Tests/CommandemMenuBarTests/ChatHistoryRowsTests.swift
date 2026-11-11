import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatHistoryRowsTests: XCTestCase {
    private func row(sourceID: String = "record-a", revision: String = "revision-a",
                     event: String = "message", role: String = "assistant", text: String = "same text",
                     kind: String? = nil, partial: Bool = false, bodyLimited: Bool = false,
                     sourceError: Bool? = nil, historical: Bool = true) throws -> HistoryPageWire.Row {
        var value: [String: Any] = ["event": event, "role": role, "text": text, "historical": historical,
            "source_id": sourceID, "record_revision": revision, "tool": "fixture-tool",
            "tool_id": "correlation-a", "tool_input": "", "file_path": "fixture-file",
            "message_body_truncated": bodyLimited, "history_partial": partial]
        if let kind { value["history_activity_kind"] = kind }
        if let sourceError { value["tool_error"] = sourceError }
        return try JSONDecoder().decode(HistoryPageWire.Row.self,
            from: JSONSerialization.data(withJSONObject: value))
    }

    func testLegacyMessageInitializerKeepsFreshUuidAndEmptySourceState() {
        let first = CommandemChat.ChatMessage(role: "assistant", text: "legacy")
        let second = CommandemChat.ChatMessage(role: "assistant", text: "legacy")
        XCTAssertNotEqual(first.id, second.id)
        XCTAssertEqual(first.sourceID, "")
        XCTAssertEqual(first.recordRevision, "")
        XCTAssertFalse(first.messageBodyTruncated)
        XCTAssertFalse(first.historyPartial)
        XCTAssertEqual(first.historyActivityKind, "")
        XCTAssertFalse(first.historyReportedError)
        XCTAssertFalse(first.toolError)
        XCTAssertNil(first.toolResult)
    }

    func testChangedRevisionKeepsSourceUuidAndUpdatesContent() throws {
        let original = try ChatHistoryRows.messages([row()], preserving: [])
        let changed = try row(revision: "revision-b", text: "changed source preview")
        let updated = try ChatHistoryRows.messages([changed], preserving: original)
        XCTAssertEqual(updated.count, 1)
        XCTAssertEqual(updated[0].id, original[0].id)
        XCTAssertEqual(updated[0].sourceID, original[0].sourceID)
        XCTAssertEqual(updated[0].recordRevision, "revision-b")
        XCTAssertEqual(updated[0].text, "changed source preview")
        XCTAssertEqual(original[0].recordRevision, "revision-a", "Projection does not mutate prior values.")
    }

    func testEqualTextFromDifferentSourceRecordsRemainsDistinct() throws {
        let rows = try [row(sourceID: "record-a"), row(sourceID: "record-b")]
        let mapped = try ChatHistoryRows.messages(rows, preserving: [])
        XCTAssertEqual(mapped.count, 2)
        XCTAssertEqual(mapped[0].text, mapped[1].text)
        XCTAssertNotEqual(mapped[0].sourceID, mapped[1].sourceID)
        XCTAssertNotEqual(mapped[0].id, mapped[1].id)
    }

    func testEmptyActivityRecordsStayIndependentPartialAndNeutral() throws {
        // Display expectations differ per kind now (the 2026-10-29 wall-of-
        // noise fix): an empty thinking record quietly names itself as
        // encrypted rather than claiming "no display text", and tool_call/
        // tool_output fall back to a short, honest placeholder instead of
        // the same literal string repeated for every empty record.
        let expectedText: [String: String] = [
            "thinking": "",
            "tool_call": "(no arguments)",
            "tool_output": "Tool output",
        ]
        for kind in ["thinking", "tool_call", "tool_output"] {
            let source = try row(sourceID: "record-" + kind, event: "history_activity", text: "",
                                 kind: kind, partial: true)
            let mapped = try ChatHistoryRows.message(source)
            XCTAssertEqual(mapped.role, "history_activity")
            XCTAssertEqual(mapped.text, "")
            XCTAssertEqual(mapped.historyActivityKind, kind)
            XCTAssertTrue(mapped.historyPartial)
            XCTAssertFalse(mapped.messageBodyTruncated)
            XCTAssertFalse(mapped.historyReportedError)
            XCTAssertFalse(mapped.toolError)
            XCTAssertNil(mapped.toolResult)
            XCTAssertFalse(mapped.isOrphanResult)
            XCTAssertEqual(mapped.failureKind, "")
            XCTAssertEqual(mapped.toolID, "correlation-a")
            XCTAssertNotEqual(ChatHistoryRows.activityText(mapped), "This source record contains no display text.",
                "an empty record must never show the old per-record filler line")
            XCTAssertEqual(ChatHistoryRows.activityText(mapped), expectedText[kind])
        }
        // Missing reasoning text remains explicit in help, without repeating
        // that limitation in the row title. Tool-call/output titles are unchanged.
        let thinking = try ChatHistoryRows.message(
            try row(sourceID: "record-thinking2", event: "history_activity", text: "",
                   kind: "thinking", partial: true))
        XCTAssertFalse(ChatHistoryRows.activityTitle(thinking).contains("Reasoning text unavailable"))
        XCTAssertTrue(ChatHistoryRows.activityHelp(thinking)?.contains("Reasoning text unavailable") == true)
        XCTAssertFalse(ChatHistoryRows.activityTitle(thinking).contains("encrypted"),
                       "Missing display text does not establish encryption provenance")
        for kind in ["tool_call", "tool_output"] {
            let source = try row(sourceID: "record-title-" + kind, event: "history_activity", text: "",
                                 kind: kind, partial: true)
            let mapped = try ChatHistoryRows.message(source)
            XCTAssertTrue(ChatHistoryRows.activityTitle(mapped).contains("Saved"))
            XCTAssertTrue(mapped.historyPartial)
        }
    }

    func testIsEmptyThinkingOnlyMatchesBlankReasoningText() throws {
        var thinking = CommandemChat.ChatMessage(role: "history_activity", text: "")
        thinking.historyActivityKind = "thinking"
        XCTAssertTrue(ChatHistoryRows.isEmptyThinking(thinking))
        thinking.text = "   \n  "
        XCTAssertTrue(ChatHistoryRows.isEmptyThinking(thinking), "whitespace-only reasoning text is still empty")
        thinking.text = "a real thought"
        XCTAssertFalse(ChatHistoryRows.isEmptyThinking(thinking))
        var toolCall = CommandemChat.ChatMessage(role: "history_activity", text: "")
        toolCall.historyActivityKind = "tool_call"
        XCTAssertFalse(ChatHistoryRows.isEmptyThinking(toolCall), "only the thinking kind can be empty-thinking")
    }

    // MARK: - Fernet / encrypted-payload detection (owner excerpt shape:
    // `{"target":"queue_reconcile","message":"gAAAAABq42Nh..."}`)

    func testFernetTokenDetectionNeverLeaksTheTokenItself() {
        let token = "gAAAAABq42Nh" + String(repeating: "x", count: 80)
        let payload = #"{"target":"queue_reconcile","message":"\#(token)"}"#
        XCTAssertTrue(ChatHistoryRows.containsEncryptedPayload(payload))
        let found = ChatHistoryRows.encryptedPayload(in: payload)
        XCTAssertEqual(found?.target, "queue_reconcile")
        // The one invariant that matters most: the summary must never
        // contain the raw token, however it is phrased.
        let summary = "Encrypted agent message" + (found?.target.map { " to \($0)" } ?? "")
        XCTAssertFalse(summary.contains(token))
        XCTAssertFalse(summary.contains("gAAAAA"))
    }

    func testFernetDetectionIgnoresShortCoincidentalPrefix() {
        XCTAssertFalse(ChatHistoryRows.containsEncryptedPayload("gAAAAA"), "too short to be a real token")
        XCTAssertFalse(ChatHistoryRows.containsEncryptedPayload("plain text with no token at all"))
    }

    func testEncryptedPayloadWithoutParsableTargetStillFlags() {
        let token = "gAAAAABq42Nh" + String(repeating: "y", count: 80)
        // Not the {"target":...} shape -- still must be recognized as
        // encrypted so the raw text is never shown.
        let payload = "followup_task(\(token))"
        XCTAssertTrue(ChatHistoryRows.containsEncryptedPayload(payload))
        let found = ChatHistoryRows.encryptedPayload(in: payload)
        XCTAssertNotNil(found)
        XCTAssertNil(found?.target)
    }

    func testToolCallSummaryRendersEncryptedMessageAndNeverTheToken() {
        let token = "gAAAAABq42Nh" + String(repeating: "z", count: 90)
        var message = CommandemChat.ChatMessage(role: "history_activity", text: "")
        message.historyActivityKind = "tool_call"
        message.toolName = "send_message"
        message.toolInput = #"{"target":"queue_reconcile","message":"\#(token)"}"#
        let summary = ChatHistoryRows.toolCallSummary(message)
        XCTAssertEqual(summary, "Encrypted agent message to queue_reconcile")
        XCTAssertFalse(summary.contains(token))
        // The expand affordance must refuse to exist at all for an
        // encrypted record -- there is nothing safe to reveal, ever.
        XCTAssertNil(ChatHistoryRows.activityDetail(message))
        XCTAssertTrue(ChatHistoryRows.isEncryptedActivity(message))
        let expanded = ChatHistoryRows.activityBody(message, expanded: true)
        XCTAssertFalse(expanded.contains(token))
        XCTAssertEqual(expanded, summary)
    }

    // MARK: - Tool-call command summary (owner excerpt shape: a huge exec
    // heredoc, `text(await tools.exec_command({cmd:"...huge python
    // heredoc..."}))`)

    func testToolCallSummaryExtractsFirstLineOfCmdAndTruncates() {
        let longLine = "python3 - " + String(repeating: "x", count: 300)
        var message = CommandemChat.ChatMessage(role: "history_activity", text: "")
        message.historyActivityKind = "tool_call"
        message.toolName = "exec"
        message.toolInput = "text(await tools.exec_command({cmd:\"\(longLine)\nimport sys\nsys.exit(0)\"}))"
        let summary = ChatHistoryRows.toolCallSummary(message)
        XCTAssertTrue(summary.hasPrefix("Ran: "))
        XCTAssertFalse(summary.contains("\n"), "only the first line of the command is shown")
        XCTAssertFalse(summary.contains("import sys"), "the heredoc body stays out of the summary")
        XCTAssertLessThanOrEqual(summary.count, "Ran: ".count + ChatHistoryRows.activitySummaryCap + 1)
        // The full raw input stays available behind the expand affordance.
        XCTAssertEqual(ChatHistoryRows.activityDetail(message), message.toolInput)
        XCTAssertTrue(ChatHistoryRows.activityExpandable(message))
        XCTAssertEqual(ChatHistoryRows.activityBody(message, expanded: true), message.toolInput)
    }

    func testToolCallSummaryExtractsStrictJSONCmdField() {
        var message = CommandemChat.ChatMessage(role: "history_activity", text: "")
        message.historyActivityKind = "tool_call"
        message.toolInput = #"{"cmd":"sed -n '2230,2398p' menubar/Sources/CommandemMenuBar/ChatTranscriptDoc.swift"}"#
        XCTAssertEqual(ChatHistoryRows.toolCallSummary(message),
            "Ran: sed -n '2230,2398p' menubar/Sources/CommandemMenuBar/ChatTranscriptDoc.swift")
    }

    func testToolCallSummaryFallsBackToFirstLineWhenNoCmdField() {
        var message = CommandemChat.ChatMessage(role: "history_activity", text: "")
        message.historyActivityKind = "tool_call"
        message.toolInput = "some free-form argument\nsecond line never shown"
        XCTAssertEqual(ChatHistoryRows.toolCallSummary(message), "some free-form argument")
    }

    // MARK: - Tool-output summary (owner excerpt shape: `{(owner request):...,
    // "output":"..."}`)

    func testToolOutputSummarySurfacesExitCodeAndFirstOutputLine() {
        var message = CommandemChat.ChatMessage(role: "history_activity", text: "")
        message.historyActivityKind = "tool_output"
        message.text = #"{"chunk_id":42,"exit_code":0,"output":"build succeeded\nmore detail"}"#
        let summary = ChatHistoryRows.toolOutputSummary(message)
        XCTAssertTrue(summary.contains("exit 0"))
        XCTAssertTrue(summary.contains("build succeeded"))
        XCTAssertFalse(summary.contains("more detail"))
    }

    func testToolOutputSummaryWithoutRecognizedShapeFallsBackToFirstLine() {
        var message = CommandemChat.ChatMessage(role: "history_activity", text: "")
        message.historyActivityKind = "tool_output"
        message.text = #"{"chunk_id":7,"payload":"irrelevant"}"#
        XCTAssertEqual(ChatHistoryRows.toolOutputSummary(message), message.text)
    }

    // MARK: - Fold/expand centralization (activityExpandable / activityBody)

    func testThinkingWithRealTextKeepsExistingLengthBasedFold() {
        var message = CommandemChat.ChatMessage(role: "history_activity",
            text: String(repeating: "a real thought line\n", count: 1000))
        message.historyActivityKind = "thinking"
        XCTAssertTrue(ChatHistoryRows.activityExpandable(message))
        let collapsed = ChatHistoryRows.activityBody(message, expanded: false)
        XCTAssertLessThan(collapsed.count, message.text.count)
        let expanded = ChatHistoryRows.activityBody(message, expanded: true)
        XCTAssertEqual(expanded, message.text)
    }

    func testEmptyThinkingHasNoExpandAffordanceAtAll() {
        var message = CommandemChat.ChatMessage(role: "history_activity", text: "")
        message.historyActivityKind = "thinking"
        XCTAssertFalse(ChatHistoryRows.activityExpandable(message))
        XCTAssertEqual(ChatHistoryRows.activityBody(message, expanded: false), "")
        XCTAssertEqual(ChatHistoryRows.activityBody(message, expanded: true), "")
    }

    func testSourceReportedErrorAndBodyLimitDoNotBecomeLegacyToolCompletion() throws {
        let source = try row(event: "history_activity", text: "source reported failure",
                             kind: "tool_output", partial: true, bodyLimited: true, sourceError: true)
        let mapped = try ChatHistoryRows.message(source)
        XCTAssertTrue(mapped.historyReportedError, "Preserve source error independently instead of discarding it.")
        XCTAssertTrue(mapped.historyPartial)
        XCTAssertTrue(mapped.messageBodyTruncated)
        XCTAssertEqual(mapped.text, "source reported failure")
        XCTAssertEqual(mapped.role, "history_activity")
        XCTAssertFalse(mapped.toolError)
        XCTAssertNil(mapped.toolResult)
        XCTAssertFalse(mapped.isOrphanResult)
        XCTAssertEqual(mapped.failureKind, "")
    }

    func testMalformedIdentityLegacyResultAndNonpartialActivityRefuse() throws {
        let invalid = try [row(sourceID: ""), row(revision: ""), row(historical: false),
            row(event: "tool_result"), row(role: "tool"),
            row(event: "history_activity", kind: "tool_output", partial: false),
            row(event: "history_activity", kind: "future_activity", partial: true)]
        for source in invalid { XCTAssertThrowsError(try ChatHistoryRows.message(source)) }
        XCTAssertThrowsError(try ChatHistoryRows.messages([row(), row()], preserving: []))
    }

    func testEventProjectionCarriesSourceErrorButExcludesLiveAuthorityPayload() throws {
        let event = try JSONDecoder().decode(ChatEvent.self, from: Data(
            #"{"event":"history_activity","role":"assistant","historical":true,"source_id":"record-a","record_revision":"revision-a","history_partial":true,"history_activity_kind":"tool_output","tool_error":true,"confirm_id":"not-a-display-authority","floor":true,"diff":"not-display-content"}"#.utf8))
        XCTAssertEqual(event.confirmID, "not-a-display-authority", "The malformed input really carried an authority field.")
        let source = try XCTUnwrap(event.historySourceRow)
        let encoded = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(source)) as? [String: Any])
        XCTAssertNil(encoded["confirm_id"])
        XCTAssertNil(encoded["floor"])
        XCTAssertNil(encoded["diff"])
        let mapped = try ChatHistoryRows.message(source)
        XCTAssertTrue(mapped.historyReportedError)
        XCTAssertFalse(mapped.toolError)
        XCTAssertNil(mapped.toolResult)
        XCTAssertEqual(mapped.role, "history_activity")
    }
}
