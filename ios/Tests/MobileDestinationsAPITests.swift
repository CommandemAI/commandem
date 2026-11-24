import CollaborationSyncContract
import Foundation
import XCTest
@testable import Commandem

@MainActor
final class MobileDestinationsAPITests: XCTestCase {
    override func setUp() {
        super.setUp()
        MobileDestinationsURLProtocol.reset()
        URLProtocol.registerClass(MobileDestinationsURLProtocol.self)
        MobileTransport.useSession(protocolClasses: [MobileDestinationsURLProtocol.self])
    }

    override func tearDown() {
        URLProtocol.unregisterClass(MobileDestinationsURLProtocol.self)
        MobileTransport.useSession(protocolClasses: [])
        MobileDestinationsURLProtocol.reset()
        super.tearDown()
    }

    func testExistingAuthenticatedGETConsumesActualGoEndpointVectors() async throws {
        let api = CommandemAPI(baseURL: " https://mobile-destinations.invalid/ ", token: "fixture-token", demo: false)
        MobileDestinationsURLProtocol.respond(body: Data(Self.populatedGoVector.utf8))
        let model = MobileDestinationsModel()
        await model.refresh(api, projectName: "fixture-project")
        let request = try XCTUnwrap(MobileDestinationsURLProtocol.requests.first)
        XCTAssertEqual(request.url?.absoluteString, "https://mobile-destinations.invalid/api/collaboration")
        XCTAssertEqual(request.httpMethod, "GET")
        XCTAssertEqual(request.timeoutInterval, 15)
        XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"), "Bearer fixture-token")
        XCTAssertNil(request.httpBody)
        XCTAssertNil(request.url?.query)
        XCTAssertEqual(model.state, .ready)
        let row = try XCTUnwrap(model.rows.first)
        XCTAssertEqual(row.bindingID, "fixture-destination")
        XCTAssertEqual(row.provider, "local_markdown")
        XCTAssertEqual(row.account, "fixture-account")
        XCTAssertEqual(row.profile, "fixture-profile")
        XCTAssertEqual(row.container, "/fixture/saved-destination")
        XCTAssertEqual(row.health?.queued, 1)
        XCTAssertEqual(row.credentialConfigured, true) // Stored reference only, not authorization.
        XCTAssertEqual(row.adapter?.id, "local_markdown")
        XCTAssertEqual(row.adapter?.network, false)
        XCTAssertTrue(row.adapter?.limitations.contains("filesystem-owner permissions only") == true)
        XCTAssertFalse(row.adapter?.testOnly ?? true)
        MobileDestinationsURLProtocol.respond(body: Data(Self.emptyGoVector.utf8))
        await model.refresh(api, projectName: "fixture-project")
        XCTAssertEqual(model.state, .empty)
        XCTAssertTrue(model.rows.isEmpty)
        XCTAssertEqual(MobileDestinationsURLProtocol.requests.count, 2)
    }

