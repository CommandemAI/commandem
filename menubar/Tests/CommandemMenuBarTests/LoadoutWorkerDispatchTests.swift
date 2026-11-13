import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class LoadoutWorkerDispatchTests: XCTestCase {
    func testHomeInheritanceOverrideAndResetPreserveRememberedFallback() {
        let mode = WorkMode(id: "global", name: "Global", workerCount: 16)
        for remembered in [3, 8] {
            XCTAssertEqual(HomeCommandBar.requestedWorkerCount(override: nil, loadouts: [mode],
                activeGlobalID: mode.id, remembered: remembered), 16)
            XCTAssertEqual(HomeCommandBar.requestedWorkerCount(override: 4, loadouts: [mode],
                activeGlobalID: mode.id, remembered: remembered), 4)
            // Use Loadout retires only the invocation override, not the old request.
            XCTAssertEqual(HomeCommandBar.requestedWorkerCount(override: nil, loadouts: [mode],
                activeGlobalID: mode.id, remembered: remembered), 16)
            XCTAssertEqual(HomeCommandBar.requestedWorkerCount(override: nil, loadouts: [],
                activeGlobalID: mode.id, remembered: remembered), remembered)
        }
        XCTAssertEqual(RunnerPanelView.requestedWorkerCount(override: nil, loadouts: [], activeGlobalID: nil), 3)
        XCTAssertEqual(RunnerPanelView.requestedWorkerCount(override: nil, loadouts: [mode], activeGlobalID: mode.id), 16)
        XCTAssertEqual(RunnerPanelView.requestedWorkerCount(override: 4, loadouts: [mode], activeGlobalID: mode.id), 4)
        XCTAssertEqual(RunnerPanelView.requestedWorkerCount(override: nil, loadouts: [mode], activeGlobalID: mode.id), 16)
    }

    func testDispatchUsesOnlyExactUniqueGlobalIdentity() throws {
        try withDefaults { defaults, _ in
            let modes = [WorkMode(id: "global", name: "Global", workerCount: 16),
                         WorkMode(id: "project", name: "Project", workerCount: 1),
                         WorkMode(id: "pane", name: "Pane", workerCount: 2)]
            defaults.set("global", forKey: WorkModeStore.activeGlobalKey)
            defaults.set("project", forKey: WorkModeStore.projectActiveKey("fixture-project"))
            defaults.set("pane", forKey: WorkModeStore.paneActiveKey("fixture-pane"))
            let globalID = defaults.string(forKey: WorkModeStore.activeGlobalKey)
            XCTAssertEqual(WorkModeStore.activeID(project: "fixture-project", paneKey: "fixture-pane", defaults: defaults), "pane")
            XCTAssertEqual(HomeCommandBar.requestedWorkerCount(override: nil, loadouts: modes, activeGlobalID: globalID), 16)
            XCTAssertEqual(RunnerPanelView.requestedWorkerCount(override: nil, loadouts: modes, activeGlobalID: globalID), 16)
            for id in [nil, "", "missing", "GLOBAL"] as [String?] {
                XCTAssertEqual(HomeCommandBar.requestedWorkerCount(override: nil, loadouts: modes, activeGlobalID: id, remembered: 8), 8)
                XCTAssertEqual(RunnerPanelView.requestedWorkerCount(override: nil, loadouts: modes, activeGlobalID: id), 3)
            }
            XCTAssertEqual(HomeCommandBar.requestedWorkerCount(override: nil, loadouts: modes + [modes[0]],
                activeGlobalID: globalID, remembered: 8), 8, "ambiguous IDs cannot choose the first record")
            let composed = WorkMode(id: "caf\u{e9}", name: "Composed", workerCount: 16)
            let decomposed = WorkMode(id: "cafe\u{301}", name: "Decomposed", workerCount: 1)
            XCTAssertEqual(HomeCommandBar.requestedWorkerCount(override: nil, loadouts: [composed, decomposed],
                activeGlobalID: decomposed.id), 1, "global identity bytes are not normalized")
        }
    }

    func testRequestBoundsAndInvalidSavedCountRemainDistinctFromCeiling() {
        var invalid = WorkMode(id: "invalid", name: "Invalid")
        invalid.workerCount = 17
        XCTAssertEqual(HomeCommandBar.requestedWorkerCount(override: nil, loadouts: [invalid], activeGlobalID: invalid.id, remembered: 8), 8)
        XCTAssertEqual(RunnerPanelView.requestedWorkerCount(override: nil, loadouts: [invalid], activeGlobalID: invalid.id), 3)
        for (request, bounded) in [(-5, 1), (1, 1), (16, 16), (99, 16)] {
            XCTAssertEqual(HomeCommandBar.requestedWorkerCount(override: request, loadouts: [], activeGlobalID: nil), bounded)
            XCTAssertEqual(RunnerPanelView.requestedWorkerCount(override: request, loadouts: [], activeGlobalID: nil), bounded)
        }
    }

    func testActualHomeBuilderPreservesPreviewAndDispatchArguments() {
        let extras = ["--max-turns", "50", "--max-budget-usd", "4.50", "--model", "fixture-model", "--effort", "medium", "--verify-guard=false"]
        let scopes = [["--all"], ["--group", "fixture-group"], ["--tag", "fixture-tag"], ["--projects", "fixture-one,fixture-two"]]
        for scope in scopes {
            let preview = HomeCommandBar.conductArguments(goal: "  fixture goal  ", scopeArguments: scope,
                workers: 16, autoContinueFlags: extras, execute: false)
            XCTAssertEqual(preview, ["conduct", "fixture goal"] + scope + ["--fanout", "16"] + extras + ["--json"])
            XCTAssertEqual(preview.filter { $0 == "--fanout" }.count, 1)
            XCTAssertFalse(preview.contains("--execute"))
            let assignments = [ConductPlanItem(project: "fixture-one", task: "review one"),
                               ConductPlanItem(project: "fixture-two", task: "review two")]
            let dispatch = HomeCommandBar.conductArguments(goal: "fixture goal", scopeArguments: scope,
                workers: 4, autoContinueFlags: extras, execute: true, assignments: assignments)
            XCTAssertEqual(dispatch, ["conduct", "fixture goal"] + scope + ["--fanout", "4"] + extras
                + ["--execute", "--yes", "--detach", "--json", "--assign", "fixture-one=review one", "--assign", "fixture-two=review two"])
            XCTAssertEqual(dispatch.filter { $0 == "--fanout" }.count, 1)
        }
        XCTAssertEqual(HomeCommandBar.conductArguments(goal: "goal", scopeArguments: ["--all"], workers: 99,
            autoContinueFlags: [], execute: false), ["conduct", "goal", "--all", "--fanout", "16", "--json"])
    }

    func testActualRunnerBuildersPreserveStartAndInstallContracts() {
        XCTAssertEqual(RunnerPanelView.startArguments(workers: 16, autoExecute: true, budgetRuns: "7", maxBudget: "4.50", detached: true),
            ["runner", "--workers", "16", "--auto-execute", "--budget-runs", "7", "--max-budget-usd", "4.50", "--detach", "--yes"])
        for budget in ["", "invalid", "0", "-1"] {
            XCTAssertEqual(RunnerPanelView.startArguments(workers: 3, autoExecute: false, budgetRuns: budget, maxBudget: "", detached: false),
                ["runner", "--workers", "3"])
        }
        let install = RunnerPanelView.installArguments(workers: 16, autoExecute: true)
        XCTAssertEqual(install, ["runner", "--install", "--workers", "16", "--auto-execute"])
        XCTAssertEqual(install.filter { $0 == "--workers" }.count, 1)
        XCTAssertFalse(install.contains("--detach"))
        XCTAssertFalse(install.contains("--yes"))
        XCTAssertFalse(install.contains("--budget-runs"))
        XCTAssertFalse(install.contains("--max-budget-usd"))
        XCTAssertEqual(RunnerPanelView.installArguments(workers: 1, autoExecute: false), ["runner", "--install", "--workers", "1"])
    }

    func testHighThroughputCloneChangesOnlyTheSevenDeclaredFields() throws {
        try withDefaults { defaults, _ in
            let selected = populatedLoadout()
            let before = try encoded(selected)
            let clone = try WorkModesSettingsView.createHighThroughput(from: selected, defaults: defaults, id: "created-fixture")
            var expected = selected
            expected.id = "created-fixture"
            expected.name = "High Throughput"
            expected.summary = "Bounded parallel capacity with the selected routing."
            expected.symbol = "bolt.fill"
            expected.builtIn = false
            expected.workerCount = 16
            expected.applicationPolicy = .routingOnly
            XCTAssertEqual(try encoded(clone), try encoded(expected), "all routing, effort, account/fallback and retained safety fields must stay byte-identical")
            XCTAssertEqual(try encoded(selected), before, "creation must not mutate the selected value")
            XCTAssertEqual(WorkModeStore.custom(defaults: defaults), [expected])
        }
    }

    func testCreationPreservesRawPriorRecordsAndAllUnrelatedDefaults() throws {
        try withDefaults { defaults, name in
            let original = Data(#"[{"id":"keep-one","name":"Keep","agent":"codex","effort":"medium","providerFallbackAccounts":{"codex":"fixture-reserve"},"unknown_future":{"large":9007199254740993,"canary":[true,null,{"keep":"exact"}]}},{"id":"keep-two","name":"Keep two","workerCount":1,"applicationPolicy":"full","other_future":"kept"}]  "#.utf8)
            defaults.set(original, forKey: WorkModeStore.customKey)
            seedUnrelated(defaults)
            let before = defaults.persistentDomain(forName: name) ?? [:]
            let clone = try WorkModesSettingsView.createHighThroughput(from: populatedLoadout(), defaults: defaults, id: "created-fixture")
            let saved = try XCTUnwrap(defaults.data(forKey: WorkModeStore.customKey))
            let closing = try XCTUnwrap(original.lastIndex(of: 0x5D))
            XCTAssertEqual(Data(saved.prefix(closing)), Data(original[..<closing]), "all existing records, unknown fields and numeric spellings remain literal bytes")
            XCTAssertEqual(Data(saved.suffix(original.count - closing)), Data(original[closing...]), "original array terminator/trailing whitespace remains")
            let decoded = try JSONDecoder().decode([WorkMode].self, from: saved)
            XCTAssertEqual(decoded.map(\.id), ["keep-one", "keep-two", clone.id])
            XCTAssertEqual(decoded.last, clone)
            var after = defaults.persistentDomain(forName: name) ?? [:]
            var unchanged = before
            after.removeValue(forKey: WorkModeStore.customKey)
            unchanged.removeValue(forKey: WorkModeStore.customKey)
            XCTAssertTrue(NSDictionary(dictionary: after).isEqual(to: unchanged), "creation may change ONLY custom Loadout data, never activation/routing/safety/account values")
        }
    }

    func testCreationAcceptsAbsentAndEmptyArraysWithoutActivation() throws {
        for initial in [nil, Data(" \n[\t ]\n".utf8)] as [Data?] {
            try withDefaults { defaults, name in
                if let initial { defaults.set(initial, forKey: WorkModeStore.customKey) }
                seedUnrelated(defaults)
                let beforeActive = defaults.string(forKey: WorkModeStore.activeGlobalKey)
                _ = try WorkModesSettingsView.createHighThroughput(from: populatedLoadout(), defaults: defaults, id: "created-fixture")
                XCTAssertEqual(WorkModeStore.custom(defaults: defaults).count, 1)
                XCTAssertEqual(defaults.string(forKey: WorkModeStore.activeGlobalKey), beforeActive)
                XCTAssertNotNil(defaults.persistentDomain(forName: name))
            }
        }
    }

    func testCreationRefusesMalformedWrongTypeAndInvalidKnownRecordsReadOnly() throws {
        let invalid: [Any] = ["not-data", Data("{".utf8), Data("{}".utf8), Data("[null]".utf8),
            Data(#"[{"id":"bad","name":"Bad","workerCount":17}]"#.utf8),
            Data(#"[{"id":"bad","name":"Bad","applicationPolicy":"unknown"}]"#.utf8)]
        for raw in invalid {
            try withDefaults { defaults, name in
                defaults.set(raw, forKey: WorkModeStore.customKey)
                seedUnrelated(defaults)
                let before = defaults.persistentDomain(forName: name) ?? [:]
                XCTAssertThrowsError(try WorkModesSettingsView.createHighThroughput(from: populatedLoadout(), defaults: defaults, id: "created-fixture"))
                XCTAssertTrue(NSDictionary(dictionary: defaults.persistentDomain(forName: name) ?? [:]).isEqual(to: before))
            }
        }
    }

    func testCreationRefusesEmptyAndDuplicateIdentityReadOnly() throws {
        for id in ["", "existing-fixture"] {
            try withDefaults { defaults, name in
                defaults.set(Data(#"[{"id":"existing-fixture","name":"Existing"}]"#.utf8), forKey: WorkModeStore.customKey)
                seedUnrelated(defaults)
                let before = defaults.persistentDomain(forName: name) ?? [:]
                XCTAssertThrowsError(try WorkModesSettingsView.createHighThroughput(from: populatedLoadout(), defaults: defaults, id: id))
                XCTAssertTrue(NSDictionary(dictionary: defaults.persistentDomain(forName: name) ?? [:]).isEqual(to: before))
            }
        }
    }

    private func encoded(_ mode: WorkMode) throws -> Data {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        return try encoder.encode(mode)
    }

    private func withDefaults(_ body: (UserDefaults, String) throws -> Void) throws {
        let name = "LoadoutWorkerDispatchTests-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        try body(defaults, name)
    }

    private func seedUnrelated(_ defaults: UserDefaults) {
        defaults.set("active-original", forKey: WorkModeStore.activeGlobalKey)
        defaults.set("project-original", forKey: WorkModeStore.projectActiveKey("fixture-project"))
        defaults.set("pane-original", forKey: WorkModeStore.paneActiveKey("fixture-pane"))
        defaults.set("plan", forKey: "commandem.chatMode")
        defaults.set("strict", forKey: PrivacyModePrefs.globalKey)
        defaults.set(false, forKey: "commandem.chatAllowElevated")
        defaults.set(false, forKey: "commandem.chatAllowOverride")
        defaults.set("fixture-profile", forKey: "commandem.codexAccount")
        defaults.set(Data([0x00, 0x01, 0xFE, 0xFF]), forKey: "unrelated.fixture.bytes")
    }

    private func populatedLoadout() -> WorkMode {
        var mode = WorkMode(id: "selected-fixture", name: "Selected", symbol: "books", summary: "Retained summary", builtIn: true,
            agent: "codex", model: "fixture-model", effort: "medium", account: "fixture-primary",
            providerAccounts: ["codex": "fixture-primary", "claude": "fixture-other"],
            providerFallbackAccounts: ["codex": "fixture-reserve"], permissionMode: "plan",
            roleBindings: ["super": "claude/fixture@high", "worker": "codex/fixture@medium"],
            taskRoles: ["review": "super", "implement": "worker"], persona: "regulated", autonomy: "standard",
            allowElevated: true, allowOverride: true, privacyMode: .strict, showThinking: false,
            suggestions: false, smartReplies: true, themePreset: "fixture-theme", statusPalette: "fixture-colors",
            controlDensity: "large", voiceID: "fixture-voice", speechRate: 0.61, speechVolume: 0.42,
            autoReadResponses: true, microphoneUID: "fixture-microphone", integrations: ["fixture-shelf"],
            shortcuts: ["fixture.shortcut": "cmd+x"], workerCount: 5, applicationPolicy: .full)
        mode.providerFallbackAccounts["claude"] = "fixture-other-reserve"
        return mode
    }
}
