import Foundation
import XCTest
@testable import CommandemMenuBar

final class LoadoutWorkerPolicyTests: XCTestCase {
    func testLegacyMissingAndNullFieldsRetainFullPolicyAndAccountRouting() throws {
        for suffix in ["", #", "workerCount": null, "applicationPolicy": null"#] {
            let json = #"{"id":"legacy","name":"Legacy","agent":"codex","account":"fixture-account","providerAccounts":{"claude":"fixture-team"},"providerFallbackAccounts":{"codex":"fixture-reserve"}"#
                + suffix + "}"
            let mode = try JSONDecoder().decode(WorkMode.self, from: Data(json.utf8))
            XCTAssertNil(mode.workerCount)
            XCTAssertEqual(mode.applicationPolicy, .full)
            XCTAssertTrue(mode.supportsPaneApplication)
            XCTAssertEqual(mode.account, "fixture-account")
            XCTAssertEqual(mode.providerAccounts, ["claude": "fixture-team"])
            XCTAssertEqual(mode.providerFallbackAccounts, ["codex": "fixture-reserve"])
            XCTAssertEqual(mode.permissionMode, "default")
        }
    }

    func testCountAndPolicyRoundTripPreservesTheEntireLoadout() throws {
        for count in [1, 16] {
            for policy in [WorkModeApplicationPolicy.full, .routingOnly] {
                var mode = Self.completeMode()
                mode.workerCount = count
                mode.applicationPolicy = policy
                let data = try JSONEncoder().encode(mode)
                let decoded = try JSONDecoder().decode(WorkMode.self, from: data)
                XCTAssertEqual(decoded, mode)
                XCTAssertEqual(decoded.supportsPaneApplication, policy == .full)
            }
        }
    }

    func testMalformedCountsAndUnknownPoliciesRefuseInsteadOfBecomingFull() {
        for value in ["0", "-1", "17", "1.5", "true", #""16""#, "[]", "{}",
                      "9223372036854775808"] {
            let json = #"{"id":"invalid","name":"Invalid","workerCount": "# + value + "}"
            XCTAssertThrowsError(try JSONDecoder().decode(WorkMode.self, from: Data(json.utf8)), value)
        }
        for value in [#""future""#, #""FULL""#, "true", "1", "[]"] {
            let json = #"{"id":"invalid","name":"Invalid","applicationPolicy": "# + value + "}"
            XCTAssertThrowsError(try JSONDecoder().decode(WorkMode.self, from: Data(json.utf8)), value)
        }
    }

    func testPaneEntryPointRefusesRoutingOnlyBeforeOriginalPreferenceWrites() throws {
        let full = WorkMode(name: "Full")
        var routingOnly = full
        routingOnly.applicationPolicy = .routingOnly
        XCTAssertTrue(full.supportsPaneApplication)
        XCTAssertFalse(routingOnly.supportsPaneApplication)
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        let source = try String(contentsOf: root.appendingPathComponent(
            "Sources/CommandemMenuBar/CommandemChatPane.swift"), encoding: .utf8)
        let start = try XCTUnwrap(source.range(of: "private func applyWorkModeToPane(_ workMode: WorkMode) {"))
        let body = source[start.upperBound...]
        let firstOriginalStatement = try XCTUnwrap(body.range(of:
            "let key = chat.registryPreferenceKey.isEmpty ? project : chat.registryPreferenceKey"))
        let firstStatements = body[..<firstOriginalStatement.lowerBound].split(separator: "\n")
            .map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
        XCTAssertEqual(firstStatements, [
            "guard workMode.supportsPaneApplication else {",
            "chat.notice = \"This Loadout controls global workers. Apply it using Global defaults in Loadouts.\"",
            "return", "}"
        ])
        // This certifies compiled model + exact source connectivity only, not a
        // physical pane UI action or a lifecycle/restart behavior change.
    }

