import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Real model wrapper, real scope admission and real page decoding. Only the
/// local reader is suspended; neither the fake executable nor a provider runs.
@MainActor
final class ComposerRecallModelTests: XCTestCase {
    private var root: URL!
    private var executable: URL!
    private var defaults: UserDefaults!
    private var suite = ""
    private var priorDefaults: UserDefaults?
    private var priorJournal: URL?
    private var priorEnvironment: [String: String?] = [:]
    private var isolated = false
    private var chats: [CommandemChat] = []

    override func setUpWithError() throws {
        try super.setUpWithError()
        guard !ChatTrace.enabled else { throw invalid("TRACE_MUST_BE_ISOLATED") }
        root = FileManager.default.temporaryDirectory
            .appendingPathComponent("composer-recall-model-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        executable = root.appendingPathComponent("fake-commandem")
        try Data("#!/bin/sh\nexit 99\n".utf8).write(to: executable, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        suite = "commandem-composer-model-" + UUID().uuidString
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        guard defaults.persistentDomain(forName: suite)?.isEmpty != false else {
            throw invalid("NAMED_SUITE_NOT_FRESH")
        }
        priorDefaults = TestPrefsOverride.active
        priorJournal = InteractionEventJournal.pathOverride
        priorEnvironment = Dictionary(uniqueKeysWithValues:
            ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"].map { key in
                (key, getenv(key).map { String(cString: $0) })
            })
        InteractionEventJournal.flushForTesting()
        TestPrefsOverride.active = defaults
        InteractionEventJournal.pathOverride = root.appendingPathComponent("interaction.jsonl")
        for key in priorEnvironment.keys { setenv(key, root.path, 1) }
        isolated = true
        defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
        defaults.set(false, forKey: "commandem.chatSmartReplies")
        ChatAutoContinuePrefs.setDefaultOn(false)
        defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
    }

    override func tearDownWithError() throws {
        for chat in chats {
            XCTAssertNil(chat.processIdentifierForTesting,
                         "INSTRUMENT_INVALID: metadata-only fixture must never spawn a process")
            chat.stop()
        }
        chats = []
        if isolated {
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = priorJournal
            TestPrefsOverride.active = priorDefaults
            for (key, value) in priorEnvironment {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
        }
        if defaults != nil { defaults.removePersistentDomain(forName: suite) }
        if let root, FileManager.default.fileExists(atPath: root.path) {
            try FileManager.default.removeItem(at: root)
        }
        try super.tearDownWithError()
    }

    private func invalid(_ reason: String) -> NSError {
        NSError(domain: "ComposerRecallModelFixture", code: 1,
                userInfo: [NSLocalizedDescriptionKey: "INSTRUMENT_INVALID: " + reason])
    }

    private var accounting: [String: Any] {
        ["lookup_unbounded": true, "lookup_microseconds": 0, "source_bytes": 1,
         "metadata_bytes": 0, "witness_bytes": 1, "discovery_bytes": 1,
         "decoded_records": 1]
    }

    private func receive(_ chat: CommandemChat, _ object: [String: Any]) throws {
        let bytes = try JSONSerialization.data(withJSONObject: object)
        XCTAssertEqual(try JSONDecoder().decode(ChatEvent.self, from: bytes).event,
                       object["event"] as? String, "INSTRUMENT_INVALID: typed envelope")
        chat.handle(bytes)
    }

    private func bind(_ chat: CommandemChat, project: String, session: String) throws {
        chat.registryProject = project
        chat.registryPreferenceKey = project
        chat.registryAgent = "codex"
        chat.setLastStartArgsForTesting(commandemPath: executable.path, project: project, agent: "codex")
        chat.testPrepareForStart(resume: session, fork: false, project: project)
        chat.testSetSessionID(session)
        try receive(chat, ["event": "hello", "provider": "codex", "account": "default",
                           "project": project, "resumed": session, "incognito": false])
        try receive(chat, ["event": "message", "role": "assistant", "text": "Synthetic saved answer",
                           "historical": true, "source_id": "tail-" + session, "record_revision": "r1"])
        try receive(chat, ["event": "history_page", "history_page": [
            "schema_version": 1, "provider": "codex", "account": "default", "session": session,
            "representation": "response_item", "source_current": true, "rows": [],
            "has_more": true, "next_cursor": "cursor-" + session,
            "body_preview_limited": false, "limits": [], "accounting": accounting
        ]])
        try receive(chat, ["event": "ready"])
        XCTAssertNotNil(chat.savedHistory, "INSTRUMENT_INVALID: actual typed replay must be admitted")
        XCTAssertFalse(chat.busy)
        XCTAssertNil(chat.processIdentifierForTesting)
        XCTAssertEqual(chat.permissionCommandemPath, executable.path)
        XCTAssertTrue(chat.composerRecallEntries().isEmpty,
                      "INSTRUMENT_INVALID: initial saved answer contains no user input")
    }

    private func fetched(_ input: HistoryPageFetch.Input) -> HistoryPageFetch.Fetched {
        do {
            let row: [String: Any] = ["event": "message", "role": "user",
                "text": "Synthetic older input for " + input.request.scope.session,
                "historical": true, "source_id": "older-" + input.request.scope.session,
                "record_revision": "r1"]
            let bytes = try JSONSerialization.data(withJSONObject: [
                "schema_version": 1, "history_page": [
                    "schema_version": 1, "provider": "codex", "account": input.request.scope.account,
                    "session": input.request.scope.session, "representation": input.representation,
                    "source_current": true, "rows": [row], "has_more": false,
                    "body_preview_limited": false, "limits": [], "accounting": accounting
                ]
            ])
            let decoded = try HistoryPageWire.decode(bytes, exitCode: 0, expected: .init(
                account: input.request.scope.account, session: input.request.scope.session,
                representation: input.representation, before: input.request.before))
            return .init(input: input, capture: .init(output: bytes, exitCode: 0,
                failure: nil, trigger: nil, launched: false, childTerminated: false,
                descriptorsClosed: true), decoded: decoded, decodeRejected: false,
                originCancelled: false)
        } catch {
            XCTFail("INSTRUMENT_INVALID: production page decoder refused synthetic input: \(type(of: error))")
            return .init(input: input, capture: .refused(.read), decoded: nil,
                         decodeRejected: true, originCancelled: false)
        }
    }

    @MainActor private final class ReaderGate {
        var inputs: [String: HistoryPageFetch.Input] = [:]
        var continuations: [String: CheckedContinuation<HistoryPageFetch.Fetched, Never>] = [:]
        let response: (HistoryPageFetch.Input) -> HistoryPageFetch.Fetched
        init(response: @escaping (HistoryPageFetch.Input) -> HistoryPageFetch.Fetched) {
            self.response = response
        }
        func read(_ input: HistoryPageFetch.Input) async -> HistoryPageFetch.Fetched {
            await withCheckedContinuation { continuation in
                let session = input.request.scope.session
                XCTAssertNil(continuations[session], "INSTRUMENT_INVALID: duplicate in-flight reader")
                inputs[session] = input
                continuations[session] = continuation
            }
        }
        func release(_ session: String) {
            guard let input = inputs[session], let continuation = continuations.removeValue(forKey: session)
            else { XCTFail("INSTRUMENT_INVALID: reader was not suspended for expected session"); return }
            continuation.resume(returning: response(input))
        }
        func releaseAll() {
            for session in Array(continuations.keys) { release(session) }
        }
    }

    private func until(_ condition: @MainActor () -> Bool) async throws -> Bool {
        let deadline = ProcessInfo.processInfo.systemUptime + 5
        while !condition(), ProcessInfo.processInfo.systemUptime < deadline {
            try await Task.sleep(for: .milliseconds(10))
        }
        return condition()
    }

    func testRetiredModelCompletionCannotRetireSuspendedSuccessor() async throws {
        let project = "synthetic-model-project-" + UUID().uuidString
        let sessionA = "synthetic-model-A-" + UUID().uuidString
        let sessionB = "synthetic-model-B-" + UUID().uuidString
        let gate = ReaderGate(response: fetched)
        defer { gate.releaseAll() }
        let chat = CommandemChat()
        chats.append(chat)
        chat.setComposerRecallHistoryForTesting(ComposerRecallHistory(reader: gate.read))
        try bind(chat, project: project, session: sessionA)
        let bindingA = chat.composerRecallBinding
        let taskA = Task { await chat.loadOlderComposerRecall() }
        defer { taskA.cancel() }
        let admittedA = try await until { gate.continuations[sessionA] != nil }
        guard admittedA else { XCTFail("INSTRUMENT_INVALID: A reader never suspended"); return }
        XCTAssertEqual(gate.inputs[sessionA]?.request.before, "cursor-" + sessionA)

        chat.stop() // Actual production retirement and generation transition.
        try bind(chat, project: project, session: sessionB)
        XCTAssertNotEqual(chat.composerRecallBinding, bindingA)
        let taskB = Task { await chat.loadOlderComposerRecall() }
        defer { taskB.cancel() }
        let admittedB = try await until { gate.continuations[sessionB] != nil }
        guard admittedB else { XCTFail("INSTRUMENT_INVALID: B reader never suspended"); return }
        XCTAssertEqual(gate.inputs[sessionB]?.request.before, "cursor-" + sessionB)

        gate.release(sessionA)
        let resultA = await taskA.value
        XCTAssertFalse(resultA, "A belongs to the retired model binding")
        gate.release(sessionB)
        let resultB = await taskB.value
        print("COMPOSER_RECALL_MODEL control=retired_A_then_B A=\(resultA) B=\(resultB)")
        guard resultB else {
            XCTFail("A's retired completion must not retire B's independently admitted in-flight reader")
            return
        }
        XCTAssertEqual(chat.composerRecallEntries().map(\.id), ["older-" + sessionB])
        XCTAssertTrue(chat.composerRecallEntries().allSatisfy { $0.rewindBeforeIndex == nil })
    }

    func testSuspendedCurrentModelReadSucceedsWithoutRetiredInterference() async throws {
        let project = "synthetic-model-project-" + UUID().uuidString
        let sessionB = "synthetic-model-B-" + UUID().uuidString
        let gate = ReaderGate(response: fetched)
        defer { gate.releaseAll() }
        let chat = CommandemChat()
        chats.append(chat)
        chat.setComposerRecallHistoryForTesting(ComposerRecallHistory(reader: gate.read))
        try bind(chat, project: project, session: sessionB)
        let taskB = Task { await chat.loadOlderComposerRecall() }
        defer { taskB.cancel() }
        let admitted = try await until { gate.continuations[sessionB] != nil }
        guard admitted else { XCTFail("INSTRUMENT_INVALID: healthy B reader never suspended"); return }
        gate.release(sessionB)
        let resultB = await taskB.value
        print("COMPOSER_RECALL_MODEL control=current_B_only B=\(resultB)")
        XCTAssertTrue(resultB, "Healthy current model reader must deliver its synthetic input")
        XCTAssertEqual(chat.composerRecallEntries().map(\.id), ["older-" + sessionB])
        XCTAssertNil(chat.processIdentifierForTesting)
    }
}
