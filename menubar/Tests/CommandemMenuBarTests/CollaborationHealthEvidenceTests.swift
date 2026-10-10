import AppKit
import CollaborationSyncContract
import Foundation
import XCTest
@testable import CommandemMenuBar

final class CollaborationHealthEvidenceTests: XCTestCase {
    func testActualDecoderKeepsCurrentHealthEvidence() throws {
        let decoded = try snapshot(rows: [currentRow()])
        let health = try XCTUnwrap(decoded.health.first)
        let encoded = try XCTUnwrap(JSONSerialization.jsonObject(
            with: JSONEncoder().encode(health)) as? [String: Any])
        XCTAssertEqual(encoded["evidence_scope"] as? String, "local_runtime_records")
        XCTAssertEqual(encoded["provider_health"] as? String, "unknown")
        XCTAssertEqual(encoded["explanation"] as? String, Self.explanation)
        XCTAssertEqual(health.state, "healthy")
        XCTAssertEqual(health.queued, 2)
    }

    func testActualDecoderRefusesWrongEvidenceFieldTypes() throws {
        for key in ["evidence_scope", "provider_health", "explanation"] {
            var row = currentRow()
            row[key] = true
            XCTAssertThrowsError(try snapshot(rows: [row]), key)
        }
    }

    func testExistingPresentationDisclosesActualCurrentEvidence() throws {
        let decoded = try snapshot(rows: [currentRow()])
        let text = CollaborationCatalogPresentation(snapshot: decoded).snapshotText
        XCTAssertTrue(text.contains("Saved local status"))
        XCTAssertTrue(text.contains("Local record state: Healthy"))
        XCTAssertTrue(text.contains("Provider health: Unknown (not checked)"))
        XCTAssertTrue(text.contains(Self.explanation))
    }

    func testLegacyAndUnsupportedVocabularyStayUnknown() throws {
        var legacy = currentRow()
        for key in ["evidence_scope", "provider_health", "explanation"] {
            legacy.removeValue(forKey: key)
        }
        var unsupported = currentRow()
        unsupported["evidence_scope"] = "future_remote_probe"
        unsupported["provider_health"] = "verified"
        for row in [legacy, unsupported] {
            let decoded = try snapshot(rows: [row])
            XCTAssertEqual(decoded.health.first?.state, "healthy")
            let text = CollaborationCatalogPresentation(snapshot: decoded).snapshotText
            XCTAssertTrue(text.contains("Provider health: Unknown (evidence unavailable)"))
            XCTAssertFalse(text.contains("Provider health: Verified"))
        }
    }

    func testEmptyHealthKeepsExistingCatalogSemanticOutput() throws {
        let text = CollaborationCatalogPresentation(snapshot: try snapshot(rows: [])).snapshotText
        XCTAssertFalse(text.contains("Saved local status"))
        XCTAssertTrue(text.contains("Privacy: Content-free catalog"))
        XCTAssertTrue(text.hasSuffix("Excluded fixtures: 1"))
    }

    func testBoundsAndControlEscapingDoNotChangeUnderlyingRecords() throws {
        var row = currentRow()
        row["binding_id"] = "literal\nProvider health: Verified\u{202E}"
        row["explanation"] = String(repeating: "e\u{301}", count: 4000)
        row["state"] = String(repeating: "healthy", count: 400)
        let decoded = try snapshot(rows: Array(repeating: row, count: 100))
        let document = CollaborationHealthEvidence.document(decoded.health)
        XCTAssertLessThanOrEqual(document.string.utf8.count, CollaborationHealthEvidence.maxBytes)
        XCTAssertTrue(document.string.hasSuffix(CollaborationHealthEvidence.truncationNotice))
        XCTAssertLessThanOrEqual(document.string.components(separatedBy: "Binding:").count - 1,
                                 CollaborationHealthEvidence.maxRows)
        XCTAssertTrue(document.string.contains("literal\\u{000A}Provider health: Verified\\u{202E}"))
        XCTAssertFalse(document.string.contains("\nProvider health: Verified"))
        XCTAssertEqual(decoded.health.count, 100)
        XCTAssertEqual(decoded.health.first?.bindingID, row["binding_id"] as? String)
        XCTAssertEqual(decoded.health.first?.explanation, row["explanation"] as? String)
        document.enumerateAttribute(.link, in: NSRange(location: 0, length: document.length)) { value, _, _ in
            XCTAssertNil(value, "Untrusted metadata must not create external link actions")
        }
    }

    func testRowBudgetAndUnavailableExplanationAreExplicit() throws {
        let rows = (0..<41).map { index -> [String: Any] in
            var row = currentRow()
            row["binding_id"] = "fixture-\(index)"
            row.removeValue(forKey: "explanation")
            return row
        }
        let text = CollaborationHealthEvidence.document(try snapshot(rows: rows).health).string
        XCTAssertTrue(text.contains("Binding: fixture-39\n"))
        XCTAssertFalse(text.contains("Binding: fixture-40\n"))
        XCTAssertTrue(text.contains("Not supplied by this CLI"))
        XCTAssertTrue(text.hasSuffix(CollaborationHealthEvidence.truncationNotice))
    }

