import CollaborationSyncContract
import Foundation
import XCTest
@testable import CommandemMenuBar

final class CollaborationRecoveryTests: XCTestCase {
    func testFailureCannotBeBuriedByCompletedHistoryAndRowsAreBounded() throws {
        let snapshot = try fixture(operations: (0..<40).map { operation("op-\($0)", state: "done") }
            + [operation("failed", state: "failed"), operation("retry", state: "retry")])
        let presentation = CollaborationRecoveryPresentation(snapshot: snapshot)
        XCTAssertEqual(presentation.operationTotal, 42)
        XCTAssertEqual(presentation.operations.count, 30)
        XCTAssertEqual(Array(presentation.operations.prefix(2)).map(\.id), ["failed", "retry"])
    }

    func testRetainsRetryAndConflictEvidenceWithoutDecodingContent() throws {
        var retry = operation("retry", state: "retry")
        retry["next_attempt_at"] = "2026-10-03T12:00:00Z"
        retry["failure_code"] = "rate_limited"
        retry["body"] = "must never appear"
        retry["credential"] = "must never appear"
        let conflict: [String: Any] = [
            "id": "conflict-1", "binding_id": "binding-1", "kind": "note",
            "object_id": "note-1", "local_revision": "local-2", "remote_revision": "remote-2",
            "base_revision": "base-1", "state": "pending", "created_at": "2026-10-03T10:00:00Z",
            "remote_body": "must never appear",
        ]
        let snapshot = try fixture(operations: [retry], conflicts: [conflict])
        XCTAssertEqual(snapshot.operations.first?.nextAttemptAt, "2026-10-03T12:00:00Z")
        XCTAssertEqual(snapshot.operations.first?.failureCode, "rate_limited")
        XCTAssertEqual(snapshot.conflicts.first?.baseRevision, "base-1")
        XCTAssertEqual(snapshot.conflicts.first?.localRevision, "local-2")
        XCTAssertEqual(snapshot.conflicts.first?.remoteRevision, "remote-2")
        XCTAssertFalse(String(reflecting: snapshot).contains("must never appear"))
        XCTAssertTrue(CollaborationRecoveryPresentation.guidance("retry").contains("original durable delivery"))
    }

    func testUnknownStateNeverInfersSuccessOrRecoveryAndMissingEvidenceFails() throws {
        let snapshot = try fixture(operations: [operation("future", state: "new_state")])
        XCTAssertEqual(snapshot.operationCount, 1)
        XCTAssertTrue(CollaborationRecoveryPresentation.guidance("new_state").contains("not recognized"))
        XCTAssertFalse(CollaborationRecoveryPresentation.guidance("new_state").contains("completed"))
        var incomplete = operation("bad", state: "failed")
        incomplete.removeValue(forKey: "binding_id")
        XCTAssertThrowsError(try fixture(operations: [incomplete]))
        let duplicate = operation("duplicate", state: "retry")
        XCTAssertThrowsError(try fixture(operations: [duplicate, duplicate]))
        var invalid = operation("negative", state: "queued")
        invalid["attempts"] = -1
        XCTAssertThrowsError(try fixture(operations: [invalid]))
    }

    func testStableOrderingAndConflictBound() throws {
        let rows = [operation("b", state: "retry"), operation("a", state: "retry")]
        let conflicts = (0..<31).map { index -> [String: Any] in
            ["id": "c-\(index)", "binding_id": "binding-1", "kind": "note", "object_id": "n",
             "local_revision": "l", "remote_revision": "r", "state": "pending",
             "created_at": "2026-10-03T10:00:00Z"]
        }
        let left = CollaborationRecoveryPresentation(snapshot: try fixture(operations: rows, conflicts: conflicts))
        let right = CollaborationRecoveryPresentation(snapshot: try fixture(operations: rows.reversed(), conflicts: conflicts.reversed()))
        XCTAssertEqual(left.operations, right.operations)
        XCTAssertEqual(left.conflicts, right.conflicts)
        XCTAssertEqual(left.conflicts.count, 30)
        XCTAssertEqual(left.conflictTotal, 31)
    }

    private func operation(_ id: String, state: String) -> [String: Any] {
        ["id": id, "binding_id": "binding-1", "state": state, "attempts": 1,
         "updated_at": "2026-10-03T10:00:00Z"]
    }

    private func fixture(operations: [[String: Any]], conflicts: [[String: Any]] = []) throws -> CollaborationSyncSnapshot {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let data = try Data(contentsOf: root.appendingPathComponent("testdata/collaboration-sync-surface-v1.json"))
        var envelope = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        var snapshot = try XCTUnwrap(envelope["collaboration_sync"] as? [String: Any])
        snapshot["operations"] = operations
        snapshot["conflicts"] = conflicts
        envelope["collaboration_sync"] = snapshot
        let decoded = try CollaborationSyncEnvelope.decode(JSONSerialization.data(withJSONObject: envelope))
        return try XCTUnwrap(decoded.collaborationSync)
    }
}
