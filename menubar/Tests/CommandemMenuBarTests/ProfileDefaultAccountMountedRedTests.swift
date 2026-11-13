import Foundation
import XCTest
@testable import CommandemMenuBar

/// Apply this file FIRST to f4496b4e0: all APIs below exist on the untreated tree.
/// No process, model, filesystem registry or owner defaults are used.
@MainActor
final class ProfileDefaultAccountMountedRedTests: XCTestCase {
    private func withFixture(_ body: (String, UserDefaults, OpenChatTabMounts.Lease) throws -> Void) rethrows {
        let project = "profile-switch-" + UUID().uuidString
        let suite = "profile-switch-defaults-" + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        let old = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        let lease = OpenChatTabMounts.Lease()
        defer {
            OpenChatTabMounts.shared.remove(lease)
            for number in 0..<8 { ChatRegistry.shared.closeChatTab(namespace: project + "\u{1}tab:\(number)") }
            TestPrefsOverride.active = old
            defaults.removePersistentDomain(forName: suite)
        }
        AgentAccountPrefs.setGlobal("default", agent: "claude")
        try body(project, defaults, lease)
    }

    func testDefaultSwitchPreservesUnstartedAndSavedSessionMounts() {
        withFixture { project, _, lease in
            let keys = (0..<2).map { project + "\u{1}tab:\($0)" }
            OpenChatTabMounts.shared.update(lease, tabs: keys.map {
                .init(project: project, preferenceKey: $0, agent: "claude", chatStarted: false, ephemeral: false, fileTab: false)
            })
            ChatLiveSessionPrefs.set("synthetic-saved-session", for: project, agent: "claude", preferenceKey: keys[1])
            for key in keys { XCTAssertNil(ChatRegistry.shared.existingChat(project: project, key: key, agent: "claude")) }
            ProfileDefaultAccountSwitch.apply(provider: "claude", account: "work")
            XCTAssertEqual(AgentAccountPrefs.global(agent: "claude"), "work")
            for key in keys {
                XCTAssertTrue(AgentAccountPrefs.hasOverride(agent: "claude", for: project, preferenceKey: key), "every mounted inheriting chat needs a pin, even without a process")
                XCTAssertEqual(AgentAccountPrefs.account(agent: "claude", for: project, preferenceKey: key), "default")
            }
            XCTAssertEqual(ChatLiveSessionPrefs.id(for: project, agent: "claude", preferenceKey: keys[1]), "synthetic-saved-session")
            XCTAssertEqual(AgentAccountPrefs.account(agent: "claude", for: project, preferenceKey: project + "\u{1}tab:2"), "work", "unmounted tabs must still inherit the new default")
        }
    }

    func testClosedRetainedControllerIsNotPinnedAndExplicitOverrideIsUnchanged() throws {
        try withFixture { project, _, lease in
            let closed = project + "\u{1}tab:0"
            OpenChatTabMounts.shared.update(lease, tabs: [.init(project: project, preferenceKey: closed,
                agent: "claude", chatStarted: false, ephemeral: false, fileTab: false)])
            let retained = try XCTUnwrap(ChatRegistry.shared.mountedIdleChat(project: project, key: closed,
                agent: "claude", mounts: .shared))
            retained.setLastStartArgsForTesting(project: project, agent: "claude", account: "default")
            let explicit = project + "\u{1}tab:1"
            let other = project + "\u{1}tab:2"
            OpenChatTabMounts.shared.update(lease, tabs: [
                .init(project: project, preferenceKey: explicit, agent: "claude", chatStarted: false, ephemeral: false, fileTab: false),
                .init(project: project, preferenceKey: other, agent: "codex", chatStarted: false, ephemeral: false, fileTab: false),
            ])
            AgentAccountPrefs.set("spare", agent: "claude", for: project, preferenceKey: explicit)
            ProfileDefaultAccountSwitch.apply(provider: "claude", account: "work")
            XCTAssertFalse(AgentAccountPrefs.hasOverride(agent: "claude", for: project, preferenceKey: closed), "a controller retained in the registry is not an open pane")
            XCTAssertEqual(AgentAccountPrefs.account(agent: "claude", for: project, preferenceKey: explicit), "spare")
            XCTAssertFalse(AgentAccountPrefs.hasOverride(agent: "codex", for: project, preferenceKey: other))
            XCTAssertEqual(retained.startedAccount?.account, "default", "changing a default does not restart or rewrite a running chat")
        }
    }

    func testFooterDockAndChatDefaultCallersUseOneAuthority() throws {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        for name in ["UserProfile.swift", "DockMenu.swift", "CommandemChatPane.swift"] {
            let source = try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/" + name), encoding: .utf8)
            XCTAssertTrue(source.contains("ProfileDefaultAccountSwitch.select(provider:"), "\(name) bypasses the default-switch authority")
            if name != "UserProfile.swift" {
                XCTAssertFalse(source.contains("AgentAccountPrefs.setGlobal("), "\(name) must preserve open chats before changing the global default")
            }
        }
    }
}