    func testMutableCountsAndRequestBoundsAreExplicit() {
        XCTAssertTrue(LoadoutWorkerPolicy.isValidCount(nil))
        for count in [1, 3, 16] {
            XCTAssertTrue(LoadoutWorkerPolicy.isValidCount(count))
            XCTAssertNil(LoadoutWorkerPolicy.validationError(workerCount: count))
        }
        for count in [Int.min, -1, 0, 17, Int.max] {
            XCTAssertFalse(LoadoutWorkerPolicy.isValidCount(count))
            XCTAssertEqual(LoadoutWorkerPolicy.validationError(workerCount: count),
                           "Loadout worker count must be an integer from 1 to 16.")
        }
        XCTAssertEqual(LoadoutWorkerPolicy.resolvedCount(override: nil, globalCount: nil), 3)
        XCTAssertEqual(LoadoutWorkerPolicy.resolvedCount(override: nil, globalCount: 16), 16)
        XCTAssertEqual(LoadoutWorkerPolicy.resolvedCount(override: 4, globalCount: 16), 4)
        XCTAssertEqual(LoadoutWorkerPolicy.resolvedCount(override: 99, globalCount: 16), 16)
        XCTAssertEqual(LoadoutWorkerPolicy.resolvedCount(override: 0, globalCount: 16), 1)
        XCTAssertEqual(LoadoutWorkerPolicy.resolvedCount(override: nil, globalCount: 17, fallback: 5), 5)
        XCTAssertEqual(LoadoutWorkerPolicy.resolvedCount(override: nil, globalCount: 0, fallback: 99), 16)
        XCTAssertEqual(LoadoutWorkerPolicy.resolvedCount(override: nil, globalCount: -1, fallback: 0), 1)
    }

    func testGlobalSelectionUsesUniqueExactIdentityBytesOnly() {
        var composed = WorkMode(id: "caf\u{e9}", name: "Composed", workerCount: 16)
        let decomposed = WorkMode(id: "cafe\u{301}", name: "Decomposed", workerCount: 4)
        let values = [composed, decomposed]
        XCTAssertEqual(LoadoutWorkerPolicy.globalCount(loadouts: values, activeGlobalID: composed.id), 16)
        XCTAssertEqual(LoadoutWorkerPolicy.globalCount(loadouts: values, activeGlobalID: decomposed.id), 4)
        XCTAssertNil(LoadoutWorkerPolicy.globalLoadout(loadouts: values, activeGlobalID: nil))
        XCTAssertNil(LoadoutWorkerPolicy.globalLoadout(loadouts: values, activeGlobalID: ""))
        XCTAssertNil(LoadoutWorkerPolicy.globalLoadout(loadouts: values, activeGlobalID: "missing"))
        XCTAssertNil(LoadoutWorkerPolicy.globalLoadout(loadouts: values + [composed], activeGlobalID: composed.id))
        composed.workerCount = 99
        XCTAssertNil(LoadoutWorkerPolicy.globalCount(loadouts: [composed], activeGlobalID: composed.id))
        composed.workerCount = nil
        XCTAssertNil(LoadoutWorkerPolicy.globalCount(loadouts: [composed], activeGlobalID: composed.id))
    }

    @MainActor func testGlobalCountDoesNotUsePaneOrProjectPrecedence() throws {
        let fixture = try LoadoutApplyFixture()
        defer { fixture.cleanup() }
        let global = WorkMode(id: "global", name: "Global", workerCount: 16)
        let project = WorkMode(id: "project", name: "Project", workerCount: 5)
        let pane = WorkMode(id: "pane", name: "Pane", workerCount: 2)
        fixture.defaults.set(global.id, forKey: WorkModeStore.activeGlobalKey)
        fixture.defaults.set(project.id, forKey: WorkModeStore.projectActiveKey("Fixture"))
        fixture.defaults.set(pane.id, forKey: WorkModeStore.paneActiveKey("fixture-pane"))
        XCTAssertEqual(WorkModeStore.activeID(project: "Fixture", paneKey: "fixture-pane",
                                              defaults: fixture.defaults), pane.id)
        XCTAssertEqual(LoadoutWorkerPolicy.globalCount(loadouts: [global, project, pane],
            activeGlobalID: fixture.defaults.string(forKey: WorkModeStore.activeGlobalKey)), 16)
    }

