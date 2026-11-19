import Foundation
import XCTest
@testable import CommandemMenuBar

/// 2026-11-19: a project's Codex chat ran on a named Profile with nothing saved
/// for its key. A Profile switch resolved "default", looked in another history
/// home, and blanked the visible chat. These pin the three fixes. Every
/// preference lands in a throwaway defaults suite.
@MainActor
final class AccountPersistenceTests: XCTestCase {
    private func withScratch(_ body: (String, UserDefaults) throws -> Void) throws {
        let suite = "account-persist-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let old = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = old; defaults.removePersistentDomain(forName: suite) }
        AgentAccountPrefs.setGlobal("default", agent: "codex")
        try body(suite, defaults)
    }

    func testUnsetKeyWithLiveNamedSessionResolvesTheNamedAccount() throws {
        try withScratch { _, _ in
            let project = "persist-" + UUID().uuidString
            XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "codex", for: project, preferenceKey: project), "default")
            XCTAssertEqual(ProfileDefaultAccountSwitch.account(
                agent: "codex", for: project, preferenceKey: project, startedOn: "reg-at-test"), "reg-at-test")
            // An explicit saved choice still wins over the started account.
            AgentAccountPrefs.set("default", agent: "codex", for: project, preferenceKey: project)
            XCTAssertEqual(ProfileDefaultAccountSwitch.account(
                agent: "codex", for: project, preferenceKey: project, startedOn: "reg-at-test"), "default")
        }
    }

    func testStartedAccountReadsTheLiveChatNotAnotherAgent() throws {
        try withScratch { _, _ in
            let project = "persist-" + UUID().uuidString
            XCTAssertNil(ProfileDefaultAccountSwitch.startedAccount(agent: "codex", project: project, preferenceKey: project))
            let chat = ChatRegistry.shared.chat(project: project, key: project, agent: "codex")
            #if DEBUG
            chat.setLastStartArgsForTesting(project: project, agent: "codex", account: "reg-at-test")
            #endif
            XCTAssertEqual(ProfileDefaultAccountSwitch.startedAccount(agent: "codex", project: project, preferenceKey: project), "reg-at-test")
            XCTAssertNil(ProfileDefaultAccountSwitch.startedAccount(agent: "claude", project: project, preferenceKey: project))
        }
    }

    func testStartedNamedAccountPersistsAndSurvivesRelaunch() throws {
        try withScratch { suite, defaults in
            let project = "persist-" + UUID().uuidString
            XCTAssertTrue(ProfileDefaultAccountSwitch.persistStartedAccount(
                "reg-at-test", agent: "codex", project: project, preferenceKey: project))
            // The default and an already-inherited account write nothing.
            XCTAssertFalse(ProfileDefaultAccountSwitch.persistStartedAccount(
                "default", agent: "codex", project: project + "-b", preferenceKey: project + "-b"))
            XCTAssertFalse(ProfileDefaultAccountSwitch.persistStartedAccount(
                "reg-at-test", agent: "codex", project: project, preferenceKey: project))
            // Relaunch: a fresh defaults handle on the same suite, nothing live.
            defaults.synchronize()
            let relaunched = try XCTUnwrap(ScratchDefaults(suiteName: suite))
            TestPrefsOverride.active = relaunched
            XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "codex", for: project, preferenceKey: project), "reg-at-test")
        }
    }

    func testPersistDoesNotUndoInheritedGlobalAccount() throws {
        try withScratch { _, _ in
            let project = "persist-" + UUID().uuidString
            AgentAccountPrefs.setGlobal("reg-at-test", agent: "codex")
            XCTAssertFalse(ProfileDefaultAccountSwitch.persistStartedAccount(
                "reg-at-test", agent: "codex", project: project, preferenceKey: project))
            XCTAssertFalse(AgentAccountPrefs.hasOverride(agent: "codex", for: project, preferenceKey: project))
        }
    }

    #if DEBUG
    private func seeded(account: String) -> CommandemChat {
        let chat = CommandemChat()
        chat.setLastStartArgsForTesting(project: "p", agent: "codex", account: account)
        chat.messages = (0..<3).map { CommandemChat.ChatMessage(role: $0 % 2 == 0 ? "user" : "assistant", text: "m\($0)") }
        chat.setSessionIDForTesting("01a117eb")
        return chat
    }

    func testAccountSwitchToEmptyHistoryKeepsTheVisibleTranscript() {
        let chat = seeded(account: "reg-at-test")
        chat.prepareTranscriptForStart(resume: "other-home-session", fork: false, project: "p",
                                       sameProvider: true, accountSwitch: true)
        XCTAssertEqual(chat.messages.count, 3)
    }

    func testNonAccountRestartToADifferentSessionStillClears() {
        let chat = seeded(account: "reg-at-test")
        chat.prepareTranscriptForStart(resume: "other-home-session", fork: false, project: "p",
                                       sameProvider: true, accountSwitch: false)
        XCTAssertTrue(chat.messages.isEmpty)
    }
    #endif
}
