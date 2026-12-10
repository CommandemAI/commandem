import XCTest
@testable import CommandemMenuBar

/// Picker changes during a running turn stage instead of stopping the reply,
/// and the Loadout menu shows diffs, drift, save, shortcuts and a per-project
/// default for new chats.
@MainActor
final class LoadoutImprovementsTests: XCTestCase {
    private var suiteName = ""
    private var defaults: UserDefaults!
    private var saved: UserDefaults?

    override func setUp() async throws {
        try await super.setUp()
        suiteName = "commandem-loadout-improvements-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        saved = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
    }

    override func tearDown() async throws {
        TestPrefsOverride.active = saved
        defaults.removePersistentDomain(forName: suiteName)
        try await super.tearDown()
    }

    private func pane(agent: String = "claude", model: String = "sonnet", effort: String = "default",
                      mode: String = "default", account: String = "default",
                      privacy: PrivacyMode = .standard) -> LoadoutPaneSettings {
        LoadoutPaneSettings(agent: agent, model: model, effort: effort, mode: mode,
                            account: account, privacy: privacy)
    }

    private func loadout(_ id: String, name: String = "L", agent: String = "claude", model: String = "sonnet",
                         effort: String = "default", mode: String = "default",
                         privacy: PrivacyMode = .standard, builtIn: Bool = false) -> WorkMode {
        var w = WorkMode(id: id, name: name, builtIn: builtIn, agent: agent, model: model, effort: effort,
                         permissionMode: mode, privacyMode: privacy)
        w.account = "default"
        return w
    }

    func testMaxEffortUsesTheSameLabelInComposerAndLoadout() throws {
        let mode = loadout("max-effort", effort: "max")
        XCTAssertEqual(ComposerEffortSliderView.label(mode.effort, agent: mode.agent), "Max")
        XCTAssertEqual(WorkMode.effortDisplayLabel(mode.effort), "Max")
        let encoded = try JSONEncoder().encode(mode)
        XCTAssertEqual(try JSONDecoder().decode(WorkMode.self, from: encoded).effort, "max")
    }

    // MARK: 1. Pickers never stop a running reply

    func testIdentityChangeNeverForcesARestartWhileTheTurnRuns() {
        // The old path restarted after 150 ticks (30 s) even when still busy.
        XCTAssertFalse(IdentityRestartPolicy.mayRestartNow(chatBusy: true, waitedTicks: 0))
        XCTAssertFalse(IdentityRestartPolicy.mayRestartNow(chatBusy: true, waitedTicks: 150))
        XCTAssertFalse(IdentityRestartPolicy.mayRestartNow(chatBusy: true, waitedTicks: 100_000))
        XCTAssertTrue(IdentityRestartPolicy.mayRestartNow(chatBusy: false, waitedTicks: 0))
    }

    func testAgentPickedWhileBusyStagesAndAppliesAfterTheTurn() {
        var s = PaneChangeStaging()
        XCTAssertEqual(s.requestAgent("codex", current: "claude", busy: true, key: "k"), .staged)
        XCTAssertEqual(s.agent, "codex")
        XCTAssertNil(s.settle(busy: true, key: "k"), "no apply while the turn runs")
        XCTAssertEqual(s.agent, "codex", "still staged")
        XCTAssertEqual(s.settle(busy: false, key: "k"), .init(agent: "codex", privacy: nil))
        XCTAssertTrue(s.isEmpty)
        XCTAssertNil(s.settle(busy: false, key: "k"), "applies exactly once")
    }

    func testPrivacyPickedWhileBusyStagesAndAppliesAfterTheTurn() {
        var s = PaneChangeStaging()
        XCTAssertEqual(s.requestPrivacy(.incognito, current: .standard, busy: true, key: "k"), .staged)
        XCTAssertNil(s.settle(busy: true, key: "k"))
        XCTAssertEqual(s.settle(busy: false, key: "k"), .init(agent: nil, privacy: .incognito))
    }

    func testIdlePicksApplyNowAndRepickingTheCurrentValueCancelsAStagedOne() {
        var s = PaneChangeStaging()
        XCTAssertEqual(s.requestAgent("codex", current: "claude", busy: false, key: "k"), .applyNow)
        XCTAssertTrue(s.isEmpty)
        _ = s.requestAgent("codex", current: "claude", busy: true, key: "k")
        XCTAssertEqual(s.requestAgent("claude", current: "claude", busy: true, key: "k"), .unchanged)
        XCTAssertNil(s.agent, "choosing the current agent cancels the staged one")
    }