    @MainActor func testHighThroughputCloneAndSaveDoNotApplyOrActivateAnything() throws {
        let fixture = try LoadoutApplyFixture()
        defer { fixture.cleanup() }
        let selected = Self.completeMode()
        let unrelated = WorkMode(id: "other", name: "Unrelated", agent: "claude", account: "fixture-other")
        WorkModeStore.saveCustom([selected, unrelated], defaults: fixture.defaults)
        fixture.seedProtectedPreferences()
        fixture.defaults.set("already-active", forKey: WorkModeStore.activeGlobalKey)
        fixture.defaults.set("already-project", forKey: WorkModeStore.projectActiveKey("Fixture"))
        fixture.defaults.set("already-pane", forKey: WorkModeStore.paneActiveKey("fixture-pane"))
        let before = fixture.domain
        let clone = LoadoutWorkerPolicy.cloneHighThroughput(selected, id: "new-throughput")
        var expected = selected
        expected.id = "new-throughput"
        expected.name = "High Throughput"
        expected.summary = "Bounded parallel capacity with the selected routing."
        expected.symbol = "bolt.fill"
        expected.builtIn = false
        expected.workerCount = 16
        expected.applicationPolicy = .routingOnly
        XCTAssertEqual(clone, expected, "every undeclared field, including effort and safety, must be preserved")
        let existing = WorkModeStore.custom(defaults: fixture.defaults)
        WorkModeStore.saveCustom(existing + [clone], defaults: fixture.defaults)
        XCTAssertEqual(WorkModeStore.custom(defaults: fixture.defaults), existing + [clone])
        var after = fixture.domain
        after[WorkModeStore.customKey] = before[WorkModeStore.customKey]
        XCTAssertTrue(NSDictionary(dictionary: before).isEqual(to: after),
                      "save may change only custom Loadout data")
        XCTAssertTrue(fixture.commands.isEmpty)
        XCTAssertTrue(fixture.effectsCalled.isEmpty)
        XCTAssertTrue(fixture.notifications.isEmpty)
    }

    func testRoutingOnlyPlanSetsCapacityFirstAndOnlyDeclaredRouting() {
        var mode = Self.completeMode()
        mode.workerCount = 16
        mode.applicationPolicy = .routingOnly
        let plan = WorkModeApplier.plan(mode, scope: .app, project: "ignored")
        XCTAssertEqual(plan.commands, Self.routingCommands(mode, project: nil, count: 16))
        XCTAssertFalse(plan.appliesAppPresentation)
        XCTAssertNil(plan.warning)
        XCTAssertNil(plan.refusal)
        mode.workerCount = nil
        let inherited = WorkModeApplier.plan(mode, scope: .app, project: "")
        XCTAssertEqual(inherited.commands, Self.routingCommands(mode, project: nil, count: nil))
        XCTAssertFalse(inherited.commands.contains { $0.first == "prefs" || $0.first == "persona" })
    }

    func testFullPlanRetainsLegacyTailAndProjectScope() {
        var mode = Self.completeMode()
        mode.workerCount = nil
        let global = WorkModeApplier.plan(mode, scope: .app, project: "")
        XCTAssertEqual(global.commands, Self.routingCommands(mode, project: nil, count: nil) + [
            ["persona", "apply", mode.persona, "--yes"],
            ["prefs", "--set", "autonomy", mode.autonomy],
            ["prefs", "--set", "default_mode", mode.permissionMode]
        ])
        XCTAssertTrue(global.appliesAppPresentation)
        mode.workerCount = 16
        let project = WorkModeApplier.plan(mode, scope: .project, project: "Fixture")
        XCTAssertEqual(project.commands, Self.routingCommands(mode, project: "Fixture", count: nil))
        XCTAssertFalse(project.appliesAppPresentation)
        XCTAssertEqual(project.warning,
                       "The guardrail profile and app appearance remain global; this project received routing and chat defaults only.")
        XCTAssertNil(project.refusal)
    }

