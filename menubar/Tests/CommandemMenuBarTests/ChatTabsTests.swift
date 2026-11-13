import XCTest
@testable import CommandemMenuBar

/// Mission 662: several chat tabs in one pane. Pins the tab model's
/// invariants (tab 1 is permanent, ids are never reused, close falls back to
/// a neighbor), the namespace keys, the registry's per-tab isolation, and the
/// prefix-safe preference purge.
@MainActor
final class ChatTabsTests: XCTestCase {
    // MARK: ChatTabState

    func testAddingAppendsAndSelectsAFreshId() {
        let one = ChatTabState().adding()
        XCTAssertEqual(one.id, 1)
        XCTAssertEqual(one.state.ids, [0, 1])
        XCTAssertEqual(one.state.selected, 1)
        let two = one.state.adding()
        XCTAssertEqual(two.state.ids, [0, 1, 2])
        XCTAssertEqual(two.state.next, 3)
    }

    func testThePanesOwnTabClosesWhenASiblingRemains() {
        let s = ChatTabState().adding().state.selecting(0)
        let closed = s.closing(0)
        XCTAssertEqual(closed.ids, [1])
        XCTAssertEqual(closed.selected, 1)
        XCTAssertEqual(closed.normalized.ids, [1], "reload must not resurrect the closed conversation")
        XCTAssertEqual(closed.adding().id, 2, "closing the root never reuses its identity")
    }

    func testTheLastTabIsKeptRegardlessOfItsIdentity() {
        let root = ChatTabState()
        XCTAssertEqual(root.closing(0), root)
        let additional = ChatTabState(ids: [4], selected: 4, next: 5, rootMoved: true)
        XCTAssertEqual(additional.closing(4), additional)
    }

    func testClosingTheSelectedTabFallsBackToTheNeighborThenTheLast() {
        var s = ChatTabState()
        for _ in 0..<3 { s = s.adding().state }          // [0,1,2,3], selected 3
        s = s.selecting(2)
        let middle = s.closing(2)
        XCTAssertEqual(middle.ids, [0, 1, 3])
        XCTAssertEqual(middle.selected, 3, "the tab that took the closed one's place")
        let last = middle.closing(3)
        XCTAssertEqual(last.ids, [0, 1])
        XCTAssertEqual(last.selected, 1, "no right neighbor, so the new last tab")
    }

    func testClosingAnUnselectedTabKeepsTheSelection() {
        var s = ChatTabState()
        for _ in 0..<2 { s = s.adding().state }
        s = s.selecting(0)
        XCTAssertEqual(s.closing(1).selected, 0)
    }

    /// A closed tab's preferences are purged by namespace; reusing its id
    /// would make a later tab inherit nothing, but a reused id would also
    /// collide with any stray write that landed after the purge.
    func testIdsAreNeverReusedAfterAClose() {
        var s = ChatTabState().adding().state.adding().state   // [0,1,2]
        s = s.closing(2)
        XCTAssertEqual(s.adding().id, 3)
    }

    func testNormalizedRepairsADamagedStoredValue() {
        let damaged = ChatTabState(ids: [3, 3, -1, 5], selected: 9, next: 2)
        let fixed = damaged.normalized
        XCTAssertEqual(fixed.ids, [0, 3, 5])
        XCTAssertEqual(fixed.selected, 0)
        XCTAssertEqual(fixed.next, 6)
    }

    // MARK: File tabs

    func testOpeningAFileAddsATabAndReopeningSelectsIt() {
        let first = ChatTabState().openingFile(project: "P", path: "docs/a.md")
        XCTAssertEqual(first.state.ids, [0, 1])
        XCTAssertEqual(first.state.fileTab(1), ChatFileTab(id: 1, project: "P", path: "docs/a.md"))
        let other = first.state.adding().state                  // a chat tab, id 2, selected
        let again = other.openingFile(project: "P", path: "docs/a.md")
        XCTAssertEqual(again.id, 1, "an open file is selected, not duplicated")
        XCTAssertEqual(again.state.ids, [0, 1, 2])
        XCTAssertEqual(again.state.selected, 1)
        XCTAssertEqual(other.openingFile(project: "Q", path: "docs/a.md").state.ids, [0, 1, 2, 3],
                       "same path in another project is another file")
    }

