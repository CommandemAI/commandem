import XCTest
import SwiftUI
@testable import CommandemMenuBar

final class WorkModesTests: XCTestCase {
    func testPrivacyPreflightCompactLabelAndBlockedState() {
        let status = PrivacyPreflight(
            classification: "confidential", account: "research",
            posture: "attested_no_training", decision: "block",
            reason: "fixture")
        XCTAssertEqual(status.compactLabel,
                       "Confidential · Research · Attested No Training")
        XCTAssertEqual(status.toolbarLabel, "Privacy: Blocked")
        XCTAssertFalse(status.allowsLaunch)

        let allowed = PrivacyPreflight(
            classification: "internal", account: "research",
            posture: "unknown", decision: "allow", reason: "fixture")
        XCTAssertEqual(allowed.toolbarLabel, "Internal",
                       "an unresolved posture is omitted, not shown as a false resolved-looking pair")
    }

    func testPrivacyPreflightCombinesDataUseAndRetentionCapability() {
        let unsupported = PrivacyPreflight(
            classification: "internal", account: "default",
            posture: "unknown", decision: "allow", reason: "policy allows",
            retentionLevel: "unsupported",
            retentionReason: "no verified ephemeral conversation",
            unknowns: ["provider_ephemeral_retention_unverified"],
            modeDecisions: ["standard": "allow", "incognito": "allow", "strict": "block"])
        XCTAssertTrue(unsupported.allows(.standard))
        XCTAssertFalse(unsupported.allows(.incognito))
        XCTAssertFalse(unsupported.allows(.strict))
        XCTAssertEqual(unsupported.toolbarLabel(for: .incognito), "Privacy: Blocked")
        XCTAssertTrue(unsupported.explanation(for: .incognito).contains("no verified ephemeral conversation"))

        let supported = PrivacyPreflight(
            classification: "internal", account: "default",
            posture: "attested_no_training", decision: "allow", reason: "policy allows",
            retentionLevel: "supported", retentionReason: "verified purge",
            modeDecisions: ["standard": "allow", "incognito": "allow", "strict": "allow"])
        XCTAssertTrue(supported.allows(.strict))
        XCTAssertEqual(supported.toolbarLabel(for: .strict), "Internal · Attested No Training")

        let blockedStrict = PrivacyPreflight(
            classification: "internal", account: "default",
            posture: "training_eligible", decision: "block",
            reason: "Strict Privacy requires a no-training Profile",
            retentionLevel: "supported", retentionReason: "verified purge",
            modeDecisions: ["standard": "allow", "incognito": "allow", "strict": "block"])
        XCTAssertTrue(blockedStrict.allows(.standard),
                      "a blocked Strict selection must not trap the user outside Standard")
        XCTAssertFalse(blockedStrict.allows(.strict))
    }

    func testBuiltInLoadoutsAreCompleteAndUnique() {
        let modes = WorkModeStore.builtIns
        XCTAssertEqual(Set(modes.map(\.id)).count, modes.count)
        XCTAssertEqual(Set(modes.map(\.name)).count, modes.count)
        XCTAssertTrue(modes.allSatisfy { $0.builtIn && !$0.agent.isEmpty && !$0.permissionMode.isEmpty })
        XCTAssertTrue(modes.contains { $0.id == "deep-research" && $0.taskRoles["research"] == "research" })
        XCTAssertTrue(modes.contains { $0.id == "fast-coding" && $0.roleBindings["worker"]?.hasPrefix("codex@") == true })
        XCTAssertTrue(modes.contains { $0.id == "private-local" && $0.persona == "regulated" })
        // Loadouts the built-in squadron templates reference by id.
        for id in ["squad-leader", "builder-sonnet", "builder-codex", "reviewer-codex", "reviewer-gemini",
                   "checker-haiku", "business-analyst", "business-writer"] {
            XCTAssertTrue(modes.contains { $0.id == id && $0.integrations.isEmpty }, id)
        }
    }

