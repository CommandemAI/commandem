import XCTest
@testable import CommandemMenuBar

/// Mission 662 task 6: Saved Views capture and restore a pane's chat tabs as
/// configuration (never session identity). A manual apply replaces the
/// pane's tabs; an automatic project-default apply, which re-runs on every
/// return to the project, only fills a pane that has just its own chat.
@MainActor
final class SavedViewChatTabsTests: XCTestCase {
    private var pane = ""
    private var project = ""

    override func setUp() async throws {
        ChatTabStore.resetForTesting()
        project = "saved-tabs-" + UUID().uuidString
        pane = ChatRegistry.storageKey(for: project)
    }

    override func tearDown() async throws {
        // Closing through the store purges each tab namespace's preferences.
        for id in ChatTabStore.state(for: pane).ids.dropFirst() {
            ChatTabStore.closeTab(id, in: pane)
            ChatRegistry.shared.closeChatTab(namespace: ChatRegistry.chatTabKey(paneKey: pane, tab: id))
        }
        ChatTabStore.resetForTesting()
    }

    private let codex = SavedChatConfiguration(agent: "codex", account: "default", model: "gpt-custom",
                                               effort: "high", mode: "plan")

    private func savedPane(_ tabs: [SavedChatTab]?, selected: Int? = nil) -> SavedProjectPane {
        SavedProjectPane(project: project, tab: ProjectDetailView.Tab.chat.rawValue,
                         chat: .init(agent: "claude", account: "default", model: "opus",
                                     effort: "high", mode: "default"),
                         extraTabs: tabs, selectedTab: selected)
    }

    func testCaptureRecordsChatAndFileTabsAndTheSelection() {
        let chatID = ChatTabStore.addTab(to: pane).selected
        codex.apply(to: ChatRegistry.shared.viewState(
            project: project, key: ChatRegistry.chatTabKey(paneKey: pane, tab: chatID)))
        ChatTabStore.openFile(project: project, path: "docs/a.md", in: pane)

        let captured = SavedProjectPane.captureTabs(project: project, paneKey: pane)
        XCTAssertEqual(captured.tabs.count, 2)
        XCTAssertEqual(captured.tabs[0].chat?.agent, "codex")
        XCTAssertEqual(captured.tabs[0].chat?.model, "gpt-custom")
        XCTAssertEqual(captured.tabs[1], .file(project: project, path: "docs/a.md"))
        XCTAssertEqual(captured.selected, 2, "the file tab was selected")
    }

    func testManualApplyReplacesTheTabsAndAppliesEachConfiguration() {
        ChatTabStore.addTab(to: pane)
        ChatTabStore.addTab(to: pane)                     // two tabs the view will replace
        let view = savedPane([.chat(codex), .file(project: project, path: "README.md")], selected: 1)

        view.restoreTabs(paneKey: pane, automatic: false)

        let s = ChatTabStore.state(for: pane)
        XCTAssertEqual(s.ids.count, 3, "pane's own chat + the two saved tabs")
        let chatID = s.ids[1]
        XCTAssertNil(s.fileTab(chatID))
        XCTAssertEqual(s.fileTab(s.ids[2])?.path, "README.md")
        XCTAssertEqual(s.selected, chatID, "selectedTab 1 = the first saved tab")
        let state = ChatRegistry.shared.viewState(
            project: project, key: ChatRegistry.chatTabKey(paneKey: pane, tab: chatID))
        XCTAssertEqual(state.chatAgent, "codex")
        XCTAssertEqual(state.chatModel, "gpt-custom")
        XCTAssertEqual(state.chatPick, .fresh, "configuration only: a restored tab is a new conversation")
    }

    func testAutomaticApplyNeverClosesTabsTheUserOpened() {
        let mine = ChatTabStore.addTab(to: pane)
        savedPane([.chat(codex)]).restoreTabs(paneKey: pane, automatic: true)
        XCTAssertEqual(ChatTabStore.state(for: pane), mine)
    }

    func testAutomaticApplyFillsAPaneWithOnlyItsOwnChat() {
        savedPane([.chat(codex)], selected: 0).restoreTabs(paneKey: pane, automatic: true)
        let s = ChatTabStore.state(for: pane)
        XCTAssertEqual(s.ids.count, 2)
        XCTAssertEqual(s.selected, 0)
    }

    /// A view saved before chat tabs existed has no extraTabs and must leave
    /// the pane's tabs exactly as they are.
    func testAViewSavedBeforeTabsLeavesTabsAlone() throws {
        let legacy = #"{"project":"P","tab":"Chat","chat":{"agent":"claude","account":"default","model":"opus","effort":"high","mode":"default","workbench":false}}"#
        let decoded = try JSONDecoder().decode(SavedProjectPane.self, from: Data(legacy.utf8))
        XCTAssertNil(decoded.extraTabs)
        let mine = ChatTabStore.addTab(to: pane)
        savedPane(nil).restoreTabs(paneKey: pane, automatic: false)
        XCTAssertEqual(ChatTabStore.state(for: pane), mine)
    }

    func testRoundTripThroughTheStorePreservesTabs() throws {
        let name = "saved-tabs-store-" + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: name)!
        defer { defaults.removePersistentDomain(forName: name) }
        let store = ProjectSavedViewsStore(preferences: defaults)
        let view = ProjectSavedView(name: "Tabs", primary: savedPane(
            [.chat(codex), .file(project: project, path: "a.md")], selected: 2),
            vertical: true, fraction: 0.5, followsSelection: false)
        try store.save(view)
        let loaded = ProjectSavedViewsStore(preferences: defaults).views(for: project).first
        XCTAssertEqual(loaded?.primary.extraTabs, view.primary.extraTabs)
        XCTAssertEqual(loaded?.primary.selectedTab, 2)
    }

    // MARK: Validation

    private func validate(_ pane: SavedProjectPane, accounts: [String: Set<String>]
                          = ["codex": ["default"], "claude": ["default"]]) throws {
        try ProjectSavedView(name: "V", primary: pane, vertical: true, fraction: 0.5,
                             followsSelection: false)
            .validate(projects: [project], agents: ["codex", "claude"], accounts: accounts, busyPanes: [])
    }

    func testValidationAcceptsSavedTabsAndRejectsBadOnes() throws {
        try validate(savedPane([.chat(codex), .file(project: project, path: "docs/a.md")], selected: 2))
        XCTAssertThrowsError(try validate(savedPane([.file(project: project, path: "../secret")])))
        XCTAssertThrowsError(try validate(savedPane([.file(project: "gone", path: "a.md")])))
        XCTAssertThrowsError(try validate(savedPane([.chat(codex)], selected: 5)))
        XCTAssertThrowsError(try validate(savedPane([SavedChatTab()])), "an empty tab entry")
        XCTAssertThrowsError(try validate(savedPane([.chat(codex)]), accounts: ["claude": ["default"]])) {
            XCTAssertTrue($0.localizedDescription.contains("No fallback"))
        }
    }

    func testAccountVerificationCoversTabAgents() {
        let view = ProjectSavedView(name: "V", primary: savedPane([.chat(codex)]),
                                    vertical: true, fraction: 0.5, followsSelection: false)
        XCTAssertEqual(view.configuredAgents, ["claude", "codex"])
    }
}
