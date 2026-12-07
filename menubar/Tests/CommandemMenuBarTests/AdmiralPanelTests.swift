import XCTest
import SwiftUI
@testable import CommandemMenuBar

/// The Admiral side panel (Mission m-dba62cfd): toolbar badge, per-window
/// state, the Admiral leaving the tab strip, wake delivery and @admiral from
/// another project.
@MainActor
final class AdmiralPanelTests: XCTestCase {
    private var suite = ""
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suite = "commandem-admiral-panel-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suite)!
        TestPrefsOverride.active = defaults
        ChatTabStore.resetForTesting()
    }

    override func tearDown() {
        ChatTabStore.resetForTesting()
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suite)
        super.tearDown()
    }

    // MARK: badge

    func testBadgeCountComesFromTheStatusFixture() {
        let loaded = AdmiralStatusStore.fixture(.loaded(AdmiralSnapshotCatalog.fixture))
        XCTAssertEqual(loaded.openEscalationCount, 2)
        XCTAssertEqual(AdmiralToolbarBadge.text(loaded.openEscalationCount), "2")
        XCTAssertEqual(AdmiralStatusStore.fixture(.unavailable("x")).openEscalationCount, 0)
        XCTAssertEqual(AdmiralToolbarBadge.text(0), "")
        XCTAssertEqual(AdmiralToolbarBadge.text(12), "9+")
    }

    func testEscalationDocumentGroupsByLevelHighestFirst() {
        let text = String(AdmiralEscalationText.document(AdmiralSnapshotCatalog.fixture.escalations).characters)
        let l3 = text.range(of: "Level 3 (1)")
        let l1 = text.range(of: "Level 1 (1)")
        XCTAssertNotNil(l3); XCTAssertNotNil(l1)
        XCTAssertTrue(l3!.lowerBound < l1!.lowerBound)
        XCTAssertTrue(text.contains("Pathem: Lane stalled"))
    }

    // MARK: per-window state

    func testPanelStateIsRememberedPerWindowNotGlobally() {
        let a = AdmiralPanelState(defaults: defaults)
        a.bind(windowID: "win-A")
        a.open(); a.setPinned(true); a.commitWidth(500)

        let reopened = AdmiralPanelState(defaults: defaults)
        reopened.bind(windowID: "win-A")
        XCTAssertTrue(reopened.isOpen); XCTAssertTrue(reopened.isPinned)
        XCTAssertEqual(reopened.width, 500)

        let other = AdmiralPanelState(defaults: defaults)
        other.bind(windowID: "win-B")
        XCTAssertFalse(other.isOpen); XCTAssertFalse(other.isPinned)
        XCTAssertEqual(other.width, AdmiralPanelState.defaultWidth)
    }

    func testWidthIsClampedAndEscapeRespectsPin() {
        let s = AdmiralPanelState(defaults: defaults)
        s.bind(windowID: "w")
        s.commitWidth(10); XCTAssertEqual(s.width, AdmiralPanelState.minWidth)
        s.commitWidth(9999); XCTAssertEqual(s.width, AdmiralPanelState.maxWidth)
        s.open()
        XCTAssertTrue(s.escape()); XCTAssertFalse(s.isOpen, "Escape closes from the strip (the smallest size)")
        s.open(); s.setPinned(true)
        XCTAssertFalse(s.escape()); XCTAssertTrue(s.isOpen, "a pinned panel ignores Escape")
        s.toggle(); XCTAssertFalse(s.isOpen, "the button still closes a pinned panel")
    }

    // MARK: tab strip

    func testAdmiralNamespaceLeavesTheStripAndKeepsItsHistory() {
        let pane = "Commandem"
        let added = ChatTabStore.addTab(to: pane)
        let ns = ChatTabStore.resolvedNamespace(forLocalID: added.selected, inPane: pane)
        defaults.set(ns, forKey: AdmiralTab.namespaceKey)
        ChatTabCaptionPrefs.set(AdmiralBranding.name, for: ns)
        XCTAssertTrue(ChatTabStore.state(for: pane).ids.contains(added.selected))

        XCTAssertEqual(AdmiralTab.removeFromStrips(paneKeys: [pane]), 1)
        XCTAssertFalse(ChatTabStore.state(for: pane).ids.contains(added.selected))
        XCTAssertEqual(ChatTabCaptionPrefs.name(for: ns), .custom(AdmiralBranding.name), "history and caption are kept")
        XCTAssertEqual(AdmiralTab.storedNamespace, ns)
        XCTAssertEqual(AdmiralTab.removeFromStrips(paneKeys: [pane]), 0, "idempotent")
    }

    func testFreshInstallGetsAnUnlistedNamespaceOnce() {
        let ns = AdmiralTab.ensureNamespace(host: "Commandem")
        XCTAssertFalse(ChatRegistry.isChatTabKey(ns))
        XCTAssertEqual(AdmiralTab.ensureNamespace(host: "Other"), ns)
        XCTAssertTrue(AdmiralTab.isTab(namespace: ns))
    }

    // MARK: entry points

    func testWindowCommandAndTileOpenThePanel() throws {
        let src = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        let window = try String(contentsOf: src.appendingPathComponent("CommandemWindow.swift"), encoding: .utf8)
        XCTAssertTrue(window.contains("case AdmiralTab.windowCommand: openAdmiralPanel()"))
        let bridge = try String(contentsOf: src.appendingPathComponent("BridgePane.swift"), encoding: .utf8)
        XCTAssertTrue(bridge.contains("open: { model.pendingWindowCommand = AdmiralTab.windowCommand }"))
        XCTAssertEqual(AdmiralTab.windowCommand, "admiralTab")
    }

    // MARK: wake delivery

    func testWakeDeliveryTargetsThePanelChat() {
        let chat = AdmiralWakeWiring.chat(projects: ["Zeta", "Commandem"])
        let ns = AdmiralTab.storedNamespace
        XCTAssertNotNil(chat); XCTAssertNotNil(ns)
        XCTAssertEqual(chat?.registryProject, "Commandem")
        XCTAssertEqual(chat?.registryPreferenceKey, ns)
        // No tab exists anywhere, and the chat is still the target.
        XCTAssertFalse(ChatTabStore.state(for: "Commandem").ids.contains { ChatTabStore.resolvedNamespace(forLocalID: $0, inPane: "Commandem") == ns })
    }

    // MARK: @admiral from another project

    func testAdmiralSummonInAProjectChatCarriesThatProject() {
        XCTAssertEqual(AdmiralTab.handoff("@admiral check the lanes", fromProject: "Pathem", namespace: "Pathem"),
                       "@Admiral [from project Pathem] check the lanes")
        XCTAssertEqual(AdmiralTab.handoff("Admiral, status", fromProject: "Pathem", namespace: "Pathem"),
                       "@Admiral [from project Pathem] status")
        XCTAssertNil(AdmiralTab.handoff("fix the bug", fromProject: "Pathem", namespace: "Pathem"))
        XCTAssertNil(AdmiralTab.handoff("Admirals are great", fromProject: "Pathem", namespace: "Pathem"))
        let ns = AdmiralTab.ensureNamespace(host: "Commandem")
        XCTAssertNil(AdmiralTab.handoff("@admiral hi", fromProject: "Commandem", namespace: ns),
                     "typed in the Admiral's own chat it is addressed as before")
    }

    func testCommanderAliasInAProjectChatHandsOffLikeAdmiral() {
        XCTAssertEqual(AdmiralTab.handoff("@commander check the lanes", fromProject: "Pathem", namespace: "Pathem"),
                       "@Admiral [from project Pathem] check the lanes")
        XCTAssertEqual(AdmiralTab.handoff("@Commander status", fromProject: "Pathem", namespace: "Pathem"),
                       "@Admiral [from project Pathem] status")
        XCTAssertNil(AdmiralTab.handoff("@commander", fromProject: "Pathem", namespace: "Pathem"), "a bare address has no task")
        XCTAssertNil(AdmiralTab.handoff("ask the commander about it", fromProject: "Pathem", namespace: "Pathem"))
        let ns = AdmiralTab.ensureNamespace(host: "Commandem")
        XCTAssertNil(AdmiralTab.handoff("@commander status", fromProject: "Commandem", namespace: ns))
    }

    func testAdmiralSummonInItsOwnChatSendsWithoutANotice() throws {
        let ns = AdmiralTab.ensureNamespace(host: "Commandem")
        // Own chat: no handoff, so the composer sends the turn as an ordinary message.
        XCTAssertNil(AdmiralTab.handoff("@Admiral check status", fromProject: "Commandem", namespace: ns))
        XCTAssertNil(AdmiralTab.handoff("@commander status", fromProject: "Commandem", namespace: ns))
        // Owner decision 2026-12-01: no "already talking to the Admiral" notice anywhere in
        // the send path. The composer's submit() is private to a view, so pin its source.
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        for file in ["ChatComposerViews.swift", "AdmiralTab.swift"] {
            let src = try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/" + file), encoding: .utf8)
            XCTAssertFalse(src.contains("already talking to the"), "\(file) still shows the own-chat notice")
            XCTAssertFalse(src.contains("ownChatNotice"), "\(file) still references ownChatNotice")
        }
    }

    func testAdmiralSummonInAProjectChatStillHandsOff() {
        XCTAssertEqual(AdmiralTab.handoff("@Admiral check status", fromProject: "Pathem", namespace: "Pathem"),
                       "@Admiral [from project Pathem] check status")
    }

    // MARK: polling

    func testStatusPollingRunsTheVerbOffTheMainThread() async {
        let seen = Seen()
        let store = AdmiralStatusStore(runner: { _ in
            await seen.note(onMain: Thread.isMainThread)
            return CommandemExec.Result(ok: true, output: AdmiralStatusTests.full, stderr: "", exitCode: 0)
        })
        store.startPolling(commandemPath: { "/x" }, interval: .milliseconds(20))
        for _ in 0..<100 where await seen.count < 2 { try? await Task.sleep(for: .milliseconds(20)) }
        store.stopPolling()
        let n = await seen.count, onMain = await seen.onMain
        XCTAssertGreaterThanOrEqual(n, 2, "polls repeatedly")
        XCTAssertFalse(onMain, "the runner never runs on the main thread")
        XCTAssertEqual(store.openEscalationCount, 2)
    }
}

