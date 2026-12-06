import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Actual start-policy decisions only: nil executable stops before Process,
/// transport or provider startup. No registry instance, UI, live fixture or turn.
@MainActor
final class ChatCheckStartPolicyTests: XCTestCase {
    private typealias Context = ChatCheckScopePrefs.Context
    private typealias Factory = (Context) -> CommandemChat
    private let scope = "0123456789abcdef01234567"
    private let sid = "synthetic-checked-policy-session"
    private let connecting = "Connecting… (resolving the commandem binary)"

    private func withFixture(_ body: (Context, Factory) throws -> Void) throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("chat-check-start-policy-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        let suite = "commandem.tests.chat-check-start-policy." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let priorDefaults = TestPrefsOverride.active
        let priorJournal = InteractionEventJournal.pathOverride
        let startupEnvironment = ProcessInfo.processInfo.environment
        let priorEnvironment: [String: String?] = Dictionary(uniqueKeysWithValues:
            ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"].map { key in
                (key, startupEnvironment[key])
            })
        var owned: [CommandemChat] = []
        defer {
            for chat in owned { chat.stop() } // nil-path controllers only
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = priorJournal
            InteractionEventJournal.resetForTesting()
            TestPrefsOverride.active = priorDefaults
            defaults.removePersistentDomain(forName: suite)
            for (key, value) in priorEnvironment {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
            try? FileManager.default.removeItem(at: root)
        }
        TestPrefsOverride.active = defaults
        for key in priorEnvironment.keys { setenv(key, root.path, 1) }
        InteractionEventJournal.pathOverride = root.appendingPathComponent("interaction.jsonl")
        InteractionEventJournal.resetForTesting()
        defaults.set(false, forKey: ChatTransportPrefs.enabledKey)
        ChatAutoContinuePrefs.setDefaultOn(false)
        defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
        let project = "chat-check-start-policy-" + UUID().uuidString
        let context = Context(project: project,
            namespace: ChatRegistry.chatTabKey(paneKey: project, tab: 1),
            agent: "claude", account: "default")
        let make: Factory = { context in
            let chat = CommandemChat()
            chat.registryProject = context.project
            chat.registryAgent = context.agent
            chat.registryPreferenceKey = context.namespace
            owned.append(chat)
            return chat
        }
        try body(context, make)
        XCTAssertTrue(owned.allSatisfy { !$0.isRunning }, "nil executable must never launch a process")
    }

    private func start(_ chat: CommandemChat, _ context: Context, resume: String? = nil,
                       fork: Bool = false, privacy: PrivacyMode = .standard) {
        chat.start(commandemPath: nil, project: context.project, mode: "default", resume: resume,
                   fork: fork, model: "default", effort: "default", agent: context.agent,
                   account: context.account, workbench: false, privacyMode: privacy)
    }
    private func admitted(_ chat: CommandemChat, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertTrue(chat.everStarted, file: file, line: line)
        XCTAssertEqual(chat.notice, connecting, file: file, line: line)
        XCTAssertFalse(chat.isRunning, file: file, line: line)
    }

    func testSavedCheckedSIDForkRefusesBeforeStartupWhileOrdinaryForkReachesBinaryWait() throws {
        try withFixture { context, make in
            XCTAssertTrue(ChatCheckScopePrefs.record(scopeID: scope, sessionID: sid, context: context))
            let checked = make(context)
            start(checked, context, resume: sid, fork: true)
            XCTAssertFalse(checked.everStarted)
            XCTAssertEqual(checked.generation, 0)
            XCTAssertTrue(checked.lastError?.contains("Forking a checked conversation") == true)
            let ordinary = make(context)
            start(ordinary, context, resume: "synthetic-ordinary-policy-session", fork: true)
            admitted(ordinary)
            XCTAssertNil(ordinary.checkScopeID)
        }
    }

    func testAttachedAndPendingCheckedForksRefuseWithoutRelyingOnSavedMarker() throws {
        try withFixture { context, make in
            XCTAssertTrue(ChatCheckScopePrefs.record(scopeID: scope, sessionID: sid, context: context))
            let attached = make(context)
            start(attached, context, resume: sid)
            admitted(attached)
            XCTAssertEqual(attached.checkScopeID, scope)
            let generation = attached.generation
            TestPrefsOverride.defaults.removeObject(forKey: ChatCheckScopePrefs.storageKey(context))
            start(attached, context, resume: sid, fork: true)
            XCTAssertEqual(attached.generation, generation)
            XCTAssertTrue(attached.lastError?.contains("Forking a checked conversation") == true)
            let pending = make(context)
            pending.checkScopeID = scope
            start(pending, context, resume: sid, fork: true)
            XCTAssertFalse(pending.everStarted)
            XCTAssertEqual(pending.generation, 0)
            XCTAssertTrue(pending.lastError?.contains("Forking a checked conversation") == true)
        }
    }

    func testExplicitCheckedPrivateResumeRefusesWhileFreshPrivateStartRemainsAllowed() throws {
        try withFixture { context, make in
            XCTAssertTrue(ChatCheckScopePrefs.record(scopeID: scope, sessionID: sid, context: context))
            for privacy in [PrivacyMode.incognito, .strict] {
                let checked = make(context)
                start(checked, context, resume: sid, privacy: privacy)
                XCTAssertFalse(checked.everStarted)
                XCTAssertEqual(checked.generation, 0)
                XCTAssertTrue(checked.lastError?.contains("cannot resume outside its workspace") == true)
                let fresh = make(context)
                start(fresh, context, privacy: privacy)
                admitted(fresh)
                XCTAssertNil(fresh.checkScopeID)
            }
            XCTAssertEqual(ChatCheckScopePrefs.resolve(context: context, sessionID: sid), .scope(scope))
        }
    }

