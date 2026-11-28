import Foundation
import XCTest
@testable import CommandemMenuBar

/// Switching accounts A -> B -> A must resume each account's own last session
/// (owner repro on Pathem, 2026-11-28; Mission m-ee802714). Throwaway defaults
/// suite only; the real preferences are never read or written.
@MainActor
final class AccountLastSessionTests: XCTestCase {
    private var suite = ""
    private var defaults: UserDefaults!
    private var old: UserDefaults?

    override func setUp() async throws {
        suite = "account-last-session-" + UUID().uuidString
        defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        old = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
    }

    override func tearDown() async throws {
        TestPrefsOverride.active = old
        defaults.removePersistentDomain(forName: suite)
    }

    func testLiveSessionIsNotCarriedAcrossAClaudeAccountSwitch() {
        // The chat is live on account B; the user switches back to A.
        XCTAssertFalse(CommandemChat.liveSessionCarries(
            startedAgent: "claude", startedAccount: "B", agent: "claude", account: "A",
            startedProject: "Pathem", project: "Pathem"),
            "B's live session id must not be reused for account A")
        XCTAssertTrue(CommandemChat.liveSessionCarries(
            startedAgent: "claude", startedAccount: "A", agent: "claude", account: "A",
            startedProject: "Pathem", project: "Pathem"),
            "a same-account restart still continues the live session")
        XCTAssertFalse(CommandemChat.liveSessionCarries(
            startedAgent: "claude", startedAccount: "A", agent: "codex", account: "A",
            startedProject: "Pathem", project: "Pathem"))
    }

    func testEachAccountResumesItsOwnRecordedSession() {
        let project = "Pathem", pane = "Pathem\u{1}tab:0"
        let a = AgentAccountPrefs.sessionPreferenceKey(pane, agent: "claude", account: "A")
        let b = AgentAccountPrefs.sessionPreferenceKey(pane, agent: "claude", account: "B")
        ChatLiveSessionPrefs.set("session-a", for: project, agent: "claude", preferenceKey: a)
        ChatLiveSessionPrefs.set("session-b", for: project, agent: "claude", preferenceKey: b)
        XCTAssertEqual(CommandemChat.resumeID(agent: "claude", pick: .auto, project: project, preferenceKey: a), "session-a")
        XCTAssertEqual(CommandemChat.resumeID(agent: "claude", pick: .auto, project: project, preferenceKey: b), "session-b")
        XCTAssertEqual(CommandemChat.resumeID(agent: "claude", pick: .auto, project: project, preferenceKey: a), "session-a",
                       "A -> B -> A returns A's session")
    }

    /// 2026-11-28: the Admiral tab's session was recorded under the unqualified
    /// (default account) key; after the tab moved to a named account the
    /// qualified key was empty, so a relaunch resolved to @latest and started a
    /// fresh chat with no history. It must hand the old session to the proxy,
    /// which copies and forks it into the new account.
    func testRelaunchOnANewAccountFindsTheTabsSessionFromAnotherAccount() {
        let project = "Commandem", pane = "Commandem\u{1}tab:23"
        let named = AgentAccountPrefs.sessionPreferenceKey(pane, agent: "claude", account: "named")
        ChatLiveSessionPrefs.set("old-default-session", for: project, agent: "claude", preferenceKey: pane)
        XCTAssertEqual(CommandemChat.resumeID(agent: "claude", pick: .auto, project: project, preferenceKey: named),
                       "old-default-session")
        // Once the named account has its own record, that wins.
        ChatLiveSessionPrefs.set("named-own", for: project, agent: "claude", preferenceKey: named)
        XCTAssertEqual(CommandemChat.resumeID(agent: "claude", pick: .auto, project: project, preferenceKey: named),
                       "named-own")
    }

    func testSiblingRecordIsNotGuessedWhenAccountsDisagree() {
        let project = "Commandem", pane = "Commandem\u{1}tab:23"
        let a = AgentAccountPrefs.sessionPreferenceKey(pane, agent: "claude", account: "A")
        let b = AgentAccountPrefs.sessionPreferenceKey(pane, agent: "claude", account: "B")
        let c = AgentAccountPrefs.sessionPreferenceKey(pane, agent: "claude", account: "C")
        ChatLiveSessionPrefs.set("sa", for: project, agent: "claude", preferenceKey: a)
        ChatLiveSessionPrefs.set("sb", for: project, agent: "claude", preferenceKey: b)
        XCTAssertEqual(CommandemChat.resumeID(agent: "claude", pick: .auto, project: project, preferenceKey: c), "@latest")
        // Another provider never borrows a Claude session.
        XCTAssertNotEqual(CommandemChat.resumeID(agent: "codex", pick: .auto, project: project, preferenceKey: c), "sa")
    }

    func testLiveSessionCarriesAcrossAccountsOnlyWithoutAnOwnRecord() {
        XCTAssertTrue(CommandemChat.liveSessionCarriesAcrossAccounts(
            startedAgent: "claude", agent: "claude", startedProject: "P", project: "P", ownRecord: nil))
        XCTAssertFalse(CommandemChat.liveSessionCarriesAcrossAccounts(
            startedAgent: "claude", agent: "claude", startedProject: "P", project: "P", ownRecord: "mine"))
        XCTAssertFalse(CommandemChat.liveSessionCarriesAcrossAccounts(
            startedAgent: "codex", agent: "codex", startedProject: "P", project: "P", ownRecord: nil))
    }
}
