import Foundation
import Observation
import XCTest
@testable import CommandemMenuBar

// AUTHOR ONLY. Private named defaults/journal admission precedes model/events.
// Existing DEBUG helpers + real handle/ready, no start/session event/backdoor.
private final class UnavailableWriteCount: @unchecked Sendable {
    private let lock = NSLock()
    private var count = 0
    func increment() { lock.lock(); count += 1; lock.unlock() }
    var value: Int { lock.lock(); defer { lock.unlock() }; return count }
}

@MainActor
final class ChatHistoryReadingUnavailableTests: XCTestCase {
    @MainActor private final class Fixture {
        static var constructedModels = 0
        static var handledEvents = 0
        let chat: CommandemChat
        let project = "fixture-ui-" + UUID().uuidString
        let cliProject = "fixture-cli-" + UUID().uuidString
        let session = "fixture-session-" + UUID().uuidString
        let path = "/fixture/commandem-never-executed"
        var ownerQueries = 0, executableQueries = 0
        var executableValid = true
        var rejectAtQuery: Int?
        var presentationGeneration = 1
        var history: ChatHistoryPresentation!
        init(admitted: Bool) throws {
            guard admitted else {
                throw NSError(domain: "HistoryUnavailableFixture", code: 1,
                    userInfo: [NSLocalizedDescriptionKey: "INSTRUMENT_INVALID: PRIVATE_ADMISSION_REQUIRED"])
            }
            chat = CommandemChat()
            Self.constructedModels += 1
            chat.registryProject = cliProject
            chat.registryAgent = "codex"
            chat.registryPreferenceKey = "history-unavailable-" + UUID().uuidString
            chat.setLastStartArgsForTesting(commandemPath: path, project: cliProject, agent: "codex")
            chat.testPrepareForStart(resume: nil, fork: false, project: cliProject)
            try send(["event": "hello", "provider": "codex", "project": cliProject, "account": "default"])
            chat.testSetSessionID(session) // existing direct setter; no session prefs handler
            XCTAssertNil(chat.processIdentifierForTesting)
            XCTAssertFalse(chat.autoContinue)
            XCTAssertNil(chat.pendingResend)
            for index in 0..<2 {
                try send(["event": "message", "role": "assistant", "text": "fixture saved row \(index)",
                    "historical": true, "source_id": "fixture-source-\(index)", "record_revision": "fixture-revision-\(index)"])
            }
            try send(["event": "history_page", "provider": "codex", "history_page": [
                "schema_version": 1, "provider": "codex", "account": "default", "session": session,
                "representation": "response_item", "source_current": true, "rows": [Any](),
                "has_more": true, "next_cursor": "fixture-before", "body_preview_limited": false,
                "accounting": ["lookup_unbounded": true, "lookup_microseconds": 0, "source_bytes": 1,
                    "metadata_bytes": 1, "witness_bytes": 1, "discovery_bytes": 1, "decoded_records": 2]]])
            try send(["event": "ready"])
            _ = try XCTUnwrap(chat.savedHistory, "Fixture must deliver real typed replay/metadata/ready admission")
            history = ChatHistoryPresentation(currentOwner: { [weak self] in
                guard let self else { return nil }
                self.ownerQueries += 1
                return .init(chat: self.chat, project: self.project,
                    presentationGeneration: self.presentationGeneration, executable: self.path,
                    commandemIdentity: "fixture-cli-identity", placement: .unqualified)
            }, validateExecutable: { [weak self] in
                guard let self else { return false }
                self.executableQueries += 1
                return self.executableValid && (self.rejectAtQuery.map { self.executableQueries < $0 } ?? true)
            })
            history.configure(chat: chat, project: project)
            XCTAssertTrue(history.isAvailable)
        }
        func send(_ event: [String: Any]) throws {
            let data = try JSONSerialization.data(withJSONObject: event)
            XCTAssertEqual(try JSONDecoder().decode(ChatEvent.self, from: data).event,
                           event["event"] as? String, "INSTRUMENT_INVALID: typed envelope")
            Self.handledEvents += 1
            chat.handle(data)
        }
        func browse() {
            history.browseSavedHistory()
            XCTAssertTrue(history.isBrowsing)
            XCTAssertEqual(history.displayedMessages.count, 2)
            XCTAssertEqual(history.batch?.scope?.project, cliProject, "UI and CLI project identities remain separate")
        }
        func revokeSource() throws {
            try send(["event": "message", "role": "assistant", "text": "untyped fixture record", "historical": true])
            XCTAssertNil(chat.savedHistory)
        }
        func close() { history.deactivate() }
    }

