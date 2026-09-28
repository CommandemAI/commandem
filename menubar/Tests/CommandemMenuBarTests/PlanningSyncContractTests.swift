import Foundation
import XCTest
import PlanningSyncContract

final class PlanningSyncContractTests: XCTestCase {
    func testFixtureDecodesAllSevenProviderNeutralSurfaces() throws {
        let envelope = try PlanningSyncEnvelope.decode(fixture())
        let snapshot = try XCTUnwrap(envelope.planningSync)
        XCTAssertEqual(snapshot.availability.map(\.action), PlanningSyncAction.runtimeCases)
        XCTAssertEqual(snapshot.bindings.first?.binding.connection.profile, "release")
        XCTAssertEqual(snapshot.previews.first?.writes.first?.localField, "status")
        XCTAssertEqual(snapshot.operations.map(\.action), [.apply, .pull])
        XCTAssertEqual(snapshot.health.first?.state, "attention")
        XCTAssertEqual(snapshot.conflicts.first?.field, "status")
        XCTAssertEqual(snapshot.receipts.first?.remoteRevision, "remote-17")

        let summary = PlanningSyncSummary(snapshot: snapshot)
        XCTAssertEqual(summary.state, .attention)
        XCTAssertEqual(summary.bindingCount, 1)
        XCTAssertEqual(summary.previewCount, 1)
        XCTAssertEqual(summary.applyCount, 1)
        XCTAssertEqual(summary.pullCount, 1)
        XCTAssertEqual(summary.conflictCount, 1)
        XCTAssertEqual(summary.receiptCount, 1)
    }

    func testDecoderRejectsFutureSchemaUnknownActionAndMissingPayload() throws {
        var root = try object()
        root["schema_version"] = 2
        XCTAssertThrowsError(try PlanningSyncEnvelope.decode(data(root))) {
            XCTAssertEqual($0 as? PlanningSyncContractError, .unsupportedSchema(2))
        }

        root = try object()
        root["action"] = "fixture-provider-special"
        XCTAssertThrowsError(try PlanningSyncEnvelope.decode(data(root)))

        root = try object()
        root["action"] = "preview"
        root.removeValue(forKey: "planning_sync")
        XCTAssertThrowsError(try PlanningSyncEnvelope.decode(data(root))) {
            XCTAssertEqual($0 as? PlanningSyncContractError, .missingPayload("preview"))
        }
    }

    func testSnapshotRejectsMissingOrDuplicateAvailabilityAndMissingArrays() throws {
        var root = try object()
        var snapshot = try XCTUnwrap(root["planning_sync"] as? [String: Any])
        var availability = try XCTUnwrap(snapshot["availability"] as? [[String: Any]])
        availability.removeLast()
        snapshot["availability"] = availability
        root["planning_sync"] = snapshot
        XCTAssertThrowsError(try PlanningSyncEnvelope.decode(data(root))) {
            XCTAssertEqual($0 as? PlanningSyncContractError, .incompleteAvailability([.receipts]))
        }

        root = try object()
        snapshot = try XCTUnwrap(root["planning_sync"] as? [String: Any])
        availability = try XCTUnwrap(snapshot["availability"] as? [[String: Any]])
        availability.append(availability[0])
        snapshot["availability"] = availability
        root["planning_sync"] = snapshot
        XCTAssertThrowsError(try PlanningSyncEnvelope.decode(data(root))) {
            XCTAssertEqual($0 as? PlanningSyncContractError, .duplicateAvailability(.bindings))
        }

        root = try object()
        snapshot = try XCTUnwrap(root["planning_sync"] as? [String: Any])
        snapshot.removeValue(forKey: "receipts")
        root["planning_sync"] = snapshot
        XCTAssertThrowsError(try PlanningSyncEnvelope.decode(data(root)))
    }

    func testAdditiveFieldsRemainForwardCompatible() throws {
        var root = try object()
        root["future_envelope_field"] = ["safe": true]
        var snapshot = try XCTUnwrap(root["planning_sync"] as? [String: Any])
        snapshot["future_snapshot_field"] = "ignored"
        root["planning_sync"] = snapshot
        XCTAssertNoThrow(try PlanningSyncEnvelope.decode(data(root)))
    }

    private func fixture() throws -> Data {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        return try Data(contentsOf: url.appendingPathComponent("testdata/planning-sync-surface-v1.json"))
    }

    private func object() throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: fixture()) as? [String: Any])
    }

    private func data(_ object: [String: Any]) throws -> Data {
        try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys])
    }
}
