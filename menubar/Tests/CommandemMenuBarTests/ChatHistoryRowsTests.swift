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
            XCTAssertTrue(ChatHistoryRows.activityTitle(mapped).contains("partial history"))
            XCTAssertEqual(ChatHistoryRows.activityText(mapped), "This source record contains no display text.")
        }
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