    func testOlderLoadoutJSONGetsSafeDefaults() throws {
        let data = Data(#"{"id":"old","name":"Older","agent":"codex"}"#.utf8)
        let mode = try JSONDecoder().decode(WorkMode.self, from: data)
        XCTAssertEqual(mode.model, "default")
        XCTAssertEqual(mode.account, "default")
        XCTAssertEqual(mode.providerAccounts, [:])
        XCTAssertEqual(mode.providerFallbackAccounts, [:])
        XCTAssertEqual(mode.permissionMode, "default")
        XCTAssertEqual(mode.persona, "balanced")
        XCTAssertTrue(mode.showThinking)
        XCTAssertFalse(mode.autoReadResponses)
        XCTAssertEqual(mode.privacyMode, .standard)
        XCTAssertEqual(mode.integrations, [])
        XCTAssertEqual(mode.shortcuts, [:])
    }

    func testCustomLoadoutRoundTripsWithoutBecomingBuiltIn() throws {
        let name = "WorkModesTests-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        var custom = WorkMode(name: "Docs", builtIn: true, agent: "claude",
                              model: "sonnet", integrations: ["notion"],
                              shortcuts: ["commandem.kb.command.help": "cmd+h"])
        custom.account = "team"
        custom.providerAccounts = ["claude": "team", "codex": "work"]
        custom.providerFallbackAccounts = ["codex": "personal"]
        custom.autoReadResponses = true
        custom.privacyMode = .strict
        WorkModeStore.saveCustom([custom], defaults: defaults)
        let loaded = try XCTUnwrap(WorkModeStore.custom(defaults: defaults).first)
        XCTAssertFalse(loaded.builtIn)
        XCTAssertEqual(loaded.name, "Docs")
        XCTAssertEqual(loaded.account, "team")
        XCTAssertEqual(loaded.providerAccounts["codex"], "work")
        XCTAssertEqual(loaded.providerFallbackAccounts["codex"], "personal")
        XCTAssertTrue(loaded.autoReadResponses)
        XCTAssertEqual(loaded.privacyMode, .strict)
        XCTAssertEqual(loaded.integrations, ["notion"])
        XCTAssertEqual(loaded.shortcuts["commandem.kb.command.help"], "cmd+h")
    }

    func testPrivacyModePrecedenceAndProviderSupport() throws {
        let name = "PrivacyModePrefs-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        PrivacyModePrefs.set(.incognito, defaults: defaults)
        XCTAssertEqual(PrivacyModePrefs.effective(project: "P", paneKey: "pane", defaults: defaults), .incognito)
        PrivacyModePrefs.set(.strict, project: "P", defaults: defaults)
        XCTAssertEqual(PrivacyModePrefs.effective(project: "P", paneKey: "pane", defaults: defaults), .strict)
        PrivacyModePrefs.set(.standard, paneKey: "pane", defaults: defaults)
        XCTAssertEqual(PrivacyModePrefs.effective(project: "P", paneKey: "pane", defaults: defaults), .standard)
        XCTAssertTrue(PrivacyMode.strict.isSupported(agent: "claude"))
        XCTAssertFalse(PrivacyMode.incognito.isSupported(agent: "codex"))
    }

