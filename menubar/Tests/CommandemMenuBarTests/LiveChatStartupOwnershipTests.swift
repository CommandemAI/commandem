import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class LiveChatStartupOwnershipTests: XCTestCase {
    private let project = "startup-ownership"
    private let provider = "codex"
    private let ownerSession = "owner-session"
    private let otherSession = "other-session"

    private func withTabs(
        _ body: @MainActor (ChatRegistry, CommandemChat, CommandemChat, String) throws -> Void
    ) async throws {
        let suite = "startup-ownership-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        try await ChatRegistry.withIsolatedRegistryForTesting { registry in
            let ownerKey = project + "\u{1}owner"
            let secondKey = project + "\u{1}second"
            let owner = registry.chat(project: project, key: ownerKey, agent: provider)
            let second = registry.chat(project: project, key: secondKey, agent: provider)
            let identity = try XCTUnwrap(LiveChatSessionIdentity(provider: provider, account: "default", session: ownerSession))
            XCTAssertNil(LiveChatSessionOwnership.shared.reserve(identity, for: owner))
            defer { LiveChatSessionOwnership.shared.release(identity, for: owner) }
            try body(registry, owner, second, secondKey)
            XCTAssertTrue(LiveChatSessionOwnership.shared.owner(of: identity) === owner)
        }
    }

    func testPersistedResumePickRefusesAnAlreadyOwnedSessionBeforeSpawn() async throws {
        try await withTabs { registry, _, second, key in
            ChatAgentPrefs.setAgent(provider, for: key)
            let sessionKey = AgentAccountPrefs.sessionPreferenceKey(key, agent: provider, account: "default")
            ChatPickPrefs.setPick(.providerResume(provider, ownerSession), for: sessionKey, agent: provider)
            _ = registry.viewState(project: project, key: key)
            let configuration = try XCTUnwrap(ChatTabStartupConfiguration.read(.init(
                project: project, preferenceKey: key, agent: provider, chatStarted: false,
                ephemeral: false, fileTab: false, commandemPath: "/dev/null")))
            XCTAssertEqual(configuration.resume, ownerSession, "fixture must load the persisted pick")
            let generation = second.generation
            configuration.start(second, expectedGeneration: generation)
            XCTAssertEqual(second.generation, generation)
            XCTAssertFalse(second.isRunning)
            XCTAssertNotNil(second.relaunchReopenAction)
        }
    }

    func testProviderHelloCannotRepinToAnAlreadyOwnedSession() async throws {
        try await withTabs { _, _, second, key in
            let sessionKey = AgentAccountPrefs.sessionPreferenceKey(key, agent: provider, account: "default")
            ChatPickPrefs.setPick(.providerResume(provider, otherSession), for: sessionKey, agent: provider)
            second.setLastStartArgsForTesting(project: project, agent: provider)
            second.setRequestedResumeForTesting(otherSession)
            let hello = try JSONSerialization.data(withJSONObject: [
                "event": "hello", "provider": provider, "account": "default", "resumed": ownerSession,
            ])
            second.handle(hello)
            XCTAssertEqual(ChatPickPrefs.pick(for: sessionKey, agent: provider), .providerResume(provider, otherSession))
            XCTAssertNotNil(second.relaunchReopenAction)
            XCTAssertNil(second.sessionID)
        }
    }

    func testUnownedProviderContinuationCanRepin() async throws {
        try await withTabs { _, _, second, key in
            let sessionKey = AgentAccountPrefs.sessionPreferenceKey(key, agent: provider, account: "default")
            ChatPickPrefs.setPick(.providerResume(provider, otherSession), for: sessionKey, agent: provider)
            second.setLastStartArgsForTesting(project: project, agent: provider)
            second.setRequestedResumeForTesting(otherSession)
            let continuation = "unowned-continuation"
            let hello = try JSONSerialization.data(withJSONObject: [
                "event": "hello", "provider": provider, "account": "default", "resumed": continuation,
            ])
            second.handle(hello)
            XCTAssertEqual(ChatPickPrefs.pick(for: sessionKey, agent: provider), .providerResume(provider, continuation))
            XCTAssertNil(second.relaunchReopenAction)
        }
    }

    func testProviderSessionEventCannotPublishAnAlreadyOwnedSession() async throws {
        try await withTabs { _, _, second, _ in
            second.setLastStartArgsForTesting(project: project, agent: provider)
            let event = try JSONSerialization.data(withJSONObject: ["event": "session", "session_id": ownerSession])
            second.handle(event)
            XCTAssertNil(second.sessionID)
            XCTAssertNotNil(second.relaunchReopenAction)
        }
    }
}
