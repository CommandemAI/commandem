import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

final class AnnounceDeliveryTraceStoreTests: XCTestCase {
    private func directory() throws -> URL {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("trace-control-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        return root
    }
    private func observation(_ store: AnnounceDeliveryTraceStore, id: String) throws -> AnnounceDeliveryObservation.Bound {
        let selected = try XCTUnwrap(AnnounceDeliveryObservation(id: id,
            lane: "codex@11111111-1111-4111-8111-111111111111", store: store))
        return selected.bound(bubbleID: UUID(), generation: 7, acknowledgement: .codexSteer)
    }
    func testFailedObservationCannotBecomeProviderNotConfirmed() throws {
        let root = try directory()
        defer { try? FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: root.path)
                try? FileManager.default.removeItem(at: root) }
        let store = AnnounceDeliveryTraceStore(directory: root, now: { Date(timeIntervalSince1970: 1000) })
        let bound = try observation(store, id: "failed-write")
        bound.record(.writeStarted); bound.record(.bytesWritten)
        XCTAssertNoThrow(try store.flushForTesting())
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: root.path)
        bound.record(.providerAcknowledged, acknowledgement: .codexSteer)
        XCTAssertThrowsError(try store.flushForTesting())
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: root.path)
        bound.record(.retired, reason: .confirmationDeadline)
        // Read the persisted result directly: flushing is intentionally not
        // allowed to clear an observer failure in the production lifetime.
        _ = try? store.flushForTesting()
        let trace = try JSONDecoder().decode(AnnounceDeliveryTraceStore.Record.self,
            from: Data(contentsOf: root.appendingPathComponent("failed-write.json")))
        let events = try XCTUnwrap(trace.receivers.first).stages
        XCTAssertTrue(events.contains { $0.reason?.rawValue == "observer_failed" },
                      "Lost ACK evidence must surface as an observer failure, not a provider failure")
        XCTAssertFalse(events.contains { $0.stage == .providerAcknowledged })
        XCTAssertFalse(events.contains { $0.reason == .confirmationDeadline })
    }
    func testDeliveryVocabularyMatchesSharedContract() throws {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("contract/vocab.json")
        let fixture = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        let actual = [
            "announce_delivery_stages": AnnounceDeliveryTraceStore.Stage.allCases.map(\.rawValue),
            "announce_acknowledgements": AnnounceDeliveryTraceStore.Acknowledgement.allCases.map(\.rawValue),
            "announce_observation_reasons": AnnounceDeliveryTraceStore.Reason.allCases.map(\.rawValue)
        ]
        for (key, values) in actual {
            let expected = try XCTUnwrap(fixture[key] as? [String])
            XCTAssertEqual(values.sorted(), expected.sorted(), "Swift/Go delivery vocabulary drift: " + key)
        }
    }
    func testHealthyObservationRetainsExactAck() throws {
        let root = try directory(); defer { try? FileManager.default.removeItem(at: root) }
        let store = AnnounceDeliveryTraceStore(directory: root)
        let bound = try observation(store, id: "healthy")
        bound.record(.writeStarted); bound.record(.bytesWritten)
        bound.record(.providerAcknowledged, acknowledgement: .codexSteer)
        let trace = try XCTUnwrap(store.snapshotForTesting(id: "healthy"))
        XCTAssertEqual(trace.receivers.first?.stages.filter { $0.stage == .providerAcknowledged }.count, 1)
    }
    func testRecoveryEpisodeIDsMatchTheReaderContract() throws {
        for (episode, valid) in [("pvr-1234567890abcdef12345678", true), ("pvr-short", false)] {
            let root = try directory(); defer { try? FileManager.default.removeItem(at: root) }
            let store = AnnounceDeliveryTraceStore(directory: root)
            let bound = try observation(store, id: "episode")
            try store.flushForTesting()
            bound.record(.privacyRefused, reason: .privacyRefused, episodeID: episode)
            if valid { XCTAssertNoThrow(try store.flushForTesting()) }
            else { XCTAssertThrowsError(try store.flushForTesting(), "Swift must refuse an id the Go reader rejects") }
        }
    }
    // Idle (non-steer) named note: no codex binding, so no ACK path exists.
    private func idleStages(_ id: String, store: AnnounceDeliveryTraceStore) throws -> AnnounceDeliveryTraceStore.Receiver {
        let observation = try XCTUnwrap(AnnounceDeliveryObservation(id: id,
            lane: "claude@22222222-2222-4222-8222-222222222222", store: store))
        observation.record(.writeStarted); observation.record(.bytesWritten)
        let trace = try XCTUnwrap(store.snapshotForTesting(id: id))
        return try XCTUnwrap(trace.receivers.first)
    }
    func testIdleNoteRecordsLaneSelectedThenBytesWrittenInOrder() throws {
        let root = try directory(); defer { try? FileManager.default.removeItem(at: root) }
        let store = AnnounceDeliveryTraceStore(directory: root, now: { Date(timeIntervalSince1970: 2000) })
        let receiver = try idleStages("idle-order", store: store)
        let order = receiver.stages.map(\.stage)
        let selected = try XCTUnwrap(order.firstIndex(of: .laneSelected))
        let written = try XCTUnwrap(order.firstIndex(of: .bytesWritten))
        XCTAssertLessThan(selected, written, "lane_selected must precede bytes_written")
        XCTAssertEqual(order, [.laneSelected, .writeStarted, .bytesWritten])
    }
    func testNoProviderAckIsNeitherLostTurnNorReplayCandidate() throws {
        let root = try directory(); defer { try? FileManager.default.removeItem(at: root) }
        let store = AnnounceDeliveryTraceStore(directory: root, now: { Date(timeIntervalSince1970: 2000) })
        let receiver = try idleStages("idle-no-ack", store: store)
        let stages = Set(receiver.stages.map(\.stage))
        // The store has no lost-turn or replay field: the only observable
        // classification is a retirement or refusal stage, and a provider ACK.
        XCTAssertFalse(stages.contains(.providerAcknowledged))
        XCTAssertEqual(receiver.acknowledgement, .unknown)
        XCTAssertFalse(stages.contains(.retired), "no ACK alone must not retire or fail the note")
        XCTAssertFalse(stages.contains(.privacyRefused))
        XCTAssertTrue(receiver.stages.allSatisfy { $0.reason == nil },
                      "no failure reason (write_failed, confirmation_deadline, ...) may be set without evidence")
        // Still active (not completed), so it is neither archived nor rotated as done.
        let record = try XCTUnwrap(store.snapshotForTesting(id: "idle-no-ack"))
        XCTAssertEqual(record.overflow_count, 0)
        XCTAssertEqual(record.confirmation_deadline.isEmpty, false)
    }
    /// An ACK from a later generation of the same lane and bubble must not
    /// certify the note bound at generation 7, nor attach to another note.
    func testLaterGenerationAckCannotCertifyEarlierBindingOrOtherNote() throws {
        let root = try directory(); defer { try? FileManager.default.removeItem(at: root) }
        let store = AnnounceDeliveryTraceStore(directory: root)
        let lane = "codex@11111111-1111-4111-8111-111111111111"
        let bubble = UUID()
        let note = try XCTUnwrap(AnnounceDeliveryObservation(id: "gen-seven", lane: lane, store: store))
        let seven = note.bound(bubbleID: bubble, generation: 7, acknowledgement: .codexSteer)
        seven.record(.writeStarted); seven.record(.bytesWritten)
        XCTAssertNoThrow(try store.flushForTesting())
        let eight = note.bound(bubbleID: bubble, generation: 8, acknowledgement: .codexSteer)
        eight.record(.providerAcknowledged, acknowledgement: .codexSteer)
        XCTAssertThrowsError(try store.flushForTesting()) { error in
            XCTAssertEqual(error as? AnnounceDeliveryTraceStore.Refusal, .rebind)
        }
        let trace = try JSONDecoder().decode(AnnounceDeliveryTraceStore.Record.self,
            from: Data(contentsOf: root.appendingPathComponent("gen-seven.json")))
        let receiver = try XCTUnwrap(trace.receivers.first)
        XCTAssertEqual(receiver.generation, 7)
        XCTAssertEqual(receiver.bubble_id, bubble)
        XCTAssertFalse(receiver.stages.contains { $0.stage == .providerAcknowledged },
                       "A generation 8 ACK must not certify the generation 7 note")
        XCTAssertFalse(FileManager.default.fileExists(atPath: root.appendingPathComponent("other-note.json").path))
        let other = try XCTUnwrap(AnnounceDeliveryObservation(id: "other-note", lane: lane, store: store))
        other.record(.bytesWritten)
        _ = try? store.flushForTesting()
        let otherTrace = try? JSONDecoder().decode(AnnounceDeliveryTraceStore.Record.self,
            from: Data(contentsOf: root.appendingPathComponent("other-note.json")))
        XCTAssertFalse(otherTrace?.receivers.contains { r in r.stages.contains { $0.stage == .providerAcknowledged } } ?? false,
                       "A stray ACK must not attach to a different note")
    }
}