    func testLoadoutsResolveByProviderAndAccount() throws {
        let name = "WorkModeAccountLinks-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        WorkModeStore.saveCustom([
            WorkMode(name: "Work Codex", agent: "codex", account: "work",
                     providerFallbackAccounts: ["codex": "reserve"]),
            WorkMode(name: "Personal Codex", agent: "codex", account: "personal"),
            WorkMode(name: "Work Claude", agent: "claude", account: "work"),
            WorkMode(name: "Mixed", providerAccounts: ["codex": "work"])
        ], defaults: defaults)

        let linked = WorkModeStore.loadouts(provider: "codex", account: "work", defaults: defaults)
        XCTAssertEqual(linked.map(\.name), ["Work Codex", "Mixed"])
        XCTAssertEqual(WorkModeStore.loadouts(provider: "codex", account: "reserve", defaults: defaults).map(\.name), ["Work Codex"])
    }

    func testReplacingRemovedAccountReferencesPreservesOtherLoadouts() throws {
        let name = "WorkModeAccountReset-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        WorkModeStore.saveCustom([
            WorkMode(name: "Work Codex", agent: "codex", account: "work",
                     providerAccounts: ["codex": "work"],
                     providerFallbackAccounts: ["codex": "work"]),
            WorkMode(name: "Personal Codex", agent: "codex", account: "personal"),
            WorkMode(name: "Work Claude", agent: "claude", account: "work")
        ], defaults: defaults)

        XCTAssertEqual(WorkModeStore.replaceAccountReferences(
            provider: "codex", account: "work", defaults: defaults), 1)
        let saved = WorkModeStore.custom(defaults: defaults)
        XCTAssertEqual(saved.first(where: { $0.name == "Work Codex" })?.account, "default")
        XCTAssertEqual(saved.first(where: { $0.name == "Work Codex" })?.providerAccounts["codex"], "default")
        XCTAssertNil(saved.first(where: { $0.name == "Work Codex" })?.providerFallbackAccounts["codex"])
        XCTAssertEqual(saved.first(where: { $0.name == "Personal Codex" })?.account, "personal")
        XCTAssertEqual(saved.first(where: { $0.name == "Work Claude" })?.account, "work")
    }

    func testApplyPlanScopesRoleAndPersonaCommands() {
        let mode = WorkMode(name: "Review", providerAccounts: ["claude": "work", "codex": "team"],
                            providerFallbackAccounts: ["codex": "reserve"], roleBindings: [
            "super": "claude/opus@high", "worker": "codex/default@medium"
        ], taskRoles: ["review": "super"], persona: "oss")

        let global = WorkModeApplier.plan(mode, scope: .app, project: "")
        XCTAssertTrue(global.commands.contains(["roles", "set", "super", "claude/opus@high", "--account", "work"]))
        XCTAssertTrue(global.commands.contains(["roles", "set", "worker", "codex/default@medium", "--account", "team", "--fallback-account", "reserve"]))
        XCTAssertTrue(global.commands.contains(["roles", "set-task", "review", "super"]))
        XCTAssertTrue(global.commands.contains(["persona", "apply", "oss", "--yes"]))
        XCTAssertTrue(global.commands.contains(["prefs", "--set", "autonomy", "guarded"]))
        XCTAssertTrue(global.commands.contains(["prefs", "--set", "default_mode", "bypassPermissions"]))
        XCTAssertTrue(global.appliesAppPresentation)
        XCTAssertNil(global.warning)

        let project = WorkModeApplier.plan(mode, scope: .project, project: "Commandem")
        XCTAssertTrue(project.commands.contains(["roles", "set", "super", "claude/opus@high", "--account", "work", "Commandem"]))
        XCTAssertTrue(project.commands.contains(["roles", "set-task", "review", "super", "Commandem"]))
        XCTAssertFalse(project.commands.contains { $0.first == "persona" })
        XCTAssertFalse(project.appliesAppPresentation)
        XCTAssertNotNil(project.warning)
    }

    func testActiveLoadoutPrecedenceIsPaneThenProjectThenGlobal() throws {
        let name = "WorkModesActiveTests-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        defaults.set("global", forKey: WorkModeStore.activeGlobalKey)
        XCTAssertEqual(WorkModeStore.activeID(project: "P", paneKey: "P-secondary", defaults: defaults), "global")
        defaults.set("project", forKey: WorkModeStore.projectActiveKey("P"))
        XCTAssertEqual(WorkModeStore.activeID(project: "P", paneKey: "P-secondary", defaults: defaults), "project")
        defaults.set("pane", forKey: WorkModeStore.paneActiveKey("P-secondary"))
        XCTAssertEqual(WorkModeStore.activeID(project: "P", paneKey: "P-secondary", defaults: defaults), "pane")
    }

    @MainActor func testLoadoutSettingsLaysOutInASettingsPane() {
        let host = NSHostingView(rootView: WorkModesManagerView(
            projects: ["Commandem", "Pathem"], commandemPath: nil))
        host.frame = NSRect(x: 0, y: 0, width: 760, height: 700)
        host.layoutSubtreeIfNeeded()
        XCTAssertFalse(host.subviews.isEmpty)
        XCTAssertEqual(host.frame.size, NSSize(width: 760, height: 700))
    }
}
