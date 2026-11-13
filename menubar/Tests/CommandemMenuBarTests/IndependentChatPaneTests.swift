import XCTest
@testable import CommandemMenuBar

// ISOLATION: ChatAgentPrefs/ChatPickPrefs/ChatLiveSessionPrefs have no
// injectable `defaults` parameter -- routed through TestPrefsOverride into a
// per-test isolated suite instead of racing other `swift test` processes on
// the real, shared defaults domain.
@MainActor
final class IndependentChatPaneTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!
    private var ownedChats: [CommandemChat] = []
    private var registryOwnership: ChatRegistryFixtureOwnership?

    override func setUp() {
        super.setUp()
        registryOwnership = ChatRegistryFixtureOwnership(owner: name)
        suiteName = "commandem-independent-chat-pane-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        closeOwnedChats()
        registryOwnership?.assertReleased()
        registryOwnership = nil
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    private func chat(for project: String, secondary: Bool = false, agent: String? = nil) -> CommandemChat {
        let owned = ChatRegistry.shared.chat(for: project, secondary: secondary, agent: agent)
        registryOwnership?.record(owned)
        if !ownedChats.contains(where: { $0 === owned }) { ownedChats.append(owned) }
        return owned
    }

    private func closeOwnedChats() {
        let registry = ChatRegistry.shared
        for owned in ownedChats {
            let namespace = owned.registryPreferenceKey
            guard registry.existingChat(project: owned.registryProject, key: namespace,
                                        agent: owned.registryAgent) === owned else {
                owned.stop()
                continue
            }
            // Last-tab protection needs a sibling before an owned root can close. The sibling is
            // only private fixture tab state; it never allocates a controller or starts a process.
            if !ChatRegistry.isChatTabKey(namespace), ChatTabStore.isOpen(namespace: namespace) {
                if ChatTabStore.state(for: namespace).ids.count == 1 {
                    _ = ChatTabStore.addTab(to: namespace)
                }
                _ = ChatTabStore.closeTab(0, in: namespace)
            }
            registry.closeChatTab(namespace: namespace)
        }
        ownedChats = []
    }

    func testSecondaryProjectTabUsesItsOwnMemoryOrRoadmap() {
        XCTAssertEqual(ProjectViewState.initialTab(
            isSecondary: true, projectDefault: nil, savedPaneTab: nil,
            legacyGlobalTab: ProjectDetailView.Tab.chat.rawValue), .overview,
            "a new secondary project must ignore global tab history and open the roadmap with toolbar")
        XCTAssertEqual(ProjectViewState.initialTab(
            isSecondary: true, projectDefault: nil,
            savedPaneTab: ProjectDetailView.Tab.files.rawValue,
            legacyGlobalTab: ProjectDetailView.Tab.chat.rawValue), .files,
            "a destination project that was already used in the secondary pane restores its own tab")
    }

    func testPrimaryProjectTabFallbackRemainsUnchanged() {
        XCTAssertEqual(ProjectViewState.initialTab(
            isSecondary: false, projectDefault: nil, savedPaneTab: nil,
            legacyGlobalTab: ProjectDetailView.Tab.stats.rawValue), .stats)
        XCTAssertEqual(ProjectViewState.initialTab(
            isSecondary: false, projectDefault: nil, savedPaneTab: nil,
            legacyGlobalTab: nil), .chat)
    }

    func testSameProjectPanesOwnDifferentChatObjects() {
        let project = "two-pane-" + UUID().uuidString
        let primary = chat(for: project)
        let secondary = chat(for: project, secondary: true)

        XCTAssertFalse(primary === secondary)
        XCTAssertTrue(chat(for: project) === primary)
        XCTAssertTrue(chat(for: project, secondary: true) === secondary)
        XCTAssertEqual(primary.registryProject, project)
        XCTAssertEqual(secondary.registryProject, project)
        XCTAssertEqual(primary.registryPreferenceKey, project)
        XCTAssertEqual(secondary.registryPreferenceKey,
                       ChatRegistry.storageKey(for: project, secondary: true))
    }

    func testOnePaneKeepsADistinctRuntimeForEachProvider() {
        let project = "provider-slots-" + UUID().uuidString
        let claude = chat(for: project, agent: "claude")
        let codex = chat(for: project, agent: "codex")

        XCTAssertFalse(claude === codex)
        XCTAssertTrue(chat(for: project, agent: "claude") === claude)
        XCTAssertTrue(chat(for: project, agent: "codex") === codex)
        XCTAssertEqual(claude.registryPreferenceKey, project)
        XCTAssertEqual(codex.registryPreferenceKey, project)
        XCTAssertEqual(claude.registryAgent, "claude")
        XCTAssertEqual(codex.registryAgent, "codex")

        let registry = ChatRegistry.shared
        let unrelatedProject = "independent-cleanup-unrelated-" + UUID().uuidString
        let unrelatedKey = ChatRegistry.chatTabKey(paneKey: unrelatedProject, tab: 1)
        let unrelated = registry.chat(project: unrelatedProject, key: unrelatedKey, agent: "codex")
        defer { registry.closeChatTab(namespace: unrelatedKey) }
        XCTAssertTrue(registry.existingChat(for: project, agent: "claude") === claude)
        XCTAssertTrue(registry.existingChat(for: project, agent: "codex") === codex)
        XCTAssertTrue(registry.existingChat(project: unrelatedProject, key: unrelatedKey, agent: "codex") === unrelated)

        closeOwnedChats()

        XCTAssertNil(registry.existingChat(for: project, agent: "claude"),
                     "fixture close must unregister its exact owned Claude controller")
        XCTAssertNil(registry.existingChat(for: project, agent: "codex"),
                     "fixture close must unregister its exact owned Codex controller")
        XCTAssertTrue(registry.existingChat(project: unrelatedProject, key: unrelatedKey, agent: "codex") === unrelated,
                      "fixture close must not clear unrelated registry controllers")
    }

    func testAgentSwitchStopsAStartedButUnusedProviderProxy() async throws {
        let project = "provider-release-" + UUID().uuidString
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent(project)
        try FileManager.default.createDirectory(at: root,
                                                withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let fixture = root.appendingPathComponent("idle-chat-fixture")
        try "#!/bin/sh\nwhile :; do sleep 1; done\n".write(
            to: fixture, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700],
                                              ofItemAtPath: fixture.path)

        let claude = chat(for: project, agent: "claude")
        let codex = chat(for: project, agent: "codex")
        defer { claude.stop(); codex.stop() }
        claude.start(commandemPath: fixture.path, project: project,
                     mode: "default", resume: nil, agent: "claude")
        // Let the detached stdout reader enter its blocking read. The old
        // availableData path then crashed when the switch closed that handle.
        try await Task.sleep(nanoseconds: 50_000_000)
        XCTAssertTrue(claude.isRunning, "fixture must own a real process before the switch")
        XCTAssertFalse(claude.busy)
        XCTAssertFalse(claude.hasMessages)

        ChatRegistry.shared.releaseUnusedProviderChat(claude,
                                                      replacingWith: codex)
        try await Task.sleep(nanoseconds: 50_000_000)

        XCTAssertFalse(claude.isRunning,
                       "the abandoned blank proxy must release its project lock slot")
        XCTAssertTrue(chat(for: project, agent: "claude") === claude,
                      "the provider slot remains resumable when selected again")
    }

    func testAgentSwitchPreservesProviderSlotsThatOwnWork() throws {
        let project = "provider-preserve-" + UUID().uuidString
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent(project)
        try FileManager.default.createDirectory(at: root,
                                                withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let fixture = root.appendingPathComponent("active-chat-fixture")
        try "#!/bin/sh\nwhile :; do sleep 1; done\n".write(
            to: fixture, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700],
                                              ofItemAtPath: fixture.path)

        let claude = chat(for: project, agent: "claude")
        let codex = chat(for: project, agent: "codex")
        defer { claude.stop(); codex.stop() }
        claude.start(commandemPath: fixture.path, project: project,
                     mode: "default", resume: nil, agent: "claude")
        claude.testSetMessages([
            .init(role: "assistant", text: "work from the Claude session")
        ])
        XCTAssertTrue(claude.isRunning)

        ChatRegistry.shared.releaseUnusedProviderChat(claude,
                                                      replacingWith: codex)

        XCTAssertTrue(claude.isRunning,
                      "a provider that owns work remains available in the background")
        XCTAssertTrue(claude.hasMessages,
                      "a provider transcript is retained across picker switches")
    }

    func testOnePaneRestoresEachProvidersSessionPick() {
        let project = "provider-picks-" + UUID().uuidString
        defer {
            ChatPickPrefs.setPick(.auto, for: project, agent: "claude")
            ChatPickPrefs.setPick(.auto, for: project, agent: "codex")
            defaults.removeObject(forKey: "commandem.chatAgent.\(project)")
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
            defaults.removeObject(forKey: "commandem.chatAgent.\(project)")
            defaults.removeObject(forKey: "commandem.chatAgent.\(secondaryKey)")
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
