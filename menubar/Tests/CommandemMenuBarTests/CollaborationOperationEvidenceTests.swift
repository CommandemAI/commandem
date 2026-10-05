import CollaborationSyncContract
import Foundation
import XCTest
@testable import CommandemMenuBar

final class CollaborationOperationEvidenceTests: XCTestCase {
    func testExactSourceAndCurrentBindingTupleSurviveWithoutSensitiveExtras() throws {
        var row = operation()
        row["body"] = "sensitive-marker"
        row["source"] = source().merging(["body": "sensitive-marker"], uniquingKeysWith: { _, new in new })
        var record = binding()
        record["credential_ref"] = "sensitive-marker"
        let snapshot = try fixture(operation: row, bindings: [["binding": record]])
        let evidence = inspect(snapshot)
        for expected in ["Operation: op-1", "Binding: b-1", "Source ID: comment-1",
            "Source revision: revision-2", "Target kind: mission", "Target project: project-1",
            "Target object: m-exact", "Current account: account-1", "Current Profile: profile-1",
            "Current container: container-1", "Current authority: local_primary",
            "Recorded remote ID: remote-1", "Recorded remote revision: remote-revision-2"] {
            XCTAssertTrue(evidence.text.contains(expected), expected)
        }
        XCTAssertTrue(evidence.text.contains("Stored review digest: sha256:"))
        XCTAssertTrue(evidence.text.contains("not an authorization check"))
        XCTAssertFalse(String(reflecting: snapshot).contains("sensitive-marker"))
        XCTAssertFalse(evidence.bounded)
    }

    func testLegacyAndIncompatibleOptionalMetadataStayUnknownWithoutBlankingCatalog() throws {
        let minimal: [String: Any] = ["id": "op-old", "binding_id": "b-old", "state": "retry",
            "attempts": 1, "updated_at": "2026-10-04T12:00:00Z"]
        let old = try fixture(operation: minimal, bindings: [[:]])
        XCTAssertEqual(old.bindingCount, 1)
        XCTAssertTrue(inspect(old).text.contains("Source revision: \(CollaborationOperationEvidence.unknown)"))
        XCTAssertTrue(inspect(old).text.contains("Current account: \(CollaborationOperationEvidence.unknown)"))
        var incompatible = minimal
        incompatible["source"] = ["target": 4]
        incompatible["action"] = 9
        let future = try fixture(operation: incompatible, bindings: [["binding": ["id": "b-old", "connection": false]]])
        XCTAssertEqual(future.operations.count, 1)
        XCTAssertTrue(inspect(future).text.contains("Action: \(CollaborationOperationEvidence.unknown)"))
    }

    func testWrongDuplicateAndCrossProjectBindingsNeverBorrowDestination() throws {
        for records in [
            [["binding": binding(id: "b-other")]],
            [["binding": binding()], ["binding": binding()]],
            [["binding": binding(project: "project-other")]],
            [],
        ] {
            let evidence = inspect(try fixture(operation: operation(), bindings: records))
            XCTAssertTrue(evidence.text.contains("Destination identity is unknown"))
            XCTAssertTrue(evidence.text.contains("Current account: \(CollaborationOperationEvidence.unknown)"))
            XCTAssertFalse(evidence.text.contains("Current account: account-1"))
        }
    }

    func testCapturedInspectionDoesNotChangeWhenCatalogBindingChanges() throws {
        let first = try fixture(operation: operation(), bindings: [["binding": binding()]])
        let captured = inspect(first)
        var changed = binding()
        changed["connection"] = ["provider": "local_markdown", "account": "account-new", "profile": "profile-new"]
        let newer = try fixture(operation: operation(), bindings: [["binding": changed]])
        XCTAssertTrue(inspect(newer).text.contains("Current account: account-new"))
        XCTAssertTrue(captured.text.contains("Current account: account-1"))
        XCTAssertFalse(captured.text.contains("account-new"))
    }

    func testPartlyIncompatibleDuplicateBindingCannotDisappearFromExactJoin() throws {
        let records: [[String: Any]] = [["binding": binding()],
            ["binding": ["id": "b-1", "connection": false]]]
        let snapshot = try fixture(operation: operation(), bindings: records)
        XCTAssertEqual(snapshot.bindings.compactMap(\.binding).compactMap(\.id), ["b-1", "b-1"])
        let evidence = inspect(snapshot)
        XCTAssertTrue(evidence.text.contains("Ambiguous binding identity"))
        XCTAssertTrue(evidence.text.contains("Current account: \(CollaborationOperationEvidence.unknown)"))
        XCTAssertFalse(evidence.text.contains("Current container: container-1"))
    }