    func testPendingAdoptionKeepsExactContextAcrossNilBinaryRetryWithoutInventingSession() throws {
        try withFixture { context, make in
            let chat = make(context)
            chat.checkScopeID = scope
            start(chat, context)
            admitted(chat)
            XCTAssertEqual(chat.checkScopeID, scope)
            let generation = chat.generation
            start(chat, context)
            admitted(chat)
            XCTAssertEqual(chat.generation, generation + 1)
            XCTAssertEqual(chat.checkScopeID, scope)
            XCTAssertNil(chat.sessionID)
            XCTAssertNil(TestPrefsOverride.defaults.object(forKey: ChatCheckScopePrefs.storageKey(context)))
        }
    }

    func testPendingAdoptionCannotFollowChangedProviderProfileProjectOrTab() throws {
        try withFixture { context, make in
            let alternatives = [
                Context(project: context.project, namespace: context.namespace, agent: "codex", account: "default"),
                Context(project: context.project, namespace: context.namespace, agent: "claude", account: "work"),
                Context(project: context.project + "-other", namespace: context.namespace, agent: "claude", account: "default"),
                Context(project: context.project, namespace: ChatRegistry.chatTabKey(paneKey: context.project, tab: 2),
                        agent: "claude", account: "default")
            ]
            for next in alternatives {
                let chat = make(context)
                chat.checkScopeID = scope
                start(chat, context)
                admitted(chat)
                XCTAssertEqual(chat.checkScopeID, scope)
                let generation = chat.generation
                chat.registryPreferenceKey = next.namespace
                start(chat, next)
                admitted(chat)
                XCTAssertEqual(chat.generation, generation + 1)
                XCTAssertNil(chat.checkScopeID, "new identity must not inherit the pending isolated workspace")
            }
        }
    }

    func testExplicitDetachmentThenFreshStartDoesNotInheritScope() throws {
        try withFixture { context, make in
            let chat = make(context)
            chat.checkScopeID = scope
            start(chat, context)
            admitted(chat)
            XCTAssertEqual(chat.checkScopeID, scope)
            chat.checkScopeID = nil // same explicit selection boundary used by the pane
            start(chat, context)
            admitted(chat)
            XCTAssertNil(chat.checkScopeID)
            XCTAssertNil(chat.sessionID)
            XCTAssertNil(TestPrefsOverride.defaults.object(forKey: ChatCheckScopePrefs.storageKey(context)))
        }
    }
    func testFreshSessionEventRecoversExactOrdinaryResumeWithoutClearingQuarantine() throws {
        try withFixture { context, make in
            let prefs = TestPrefsOverride.defaults
            XCTAssertTrue(ChatCheckScopePrefs.record(scopeID: scope, sessionID: sid, context: context))
            XCTAssertFalse(ChatCheckScopePrefs.record(scopeID: "abcdef0123456789abcdef01", sessionID: sid, context: context))
            let archive = prefs.data(forKey: ChatCheckScopePrefs.storageKey(context))
            let quarantine = prefs.data(forKey: ChatCheckScopePrefs.refusedKey(context))
            let checked = make(context)
            start(checked, context, resume: sid)
            XCTAssertFalse(checked.everStarted)
            let fresh = make(context)
            start(fresh, context)
            admitted(fresh)
            let ordinarySID = "synthetic-fresh-recovery-session"
            // Existing real session-event parser/persistence boundary, with
            // nil binary. No Process/provider or relaunch claim is made.
            fresh.handle(Data("{\"event\":\"session\",\"session_id\":\"\(ordinarySID)\"}".utf8))
            let preference = AgentAccountPrefs.sessionPreferenceKey(context.namespace, agent: context.agent, account: context.account)
            let actual = ChatLiveSessionPrefs.id(for: context.project, agent: context.agent, preferenceKey: preference)
            XCTAssertEqual(actual, ordinarySID, "healthy actual session event must save ordinary SID")
            // Release fresh's live-session ownership before simulating a subsequent resume controller.
            fresh.stop()
            let resumed = make(context)
            start(resumed, context, resume: actual)
            admitted(resumed)
            XCTAssertNil(resumed.checkScopeID)
            for unknown in [sid, "unknown-possibly-checked-session", "@latest"] {
                let refused = make(context)
                start(refused, context, resume: unknown)
                XCTAssertFalse(refused.everStarted, "fresh recovery must not bypass checked/unknown identity")
            }
            XCTAssertEqual(prefs.data(forKey: ChatCheckScopePrefs.storageKey(context)), archive)
            XCTAssertEqual(prefs.data(forKey: ChatCheckScopePrefs.refusedKey(context)), quarantine)
        }
    }

    func testFreshSessionEventCannotReclassifyKnownCheckedSIDAsOrdinary() throws {
        try withFixture { context, make in
            XCTAssertTrue(ChatCheckScopePrefs.record(scopeID: scope, sessionID: sid, context: context))
            XCTAssertFalse(ChatCheckScopePrefs.record(scopeID: "abcdef0123456789abcdef01", sessionID: sid, context: context))
            let fresh = make(context)
            start(fresh, context)
            admitted(fresh)
            fresh.handle(Data("{\"event\":\"session\",\"session_id\":\"\(sid)\"}".utf8))
            let resumed = make(context)
            start(resumed, context, resume: sid)
            XCTAssertFalse(resumed.everStarted)
            XCTAssertNil(resumed.checkScopeID)
        }
    }

}
