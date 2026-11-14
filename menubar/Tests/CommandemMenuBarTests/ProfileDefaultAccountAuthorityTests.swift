import Foundation
import XCTest
@testable import CommandemMenuBar

/// New seam controls: run after product compilation, then repeat with the
/// supplied compile-valid harmful patch. Their initial compile absence is NOT RED.
@MainActor
final class ProfileDefaultAccountAuthorityTests: XCTestCase {
    @MainActor private final class Fixture {
        let project = "profile-authority-" + UUID().uuidString
        let suite = "profile-authority-defaults-" + UUID().uuidString
        let defaults: UserDefaults
        let previous: UserDefaults?
        let lease = OpenChatTabMounts.Lease()
        var tabs: [OpenChatTabMount] = []
        init() {
            defaults = ScratchDefaults(suiteName: suite)!
            previous = TestPrefsOverride.active
            TestPrefsOverride.active = defaults
            AgentAccountPrefs.setGlobal("default", agent: "claude")
        }
        func key(_ number: Int) -> String { project + "\u{1}tab:\(number)" }
        func mount(_ number: Int, agent: String = "claude", started: Bool = false, ephemeral: Bool = false, file: Bool = false) {
            tabs.append(.init(project: project, preferenceKey: key(number), agent: agent,
                chatStarted: started, ephemeral: ephemeral, fileTab: file))
            OpenChatTabMounts.shared.update(lease, tabs: tabs)
        }
        func close() {
            OpenChatTabMounts.shared.remove(lease)
            for number in 0..<8 {
                ProfileDefaultAccountSwitch.clearPrivatePin(agent: "claude", project: project, preferenceKey: key(number))
                ChatRegistry.shared.closeChatTab(namespace: key(number))
            }
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
    }

    func testSnapshotIncludesIdleStartedPrivateAndDeduplicatesIdenticalHosts() throws {
        let f = Fixture(); defer { f.close() }
        f.mount(0); f.mount(1, started: true); f.mount(2, ephemeral: true); f.mount(3, file: true)
        let second = OpenChatTabMounts.Lease(); defer { OpenChatTabMounts.shared.remove(second) }
        OpenChatTabMounts.shared.update(second, tabs: [f.tabs[0]])
        guard case .ready(let witnesses) = OpenChatTabMounts.shared.accountSwitchSnapshot else { return XCTFail("consistent real leases must be admitted") }
        XCTAssertEqual(Set(witnesses.filter { $0.tab.project == f.project }.map(\.tab.preferenceKey)), Set([f.key(0), f.key(1), f.key(2)]))
        XCTAssertEqual(witnesses.filter { $0.tab.project == f.project }.count, 3)
        XCTAssertTrue(witnesses.filter { $0.tab.project == f.project }.allSatisfy { OpenChatTabMounts.shared.isCurrent($0) })
    }

    func testAmbiguousIdentityRefusesBeforeAnyPreferenceWrite() {
        let f = Fixture(); defer { f.close() }
        f.mount(0)
        let second = OpenChatTabMounts.Lease(); defer { OpenChatTabMounts.shared.remove(second) }
        OpenChatTabMounts.shared.update(second, tabs: [.init(project: f.project, preferenceKey: f.key(0),
            agent: "codex", chatStarted: false, ephemeral: false, fileTab: false)])
        let before = f.defaults.dictionaryRepresentation()
        if case .ambiguous = OpenChatTabMounts.shared.accountSwitchSnapshot {} else { XCTFail("duplicate namespace with a different engine must refuse") }
        XCTAssertNil(ProfileDefaultAccountSwitch.apply(provider: "claude", account: "work"))
        XCTAssertEqual(f.defaults.dictionaryRepresentation() as NSDictionary, before as NSDictionary)
    }

