import CollaborationSyncContract
import Foundation
import XCTest
@testable import Commandem

@MainActor
final class MobileDestinationsModelTests: XCTestCase {
    func testExactProjectBytesAndVerifiedEmptyAreDistinct() async throws {
        let service = MobileDestinationsFixtureService()
        service.value = try mobileDestinationsFixture(rows: [
            mobileDestinationFixtureRow(id: "exact", project: "project"),
            mobileDestinationFixtureRow(id: "case", project: "Project"),
            mobileDestinationFixtureRow(id: "space", project: " project"),
        ])
        let model = MobileDestinationsModel()
        await model.refresh(service, projectName: "project")
        XCTAssertEqual(model.state, .ready)
        XCTAssertEqual(model.rows.map(\.bindingID), ["exact"])
        await model.refresh(service, projectName: "none")
        XCTAssertEqual(model.state, .empty)
        XCTAssertTrue(model.rows.isEmpty)
        XCTAssertNotNil(model.lastRefresh)
    }

    func testUnicodeProjectAndBindingJoinsUseBytes() async throws {
        let service = MobileDestinationsFixtureService()
        let composed = "caf\u{e9}"
        let decomposed = "cafe\u{301}"
        XCTAssertEqual(composed, decomposed) // Swift's equality is not the wire identity.
        service.value = try mobileDestinationsFixture(rows: [
            mobileDestinationFixtureRow(id: composed, project: composed),
            mobileDestinationFixtureRow(id: decomposed, project: composed),
            mobileDestinationFixtureRow(id: "foreign", project: decomposed),
        ], health: [["binding_id": composed, "state": "healthy", "queued": 1,
                     "retrying": 0, "failed": 0, "pending_inbox": 0,
                     "pending_conflicts": 0, "updated_at": "fixture-time"]])
        let model = MobileDestinationsModel()
        await model.refresh(service, projectName: composed)
        XCTAssertEqual(model.rows.count, 2)
        XCTAssertTrue(model.rows.allSatisfy(\.identityAvailable))
        XCTAssertEqual(model.rows[0].health?.queued, 1)
        XCTAssertNil(model.rows[1].health)
        await model.refresh(service, projectName: decomposed)
        XCTAssertEqual(model.rows.map(\.bindingID), ["foreign"])
    }

    func testFullCatalogDuplicatesAndMissingMetadataCannotLookUniqueOrEmpty() async throws {
        let service = MobileDestinationsFixtureService()
        var rows = (0..<81).map { mobileDestinationFixtureRow(id: "b-\($0)", project: "project") }
        rows.append(["binding": ["id": "b-0", "local_project_id": "other", "connection": false]])
        service.value = try mobileDestinationsFixture(rows: rows)
        let model = MobileDestinationsModel()
        await model.refresh(service, projectName: "project")
        XCTAssertEqual(model.rows.count, MobileDestinationsModel.displayLimit)
        XCTAssertEqual(model.matchingCount, 81)
        XCTAssertTrue(model.bounded)
        XCTAssertFalse(model.rows[0].identityAvailable)
        XCTAssertNil(model.rows[0].account)
        XCTAssertNil(model.rows[0].container)
        XCTAssertTrue(model.rows[0].explanation?.contains("Ambiguous") == true)

        service.value = try mobileDestinationsFixture(rows: [["binding": ["id": "unknown-project"]]])
        await model.refresh(service, projectName: "project")
        XCTAssertEqual(model.state, .unavailable)
        XCTAssertTrue(model.rows.isEmpty)
        XCTAssertEqual(model.unassociatedCount, 1)
    }

    func testPartialRecordAndUnavailableCatalogRemainReadOnly() async throws {
        let service = MobileDestinationsFixtureService()
        service.value = try mobileDestinationsFixture(rows: [["binding": ["id": "partial", "local_project_id": "project", "connection": false]]])
        let model = MobileDestinationsModel()
        await model.refresh(service, projectName: "project")
        XCTAssertEqual(model.rows.first?.bindingID, "partial")
        XCTAssertFalse(model.rows.first?.identityAvailable ?? true)
        XCTAssertNil(model.rows.first?.provider)
        XCTAssertNil(model.rows.first?.account)
        service.value = try mobileDestinationsFixture(rows: [], bindingsAvailable: false)
        await model.refresh(service, projectName: "project")
        XCTAssertEqual(model.state, .unavailable)
        XCTAssertNotEqual(model.state, .empty)
    }