    @MainActor func testActualRoutingOnlyApplyPreservesEveryProtectedPreference() async throws {
        let fixture = try LoadoutApplyFixture()
        defer { fixture.cleanup() }
        fixture.seedProtectedPreferences()
        let before = fixture.domain
        var mode = Self.completeMode()
        mode.workerCount = 16
        mode.applicationPolicy = .routingOnly
        let result = await WorkModeApplier.apply(mode, scope: .app, project: "", effects: fixture.effects)
        XCTAssertNil(result)
        XCTAssertEqual(fixture.commands, Self.routingCommands(mode, project: nil, count: 16))
        XCTAssertEqual(fixture.effectsCalled, ["agent", "model", "effort", "account",
            "preference:" + WorkModeStore.activeGlobalKey, "changed"])
        XCTAssertEqual(fixture.notifications, ["account:codex", "changed:" + mode.id])
        XCTAssertEqual(fixture.defaults.string(forKey: "fixture.routing.agent.global"), mode.agent)
        XCTAssertEqual(fixture.defaults.string(forKey: "fixture.routing.model.codex.global"), mode.model)
        XCTAssertEqual(fixture.defaults.string(forKey: "fixture.routing.effort.codex.global"), mode.effort)
        XCTAssertEqual(fixture.defaults.string(forKey: "fixture.routing.account.codex.global"), mode.account)
        XCTAssertEqual(fixture.defaults.string(forKey: WorkModeStore.activeGlobalKey), mode.id)
        let protectedAfter = fixture.domain.filter { before[$0.key] != nil }
        XCTAssertTrue(NSDictionary(dictionary: before).isEqual(to: protectedAfter),
                      "routing-only changed protected safety/presentation preferences")
    }

    @MainActor func testActualNilCountInheritsWithoutAnyCapacityCommand() async throws {
        let fixture = try LoadoutApplyFixture()
        defer { fixture.cleanup() }
        var mode = Self.completeMode()
        mode.workerCount = nil
        mode.applicationPolicy = .routingOnly
        let result = await WorkModeApplier.apply(mode, scope: .app, project: "", effects: fixture.effects)
        XCTAssertNil(result)
        XCTAssertEqual(fixture.commands, Self.routingCommands(mode, project: nil, count: nil))
        XCTAssertFalse(fixture.commands.contains { $0.contains("max_fanout") })
    }

    @MainActor func testActualLegacyDecodedFullModeStillAppliesSafetyWithNoCount() async throws {
        for suffix in ["", #", "workerCount": null, "applicationPolicy": null"#] {
            let fixture = try LoadoutApplyFixture()
            defer { fixture.cleanup() }
            let json = #"{"id":"legacy-apply","name":"Legacy","agent":"codex","account":"fixture-account""#
                + suffix + "}"
            let mode = try JSONDecoder().decode(WorkMode.self, from: Data(json.utf8))
            let result = await WorkModeApplier.apply(mode, scope: .app, project: "", effects: fixture.effects)
            XCTAssertNil(result)
            XCTAssertEqual(fixture.commands, [
                ["persona", "apply", "balanced", "--yes"],
                ["prefs", "--set", "autonomy", "guarded"],
                ["prefs", "--set", "default_mode", "default"]
            ])
            XCTAssertEqual(Array(fixture.effectsCalled.prefix(5)), ["agent", "model", "effort", "permission", "account"])
            XCTAssertEqual(fixture.defaults.string(forKey: "fixture.permission.codex.global"), "default")
            XCTAssertEqual(fixture.defaults.string(forKey: WorkModeStore.activeGlobalKey), "legacy-apply")
            XCTAssertEqual(fixture.notifications, ["account:codex", "privacy:standard", "changed:legacy-apply"])
        }
    }