private actor Seen {
    var count = 0
    var onMain = false
    func note(onMain m: Bool) { count += 1; onMain = onMain || m }
}

@MainActor
final class AdmiralProfileTests: XCTestCase {
    func testAdmiralIsFirstAndFixed() {
        let real = AdmiralProfile.row
        var imposter = real; imposter.name = "Someone"
        let listed = AdmiralProfile.listed([imposter])
        XCTAssertEqual(listed.map(\.id), [AdmiralProfile.id], "a real row with the reserved id is dropped")
        XCTAssertEqual(listed.first?.name, AdmiralBranding.name)
        XCTAssertEqual(listed.first?.picture.kind, "badge")
    }

    func testRenameIsRefusedForTheAdmiral() async {
        var calls: [[String]] = []
        let model = AgentProfilesModel(run: { args in
            await MainActor.run { calls.append(args) }
            return CommandemExec.Result(ok: true, output: "{}", stderr: "", exitCode: 0)
        })
        model.beginRename(AdmiralProfile.row)
        XCTAssertNil(model.renamingID)
        await model.commitRename()
        XCTAssertTrue(calls.isEmpty, "no verb call for the Admiral")
    }

    func testBadgeIsTheMascotIconAndTileUsesIt() {
        XCTAssertGreaterThan(AdmiralBadge.image(side: 18).size.width, 0)
        XCTAssertEqual(AdmiralTile.make(phase: .idle, now: Date()).systemImage, AdmiralBadge.tileImageToken)
    }
}

