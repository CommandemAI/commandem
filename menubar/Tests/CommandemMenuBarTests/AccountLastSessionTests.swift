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
}