    @MainActor func testActualFullApplyHasPositiveSafetyWritesAndLegacyOrder() async throws {
        let fixture = try LoadoutApplyFixture()
        defer { fixture.cleanup() }
        fixture.seedProtectedPreferences()
        var mode = Self.completeMode()
        mode.workerCount = 16
        let result = await WorkModeApplier.apply(mode, scope: .app, project: "", effects: fixture.effects)
        XCTAssertNil(result)
        XCTAssertEqual(fixture.commands.first, ["prefs", "--set", "max_fanout", "16"])
        let throughMicrophone = ["agent", "model", "effort", "permission", "account",
            "preference:commandem.chatAutonomy", "preference:commandem.chatAllowElevated",
            "preference:commandem.chatAllowOverride", "privacy",
            "preference:" + ChatAppearancePrefs.showThinkingKey, "preference:commandem.chatSuggestions",
            "preference:commandem.chatSmartReplies", "theme", "preference:" + StatusPalette.styleKey,
            "preference:" + ControlDensityPrefs.key, "preference:" + SpeechPlaybackPrefs.voiceKey,
            "preference:" + SpeechPlaybackPrefs.rateKey, "preference:" + SpeechPlaybackPrefs.volumeKey,
            "preference:" + SpeechPlaybackPrefs.autoReadKey, "preference:" + micDeviceUIDKey]
        XCTAssertEqual(Array(fixture.effectsCalled.prefix(throughMicrophone.count)), throughMicrophone)
        let shortcutEffects = fixture.effectsCalled.dropFirst(throughMicrophone.count).prefix(mode.shortcuts.count)
        XCTAssertEqual(Set(shortcutEffects), Set(mode.shortcuts.keys.map { "preference:" + $0 }),
                       "dictionary shortcut iteration order is intentionally not prescribed")
        XCTAssertEqual(Array(fixture.effectsCalled.suffix(3)), [
            "preference:" + WorkModeStore.integrationGlobalKey,
            "preference:" + WorkModeStore.activeGlobalKey, "changed"])
        XCTAssertEqual(fixture.notifications, ["account:codex", "privacy:strict", "changed:" + mode.id])
        XCTAssertEqual(fixture.defaults.string(forKey: "fixture.permission.codex.global"), mode.permissionMode)
        XCTAssertEqual(fixture.defaults.string(forKey: "commandem.chatAutonomy"), mode.autonomy)
        XCTAssertTrue(fixture.defaults.bool(forKey: "commandem.chatAllowElevated"))
        XCTAssertTrue(fixture.defaults.bool(forKey: "commandem.chatAllowOverride"))
        XCTAssertEqual(fixture.defaults.string(forKey: PrivacyModePrefs.globalKey), mode.privacyMode.rawValue)
        XCTAssertEqual(fixture.defaults.bool(forKey: ChatAppearancePrefs.showThinkingKey), mode.showThinking)
        XCTAssertEqual(fixture.defaults.bool(forKey: "commandem.chatSuggestions"), mode.suggestions)
        XCTAssertEqual(fixture.defaults.bool(forKey: "commandem.chatSmartReplies"), mode.smartReplies)
        XCTAssertEqual(fixture.defaults.string(forKey: ThemePrefs.presetKey), mode.themePreset)
        let theme = try XCTUnwrap(ThemeCatalog.byID(mode.themePreset))
        XCTAssertEqual(fixture.defaults.string(forKey: ThemePrefs.modeKey), theme.mode.rawValue)
        XCTAssertEqual(fixture.defaults.string(forKey: ThemePrefs.accentKey), theme.accent.rawValue)
        XCTAssertEqual(fixture.defaults.string(forKey: ChatAppearancePrefs.colorKey), theme.bubble)
        XCTAssertEqual(fixture.defaults.string(forKey: StatusPalette.styleKey), mode.statusPalette)
        XCTAssertEqual(fixture.defaults.string(forKey: ControlDensityPrefs.key), mode.controlDensity)
        XCTAssertEqual(fixture.defaults.string(forKey: SpeechPlaybackPrefs.voiceKey), mode.voiceID)
        XCTAssertEqual(fixture.defaults.double(forKey: SpeechPlaybackPrefs.rateKey), mode.speechRate)
        XCTAssertEqual(fixture.defaults.double(forKey: SpeechPlaybackPrefs.volumeKey), mode.speechVolume)
        XCTAssertEqual(fixture.defaults.bool(forKey: SpeechPlaybackPrefs.autoReadKey), mode.autoReadResponses)
        XCTAssertEqual(fixture.defaults.string(forKey: micDeviceUIDKey), mode.microphoneUID)
        XCTAssertEqual(fixture.defaults.stringArray(forKey: WorkModeStore.integrationGlobalKey), mode.integrations)
        XCTAssertEqual(fixture.defaults.string(forKey: "fixture.shortcut"), "new-shortcut")
        XCTAssertEqual(fixture.defaults.string(forKey: WorkModeStore.activeGlobalKey), mode.id)
        XCTAssertEqual(fixture.effectsCalled.last, "changed")
        let permission = try XCTUnwrap(fixture.effectsCalled.firstIndex(of: "permission"))
        let account = try XCTUnwrap(fixture.effectsCalled.firstIndex(of: "account"))
        let privacy = try XCTUnwrap(fixture.effectsCalled.firstIndex(of: "privacy"))
        XCTAssertLessThan(permission, account)
        XCTAssertLessThan(account, privacy)
    }