    func testIncompatibleSourceFieldsCannotEraseReadableProjectMismatch() throws {
        let sources: [[String: Any]] = [
            ["revision": false, "target": ["project_id": "project-other"]],
            ["target": ["kind": false, "project_id": "project-other"]],
        ]
        for partialSource in sources {
            var row = operation()
            row["source"] = partialSource
            let snapshot = try fixture(operation: row, bindings: [["binding": binding()]])
            XCTAssertEqual(snapshot.operations[0].source?.target?.projectID, "project-other")
            let evidence = inspect(snapshot)
            XCTAssertTrue(evidence.text.contains("Binding project does not match the source target"))
            XCTAssertTrue(evidence.text.contains("Current account: \(CollaborationOperationEvidence.unknown)"))
            XCTAssertFalse(evidence.text.contains("Current container: container-1"))
        }
    }

    func testBoundsHandleLargeCombiningScalarAndExplainUnknownState() throws {
        var row = operation()
        row["state"] = "future_state"
        row["remote_id"] = "a" + String(repeating: "\u{301}", count: 40000)
        let evidence = inspect(try fixture(operation: row, bindings: [["binding": binding()]]))
        XCTAssertTrue(evidence.bounded)
        XCTAssertLessThanOrEqual(evidence.text.utf8.count, CollaborationOperationEvidence.documentByteLimit)
        XCTAssertTrue(evidence.text.contains("Unrecognized state"))
        XCTAssertFalse(evidence.text.contains("�"))
    }

    func testControlCharactersCannotForgeAnEvidenceField() throws {
        for separator in ["\n", "\r", "\u{2028}", "\u{2029}", "\u{202e}", "\u{2066}"] {
            var row = operation()
            row["remote_id"] = "remote\(separator)Current account: forged"
            let snapshot = try fixture(operation: row, bindings: [["binding": binding()]])
            XCTAssertEqual(snapshot.operations[0].remoteID, "remote\(separator)Current account: forged")
            let text = inspect(snapshot).text
            XCTAssertFalse(text.contains("\(separator)Current account: forged"))
            XCTAssertTrue(text.contains("\nCurrent account: account-1"))
        }
    }

    func testWholeDocumentLimitDiscriminatesFromPerFieldLimit() throws {
        let long = String(repeating: "x", count: 2000)
        var row = operation()
        for key in ["action", "updated_at", "failure_code", "next_attempt_at", "preview_digest", "review_digest", "remote_id", "remote_revision"] {
            row[key] = long
        }
        row["source"] = ["kind": long, "id": long, "revision": long, "visibility": long,
            "target": ["kind": long, "project_id": long, "object_id": long]]
        let record: [String: Any] = ["id": "b-1", "local_project_id": long,
            "remote_container": long, "direction": long, "authority": long,
            "connection": ["provider": long, "account": long, "profile": long]]
        let evidence = inspect(try fixture(operation: row, bindings: [["binding": record]]))
        // Every individual value fits, so only the whole-document cap can
        // discriminate this case. Removing that cap must make this test red.
        XCTAssertLessThan(long.utf8.count, CollaborationOperationEvidence.fieldByteLimit)
        XCTAssertTrue(evidence.bounded)
        XCTAssertLessThanOrEqual(evidence.text.utf8.count, CollaborationOperationEvidence.documentByteLimit)
    }

    private func inspect(_ snapshot: CollaborationSyncSnapshot) -> CollaborationOperationEvidence {
        CollaborationOperationEvidence(operation: snapshot.operations[0], bindings: snapshot.bindings)
    }

    private func source() -> [String: Any] {
        ["kind": "comment", "id": "comment-1", "revision": "revision-2", "visibility": "project",
         "target": ["kind": "mission", "project_id": "project-1", "object_id": "m-exact", "display_path": "sensitive-marker"]]
    }

    private func operation() -> [String: Any] {
        ["id": "op-1", "binding_id": "b-1", "state": "retry", "attempts": 2,
         "updated_at": "2026-10-04T12:00:00Z", "source": source(), "action": "create",
         "preview_digest": "sha256:" + String(repeating: "1", count: 64),
         "review_digest": "sha256:" + String(repeating: "2", count: 64),
         "remote_id": "remote-1", "remote_revision": "remote-revision-2"]
    }

    private func binding(id: String = "b-1", project: String = "project-1") -> [String: Any] {
        ["id": id, "local_project_id": project, "remote_container": "container-1",
         "direction": "bidirectional", "authority": "local_primary",
         "connection": ["provider": "local_markdown", "account": "account-1", "profile": "profile-1", "endpoint": "sensitive-marker"]]
    }

    private func fixture(operation: [String: Any], bindings: [[String: Any]]) throws -> CollaborationSyncSnapshot {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let data = try Data(contentsOf: root.appendingPathComponent("testdata/collaboration-sync-surface-v1.json"))
        var envelope = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        var snapshot = try XCTUnwrap(envelope["collaboration_sync"] as? [String: Any])
        snapshot["operations"] = [operation]
        snapshot["bindings"] = bindings
        envelope["collaboration_sync"] = snapshot
        return try XCTUnwrap(CollaborationSyncEnvelope.decode(JSONSerialization.data(withJSONObject: envelope)).collaborationSync)
    }
}
