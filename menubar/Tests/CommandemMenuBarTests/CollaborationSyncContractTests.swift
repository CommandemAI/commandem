import CollaborationSyncContract
import Foundation
import XCTest
@testable import CommandemMenuBar

final class CollaborationSyncContractTests: XCTestCase {
    func testFixtureDecodesAuthoritativeCatalogAndFiltersTestFixture() throws {
        let envelope = try CollaborationSyncEnvelope.decode(fixture())
        let snapshot = try XCTUnwrap(envelope.collaborationSync)

        XCTAssertEqual(snapshot.availability.map(\.action), CollaborationSyncAction.runtimeCases)
        XCTAssertEqual(snapshot.adapters.map(\.id), ["adversarial_fake", "local_markdown"])
        XCTAssertEqual(snapshot.productAdapters.map(\.id), ["local_markdown"])
        XCTAssertEqual(snapshot.bindingCount, 0)
        XCTAssertEqual(snapshot.operationCount, 0)
        XCTAssertEqual(snapshot.open.map(\.name), ["desktop_write_actions", "live_provider_round_trip"])
        XCTAssertTrue(snapshot.privacy.contentFree)
        XCTAssertTrue(snapshot.privacy.localOnlyDefault)
        XCTAssertTrue(snapshot.privacy.incognitoNoPersistNoSync)
        XCTAssertTrue(snapshot.privacy.outboundReviewRequired)

        let local = try XCTUnwrap(snapshot.productAdapters.first)
        XCTAssertFalse(local.network)
        XCTAssertEqual(local.credential, "none")
        XCTAssertTrue(local.supportsNotes)
        XCTAssertTrue(local.supportsComments)
        XCTAssertEqual(local.privateResourceSupport, .supported)
        XCTAssertEqual(local.capabilities.evidenceRevision, "local-markdown/v1")
        XCTAssertTrue(local.capabilities.resources.values.allSatisfy {
            $0.features["watchers"]?.support == .supported
                && $0.features["webhooks"]?.support == .unsupported
                && !($0.features["webhooks"]?.reason?.contains("poll") ?? false)
        })
        XCTAssertEqual(local.limitations, [
            "event-driven while commandem daemon is running",
            "current Markdown plus tombstones; no immutable remote revision history",
            "filesystem-owner permissions only",
        ])
    }

    func testDecoderFailsClosedOnFutureSchemaIncompleteCatalogAndDishonestAdapter() throws {
        var root = try object()
        root["schema_version"] = 2
        XCTAssertThrowsError(try CollaborationSyncEnvelope.decode(data(root))) {
            XCTAssertEqual($0 as? CollaborationSyncContractError, .unsupportedSchema(2))
        }

        root = try object()
        var snapshot = try XCTUnwrap(root["collaboration_sync"] as? [String: Any])
        var availability = try XCTUnwrap(snapshot["availability"] as? [[String: Any]])
        availability.removeAll { $0["action"] as? String == "receipts" }
        snapshot["availability"] = availability
        root["collaboration_sync"] = snapshot
        XCTAssertThrowsError(try CollaborationSyncEnvelope.decode(data(root))) {
            XCTAssertEqual($0 as? CollaborationSyncContractError, .incompleteAvailability([.receipts]))
        }

        root = try object()
        snapshot = try XCTUnwrap(root["collaboration_sync"] as? [String: Any])
        var adapters = try XCTUnwrap(snapshot["adapters"] as? [[String: Any]])
        var local = adapters[1]
        var capabilities = try XCTUnwrap(local["capabilities"] as? [String: Any])
        capabilities["provider"] = "different"
        local["capabilities"] = capabilities
        adapters[1] = local
        snapshot["adapters"] = adapters
        root["collaboration_sync"] = snapshot
        XCTAssertThrowsError(try CollaborationSyncEnvelope.decode(data(root))) {
            XCTAssertEqual($0 as? CollaborationSyncContractError, .invalidAdapter("local_markdown"))
        }

        root = try object()
        snapshot = try XCTUnwrap(root["collaboration_sync"] as? [String: Any])
        var privacy = try XCTUnwrap(snapshot["privacy"] as? [String: Any])
        privacy["incognito_no_persist_no_sync"] = false
        snapshot["privacy"] = privacy
        root["collaboration_sync"] = snapshot
        XCTAssertThrowsError(try CollaborationSyncEnvelope.decode(data(root))) {
            XCTAssertEqual($0 as? CollaborationSyncContractError, .invalidPrivacyPosture)
        }

        root = try object()
        snapshot = try XCTUnwrap(root["collaboration_sync"] as? [String: Any])
        snapshot["bindings"] = NSNull()
        root["collaboration_sync"] = snapshot
        XCTAssertThrowsError(try CollaborationSyncEnvelope.decode(data(root)))
    }

