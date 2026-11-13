import XCTest
@testable import CommandemMenuBar

/// Saved Views retain display order/configuration, never conversation identity.
/// Root identity and display index must therefore be independent here too.
///
/// ISOLATION: see ChatTabRootLaunchTests' header comment -- ChatTabStore's
/// one GLOBAL defaultsKey has no injectable `defaults` parameter, so this
/// file routes through TestPrefsOverride into a per-test isolated suite.
@MainActor
final class SavedViewRootParityTests: XCTestCase {
    private var projects: [String] = []
    private var panes: [String] = []
    private var suiteName: String!
    private var defaults: UserDefaults!

    private func fixture() -> (project: String, source: String, destination: String) {
        let project = "saved-root-parity-fixture-" + UUID().uuidString
        let source = ChatRegistry.storageKey(for: project)
        let destination = ChatRegistry.storageKey(for: project, secondary: true)
        projects.append(project)
        panes += [source, destination]
        return (project, source, destination)
    }

    override func setUp() {
        super.setUp()
        suiteName = "commandem-saved-view-root-parity-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
        ChatTabStore.resetForTesting()
    }

    override func tearDown() {
        for key in defaults.dictionaryRepresentation().keys
        where projects.contains(where: { key.contains($0) }) {
            defaults.removeObject(forKey: key)
        }
        let raw = defaults.string(forKey: ChatTabStore.defaultsKey) ?? "{}"
        var states = (try? JSONDecoder().decode([String: ChatTabState].self, from: Data(raw.utf8))) ?? [:]
        panes.forEach { states.removeValue(forKey: $0) }
        if let data = try? JSONEncoder().encode(states) {
            defaults.set(String(decoding: data, as: UTF8.self), forKey: ChatTabStore.defaultsKey)
        }
        ChatTabStore.reloadForTesting()
        projects = []
        panes = []
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    private let rootConfiguration = SavedChatConfiguration(
        agent: "claude", account: "default", model: "opus", effort: "high", mode: "default")
    private let codexConfiguration = SavedChatConfiguration(
        agent: "codex", account: "default", model: "fixture-codex", effort: "high", mode: "plan")
    private let geminiConfiguration = SavedChatConfiguration(
        agent: "gemini", account: "default", model: "fixture-gemini", effort: "default", mode: "plan")

    private func viewState(project: String, pane: String, id: Int) -> ProjectViewState {
        ChatRegistry.shared.viewState(project: project,
            key: ChatTabStore.resolvedNamespace(forLocalID: id, inPane: pane))
    }

    private func displayedTabs(project: String, pane: String) -> [SavedChatTab] {
        let tabs = ChatTabStore.state(for: pane)
        return tabs.ids.map { id in
            if let file = tabs.fileTab(id) {
                return .file(project: file.project, path: file.path)
            }
            return .chat(SavedChatConfiguration(state: viewState(project: project, pane: pane, id: id)))
        }
    }

    private func roundTripAndRestore(_ saved: SavedProjectPane, to pane: String) throws {
        let data = try JSONEncoder().encode(saved)
        let decoded = try JSONDecoder().decode(SavedProjectPane.self, from: data)
        // The window applies the pane configuration before restoring its tabs.
        decoded.chat?.apply(to: ChatRegistry.shared.viewState(project: saved.project, key: pane))
        decoded.restoreTabs(paneKey: pane, automatic: false)
    }

    func testSavedViewRoundTripKeepsReorderedRootBehindBothConfiguredSiblings() throws {
        let f = fixture()
        let root = viewState(project: f.project, pane: f.source, id: 0)
        root.tab = .chat
        rootConfiguration.apply(to: root)
        let codexID = ChatTabStore.addTab(to: f.source).selected
        codexConfiguration.apply(to: viewState(project: f.project, pane: f.source, id: codexID))
        let geminiID = ChatTabStore.addTab(to: f.source).selected
        geminiConfiguration.apply(to: viewState(project: f.project, pane: f.source, id: geminiID))
        ChatTabStore.reorder(0, in: f.source, before: nil)
        ChatTabStore.select(geminiID, in: f.source)
        XCTAssertEqual(ChatTabStore.state(for: f.source).ids, [codexID, geminiID, 0])
        let expected: [SavedChatTab] = [.chat(codexConfiguration), .chat(geminiConfiguration), .chat(rootConfiguration)]
        XCTAssertEqual(displayedTabs(project: f.project, pane: f.source), expected)

        let saved = SavedProjectPane(state: root)
        try roundTripAndRestore(saved, to: f.destination)

        XCTAssertEqual(displayedTabs(project: f.project, pane: f.destination), expected,
                       "the first displayed sibling must not be skipped or replaced with the root configuration")
        let restored = ChatTabStore.state(for: f.destination)
        XCTAssertEqual(restored.ids.firstIndex(of: restored.selected), 1)
    }

    func testSavedViewRoundTripKeepsFileFirstAfterRootRetiresAndPreservesChatSelection() throws {
        let f = fixture()
        let root = viewState(project: f.project, pane: f.source, id: 0)
        root.tab = .chat
        rootConfiguration.apply(to: root)
        let fileID = ChatTabStore.openFile(project: f.project, path: "docs/fixture.md", in: f.source).selected
        let chatID = ChatTabStore.addTab(to: f.source).selected
        geminiConfiguration.apply(to: viewState(project: f.project, pane: f.source, id: chatID))
        ChatTabStore.closeTab(0, in: f.source)
        XCTAssertEqual(ChatTabStore.state(for: f.source).ids, [fileID, chatID])
        let expected: [SavedChatTab] = [.file(project: f.project, path: "docs/fixture.md"), .chat(geminiConfiguration)]
        XCTAssertEqual(displayedTabs(project: f.project, pane: f.source), expected)

        let saved = SavedProjectPane(state: root)
        try roundTripAndRestore(saved, to: f.destination)

        XCTAssertEqual(displayedTabs(project: f.project, pane: f.destination), expected,
                       "restoring a file-first strip must not resurrect a root chat in place of its file")
        let restored = ChatTabStore.state(for: f.destination)
        XCTAssertNotNil(restored.fileTab(restored.ids.first ?? -1))
        XCTAssertEqual(restored.ids.firstIndex(of: restored.selected), 1)
    }

    func testCapturedFilesOnlyStripRestoresWithoutSynthesizingAnOriginalChat() throws {
        let f = fixture()
        let root = viewState(project: f.project, pane: f.source, id: 0)
        root.tab = .chat
        let first = ChatTabStore.openFile(project: f.project, path: "docs/first.md", in: f.source).selected
        let second = ChatTabStore.openFile(project: f.project, path: "docs/second.md", in: f.source).selected
        ChatTabStore.closeTab(0, in: f.source)
        ChatTabStore.select(first, in: f.source)
        XCTAssertEqual(ChatTabStore.state(for: f.source).ids, [first, second])
        let expected: [SavedChatTab] = [.file(project: f.project, path: "docs/first.md"),
                                       .file(project: f.project, path: "docs/second.md")]

        let saved = SavedProjectPane(state: root)
        XCTAssertNil(saved.chat)
        try roundTripAndRestore(saved, to: f.destination)

        XCTAssertEqual(displayedTabs(project: f.project, pane: f.destination), expected)
        let restored = ChatTabStore.state(for: f.destination)
        XCTAssertEqual(restored.ids.count, 2)
        XCTAssertTrue(restored.ids.allSatisfy { restored.fileTab($0) != nil })
        XCTAssertFalse(restored.ids.contains(0))
        XCTAssertEqual(restored.ids.firstIndex(of: restored.selected), 0)
        ChatTabStore.reloadForTesting()
        XCTAssertEqual(displayedTabs(project: f.project, pane: f.destination), expected)
    }

    func testLegacyExtraTabsApplyUsesAnExistingChatAfterOriginalRootRetires() throws {
        let f = fixture()
        let survivor = ChatTabStore.addTab(to: f.source).selected
        geminiConfiguration.apply(to: viewState(project: f.project, pane: f.source, id: survivor))
        let survivorNamespace = ChatTabStore.resolvedNamespace(forLocalID: survivor, inPane: f.source)
        ChatTabStore.closeTab(0, in: f.source)
        let saved = SavedProjectPane(project: f.project, tab: ProjectDetailView.Tab.chat.rawValue,
            chat: rootConfiguration,
            extraTabs: [.chat(codexConfiguration), .file(project: f.project, path: "docs/legacy.md")],
            selectedTab: 2)
        XCTAssertNil(saved.orderedTabs, "this exercises the persisted legacy root-plus-extras shape")

        try roundTripAndRestore(saved, to: f.source)

        XCTAssertEqual(displayedTabs(project: f.project, pane: f.source),
                       [.chat(rootConfiguration), .chat(codexConfiguration),
                        .file(project: f.project, path: "docs/legacy.md")])
        let restored = ChatTabStore.state(for: f.source)
        XCTAssertEqual(restored.ids.first, survivor, "reuse the existing conversation identity as the legacy anchor")
        XCTAssertFalse(restored.ids.contains(0))
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: survivor, inPane: f.source), survivorNamespace)
        XCTAssertEqual(restored.ids.firstIndex(of: restored.selected), 2)
        ChatTabStore.reloadForTesting()
        XCTAssertFalse(ChatTabStore.state(for: f.source).ids.contains(0))
    }

    func testCaptureMovedRootReadsConfigurationThroughItsOriginalNamespace() {
        let f = fixture()
        codexConfiguration.apply(to: viewState(project: f.project, pane: f.source, id: 0))
        let destinationRoot = viewState(project: f.project, pane: f.destination, id: 0)
        destinationRoot.tab = .chat
        geminiConfiguration.apply(to: destinationRoot)
        XCTAssertTrue(ChatTabStore.moveRoot(from: f.source, to: f.destination, before: 0))
        let moved = ChatTabStore.state(for: f.destination).selected
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: moved, inPane: f.destination), f.source)

        let captured = SavedProjectPane(state: destinationRoot)

        XCTAssertEqual(captured.orderedTabs, [.chat(codexConfiguration), .chat(geminiConfiguration)])
        XCTAssertEqual(captured.selectedTab, 0)
    }
}
