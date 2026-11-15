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
}
