import XCTest
@testable import CommandemMenuBar

@MainActor
final class IndependentChatPaneTests: XCTestCase {
    func testSameProjectPanesOwnDifferentChatObjects() {
        let project = "two-pane-" + UUID().uuidString
        let primary = ChatRegistry.shared.chat(for: project)
        let secondary = ChatRegistry.shared.chat(for: project, secondary: true)

        XCTAssertFalse(primary === secondary)
        XCTAssertTrue(ChatRegistry.shared.chat(for: project) === primary)
        XCTAssertTrue(ChatRegistry.shared.chat(for: project, secondary: true) === secondary)
        XCTAssertEqual(primary.registryProject, project)
        XCTAssertEqual(secondary.registryProject, project)
        XCTAssertEqual(primary.registryPreferenceKey, project)
        XCTAssertEqual(secondary.registryPreferenceKey,
                       ChatRegistry.storageKey(for: project, secondary: true))
    }

    func testOnePaneKeepsADistinctRuntimeForEachProvider() {
        let project = "provider-slots-" + UUID().uuidString
        let claude = ChatRegistry.shared.chat(for: project, agent: "claude")
        let codex = ChatRegistry.shared.chat(for: project, agent: "codex")

        XCTAssertFalse(claude === codex)
        XCTAssertTrue(ChatRegistry.shared.chat(for: project, agent: "claude") === claude)
        XCTAssertTrue(ChatRegistry.shared.chat(for: project, agent: "codex") === codex)
        XCTAssertEqual(claude.registryPreferenceKey, project)
        XCTAssertEqual(codex.registryPreferenceKey, project)
        XCTAssertEqual(claude.registryAgent, "claude")
        XCTAssertEqual(codex.registryAgent, "codex")
    }

    func testOnePaneRestoresEachProvidersSessionPick() {
        let project = "provider-picks-" + UUID().uuidString
        defer {
            ChatPickPrefs.setPick(.auto, for: project, agent: "claude")
            ChatPickPrefs.setPick(.auto, for: project, agent: "codex")
            UserDefaults.standard.removeObject(forKey: "commandem.chatAgent.\(project)")
        }

        ChatAgentPrefs.setAgent("claude", for: project)
        let state = ProjectViewState(project: project)
        state.chatPick = .resume("claude-thread")
        state.chatAgent = "codex"
        state.chatPick = .providerResume("codex", "codex-thread")
        state.chatAgent = "claude"
        XCTAssertEqual(state.chatPick, .resume("claude-thread"))
        state.chatAgent = "codex"
        XCTAssertEqual(state.chatPick, .providerResume("codex", "codex-thread"))
    }

    func testSecondaryPanePersistsProviderPickAndLiveSessionSeparately() {
        let project = "two-pane-prefs-" + UUID().uuidString
        let secondaryKey = ChatRegistry.storageKey(for: project, secondary: true)
        defer {
            UserDefaults.standard.removeObject(forKey: "commandem.chatAgent.\(project)")
            UserDefaults.standard.removeObject(forKey: "commandem.chatAgent.\(secondaryKey)")
            ChatPickPrefs.setPick(.auto, for: project)
            ChatPickPrefs.setPick(.auto, for: secondaryKey)
            ChatLiveSessionPrefs.clear(for: project, agent: "codex")
            ChatLiveSessionPrefs.clear(for: project, agent: "claude",
                                       preferenceKey: secondaryKey)
        }

        ChatAgentPrefs.setAgent("codex", for: project)
        let primary = ProjectViewState(project: project)
        let secondary = ProjectViewState(project: project, prefKey: secondaryKey)

        XCTAssertEqual(primary.chatAgent, "codex")
        XCTAssertEqual(primary.chatPick, .auto)
        XCTAssertEqual(secondary.chatAgent, "codex", "new pane inherits provider")
        XCTAssertEqual(secondary.chatPick, .fresh, "new pane must not adopt @latest")

        secondary.chatAgent = "claude"
        XCTAssertEqual(secondary.chatPick, .fresh,
                       "switching a new pane to Claude must not adopt the primary/latest thread")
        secondary.chatPick = .resume("claude-secondary")
        ChatLiveSessionPrefs.set("live-secondary", for: project, agent: "claude",
                                 preferenceKey: secondaryKey)
        ChatLiveSessionPrefs.set("live-primary", for: project, agent: "codex")

        let restoredPrimary = ProjectViewState(project: project)
        let restoredSecondary = ProjectViewState(project: project, prefKey: secondaryKey)
        XCTAssertEqual(restoredPrimary.chatAgent, "codex")
        XCTAssertEqual(restoredPrimary.chatPick, .auto)
        XCTAssertEqual(restoredSecondary.chatAgent, "claude")
        XCTAssertEqual(restoredSecondary.chatPick, .resume("claude-secondary"))
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: project, agent: "codex"),
                       "live-primary")
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: project, agent: "claude",
                                               preferenceKey: secondaryKey),
                       "live-secondary")
        XCTAssertNil(ChatLiveSessionPrefs.id(for: project, agent: "claude"))
    }
}
