import XCTest
@testable import CommandemMenuBar

/// Reopen Closed Tab: closing a tab records it; reopening restores the most
/// recent closed tab with its agent, account, model, effort, mode and
/// conversation; repeated reopen walks back; a purged or expired entry is not
/// restored. Isolated defaults suite, never the real preferences.
@MainActor
final class ChatReopenClosedTabTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!
    private var panes: [String] = []
    override func setUp() {
        super.setUp()
        suiteName = "commandem-reopen-closed-tab-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
        ChatTabStore.resetForTesting()
    }
    override func tearDown() {
        ChatTabStore.reloadForTesting()
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        super.tearDown()
    }
    private func pane() -> String { let p = "reopen-fixture-" + UUID().uuidString; panes.append(p); return p }

    private struct Seeded { let id: Int; let ns: String }
    private func seededTab(_ p: String, account: String, session: String, agent: String = "codex") -> Seeded {
        let id = ChatTabStore.addTab(to: p).selected
        let ns = ChatTabStore.resolvedNamespace(forLocalID: id, inPane: p)
        AgentAccountPrefs.set(account, agent: agent, for: p, preferenceKey: ns)
        ChatModelPrefs.setModel("m-" + account, for: p, agent: agent, preferenceKey: ns)
        ChatEffortPrefs.setEffort("high", for: p, agent: agent, preferenceKey: ns)
        ChatModePrefs.setMode("acceptEdits", for: p, agent: agent, preferenceKey: ns)
        ChatLiveSessionPrefs.set(session, for: p, agent: agent, preferenceKey: ns)
        return Seeded(id: id, ns: ns)
    }
    private func values(_ p: String, _ s: Seeded, agent: String = "codex") -> [String?] {
        [AgentAccountPrefs.account(agent: agent, for: p, preferenceKey: s.ns),
         ChatModelPrefs.model(for: p, agent: agent, preferenceKey: s.ns),
         ChatEffortPrefs.effort(for: p, agent: agent, preferenceKey: s.ns),
         ChatModePrefs.mode(for: p, agent: agent, preferenceKey: s.ns),
         ChatLiveSessionPrefs.id(for: p, agent: agent, preferenceKey: s.ns)]
    }

    func testReopenRestoresAccountModelEffortModeAndConversation() {
        let p = pane()
        let tab = seededTab(p, account: "work-b", session: "sess-b")
        _ = ChatTabStore.addTab(to: p)
        let before = values(p, tab)
        XCTAssertEqual(before.last ?? nil, "sess-b")
        _ = ChatTabStore.closeTab(tab.id, in: p)
        XCTAssertNotEqual(values(p, tab).last ?? nil, "sess-b", "close must retire the conversation")
        XCTAssertTrue(ChatTabStore.canUndoClose(in: p))
        XCTAssertEqual(ChatTabStore.undoClose(in: p)?.selected, tab.id)
        XCTAssertEqual(values(p, tab), before)
    }

    func testRepeatedReopenWalksBackMostRecentFirst() {
        let p = pane()
        let a = seededTab(p, account: "a", session: "sess-a")
        let b = seededTab(p, account: "b", session: "sess-b")
        _ = ChatTabStore.closeTab(a.id, in: p)
        _ = ChatTabStore.closeTab(b.id, in: p)
        XCTAssertEqual(ChatTabStore.undoClose(in: p)?.selected, b.id)
        XCTAssertEqual(ChatTabStore.undoClose(in: p)?.selected, a.id)
        XCTAssertNil(ChatTabStore.undoClose(in: p))
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: p, agent: "codex", preferenceKey: a.ns), "sess-a")
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: p, agent: "codex", preferenceKey: b.ns), "sess-b")
    }

    func testExpiredAndPurgedEntriesAreNotRestored() {
        let p = pane()
        let tab = seededTab(p, account: "a", session: "sess-a")
        _ = ChatTabStore.closeTab(tab.id, in: p)
        let q = pane()
        let other = seededTab(q, account: "z", session: "sess-z")
        _ = ChatTabStore.closeTab(other.id, in: q)
        ChatLiveSessionPrefs.set("sess-new", for: q, agent: "codex", preferenceKey: other.ns)
        XCTAssertNil(ChatTabStore.undoClose(in: q), "a conversation changed since close is not overwritten")
        XCTAssertTrue(ChatTabStore.canUndoClose(in: p))
        XCTAssertFalse(ChatTabStore.canUndoClose(in: p, now: Date().addingTimeInterval(1801)),
                       "an entry older than 30 minutes is expired")
        XCTAssertNil(ChatTabStore.undoClose(in: p))
    }
}

