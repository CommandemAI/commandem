import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatQuotaHoldRestartTests: XCTestCase {
    private func withQuotaFixture(_ body: (UserDefaults) async throws -> Void) async throws {
        let suite = "quota-restart-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(suite)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false)
        let oldJournal = InteractionEventJournal.pathOverride
        let oldDefaults = TestPrefsOverride.active
        let keys = ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_HOME", "POLARIS_SUPPORT_DIR"]
        let oldEnvironment = keys.map { ($0, getenv($0).map { String(cString: $0) }) }
        for key in keys { setenv(key, root.path, 1) }
        TestPrefsOverride.active = defaults
        InteractionEventJournal.pathOverride = root.appendingPathComponent("events.jsonl")
        XCTAssertEqual(CommandemSupportDir.resolved.standardizedFileURL, root.standardizedFileURL)
        defaults.set(false, forKey: ChatAutoContinuePrefs.defaultOnKey)
        defer {
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = oldJournal
            TestPrefsOverride.active = oldDefaults
            ChatTabStore.reloadForTesting()
            defaults.removePersistentDomain(forName: suite)
            for (key, value) in oldEnvironment {
                if let value { setenv(key, value, 1) } else { unsetenv(key) }
            }
            try? FileManager.default.removeItem(at: root)
        }
        try await body(defaults)
    }

    private func withHeldChat(_ body: (CommandemChat) -> Void) async throws {
        try await withQuotaFixture { _ in
            let chat = CommandemChat()
            chat.registryProject = "Fixture"
            chat.registryPreferenceKey = "Fixture\u{1}tab:quota-restart"
            chat.setLastStartArgsForTesting(project: "Fixture", agent: "claude")
            chat.setSessionIDForTesting("quota-restart-session")
            chat.quotaHold = .init(kind: .limit, reason: "Fixture quota", resetsAt: Date().addingTimeInterval(3600),
                                   hits: 1, startedAt: Date(), sendAtReset: true, agent: "claude")
            chat.send("held owner message")
            XCTAssertEqual(chat.heldCount, 1)
            XCTAssertTrue(chat.hasScheduledQuotaReleaseForTesting, "control: typed hold arms the timer")
            defer { chat.releaseQuotaHold(dispatch: false); chat.stop() }
            body(chat)
            XCTAssertNil(chat.processIdentifierForTesting, "nil binary must never spawn a provider")
        }
    }

    func testSameTargetRestartRearmsQuotaReleaseWithoutAnotherOwnerSend() async throws {
        try await withHeldChat { chat in
            chat.stop()
            XCTAssertFalse(chat.hasScheduledQuotaReleaseForTesting)
            XCTAssertEqual(chat.heldCount, 1)
            chat.start(commandemPath: nil, project: "Fixture", mode: "default", resume: "quota-restart-session")
            XCTAssertNotNil(chat.quotaHold)
            XCTAssertTrue(chat.hasScheduledQuotaReleaseForTesting,
                          "restart must restore reset delivery without requiring an owner send")
            XCTAssertEqual(chat.heldCount, 1, "rearming is not an early send")
        }
    }

    func testDifferentAccountRestartDoesNotRearmUncoveredHold() async throws {
        try await withHeldChat { chat in
            chat.stop()
            chat.start(commandemPath: nil, project: "Fixture", mode: "default", resume: "quota-restart-session",
                       account: "other-account")
            XCTAssertNil(chat.quotaHold)
            XCTAssertFalse(chat.hasScheduledQuotaReleaseForTesting)
        }
    }

    func testMigratedAdmiralRearmsPersistedQuotaWithoutSendingEarly() async throws {
        try await withQuotaFixture { defaults in
            try await ChatRegistry.withIsolatedRegistryForTesting { registry in
                ChatTabStore.reloadForTesting()
                let project = "Admiral-quota-fixture"
                let agent = "codex"
                let session = "migrated-admiral-session"
                let added = ChatTabStore.addTab(to: project)
                let namespace = ChatTabStore.resolvedNamespace(forLocalID: added.selected, inPane: project)
                defaults.set(namespace, forKey: AdmiralTab.namespaceKey)
                XCTAssertEqual(AdmiralTab.removeFromStrips(paneKeys: [project]), 1)
                XCTAssertFalse(ChatTabStore.isOpen(namespace: namespace))

                ChatAgentPrefs.setAgent(agent, for: namespace)
                let state = registry.viewState(project: project, key: namespace)
                state.chatPick = .providerResume(agent, session)
                let config = try XCTUnwrap(ChatTabStartupConfiguration.read(.init(
                    project: project, preferenceKey: namespace, agent: agent,
                    chatStarted: false, ephemeral: false, fileTab: false, commandemPath: "/dev/null")))
                XCTAssertEqual(config.resume, session)
                let chat = registry.chat(project: project, key: namespace, agent: agent)
                let storage = try XCTUnwrap(chat.unsentStorageKey)
                let now = Date(timeIntervalSince1970: Date().timeIntervalSince1970.rounded(.down))
                let reset = now.addingTimeInterval(3600)
                let twoDaysAgo = now.addingTimeInterval(-2 * 24 * 3600)
                let saved = ChatUnsentPrefs.Snapshot(pendingResend: nil, held: [],
                    holdResetsAt: reset, holdSendAtReset: true, holdAgent: agent,
                    holdAccount: config.account, holdMidTurn: true, holdStartedAt: twoDaysAgo,
                    holdSessionID: session, holdModel: config.model,
                    holdResetSource: CommandemChat.ResumeSource.provider.rawValue, holdRequiresUsageGate: false)
                ChatUnsentPrefs.save(saved, for: storage)
                let tab = LiveChatRelaunchPlan.Observed(project: project, namespace: namespace,
                    agent: agent, account: config.account, sessionID: session, live: false, midTurn: true,
                    privacy: "standard", quotaBlocked: true, lastTurnAt: twoDaysAgo, quitAt: now)

                defaults.removeObject(forKey: AdmiralTab.namespaceKey)
                let closed = await chat.restoreRelaunchQuota(tab, configuration: config)
                XCTAssertNil(closed, "ordinary closed tabs cannot re-arm a reset timer")
                XCTAssertFalse(chat.hasScheduledQuotaReleaseForTesting)

                defaults.set(namespace, forKey: AdmiralTab.namespaceKey)
                let rearmed = await chat.restoreRelaunchQuota(tab, configuration: config)
                XCTAssertEqual(rearmed, session)
                XCTAssertTrue(chat.hasScheduledQuotaReleaseForTesting)
                XCTAssertEqual(chat.quotaHold?.resetsAt, reset)
                XCTAssertEqual(chat.quotaHold?.midTurn, true)

                chat.fireLimitResetForTesting()
                XCTAssertNil(chat.processIdentifierForTesting, "no provider starts before the saved wall-clock reset")
                XCTAssertTrue(chat.messages.isEmpty)
                XCTAssertEqual(ChatUnsentPrefs.load(for: storage), saved)
            }
        }
    }
}