    func testClosingAFileTabForgetsItsFile() {
        let s = ChatTabState().openingFile(project: "P", path: "a.md").state
        let closed = s.closing(1)
        XCTAssertEqual(closed.ids, [0])
        XCTAssertNil(closed.fileTabs)
        XCTAssertNil(closed.fileTab(1))
    }

    /// Tab state written before file tabs existed has no `fileTabs` key.
    func testLegacyStateWithoutFileTabsStillDecodes() throws {
        let legacy = #"{"ids":[0,2],"selected":2,"next":3}"#
        let s = try JSONDecoder().decode(ChatTabState.self, from: Data(legacy.utf8))
        XCTAssertEqual(s.ids, [0, 2])
        XCTAssertNil(s.fileTabs)
    }

    func testNormalizedDropsFileTabsThatAreNoLongerOpen() {
        let damaged = ChatTabState(ids: [0, 4], selected: 4, next: 5,
                                   fileTabs: [ChatFileTab(id: 4, project: "P", path: "a"),
                                              ChatFileTab(id: 9, project: "P", path: "b")])
        XCTAssertEqual(damaged.normalized.fileTabs, [ChatFileTab(id: 4, project: "P", path: "a")])
    }

    /// Tab drag-reorder Mission (2026-10-12): a FILE tab reorders through the
    /// exact same `reordering` path as a chat tab, because `fileTabs` is
    /// keyed by id and looked up via `fileTab(_:)`, never by array position --
    /// `reordering` only touches `ids`' ORDER. Pinned so "does the fix cover
    /// file tabs too" has an answer on record rather than an assumption:
    /// mixed chat/file tabs reorder correctly, and the file metadata stays
    /// attached to the moved id.
    func testReorderingAFileTabPreservesItsMetadataAndOrder() {
        let opened = ChatTabState().openingFile(project: "P", path: "a.md")   // ids [0,1]
        let s = opened.state.adding().state.adding().state                   // ids [0,1,2,3]
        let moved = s.reordering(1, before: nil)                             // file tab 1 -> end
        XCTAssertEqual(moved.ids, [0, 2, 3, 1])
        XCTAssertEqual(moved.fileTab(1), ChatFileTab(id: 1, project: "P", path: "a.md"),
                       "the file tab's own metadata travels with its id, unaffected by position")
        XCTAssertNil(moved.fileTab(2), "a chat tab never gains file metadata from a reorder")
    }

    /// Owner, 2026-10-06: "change the tabs to just show the name of the
    /// current agent" -- pins the exact wiring CommandemWindow.chatTabItems
    /// now uses (agent-derived label, not conversation content), so a tab
    /// that switches provider relabels itself rather than keeping a stale
    /// content-derived title.
    func testChatTabsLabelByTheirOwnAgentNotConversationContent() {
        let agentOf: (Int) -> String = { id in
            switch id { case 0: return "claude"; case 3: return "codex"; default: return "api:Example" }
        }
        let items = ChatTabStrip.items(ids: [0, 3, 7], agent: agentOf, busy: { _ in false },
                                       label: { id, _ in ChatAgentPrefs.label(agentOf(id)) })
        XCTAssertEqual(items.map(\.title), ["Claude", "Codex", "Example API"])
        XCTAssertEqual(items[0].helpText, "Claude", "title already is the agent label; no duplicate")
    }

    func testItemsFallBackToThePositionalTitleWithNoLabelClosure() {
        let items = ChatTabStrip.items(ids: [0, 3], agent: { _ in "claude" }, busy: { _ in false })
        XCTAssertEqual(items.map(\.title), ["Chat 1", "Chat 2"])
    }

    func testItemsPreferAContentLabelOverThePositionalFallback() {
        let items = ChatTabStrip.items(ids: [0, 3], agent: { _ in "claude" }, busy: { _ in false },
                                       label: { id, fallback in id == 3 ? "Add login" : fallback })
        XCTAssertEqual(items.map(\.title), ["Chat 1", "Add login"])
    }

