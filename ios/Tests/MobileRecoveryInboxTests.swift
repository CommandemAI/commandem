import CollaborationSyncContract
import Foundation
import XCTest
@testable import Commandem

@MainActor
final class MobileRecoveryInboxTests: XCTestCase {
    override func setUp() {
        super.setUp()
        MobileRecoveryInboxURLProtocol.reset()
        XCTAssertTrue(URLProtocol.registerClass(MobileRecoveryInboxURLProtocol.self))
        MobileTransport.useSession(protocolClasses: [MobileRecoveryInboxURLProtocol.self])
    }

    override func tearDown() {
        URLProtocol.unregisterClass(MobileRecoveryInboxURLProtocol.self)
        MobileTransport.useSession(protocolClasses: [])
        MobileRecoveryInboxURLProtocol.reset()
        super.tearDown()
    }

    func testAuthenticatedGETRetainsSharedContractWithoutProjectOrMutationArguments() async throws {
        let api = CommandemAPI(baseURL: " https://mobile-recovery.invalid/ ", token: "fixture-token", demo: false)
        let retry = mobileRecoveryEntry(id: "retained-retry", state: "retry", attempts: 2)
        let conflict = mobileRecoveryEntry(id: "retained-conflict", state: "pending")
        MobileRecoveryInboxURLProtocol.respond(body: try mobileRecoveryData(retries: [retry], conflicts: [conflict]))
        let envelope = try await api.recoveryInbox()
        let request = try XCTUnwrap(MobileRecoveryInboxURLProtocol.requests.first)
        XCTAssertEqual(request.url?.absoluteString, "https://mobile-recovery.invalid/api/collaboration/recovery-inbox")
        XCTAssertEqual(request.httpMethod, "GET")
        XCTAssertEqual(request.timeoutInterval, 15)
        XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"), "Bearer fixture-token")
        XCTAssertNil(request.httpBody)
        XCTAssertNil(request.url?.query)
        XCTAssertEqual(MobileRecoveryInboxURLProtocol.requests.count, 1)
        XCTAssertEqual(envelope.recoveryInbox.retries.map(\.id), ["retained-retry"])
        XCTAssertEqual(envelope.recoveryInbox.conflicts.map(\.id), ["retained-conflict"])
        XCTAssertEqual(envelope.recoveryInbox.retries.first?.attempts, 2)
        XCTAssertEqual(envelope.recoveryInbox.conflicts.first?.unknown, ["base_revision", "remote_id", "at"])
        XCTAssertEqual(api.recoveryInboxContext, api.destinationsContext)
    }

