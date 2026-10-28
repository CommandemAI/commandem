import Foundation
import XCTest
@testable import CommandemMenuBar

/// Existing decoder API only: these controls also compile before paging exists.
final class ChatHistoryWireBaselineTests: XCTestCase {
    private func field(_ name: String, of value: Any) -> Any? {
        guard let value = Mirror(reflecting: value).children.first(where: { $0.label == name })?.value else {
            return nil
        }
        let mirror = Mirror(reflecting: value)
        return mirror.displayStyle == .optional ? mirror.children.first?.value : value
    }

    func testLegacyHistoricalMessageStillDecodesWithoutPageFields() throws {
        let event = try JSONDecoder().decode(ChatEvent.self, from: Data(
            #"{"event":"message","role":"assistant","text":"legacy reply","historical":true}"#.utf8))
        XCTAssertEqual(event.event, "message")
        XCTAssertEqual(event.role, "assistant")
        XCTAssertEqual(event.text, "legacy reply")
        XCTAssertEqual(event.historical, true)
        XCTAssertNil(field("sourceID", of: event))
    }

    func testHistoricalMessageRetainsSourceIdentityAndRevision() throws {
        let event = try JSONDecoder().decode(ChatEvent.self, from: Data(
            #"{"event":"message","role":"assistant","text":"same visible text","historical":true,"source_id":"source-record-2-part-0","record_revision":"record-revision-2","message_body_truncated":true}"#.utf8))
        XCTAssertEqual(event.text, "same visible text", "healthy payload admission")
        XCTAssertEqual(field("sourceID", of: event) as? String, "source-record-2-part-0",
                       "HISTORY_SOURCE_ID_MISSING")
        XCTAssertEqual(field("recordRevision", of: event) as? String, "record-revision-2",
                       "HISTORY_RECORD_REVISION_MISSING")
        XCTAssertEqual(field("messageBodyTruncated", of: event) as? Bool, true,
                       "HISTORY_BODY_LIMIT_PROVENANCE_MISSING")
    }

    func testIndependentHistoryActivityRetainsPartialProvenance() throws {
        let event = try JSONDecoder().decode(ChatEvent.self, from: Data(
            #"{"event":"history_activity","role":"assistant","historical":true,"source_id":"source-record-3-part-1","record_revision":"record-revision-3","history_partial":true,"history_activity_kind":"tool_output","tool_id":"correlation-1","text":"output without an observed call"}"#.utf8))
        XCTAssertEqual(event.event, "history_activity", "healthy event admission")
        XCTAssertEqual(event.toolID, "correlation-1", "existing correlation field remains")
        XCTAssertEqual(field("historyPartial", of: event) as? Bool, true,
                       "HISTORY_PARTIAL_PROVENANCE_MISSING")
        XCTAssertEqual(field("historyActivityKind", of: event) as? String, "tool_output",
                       "HISTORY_ACTIVITY_KIND_MISSING")
    }

    func testHistoryPageMetadataSurvivesTypedEventDecoding() throws {
        let event = try JSONDecoder().decode(ChatEvent.self, from: Data(
            #"{"event":"history_page","provider":"codex","history_page":{"schema_version":1,"provider":"codex","account":"default","session":"synthetic-session","representation":"response_item","source_current":true,"rows":[],"next_cursor":"opaque-next","has_more":true,"body_preview_limited":false,"accounting":{"lookup_unbounded":true,"lookup_microseconds":1,"source_bytes":1,"metadata_bytes":1,"witness_bytes":1,"discovery_bytes":1,"decoded_records":1}}}"#.utf8))
        XCTAssertEqual(event.event, "history_page", "healthy metadata event admission")
        XCTAssertEqual(event.provider, "codex")
        XCTAssertNotNil(field("historyPage", of: event), "HISTORY_PAGE_METADATA_MISSING")
    }
}