    func testSameContextRefreshFailureRetainsExplicitStaleRowsWithoutErrorPayload() async throws {
        let service = MobileDestinationsFixtureService()
        service.value = try mobileDestinationsFixture(rows: [mobileDestinationFixtureRow(id: "saved", project: "project")])
        let model = MobileDestinationsModel()
        await model.refresh(service, projectName: "project")
        service.failure = APIError.message("private-error-canary")
        await model.refresh(service, projectName: "project")
        XCTAssertEqual(model.state, .stale)
        XCTAssertEqual(model.rows.first?.bindingID, "saved")
        XCTAssertFalse(model.errorMessage?.contains("private-error-canary") ?? true)
        model.reset()
        await model.refresh(service, projectName: "project")
        XCTAssertEqual(model.state, .failed)
        XCTAssertTrue(model.rows.isEmpty)
    }

    func testHeldResetAndProfileSwitchRejectLateSuccessAndError() async throws {
        for fail in [false, true] {
            for transition in ["reset", "profile", "credential", "project"] {
                let service = MobileDestinationsFixtureService()
                service.hold = true
                let model = MobileDestinationsModel()
                let pending = Task { await model.refresh(service, projectName: "old-project") }
                await service.waitForRequest()
                if transition == "reset" {
                    model.reset()
                } else {
                    if transition != "project" {
                        service.destinationsContext = .init(profileID: transition == "profile" ? "other-profile" : "fixture-profile", baseURL: "https://fixture.invalid", configured: true, demo: false, credentialFingerprint: Data([transition == "credential" ? 2 : 1]))
                    }
                    service.hold = false
                    service.value = try mobileDestinationsFixture(rows: [mobileDestinationFixtureRow(id: "new", project: "new-project")])
                    await model.refresh(service, projectName: "new-project")
                }
                if fail { service.completeHeld(.failure(APIError.message("obsolete-private-error"))) }
                else { service.completeHeld(.success(try mobileDestinationsFixture(rows: [mobileDestinationFixtureRow(id: "old", project: "old-project")]))) }
                await pending.value
                XCTAssertFalse(model.loading)
                XCTAssertFalse(model.rows.contains { $0.bindingID == "old" }, transition)
                XCTAssertFalse(model.errorMessage?.contains("obsolete-private-error") ?? false)
                if transition == "reset" { XCTAssertEqual(model.state, .idle) }
                else { XCTAssertEqual(model.rows.first?.bindingID, "new") }
            }
        }
    }

    func testHeldContextChangeWithoutNewReadClearsOldConnectionData() async throws {
        let service = MobileDestinationsFixtureService()
        service.value = try mobileDestinationsFixture(rows: [mobileDestinationFixtureRow(id: "old", project: "project")])
        let model = MobileDestinationsModel()
        await model.refresh(service, projectName: "project")
        service.hold = true
        let pending = Task { await model.refresh(service, projectName: "project") }
        await service.waitForRequest()
        service.destinationsContext = .init(profileID: "new-profile", baseURL: "https://new.invalid", configured: true, demo: false, credentialFingerprint: Data([2]))
        service.completeHeld(.success(try mobileDestinationsFixture(rows: [mobileDestinationFixtureRow(id: "late-old", project: "project")])))
        await pending.value
        XCTAssertTrue(model.rows.isEmpty)
        XCTAssertEqual(model.state, .unavailable)
        XCTAssertFalse(model.loading)
    }

    func testHeldSameScopeRefreshRejectsSupersededSuccessAndError() async throws {
        for fail in [false, true] {
            let service = MobileDestinationsFixtureService()
            service.hold = true
            let model = MobileDestinationsModel()
            let old = Task { await model.refresh(service, projectName: "project") }
            await service.waitForRequest()
            service.hold = false
            service.value = try mobileDestinationsFixture(rows: [mobileDestinationFixtureRow(id: "new", project: "project")])
            await model.refresh(service, projectName: "project")
            XCTAssertEqual(service.requestCount, 2) // Both reads were actually delivered in the same scope.
            if fail { service.completeHeld(.failure(APIError.message("obsolete-private-error"))) }
            else { service.completeHeld(.success(try mobileDestinationsFixture(rows: [mobileDestinationFixtureRow(id: "old", project: "project")]))) }
            await old.value
            XCTAssertEqual(model.state, .ready)
            XCTAssertEqual(model.rows.map(\.bindingID), ["new"])
            XCTAssertNil(model.errorMessage)
            XCTAssertFalse(model.loading)
        }
    }

