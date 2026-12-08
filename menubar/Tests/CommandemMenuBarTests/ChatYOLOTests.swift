import XCTest
@testable import CommandemMenuBar

/// Mission m-9f0d252a: the app's YOLO line matches what the Go gate parses,
/// and its text is the vocab's.
final class ChatYOLOTests: XCTestCase {
    func testOnLineCarriesAOneHourTabGrant() throws {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let data = ChatYOLO.line(on: true, expiry: .oneHour, id: "yolo-1", now: now)
        XCTAssertEqual(data.last, 0x0A)
        let obj = try XCTUnwrap(JSONSerialization.jsonObject(with: data.dropLast()) as? [String: Any])
        XCTAssertEqual(obj["type"] as? String, "yolo")
        XCTAssertEqual(obj["op"] as? String, "on")
        let grant = try XCTUnwrap(obj["grant"] as? [String: Any])
        XCTAssertEqual(grant["id"] as? String, "yolo-1")
        XCTAssertEqual(grant["scope"] as? String, "tab")
        let iso = ISO8601DateFormatter()
        XCTAssertEqual(grant["expires_at"] as? String, iso.string(from: now.addingTimeInterval(3600)))
    }

    func testUntilOffHasNoDeadlineAndOffHasNoGrant() throws {
        let on = try XCTUnwrap(JSONSerialization.jsonObject(with: ChatYOLO.line(on: true, expiry: .none, id: "y", now: Date()).dropLast()) as? [String: Any])
        XCTAssertNil((on["grant"] as? [String: Any])?["expires_at"])
        let off = try XCTUnwrap(JSONSerialization.jsonObject(with: ChatYOLO.line(on: false, expiry: .none, id: "", now: Date()).dropLast()) as? [String: Any])
        XCTAssertEqual(off["op"] as? String, "off")
        XCTAssertNil(off["grant"])
    }

    func testLabelsMatchVocab() throws {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("contract/vocab.json")
        let root = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        let vocab = try XCTUnwrap(root["yolo_labels"] as? [String: String])
        for (key, text) in ChatYOLO.labels {
            XCTAssertEqual(text, vocab[key], "yolo_labels.\(key) drifted from contract/vocab.json")
        }
    }

    // Fable on 15f2f4a20 (2): the row and the check never claim more than the gate.
    func testRowOnlyWhereTheGateAdmitsYOLO() {
        XCTAssertTrue(ChatYOLO.available(agent: "claude", mode: "bypassPermissions", autonomy: "full", unattended: false))
        XCTAssertFalse(ChatYOLO.available(agent: "claude", mode: "bypassPermissions", autonomy: "guarded", unattended: false))
        XCTAssertFalse(ChatYOLO.available(agent: "claude", mode: "acceptEdits", autonomy: "full", unattended: false))
        XCTAssertFalse(ChatYOLO.available(agent: "codex", mode: "bypassPermissions", autonomy: "full", unattended: false))
        XCTAssertFalse(ChatYOLO.available(agent: "claude", mode: "bypassPermissions", autonomy: "full", unattended: true))
    }

    func testEveryYOLONoticeButStartClearsTheCheck() {
        XCTAssertTrue(ChatYOLO.endsYOLO("YOLO is not available in this chat: it needs Custom auto with the approval gate."))
        XCTAssertTrue(ChatYOLO.endsYOLO("YOLO ended (expired). This tab is back to Custom auto."))
        XCTAssertTrue(ChatYOLO.endsYOLO("YOLO refused: it needs an interactive Custom auto tab"))
        XCTAssertFalse(ChatYOLO.endsYOLO("YOLO is on for this tab until 3:00 PM."))
        XCTAssertFalse(ChatYOLO.endsYOLO("Provider launch selected mode"))
    }
}
