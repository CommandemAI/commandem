import Foundation
import XCTest
@testable import CommandemMenuBar

/// The mount's privacy flag is a heartbeat snapshot. A current pane decision
/// must govern automatic persistence before the next ten-second heartbeat.
@MainActor
final class ProfileDefaultAccountPrivacyTransitionTests: XCTestCase {
    @MainActor private final class Fixture {
        let project = "profile-privacy-transition-" + UUID().uuidString
        let suite = "profile-privacy-transition-defaults-" + UUID().uuidString
        let defaults: UserDefaults
        let previous: UserDefaults?
        let lease = OpenChatTabMounts.Lease()
        var key: String { project + "\u{1}tab:0" }
        init() {
            defaults = ScratchDefaults(suiteName: suite)!
            previous = TestPrefsOverride.active
            TestPrefsOverride.active = defaults
            AgentAccountPrefs.setGlobal("default", agent: "claude")
            PrivacyModePrefs.set(.standard, project: project, paneKey: key)
            // Deliberately do not refresh this descriptor after privacy changes.
            OpenChatTabMounts.shared.update(lease, tabs: [.init(project: project, preferenceKey: key,
                agent: "claude", chatStarted: false, ephemeral: false, fileTab: false)])
        }
        func close() {
            ProfileDefaultAccountSwitch.clearPrivatePin(agent: "claude", project: project, preferenceKey: key)
            OpenChatTabMounts.shared.remove(lease)
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
    }

    func testFreshIncognitoAndStrictDecisionsDoNotPersistBeforeMountHeartbeat() throws {
        for mode in [PrivacyMode.incognito, .strict] {
            let f = Fixture(); defer { f.close() }
            PrivacyModePrefs.set(mode, project: f.project, paneKey: f.key)
            XCTAssertEqual(PrivacyModePrefs.effective(project: f.project, paneKey: f.key), mode)
            let change = try XCTUnwrap(ProfileDefaultAccountSwitch.apply(provider: "claude", account: "work"))
            XCTAssertEqual(change.pinned.count, 1)
            XCTAssertEqual(AgentAccountPrefs.global(agent: "claude"), "work")
            XCTAssertFalse(AgentAccountPrefs.hasOverride(agent: "claude", for: f.project, preferenceKey: f.key),
                           "a fresh private decision must not wait for the mount heartbeat to prevent persistence")
            XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "claude", for: f.project, preferenceKey: f.key), "default",
                           "the already-open private tab still retains its original account in memory")
            XCTAssertEqual(AgentAccountPrefs.account(agent: "claude", for: f.project, preferenceKey: f.key), "work",
                           "the persistent resolver must contain only the new default, not a private auto-pin")
        }
    }

    func testStandardPaneStillPersistsItsPinAndOtherPanePrivacyDoesNotLeak() throws {
        let f = Fixture(); defer { f.close() }
        PrivacyModePrefs.set(.strict, project: f.project, paneKey: f.key + "-other")
        _ = try XCTUnwrap(ProfileDefaultAccountSwitch.apply(provider: "claude", account: "work"))
        XCTAssertTrue(AgentAccountPrefs.hasOverride(agent: "claude", for: f.project, preferenceKey: f.key))
        XCTAssertEqual(AgentAccountPrefs.account(agent: "claude", for: f.project, preferenceKey: f.key), "default")
    }

    func testReturningToStandardBeforeTheSwitchUsesTheCurrentExactPaneDecision() throws {
        let f = Fixture(); defer { f.close() }
        PrivacyModePrefs.set(.incognito, project: f.project, paneKey: f.key)
        PrivacyModePrefs.set(.standard, project: f.project, paneKey: f.key)
        _ = try XCTUnwrap(ProfileDefaultAccountSwitch.apply(provider: "claude", account: "work"))
        XCTAssertTrue(AgentAccountPrefs.hasOverride(agent: "claude", for: f.project, preferenceKey: f.key))
        XCTAssertEqual(AgentAccountPrefs.account(agent: "claude", for: f.project, preferenceKey: f.key), "default")
    }

    func testUndoRetiresAFreshPrivacyPinEvenWhenTheWitnessPredatesPrivacy() throws {
        let f = Fixture(); defer { f.close() }
        PrivacyModePrefs.set(.incognito, project: f.project, paneKey: f.key)
        let change = try XCTUnwrap(ProfileDefaultAccountSwitch.apply(provider: "claude", account: "work"))
        XCTAssertTrue(change.undo())
        XCTAssertFalse(AgentAccountPrefs.hasOverride(agent: "claude", for: f.project, preferenceKey: f.key))
        // Direct fixture change discriminates a leftover volatile preservation
        // pin from the restored inherited state. This is not a production call.
        AgentAccountPrefs.setGlobal("later", agent: "claude")
        XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "claude", for: f.project, preferenceKey: f.key), "later",
                       "Undo must remove the pin it created, even if the captured mount said standard")
    }
}