    func testStagedChangeIsDroppedWhenThePaneMovedToAnotherConversation() {
        var s = PaneChangeStaging()
        _ = s.requestAgent("codex", current: "claude", busy: true, key: "k1")
        XCTAssertNil(s.settle(busy: false, key: "k2"))
        XCTAssertTrue(s.isEmpty)
    }

    // MARK: 2. Loadout menu shows only what changes

    func testMenuDetailListsOnlyDifferingFields() {
        let target = loadout("t", agent: "codex", model: "default", effort: "high", mode: "bypassPermissions")
        let current = pane(agent: "claude", model: "sonnet", effort: "default", mode: "default")
        let changes = target.changes(from: current)
        XCTAssertEqual(changes.map(\.field), [.agent, .model, .effort, .mode])
        let detail = target.menuDetail(changesFrom: current)
        XCTAssertTrue(detail.contains(ChatAgentPrefs.label("claude") + " to " + ChatAgentPrefs.label("codex")), detail)

        let sameAgent = loadout("t2", model: "opus", mode: "bypassPermissions")
        let d2 = sameAgent.menuDetail(changesFrom: pane())
        XCTAssertFalse(d2.contains(ChatAgentPrefs.label("claude")), "unchanged agent is not listed: \(d2)")
        XCTAssertTrue(d2.contains(" to "), d2)
        XCTAssertEqual(sameAgent.changes(from: pane()).map(\.field), [.model, .mode])
    }

    func testActiveLoadoutWithNoDifferencesSaysNoChanges() {
        let same = loadout("a")
        XCTAssertTrue(same.changes(from: pane()).isEmpty)
        XCTAssertEqual(same.menuDetail(changesFrom: pane()), "No changes")
    }

    func testMenuItemsUseTheDiffWhenAPaneIsGiven() {
        let a = loadout("a", name: "Same"), b = loadout("b", name: "Other", model: "opus")
        let items = ChatPaneView.loadoutMenuItems(workModes: [a, b], currentID: "a", pendingID: nil,
                                                  pane: pane()) { _ in }
        XCTAssertEqual(items[0].title, "Same · No changes")
        XCTAssertTrue(items[1].title.hasPrefix("Other · "), items[1].title)
        XCTAssertTrue(items[1].title.contains(" to "), items[1].title)
    }

    // MARK: 3. Drift

    func testChipTitleShowsModifiedOnlyWhenDrifted() {
        XCTAssertEqual(LoadoutDrift.chipTitle(name: "Deep", modified: false), "Deep")
        XCTAssertEqual(LoadoutDrift.chipTitle(name: "Deep", modified: true), "Deep (modified)")
    }

    func testUpdateSavesCurrentPaneAndNamesChangedFields() {
        let base = loadout("c", name: "Mine")
        let now = pane(agent: "codex", model: "default", effort: "high", mode: "plan", privacy: .incognito)
        let changes = base.changes(from: now)
        let prompt = LoadoutDrift.updatePrompt(name: "Mine", changes: changes)
        XCTAssertTrue(prompt.contains("Mine"), prompt)
        XCTAssertTrue(prompt.contains("Effort"), prompt)
        XCTAssertTrue(prompt.contains("Privacy"), prompt)
        let updated = base.updated(from: now)
        XCTAssertEqual(updated.id, "c")
        XCTAssertEqual(updated.name, "Mine")
        XCTAssertEqual(updated.agent, "codex")
        XCTAssertEqual(updated.effort, "high")
        XCTAssertEqual(updated.privacyMode, .incognito)
        XCTAssertTrue(updated.changes(from: now).isEmpty, "after update the pane is no longer modified")
    }

    // MARK: 4. Save current setup

    func testSavedLoadoutIsCustomAndMatchesThePane() {
        let now = pane(agent: "codex", model: "default", effort: "high", mode: "plan")
        let w = WorkMode.saved(name: "  Review  ", from: now)
        XCTAssertEqual(w.name, "Review")
        XCTAssertFalse(w.builtIn)
        XCTAssertFalse(w.id.isEmpty)
        XCTAssertTrue(w.changes(from: now).isEmpty)
        XCTAssertTrue(w.supportsPaneApplication)
    }

    // MARK: 5. Keyboard switching

