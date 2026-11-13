import XCTest
@testable import CommandemMenuBar

/// The original conversation retains its namespace, not a privileged display
/// position or close policy. All preferences below use unique fixture panes.
///
/// ISOLATION: see ChatTabRootLaunchTests' header comment -- ChatTabStore's
/// one GLOBAL defaultsKey has no injectable `defaults` parameter, so this
/// file routes through TestPrefsOverride into a per-test isolated suite.
@MainActor
final class ChatTabRootParityTests: XCTestCase {
    private var panes: [String] = []
    private var suiteName: String!
    private var defaults: UserDefaults!

    private func pane() -> String {
        let key = "root-parity-fixture-" + UUID().uuidString
        panes.append(key)
        return key
    }

    override func setUp() {
        super.setUp()
        suiteName = "commandem-chat-tab-root-parity-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
        ChatTabStore.resetForTesting()
    }

    override func tearDown() {
        for key in defaults.dictionaryRepresentation().keys
        where panes.contains(where: { key.contains($0) }) {
            defaults.removeObject(forKey: key)
        }
        let raw = defaults.string(forKey: ChatTabStore.defaultsKey) ?? "{}"
        var states = (try? JSONDecoder().decode([String: ChatTabState].self, from: Data(raw.utf8))) ?? [:]
        panes.forEach { states.removeValue(forKey: $0) }
        if let data = try? JSONEncoder().encode(states) {
            defaults.set(String(decoding: data, as: UTF8.self), forKey: ChatTabStore.defaultsKey)
        }
        ChatTabStore.reloadForTesting()
        panes = []
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    func testRootReordersInBothDirectionsWithoutChangingConversationNamespace() {
        let p = pane()
        ChatTabStore.addTab(to: p)
        ChatTabStore.addTab(to: p)
        ChatTabStore.select(0, in: p)

        XCTAssertEqual(ChatTabStore.reorder(0, in: p, before: nil).ids, [1, 2, 0])
        XCTAssertEqual(ChatTabStore.state(for: p).selected, 0)
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: 0, inPane: p), p)
        ChatTabStore.reloadForTesting()
        XCTAssertEqual(ChatTabStore.state(for: p).ids, [1, 2, 0], "normalization must retain the user's order")
        XCTAssertEqual(ChatTabStore.state(for: p).selected, 0)

