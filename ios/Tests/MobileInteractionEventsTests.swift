import XCTest
@testable import Commandem

final class MobileInteractionEventsTests: XCTestCase {
    func testJournalOrdersByObservationAndNeverSerializesContent() async throws {
        let directory = FileManager.default.temporaryDirectory
            .appendingPathComponent("commandem-mobile-events-\(UUID().uuidString)")
        let path = directory.appendingPathComponent("events.jsonl")
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let recorder = MobileInteractionRecorder(path: path, deviceID: "ios-device-test", now: { now })
        let lifecycle = MobileInteractionRecorder.lifecycle(
            "mobile", id: "chat-secret message", sessionID: "session-1",
            turnID: "turn-1", at: now)

        await recorder.record(lifecycle, stage: "chat_stream_finished", outcome: "failed",
                              failureClass: "transport", reason: "SECRET payload",
                              at: now.addingTimeInterval(2))
        await recorder.record(lifecycle, stage: "chat_send_started",
                              at: now.addingTimeInterval(1))

        let events = await recorder.pending()
        XCTAssertEqual(events.map(\.stage), ["chat_send_started", "chat_stream_finished"])
        XCTAssertEqual(Set(events.map(\.eventID)).count, 1)
        XCTAssertEqual(events.map(\.turnID), ["turn-1", "turn-1"])
        let raw = try String(contentsOf: path, encoding: .utf8)
        XCTAssertFalse(raw.contains("secret message"))
        XCTAssertFalse(raw.contains("SECRET payload"))
        XCTAssertTrue(raw.contains("content-free"))
        XCTAssertEqual((try FileManager.default.attributesOfItem(atPath: path.path)[.posixPermissions] as? NSNumber)?.intValue,
                       0o600)
    }

    func testJournalBoundsRowsExpiresOldEventsAndPreservesCorruption() async throws {
        let directory = FileManager.default.temporaryDirectory
            .appendingPathComponent("commandem-mobile-bounds-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        let path = directory.appendingPathComponent("events.jsonl")
        try Data("{broken\n".utf8).write(to: path)
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let recorder = MobileInteractionRecorder(path: path, deviceID: "ios-device-test", now: { now })
        let expired = MobileInteractionRecorder.lifecycle(
            "mobile", id: "expired", at: now.addingTimeInterval(-MobileInteractionRecorder.retention - 1))
        await recorder.record(expired, stage: "pair_requested",
                              at: now.addingTimeInterval(-MobileInteractionRecorder.retention - 1))
        let current = MobileInteractionRecorder.lifecycle("mobile", id: "current", at: now)
        await recorder.record(current, stage: "pair_finished", outcome: "success", at: now)
        XCTAssertTrue(try String(contentsOf: path, encoding: .utf8).contains("{broken"))

        var seeded = Data()
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        for index in 0..<MobileInteractionRecorder.maxRows {
            let event = MobileInteractionEvent(eventID: "row-\(index)", family: "mobile",
                                               stage: "pair_finished", outcome: "success",
                                               observedAt: now, deviceID: "ios-device-test")
            seeded.append(try encoder.encode(event))
            seeded.append(0x0a)
        }
        try seeded.write(to: path)
        let final = MobileInteractionRecorder.lifecycle("mobile", id: "row-final", at: now)
        await recorder.record(final, stage: "pair_finished", outcome: "success", at: now)

        let events = await recorder.pending(limit: MobileInteractionRecorder.maxRows)
        XCTAssertEqual(events.count, MobileInteractionRecorder.maxUploadRows)
        XCTAssertFalse(events.contains(where: { $0.eventID == "expired" }))
        let raw = try String(contentsOf: path, encoding: .utf8)
        XCTAssertEqual(raw.split(separator: "\n").count, MobileInteractionRecorder.maxRows)
        XCTAssertLessThanOrEqual(raw.utf8.count, MobileInteractionRecorder.maxBytes)
    }

    func testFailureClassificationIsCategorical() {
        XCTAssertEqual(MobileInteractionRecorder.failureClass(URLError(.timedOut)), "timeout")
        XCTAssertEqual(MobileInteractionRecorder.failureClass(APIError.status(401)), "authentication")
        XCTAssertEqual(MobileInteractionRecorder.failureClass(APIError.message("SECRET server response")),
                       "response_invalid")
    }
}