    @MainActor func testActualFullProjectApplyRetainsOldLocalOrderWithoutGlobalCapacity() async throws {
        let fixture = try LoadoutApplyFixture()
        defer { fixture.cleanup() }
        let mode = Self.completeMode()
        let result = await WorkModeApplier.apply(mode, scope: .project, project: "Fixture", effects: fixture.effects)
        XCTAssertEqual(result, WorkModeApplier.plan(mode, scope: .project, project: "Fixture").warning)
        XCTAssertEqual(fixture.commands, Self.routingCommands(mode, project: "Fixture", count: nil))
        XCTAssertEqual(fixture.effectsCalled, ["agent", "model", "effort", "permission", "account", "privacy",
            "preference:" + WorkModeStore.integrationProjectKey("Fixture"),
            "preference:" + WorkModeStore.projectActiveKey("Fixture"), "changed"])
        XCTAssertEqual(fixture.notifications, ["account:codex", "privacy:strict", "changed:" + mode.id])
        XCTAssertEqual(fixture.defaults.string(forKey: "fixture.permission.codex.Fixture"), mode.permissionMode)
        XCTAssertEqual(fixture.defaults.string(forKey: PrivacyModePrefs.projectKey("Fixture")), "strict")
        XCTAssertEqual(fixture.defaults.string(forKey: WorkModeStore.projectActiveKey("Fixture")), mode.id)
        XCTAssertNil(fixture.defaults.object(forKey: WorkModeStore.activeGlobalKey))
        XCTAssertNil(fixture.defaults.object(forKey: "commandem.chatAutonomy"))
    }

    @MainActor func testInvalidMutableCountAndRoutingOnlyProjectRefuseBeforeAllEffects() async throws {
        for count in [0, -1, 17, Int.max] {
            let fixture = try LoadoutApplyFixture()
            defer { fixture.cleanup() }
            fixture.seedProtectedPreferences()
            let before = fixture.domain
            var mode = Self.completeMode()
            mode.workerCount = count
            let plan = WorkModeApplier.plan(mode, scope: .app, project: "")
            XCTAssertTrue(plan.commands.isEmpty)
            XCTAssertFalse(plan.appliesAppPresentation)
            XCTAssertEqual(plan.refusal, LoadoutWorkerPolicy.validationError(workerCount: count))
            let result = await WorkModeApplier.apply(mode, scope: .app, project: "", effects: fixture.effects)
            XCTAssertEqual(result, plan.refusal)
            fixture.assertUntouched(before)
        }
        for project in ["Fixture", ""] {
            let fixture = try LoadoutApplyFixture()
            defer { fixture.cleanup() }
            fixture.seedProtectedPreferences()
            let before = fixture.domain
            var mode = Self.completeMode()
            mode.applicationPolicy = .routingOnly
            let plan = WorkModeApplier.plan(mode, scope: .project, project: project)
            XCTAssertEqual(plan.refusal, "Routing-only Loadouts must be applied to Global defaults.")
            XCTAssertTrue(plan.commands.isEmpty)
            let result = await WorkModeApplier.apply(mode, scope: .project, project: project, effects: fixture.effects)
            XCTAssertEqual(result, plan.refusal)
            fixture.assertUntouched(before)
        }
        let fixture = try LoadoutApplyFixture()
        defer { fixture.cleanup() }
        let before = fixture.domain
        let result = await WorkModeApplier.apply(Self.completeMode(), scope: .project,
                                               project: "", effects: fixture.effects)
        XCTAssertEqual(result, "Choose a project.")
        fixture.assertUntouched(before)
    }