    func testStatusesAndMalformedContractsNeverBecomeEmptySuccess() async throws {
        let api = CommandemAPI(baseURL: "https://mobile-destinations.invalid", token: "fixture-token", demo: false)
        for status in [401, 404, 500] {
            MobileDestinationsURLProtocol.respond(status: status, body: Data(#"{"error":"private-response-canary"}"#.utf8))
            let model = MobileDestinationsModel()
            await model.refresh(api, projectName: "fixture-project")
            XCTAssertEqual(model.state, status == 404 ? .unavailable : .failed)
            XCTAssertTrue(model.rows.isEmpty)
            XCTAssertFalse(model.errorMessage?.contains("private-response-canary") ?? true)
            XCTAssertNotNil(model.errorMessage)
        }
        var incompatible = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(Self.emptyGoVector.utf8)) as? [String: Any])
        incompatible["schema_version"] = 2
        var missing = incompatible
        missing["schema_version"] = 1
        missing.removeValue(forKey: "collaboration_sync")
        var privacy = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(Self.emptyGoVector.utf8)) as? [String: Any])
        var snapshot = try XCTUnwrap(privacy["collaboration_sync"] as? [String: Any])
        snapshot["privacy"] = ["content_free": false, "local_only_default": true, "incognito_no_persist_no_sync": true, "outbound_review_required": true]
        privacy["collaboration_sync"] = snapshot
        var capability = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(Self.emptyGoVector.utf8)) as? [String: Any])
        var wrongCapability = try XCTUnwrap(capability["collaboration_sync"] as? [String: Any])
        wrongCapability["capability"] = "planning"
        capability["collaboration_sync"] = wrongCapability
        for body in [Data("not-json private-response-canary".utf8), try JSONSerialization.data(withJSONObject: incompatible),
                     try JSONSerialization.data(withJSONObject: missing), try JSONSerialization.data(withJSONObject: privacy),
                     try JSONSerialization.data(withJSONObject: capability)] {
            MobileDestinationsURLProtocol.respond(body: body)
            let model = MobileDestinationsModel()
            await model.refresh(api, projectName: "fixture-project")
            XCTAssertEqual(model.state, .failed)
            XCTAssertEqual(model.errorMessage, "The Mac returned incompatible saved destination metadata.")
            XCTAssertTrue(model.rows.isEmpty)
        }
        XCTAssertEqual(MobileDestinationsURLProtocol.requests.count, 8)
    }

    func testTransportFailureHasFixedContentFreeDiagnostic() async {
        let api = CommandemAPI(baseURL: "https://mobile-destinations.invalid", token: "fixture-token", demo: false)
        MobileDestinationsURLProtocol.fail(URLError(.cannotConnectToHost))
        let model = MobileDestinationsModel()
        await model.refresh(api, projectName: "fixture-project")
        XCTAssertEqual(model.state, .failed)
        XCTAssertEqual(model.errorMessage, "Saved destinations could not be refreshed. Check the connection and try again.")
        XCTAssertTrue(model.rows.isEmpty)
    }

    func testDemoIsExplicitSyntheticAndMakesZeroRequests() async {
        let api = CommandemAPI(baseURL: "https://mobile-destinations.invalid", token: "fixture-token", demo: true)
        let model = MobileDestinationsModel()
        await model.refresh(api, projectName: "commandem")
        XCTAssertEqual(model.state, .ready)
        XCTAssertTrue(model.demo)
        XCTAssertEqual(model.rows.first?.bindingID, "demo-destination")
        XCTAssertNil(model.rows.first?.health)
        XCTAssertNil(model.rows.first?.adapter) // No invented live/static certification.
        await model.refresh(api, projectName: "other")
        XCTAssertEqual(model.state, .empty)
        XCTAssertTrue(model.demo)
        XCTAssertTrue(MobileDestinationsURLProtocol.requests.isEmpty)
    }

    func testContextUsesExactBytesAndPrivateEphemeralCredentialProof() {
        let first = CommandemAPI(baseURL: "https://mobile-destinations.invalid", token: "caf\u{e9}", demo: false)
        let canonicalEquivalent = CommandemAPI(baseURL: "https://mobile-destinations.invalid", token: "cafe\u{301}", demo: false)
        XCTAssertEqual(first.token, canonicalEquivalent.token)
        XCTAssertNotEqual(first.destinationsContext, canonicalEquivalent.destinationsContext)
        let changedURL = CommandemAPI(baseURL: "https://mobile-destinations.invalid/", token: first.token, demo: false)
        XCTAssertNotEqual(first.destinationsContext, changedURL.destinationsContext)
        XCTAssertEqual(String(reflecting: first.destinationsContext), "MobileDestinationsContext(redacted)")
        let composed = MobileDestinationsContext(profileID: "caf\u{e9}", baseURL: "https://fixture.invalid", configured: true, demo: false, credentialFingerprint: Data([1]))
        let decomposed = MobileDestinationsContext(profileID: "cafe\u{301}", baseURL: "https://fixture.invalid", configured: true, demo: false, credentialFingerprint: Data([1]))
        XCTAssertNotEqual(composed, decomposed)
    }

    func testHeldActualGETCannotPublishAfterReset() async throws {
        let api = CommandemAPI(baseURL: "https://mobile-destinations.invalid", token: "fixture-token", demo: false)
        MobileDestinationsURLProtocol.respond(body: Data(Self.populatedGoVector.utf8), hold: true)
        let model = MobileDestinationsModel()
        let pending = Task { await model.refresh(api, projectName: "fixture-project") }
        await waitForActualRequest()
        model.reset()
        MobileDestinationsURLProtocol.releaseHeld()
        await pending.value
        XCTAssertEqual(MobileDestinationsURLProtocol.requests.count, 1)
        XCTAssertEqual(model.state, .idle)
        XCTAssertFalse(model.loading)
        XCTAssertTrue(model.rows.isEmpty)
    }

    func testCancelledActualGETStopsWithoutPublishingFailure() async throws {
        let api = CommandemAPI(baseURL: "https://mobile-destinations.invalid", token: "fixture-token", demo: false)
        MobileDestinationsURLProtocol.respond(body: Data(Self.populatedGoVector.utf8), hold: true)
        let model = MobileDestinationsModel()
        let pending = Task { await model.refresh(api, projectName: "fixture-project") }
        await waitForActualRequest()
        let stopped = expectation(description: "the held authenticated request actually stopped")
        let transport = try XCTUnwrap(MobileDestinationsURLProtocol.heldRequest(observingStop: stopped))
        transport.recordCancellationEvent("cancel_requested")
        pending.cancel()
        await pending.value
        transport.recordCancellationEvent("task_completed")
        print("mobile_destinations_cancellation task_completion_sequence=\(transport.cancellationLifecycle.joined(separator: ","))")
        XCTAssertEqual(model.state, .idle)
        XCTAssertFalse(model.loading)
        XCTAssertTrue(model.rows.isEmpty)
        // URLSession cancellation completion and this request's stopLoading
        // callback are separate observations on Darwin. Require both, rather
        // than assuming awaiting the Swift task is a stop callback barrier.
        await fulfillment(of: [stopped], timeout: 2)
        print("mobile_destinations_cancellation stop_witness_sequence=\(transport.cancellationLifecycle.joined(separator: ","))")
        XCTAssertTrue(transport.cancellationLifecycle.contains("stop_loading"))
        XCTAssertGreaterThan(MobileDestinationsURLProtocol.stoppedCount, 0)
    }

    private func waitForActualRequest() async {
        for _ in 0..<1000 {
            if !MobileDestinationsURLProtocol.requests.isEmpty { return }
            try? await Task.sleep(nanoseconds: 1_000_000)
        }
        XCTFail("authenticated catalog request was not actually delivered")
    }

    // Copied verbatim from genuine isolated Go ServeHTTP fixture output, not a
    // guessed mobile DTO: web_collaboration_catalog_test.go's empty_endpoint
    // and populated_endpoint. Full global catalog/test-only evidence is retained.
    private static let emptyGoVector = #"""
    {"schema_version":1,"action":"contract","collaboration_sync":{"schema_version":1,"capability":"collaboration","availability":[{"action":"adapters","available":true},{"action":"bindings","available":true},{"action":"preview","available":true},{"action":"apply","available":true},{"action":"pull","available":true},{"action":"health","available":true},{"action":"conflicts","available":true},{"action":"receipts","available":true},{"action":"conformance","available":true}],"privacy":{"content_free":true,"local_only_default":true,"incognito_no_persist_no_sync":true,"outbound_review_required":true},"adapters":[{"id":"adversarial_fake","label":"Adversarial fake","status":"test_only","network":false,"test_only":true,"credential":"none","conformance":"deterministic reusable adapter suite","capabilities":{"schema_version":1,"provider":"adversarial_fake","evidence_revision":"adversarial-fake/v1","resources":{"comment":{"remote_kinds":["fake_comment"],"operations":{"create":{"support":"supported"},"delete":{"support":"supported"},"edit":{"support":"supported"},"react":{"support":"supported"},"read":{"support":"supported"},"reply":{"support":"supported"},"resolve":{"support":"supported"}},"fields":{"attachments":{"support":"supported"},"body":{"support":"supported"},"mentions":{"support":"supported"},"parent":{"support":"supported"},"reactions":{"support":"supported"},"resolved":{"support":"supported"},"visibility":{"support":"supported"}},"features":{"attachments":{"support":"supported"},"cursors":{"support":"supported"},"deletion_tombstones":{"support":"supported"},"idempotency":{"support":"supported"},"mentions":{"support":"supported"},"offline_writes":{"support":"supported"},"permissions":{"support":"supported"},"private_resources":{"support":"supported"},"reactions":{"support":"supported"}}},"note":{"remote_kinds":["fake_note"],"operations":{"create":{"support":"supported"},"delete":{"support":"supported"},"edit":{"support":"supported"},"read":{"support":"supported"}},"fields":{"attachments":{"support":"supported"},"body":{"support":"supported"},"mentions":{"support":"supported"},"title":{"support":"supported"},"visibility":{"support":"supported"}},"features":{"attachments":{"support":"supported"},"cursors":{"support":"supported"},"deletion_tombstones":{"support":"supported"},"idempotency":{"support":"supported"},"mentions":{"support":"supported"},"offline_writes":{"support":"supported"},"optimistic_preconditions":{"support":"supported"},"permissions":{"support":"supported"},"private_resources":{"support":"supported"},"revision_history":{"support":"supported"}}}}},"limitations":["test fixture only","no external provider or live authorization"]},{"id":"local_markdown","label":"Local Markdown","status":"reference","network":false,"test_only":false,"credential":"none","conformance":"reviewed outbox plus typed pull round trip","capabilities":{"schema_version":1,"provider":"local_markdown","evidence_revision":"local-markdown/v1","resources":{"comment":{"remote_kinds":["markdown_comment"],"operations":{"create":{"support":"supported"},"delete":{"support":"supported"},"edit":{"support":"supported"},"react":{"support":"supported"},"read":{"support":"supported"},"reply":{"support":"supported"},"resolve":{"support":"supported"}},"fields":{"attachments":{"support":"supported"},"body":{"support":"supported"},"mentions":{"support":"supported"},"parent":{"support":"supported"},"reactions":{"support":"supported"},"resolved":{"support":"supported"},"visibility":{"support":"supported"}},"features":{"attachments":{"support":"supported"},"cursors":{"support":"supported"},"deep_links":{"support":"unsupported","reason":"local files do not expose a provider deep-link contract"},"deletion_tombstones":{"support":"supported"},"idempotency":{"support":"supported"},"mentions":{"support":"supported"},"offline_writes":{"support":"supported"},"optimistic_preconditions":{"support":"unsupported","reason":"the file protocol has no remote compare-and-swap primitive"},"permissions":{"support":"partial","reason":"owner filesystem permissions are preserved; collaborator ACLs are not modeled"},"portable_rich_text":{"support":"partial","reason":"portable Markdown is preserved; provider-native opaque blocks are unavailable"},"private_resources":{"support":"supported"},"reactions":{"support":"supported"},"revision_history":{"support":"unsupported","reason":"the reference folder retains current Markdown plus tombstones, not immutable history"},"watchers":{"support":"supported"},"webhooks":{"support":"unsupported","reason":"local filesystem changes do not expose webhooks"}}},"note":{"remote_kinds":["markdown_note"],"operations":{"create":{"support":"supported"},"delete":{"support":"supported"},"edit":{"support":"supported"},"read":{"support":"supported"}},"fields":{"attachments":{"support":"supported"},"body":{"support":"supported"},"mentions":{"support":"supported"},"title":{"support":"supported"},"visibility":{"support":"supported"}},"features":{"attachments":{"support":"supported"},"cursors":{"support":"supported"},"deep_links":{"support":"unsupported","reason":"local files do not expose a provider deep-link contract"},"deletion_tombstones":{"support":"supported"},"idempotency":{"support":"supported"},"mentions":{"support":"supported"},"offline_writes":{"support":"supported"},"optimistic_preconditions":{"support":"unsupported","reason":"the file protocol has no remote compare-and-swap primitive"},"permissions":{"support":"partial","reason":"owner filesystem permissions are preserved; collaborator ACLs are not modeled"},"portable_rich_text":{"support":"partial","reason":"portable Markdown is preserved; provider-native opaque blocks are unavailable"},"private_resources":{"support":"supported"},"reactions":{"support":"supported"},"revision_history":{"support":"unsupported","reason":"the reference folder retains current Markdown plus tombstones, not immutable history"},"watchers":{"support":"supported"},"webhooks":{"support":"unsupported","reason":"local filesystem changes do not expose webhooks"}}}}},"limitations":["event-driven while commandem daemon is running","current Markdown plus tombstones; no immutable remote revision history","filesystem-owner permissions only"],"file_modes":[{"id":"directory","label":"Markdown directory","transport":"local_markdown","scope":"selected directory: notes/ and comments/ only","conformance":"Local Markdown file and shared-runtime controls; no editor or live provider certification","limitations":["current Markdown and tombstones; no immutable remote revision history","filesystem-owner permissions only","attachment references are preserved; attachment files are not transferred"]},{"id":"obsidian_vault","label":"Obsidian vault files","transport":"local_markdown","scope":"existing vault's Commandem/notes and Commandem/comments only; unrelated notes and vault settings are not imported or changed","conformance":"deterministic file and shared-runtime controls; queued pull observations are synthetic, not an Obsidian application round trip","limitations":["file compatibility only; no Obsidian plugin API or Obsidian Sync integration","vault cloud/file replication is outside Commandem and must be reviewed separately","attachment references are preserved; attachment files and wiki-link rewriting are not provided","Commandem frontmatter must stay intact; Obsidian Properties rewrites are not certified","current Markdown and stable identities; immutable remote history and collaborator ACLs are unavailable"]}]}],"bindings":[],"operations":[],"inbox":[],"health":[],"conflicts":[],"receipts":[],"tombstones":[],"open":[{"name":"desktop_write_actions","reason":"the CLI has reviewed Local Markdown preview/apply; desktop binding setup and write actions remain unavailable"},{"name":"live_provider_round_trip","reason":"real providers require opt-in private-resource, credential-revocation, and API evidence"}]}}
    """#
    private static let populatedGoVector = #"""
    {"schema_version":1,"action":"contract","collaboration_sync":{"schema_version":1,"capability":"collaboration","availability":[{"action":"adapters","available":true},{"action":"bindings","available":true},{"action":"preview","available":true},{"action":"apply","available":true},{"action":"pull","available":true},{"action":"health","available":true},{"action":"conflicts","available":true},{"action":"receipts","available":true},{"action":"conformance","available":true}],"privacy":{"content_free":true,"local_only_default":true,"incognito_no_persist_no_sync":true,"outbound_review_required":true},"adapters":[{"id":"adversarial_fake","label":"Adversarial fake","status":"test_only","network":false,"test_only":true,"credential":"none","conformance":"deterministic reusable adapter suite","capabilities":{"schema_version":1,"provider":"adversarial_fake","evidence_revision":"adversarial-fake/v1","resources":{"comment":{"remote_kinds":["fake_comment"],"operations":{"create":{"support":"supported"},"delete":{"support":"supported"},"edit":{"support":"supported"},"react":{"support":"supported"},"read":{"support":"supported"},"reply":{"support":"supported"},"resolve":{"support":"supported"}},"fields":{"attachments":{"support":"supported"},"body":{"support":"supported"},"mentions":{"support":"supported"},"parent":{"support":"supported"},"reactions":{"support":"supported"},"resolved":{"support":"supported"},"visibility":{"support":"supported"}},"features":{"attachments":{"support":"supported"},"cursors":{"support":"supported"},"deletion_tombstones":{"support":"supported"},"idempotency":{"support":"supported"},"mentions":{"support":"supported"},"offline_writes":{"support":"supported"},"permissions":{"support":"supported"},"private_resources":{"support":"supported"},"reactions":{"support":"supported"}}},"note":{"remote_kinds":["fake_note"],"operations":{"create":{"support":"supported"},"delete":{"support":"supported"},"edit":{"support":"supported"},"read":{"support":"supported"}},"fields":{"attachments":{"support":"supported"},"body":{"support":"supported"},"mentions":{"support":"supported"},"title":{"support":"supported"},"visibility":{"support":"supported"}},"features":{"attachments":{"support":"supported"},"cursors":{"support":"supported"},"deletion_tombstones":{"support":"supported"},"idempotency":{"support":"supported"},"mentions":{"support":"supported"},"offline_writes":{"support":"supported"},"optimistic_preconditions":{"support":"supported"},"permissions":{"support":"supported"},"private_resources":{"support":"supported"},"revision_history":{"support":"supported"}}}}},"limitations":["test fixture only","no external provider or live authorization"]},{"id":"local_markdown","label":"Local Markdown","status":"reference","network":false,"test_only":false,"credential":"none","conformance":"reviewed outbox plus typed pull round trip","capabilities":{"schema_version":1,"provider":"local_markdown","evidence_revision":"local-markdown/v1","resources":{"comment":{"remote_kinds":["markdown_comment"],"operations":{"create":{"support":"supported"},"delete":{"support":"supported"},"edit":{"support":"supported"},"react":{"support":"supported"},"read":{"support":"supported"},"reply":{"support":"supported"},"resolve":{"support":"supported"}},"fields":{"attachments":{"support":"supported"},"body":{"support":"supported"},"mentions":{"support":"supported"},"parent":{"support":"supported"},"reactions":{"support":"supported"},"resolved":{"support":"supported"},"visibility":{"support":"supported"}},"features":{"attachments":{"support":"supported"},"cursors":{"support":"supported"},"deep_links":{"support":"unsupported","reason":"local files do not expose a provider deep-link contract"},"deletion_tombstones":{"support":"supported"},"idempotency":{"support":"supported"},"mentions":{"support":"supported"},"offline_writes":{"support":"supported"},"optimistic_preconditions":{"support":"unsupported","reason":"the file protocol has no remote compare-and-swap primitive"},"permissions":{"support":"partial","reason":"owner filesystem permissions are preserved; collaborator ACLs are not modeled"},"portable_rich_text":{"support":"partial","reason":"portable Markdown is preserved; provider-native opaque blocks are unavailable"},"private_resources":{"support":"supported"},"reactions":{"support":"supported"},"revision_history":{"support":"unsupported","reason":"the reference folder retains current Markdown plus tombstones, not immutable history"},"watchers":{"support":"supported"},"webhooks":{"support":"unsupported","reason":"local filesystem changes do not expose webhooks"}}},"note":{"remote_kinds":["markdown_note"],"operations":{"create":{"support":"supported"},"delete":{"support":"supported"},"edit":{"support":"supported"},"read":{"support":"supported"}},"fields":{"attachments":{"support":"supported"},"body":{"support":"supported"},"mentions":{"support":"supported"},"title":{"support":"supported"},"visibility":{"support":"supported"}},"features":{"attachments":{"support":"supported"},"cursors":{"support":"supported"},"deep_links":{"support":"unsupported","reason":"local files do not expose a provider deep-link contract"},"deletion_tombstones":{"support":"supported"},"idempotency":{"support":"supported"},"mentions":{"support":"supported"},"offline_writes":{"support":"supported"},"optimistic_preconditions":{"support":"unsupported","reason":"the file protocol has no remote compare-and-swap primitive"},"permissions":{"support":"partial","reason":"owner filesystem permissions are preserved; collaborator ACLs are not modeled"},"portable_rich_text":{"support":"partial","reason":"portable Markdown is preserved; provider-native opaque blocks are unavailable"},"private_resources":{"support":"supported"},"reactions":{"support":"supported"},"revision_history":{"support":"unsupported","reason":"the reference folder retains current Markdown plus tombstones, not immutable history"},"watchers":{"support":"supported"},"webhooks":{"support":"unsupported","reason":"local filesystem changes do not expose webhooks"}}}}},"limitations":["event-driven while commandem daemon is running","current Markdown plus tombstones; no immutable remote revision history","filesystem-owner permissions only"],"file_modes":[{"id":"directory","label":"Markdown directory","transport":"local_markdown","scope":"selected directory: notes/ and comments/ only","conformance":"Local Markdown file and shared-runtime controls; no editor or live provider certification","limitations":["current Markdown and tombstones; no immutable remote revision history","filesystem-owner permissions only","attachment references are preserved; attachment files are not transferred"]},{"id":"obsidian_vault","label":"Obsidian vault files","transport":"local_markdown","scope":"existing vault's Commandem/notes and Commandem/comments only; unrelated notes and vault settings are not imported or changed","conformance":"deterministic file and shared-runtime controls; queued pull observations are synthetic, not an Obsidian application round trip","limitations":["file compatibility only; no Obsidian plugin API or Obsidian Sync integration","vault cloud/file replication is outside Commandem and must be reviewed separately","attachment references are preserved; attachment files and wiki-link rewriting are not provided","Commandem frontmatter must stay intact; Obsidian Properties rewrites are not certified","current Markdown and stable identities; immutable remote history and collaborator ACLs are unavailable"]}]}],"bindings":[{"binding":{"id":"fixture-destination","connection":{"provider":"local_markdown","account":"fixture-account","profile":"fixture-profile"},"local_project_id":"fixture-project","remote_container":"/fixture/saved-destination","direction":"push","authority":"local_primary","mapping":{"version":"local-markdown/v1","kinds":{"comment":{"remote_kind":"markdown_comment","fields":{"attachments":"attachments","body":"body","mentions":"mentions","parent":"parent","reactions":"reactions","resolved":"resolved","visibility":"visibility"}},"note":{"remote_kind":"markdown_note","fields":{"attachments":"attachments","body":"body","mentions":"mentions","title":"title","visibility":"visibility"}}}}},"contract_digest":"sha256:d7cab585e30b9e0aad6049c46c820b11449174c3cb3a103ff9eac89af4f11bd8","capability_revision":"local-markdown/v1","credential_configured":true,"created_at":"2026-10-05T12:00:00Z","updated_at":"2026-10-05T12:00:00Z"}],"operations":[{"id":"capability-outbox-b3d6f8336bdc3349","binding_id":"fixture-destination","state":"queued","attempts":0,"source":{"kind":"note","id":"fixture-note","revision":"fixture-revision","target":{"kind":"project","project_id":"fixture-project","object_id":"fixture-project"},"tombstone":false,"visibility":"project"},"action":"create","preview_digest":"sha256:8f56e26d9c3e11be1d5858134ee741fd4851cdfe4ccb3dda024a5edff0a6f6bb","review_digest":"sha256:8b132498da3cba74d331ddf9c6d0240db251c446220fb12999c505344ddbcb8c","updated_at":"2026-10-05T12:00:00Z"}],"inbox":[],"health":[{"binding_id":"fixture-destination","state":"healthy","queued":1,"retrying":0,"failed":0,"pending_inbox":0,"pending_conflicts":0,"updated_at":"2026-10-05T12:00:00Z"}],"conflicts":[],"receipts":[],"tombstones":[],"open":[{"name":"desktop_write_actions","reason":"the CLI has reviewed Local Markdown preview/apply; desktop binding setup and write actions remain unavailable"},{"name":"live_provider_round_trip","reason":"real providers require opt-in private-resource, credential-revocation, and API evidence"}]}}
    """#
}

private final class MobileDestinationsURLProtocol: URLProtocol {
    private static let lock = NSLock()
    nonisolated(unsafe) private static var captured: [URLRequest] = []
    nonisolated(unsafe) private static var body = Data()
    nonisolated(unsafe) private static var status = 200
    nonisolated(unsafe) private static var failure: Error?
    nonisolated(unsafe) private static var hold = false
    nonisolated(unsafe) private static var held: [MobileDestinationsURLProtocol] = []
    nonisolated(unsafe) private static var stopped = 0
    private var cancelled = false
    private var stopWitness: XCTestExpectation?
    private var lifecycle: [String] = []

    static var requests: [URLRequest] { lock.withLock { captured } }
    static var stoppedCount: Int { lock.withLock { stopped } }
    var cancellationLifecycle: [String] { Self.lock.withLock { lifecycle } }

    static func heldRequest(observingStop witness: XCTestExpectation) -> MobileDestinationsURLProtocol? {
        lock.withLock {
            guard held.count == 1, let request = held.first, !request.cancelled else { return nil }
            request.stopWitness = witness
            return request
        }
    }

    func recordCancellationEvent(_ event: String) { Self.lock.withLock { lifecycle.append(event) } }

    static func reset() {
        lock.withLock {
            captured = []; body = Data(); status = 200; failure = nil
            hold = false; held = []; stopped = 0
        }
    }

    static func respond(status: Int = 200, body: Data, hold: Bool = false) {
        lock.withLock { self.status = status; self.body = body; self.failure = nil; self.hold = hold }
    }

    static func fail(_ error: Error) { lock.withLock { failure = error; hold = false } }

    static func releaseHeld() {
        let pending = lock.withLock { let pending = held; held = []; return pending }
        pending.forEach { $0.finish() }
    }

    override class func canInit(with request: URLRequest) -> Bool {
        request.url?.host == "mobile-destinations.invalid"
    }

    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let held = Self.lock.withLock {
            lifecycle.append("start_loading")
            Self.captured.append(request)
            if Self.hold { Self.held.append(self); return true }
            return false
        }
        if !held { finish() }
    }

    private func finish() {
        let response = Self.lock.withLock { (cancelled, Self.status, Self.body, Self.failure) }
        guard !response.0 else { return }
        if let error = response.3 { client?.urlProtocol(self, didFailWithError: error); return }
        guard let url = request.url,
              let http = HTTPURLResponse(url: url, statusCode: response.1, httpVersion: "HTTP/1.1", headerFields: ["Cache-Control": "no-store"]) else { return }
        client?.urlProtocol(self, didReceive: http, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: response.2)
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {
        let witness = Self.lock.withLock {
            cancelled = true
            Self.stopped += 1
            lifecycle.append("stop_loading")
            let witness = stopWitness
            stopWitness = nil
            return witness
        }
        witness?.fulfill()
    }
}