/// The Admiral keeps its conversation across an account switch: only its tab
/// asks the Go chat to carry the session over (ordinary chats get a notice).
@MainActor
final class AdmiralCarryOverEnvTests: XCTestCase {
    private var suite = ""
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suite = "commandem-admiral-carry-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suite)!
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suite)
        super.tearDown()
    }

    func testOnlyTheAdmiralNamespaceExportsCarryOver() {
        let ns = AdmiralTab.ensureNamespace(host: "Commandem")
        var env = [AdmiralTab.carryOverEnvKey: "stale"]
        AdmiralTab.exportCarryOver(into: &env, namespace: "SomeOtherChat")
        XCTAssertNil(env[AdmiralTab.carryOverEnvKey], "a stale value is removed for ordinary chats")
        AdmiralTab.exportCarryOver(into: &env, namespace: ns)
        XCTAssertEqual(env[AdmiralTab.carryOverEnvKey], "1")
        XCTAssertEqual(AdmiralTab.carryOverEnvKey, "COMMANDEM_CHAT_CARRY_OVER_SESSION")
    }

    func testAdmiralNamespaceExportsAdmiralLaneRole() {
        let ns = AdmiralTab.ensureNamespace(host: "Commandem")
        // An orchestrator Role on the Admiral tab must not override admiral:
        // an explicit coordinator export would win over the carry-over marker.
        ChatTabRolePrefs.setRole("orchestrator", project: ns, preferenceKey: "")
        var env = [AdmiralTab.laneRoleEnvKey: "coordinator"]
        AdmiralTab.exportLaneRole(into: &env, namespace: "SomeOtherChat")
        XCTAssertNil(env[AdmiralTab.laneRoleEnvKey], "a stale value is removed for ordinary chats")
        AdmiralTab.exportLaneRole(into: &env, namespace: ns)
        XCTAssertEqual(env[AdmiralTab.laneRoleEnvKey], OperationalLaneRole.admiral.rawValue)
        XCTAssertEqual(AdmiralTab.laneRoleEnvKey, "COMMANDEM_CHAT_LANE_ROLE")
    }

    func testOrchestratorRoleExportsCoordinatorLaneRole() {
        let pane = "Commandem"
        let tab = "Commandem\u{1}coord"
        var env = [AdmiralTab.laneRoleEnvKey: "worker"]
        ChatTabRolePrefs.setRole("orchestrator", project: pane, preferenceKey: "")
        AdmiralTab.exportLaneRole(into: &env, namespace: pane)
        XCTAssertEqual(env[AdmiralTab.laneRoleEnvKey], OperationalLaneRole.coordinator.rawValue,
                       "a single-tab pane whose Role is orchestrator is the coordinator lane")

        ChatTabRolePrefs.setRole("orchestrator", project: pane, preferenceKey: tab)
        env[AdmiralTab.laneRoleEnvKey] = "worker"
        AdmiralTab.exportLaneRole(into: &env, namespace: tab)
        XCTAssertEqual(env[AdmiralTab.laneRoleEnvKey], OperationalLaneRole.coordinator.rawValue,
                       "a tab whose Role is orchestrator exports coordinator")

        ChatTabRolePrefs.setRole("developer", project: pane, preferenceKey: tab)
        AdmiralTab.exportLaneRole(into: &env, namespace: tab)
        XCTAssertNil(env[AdmiralTab.laneRoleEnvKey], "a developer tab is an ordinary lane")

        ChatTabRolePrefs.setRole(nil, project: pane, preferenceKey: tab)
        env[AdmiralTab.laneRoleEnvKey] = "coordinator"
        AdmiralTab.exportLaneRole(into: &env, namespace: tab)
        XCTAssertNil(env[AdmiralTab.laneRoleEnvKey], "a cleared Role drops a stale coordinator export")
    }
}