    @MainActor func testCommandFailureRetainsPartialCommandEvidenceWithoutLocalWrites() async throws {
        for failedIndex in [0, 2] {
            let fixture = try LoadoutApplyFixture()
            defer { fixture.cleanup() }
            fixture.seedProtectedPreferences()
            let before = fixture.domain
            fixture.failAt = failedIndex
            fixture.failure = CommandemExec.Result(ok: false, output: "fixture output",
                                                   stderr: "fixture failure", exitCode: 1)
            let mode = Self.completeMode()
            let expected = WorkModeApplier.plan(mode, scope: .app, project: "").commands
            let result = await WorkModeApplier.apply(mode, scope: .app, project: "", effects: fixture.effects)
            XCTAssertEqual(result, "fixture output\nfixture failure")
            XCTAssertEqual(fixture.commands, Array(expected.prefix(failedIndex + 1)))
            fixture.assertUntouched(before, expectCommands: true)
        }
        let fixture = try LoadoutApplyFixture()
        defer { fixture.cleanup() }
        fixture.failAt = 0
        fixture.failure = CommandemExec.Result(ok: false, output: "", stderr: "", exitCode: 1)
        let result = await WorkModeApplier.apply(Self.completeMode(), scope: .app,
                                               project: "", effects: fixture.effects)
        XCTAssertEqual(result,
                       "Could not apply (mode.name).", "retain the existing fallback literal in this bounded unit")
        XCTAssertTrue(fixture.effectsCalled.isEmpty)
    }

    @MainActor func testUnsupportedAccountAgentSkipsOnlyTheAccountEffect() async throws {
        let fixture = try LoadoutApplyFixture()
        defer { fixture.cleanup() }
        var mode = Self.completeMode()
        mode.agent = "fixture-unsupported-agent"
        mode.workerCount = nil
        mode.applicationPolicy = .routingOnly
        let result = await WorkModeApplier.apply(mode, scope: .app, project: "", effects: fixture.effects)
        XCTAssertNil(result)
        XCTAssertEqual(fixture.effectsCalled, ["agent", "model", "effort",
            "preference:" + WorkModeStore.activeGlobalKey, "changed"])
        XCTAssertEqual(fixture.notifications, ["changed:" + mode.id])
    }

    private static func completeMode() -> WorkMode {
        WorkMode(id: "fixture-loadout", name: "Fixture", symbol: "star", summary: "Fixture summary",
                 builtIn: false, agent: "codex", model: "fixture-model", effort: "high",
                 account: "fixture-account", providerAccounts: ["claude": "fixture-team", "codex": "fixture-codex"],
                 providerFallbackAccounts: ["codex": "fixture-reserve"], permissionMode: "bypassPermissions",
                 roleBindings: ["super": "claude/fixture@high", "worker": "codex/fixture@high", "research": "local/fixture"],
                 taskRoles: ["plan": "super", "review": "super", "implement": "worker", "research": "research", "trivial": "worker"],
                 persona: "fixture-persona", autonomy: "guarded", allowElevated: true, allowOverride: true,
                 privacyMode: .strict, showThinking: false, suggestions: false, smartReplies: false,
                 themePreset: "midnight", statusPalette: "colorBlind", controlDensity: "compact",
                 voiceID: "fixture-voice", speechRate: 0.7, speechVolume: 0.8, autoReadResponses: true,
                 microphoneUID: "fixture-microphone", integrations: ["fixture-integration"],
                 shortcuts: ["fixture.shortcut": "new-shortcut", "fixture.hostile-safety": "must-not-route"],
                 workerCount: 16, applicationPolicy: .full)
    }

    private static func routingCommands(_ mode: WorkMode, project: String?, count: Int?) -> [[String]] {
        var commands: [[String]] = count.map { [["prefs", "--set", "max_fanout", String($0)]] } ?? []
        commands += [
            ["roles", "set", "super", "claude/fixture@high", "--account", "fixture-team"],
            ["roles", "set", "worker", "codex/fixture@high", "--account", "fixture-codex", "--fallback-account", "fixture-reserve"],
            ["roles", "set", "research", "local/fixture"],
            ["roles", "set-task", "plan", "super"],
            ["roles", "set-task", "review", "super"],
            ["roles", "set-task", "implement", "worker"],
            ["roles", "set-task", "research", "research"],
            ["roles", "set-task", "trivial", "worker"]
        ].map { $0 + (project.map { [$0] } ?? []) }
        return commands
    }
}

/// Required injected effects use only a fresh private suite. Synthetic routing
/// keys record the applier's effects; they do not certify raw helper internals.
@MainActor private final class LoadoutApplyFixture {
    let suite: String
    let defaults: UserDefaults
    var commands: [[String]] = []
    var effectsCalled: [String] = []
    var notifications: [String] = []
    var failAt: Int?
    var failure = CommandemExec.Result(ok: false, output: "", stderr: "fixture failure", exitCode: 1)