    func testPrivatePinIsVolatileAndCannotTransferToAReplacementLease() throws {
        let f = Fixture(); defer { f.close() }
        f.mount(0, ephemeral: true)
        let change = try XCTUnwrap(ProfileDefaultAccountSwitch.apply(provider: "claude", account: "work"))
        XCTAssertEqual(change.pinned.count, 1)
        XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "claude", for: f.project, preferenceKey: f.key(0)), "default")
        XCTAssertFalse(AgentAccountPrefs.hasOverride(agent: "claude", for: f.project, preferenceKey: f.key(0)), "private auto-pins must not be persisted")
        XCTAssertEqual(AgentAccountPrefs.account(agent: "claude", for: f.project, preferenceKey: f.key(0)), "work", "the persistent resolver has only the new global default")
        let next = OpenChatTabMounts.Lease(); defer { OpenChatTabMounts.shared.remove(next) }
        OpenChatTabMounts.shared.remove(f.lease)
        OpenChatTabMounts.shared.update(next, tabs: [f.tabs[0]])
        XCTAssertEqual(ProfileDefaultAccountSwitch.account(agent: "claude", for: f.project, preferenceKey: f.key(0)), "work", "a new owner with reused text cannot inherit a private pin")
        XCTAssertTrue(change.undo())
        XCTAssertFalse(AgentAccountPrefs.hasOverride(agent: "claude", for: f.project, preferenceKey: f.key(0)))
    }

    func testUndoIsOnceOnlyAndPreservesNewChatsAndLaterExplicitOverrides() throws {
        let f = Fixture(); defer { f.close() }
        f.mount(0); f.mount(1)
        let change = try XCTUnwrap(ProfileDefaultAccountSwitch.apply(provider: "claude", account: "work"))
        f.mount(2)
        AgentAccountPrefs.set("spare", agent: "claude", for: f.project, preferenceKey: f.key(1))
        XCTAssertTrue(change.undo())
        XCTAssertFalse(change.undo(), "one disclosure cannot undo twice")
        XCTAssertEqual(AgentAccountPrefs.global(agent: "claude"), "default")
        XCTAssertFalse(AgentAccountPrefs.hasOverride(agent: "claude", for: f.project, preferenceKey: f.key(0)))
        XCTAssertEqual(AgentAccountPrefs.account(agent: "claude", for: f.project, preferenceKey: f.key(1)), "spare")
        XCTAssertEqual(AgentAccountPrefs.account(agent: "claude", for: f.project, preferenceKey: f.key(2)), "work", "a chat opened after the click is preserved during Undo")
    }

    func testUndoCannotOverrideANewerDefaultAndStartedAccountUsesActualStart() throws {
        let f = Fixture(); defer { f.close() }
        f.mount(0)
        let c = try XCTUnwrap(ChatRegistry.shared.mountedIdleChat(project: f.project, key: f.key(0), agent: "claude", mounts: .shared))
        c.setLastStartArgsForTesting(project: f.project, agent: "claude", account: "spare")
        f.tabs[0] = .init(project: f.project, preferenceKey: f.key(0), agent: "claude", chatStarted: true, ephemeral: false, fileTab: false)
        OpenChatTabMounts.shared.update(f.lease, tabs: f.tabs)
        let change = try XCTUnwrap(ProfileDefaultAccountSwitch.apply(provider: "claude", account: "work"))
        XCTAssertEqual(AgentAccountPrefs.account(agent: "claude", for: f.project, preferenceKey: f.key(0)), "spare")
        AgentAccountPrefs.setGlobal("later", agent: "claude")
        XCTAssertFalse(change.undo())
        XCTAssertEqual(AgentAccountPrefs.global(agent: "claude"), "later")
    }

    func testProviderSignInTargetKeepsSelectedProviderAndAccount() {
        for provider in ["claude", "codex", "gemini"] {
            let target = ProfileAccountSetupTarget(provider: provider, account: "work", commandemPath: "/synthetic/commandem")
            XCTAssertEqual(target.identity.provider, provider)
            XCTAssertEqual(target.identity.profile, "work")
            XCTAssertEqual(target.identity.commandemPath, "/synthetic/commandem")
            XCTAssertEqual(target.identity.scopeKey, "profile-footer:" + provider)
        }
    }
}
