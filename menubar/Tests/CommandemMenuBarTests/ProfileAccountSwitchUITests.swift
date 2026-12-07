import XCTest
@testable import CommandemMenuBar

/// Owner-hit bugs after switching the Profile default account (2026-12-07):
/// the "New chats now use ..." banner never went away and had no close
/// control, and the sidebar profile row lost its usage percent when the new
/// default sat under the old 80 percent display floor.
@MainActor
final class ProfileAccountSwitchUITests: XCTestCase {
    private func isolatedModel() throws -> (CommandemModel, () -> Void) {
        let suite = "profile-account-switch-ui-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defaults.removePersistentDomain(forName: suite)
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        return (model, { defaults.removePersistentDomain(forName: suite) })
    }

    func testBannerLifetimeIsAboutEightSeconds() {
        XCTAssertEqual(ProfileDefaultAccountSwitch.bannerLifetime, 8)
    }

    func testBannerDismissesItselfAfterItsLifetime() async throws {
        let (model, cleanup) = try isolatedModel(); defer { cleanup() }
        ProfileDefaultAccountSwitch.announce(provider: "claude", account: "work", kept: 0,
                                             model: model, lifetime: 0.15) { true }
        XCTAssertEqual(model.toast, "New Claude chats now use work")
        XCTAssertNotNil(model.flashAction)
        try await Task.sleep(nanoseconds: 600_000_000)
        XCTAssertNil(model.toast, "the banner must lapse")
        XCTAssertNil(model.flashAction, "and take its Undo action with it")
    }

    func testUndoStillWorksBeforeTheBannerLapses() async throws {
        let (model, cleanup) = try isolatedModel(); defer { cleanup() }
        var undone = 0
        ProfileDefaultAccountSwitch.announce(provider: "claude", account: "work", kept: 0,
                                             model: model, lifetime: 5) { undone += 1; return true }
        let id = try XCTUnwrap(model.flashAction?.id)
        model.performFlashAction(id: id)
        XCTAssertEqual(undone, 1)
        XCTAssertNil(model.toast)
    }

    func testCloseButtonDismissesMessageAndActionAtOnce() throws {
        let (model, cleanup) = try isolatedModel(); defer { cleanup() }
        ProfileDefaultAccountSwitch.announce(provider: "claude", account: "work", kept: 2,
                                             model: model) { true }
        XCTAssertNotNil(model.toast)
        model.dismissFlash()
        XCTAssertNil(model.toast)
        XCTAssertNil(model.flashAction)
    }

    func testRecoveryActionsWithoutALifetimeStillWaitForTheOwner() async throws {
        let (model, cleanup) = try isolatedModel(); defer { cleanup() }
        model.flash("Open the new project", actionTitle: "Open") {}
        try await Task.sleep(nanoseconds: 300_000_000)
        XCTAssertNotNil(model.flashAction, "only the account banner opts in to auto-dismiss")
    }

    private func row(_ provider: String, _ account: String, _ window: String, _ pct: Double) -> FleetUsageRow {
        FleetUsageRow(provider: provider, account: account, kind: "subscription", window: window,
                      evidence: "reported", used_pct: pct, resets_at: nil, as_of: nil, freshness: 0, source: "s",
                      limit_state: "ok", cache_state: "fresh")
    }

    /// Live data on 2026-12-07: claude default 97 percent (shown), the account
    /// the owner switched to 26 percent (hidden by the 80 percent floor).
    func testFooterShowsTheSwitchedAccountPercentBelowTheOldFloor() {
        let rows = [row("claude", "default", "7d", 97), row("claude", "share", "7d", 26),
                    row("codex", "default", "7d", 30)]
        let before = ProfileFooterSummary.make(rows: rows, defaultAccounts: ["claude": "default"], focus: "claude")
        XCTAssertEqual(before.figure, "97%")
        let after = ProfileFooterSummary.make(rows: rows, defaultAccounts: ["claude": "share"], focus: "claude")
        XCTAssertEqual(after.figure, "26%")
        XCTAssertEqual(after.provider, "claude")
        XCTAssertEqual(after.account, "share")
    }

    func testAnAtRiskDefaultOfAnotherProviderStillOutranksTheFocusedAccount() {
        let rows = [row("claude", "share", "7d", 26), row("codex", "default", "7d", 91)]
        let s = ProfileFooterSummary.make(rows: rows, defaultAccounts: ["claude": "share"], focus: "claude")
        XCTAssertEqual(s.figure, "91%")
        XCTAssertEqual(s.provider, "codex")
    }

    func testFocusedAccountWithNoReadingStaysQuietNotZero() {
        let s = ProfileFooterSummary.make(rows: [row("claude", "other", "7d", 40)],
                                          defaultAccounts: ["claude": "share"], focus: "claude")
        XCTAssertNil(s.figure)
    }
}
