import Foundation
import XCTest
@testable import CommandemMenuBar

/// Account preservation is not startup authority: a real tab's privacy
/// heartbeat must retain its volatile account, while replacement must revoke it.
/// These controls use only existing APIs and owned defaults/mount leases.
@MainActor
final class ProfileAccountPinHeartbeatTests: XCTestCase {
    @MainActor private final class Fixture {
        let project = "profile-pin-heartbeat-" + UUID().uuidString
        let suite = "profile-pin-heartbeat-defaults-" + UUID().uuidString
        let defaults: UserDefaults
        let previous: UserDefaults?
        let lease = OpenChatTabMounts.Lease()
        var extraLeases: [OpenChatTabMounts.Lease] = []
        var key: String { project + "\u{1}tab:0" }

        init() throws {
            defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
            previous = TestPrefsOverride.active
            TestPrefsOverride.active = defaults
            AgentAccountPrefs.setGlobal("default", agent: "claude")
            PrivacyModePrefs.set(.standard, project: project, paneKey: key)
            update(ephemeral: false)
        }

        func tab(ephemeral: Bool, started: Bool = false, agent: String = "claude",
                 file: Bool = false, executable: String = "/owned/fake-commandem-a") -> OpenChatTabMount {
            .init(project: project, preferenceKey: key, agent: agent, chatStarted: started,
                  ephemeral: ephemeral, fileTab: file, commandemPath: executable)
        }

        func update(ephemeral: Bool, started: Bool = false, agent: String = "claude",
                    file: Bool = false, executable: String = "/owned/fake-commandem-a") {
            OpenChatTabMounts.shared.update(lease, tabs: [tab(ephemeral: ephemeral, started: started,
                agent: agent, file: file, executable: executable)])
        }

        func pin(mode: PrivacyMode = .incognito) throws -> ProfileDefaultAccountSwitch.Change {
            PrivacyModePrefs.set(mode, project: project, paneKey: key)
            let change = try XCTUnwrap(ProfileDefaultAccountSwitch.apply(provider: "claude", account: "work"))
            XCTAssertEqual(change.pinned.count, 1)
            XCTAssertFalse(AgentAccountPrefs.hasOverride(agent: "claude", for: project, preferenceKey: key))
            XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "claude", for: project, preferenceKey: key), "default")
            return change
        }

        var account: String {
            ProfileDefaultAccountSwitch.account(agent: "claude", for: project, preferenceKey: key)
        }

        func close() {
            ProfileDefaultAccountSwitch.clearPrivatePin(agent: "claude", project: project, preferenceKey: key)
            OpenChatTabMounts.shared.remove(lease)
            for lease in extraLeases { OpenChatTabMounts.shared.remove(lease) }
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
    }

    func testFreshPrivatePinSurvivesPrivacyHeartbeatAndUndoRetiresIt() throws {
        for mode in [PrivacyMode.incognito, .strict] {
            let f = try Fixture(); defer { f.close() }
            let change = try f.pin(mode: mode)
            // Exact synchronous heartbeat delivery, not a guessed 10 s wait.
            f.update(ephemeral: true)
            XCTAssertEqual(f.account, "default", "PRIVACY_HEARTBEAT_DROPPED_THE_OPEN_TAB_ACCOUNT")
            XCTAssertFalse(AgentAccountPrefs.hasOverride(agent: "claude", for: f.project, preferenceKey: f.key))
            XCTAssertEqual(AgentAccountPrefs.account(agent: "claude", for: f.project, preferenceKey: f.key), "work",
                           "the private pin remains memory-only")
            XCTAssertTrue(change.undo())
            AgentAccountPrefs.setGlobal("later", agent: "claude")
            XCTAssertEqual(f.account, "later", "Undo must retire the actual preserved pin after a privacy refresh")
        }
    }

    func testPrivatePinSurvivesChatStartedOnlyRefresh() throws {
        let f = try Fixture(); defer { f.close() }
        _ = try f.pin()
        f.update(ephemeral: false, started: true)
        XCTAssertEqual(f.account, "default", "starting the same tab is not replacing it")
        XCTAssertFalse(AgentAccountPrefs.hasOverride(agent: "claude", for: f.project, preferenceKey: f.key))
    }

    func testPrivacyHeartbeatStillRevokesTheStrictIdleStartWitness() throws {
        let f = try Fixture(); defer { f.close() }
        let startup = try XCTUnwrap(OpenChatTabMounts.shared.captureIdle(project: f.project, preferenceKey: f.key))
        XCTAssertTrue(OpenChatTabMounts.shared.isCurrent(startup))
        f.update(ephemeral: true)
        XCTAssertFalse(OpenChatTabMounts.shared.isCurrent(startup),
                       "an account-only lifetime fix must never relax privacy admission for idle startup")
    }

    func testPrivatePinDoesNotSurviveMemberRemovalAndReaddOnTheSameLease() throws {
        let f = try Fixture(); defer { f.close() }
        _ = try f.pin()
        OpenChatTabMounts.shared.update(f.lease, tabs: [])
        // Do not read the resolver in the gap: the incarnation, not lazy
        // deletion after an intermediate read, must prevent ABA revival.
        f.update(ephemeral: false)
        XCTAssertEqual(f.account, "work", "same project/key/lease is insufficient after this member was removed")
    }

    func testPrivatePinDoesNotTransferToAReplacementLease() throws {
        let f = try Fixture(); defer { f.close() }
        _ = try f.pin()
        OpenChatTabMounts.shared.remove(f.lease)
        let replacement = OpenChatTabMounts.Lease()
        f.extraLeases.append(replacement)
        OpenChatTabMounts.shared.update(replacement, tabs: [f.tab(ephemeral: false)])
        XCTAssertEqual(f.account, "work", "a replacement host must not inherit the closed host's volatile pin")
    }

    func testPrivatePinRevokesProviderAndExecutableReplacementEvenIfIdentityReturns() throws {
        for replacement in ["provider", "executable"] {
            let f = try Fixture(); defer { f.close() }
            _ = try f.pin()
            if replacement == "provider" {
                f.update(ephemeral: false, agent: "codex")
            } else {
                f.update(ephemeral: false, executable: "/owned/fake-commandem-b")
            }
            // Return without an intermediate account read: stale pins cannot
            // become current again merely because visible fields match later.
            f.update(ephemeral: false)
            XCTAssertEqual(f.account, "work", "replacement must retire the old incarnation: " + replacement)
        }
    }

    func testPrivatePinRevokesFileTabReplacementEvenIfChatReturns() throws {
        let f = try Fixture(); defer { f.close() }
        _ = try f.pin()
        f.update(ephemeral: false, file: true)
        f.update(ephemeral: false)
        XCTAssertEqual(f.account, "work", "a chat returning after a file replacement is a new account-pin incarnation")
    }
}