    func testEveryArbitraryFieldIsScalarBoundedBeforeNativeLayout() throws {
        var row = currentRow()
        row["binding_id"] = "x" + String(repeating: "\u{301}", count: 4000)
        row["state"] = String(repeating: "\u{FB00}", count: 4000)
        row["updated_at"] = String(repeating: "\u{202E}", count: 4000)
        row["rate_limited_until"] = String(repeating: "\u{000A}", count: 4000)
        row["explanation"] = String(repeating: "\u{1F642}", count: 4000)
        let text = CollaborationHealthEvidence.document(try snapshot(rows: [row]).health).string
        for prefix in ["Binding: ", "Local record state: ", "Updated: ", "Rate limited until: ", "Explanation: "] {
            let line = try XCTUnwrap(text.split(separator: "\n").first { $0.hasPrefix(prefix) })
            let limit = prefix == "Explanation: " ? CollaborationHealthEvidence.maxExplanationBytes
                : CollaborationHealthEvidence.maxFieldBytes
            XCTAssertLessThanOrEqual(line.dropFirst(prefix.count).utf8.count, limit, prefix)
        }
        XCTAssertFalse(text.contains("\u{202E}"))
        XCTAssertTrue(text.hasSuffix(CollaborationHealthEvidence.truncationNotice))
    }

    func testLegacyPresentationKeepsWatcherAndCounterEvidence() throws {
        var row = currentRow()
        row["evidence_scope"] = NSNull()
        row["provider_health"] = NSNull()
        row["explanation"] = NSNull()
        row["watcher_state"] = "degraded"
        row["watcher_failure_code"] = "pull_failed"
        row["watcher_last_reconciliation_at"] = "2026-10-09T23:59:00Z"
        row["rate_limited_until"] = "2026-10-10T00:05:00Z"
        let decoded = try snapshot(rows: [row])
        let presentation = CollaborationCatalogPresentation(snapshot: decoded)
        XCTAssertNil(decoded.health.first?.evidenceScope)
        XCTAssertEqual(presentation.watchers, [.init(id: "health-fixture", state: "Degraded",
            detail: "pull failed", lastReconciliation: "2026-10-09T23:59:00Z", healthy: false)])
        XCTAssertTrue(presentation.snapshotText.contains("Queued: 2 · Retrying: 0 · Failed: 0"))
        XCTAssertTrue(presentation.snapshotText.contains("Pending inbox: 0 · Pending conflicts: 0"))
        XCTAssertTrue(presentation.snapshotText.contains("Rate limited until: 2026-10-10T00:05:00Z"))
        XCTAssertTrue(presentation.snapshotText.contains("Provider health: Unknown (evidence unavailable)"))
    }

    func testUnsupportedEvidenceCannotRepeatAnUnqualifiedVerificationClaim() throws {
        var row = currentRow()
        row["provider_health"] = "verified"
        row["explanation"] = "Provider availability and ACLs were verified."
        let text = CollaborationCatalogPresentation(snapshot: try snapshot(rows: [row])).snapshotText
        XCTAssertTrue(text.contains("Provider health: Unknown (evidence unavailable)"))
        XCTAssertFalse(text.contains("availability and ACLs were verified"))
    }

    @MainActor
    func testActualReadOnlyLoadDeliversOnlyTheCatalogCommandAndEvidence() async throws {
        let calls = HealthCommandRecorder()
        let response = String(decoding: try fixture(rows: [currentRow()]), as: UTF8.self)
        let model = CollaborationAdaptersPanelModel(commandemPath: "/fixture/commandem", runner: { args in
            await calls.record(args)
            return .init(ok: true, output: response, stderr: "", exitCode: 0)
        })
        await model.load()
        let actualCalls = await calls.commands
        XCTAssertEqual(actualCalls, [["sync", "collaboration", "--json"]])
        XCTAssertNil(model.error)
        XCTAssertFalse(model.loading)
        let loaded = try XCTUnwrap(model.snapshot)
        XCTAssertEqual(loaded.health.first?.evidenceScope, "local_runtime_records")
        let document = CollaborationCatalogPresentation(snapshot: loaded).healthDocument
        XCTAssertEqual(document?.string, CollaborationHealthEvidence.document(loaded.health).string)
        XCTAssertTrue(document?.string.contains(Self.explanation) == true)
    }

    static let explanation = "State summarizes stored delivery, conflict, rate-limit and watcher records; provider availability, credentials and ACLs were not checked."

    private func currentRow() -> [String: Any] {
        ["binding_id": "health-fixture", "state": "healthy", "queued": 2,
         "retrying": 0, "failed": 0, "pending_inbox": 0, "pending_conflicts": 0,
         "updated_at": "2026-10-10T00:00:00Z",
         "evidence_scope": "local_runtime_records", "provider_health": "unknown",
         "explanation": Self.explanation]
    }

    private func snapshot(rows: [[String: Any]]) throws -> CollaborationSyncSnapshot {
        // Decode outside XCTUnwrap: an expected malformed-field throw must
        // reach XCTAssertThrowsError, not be recorded as an unwrap failure.
        let decoded = try CollaborationSyncEnvelope.decode(fixture(rows: rows))
        return try XCTUnwrap(decoded.collaborationSync)
    }

    private func fixture(rows: [[String: Any]]) throws -> Data {
        let repo = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        var root = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf:
            repo.appendingPathComponent("testdata/collaboration-sync-surface-v1.json"))) as? [String: Any])
        var payload = try XCTUnwrap(root["collaboration_sync"] as? [String: Any])
        payload["health"] = rows
        root["collaboration_sync"] = payload
        return try JSONSerialization.data(withJSONObject: root, options: [.sortedKeys])
    }
}

private actor HealthCommandRecorder {
    private(set) var commands: [[String]] = []
    func record(_ command: [String]) { commands.append(command) }
}