        XCTAssertEqual(ChatTabStore.reorder(0, in: p, before: 1).ids, [0, 1, 2])
        ChatTabStore.reloadForTesting()
        XCTAssertEqual(ChatTabStore.state(for: p).ids, [0, 1, 2])
    }

    func testNonRootCanReorderBeforeRootAndNormalizationKeepsThatOrder() {
        let p = pane()
        ChatTabStore.addTab(to: p)
        ChatTabStore.addTab(to: p)
        XCTAssertEqual(ChatTabStore.reorder(2, in: p, before: 0).ids, [2, 0, 1])
        ChatTabStore.reloadForTesting()
        XCTAssertEqual(ChatTabStore.state(for: p).ids, [2, 0, 1])
        XCTAssertEqual(ChatTabStore.state(for: p).selected, 2)
    }

    func testRootCloseSelectsSiblingAndDoesNotResurrectOnReloadOrAdd() {
        let p = pane()
        ChatTabStore.addTab(to: p)
        ChatTabStore.addTab(to: p)
        ChatTabStore.select(0, in: p)

        let closed = ChatTabStore.closeTab(0, in: p)
        XCTAssertEqual(closed.ids, [1, 2])
        XCTAssertEqual(closed.selected, 1)
        XCTAssertFalse(ChatTabStore.isOpen(namespace: p), "late draft writers must see the root as closed")
        ChatTabStore.reloadForTesting()
        XCTAssertEqual(ChatTabStore.state(for: p).ids, [1, 2])
        XCTAssertEqual(ChatTabStore.state(for: p).selected, 1)
        XCTAssertEqual(ChatTabStore.addTab(to: p).ids, [1, 2, 3])
        ChatTabStore.reloadForTesting()
        XCTAssertEqual(ChatTabStore.state(for: p).ids, [1, 2, 3])
    }

    func testRootCloseAndUndoRestoreExactSessionDraftAndPositionWithoutTouchingSibling() {
        let p = pane()
        let sibling = ChatTabStore.addTab(to: p).selected
        let siblingNS = ChatTabStore.resolvedNamespace(forLocalID: sibling, inPane: p)
        ChatDraftPrefs.setDraft("root unsent fixture", for: p)
        ChatLiveSessionPrefs.set("root-thread-fixture", for: p, agent: "codex", preferenceKey: p)
        ChatDraftPrefs.setDraft("sibling unsent fixture", for: siblingNS)
        ChatLiveSessionPrefs.set("sibling-thread-fixture", for: p, agent: "codex", preferenceKey: siblingNS)
        ChatTabStore.reorder(0, in: p, before: nil)

        XCTAssertEqual(ChatTabStore.closeTab(0, in: p).ids, [sibling])
        XCTAssertEqual(ChatDraftPrefs.draft(for: p), "")
        XCTAssertNil(ChatLiveSessionPrefs.id(for: p, agent: "codex", preferenceKey: p))
        XCTAssertEqual(ChatDraftPrefs.draft(for: siblingNS), "sibling unsent fixture")
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: p, agent: "codex", preferenceKey: siblingNS), "sibling-thread-fixture")

        let restored = ChatTabStore.undoClose(in: p)
        XCTAssertEqual(restored?.ids, [sibling, 0])
        XCTAssertEqual(restored?.selected, 0)
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: 0, inPane: p), p)
        XCTAssertEqual(ChatDraftPrefs.draft(for: p), "root unsent fixture")
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: p, agent: "codex", preferenceKey: p), "root-thread-fixture")
        XCTAssertEqual(ChatDraftPrefs.draft(for: siblingNS), "sibling unsent fixture")
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: p, agent: "codex", preferenceKey: siblingNS), "sibling-thread-fixture")
        ChatTabStore.reloadForTesting()
        XCTAssertEqual(ChatTabStore.state(for: p).ids, [sibling, 0])
        XCTAssertNil(ChatTabStore.undoClose(in: p))
    }

    func testLastOpenTabIsProtectedForRootAndNonRootIdentitiesEqually() {
        let p = pane()
        let rootOnly = ChatTabStore.state(for: p)
        ChatDraftPrefs.setDraft("last root fixture", for: p)
        XCTAssertEqual(ChatTabStore.closeTab(0, in: p), rootOnly)
        XCTAssertEqual(ChatDraftPrefs.draft(for: p), "last root fixture")
        XCTAssertNil(ChatTabStore.undoClose(in: p))

        let sibling = ChatTabStore.addTab(to: p).selected
        ChatTabStore.closeTab(0, in: p)
        let nonRootOnly = ChatTabStore.state(for: p)
        XCTAssertEqual(nonRootOnly.ids, [sibling])
        let ns = ChatTabStore.resolvedNamespace(forLocalID: sibling, inPane: p)
        ChatDraftPrefs.setDraft("last sibling fixture", for: ns)
        XCTAssertEqual(ChatTabStore.closeTab(sibling, in: p), nonRootOnly)
        XCTAssertEqual(ChatDraftPrefs.draft(for: ns), "last sibling fixture")
        ChatTabStore.reloadForTesting()
        XCTAssertEqual(ChatTabStore.state(for: p).ids, [sibling])
    }

    func testLegacyStateStillDecodesWithoutNewFieldsAndRetainsConversationIdentity() throws {
        let p = pane()
        let legacy = #"{"ids":[0,2],"selected":2,"next":3}"#
        let decoded = try JSONDecoder().decode(ChatTabState.self, from: Data(legacy.utf8))
        XCTAssertEqual(decoded.normalized.ids, [0, 2])
        XCTAssertEqual(decoded.normalized.selected, 2)
        XCTAssertEqual(decoded.normalized.next, 3)
        XCTAssertEqual(decoded.home(of: 0, pane: p), TabRef(pane: p, id: 0))
        XCTAssertNil(decoded.fileTabs)
        XCTAssertNil(decoded.externalRefs)

        let movedLegacy = #"{"ids":[2],"selected":2,"next":3,"rootMoved":true}"#
        let moved = try JSONDecoder().decode(ChatTabState.self, from: Data(movedLegacy.utf8))
        XCTAssertEqual(moved.normalized.ids, [2], "already-moved roots must not be revived by the parity migration")
        XCTAssertEqual(moved.normalized.selected, 2)
    }
    func testDirectRootPurgeKeepsSiblingSecondaryPrefixNeighborsAndInheritedConfiguration() {
        let p = pane()
        let sibling = ChatRegistry.chatTabKey(paneKey: p, tab: 1)
        let secondary = ChatRegistry.storageKey(for: p, secondary: true)
        let other = p + "-Other"
        let numericNeighbor = p + "2"
        let neighbors = [sibling, secondary, other, numericNeighbor]
        ChatDraftPrefs.setDraft("root draft", for: p)
        ChatLiveSessionPrefs.set("root-live", for: p, agent: "codex", preferenceKey: p)
        for (index, ns) in neighbors.enumerated() {
            ChatDraftPrefs.setDraft("neighbor draft \(index)", for: ns)
            ChatLiveSessionPrefs.set("neighbor-live-\(index)", for: p, agent: "codex", preferenceKey: ns)
        }
        ChatAgentPrefs.setAgent("codex", for: p)
        ChatModelPrefs.setModel("fixture-model", for: p, agent: "codex")
        ChatEffortPrefs.setEffort("high", for: p, agent: "codex")
        AgentAccountPrefs.set("fixture-work", agent: "codex", for: p)

        ChatTabStore.purgePreferences(namespace: p)

        XCTAssertEqual(ChatDraftPrefs.draft(for: p), "")
        XCTAssertNil(ChatLiveSessionPrefs.id(for: p, agent: "codex", preferenceKey: p))
        for (index, ns) in neighbors.enumerated() {
            XCTAssertEqual(ChatDraftPrefs.draft(for: ns), "neighbor draft \(index)", ns)
            XCTAssertEqual(ChatLiveSessionPrefs.id(for: p, agent: "codex", preferenceKey: ns),
                           "neighbor-live-\(index)", ns)
        }
        XCTAssertEqual(ChatAgentPrefs.explicitAgent(for: p), "codex")
        XCTAssertEqual(ChatModelPrefs.explicitModel(for: p, agent: "codex"), "fixture-model")
        XCTAssertEqual(ChatEffortPrefs.effort(for: p, agent: "codex"), "high")
        XCTAssertTrue(AgentAccountPrefs.hasOverride(agent: "codex", for: p))
        for ns in [sibling, secondary] {
            XCTAssertEqual(ChatAgentPrefs.agent(for: p, preferenceKey: ns), "codex")
            XCTAssertEqual(ChatModelPrefs.model(for: p, agent: "codex", preferenceKey: ns), "fixture-model")
            XCTAssertEqual(ChatEffortPrefs.effort(for: p, agent: "codex", preferenceKey: ns), "high")
            XCTAssertEqual(AgentAccountPrefs.account(agent: "codex", for: p, preferenceKey: ns), "fixture-work")
        }
    }

    func testMovedRootRemainsOpenUntilItsActualOwningTabClosesAcrossReload() {
        let source = pane(), destination = pane()
        XCTAssertTrue(ChatTabStore.moveRoot(from: source, to: destination, before: nil))
        let adopted = ChatTabStore.state(for: destination).selected
        XCTAssertEqual(ChatTabStore.resolvedNamespace(forLocalID: adopted, inPane: destination), source)
        XCTAssertFalse(ChatTabStore.state(for: source).ids.contains(0))
        XCTAssertTrue(ChatTabStore.isOpen(namespace: source), "the original namespace is open in its new owner")
        ChatTabStore.reloadForTesting()
        XCTAssertTrue(ChatTabStore.isOpen(namespace: source))

        ChatTabStore.closeTab(adopted, in: destination)
        XCTAssertFalse(ChatTabStore.isOpen(namespace: source), "a retired home prefix is not an open conversation")
        ChatTabStore.reloadForTesting()
        XCTAssertFalse(ChatTabStore.isOpen(namespace: source))
        XCTAssertFalse(ChatTabStore.state(for: source).ids.contains(0))
    }

    func testRootAccountQualifiedSessionUndoDoesNotCaptureOrRestoreSiblingPreferences() {
        let p = pane()
        let sibling = ChatTabStore.addTab(to: p).selected
        let siblingNS = ChatTabStore.resolvedNamespace(forLocalID: sibling, inPane: p)
        let accountNS = AgentAccountPrefs.sessionPreferenceKey(p, agent: "codex", account: "fixture-work")
        let siblingAccountNS = AgentAccountPrefs.sessionPreferenceKey(siblingNS, agent: "codex", account: "fixture-work")
        ChatPickPrefs.setPick(.providerResume("codex", "root-account-thread"), for: accountNS, agent: "codex")
        ChatLiveSessionPrefs.set("root-account-thread", for: p, agent: "codex", preferenceKey: accountNS)
        ChatDraftPrefs.setDraft("root draft before close", for: p)
        ChatPickPrefs.setPick(.providerResume("codex", "sibling-account-thread"), for: siblingAccountNS, agent: "codex")
        ChatLiveSessionPrefs.set("sibling-account-thread", for: p, agent: "codex", preferenceKey: siblingAccountNS)
        ChatDraftPrefs.setDraft("sibling draft before close", for: siblingNS)

        XCTAssertEqual(ChatTabStore.closeTab(0, in: p).ids, [sibling])
        XCTAssertNil(ChatLiveSessionPrefs.id(for: p, agent: "codex", preferenceKey: accountNS))
        XCTAssertEqual(ChatPickPrefs.pick(for: accountNS, agent: "codex"), .auto)
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: p, agent: "codex", preferenceKey: siblingAccountNS), "sibling-account-thread")
        ChatDraftPrefs.setDraft("sibling edited after root close", for: siblingNS)
        ChatLiveSessionPrefs.set("sibling-new-thread", for: p, agent: "codex", preferenceKey: siblingAccountNS)

        XCTAssertNotNil(ChatTabStore.undoClose(in: p), "sibling edits must not conflict with root-only undo admission")
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: p, agent: "codex", preferenceKey: accountNS), "root-account-thread")
        XCTAssertEqual(ChatPickPrefs.pick(for: accountNS, agent: "codex"), .providerResume("codex", "root-account-thread"))
        XCTAssertEqual(ChatDraftPrefs.draft(for: p), "root draft before close")
        XCTAssertEqual(ChatDraftPrefs.draft(for: siblingNS), "sibling edited after root close")
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: p, agent: "codex", preferenceKey: siblingAccountNS), "sibling-new-thread")
    }

    func testRegistryRetiresOriginalRootOnlyAfterActualCloseAndPreservesSiblingChat() {
        let p = pane()
        let registry = ChatRegistry.shared
        let rootChat = registry.chat(project: p, key: p, agent: "codex")
        let sibling = ChatTabStore.addTab(to: p).selected
        let siblingNS = ChatTabStore.resolvedNamespace(forLocalID: sibling, inPane: p)
        let siblingChat = registry.chat(project: p, key: siblingNS, agent: "codex")
        defer {
            // No process is started by these registry allocations.
            registry.closeChatTab(namespace: siblingNS)
            registry.closeChatTab(namespace: p)
        }

        registry.closeChatTab(namespace: p)
        XCTAssertTrue(registry.existingChat(project: p, key: p, agent: "codex") === rootChat,
                      "a still-open original tab must not be evicted by an unrelated cleanup request")
        ChatTabStore.closeTab(0, in: p)
        registry.closeChatTab(namespace: p)
        XCTAssertNil(registry.existingChat(project: p, key: p, agent: "codex"))
        XCTAssertTrue(registry.existingChat(project: p, key: siblingNS, agent: "codex") === siblingChat)
        XCTAssertEqual(ChatTabStore.state(for: p).ids, [sibling])
    }

}
