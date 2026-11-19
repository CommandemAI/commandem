import XCTest
@testable import CommandemMenuBar

/// Owner report 2026-11-18: after a reload every loaded Codex message showed
/// the reload time. A history row shows its event's own time, and a row with no
/// time shows none, never now.
@MainActor
final class ChatHistoryTimestampTests: XCTestCase {
    private func row(_ ts: String?) throws -> HistoryPageWire.Row {
        var object: [String: Any] = ["event": "message", "role": "assistant", "text": "an old answer",
            "historical": true, "source_id": "source-1", "record_revision": "rev-1"]
        if let ts { object["ts"] = ts }
        return try JSONDecoder().decode(HistoryPageWire.Row.self, from: JSONSerialization.data(withJSONObject: object))
    }

    func testAHistoryRowKeepsItsOwnEventTime() throws {
        let message = try ChatHistoryRows.message(row("2026-11-10T09:15:00.250Z"), preserving: nil)
        let expected = ISO8601DateFormatter().date(from: "2026-11-10T09:15:00Z")!
        XCTAssertEqual(message.timestamp.timeIntervalSince1970, expected.timeIntervalSince1970, accuracy: 1)
        XCTAssertFalse(ChatMessageRow.chatTimestamp(message.timestamp).isEmpty)
    }

    func testAHistoryRowWithNoTimeShowsNoneNotTheLoadTime() throws {
        for ts in [nil, "", "not a time"] {
            let message = try ChatHistoryRows.message(row(ts), preserving: nil)
            XCTAssertLessThan(message.timestamp.timeIntervalSinceNow, -86400 * 365,
                              "an untimed row must not be stamped with the load time (ts \(String(describing: ts)))")
            XCTAssertEqual(ChatMessageRow.chatTimestamp(message.timestamp), "", "no time is shown for an untimed row")
        }
    }

    func testALiveEventWithNoTimeStillUsesNow() {
        XCTAssertLessThan(abs(parseEventTS(nil).timeIntervalSinceNow), 5, "live events keep their arrival time")
    }
}