    private var root: URL!
    private var rootOwned = false
    private var suite: String!
    private var defaults: UserDefaults!
    private var suiteOwned = false
    private var priorDefaults: UserDefaults?
    private var priorJournal: URL?
    private var overridesInstalled = false
    private var fixtures: [Fixture] = []

    override func setUpWithError() throws {
        try super.setUpWithError()
        guard NSClassFromString("XCTestCase") != nil, !ChatTrace.enabled else {
            throw invalid("XCTEST_TRACE_ISOLATION_REQUIRED")
        }
        root = FileManager.default.temporaryDirectory
            .appendingPathComponent("chat-history-unavailable-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        rootOwned = true
        suite = "commandem-chat-history-unavailable-" + UUID().uuidString
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        guard defaults.persistentDomain(forName: suite)?.isEmpty != false else {
            throw invalid("NAMED_SUITE_NOT_FRESH")
        }
        suiteOwned = true
        priorDefaults = TestPrefsOverride.active
        priorJournal = InteractionEventJournal.pathOverride
        InteractionEventJournal.flushForTesting()
        TestPrefsOverride.active = defaults
        InteractionEventJournal.pathOverride = root.appendingPathComponent("interaction.jsonl")
        overridesInstalled = true
        defaults.set(ChatLifecyclePrefs.ResumeUnsent.chip.rawValue,
                     forKey: ChatLifecyclePrefs.resumeUnsentKey)
        defaults.set(false, forKey: "commandem.chatSmartReplies")
    }
    override func tearDownWithError() throws {
        for fixture in fixtures {
            fixture.close()
            fixture.chat.stop() // all Process handles nil; while private overrides own writes
        }
        fixtures.removeAll()
        if overridesInstalled {
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = priorJournal
            TestPrefsOverride.active = priorDefaults
            overridesInstalled = false
        }
        if suiteOwned {
            defaults.removePersistentDomain(forName: suite)
            suiteOwned = false
        }
        if rootOwned {
            try FileManager.default.removeItem(at: root)
            rootOwned = false
        }
        try super.tearDownWithError()
    }
    private func invalid(_ reason: String) -> NSError {
        NSError(domain: "HistoryUnavailableFixture", code: 1,
                userInfo: [NSLocalizedDescriptionKey: "INSTRUMENT_INVALID: " + reason])
    }
    private func fixture() throws -> Fixture {
        let admitted = overridesInstalled && rootOwned && suiteOwned
            && TestPrefsOverride.active === defaults
            && InteractionEventJournal.pathOverride == root.appendingPathComponent("interaction.jsonl")
        let value = try Fixture(admitted: admitted)
        fixtures.append(value)
        return value
    }
    func testRejectedFixtureAdmissionConstructsNoChatOrEvent() throws {
        let models = Fixture.constructedModels, events = Fixture.handledEvents
        XCTAssertThrowsError(try Fixture(admitted: false))
        XCTAssertEqual(Fixture.constructedModels, models)
        XCTAssertEqual(Fixture.handledEvents, events)
    }

    func testExecutableFailurePreservesPaintedStateAndLatchesOnlyOnce() throws {
        let f = try fixture(); defer { f.close() }; f.browse()
        let rows = f.history.displayedMessages, publication = f.history.publication
        let binding = f.history.bindingID, live = f.chat.messages
        let first = UnavailableWriteCount()
        withObservationTracking { _ = f.history.failure } onChange: { first.increment() }
        f.executableValid = false
        f.history.requestOlder()
        XCTAssertEqual(first.value, 1)
        XCTAssertTrue(f.history.failure?.contains("selected CLI changed") == true)
        XCTAssertFalse(f.history.isAvailable); XCTAssertFalse(f.history.canRetryOlder)
        XCTAssertTrue(f.history.isBrowsing)
        XCTAssertEqual(f.history.displayedMessages, rows)
        XCTAssertEqual(f.history.publication, publication); XCTAssertEqual(f.history.bindingID, binding)
        XCTAssertEqual(f.chat.messages, live); XCTAssertNil(f.chat.processIdentifierForTesting)
        let repeated = UnavailableWriteCount(), queries = f.executableQueries
        withObservationTracking { _ = f.history.failure } onChange: { repeated.increment() }
        f.history.requestOlder(); f.history.requestNewer(); f.history.retryOlder(); f.history.browseSavedHistory()
        f.history.configure(chat: f.chat, project: f.project)
        XCTAssertEqual(repeated.value, 0, "Same unavailable scope does not republish or rebind")
        XCTAssertEqual(f.executableQueries, queries)
        XCTAssertFalse(f.history.isAvailable)
    }

    func testSourceRevocationIsDisclosedBeforeNativeNilTokenEarlyReturn() throws {
        let f = try fixture(); defer { f.close() }; f.browse()
        let rows = f.history.displayedMessages, publication = f.history.publication
        try f.revokeSource()
        XCTAssertNil(f.history.viewport.currentToken, "Cached owner alone cannot validate revoked source")
        let live = f.chat.messages, queries = f.executableQueries
        f.history.requestNewer()
        XCTAssertTrue(f.history.failure?.contains("source binding changed") == true)
        XCTAssertFalse(f.history.isAvailable); XCTAssertTrue(f.history.isBrowsing)
        XCTAssertEqual(f.history.displayedMessages, rows); XCTAssertEqual(f.history.publication, publication)
        XCTAssertEqual(f.chat.messages, live)
        XCTAssertEqual(f.executableQueries, queries, "Source rejection precedes executable validation")
    }

    func testReserveValidationFailureIsDisclosedWithoutTakingGeometryOrRead() throws {
        let f = try fixture(); defer { f.close() }; f.browse()
        let rows = f.history.displayedMessages, publication = f.history.publication
        // Public admission succeeds, then the existing synchronous native
        // reserve callback observes the changed validator. No native view exists.
        f.rejectAtQuery = f.executableQueries + 2
        f.history.requestOlder()
        XCTAssertFalse(f.history.isAvailable)
        XCTAssertTrue(f.history.failure?.contains("selected CLI changed") == true)
        XCTAssertTrue(f.history.isBrowsing)
        XCTAssertEqual(f.history.displayedMessages, rows); XCTAssertEqual(f.history.publication, publication)
        XCTAssertNil(f.chat.processIdentifierForTesting)
    }

    func testConfigureBindingLossPreservesReadingAndNoFrameRefusalIsNotBindingFailure() throws {
        let f = try fixture(); defer { f.close() }; f.browse()
        f.history.requestOlder() // valid binding; no mounted native geometry
        XCTAssertTrue(f.history.isAvailable, "Ordinary geometry refusal does not latch source unavailable")
        let rows = f.history.displayedMessages, publication = f.history.publication
        try f.revokeSource()
        f.history.configure(chat: f.chat, project: f.project)
        XCTAssertFalse(f.history.isAvailable); XCTAssertTrue(f.history.isBrowsing)
        XCTAssertTrue(f.history.failure?.contains("source binding changed") == true)
        XCTAssertEqual(f.history.displayedMessages, rows); XCTAssertEqual(f.history.publication, publication)
    }

    func testLatestLeavesReadingAndOnlyDifferentValidatedLifecycleClearsLatch() throws {
        let f = try fixture(); defer { f.close() }; f.browse()
        let live = f.chat.messages
        f.executableValid = false; f.history.requestOlder()
        let queries = f.executableQueries
        f.history.jumpLatest()
        XCTAssertFalse(f.history.isBrowsing); XCTAssertFalse(f.history.isAvailable)
        XCTAssertEqual(f.chat.messages, live)
        XCTAssertEqual(f.executableQueries, queries, "Latest does not silently reauthorize old binding")
        f.history.configure(chat: f.chat, project: f.project)
        XCTAssertFalse(f.history.isAvailable)
        XCTAssertEqual(f.executableQueries, queries)
        f.presentationGeneration += 1
        f.history.configure(chat: f.chat, project: f.project) // new lifecycle but invalid binary
        XCTAssertFalse(f.history.isAvailable)
        f.executableValid = true
        f.history.configure(chat: f.chat, project: f.project)
        XCTAssertTrue(f.history.isAvailable); XCTAssertNil(f.history.failure)
        f.browse()
    }

    func testAttachedAndUnavailableBodyGettersNeverQueryOwnerOrExecutable() throws {
        let f = try fixture(); defer { f.close() }; f.browse()
        for unavailable in [false, true] {
            if unavailable { f.executableValid = false; f.history.requestOlder() }
            let owner = f.ownerQueries, executable = f.executableQueries
            for _ in 0..<100 {
                _ = f.history.canRetryOlder; _ = f.history.isAvailable; _ = f.history.failure
                _ = f.history.isBrowsing; _ = f.history.publication; _ = f.history.displayedMessages
            }
            XCTAssertEqual(f.ownerQueries, owner); XCTAssertEqual(f.executableQueries, executable)
        }
    }
}
