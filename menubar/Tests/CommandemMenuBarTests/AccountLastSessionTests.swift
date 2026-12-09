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
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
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

    /// 2026-12-09 (chat_events.log PANE-RESTART 13:15:15Z): the Admiral tab
    /// switched accounts and resumed the target's older record, dropping the
    /// live conversation. A live switch carries the live session even when the
    /// target account has a record of its own.
    func testLiveSessionCarriesAcrossAccountsEvenWithAnOwnRecord() {
        XCTAssertTrue(CommandemChat.liveSessionCarriesAcrossAccounts(
            startedAgent: "claude", agent: "claude", startedProject: "P", project: "P", ownRecord: nil))
        XCTAssertTrue(CommandemChat.liveSessionCarriesAcrossAccounts(
            startedAgent: "claude", agent: "claude", startedProject: "P", project: "Q", ownRecord: "mine") == false)
        XCTAssertTrue(CommandemChat.liveSessionCarriesAcrossAccounts(
            startedAgent: "claude", agent: "claude", startedProject: "P", project: "P", ownRecord: "mine"))
    }

    func testLiveCodexAccountSwitchCarriesOnlyTheSameProjectAndProvider() {
        XCTAssertTrue(CommandemChat.liveSessionCarriesAcrossAccounts(
            startedAgent: "codex", agent: "codex", startedProject: "P", project: "P", ownRecord: nil))
        XCTAssertTrue(CommandemChat.liveSessionCarriesAcrossAccounts(
            startedAgent: "codex", agent: "codex", startedProject: "P", project: "P", ownRecord: "older-thread"))
        XCTAssertFalse(CommandemChat.liveSessionCarriesAcrossAccounts(
            startedAgent: "codex", agent: "codex", startedProject: "P", project: "Q", ownRecord: nil))
        XCTAssertFalse(CommandemChat.liveSessionCarriesAcrossAccounts(
            startedAgent: "claude", agent: "codex", startedProject: "P", project: "P", ownRecord: nil))
        XCTAssertFalse(CommandemChat.liveSessionCarriesAcrossAccounts(
            startedAgent: "gemini", agent: "gemini", startedProject: "P", project: "P", ownRecord: nil))
    }

    func testCodexCarrySourceNamesOnlyTheDepartingLiveAccount() {
        func source(from: String? = "old", fork: Bool = false, resume: String? = "live-thread",
                    project: String = "P", agent: String = "codex", account: String = "new") -> String? {
            let previous = from.map {
                CommandemChat.StartArgs(
                    commandemPath: nil, project: "P", mode: "default", model: "", effort: "",
                    agent: "codex", account: $0, workbench: false, noSeed: false, privacyMode: .standard)
            }
            return CommandemChat.codexCarrySourceAccount(
                previous: previous, fork: fork, resume: resume,
                liveSessionID: "live-thread", project: project, agent: agent, account: account)
        }
        XCTAssertEqual(source(), "old")
        XCTAssertEqual(source(from: ""), "default")
        XCTAssertNil(source(account: "OLD"))
        XCTAssertNil(source(resume: "older-thread"))
        XCTAssertNil(source(resume: nil))
        XCTAssertNil(source(project: "Q"))
        XCTAssertNil(source(agent: "claude"))
        XCTAssertNil(source(fork: true))
        XCTAssertNil(source(from: nil))
    }

    /// 2026-11-28 (chat_events.log: PICK-SET auto->fresh at every relaunch): a
    /// pane with no record under its active account started "fresh" even though
    /// the same tab had a recorded session under another account, so the Admiral
    /// never resumed. The sibling record keeps the pick on Auto.
    func testPaneWithOnlyASiblingAccountRecordStaysAutoNotFresh() {
        let project = "Commandem", pane = "Commandem\u{1}tab:23"
        let named = AgentAccountPrefs.sessionPreferenceKey(pane, agent: "claude", account: "named")
        XCTAssertEqual(ChatPickPrefs.initialPick(project: project, prefKey: pane, sessionPref: named, agent: "claude"),
                       .fresh, "a pane with no record anywhere still starts new")
        ChatLiveSessionPrefs.set("old-default-session", for: project, agent: "claude", preferenceKey: pane)
        XCTAssertEqual(ChatPickPrefs.initialPick(project: project, prefKey: pane, sessionPref: named, agent: "claude"),
                       .auto, "a sibling-account record is this pane's conversation: resume it")
        let codex = AgentAccountPrefs.sessionPreferenceKey(pane, agent: "codex", account: "named")
        XCTAssertEqual(ChatPickPrefs.initialPick(project: project, prefKey: pane, sessionPref: codex, agent: "codex"), .fresh,
                       "another provider never counts a Claude record")
    }

    /// An agent or account change in a non-primary pane (the Admiral tab) must
    /// keep a pane with a recorded session on Auto, not persist fresh.
    func testAccountSwitchInATabWithARecordedSessionStaysAuto() {
        let project = "Commandem", pane = "Commandem\u{1}tab:23"
        XCTAssertEqual(ChatPickPrefs.pickAfterSwitch(project: project, base: pane, agent: "claude", account: "named"),
                       .fresh, "a tab with no record anywhere still starts new")
        let named = AgentAccountPrefs.sessionPreferenceKey(pane, agent: "claude", account: "named")
        ChatLiveSessionPrefs.set("admiral-session", for: project, agent: "claude", preferenceKey: named)
        XCTAssertEqual(ChatPickPrefs.pickAfterSwitch(project: project, base: pane, agent: "claude", account: "named"),
                       .auto, "its own account record: resume it")
        XCTAssertEqual(ChatPickPrefs.pickAfterSwitch(project: project, base: pane, agent: "claude", account: "other"),
                       .auto, "a sibling-account record: resume it")
    }
}
