import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// A secondary chat pane must not change what the primary pane resolves.
///
/// Background: 92f44c9b8 made `ChatModePrefs.setMode` fall through to the PROJECT
/// key when the pane passes a preference key but has no stored mode of its own
/// (the in-chat Access switch inherits the project's mode, then writes it). The
/// saved-view restore leaked through that (fixed in bd8500711). This audit covers
/// the other writers: the composer pill's Access items and an agent switch.
@MainActor
final class PanePreferenceIsolationTests: XCTestCase {
    private var suiteName = ""
    private var scratch: UserDefaults?

    override func setUp() {
        super.setUp()
        suiteName = "commandem-pane-isolation-test-\(UUID().uuidString)"
        scratch = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = scratch
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        scratch?.removePersistentDomain(forName: suiteName)
        scratch = nil
        super.tearDown()
    }

    /// The pill's Access items when there is no chat object (the only branch that
    /// writes the project key directly). In the app both call sites pass a chat,
    /// so this is latent, but a pane without a chat must still stay on its own key.
    func testAccessPickInASecondaryPaneWithoutAChatLeavesThePrimaryPaneAlone() throws {
        let project = "pane-isolation-pill-" + UUID().uuidString
        let secondaryKey = ChatRegistry.storageKey(for: project, secondary: true)
        // Primary pane: project-level mode "plan". Secondary pane: its own "acceptEdits".
        ChatModePrefs.setMode("plan", for: project, agent: "claude")
        ChatModePrefs.setExplicitMode("acceptEdits", preferenceKey: secondaryKey, agent: "claude")
        let primary = ProjectViewState(project: project)
        let secondary = ProjectViewState(project: project, prefKey: secondaryKey)
        XCTAssertEqual(primary.chatMode, "plan")
        XCTAssertEqual(secondary.chatMode, "acceptEdits")

        let binding = Binding<String>(get: { secondary.chatMode }, set: { secondary.chatMode = $0 })
        let items = ComposerProviderPill.accessMenuItems(agent: "claude", mode: binding, chat: nil, project: project)
        let fullLabel = ChatModePrefs.providerLabel("bypassPermissions", agent: "claude")
        let full = try XCTUnwrap(items.first { $0.title == fullLabel }, "Access items: \(items.map(\.title))")
        full.action?()

        XCTAssertEqual(secondary.chatMode, "bypassPermissions", "the secondary pane took the pick")
        XCTAssertEqual(ChatModePrefs.mode(for: project, agent: "claude", preferenceKey: secondaryKey), "bypassPermissions")
        XCTAssertEqual(ChatModePrefs.mode(for: project, agent: "claude"), "plan",
                       "the primary pane's mode must not change because the secondary pane picked one")
        XCTAssertEqual(ProjectViewState(project: project).chatMode, "plan")
    }

    /// Switching a secondary pane's agent assigns `chatMode`, whose `didSet` writes.
    /// That write must never change what the primary pane resolves for any agent.
    func testSwitchingAgentInASecondaryPaneDoesNotChangeThePrimaryPanesModes() {
        let project = "pane-isolation-agent-" + UUID().uuidString
        let secondaryKey = ChatRegistry.storageKey(for: project, secondary: true)
        ChatModePrefs.setMode("plan", for: project, agent: "claude")
        let agents = ["claude", "codex", "gemini", "antigravity", "local"]
        let before = Dictionary(uniqueKeysWithValues: agents.map {
            ($0, ChatModePrefs.mode(for: project, agent: $0)) })
        let secondary = ProjectViewState(project: project, prefKey: secondaryKey)
        for agent in agents + ["claude"] { secondary.chatAgent = agent }
        for agent in agents {
            XCTAssertEqual(ChatModePrefs.mode(for: project, agent: agent), before[agent],
                           "primary pane's \(agent) mode changed after the secondary pane switched agents")
        }
    }
}
