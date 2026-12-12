import AppKit
import XCTest
@testable import CommandemMenuBar

/// Trigger: owner decision 2026-11-26. The tab search listed only the current
/// pane; the owner wants every project's live tabs and recent tabs reachable
/// from it. Data comes only from memory the app already holds, read once when
/// the list opens.
@MainActor
final class ChatTabSearchOthersTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_800_000_000)
    private let day: TimeInterval = 86_400

    private func tab(_ project: String, _ id: Int, title: String = "Chat", agent: String = "claude",
                     model: String? = "Opus", ago: TimeInterval?, busy: Bool = false,
                     needsYou: Bool = false, failed: Bool = false) -> ChatTabSearch.OtherTab {
        let item = ChatTabStrip.Item(id: id, title: title, agent: agent, busy: busy, modelLabel: model,
                                     needsYou: needsYou, failed: failed,
                                     lastActive: ago.map { now.addingTimeInterval(-$0) })
        return .init(project: project, paneKey: project, tabID: id, item: item)
    }

    private func local() -> [ChatTabSearch.Row] {
        ChatTabSearch.rows(items: [ChatTabStrip.Item(id: 0, title: "Admiral", agent: "claude", busy: false),
                                   ChatTabStrip.Item(id: 1, title: "Fix soak", agent: "codex", busy: false)],
                           selected: 0, project: "Commandem")
    }

    private func model(_ tabs: [ChatTabSearch.OtherTab], selects: @escaping (ChatTabSearch.Row) -> Void = { _ in })
        -> ChatTabSearchModel {
        let built = ChatTabSearch.otherRows(tabs, now: now)
        return ChatTabSearchModel(rows: local(), icons: [:], otherShown: built.shown, otherPool: built.pool,
                                  onSelect: { _ in }, onClose: { _ in }, onDismiss: {}, onSelectOther: selects)
    }

    func testThisProjectFirstThenLabeledSeparatorThenOtherProjectsGroupedWithHeaders() {
        let m = model([tab("Nimbus", 0, title: "Nimbus one", ago: 3600),
                       tab("Orbit SDK", 0, title: "Orbit SDK one", ago: 60),
                       tab("Nimbus", 1, title: "Nimbus two", ago: 120)])
        let ids = m.entries.map(\.id)
        XCTAssertEqual(ids.first, "row:0")
        XCTAssertEqual(ids[1], "row:1")
        XCTAssertEqual(ids[2], "divider", "separator comes after this project's tabs")
        // Orbit SDK has the newest tab, so its group leads; Nimbus's tabs stay together.
        XCTAssertEqual(ids[3], "project:Orbit SDK")
        XCTAssertEqual(ids.filter { $0.hasPrefix("project:") }, ["project:Orbit SDK", "project:Nimbus"])
        let pathem = m.entries.compactMap { e -> String? in
            if case .row(let r) = e, r.project == "Nimbus" { return r.caption }; return nil
        }
        XCTAssertEqual(pathem, ["Nimbus two", "Nimbus one"], "newest first inside a project")
        XCTAssertEqual(m.entries.filter { $0 == .divider }.count, 1)
    }

    func testNoOtherProjectsMeansNoSeparator() {
        let m = model([])
        XCTAssertFalse(m.entries.contains(.divider))
        XCTAssertEqual(m.visible.count, 2)
    }

    func testLiveTabsAreAlwaysIncludedHoweverOld() {
        let built = ChatTabSearch.otherRows([
            tab("Nimbus", 0, ago: 40 * day, busy: true),
            tab("Nimbus", 1, ago: 90 * day, needsYou: true),
            tab("Nimbus", 2, ago: 400 * day, failed: true),
            tab("Nimbus", 3, ago: 40 * day)], now: now)
        XCTAssertEqual(built.shown.map(\.tabID), [0, 1, 2], "working, waiting and failed stay; the idle old tab does not")
        XCTAssertEqual(built.pool.count, 4)
    }

    func testSevenDayCutoff() {
        let built = ChatTabSearch.otherRows([
            tab("A", 0, ago: 6.9 * day), tab("A", 1, ago: 7.1 * day), tab("A", 2, ago: nil)], now: now)
        XCTAssertEqual(built.shown.map(\.tabID), [0])
        XCTAssertEqual(ChatTabSearch.recentWindow, 7 * day)
    }

    func testCapKeepsNewestAndNeverDropsLiveTabs() {
        var tabs = (0..<80).map { tab("P\($0 % 5)", $0, ago: Double($0 + 1) * 60) }
        tabs.append(tab("Old", 500, ago: 3 * day, busy: true))
        let built = ChatTabSearch.otherRows(tabs, now: now)
        let recent = built.shown.filter { $0.status == .idle }
        XCTAssertEqual(recent.count + built.shown.filter { $0.status != .idle }.count, built.shown.count)
        XCTAssertLessThanOrEqual(built.shown.count, ChatTabSearch.otherCap)
        XCTAssertTrue(built.shown.contains { $0.tabID == 500 }, "the live tab survives the cap")
        XCTAssertFalse(built.shown.contains { $0.tabID == 79 }, "the oldest recent tab is cut")
        XCTAssertTrue(built.shown.contains { $0.tabID == 0 }, "the newest is kept")
        XCTAssertEqual(built.pool.count, 81, "typing can still reach tabs beyond the cap")
    }

    func testRowIdsNeverCollideWithThisPanesIds() {
        let built = ChatTabSearch.otherRows([tab("A", 0, ago: 5), tab("B", 0, ago: 9)], now: now)
        XCTAssertTrue(built.pool.allSatisfy { $0.id < 0 })
        XCTAssertEqual(Set(built.pool.map(\.id)).count, 2)
    }

    func testSearchFiltersBothSectionsByCaptionAgentModelAndProjectName() {
        let m = model([tab("Nimbus", 0, title: "Release notes", agent: "codex", model: "GPT-5.1 Codex", ago: 60),
                       tab("Orbit SDK", 0, title: "Paper draft", ago: 90),
                       tab("Orbit SDK", 1, title: "Old idea", ago: 30 * day)])
        m.query = "orbit sdk"
        XCTAssertEqual(m.visible.compactMap(\.project), ["Orbit SDK", "Orbit SDK"], "project name; searches beyond the default list")
        m.query = "codex"
        XCTAssertEqual(m.visible.map(\.caption), ["Fix soak", "Release notes"], "agent matches in both sections")
        m.query = "commandem"
        XCTAssertEqual(m.visible.filter { !$0.isOther }.count, 2, "this project's own name matches its rows")
        m.query = "paper"
        XCTAssertEqual(m.visible.map(\.caption), ["Paper draft"])
        m.query = ""
        XCTAssertEqual(m.visible.count, 4, "clearing the query restores the default list (30 day tab stays hidden)")
    }

    func testChoosingAnotherProjectsRowSelectsThatProjectThenThatTab() {
        var chosen: [ChatTabSearch.Row] = []
        let m = model([tab("Nimbus", 7, title: "Target", ago: 10)], selects: { chosen.append($0) })
        let row = try! XCTUnwrap(m.visible.first { $0.isOther })
        m.choose(row.id)
        XCTAssertEqual(chosen.map(\.tabID), [7])
        var steps: [String] = []
        ChatTabStore.resetForTesting()
        defer { ChatTabStore.resetForTesting() }
        ChatTabSearchOthers.open(chosen[0], departingPane: nil, registry: nil,
                                 selectProject: { steps.append("project:\($0)") },
                                 showChat: { steps.append("chat:\($0)") }, refused: {})
        XCTAssertEqual(steps, ["project:Nimbus", "chat:Nimbus"],
                       "the tab was not in the store, so only the project switch and Chat view happen")
    }

    func testChoosingThisProjectsRowStillUsesTheLocalCallback() {
        var local: [Int] = []
        let m = ChatTabSearchModel(rows: self.local(), icons: [:], onSelect: { local.append($0) },
                                   onClose: { _ in }, onDismiss: {})
        m.choose(1)
        XCTAssertEqual(local, [1])
    }

    func testOpeningTheListReadsTheDataSourceOnceAndTypingNeverAsksAgain() throws {
        _ = NSApplication.shared
        var calls = 0
        let previous = ChatTabSearchRegistry.crossProject
        ChatTabSearchRegistry.crossProject = { _ in calls += 1; return [self.tab("Nimbus", 0, title: "Elsewhere", ago: 30)] }
        defer { ChatTabSearchRegistry.crossProject = previous }
        let container = ChatTabBarContainerView()
        let content = NSView(frame: NSRect(x: 0, y: 0, width: 600, height: 48))
        let window = NSWindow(contentRect: content.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = content
        content.addSubview(container)
        container.frame = NSRect(x: 0, y: 0, width: 600, height: ChatTabBarView.barHeight)
        window.setIsVisible(true)
        defer { container.closeTabSearchForTesting(); window.orderOut(nil); window.contentView = nil; window.close() }
        container.apply(items: [ChatTabStrip.Item(id: 0, title: "Admiral", agent: "claude", busy: false)], selected: 0,
                        paneKey: "Commandem", accent: .systemPurple, style: .glass, dark: true, canStartDrag: false,
                        onSelect: { _ in }, onClose: { _ in }, onAdd: {}, closable: { _ in true }, onMove: nil,
                        onMoveToOtherPane: nil, moveAction: { _, _ in nil })
        XCTAssertTrue(container.presentTabSearch())
        XCTAssertEqual(calls, 1)
        let m = try XCTUnwrap(container.tabSearchModelForTesting)
        XCTAssertEqual(m.visible.filter(\.isOther).count, 1)
        for q in ["e", "el", "else", "elsewhere", "", "x"] { m.query = q }
        XCTAssertEqual(calls, 1, "typing filters rows already in memory")
    }

    /// Admiral review 2026-11-26: choosing a tab in another project must not
    /// lose the owner's unsent draft. Typing reaches the draft binding after a
    /// debounce; leaving has to flush the live editor first, like a click on
    /// the strip does.
    func testADraftTypedInTheCurrentTabSurvivesAJumpToAnotherProjectsTab() {
        ChatTabStore.resetForTesting()
        ComposerFlushRegistry.resetForTesting()
        defer { ChatTabStore.resetForTesting(); ComposerFlushRegistry.resetForTesting() }
        let here = "tabsearch-here-" + UUID().uuidString
        let there = "tabsearch-there-" + UUID().uuidString
        ChatTabStore.addTab(to: there)                    // there: [0,1], selected 1
        ChatTabStore.select(0, in: there)
        ChatTabStore.addTab(to: here)                     // here: [0,1], selected 1
        let hereNS = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: here)
        var typed = "half-written prompt"                 // still inside the debounce window
        var committed: [String: String] = [:]
        let token = ComposerFlushRegistry.register(namespace: hereNS) { committed[hereNS] = typed }
        defer { ComposerFlushRegistry.unregister(namespace: hereNS, token: token) }
        let row = ChatTabSearch.otherRows([ChatTabSearch.OtherTab(
            project: there, paneKey: there, tabID: 1,
            item: ChatTabStrip.Item(id: 1, title: "Target", agent: "claude", busy: true,
                                    lastActive: now))], now: now).shown[0]
        var switched: [String] = []
        ChatTabSearchOthers.open(row, departingPane: here, registry: nil,
                                 selectProject: { switched.append($0) }, showChat: { _ in },
                                 refused: { XCTFail("nothing refuses here") })
        XCTAssertEqual(committed[hereNS], typed, "the departing composer was flushed before leaving")
        XCTAssertEqual(switched, [there])
        XCTAssertEqual(ChatTabStore.state(for: there).selected, 1, "the target tab is selected")
        typed = ""   // the editor is gone after the switch; the committed draft is what returns
        XCTAssertEqual(committed[hereNS], "half-written prompt", "the draft is back when the owner returns")
    }

    func testAConflictingDraftRefusesTheJumpInsteadOfLosingIt() {
        ChatTabStore.resetForTesting()
        ComposerFlushRegistry.resetForTesting()
        defer { ChatTabStore.resetForTesting(); ComposerFlushRegistry.resetForTesting() }
        let here = "tabsearch-here-" + UUID().uuidString
        let there = "tabsearch-there-" + UUID().uuidString
        ChatTabStore.addTab(to: there)
        ChatTabStore.select(0, in: there)
        ChatTabStore.addTab(to: here)
        let hereNS = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: here)
        let token = ComposerFlushRegistry.register(namespace: hereNS, canFlush: { false }) {}
        defer { ComposerFlushRegistry.unregister(namespace: hereNS, token: token) }
        let row = ChatTabSearch.otherRows([ChatTabSearch.OtherTab(
            project: there, paneKey: there, tabID: 1,
            item: ChatTabStrip.Item(id: 1, title: "Target", agent: "claude", busy: true, lastActive: now))],
            now: now).shown[0]
        var refused = 0
        var switched = 0
        ChatTabSearchOthers.open(row, departingPane: here, registry: nil,
                                 selectProject: { _ in switched += 1 }, showChat: { _ in },
                                 refused: { refused += 1 })
        XCTAssertEqual(refused, 1)
        XCTAssertEqual(switched, 0, "no project switch")
        XCTAssertEqual(ChatTabStore.state(for: there).selected, 0, "no tab change in the target pane")
    }

    /// Admiral condition: prepareChatTab's whole job for a clicked tab is to
    /// create the target tab's chat before the render that shows it (loading,
    /// transcript and composer state then come from the mounted pane, same as
    /// a click). A jumped-to tab must get exactly that, not just a stored
    /// selection.
    func testAJumpedToTabIsPreparedLikeAClickedOne() async throws {
        ChatTabStore.resetForTesting()
        defer { ChatTabStore.resetForTesting() }
        try await ChatRegistry.withIsolatedRegistryForTesting { registry in
            let clickPane = "tabsearch-click-" + UUID().uuidString
            let jumpPane = "tabsearch-jump-" + UUID().uuidString
            for pane in [clickPane, jumpPane] {
                ChatTabStore.addTab(to: pane)
                ChatTabStore.select(0, in: pane)
            }
            defer {
                for (pane, key) in [(clickPane, 1), (jumpPane, 1)] {
                    let ns = ChatTabStore.resolvedNamespace(forLocalID: key, inPane: pane)
                    registry.existingChat(project: pane, key: ns)?.stop()
                }
            }
            let jumpNS = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: jumpPane)
            let clickNS = ChatTabStore.resolvedNamespace(forLocalID: 1, inPane: clickPane)
            XCTAssertNil(registry.existingChat(project: jumpPane, key: jumpNS), "fixture: no chat yet")

            XCTAssertEqual(ChatTabSelection.select(1, inPane: clickPane, project: clickPane, registry: registry), .selected)
            let row = ChatTabSearch.otherRows([ChatTabSearch.OtherTab(
                project: jumpPane, paneKey: jumpPane, tabID: 1,
                item: ChatTabStrip.Item(id: 1, title: "Target", agent: "claude", busy: false, lastActive: now))],
                now: now).pool[0]
            var switched = 0
            ChatTabSearchOthers.open(row, departingPane: nil, registry: registry,
                                     selectProject: { _ in switched += 1 }, showChat: { _ in }, refused: {})

            let clicked = try XCTUnwrap(registry.existingChat(project: clickPane, key: clickNS))
            let jumped = try XCTUnwrap(registry.existingChat(project: jumpPane, key: jumpNS),
                                       "the jump created the target tab's chat before the render, like a click")
            XCTAssertEqual(jumped.registryAgent, clicked.registryAgent)
            XCTAssertEqual(jumped.registryPreferenceKey, jumpNS)
            XCTAssertEqual(ChatTabStore.state(for: jumpPane).selected, 1)
            XCTAssertEqual(switched, 1)
        }
    }
}