    func testActualGETMustInvokeStaticDecoderInsteadOfPlainDecodableAdmission() async throws {
        let api = CommandemAPI(baseURL: "https://mobile-recovery.invalid", token: "fixture-token", demo: false)
        let retry = mobileRecoveryEntry(id: "retry", state: "retry", attempts: 0)
        let conflict = mobileRecoveryEntry(id: "conflict", state: "pending")
        var badRetry = retry
        badRetry["state"] = "pending"
        var badConflict = conflict
        badConflict["state"] = "retry"
        var negativeAttempts = retry
        negativeAttempts["attempts"] = -1
        var emptyID = retry
        emptyID["id"] = ""
        var emptyBinding = retry
        emptyBinding["binding_id"] = ""
        var emptyMechanism = retry
        emptyMechanism["mechanism"] = ""
        var emptyTrigger = retry
        emptyTrigger["trigger"] = ""
        var oversized = try mobileRecoveryData()
        oversized.append(Data(repeating: 0x20, count: CollaborationRecoveryInboxEnvelope.byteLimit + 1 - oversized.count))
        let invalid: [(String, Data)] = [
            ("outer schema", try mobileRecoveryData(schema: 2)),
            ("inner schema", try mobileRecoveryData(inboxSchema: 2)),
            ("retry state", try mobileRecoveryData(retries: [badRetry])),
            ("conflict state", try mobileRecoveryData(conflicts: [badConflict])),
            ("negative attempts", try mobileRecoveryData(retries: [negativeAttempts])),
            ("duplicate retry IDs", try mobileRecoveryData(retries: [retry, retry])),
            ("duplicate conflict IDs", try mobileRecoveryData(conflicts: [conflict, conflict])),
            ("empty ID", try mobileRecoveryData(retries: [emptyID])),
            ("empty binding", try mobileRecoveryData(retries: [emptyBinding])),
            ("empty mechanism", try mobileRecoveryData(retries: [emptyMechanism])),
            ("empty trigger", try mobileRecoveryData(retries: [emptyTrigger])),
            ("oversized valid JSON", oversized),
        ]
        for (name, data) in invalid {
            // This opposite control makes bypassing the shared validator
            // observable: all of these fixtures satisfy plain Decodable.
            XCTAssertNoThrow(try JSONDecoder().decode(CollaborationRecoveryInboxEnvelope.self, from: data), name)
            XCTAssertThrowsError(try CollaborationRecoveryInboxEnvelope.decode(data), name)
            MobileRecoveryInboxURLProtocol.respond(body: data)
            let model = MobileRecoveryInboxModel()
            await model.refresh(api)
            XCTAssertEqual(model.state, .failed, name)
            XCTAssertEqual(model.errorMessage, "The Mac returned incompatible recovery evidence.", name)
            XCTAssertTrue(model.document.isEmpty, name)
        }
        XCTAssertEqual(MobileRecoveryInboxURLProtocol.requests.count, invalid.count)
    }

