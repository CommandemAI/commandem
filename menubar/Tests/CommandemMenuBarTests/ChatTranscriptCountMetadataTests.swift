import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatTranscriptCountMetadataTests: XCTestCase {
    private func object(kind: String = "thinking", count: Int? = nil,
                        earlier: Int? = nil) -> [String: Any] {
        var value: [String: Any] = [
            "event": kind == "answer" ? "message" : "history_activity",
            "role": "assistant", "historical": true,
            "ts": "2026-11-01T12:00:00Z", "source_id": "synthetic-\(kind)",
            "record_revision": "fixture-v1", "text": kind == "answer" ? "Synthetic answer" : "",
        ]
        if kind != "answer" {
            value["history_partial"] = true
            value["history_activity_kind"] = kind
        }
        if let count { value["stepCount"] = count }
        if let earlier { value["earlierSteps"] = earlier }
        return value
    }

    private func row(_ value: [String: Any]) throws -> HistoryPageWire.Row {
        try JSONDecoder().decode(HistoryPageWire.Row.self,
            from: JSONSerialization.data(withJSONObject: value))
    }

    func testCountedInitialReplayKeepsCountAndVisibleOmission() throws {
        let decoder = JSONDecoder()
        let thought = try decoder.decode(ChatEvent.self,
            from: JSONSerialization.data(withJSONObject: object(count: 120)))
        let answer = try decoder.decode(ChatEvent.self,
            from: JSONSerialization.data(withJSONObject: object(kind: "answer", earlier: 17)))
        let rows = try [XCTUnwrap(thought.historySourceRow), XCTUnwrap(answer.historySourceRow)]
        let messages = try ChatHistoryRows.messages(rows, preserving: [])
        XCTAssertEqual(messages.count, 2, "A counter must not expand into synthetic source rows")
        XCTAssertTrue(ChatHistoryRows.activityTitle(messages[0]).contains("120 reasoning steps"),
                      "The standalone history row must retain the same logical count")
        XCTAssertFalse(ChatHistoryRows.activityTitle(messages[0]).contains("stored encrypted"),
                       "The standalone route has no encryption-provenance flag either")
        let doc = TranscriptDoc.build(messages, style: .init(bodySize: 13, designName: "System"),
                                      newMarker: nil,
                                      policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(doc.string.contains("120 reasoning steps"))
        XCTAssertTrue(doc.string.contains("17 earlier steps not shown"))
        XCTAssertTrue(doc.string.contains("Synthetic answer"))
        XCTAssertFalse(doc.string.contains("stored encrypted"), "Absent text carries no encryption provenance")
    }

    func testCountedPageRowRoundTripKeepsExplicitMetadata() throws {
        let value = try row(object(count: 120))
        let encoded = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(value)) as? [String: Any])
        XCTAssertEqual(encoded["stepCount"] as? Int, 120)
        let answer = try row(object(kind: "answer", earlier: 17))
        let encodedAnswer = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(answer)) as? [String: Any])
        XCTAssertEqual(encodedAnswer["earlierSteps"] as? Int, 17)
    }

    func testCountMetadataInvalidatesDocumentAndFragmentCaches() throws {
        let id = UUID()
        let first = try ChatHistoryRows.message(row(object(count: 120)), preserving: id)
        let second = try ChatHistoryRows.message(row(object(count: 121)), preserving: id)
        let style = TranscriptDoc.Style(bodySize: 13, designName: "System")
        XCTAssertNotEqual(TranscriptDoc.fragmentKey(first, style: style),
                          TranscriptDoc.fragmentKey(second, style: style))
        XCTAssertNotEqual(TranscriptDoc.docKey([first], style: style, newMarker: nil),
                          TranscriptDoc.docKey([second], style: style, newMarker: nil))
        let before = try ChatHistoryRows.message(row(object(kind: "answer", earlier: 17)), preserving: id)
        let after = try ChatHistoryRows.message(row(object(kind: "answer", earlier: 18)), preserving: id)
        XCTAssertNotEqual(TranscriptDoc.fragmentKey(before, style: style),
                          TranscriptDoc.fragmentKey(after, style: style))
        XCTAssertNotEqual(TranscriptDoc.docKey([before], style: style, newMarker: nil),
                          TranscriptDoc.docKey([after], style: style, newMarker: nil))
    }

    func testLegacyRowsKeepMissingMetadataAndSingleStepDefault() throws {
        let legacy = try row(object())
        let encoded = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(legacy)) as? [String: Any])
        XCTAssertNil(encoded["stepCount"])
        XCTAssertNil(encoded["earlierSteps"])
        let messages = try ChatHistoryRows.messages([legacy, row(object(kind: "answer"))], preserving: [])
        let doc = TranscriptDoc.build(messages, style: .init(bodySize: 13, designName: "System"), newMarker: nil,
                                      policy: .init(canRetry: false, expanded: [], expandedTools: []))
        XCTAssertTrue(doc.string.contains("1 reasoning step"))
        XCTAssertTrue(doc.string.contains("Synthetic answer"))
        XCTAssertFalse(doc.string.contains("earlier steps not shown"))
    }

    func testInactiveRecoveryCodecDoesNotLoseCountedDisplayMetadata() throws {
        let originals = try ChatHistoryRows.messages([
            row(object(count: 120)), row(object(kind: "answer", earlier: 17))
        ], preserving: [])
        for original in originals {
            let stored = try ChatRecoveryMessage(message: original)
            let bytes = try JSONEncoder().encode(stored)
            let decoded = try ChatRecoveryMessage.decode(
                SavedDeliveryJSON(data: bytes, limit: 1024 * 1024, numberDomain: .unsignedUInt64).root)
            XCTAssertEqual(try decoded.restoredMessage(), original,
                           "Inactive value codecs must preserve newly added display counts before any future adoption")
        }
    }
}