extension ChatReopenClosedTabTests {
    func testReopenRestoresSessionForEveryAgent() {
        for agent in ["claude", "codex", "grok", "antigravity", "gemini"] {
            ChatTabStore.resetForTesting()
            let p = "reopen-agent-" + UUID().uuidString
            let tab = seededTab(p, account: "acct-" + agent, session: "sess-" + agent, agent: agent)
            _ = ChatTabStore.addTab(to: p)
            let before = values(p, tab, agent: agent)
            XCTAssertEqual(before.last ?? nil, "sess-" + agent, agent)
            _ = ChatTabStore.closeTab(tab.id, in: p)
            XCTAssertNotEqual(values(p, tab, agent: agent).last ?? nil, "sess-" + agent, "\(agent): close retires the session")
            XCTAssertEqual(ChatTabStore.undoClose(in: p)?.selected, tab.id, agent)
            XCTAssertEqual(values(p, tab, agent: agent), before, "\(agent): reopen restores account, model, effort, mode, session")
        }
    }

    func testReopenMenuItemModel() {
        XCTAssertEqual(ReopenClosedTab.title, "Reopen Closed Tab")
        XCTAssertEqual(ReopenClosedTab.disabledReason(pane: "no-such-pane-" + UUID().uuidString),
                       "No recently closed tab")
        let p = "reopen-menu-" + UUID().uuidString
        let tab = seededTab(p, account: "a", session: "s")
        _ = ChatTabStore.addTab(to: p)
        XCTAssertNotNil(ReopenClosedTab.disabledReason(pane: p), "nothing closed yet")
        _ = ChatTabStore.closeTab(tab.id, in: p)
        XCTAssertNil(ReopenClosedTab.disabledReason(pane: p))
        XCTAssertEqual(KBCommandAction.all.first { $0.id == "undoClosedTab" }?.title, ReopenClosedTab.keyBindingTitle)
    }
}

extension ChatReopenClosedTabTests {
    /// The Admiral is a side panel, not a tab: closing it must be reopenable.
    func testClosingAdmiralPanelCanBeReopened() {
        ChatTabStore.resetForTesting()
        ReopenClosedTab.resetAdmiralForTesting()
        let p = "reopen-admiral-" + UUID().uuidString
        let panel = AdmiralPanelState(defaults: ScratchDefaults(suiteName: "reopen-admiral-" + UUID().uuidString)!)
        panel.open()
        XCTAssertNil(ReopenClosedTab.target(pane: p))
        XCTAssertNotNil(ReopenClosedTab.disabledReason(pane: p))
        panel.close()
        XCTAssertEqual(ReopenClosedTab.target(pane: p), .admiralPanel)
        XCTAssertNil(ReopenClosedTab.disabledReason(pane: p))
        panel.open()
        XCTAssertNil(ReopenClosedTab.target(pane: p), "reopened: nothing left to reopen")
        // A tab closed after the panel wins; the panel is next.
        panel.close()
        let tab = seededTab(p, account: "a", session: "s")
        _ = ChatTabStore.addTab(to: p)
        _ = ChatTabStore.closeTab(tab.id, in: p)
        XCTAssertEqual(ReopenClosedTab.target(pane: p), .chatTab)
        ReopenClosedTab.resetAdmiralForTesting()
    }
}