    func testActualHTTPAndMalformedFailuresHaveContentFreeDiagnostics() async throws {
        let api = CommandemAPI(baseURL: "https://mobile-recovery.invalid", token: "fixture-token", demo: false)
        for status in [401, 404, 503] {
            MobileRecoveryInboxURLProtocol.respond(status: status, body: Data(#"{"error":"private-response-canary"}"#.utf8))
            let model = MobileRecoveryInboxModel()
            await model.refresh(api)
            XCTAssertEqual(model.state, status == 404 ? .unavailable : .failed)
            XCTAssertFalse(model.errorMessage?.contains("private-response-canary") ?? true)
            XCTAssertTrue(model.document.isEmpty)
            XCTAssertNotNil(model.errorMessage)
        }
        MobileRecoveryInboxURLProtocol.respond(body: Data("not-json private-response-canary".utf8))
        let malformed = MobileRecoveryInboxModel()
        await malformed.refresh(api)
        XCTAssertEqual(malformed.state, .failed)
        XCTAssertEqual(malformed.errorMessage, "The Mac returned incompatible recovery evidence.")
        MobileRecoveryInboxURLProtocol.fail(APIError.message("private-transport-canary"))
        let transport = MobileRecoveryInboxModel()
        await transport.refresh(api)
        XCTAssertEqual(transport.state, .failed)
        XCTAssertEqual(transport.errorMessage, "Recovery evidence could not be loaded. Check the connection and try again.")
        XCTAssertTrue(transport.document.isEmpty)
        XCTAssertEqual(MobileRecoveryInboxURLProtocol.requests.count, 5)
    }

    func testDemoIsExplicitSyntheticEvidenceAndUsesZeroHTTPRequests() async {
        let api = CommandemAPI(baseURL: "https://mobile-recovery.invalid", token: "fixture-token", demo: true)
        let model = MobileRecoveryInboxModel()
        await model.refresh(api)
        XCTAssertEqual(model.state, .ready)
        XCTAssertTrue(model.demo)
        XCTAssertTrue(model.document.contains("demo-conflict"))
        XCTAssertTrue(model.document.contains("Retries: 0 retained, showing 0"))
        XCTAssertTrue(model.document.contains("Conflicts: 1 retained, showing 1"))
        XCTAssertTrue(model.document.contains("Base revision: Unknown"))
        XCTAssertTrue(MobileRecoveryInboxURLProtocol.requests.isEmpty)
    }

    func testCapturedAPIContextDistinguishesCredentialBytesWithoutDisplayingSecrets() {
        let composed = CommandemAPI(baseURL: "https://mobile-recovery.invalid", token: "caf\u{e9}", demo: false)
        let decomposed = CommandemAPI(baseURL: "https://mobile-recovery.invalid", token: "cafe\u{301}", demo: false)
        XCTAssertEqual(composed.token, decomposed.token)
        XCTAssertNotEqual(composed.recoveryInboxContext, decomposed.recoveryInboxContext)
        XCTAssertEqual(String(reflecting: composed.recoveryInboxContext), "MobileDestinationsContext(redacted)")
        let changed = CommandemAPI(baseURL: "https://mobile-recovery.invalid", token: "different-fixture-token", demo: false)
        XCTAssertNotEqual(composed.recoveryInboxContext, changed.recoveryInboxContext)
    }

    func testHeldActualGETCannotPublishAfterReset() async throws {
        let api = CommandemAPI(baseURL: "https://mobile-recovery.invalid", token: "fixture-token", demo: false)
        MobileRecoveryInboxURLProtocol.respond(body: try mobileRecoveryData(conflicts: [mobileRecoveryEntry(id: "late", state: "pending")]), hold: true)
        let model = MobileRecoveryInboxModel()
        let pending = Task { await model.refresh(api) }
        await waitForActualRecoveryRequest()
        XCTAssertEqual(model.state, .loading)
        model.reset()
        MobileRecoveryInboxURLProtocol.releaseHeld()
        await pending.value
        XCTAssertEqual(model.state, .idle)
        XCTAssertTrue(model.document.isEmpty)
        XCTAssertNil(model.errorMessage)
        XCTAssertFalse(model.demo)
    }

    func testCancelledActualGETStopsTransportWithoutPublishingFailure() async throws {
        let api = CommandemAPI(baseURL: "https://mobile-recovery.invalid", token: "fixture-token", demo: false)
        MobileRecoveryInboxURLProtocol.respond(body: try mobileRecoveryData(conflicts: [mobileRecoveryEntry(id: "cancelled", state: "pending")]), hold: true)
        let model = MobileRecoveryInboxModel()
        let pending = Task { await model.refresh(api) }
        await waitForActualRecoveryRequest()
        let stopped = expectation(description: "held recovery GET actually stops")
        let transport = try XCTUnwrap(MobileRecoveryInboxURLProtocol.heldRequest(observingStop: stopped))
        pending.cancel()
        await pending.value
        XCTAssertEqual(model.state, .idle)
        XCTAssertTrue(model.document.isEmpty)
        XCTAssertNil(model.errorMessage)
        // Awaiting the Swift task and URLProtocol.stopLoading are separate
        // observations; require an actual transport stop witness as well.
        await fulfillment(of: [stopped], timeout: 2)
        XCTAssertTrue(transport.stopped)
    }

    func testVerifiedEmptyAndUnconfiguredAreDifferentAndDoNotRetainOldEvidence() async throws {
        let service = MobileRecoveryInboxFixtureService()
        service.value = try mobileRecoveryEnvelope(conflicts: [mobileRecoveryEntry(id: "current", state: "pending")])
        let model = MobileRecoveryInboxModel()
        await model.refresh(service)
        XCTAssertEqual(model.state, .ready)
        service.value = try mobileRecoveryEnvelope()
        await model.refresh(service)
        XCTAssertEqual(model.state, .empty)
        XCTAssertTrue(model.document.contains("None retained in this snapshot."))
        XCTAssertFalse(model.document.contains("ID: current"))
        service.recoveryInboxContext = mobileRecoveryContext(configured: false)
        await model.refresh(service)
        XCTAssertEqual(model.state, .unavailable)
        XCTAssertTrue(model.document.isEmpty)
        XCTAssertEqual(service.requestCount, 2)
    }

    func testFailedRefreshClearsEvidenceInsteadOfCertifyingStaleSnapshot() async throws {
        let service = MobileRecoveryInboxFixtureService()
        service.value = try mobileRecoveryEnvelope(conflicts: [mobileRecoveryEntry(id: "old", state: "pending")])
        let model = MobileRecoveryInboxModel()
        await model.refresh(service)
        service.failure = APIError.message("private-error-canary")
        await model.refresh(service)
        XCTAssertEqual(model.state, .failed)
        XCTAssertTrue(model.document.isEmpty)
        XCTAssertFalse(model.errorMessage?.contains("private-error-canary") ?? true)
    }

    func testSameContextLoadingIsSingleFlightAndActuallyDeliversOneRead() async throws {
        let service = MobileRecoveryInboxFixtureService()
        service.hold = true
        let model = MobileRecoveryInboxModel()
        let pending = Task { await model.refresh(service) }
        await service.waitForRequest()
        await model.refresh(service)
        XCTAssertEqual(service.requestCount, 1)
        XCTAssertEqual(model.state, .loading)
        service.completeHeld(.success(try mobileRecoveryEnvelope()))
        await pending.value
        XCTAssertEqual(model.state, .empty)
    }

    func testResetOrChangedContextSupersedesHeldSuccessAndFailure() async throws {
        for fail in [false, true] {
            for transition in ["reset", "profile", "credential", "url"] {
                let service = MobileRecoveryInboxFixtureService()
                service.hold = true
                let model = MobileRecoveryInboxModel()
                let old = Task { await model.refresh(service) }
                await service.waitForRequest()
                if transition == "reset" { model.reset() }
                else { service.recoveryInboxContext = mobileRecoveryContext(profile: transition == "profile" ? "new-profile" : "fixture-profile", url: transition == "url" ? "https://new.invalid" : "https://fixture.invalid", credential: transition == "credential" ? 2 : 1) }
                service.hold = false
                service.value = try mobileRecoveryEnvelope(conflicts: [mobileRecoveryEntry(id: "new-evidence", state: "pending")])
                await model.refresh(service)
                XCTAssertEqual(service.requestCount, 2, transition)
                if fail { service.completeHeld(.failure(APIError.message("obsolete-private-error"))) }
                else { service.completeHeld(.success(try mobileRecoveryEnvelope(conflicts: [mobileRecoveryEntry(id: "old-evidence", state: "pending")]))) }
                await old.value
                XCTAssertEqual(model.state, .ready, transition)
                XCTAssertTrue(model.document.contains("ID: new-evidence"), transition)
                XCTAssertFalse(model.document.contains("old-evidence"), transition)
                XCTAssertNil(model.errorMessage, transition)
            }
        }
    }

    func testChangedTokenOrProfileWithoutReplacementReadRejectsLateSuccessAndError() async throws {
        for fail in [false, true] {
            for transition in ["profile", "credential"] {
                let service = MobileRecoveryInboxFixtureService()
                service.hold = true
                let model = MobileRecoveryInboxModel()
                let pending = Task { await model.refresh(service) }
                await service.waitForRequest()
                service.recoveryInboxContext = mobileRecoveryContext(profile: transition == "profile" ? "different-profile" : "fixture-profile", credential: transition == "credential" ? 2 : 1)
                if fail { service.completeHeld(.failure(APIError.message("obsolete-private-error"))) }
                else { service.completeHeld(.success(try mobileRecoveryEnvelope(conflicts: [mobileRecoveryEntry(id: "late", state: "pending")]))) }
                await pending.value
                XCTAssertEqual(model.state, .unavailable, transition)
                XCTAssertTrue(model.document.isEmpty, transition)
                XCTAssertEqual(model.errorMessage, "The Mac connection changed. Load its recovery evidence again.")
            }
        }
    }

    func testCancellationIgnoringServiceCannotPublishLateEvidence() async throws {
        let service = MobileRecoveryInboxFixtureService()
        service.hold = true
        let model = MobileRecoveryInboxModel()
        let pending = Task { await model.refresh(service) }
        await service.waitForRequest()
        pending.cancel()
        service.completeHeld(.success(try mobileRecoveryEnvelope(conflicts: [mobileRecoveryEntry(id: "late", state: "pending")])))
        await pending.value
        XCTAssertEqual(model.state, .idle)
        XCTAssertTrue(model.document.isEmpty)
        XCTAssertNil(model.errorMessage)
    }

    func testDocumentPreservesUnknownsEscapesControlsAndNeverInfersJoins() throws {
        var entry = mobileRecoveryEntry(id: "line\n\u{1b}\u{202e}", state: "pending")
        entry["source_id"] = "source\r\u{0}"
        entry["provider"] = "invented-provider"
        entry["account"] = "invented-account"
        entry["project_id"] = "invented-project"
        entry["health"] = "healthy"
        let document = MobileRecoveryInboxDocument.render(try mobileRecoveryEnvelope(conflicts: [entry]).recoveryInbox)
        XCTAssertTrue(document.contains("ID: line\\u{a}\\u{1b}\\u{202e}"))
        XCTAssertTrue(document.contains("Source ID: source\\u{d}\\u{0}"))
        XCTAssertTrue(document.contains("Base revision: Unknown"))
        XCTAssertTrue(document.contains("Remote ID: Unknown"))
        XCTAssertTrue(document.contains("Recorded at: Unknown"))
        XCTAssertTrue(document.contains("Attempts (retained): Unknown"))
        XCTAssertTrue(document.contains("Unknown fields: base_revision, remote_id, at"))
        XCTAssertTrue(document.contains("not project-filtered"))
        XCTAssertTrue(document.contains("It never retries delivery or resolves a conflict."))
        for invented in ["invented-provider", "invented-account", "invented-project", "Provider:", "Account:", "Project:", "Health:"] {
            XCTAssertFalse(document.contains(invented), invented)
        }
        XCTAssertFalse(document.unicodeScalars.contains { $0.value == 0 || $0.value == 0x1b || $0.value == 0x202e || $0.value == 0x0d })
    }

    func testDocumentBoundsEachSectionEvidenceAndUnknownNames() throws {
        let retries = (0..<45).map { mobileRecoveryEntry(id: "retry-\($0)", state: "retry", attempts: 0) }
        let conflicts = (0..<45).map { mobileRecoveryEntry(id: "conflict-\($0)", state: "pending") }
        let document = MobileRecoveryInboxDocument.render(try mobileRecoveryEnvelope(retries: retries, conflicts: conflicts).recoveryInbox)
        for section in ["Retries", "Conflicts"] { XCTAssertTrue(document.contains("\(section): 45 retained, showing 40")) }
        for prefix in ["retry", "conflict"] {
            XCTAssertTrue(document.contains("ID: \(prefix)-39\n"))
            XCTAssertFalse(document.contains("ID: \(prefix)-40\n"))
        }
        XCTAssertEqual(document.components(separatedBy: "[Entry list truncated; inspect remaining evidence on the Mac]").count - 1, 2)
        var bounded = mobileRecoveryEntry(id: "pairs", state: "pending")
        bounded["evidence"] = (0..<10).map { ["name": "pair-\($0)", "value": "value"] }
        bounded["unknown"] = (0..<34).map { "unknown-\($0)" }
        let details = MobileRecoveryInboxDocument.render(try mobileRecoveryEnvelope(conflicts: [bounded]).recoveryInbox)
        XCTAssertTrue(details.contains("pair-7: value"))
        XCTAssertFalse(details.contains("pair-8:"))
        XCTAssertTrue(details.contains("[Evidence pairs truncated]"))
        XCTAssertTrue(details.contains("unknown-31"))
        XCTAssertFalse(details.contains("unknown-32"))
        XCTAssertTrue(details.contains("[Unknown-field list truncated]"))
    }

    func testDocumentFieldAndTotalByteCapsRetainValidUTF8AndExplicitNotices() throws {
        var entry = mobileRecoveryEntry(id: "long", state: "pending")
        entry["source_id"] = String(repeating: "\u{1f642}", count: 400)
        let fieldDocument = MobileRecoveryInboxDocument.render(try mobileRecoveryEnvelope(conflicts: [entry]).recoveryInbox)
        let line = try XCTUnwrap(fieldDocument.components(separatedBy: "\n").first { $0.hasPrefix("Source ID: ") })
        let field = String(line.dropFirst("Source ID: ".count))
        XCTAssertLessThanOrEqual(field.utf8.count, MobileRecoveryInboxDocument.fieldLimit)
        XCTAssertTrue(field.hasSuffix(" [Field truncated]"))
        let long = String(repeating: "\u{e9}", count: 300)
        for key in ["binding_id", "source_kind", "source_id", "trigger", "mechanism", "at", "local_revision", "base_revision", "remote_id", "remote_revision"] { entry[key] = long }
        entry["evidence"] = (0..<8).map { ["name": "\($0)" + long, "value": long] }
        let entries = (0..<40).map { index -> [String: Any] in var copy = entry; copy["id"] = "bounded-\(index)"; return copy }
        let document = MobileRecoveryInboxDocument.render(try mobileRecoveryEnvelope(conflicts: entries).recoveryInbox)
        XCTAssertLessThanOrEqual(document.utf8.count, MobileRecoveryInboxDocument.byteLimit)
        XCTAssertTrue(document.hasSuffix("\n[Document truncated; inspect remaining evidence on the Mac]"))
        XCTAssertNotNil(String(data: Data(document.utf8), encoding: .utf8))
    }

    private func waitForActualRecoveryRequest() async {
        for _ in 0..<1000 {
            if !MobileRecoveryInboxURLProtocol.requests.isEmpty { return }
            try? await Task.sleep(nanoseconds: 1_000_000)
        }
        XCTFail("authenticated recovery GET was not actually delivered")
    }
}

private func mobileRecoveryEntry(id: String, state: String, attempts: Int? = nil) -> [String: Any] {
    var entry: [String: Any] = ["id": id, "binding_id": "fixture-binding", "source_kind": "note", "source_id": "fixture-note",
        "trigger": state == "retry" ? "delivery_failure" : "conflict_detected", "mechanism": "retained_fixture_evidence", "state": state,
        "at": "", "local_revision": "fixture-local", "base_revision": "", "remote_id": "", "remote_revision": "fixture-remote",
        "evidence": [], "unknown": ["base_revision", "remote_id", "at"]]
    if let attempts { entry["attempts"] = attempts }
    return entry
}

private func mobileRecoveryData(retries: [[String: Any]] = [], conflicts: [[String: Any]] = [], schema: Int = 1, inboxSchema: Int = 1) throws -> Data {
    try JSONSerialization.data(withJSONObject: ["schema_version": schema,
        "recovery_inbox": ["schema_version": inboxSchema, "retries": retries, "conflicts": conflicts]], options: [.sortedKeys])
}

private func mobileRecoveryEnvelope(retries: [[String: Any]] = [], conflicts: [[String: Any]] = []) throws -> CollaborationRecoveryInboxEnvelope {
    try CollaborationRecoveryInboxEnvelope.decode(mobileRecoveryData(retries: retries, conflicts: conflicts))
}

private func mobileRecoveryContext(profile: String = "fixture-profile", url: String = "https://fixture.invalid", credential: UInt8 = 1, configured: Bool = true) -> MobileDestinationsContext {
    MobileDestinationsContext(profileID: profile, baseURL: url, configured: configured, demo: false, credentialFingerprint: Data([credential]))
}

@MainActor
private final class MobileRecoveryInboxFixtureService: MobileRecoveryInboxServing {
    var recoveryInboxContext = mobileRecoveryContext()
    var value: CollaborationRecoveryInboxEnvelope?
    var failure: Error?
    var hold = false
    private(set) var requestCount = 0
    private var continuation: CheckedContinuation<CollaborationRecoveryInboxEnvelope, Error>?

    func recoveryInbox() async throws -> CollaborationRecoveryInboxEnvelope {
        requestCount += 1
        if hold { return try await withCheckedThrowingContinuation { continuation = $0 } }
        if let failure { throw failure }
        return try XCTUnwrap(value)
    }

    func waitForRequest() async {
        for _ in 0..<500 { if continuation != nil { return }; await Task.yield() }
        XCTFail("held recovery read was not actually delivered")
    }

    func completeHeld(_ result: Result<CollaborationRecoveryInboxEnvelope, Error>) {
        let held = continuation
        continuation = nil
        XCTAssertNotNil(held)
        held?.resume(with: result)
    }
}

private final class MobileRecoveryInboxURLProtocol: URLProtocol {
    private static let lock = NSLock()
    nonisolated(unsafe) private static var captured: [URLRequest] = []
    nonisolated(unsafe) private static var responseData = Data()
    nonisolated(unsafe) private static var responseStatus = 200
    nonisolated(unsafe) private static var responseFailure: Error?
    nonisolated(unsafe) private static var hold = false
    nonisolated(unsafe) private static var held: [MobileRecoveryInboxURLProtocol] = []
    private var cancelled = false
    private var stopWitness: XCTestExpectation?
    private var snapshot: (Int, Data, Error?) = (200, Data(), nil)

    static var requests: [URLRequest] { lock.withLock { captured } }
    var stopped: Bool { Self.lock.withLock { cancelled } }

    static func reset() {
        lock.withLock { captured = []; responseData = Data(); responseStatus = 200; responseFailure = nil; hold = false; held = [] }
    }

    static func respond(status: Int = 200, body: Data, hold: Bool = false) {
        lock.withLock { responseStatus = status; responseData = body; responseFailure = nil; self.hold = hold }
    }

    static func fail(_ error: Error) { lock.withLock { responseFailure = error; hold = false } }

    static func heldRequest(observingStop witness: XCTestExpectation) -> MobileRecoveryInboxURLProtocol? {
        lock.withLock {
            guard held.count == 1, let request = held.first, !request.cancelled else { return nil }
            request.stopWitness = witness
            return request
        }
    }

    static func releaseHeld() {
        let pending = lock.withLock { let pending = held; held = []; return pending }
        pending.forEach { $0.finish() }
    }

    override class func canInit(with request: URLRequest) -> Bool { request.url?.host == "mobile-recovery.invalid" }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let shouldHold = Self.lock.withLock {
            Self.captured.append(request)
            snapshot = (Self.responseStatus, Self.responseData, Self.responseFailure)
            if Self.hold { Self.held.append(self); return true }
            return false
        }
        if !shouldHold { finish() }
    }

    private func finish() {
        let response = Self.lock.withLock { (cancelled, snapshot) }
        guard !response.0 else { return }
        if let error = response.1.2 { client?.urlProtocol(self, didFailWithError: error); return }
        guard let url = request.url,
              let http = HTTPURLResponse(url: url, statusCode: response.1.0, httpVersion: "HTTP/1.1", headerFields: ["Cache-Control": "no-store"]) else { return }
        client?.urlProtocol(self, didReceive: http, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: response.1.1)
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {
        let witness = Self.lock.withLock {
            cancelled = true
            let witness = stopWitness
            stopWitness = nil
            return witness
        }
        witness?.fulfill()
    }
}
