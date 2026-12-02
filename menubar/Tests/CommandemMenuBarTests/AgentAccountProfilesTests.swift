import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class AgentAccountProfilesTests: XCTestCase {
    func testRemovalMessageNamesRoutingEffectsAndPreservedCredentials() {
        let message = ProviderAccountView.removalMessage(
            account: "work", isProviderDefault: true, loadoutCount: 2, projectCount: 1)
        XCTAssertTrue(message.contains("provider default will return"))
        XCTAssertTrue(message.contains("2 linked Loadouts"))
        XCTAssertTrue(message.contains("1 project override"))
        XCTAssertTrue(message.contains("credentials remain on disk"))
    }

    func testModelAndEffortCatalogsRemainAccountIsolated() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let shim = root.appendingPathComponent("commandem")
        try """
        #!/bin/sh
        case "$*" in
          *"--account second"*)
            printf '%s\n' '{"agent":"codex","account":"second","models":["second-model"],"efforts":{"second-model":["xhigh"]}}'
            ;;
          *)
            printf '%s\n' '{"agent":"codex","account":"first","models":["first-model"],"efforts":{"first-model":["low"]}}'
            ;;
        esac
        """.write(to: shim, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700],
                                              ofItemAtPath: shim.path)

        // refreshCodex fills static catalogs; put them back so later tests
        // (the composer menu inventory) do not see first-model / second-model.
        let savedCodex = ChatProviderModels.snapshotCodexForTesting()
        addTeardownBlock { @MainActor in ChatProviderModels.restoreCodexForTesting(savedCodex) }
        await ChatProviderModels.refreshCodex(commandemPath: shim.path,
                                              account: "first", force: true)
        await ChatProviderModels.refreshCodex(commandemPath: shim.path,
                                              account: "second", force: true)
        XCTAssertEqual(ChatProviderModels.codexModels(for: "first"), ["first-model"])
        XCTAssertEqual(ChatProviderModels.codexModels(for: "second"), ["second-model"])
        XCTAssertEqual(ChatProviderModels.efforts(
            for: "codex", model: "first-model", account: "first"), ["default", "low"])
        XCTAssertEqual(ChatProviderModels.efforts(
            for: "codex", model: "second-model", account: "second"), ["default", "xhigh"])
    }

    func testNamedAccountRoutesEveryProviderCommand() {
        XCTAssertEqual(
            ProviderAccountView.launchArguments("codex", account: "second"),
            ["model", "--agent", "codex", "--sign-in", "--embedded", "--account", "second"])
        XCTAssertEqual(
            ProviderAccountView.checkArguments("codex", account: "second"),
            ["model", "--agent", "codex", "--check-account", "--account", "second"])

        let args = CommandemChat.launchArguments(
            project: "Commandem", mode: "default", resume: "thread-2",
            fork: false, model: "", effort: "high", agent: "codex",
            account: "second")
        XCTAssertEqual(args, ["chat", "--agent", "codex", "--mode", "default",
                              "--account", "second", "--effort", "high",
                              "--resume", "thread-2", "Commandem"])

        for provider in ["claude", "gemini"] {
            XCTAssertEqual(
                ProviderAccountView.launchArguments(provider, account: "second"),
                ["model", "--agent", provider, "--sign-in", "--embedded", "--account", "second"])
            let providerArgs = CommandemChat.launchArguments(
                project: "Commandem", mode: "default", resume: "thread-2",
                fork: false, model: "", effort: "default", agent: provider,
                account: "second")
            XCTAssertTrue(providerArgs.contains("--account"))
            XCTAssertEqual(providerArgs[providerArgs.firstIndex(of: "--account")! + 1], "second")
        }
    }

    func testPrivacyPostureDecodesEvidenceAndAttestation() throws {
        let account = try JSONDecoder().decode(
            AgentAccountProfiles.Account.self,
            from: Data(#"{"name":"work","managed":true,"product_family":"consumer","attestation":"attested_no_training","data_use":{"status":"attested_no_training","reason":"current_account_attestation","registry_revision":"2026-09-23.2","expires_at":"2026-12-22T00:00:00Z","attested_at":"2026-09-23T00:00:00Z","valid_until":"2026-10-23T00:00:00Z","evidence":[{"source_url":"https://example.test/policy","source_revision":"rev-1","observed_fact":"Account control exists."}],"retention_caveats":["Safety review remains separate."],"settings_url":"https://example.test/settings"}}"#.utf8))
        XCTAssertEqual(account.productFamily, "consumer")
        XCTAssertEqual(account.attestation, "attested_no_training")
        XCTAssertEqual(account.dataUse.status, "attested_no_training")
        XCTAssertEqual(account.dataUse.registryRevision, "2026-09-23.2")
        XCTAssertEqual(account.dataUse.evidence.first?.sourceRevision, "rev-1")
        XCTAssertEqual(account.dataUse.retentionCaveats, ["Safety review remains separate."])
    }

    func testPrivacyUpdateArgumentsAreExplicitAndBounded() {
        XCTAssertEqual(
            AgentAccountProfiles.privacyArguments(
                provider: "codex", account: "work", productFamily: "consumer",
                attestation: "no_training", validityDays: 30),
            ["account", "--agent", "codex", "privacy", "work",
             "--product-family", "consumer", "--attestation", "no_training",
             "--valid-for", "720h", "--json"])
        XCTAssertTrue(AgentAccountProfiles.permitsAttestation(
            provider: "codex", productFamily: "consumer"))
        XCTAssertFalse(AgentAccountProfiles.permitsAttestation(
            provider: "gemini", productFamily: "unpaid_api"))
    }

    func testDefaultAccountPreservesExistingCommandContract() {
        XCTAssertFalse(ProviderAccountView.launchArguments("codex").contains("--account"))
        XCTAssertFalse(CommandemChat.launchArguments(
            project: "Commandem", mode: "default", resume: nil,
            fork: false, model: "", effort: "", agent: "codex")
            .contains("--account"))
    }

    func testAccountNamespacesSessionAndPickState() {
        let project = "codex-account-pref-" + UUID().uuidString
        let second = AgentAccountPrefs.sessionPreferenceKey(
            project, agent: "codex", account: "second")
        // ISOLATION: AgentAccountPrefs/ChatPickPrefs/ChatLiveSessionPrefs have
        // no injectable `defaults` parameter -- routed through
        // TestPrefsOverride into an isolated suite instead of racing other
        // `swift test` processes on the real, shared UserDefaults.standard
        // domain.
        let isolationSuite = "commandem-agent-account-namespace-test-\(UUID().uuidString)"
        let isolatedDefaults = ScratchDefaults(suiteName: isolationSuite)!
        TestPrefsOverride.active = isolatedDefaults
        defer {
            TestPrefsOverride.active = nil
            isolatedDefaults.removePersistentDomain(forName: isolationSuite)
        }

        XCTAssertEqual(AgentAccountPrefs.sessionPreferenceKey(
            project, agent: "codex", account: "default"), project)
        XCTAssertNotEqual(second, project)
        ChatPickPrefs.setPick(.providerResume("codex", "second-thread"),
                              for: second, agent: "codex")
        ChatLiveSessionPrefs.set("default-thread", for: project, agent: "codex",
                                 preferenceKey: project)
        ChatLiveSessionPrefs.set("second-thread", for: project, agent: "codex",
                                 preferenceKey: second)
        XCTAssertEqual(ChatPickPrefs.pick(for: second, agent: "codex"),
                       .providerResume("codex", "second-thread"))
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: project, agent: "codex",
                                               preferenceKey: project), "default-thread")
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: project, agent: "codex",
                                               preferenceKey: second), "second-thread")
    }

    func testAccountPreferenceSupportsGlobalAndPaneOverride() {
        let project = "codex-account-scope-" + UUID().uuidString
        let pane = project + "\u{1}secondary"
        let oldGlobal = AgentAccountPrefs.global(agent: "codex")
        defer {
            AgentAccountPrefs.setGlobal(oldGlobal, agent: "codex")
            AgentAccountPrefs.clear(agent: "codex", for: project)
            AgentAccountPrefs.clear(agent: "codex", for: project, preferenceKey: pane)
        }
        AgentAccountPrefs.setGlobal("work", agent: "codex")
        XCTAssertEqual(AgentAccountPrefs.account(agent: "codex", for: project, preferenceKey: pane), "work")
        AgentAccountPrefs.set("project-account", agent: "codex", for: project)
        XCTAssertEqual(AgentAccountPrefs.account(agent: "codex", for: project, preferenceKey: pane), "project-account")
        AgentAccountPrefs.set("personal", agent: "codex", for: project, preferenceKey: pane)
        XCTAssertEqual(AgentAccountPrefs.account(agent: "codex", for: project, preferenceKey: pane), "personal")
        AgentAccountPrefs.clear(agent: "codex", for: project, preferenceKey: pane)
        XCTAssertEqual(AgentAccountPrefs.account(agent: "codex", for: project, preferenceKey: pane), "project-account")
        AgentAccountPrefs.clear(agent: "codex", for: project)
        XCTAssertEqual(AgentAccountPrefs.account(agent: "codex", for: project, preferenceKey: pane), "work")
    }

    func testRemovingProfileClearsGlobalProjectAndPaneReferences() {
        let project = "codex-account-remove-" + UUID().uuidString
        let pane = project + "\u{1}secondary"
        let oldGlobal = AgentAccountPrefs.global(agent: "codex")
        defer {
            AgentAccountPrefs.setGlobal(oldGlobal, agent: "codex")
            AgentAccountPrefs.clear(agent: "codex", for: project)
            AgentAccountPrefs.clear(agent: "codex", for: project, preferenceKey: pane)
        }
        AgentAccountPrefs.setGlobal("retired", agent: "codex")
        AgentAccountPrefs.set("retired", agent: "codex", for: project)
        AgentAccountPrefs.set("retired", agent: "codex", for: project, preferenceKey: pane)
        AgentAccountPrefs.removeReferences(to: "retired", agent: "codex")
        XCTAssertEqual(AgentAccountPrefs.global(agent: "codex"), "default")
        XCTAssertFalse(AgentAccountPrefs.hasOverride(agent: "codex", for: project))
        XCTAssertFalse(AgentAccountPrefs.hasOverride(agent: "codex", for: project, preferenceKey: pane))
        XCTAssertEqual(AgentAccountPrefs.account(agent: "codex", for: project, preferenceKey: pane), "default")
    }

    func testSessionCacheSeparatesProviderAccounts() {
        let first = CommandemSessions.cacheKey(
            commandemPath: "/cli", project: "p", agent: "codex", account: "default")
        let second = CommandemSessions.cacheKey(
            commandemPath: "/cli", project: "p", agent: "codex", account: "second")
        XCTAssertNotEqual(first, second)
    }

    func testProvidersKeepIndependentDefaultsAndSessionNamespaces() {
        let project = "agent-account-isolation-" + UUID().uuidString
        defer {
            for agent in ["claude", "codex", "gemini"] {
                AgentAccountPrefs.clear(agent: agent, for: project)
            }
        }
        AgentAccountPrefs.set("max", agent: "claude", for: project)
        AgentAccountPrefs.set("pro", agent: "codex", for: project)
        AgentAccountPrefs.set("google", agent: "gemini", for: project)
        XCTAssertEqual(AgentAccountPrefs.account(agent: "claude", for: project), "max")
        XCTAssertEqual(AgentAccountPrefs.account(agent: "codex", for: project), "pro")
        XCTAssertEqual(AgentAccountPrefs.account(agent: "gemini", for: project), "google")
        XCTAssertNotEqual(
            AgentAccountPrefs.sessionPreferenceKey(project, agent: "claude", account: "second"),
            AgentAccountPrefs.sessionPreferenceKey(project, agent: "gemini", account: "second"))
        XCTAssertTrue(AgentAccountProfiles.supports("antigravity"))
    }

    func testSelectingDefaultRetiresLegacyCodexGlobal() {
        // ISOLATION: both keys are GLOBAL with no injectable `defaults`
        // parameter -- routed through TestPrefsOverride into an isolated
        // suite instead of racing other `swift test` processes on the real,
        // shared UserDefaults.standard domain.
        let suiteName = "commandem-agent-account-legacy-codex-test-\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suiteName)
        }
        let legacy = "commandem.codexAccount.default"
        let generic = "commandem.agentAccount.codex.default"
        defaults.set("old-account", forKey: legacy)
        defaults.removeObject(forKey: generic)
        XCTAssertEqual(AgentAccountPrefs.global(agent: "codex"), "old-account")
        AgentAccountPrefs.setGlobal("default", agent: "codex")
        XCTAssertEqual(AgentAccountPrefs.global(agent: "codex"), "default")
        XCTAssertNil(defaults.object(forKey: legacy))
    }

    func testCopilotHasNamedAccountProfiles() {
        XCTAssertTrue(AgentAccountProfiles.supports("acp:copilot"))
        XCTAssertTrue(AgentAccountPrefs.supports("acp:copilot"))
        XCTAssertFalse(AgentAccountProfiles.supports("acp:unconfigured"))
    }

    func testAccountProfileHubLaysOutWithLoadoutAccess() {
        let host = NSHostingView(rootView: ProviderAccountView(
            provider: "codex", account: "default",
            projects: ["Commandem", "Pathem"], commandemPath: nil))
        host.frame = NSRect(x: 0, y: 0, width: 600, height: 760)
        host.layoutSubtreeIfNeeded()
        XCTAssertFalse(host.subviews.isEmpty)
        XCTAssertEqual(host.frame.size, NSSize(width: 600, height: 760))
    }
}
