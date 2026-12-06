import Foundation
import XCTest
@testable import CommandemMenuBar

/// Owner 2026-12-06: the usage meter follows the account chosen in the Profile
/// default-account picker and refreshes at once; open chats keep their own
/// account for work and show it as a secondary line.
@MainActor
final class ComposerMeterFollowsAccountTests: XCTestCase {
    private func row(_ account: String, _ pct: Double) -> FleetUsageRow {
        FleetUsageRow(provider: "claude", account: account, kind: "subscription", window: "7d",
                      used_pct: pct, source: "test")
    }

    func testTwoTabsOnAccountAMeterResolvesToBAfterApply() throws {
        let project = "meter-follows-" + UUID().uuidString
        let suite = "meter-follows-defaults-" + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        let lease = OpenChatTabMounts.Lease()
        defer {
            OpenChatTabMounts.shared.remove(lease)
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        AgentAccountPrefs.setGlobal("A", agent: "claude")
        let tabs = (0..<2).map { OpenChatTabMount(project: project, preferenceKey: project + "\u{1}tab:\($0)",
            agent: "claude", chatStarted: false, ephemeral: false, fileTab: false) }
        OpenChatTabMounts.shared.update(lease, tabs: tabs)
        let rows = [row("A", 40), row("B", 7)]
        let before = AccountUsageStore.shared.switchRefreshRequests

        XCTAssertNotNil(ProfileDefaultAccountSwitch.apply(provider: "claude", account: "B"))

        // Both open tabs stay on A for work.
        let tabAccount = ProfileDefaultAccountSwitch.account(agent: "claude", for: project,
                                                            preferenceKey: tabs[0].preferenceKey)
        XCTAssertEqual(tabAccount, "A")
        let shown = ComposerMeterAccount.displayed(agent: "claude", tabAccount: tabAccount)
        XCTAssertEqual(shown, "B", "the meter follows the selected default, not the tab")
        XCTAssertEqual(ComposerMeterAccount.weeklyRow(rows: rows, provider: "claude", account: shown)?.used_pct, 7)
        XCTAssertNotNil(ComposerMeterAccount.tabNote(agent: "claude", tabAccount: tabAccount),
                        "a tab on a different account names it")
        XCTAssertGreaterThan(AccountUsageStore.shared.switchRefreshRequests, before,
                             "the switch asks the usage store to refresh now")
    }

    func testNoNoteWhenTabMatchesSelected() {
        let defaults = ScratchDefaults(suiteName: "meter-note-" + UUID().uuidString)!
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous }
        AgentAccountPrefs.setGlobal("B", agent: "claude")
        XCTAssertNil(ComposerMeterAccount.tabNote(agent: "claude", tabAccount: "B"))
    }
}

/// The pane re-fetches usage when the account-changed notification posts.
@MainActor
final class ComposerMeterRefetchTests: XCTestCase {
    func testFetchKeyChangesWhenTheSelectedDefaultChanges() {
        let defaults = ScratchDefaults(suiteName: "meter-refetch-" + UUID().uuidString)!
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous }
        func key() -> String {
            ComposerMeterAccount.fetchKey(
                kind: "usage", project: "p", agent: "claude",
                tabAccount: ComposerMeterAccount.displayed(agent: "claude", tabAccount: "A"))
        }
        AgentAccountPrefs.setGlobal("A", agent: "claude")
        let before = key()
        AgentAccountPrefs.setGlobal("B", agent: "claude")
        XCTAssertNotEqual(key(), before, "a new selected default must re-run the usage fetch task")
        XCTAssertTrue(key().hasSuffix("|B"))
    }

    func testPaneReResolvesOnItsOwnAgentsAccountChangeOnly() {
        XCTAssertTrue(ComposerMeterAccount.refetchesOnAccountChange(changedAgent: "claude", paneAgent: "claude"))
        XCTAssertTrue(ComposerMeterAccount.refetchesOnAccountChange(changedAgent: nil, paneAgent: "claude"),
                      "an unnamed change is treated as relevant")
        XCTAssertFalse(ComposerMeterAccount.refetchesOnAccountChange(changedAgent: "codex", paneAgent: "claude"))
    }
}
