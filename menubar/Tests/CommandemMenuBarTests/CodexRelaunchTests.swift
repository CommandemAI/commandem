import XCTest
@testable import CommandemMenuBar

// ISOLATION: every pref store here (ChatAgentPrefs/AgentAccountPrefs/
// ChatLiveSessionPrefs/ChatPickPrefs) has no injectable `defaults`
// parameter -- routed through TestPrefsOverride into a per-test isolated
// suite instead of racing other `swift test` processes on the real,
// shared UserDefaults.standard domain.
@MainActor
final class CodexRelaunchTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-codex-relaunch-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    private func clean(_ project: String) {
        for key in defaults.dictionaryRepresentation().keys where key.contains(project) {
            defaults.removeObject(forKey: key)
        }
    }

    /// Exercise the real session-event writer, then reconstruct the view state
    /// without its live chat object, as on an app relaunch. Auto is stored as
    /// an absent pick key; the saved session must still beat the fresh fallback.
    func testSessionEventSurvivesColdStartInEveryCodexNamespaceAndProfile() {
        let project = "codex-relaunch-" + UUID().uuidString
        defer { clean(project) }
        let secondary = ChatRegistry.storageKey(for: project, secondary: true)
        let namespaces = [project, secondary,
                          ChatRegistry.chatTabKey(paneKey: project, tab: 1),
                          ChatRegistry.chatTabKey(paneKey: secondary, tab: 1)]
        for account in ["default", "work"] {
            for namespace in namespaces {
                ChatAgentPrefs.setAgent("codex", for: namespace)
                AgentAccountPrefs.set(account, agent: "codex", for: project, preferenceKey: namespace)
                let pref = AgentAccountPrefs.sessionPreferenceKey(namespace, agent: "codex", account: account)
                let state = ProjectViewState(project: project, prefKey: namespace)
                let live = CommandemChat()
                live.registryPreferenceKey = namespace
                live.start(commandemPath: nil, project: project, mode: "default",
                           resume: nil, agent: "codex", account: account)
                let session = UUID().uuidString
                live.handle(Data("{\"event\":\"session\",\"session_id\":\"\(session)\"}".utf8))

                XCTAssertEqual(ChatLiveSessionPrefs.id(for: project, agent: "codex", preferenceKey: pref), session)
                XCTAssertNil(defaults.object(forKey: "commandem.chatPickByProvider.codex.\(pref)"))
                let restored = ProjectViewState(project: project, prefKey: namespace)
                XCTAssertEqual(restored.chatPick, .auto, "saved \(account) session in \(namespace) must resume")
                XCTAssertEqual(CommandemChat.resumeID(agent: restored.chatAgent, pick: restored.chatPick,
                                                      project: project, preferenceKey: pref), session)
                XCTAssertEqual(state.chatAgent, restored.chatAgent)
            }
        }
    }

    func testConsumedExplicitFreshPickResumesOnNextLaunch() {
        let project = "codex-consumed-fresh-" + UUID().uuidString
        defer { clean(project) }
        let namespace = ChatRegistry.chatTabKey(paneKey: project, tab: 1)
        ChatAgentPrefs.setAgent("codex", for: namespace)
        AgentAccountPrefs.set("default", agent: "codex", for: project, preferenceKey: namespace)
        let state = ProjectViewState(project: project, prefKey: namespace)
        state.chatPick = .fresh
        let live = CommandemChat()
        live.registryPreferenceKey = namespace
        live.start(commandemPath: nil, project: project, mode: "default", resume: nil, agent: "codex")
        live.handle(Data(#"{"event":"session","session_id":"new-thread"}"#.utf8))
        XCTAssertEqual(ChatPickPrefs.pick(for: namespace, agent: "codex"), .auto)
        let restored = ProjectViewState(project: project, prefKey: namespace)
        XCTAssertEqual(restored.chatPick, .auto)
        XCTAssertEqual(CommandemChat.resumeID(agent: "codex", pick: restored.chatPick,
                                              project: project, preferenceKey: namespace), "new-thread")
    }

    /// A new slot never adopts ANOTHER PANE's session or another provider's.
    /// Only its own pane's record (under any account) counts as its own.
    func testNewSlotDoesNotAdoptAnotherPaneProviderSession() {
        let project = "codex-new-slot-" + UUID().uuidString
        defer { clean(project) }
        let namespace = ChatRegistry.storageKey(for: project, secondary: true)
        ChatAgentPrefs.setAgent("codex", for: namespace)
        AgentAccountPrefs.set("work", agent: "codex", for: project, preferenceKey: namespace)
        ChatLiveSessionPrefs.set("primary-thread", for: project, agent: "codex")
        ChatLiveSessionPrefs.set("other-provider", for: project, agent: "claude", preferenceKey: namespace)
        let restored = ProjectViewState(project: project, prefKey: namespace)
        XCTAssertEqual(restored.chatPick, .fresh)
        let pref = AgentAccountPrefs.sessionPreferenceKey(namespace, agent: "codex", account: "work")
        XCTAssertNil(CommandemChat.resumeID(agent: "codex", pick: restored.chatPick,
                                            project: project, preferenceKey: pref))
    }

    /// Switching a pane's account keeps the pick Auto (owner decision, Mission
    /// m-ee802714, 33d670e38): the same pane's record under the default account
    /// counts as the pane's own, so the pane is not forced to .fresh. The
    /// sibling-account resume id itself is Claude-only (CommandemChat.resumeID),
    /// so a Codex pane resumes nothing from another account's record and never
    /// the primary pane's thread.
    func testSamePaneOtherAccountRecordKeepsAutoPickWithoutCodexResume() {
        let project = "codex-carry-over-" + UUID().uuidString
        defer { clean(project) }
        let namespace = ChatRegistry.storageKey(for: project, secondary: true)
        ChatAgentPrefs.setAgent("codex", for: namespace)
        AgentAccountPrefs.set("work", agent: "codex", for: project, preferenceKey: namespace)
        ChatLiveSessionPrefs.set("primary-thread", for: project, agent: "codex")
        ChatLiveSessionPrefs.set("default-profile-thread", for: project, agent: "codex", preferenceKey: namespace)
        let restored = ProjectViewState(project: project, prefKey: namespace)
        XCTAssertEqual(restored.chatPick, .auto)
        let pref = AgentAccountPrefs.sessionPreferenceKey(namespace, agent: "codex", account: "work")
        XCTAssertNil(CommandemChat.resumeID(agent: "codex", pick: restored.chatPick,
                                            project: project, preferenceKey: pref),
                     "sibling-account carry-over is Claude-only; Codex must not adopt the primary pane's thread")
    }

    func testExplicitFreshAndHistoryChoicesStillOverrideSavedSession() {
        let project = "codex-explicit-pick-" + UUID().uuidString
        defer { clean(project) }
        let namespace = ChatRegistry.chatTabKey(paneKey: project, tab: 1)
        ChatAgentPrefs.setAgent("codex", for: namespace)
        AgentAccountPrefs.set("default", agent: "codex", for: project, preferenceKey: namespace)
        ChatLiveSessionPrefs.set("saved-thread", for: project, agent: "codex", preferenceKey: namespace)
        for pick in [SessionPick.fresh, .providerResume("codex", "chosen-thread")] {
            ChatPickPrefs.setPick(pick, for: namespace, agent: "codex")
            let restored = ProjectViewState(project: project, prefKey: namespace)
            XCTAssertEqual(restored.chatPick, pick)
            XCTAssertEqual(CommandemChat.resumeID(agent: "codex", pick: restored.chatPick,
                                                  project: project, preferenceKey: namespace),
                           pick == .fresh ? nil : "chosen-thread")
        }
    }

    func testMovedTabResumesUsingItsOriginalNamespaceAfterStoreReload() throws {
        let project = "codex-moved-relaunch-" + UUID().uuidString
        ChatTabStore.resetForTesting()
        defer { clean(project); ChatTabStore.resetForTesting() }
        let source = ChatRegistry.storageKey(for: project, secondary: true)
        ChatTabStore.addTab(to: source)
        let namespace = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: source)
        ChatAgentPrefs.setAgent("codex", for: namespace)
        AgentAccountPrefs.set("default", agent: "codex", for: project, preferenceKey: namespace)
        ChatLiveSessionPrefs.set("moved-thread", for: project, agent: "codex", preferenceKey: namespace)
        XCTAssertTrue(ChatTabStore.move(1, from: source, to: project, before: nil))
        ChatTabStore.reloadForTesting()
        let destinationID = try XCTUnwrap(ChatTabStore.state(for: project).ids.last)
        let restoredNamespace = ChatTabStore.resolvedNamespace(forLocalID: destinationID, inPane: project)
        XCTAssertEqual(restoredNamespace, namespace)
        let restored = ProjectViewState(project: project, prefKey: restoredNamespace)
        XCTAssertEqual(restored.chatPick, .auto)
        XCTAssertEqual(CommandemChat.resumeID(agent: "codex", pick: restored.chatPick,
                                              project: project, preferenceKey: restoredNamespace), "moved-thread")
    }
}
