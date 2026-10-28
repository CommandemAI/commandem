import Foundation
import XCTest
@testable import CommandemMenuBar

/// Authored externally; no handle/ready/controller, subprocess or UI hooks.
final class ChatHistoryReplayFieldsTests: XCTestCase {
    private func metadata(_ changes: [String: Any] = [:], removing: Set<String> = []) -> [String: Any] {
        var value: [String: Any] = [
            "schema_version": 1, "provider": "codex", "account": "fixture-profile",
            "session": "synthetic-session", "representation": "response_item", "source_current": true,
            "rows": [Any](), "has_more": true, "body_preview_limited": false, "next_cursor": "cursor-older",
            "accounting": ["lookup_unbounded": true, "lookup_microseconds": 1, "source_bytes": 1,
                "metadata_bytes": 1, "witness_bytes": 1, "discovery_bytes": 1, "decoded_records": 1],
        ]
        for (key, item) in changes { value[key] = item }
        for key in removing { value.removeValue(forKey: key) }
        return value
    }

    private func event(_ metadata: [String: Any]) throws -> ChatEvent {
        let value: [String: Any] = ["event": "history_page", "provider": "codex", "history_page": metadata]
        let bytes = try JSONSerialization.data(withJSONObject: value)
        return try JSONDecoder().decode(ChatEvent.self, from: bytes)
    }

    func testLegacyHistoricalMessageKeepsAllAdditiveFieldsAbsent() throws {
        let event = try JSONDecoder().decode(ChatEvent.self, from: Data(
            #"{"event":"message","role":"assistant","text":"legacy","historical":true}"#.utf8))
        XCTAssertEqual(event.text, "legacy")
        XCTAssertEqual(event.historical, true)
        XCTAssertNil(event.sourceID)
        XCTAssertNil(event.recordRevision)
        XCTAssertNil(event.messageBodyTruncated)
        XCTAssertNil(event.historyPartial)
        XCTAssertNil(event.historyActivityKind)
        XCTAssertNil(event.historyPage)
        XCTAssertNil(event.noticeCategory)
        XCTAssertNil(event.historySourceRow)
    }

    func testSourceFieldsAndNoticeCategoryDecodeWithoutChangingExistingToolError() throws {
        let event = try JSONDecoder().decode(ChatEvent.self, from: Data(
            #"{"event":"history_activity","role":"assistant","text":"","historical":true,"source_id":"record-a","record_revision":"revision-a","message_body_truncated":true,"history_partial":true,"history_activity_kind":"tool_output","tool_id":"correlation-a","tool_error":true,"notice_category":"history_display_limit"}"#.utf8))
        XCTAssertEqual(event.sourceID, "record-a")
        XCTAssertEqual(event.recordRevision, "revision-a")
        XCTAssertEqual(event.messageBodyTruncated, true)
        XCTAssertEqual(event.historyPartial, true)
        XCTAssertEqual(event.historyActivityKind, "tool_output")
        XCTAssertEqual(event.noticeCategory, "history_display_limit")
        XCTAssertEqual(event.toolError, true, "Wire source error remains available to the display projection.")
        XCTAssertEqual(try XCTUnwrap(event.historySourceRow).toolError, true)
    }

    func testValidInitialMetadataHasNoRepeatedRowsAndRetainsExactBinding() throws {
        let decoded = try event(metadata())
        let page = try XCTUnwrap(try XCTUnwrap(decoded.historyPage).metadata)
        let status = try page.validated(account: "fixture-profile", session: "synthetic-session")
        XCTAssertTrue(page.rows.isEmpty)
        XCTAssertEqual(page.representation, "response_item")
        XCTAssertTrue(page.sourceCurrent)
        XCTAssertTrue(status.hasMore)
        XCTAssertEqual(status.nextCursor, "cursor-older")
        XCTAssertNil(status.limitation)
    }

    func testRepeatedMissingNullOrWrongTypeRowsRejectLocallyWithoutBreakingOuterEvent() throws {
        let malformed = [metadata(["rows": [["event": "message"]]]),
                         metadata(removing: ["rows"]), metadata(["rows": NSNull()]),
                         metadata(["rows": "not-an-array"])]
        for value in malformed {
            let decoded = try event(value)
            XCTAssertEqual(decoded.event, "history_page", "Optional malformed metadata is a local paging failure.")
            XCTAssertNil(try XCTUnwrap(decoded.historyPage).metadata,
                         "Rejected metadata cannot be interpreted as successful EOF.")
        }
    }

    func testValidationRejectsWrongScopeVersionRepresentationAndSourceState() throws {
        let invalid = [metadata(["provider": "other"]), metadata(["account": "other"]),
                       metadata(["session": "other"]), metadata(["schema_version": 2]),
                       metadata(["representation": "future"]), metadata(["source_current": false])]
        for value in invalid {
            let page = try XCTUnwrap(try XCTUnwrap(try event(value).historyPage).metadata)
            XCTAssertThrowsError(try page.validated(account: "fixture-profile", session: "synthetic-session"))
        }
        let page = try XCTUnwrap(try XCTUnwrap(try event(metadata()).historyPage).metadata)
        XCTAssertThrowsError(try page.validated(account: "", session: "synthetic-session"))
        XCTAssertThrowsError(try page.validated(account: "fixture-profile", session: ""))
    }

    func testContradictoryOrMissingCursorRefusesAndEmptyEofCursorNormalizes() throws {
        let invalid = [metadata(["has_more": false]), metadata(removing: ["next_cursor"]),
                       metadata(["next_cursor": ""]),
                       metadata(["next_cursor": String(repeating: "x", count: HistoryPageWire.cursorLimit + 1)])]
        for value in invalid {
            let page = try XCTUnwrap(try XCTUnwrap(try event(value).historyPage).metadata)
            XCTAssertThrowsError(try page.validated(account: "fixture-profile", session: "synthetic-session"))
        }
        let eof = try XCTUnwrap(try XCTUnwrap(try event(metadata(
            ["has_more": false, "next_cursor": "", "body_preview_limited": true])).historyPage).metadata)
        let status = try eof.validated(account: "fixture-profile", session: "synthetic-session")
        XCTAssertFalse(status.hasMore)
        XCTAssertNil(status.nextCursor)
        XCTAssertNil(status.limitation, "A row-body preview limit is separate from source paging limits.")
        XCTAssertTrue(eof.bodyPreviewLimited)
    }

    func testUnknownSourceLimitRemainsALimitationAtEof() throws {
        let page = try XCTUnwrap(try XCTUnwrap(try event(metadata(
            ["has_more": false, "limits": [["code": "future_source_limit", "offset": 0]]],
            removing: ["next_cursor"])).historyPage).metadata)
        let status = try page.validated(account: "fixture-profile", session: "synthetic-session")
        XCTAssertFalse(status.hasMore)
        XCTAssertNotNil(status.limitation, "An unknown limit does not establish complete source history.")
    }
}