    func testStripLabelsFilesByNameAndNumbersOnlyTheChats() {
        let s = ChatTabState().openingFile(project: "P", path: "docs/CHANGELOG.md").state.adding().state
        let items = ChatTabStrip.items(ids: s.ids, file: { s.fileTab($0) },
                                       agent: { _ in "claude" }, busy: { _ in false })
        XCTAssertEqual(items.map(\.title), ["Chat 1", "CHANGELOG.md", "Chat 2"])
        XCTAssertEqual(items[1].filePath, "docs/CHANGELOG.md")
        XCTAssertNil(items[2].filePath)
    }

    func testFileLinksOfferTheChatTabDestination() {
        XCTAssertEqual(FileLinkOpen.destination(rawValue: "chat-tab"), .chatTab)
        XCTAssertEqual(FileLinkOpen.Destination.chatTab.title, "Commandem tab")
        XCTAssertEqual(FileLinkOpen.destination(rawValue: "pane"), .pane,
                       "the second-pane preview stays the default")
    }

    func testOpenAsChatTabLandsInTheClickedPaneAndShowsChat() {
        ChatTabStore.resetForTesting()
        defer { ChatTabStore.resetForTesting() }
        let project = "file-tabs-" + UUID().uuidString
        let pane = ChatRegistry.storageKey(for: project, secondary: true)
        let fromTab = ChatRegistry.chatTabKey(paneKey: pane, tab: 3)
        ChatRegistry.shared.viewState(project: project, key: pane).tab = .roadmap

        FileLinkOpen.openAsChatTab(project: "Other", relativePath: "src/x.go",
                                   paneKey: fromTab, model: CommandemModel())

        let s = ChatTabStore.state(for: pane)
        XCTAssertEqual(s.fileTab(s.selected), ChatFileTab(id: s.selected, project: "Other", path: "src/x.go"),
                       "a file from another project still opens in the pane that was clicked")
        XCTAssertEqual(ChatRegistry.shared.viewState(project: project, key: pane).tab, .chat)
    }

    // MARK: Namespace keys

    func testTabZeroIsThePaneKeyAndOtherTabsNestUnderIt() {
        let pane = ChatRegistry.storageKey(for: "Proj", secondary: true)
        XCTAssertEqual(ChatRegistry.chatTabKey(paneKey: pane, tab: 0), pane)
        let tab = ChatRegistry.chatTabKey(paneKey: pane, tab: 7)
        XCTAssertEqual(tab, pane + "\u{1}tab:7")
        XCTAssertTrue(ChatRegistry.isChatTabKey(tab))
        XCTAssertFalse(ChatRegistry.isChatTabKey(pane))
        XCTAssertFalse(ChatRegistry.isChatTabKey("Proj"))
        XCTAssertEqual(ChatRegistry.basePaneKey(tab), pane)
        XCTAssertEqual(ChatRegistry.basePaneKey(pane), pane)
        XCTAssertEqual(ChatRegistry.splitChatTabKey(tab)?.tab, 7)
    }

    /// A project switch from a secondary-pane TAB must stay in the secondary
    /// pane: the old hasSuffix("\u{1}secondary") check missed tab keys.
    func testProjectSwitchFromASecondaryTabStaysSecondary() {
        let fromTab = ChatRegistry.chatTabKey(
            paneKey: ChatRegistry.storageKey(for: "A", secondary: true), tab: 2)
        XCTAssertEqual(ChatRegistry.paneKey(switchingTo: "B", fromPaneKey: fromTab),
                       ChatRegistry.storageKey(for: "B", secondary: true))
        XCTAssertEqual(ChatRegistry.paneKey(switchingTo: "B",
                                            fromPaneKey: ChatRegistry.chatTabKey(paneKey: "A", tab: 2)),
                       "B")
    }

    func testPurgeMatchesWholeTabIdsOnly() {
        let ns = ChatRegistry.chatTabKey(paneKey: "P", tab: 1)
        XCTAssertTrue(ChatTabStore.key("commandem.chatPick." + ns + ".claude", belongsTo: ns))
        XCTAssertTrue(ChatTabStore.key("commandem.draft." + ns, belongsTo: ns))
        XCTAssertTrue(ChatTabStore.key(ns + "\u{1}agent:codex", belongsTo: ns))
        XCTAssertFalse(ChatTabStore.key("commandem.chatPick." + ns + "2.claude", belongsTo: ns),
                       "tab 12 is not tab 1")
        XCTAssertFalse(ChatTabStore.key("commandem.chatPick.P.claude", belongsTo: ns),
                       "the pane's own preferences are never purged")
    }