    func testCycleNextPreviousAndNumbered() {
        let m = [loadout("a"), loadout("b"), loadout("c")]
        XCTAssertEqual(LoadoutCycle.target(command: "loadout:next", modes: m, currentID: "a")?.id, "b")
        XCTAssertEqual(LoadoutCycle.target(command: "loadout:next", modes: m, currentID: "c")?.id, "a", "wraps")
        XCTAssertEqual(LoadoutCycle.target(command: "loadout:prev", modes: m, currentID: "a")?.id, "c", "wraps")
        XCTAssertEqual(LoadoutCycle.target(command: "loadout:2", modes: m, currentID: "a")?.id, "b")
        XCTAssertNil(LoadoutCycle.target(command: "loadout:9", modes: m, currentID: "a"))
        XCTAssertEqual(LoadoutCycle.target(command: "loadout:next", modes: m, currentID: "")?.id, "a",
                       "no active Loadout starts at the first")
    }

    func testCycleSkipsRoutingOnlyLoadouts() {
        var routing = loadout("r"); routing.applicationPolicy = .routingOnly
        let m = [loadout("a"), routing, loadout("c")]
        XCTAssertEqual(LoadoutCycle.target(command: "loadout:next", modes: m, currentID: "a")?.id, "c")
        XCTAssertEqual(LoadoutCycle.target(command: "loadout:2", modes: m, currentID: "a")?.id, "c")
    }

    func testShortcutActionsAreDeclaredAndDefaultsDoNotCollide() {
        let ids = Set(KBCommandAction.all.map(\.id))
        for id in ["loadoutNext", "loadoutPrevious"] + (1...9).map({ "loadout\($0)" }) {
            XCTAssertTrue(ids.contains(id), id)
        }
        let commands = Set(KBCommandAction.all.map(\.command))
        XCTAssertTrue(commands.contains("loadout:next") && commands.contains("loadout:prev"))
        XCTAssertTrue(commands.contains("loadout:1") && commands.contains("loadout:9"))
        var seen: [String: String] = [:]
        for a in KBAction.allCases { seen[a.defaultBinding.serialized] = a.rawValue }
        for a in KBCommandAction.all {
            guard let b = a.defaultBinding else { continue }
            if let other = seen[b.serialized] { XCTFail("\(a.id) default collides with \(other)") }
            seen[b.serialized] = a.id
        }
        for n in 1...9 {
            XCTAssertNil(KBCommandAction.all.first { $0.id == "loadout\(n)" }?.defaultBinding)
        }
    }

    // MARK: 6. Per-project default for new chats

    func testNewChatDefaultIsPerProjectAndClearable() {
        XCTAssertNil(WorkModeStore.newChatDefault(project: "p1"))
        WorkModeStore.setNewChatDefault("a", project: "p1")
        XCTAssertEqual(WorkModeStore.newChatDefault(project: "p1"), "a")
        XCTAssertNil(WorkModeStore.newChatDefault(project: "p2"))
        WorkModeStore.setNewChatDefault(nil, project: "p1")
        XCTAssertNil(WorkModeStore.newChatDefault(project: "p1"))
    }

    func testSeedingANewTabQueuesTheDefaultOnceAndOnlyForThatTab() {
        let modes = [loadout("a", name: "Deep")]
        WorkModeStore.setNewChatDefault("a", project: "p1")
        XCTAssertTrue(WorkModeStore.seedNewChatTab(namespace: "p1#tab2", project: "p1", defaults: defaults, modes: modes))
        XCTAssertNil(ChatTabPersonaLoadout.consume(namespace: "p1", defaults: defaults, modes: modes),
                     "existing tabs are untouched")
        XCTAssertEqual(ChatTabPersonaLoadout.consume(namespace: "p1#tab2", defaults: defaults, modes: modes)?.id, "a")
        XCTAssertNil(ChatTabPersonaLoadout.consume(namespace: "p1#tab2", defaults: defaults, modes: modes), "once")
        XCTAssertFalse(WorkModeStore.seedNewChatTab(namespace: "p2#tab1", project: "p2", defaults: defaults, modes: modes),
                       "a project with no default queues nothing")
    }

    func testSeedIgnoresADeletedOrRoutingOnlyDefault() {
        WorkModeStore.setNewChatDefault("gone", project: "p1")
        XCTAssertFalse(WorkModeStore.seedNewChatTab(namespace: "p1#tab2", project: "p1", defaults: defaults, modes: []))
    }
}