    init() throws {
        suite = "LoadoutWorkerPolicyTests-" + UUID().uuidString
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
    }

    var domain: [String: Any] { defaults.persistentDomain(forName: suite) ?? [:] }

    func cleanup() { defaults.removePersistentDomain(forName: suite) }

    func seedProtectedPreferences() {
        for key in ["fixture.permission.codex.global", "commandem.chatAutonomy", PrivacyModePrefs.globalKey,
                    ThemePrefs.modeKey, ThemePrefs.accentKey, ThemePrefs.presetKey, ChatAppearancePrefs.colorKey,
                    StatusPalette.styleKey, ControlDensityPrefs.key, SpeechPlaybackPrefs.voiceKey, micDeviceUIDKey,
                    "fixture.shortcut", "fixture.hostile-safety"] {
            defaults.set("protected-original", forKey: key)
        }
        for key in ["commandem.chatAllowElevated", "commandem.chatAllowOverride", ChatAppearancePrefs.showThinkingKey,
                    "commandem.chatSuggestions", "commandem.chatSmartReplies", SpeechPlaybackPrefs.autoReadKey] {
            defaults.set(false, forKey: key)
        }
        defaults.set(0.1, forKey: SpeechPlaybackPrefs.rateKey)
        defaults.set(0.2, forKey: SpeechPlaybackPrefs.volumeKey)
        defaults.set(["protected-integration"], forKey: WorkModeStore.integrationGlobalKey)
    }

    func assertUntouched(_ before: [String: Any], expectCommands: Bool = false,
                         file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertTrue(NSDictionary(dictionary: before).isEqual(to: domain), file: file, line: line)
        if !expectCommands { XCTAssertTrue(commands.isEmpty, file: file, line: line) }
        XCTAssertTrue(effectsCalled.isEmpty, file: file, line: line)
        XCTAssertTrue(notifications.isEmpty, file: file, line: line)
    }

    var effects: WorkModeApplyEffects {
        WorkModeApplyEffects(
            execute: { [self] args in
                let index = commands.count
                commands.append(args)
                return index == failAt ? failure
                    : CommandemExec.Result(ok: true, output: "", stderr: "", exitCode: 0)
            },
            setAgent: { [self] value, project in
                effectsCalled.append("agent")
                defaults.set(value, forKey: "fixture.routing.agent." + (project ?? "global"))
            },
            setModel: { [self] value, agent, project in
                effectsCalled.append("model")
                defaults.set(value, forKey: "fixture.routing.model." + agent + "." + (project ?? "global"))
            },
            setEffort: { [self] value, agent, project in
                effectsCalled.append("effort")
                defaults.set(value, forKey: "fixture.routing.effort." + agent + "." + (project ?? "global"))
            },
            setMode: { [self] value, agent, project in
                effectsCalled.append("permission")
                defaults.set(value, forKey: "fixture.permission." + agent + "." + (project ?? "global"))
            },
            setAccount: { [self] value, agent, project in
                effectsCalled.append("account")
                defaults.set(value, forKey: "fixture.routing.account." + agent + "." + (project ?? "global"))
                notifications.append("account:" + agent)
            },
            setPrivacy: { [self] value, project in
                effectsCalled.append("privacy")
                defaults.set(value.rawValue, forKey: project.map(PrivacyModePrefs.projectKey) ?? PrivacyModePrefs.globalKey)
                notifications.append("privacy:" + value.rawValue)
            },
            applyTheme: { [self] preset in
                effectsCalled.append("theme")
                defaults.set(preset.mode.rawValue, forKey: ThemePrefs.modeKey)
                defaults.set(preset.accent.rawValue, forKey: ThemePrefs.accentKey)
                defaults.set(preset.bubble, forKey: ChatAppearancePrefs.colorKey)
                defaults.set(preset.id, forKey: ThemePrefs.presetKey)
            },
            setPreference: { [self] value, key in
                effectsCalled.append("preference:" + key)
                defaults.set(value, forKey: key)
            },
            postChanged: { [self] id in
                effectsCalled.append("changed")
                notifications.append("changed:" + id)
            })
    }
}