    // MARK: Registry isolation

    func testEachTabOwnsItsChatAndTheRegistryRecordsItsNamespace() {
        let project = "chat-tabs-" + UUID().uuidString
        let paneChat = ChatRegistry.shared.chat(for: project, agent: "claude")
        let ns = ChatRegistry.chatTabKey(paneKey: project, tab: 1)
        let tabChat = ChatRegistry.shared.chat(project: project, key: ns, agent: "claude")
        defer { ChatRegistry.shared.closeChatTab(namespace: ns) }

        XCTAssertFalse(paneChat === tabChat)
        XCTAssertEqual(tabChat.registryPreferenceKey, ns)
        XCTAssertEqual(paneChat.registryPreferenceKey, project, "tab 1 keeps the pane key")
        XCTAssertTrue(ChatRegistry.shared.existingChat(project: project, key: ns, agent: "claude") === tabChat)
        XCTAssertTrue(ChatRegistry.shared.viewState(project: project, key: ns)
                      !== ChatRegistry.shared.viewState(for: project))
    }

    func testClosingATabForgetsOnlyThatTabsChats() {
        let project = "chat-tabs-close-" + UUID().uuidString
        let paneChat = ChatRegistry.shared.chat(for: project, agent: "claude")
        let ns = ChatRegistry.chatTabKey(paneKey: project, tab: 1)
        _ = ChatRegistry.shared.chat(project: project, key: ns, agent: "claude")
        _ = ChatRegistry.shared.chat(project: project, key: ns, agent: "codex")

        ChatRegistry.shared.closeChatTab(namespace: ns)

        XCTAssertNil(ChatRegistry.shared.existingChat(project: project, key: ns, agent: "claude"))
        XCTAssertNil(ChatRegistry.shared.existingChat(project: project, key: ns, agent: "codex"))
        XCTAssertTrue(ChatRegistry.shared.existingChat(for: project, agent: "claude") === paneChat)
        ChatRegistry.shared.closeChatTab(namespace: project)
        XCTAssertTrue(ChatRegistry.shared.existingChat(for: project, agent: "claude") === paneChat,
                      "a pane's own namespace is never closed as a tab")
    }

    /// A new tab is a separate conversation: through ProjectViewState's
    /// existing non-primary fallback it starts fresh instead of racing the
    /// pane for the project's @latest session.
    func testANewTabStartsAFreshConversation() {
        let project = "chat-tabs-fresh-" + UUID().uuidString
        let ns = ChatRegistry.chatTabKey(paneKey: project, tab: 1)
        defer { ChatRegistry.shared.closeChatTab(namespace: ns) }
        XCTAssertEqual(ChatRegistry.shared.viewState(project: project, key: ns).chatPick, .fresh)
    }

    /// The live-harness failure (2026-10-05): the window looks up the pane's
    /// own chat on every render, which re-pointed the pane's displayed slot at
    /// tab 1 while another tab was on screen, so the visible tab's chat lost
    /// its eviction protection. Only the selected namespace may claim it.
    func testOnlyTheSelectedTabClaimsThePanesDisplayedSlot() {
        ChatTabStore.resetForTesting()
        let project = "chat-tabs-displayed-" + UUID().uuidString
        let registry = ChatRegistry.shared
        registry.setDisplayed([project])
        defer { registry.setDisplayed([]); ChatTabStore.resetForTesting() }
        let paneKey = ChatRegistry.chatStorageKey(key: project, agent: "claude")

        _ = registry.chat(for: project, agent: "claude")
        XCTAssertEqual(registry.displayedChatKey(pane: project), paneKey)

        let tab = ChatTabStore.addTab(to: project).selected
        let ns = ChatRegistry.chatTabKey(paneKey: project, tab: tab)
        defer { registry.closeChatTab(namespace: ns) }
        _ = registry.chat(project: project, key: ns, agent: "claude")
        let tabKey = ChatRegistry.chatStorageKey(key: ns, agent: "claude")
        XCTAssertEqual(registry.displayedChatKey(pane: project), tabKey)

        _ = registry.chat(for: project, agent: "claude")   // the window's per-render lookup
        XCTAssertEqual(registry.displayedChatKey(pane: project), tabKey,
                       "the pane's own chat must not steal the slot from the selected tab")

        ChatTabStore.closeTab(tab, in: project)
        registry.closeChatTab(namespace: ns)
        XCTAssertNil(registry.displayedChatKey(pane: project), "a closed tab no longer holds the slot")
        _ = registry.chat(for: project, agent: "claude")
        XCTAssertEqual(registry.displayedChatKey(pane: project), paneKey)
    }