    func testPresentationSemanticSnapshotNamesPrivacyAndHonestLimits() throws {
        let snapshot = try XCTUnwrap(
            CollaborationSyncEnvelope.decode(fixture()).collaborationSync)
        let presentation = CollaborationCatalogPresentation(snapshot: snapshot)

        XCTAssertEqual(presentation.snapshotText, """
        Privacy: Content-free catalog · Local only by default · Incognito does not persist or sync · Outbound review required
        Local Markdown | Reference | On this Mac | No credentials | Notes + Comments | Private resources supported | local-markdown/v1 | event-driven while commandem daemon is running | current Markdown plus tombstones; no immutable remote revision history | filesystem-owner permissions only
        Open: desktop_write_actions | the CLI has reviewed Local Markdown preview/apply; desktop binding setup and write actions remain unavailable
        Open: live_provider_round_trip | real providers require opt-in private-resource, credential-revocation, and API evidence
        Excluded fixtures: 1
        """)
        XCTAssertFalse(presentation.snapshotText.contains("Adversarial fake"))
    }

    func testPresentationSurfacesContentFreeWatcherHealth() throws {
        var root = try object()
        var snapshot = try XCTUnwrap(root["collaboration_sync"] as? [String: Any])
        snapshot["health"] = [[
            "binding_id": "local-docs",
            "state": "degraded",
            "queued": 0,
            "retrying": 0,
            "failed": 0,
            "pending_inbox": 0,
            "pending_conflicts": 0,
            "updated_at": "2026-09-29T15:00:00Z",
            "watcher_state": "degraded",
            "watcher_last_reconciliation_at": "2026-09-29T14:59:58Z",
            "watcher_failure_code": "pull_failed",
        ]]
        root["collaboration_sync"] = snapshot

        let decoded = try XCTUnwrap(
            CollaborationSyncEnvelope.decode(data(root)).collaborationSync)
        let health = try XCTUnwrap(decoded.health.first)
        XCTAssertEqual(health.bindingID, "local-docs")
        XCTAssertEqual(health.watcherState, "degraded")
        XCTAssertEqual(health.watcherFailureCode, "pull_failed")

        let presentation = CollaborationCatalogPresentation(snapshot: decoded)
        XCTAssertEqual(presentation.watchers, [
            .init(
                id: "local-docs", state: "Degraded", detail: "pull failed",
                lastReconciliation: "2026-09-29T14:59:58Z", healthy: false),
        ])
        let watcherLine = presentation.snapshotText.split(separator: "\n")
            .first { $0.hasPrefix("Watcher:") }
        XCTAssertEqual(
            String(watcherLine ?? ""),
            "Watcher: local-docs | Degraded | pull failed | 2026-09-29T14:59:58Z")
        XCTAssertFalse(watcherLine?.contains("/") ?? true)
    }

    @MainActor
    func testLoadFailureShowsUnavailableInsteadOfEmptyCatalog() async throws {
        let snapshot = try XCTUnwrap(
            CollaborationSyncEnvelope.decode(fixture()).collaborationSync)
        let model = CollaborationAdaptersPanelModel(
            commandemPath: "/fixture/commandem", snapshot: snapshot,
            runner: { _ in
                CommandemExec.Result(ok: false, output: "", stderr: "contract read failed", exitCode: 1)
            })

        await model.load()

        XCTAssertNil(model.snapshot)
        XCTAssertEqual(model.error, "contract read failed")
        XCTAssertFalse(model.loading)
    }

    private func fixture() throws -> Data {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .deletingLastPathComponent()
        return try Data(contentsOf: root.appendingPathComponent(
            "testdata/collaboration-sync-surface-v1.json"))
    }

    private func object() throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: fixture()) as? [String: Any])
    }

    private func data(_ object: [String: Any]) throws -> Data {
        try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys])
    }
}