    func testDuplicateAndInvalidHealthCannotBecomeCurrentStatus() async throws {
        let service = MobileDestinationsFixtureService()
        let valid: [String: Any] = ["binding_id": "binding", "state": "healthy", "queued": 1,
            "retrying": 0, "failed": 0, "pending_inbox": 0, "pending_conflicts": 0, "updated_at": "fixture-time"]
        service.value = try mobileDestinationsFixture(rows: [mobileDestinationFixtureRow(id: "binding", project: "project")], health: [valid, valid])
        let model = MobileDestinationsModel()
        await model.refresh(service, projectName: "project")
        XCTAssertNil(model.rows.first?.health)
        XCTAssertTrue(model.rows.first?.healthExplanation?.contains("Ambiguous") == true)
        var invalid = valid
        invalid["queued"] = -1
        service.value = try mobileDestinationsFixture(rows: [mobileDestinationFixtureRow(id: "binding", project: "project")], health: [invalid])
        await model.refresh(service, projectName: "project")
        XCTAssertNil(model.rows.first?.health)
        XCTAssertTrue(model.rows.first?.identityAvailable ?? false)
    }

    func testUnconfiguredConnectionDoesNotRequestOrRetainRows() async throws {
        let service = MobileDestinationsFixtureService()
        service.destinationsContext = .init(profileID: nil, baseURL: "", configured: false, demo: false, credentialFingerprint: Data())
        let model = MobileDestinationsModel()
        await model.refresh(service, projectName: "project")
        XCTAssertEqual(service.requestCount, 0)
        XCTAssertEqual(model.state, .unavailable)
        XCTAssertTrue(model.rows.isEmpty)
    }
}

@MainActor
private final class MobileDestinationsFixtureService: MobileDestinationsServing {
    var destinationsContext = MobileDestinationsContext(profileID: "fixture-profile", baseURL: "https://fixture.invalid", configured: true, demo: false, credentialFingerprint: Data([1]))
    var value: CollaborationSyncEnvelope?
    var failure: Error?
    var hold = false
    private(set) var requestCount = 0
    private var continuation: CheckedContinuation<CollaborationSyncEnvelope, Error>?

    func savedDestinations() async throws -> CollaborationSyncEnvelope {
        requestCount += 1
        if hold { return try await withCheckedThrowingContinuation { continuation = $0 } }
        if let failure { throw failure }
        return try XCTUnwrap(value)
    }

    func waitForRequest() async {
        for _ in 0..<500 { if continuation != nil { return }; await Task.yield() }
        XCTFail("held request was not actually delivered")
    }

    func completeHeld(_ result: Result<CollaborationSyncEnvelope, Error>) {
        let held = continuation
        continuation = nil
        XCTAssertNotNil(held)
        held?.resume(with: result)
    }
}

func mobileDestinationFixtureRow(id: String, project: String) -> [String: Any] {
    ["binding": ["id": id, "local_project_id": project,
                 "connection": ["provider": "local_markdown", "account": "fixture-account", "profile": "Fixture Profile"],
                 "remote_container": "/fixture/destination", "direction": "push", "authority": "local_primary"],
     "capability_revision": "fixture-evidence", "credential_configured": false,
     "created_at": "fixture-created", "updated_at": "fixture-updated"]
}

func mobileDestinationsFixture(rows: [[String: Any]], health: [[String: Any]] = [], bindingsAvailable: Bool = true) throws -> CollaborationSyncEnvelope {
    try CollaborationSyncEnvelope.decode(mobileDestinationsFixtureData(rows: rows, health: health, bindingsAvailable: bindingsAvailable))
}

func mobileDestinationsFixtureData(rows: [[String: Any]], health: [[String: Any]] = [], bindingsAvailable: Bool = true) throws -> Data {
    let availability = CollaborationSyncAction.runtimeCases.map { ["action": $0.rawValue, "available": $0 == .bindings ? bindingsAvailable : true] as [String: Any] }
    let snapshot: [String: Any] = ["schema_version": 1, "capability": "collaboration", "availability": availability,
        "privacy": ["content_free": true, "local_only_default": true, "incognito_no_persist_no_sync": true, "outbound_review_required": true],
        "adapters": [], "bindings": rows, "operations": [], "inbox": [], "health": health, "conflicts": [], "receipts": [], "tombstones": [], "open": []]
    return try JSONSerialization.data(withJSONObject: ["schema_version": 1, "action": "contract", "collaboration_sync": snapshot], options: [.sortedKeys])
}