    // MARK: Store round trip

    func testStorePersistsTabsAndPurgesAClosedTabsPreferences() {
        // ISOLATION: ChatTabStore.closeTab scans the active preferences
        // store (via TestPrefsOverride) for keys under this namespace, so
        // the fixture's manually-seeded "commandem.test.draft." keys must
        // live in the SAME isolated suite the production scan reads --
        // redirected here instead of racing other `swift test` processes
        // on the real, shared UserDefaults.standard domain.
        let suiteName = "commandem-chat-tabs-store-test-\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suiteName)
        }
        ChatTabStore.resetForTesting()
        defer { ChatTabStore.resetForTesting() }
        let pane = "chat-tabs-store-" + UUID().uuidString
        XCTAssertEqual(ChatTabStore.state(for: pane), ChatTabState())

        _ = ChatTabStore.addTab(to: pane)
        let afterTwo = ChatTabStore.addTab(to: pane)
        XCTAssertEqual(afterTwo.ids, [0, 1, 2])
        XCTAssertEqual(ChatTabStore.select(1, in: pane).selected, 1)

        let ns1 = ChatRegistry.chatTabKey(paneKey: pane, tab: 1)
        let ns2 = ChatRegistry.chatTabKey(paneKey: pane, tab: 2)
        defaults.set("draft one", forKey: "commandem.test.draft." + ns1)
        defaults.set("draft two", forKey: "commandem.test.draft." + ns2)
        defaults.set("pane draft", forKey: "commandem.test.draft." + pane)
        defer {
            for k in [ns1, ns2, pane] { defaults.removeObject(forKey: "commandem.test.draft." + k) }
        }

        let closed = ChatTabStore.closeTab(1, in: pane)
        XCTAssertEqual(closed.ids, [0, 2])
        XCTAssertEqual(closed.selected, 2)
        XCTAssertNil(defaults.string(forKey: "commandem.test.draft." + ns1))
        XCTAssertEqual(defaults.string(forKey: "commandem.test.draft." + ns2), "draft two")
        XCTAssertEqual(defaults.string(forKey: "commandem.test.draft." + pane), "pane draft")
        XCTAssertFalse(ChatTabStore.isOpen(namespace: ns1))
        XCTAssertTrue(ChatTabStore.isOpen(namespace: ns2))
        XCTAssertTrue(ChatTabStore.isOpen(namespace: pane))
    }

    // MARK: Transcript presentation identity (Mission 658 contract)

    func testATabSwitchChangesThePresentationIdentityButPaneKeysDoNot() {
        let base = ChatTranscriptPresentationIdentity(project: "P", provider: "claude",
                                                      selection: .fresh, reloadNonce: 0)
        let tabA = ChatTranscriptPresentationIdentity(project: "P", provider: "claude",
                                                      selection: .fresh, reloadNonce: 0,
                                                      paneKey: ChatRegistry.chatTabKey(paneKey: "P", tab: 1))
        let tabB = ChatTranscriptPresentationIdentity(project: "P", provider: "claude",
                                                      selection: .fresh, reloadNonce: 0,
                                                      paneKey: ChatRegistry.chatTabKey(paneKey: "P", tab: 2))
        XCTAssertNotEqual(tabA, tabB, "two fresh tabs must not share a reader position")
        XCTAssertNotEqual(base, tabA)
        XCTAssertEqual(base, ChatTranscriptPresentationIdentity(project: "P", provider: "claude",
                                                                 selection: .fresh, reloadNonce: 0))
    }
}
