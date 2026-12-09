import Foundation
import XCTest
@testable import CommandemMenuBar

/// The composer follows the running tab while profile defaults retain their
/// existing behavior for future chats and the Profile footer.
@MainActor
final class ComposerMeterFollowsAccountTests: XCTestCase {
    private func row(_ account: String, _ pct: Double) -> FleetUsageRow {
        FleetUsageRow(provider: "claude", account: account, kind: "subscription", window: "7d",
                      used_pct: pct, source: "test")
    }

    func testDefaultTabMeterIgnoresSharePreferenceAndFollowsAccountSwitch() throws {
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
        AgentAccountPrefs.setGlobal("default", agent: "claude")
        let tabs = (0..<2).map { OpenChatTabMount(project: project, preferenceKey: project + "\u{1}tab:\($0)",
            agent: "claude", chatStarted: false, ephemeral: false, fileTab: false) }
        OpenChatTabMounts.shared.update(lease, tabs: tabs)
        let rows = [row("default", 24), row("share", 79)]
        let before = AccountUsageStore.shared.switchRefreshRequests

        XCTAssertNotNil(ProfileDefaultAccountSwitch.apply(provider: "claude", account: "share"))

        // Changing the profile default does not restart the running tab.
        let tabAccount = ProfileDefaultAccountSwitch.account(agent: "claude", for: project,
                                                            preferenceKey: tabs[0].preferenceKey)
        XCTAssertEqual(tabAccount, "default")
        let shown = ComposerMeterAccount.displayed(tabAccount: tabAccount)
        XCTAssertEqual(shown, "default")
        XCTAssertEqual(ComposerMeterAccount.weeklyRow(rows: rows, provider: "claude", account: shown)?.used_pct, 24)
        let switched = ComposerMeterAccount.displayed(tabAccount: "share")
        XCTAssertEqual(ComposerMeterAccount.weeklyRow(rows: rows, provider: "claude", account: switched)?.used_pct, 79)
        XCTAssertGreaterThan(AccountUsageStore.shared.switchRefreshRequests, before,
                             "the switch asks the usage store to refresh now")
    }

    func testProcessIdentityPrefersLedgerAndDefaultsWhenFlagIsMissing() {
        XCTAssertEqual(ComposerMeterAccount.processAccount(arguments: ["chat", "p"]), "default")
        XCTAssertEqual(ComposerMeterAccount.processAccount(arguments: ["chat", "--account", "share", "p"]), "share")
        XCTAssertEqual(ComposerMeterAccount.processAccount(arguments: ["chat", "--account=share", "p"]), "share")
        XCTAssertEqual(ComposerMeterAccount.processAccount(
            ledgerAccount: "default", arguments: ["chat", "--account=share", "p"]), "default")
    }

    func testOldReadingCannotPaintUnderNewAccount() {
        XCTAssertEqual(ComposerMeterAccount.scopedReading(24, fetchedFor: "default", displaying: "default"), 24)
        XCTAssertNil(ComposerMeterAccount.scopedReading(24, fetchedFor: "default", displaying: "share"))
    }

}

/// The pane re-fetches usage when the tab starts on a different account.
@MainActor
final class ComposerMeterRefetchTests: XCTestCase {
    func testFetchKeyChangesOnlyWhenTheRunningTabSwitches() {
        let defaults = ScratchDefaults(suiteName: "meter-refetch-" + UUID().uuidString)!
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous }
        func key(_ account: String) -> String {
            ComposerMeterAccount.fetchKey(
                kind: "usage", project: "p", agent: "claude",
                tabAccount: ComposerMeterAccount.displayed(tabAccount: account))
        }
        AgentAccountPrefs.setGlobal("default", agent: "claude")
        let before = key("default")
        AgentAccountPrefs.setGlobal("share", agent: "claude")
        XCTAssertEqual(key("default"), before)
        XCTAssertNotEqual(key("share"), before)
        XCTAssertTrue(key("share").hasSuffix("|share"))
    }
}
