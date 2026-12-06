import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

// ISOLATION: several tests here write per-project AND global
// ChatModelPrefs/ChatEffortPrefs/ChatModePrefs keys, none of which take an
// injectable `defaults` parameter -- redirected through TestPrefsOverride
// into a per-test isolated suite instead of racing other `swift test`
// processes on the real, shared UserDefaults.standard domain.
final class ChatProviderModelsTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-chat-provider-models-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    @MainActor func testCatalogOverlayOrdersHidesAliasesAndAddsCustomModels() {
        var config = AgentModelCatalogConfig()
        config.agentOrder = ["local", "codex"]
        config.hiddenAgents = ["gemini"]
        var codex = AgentModelCatalogConfig.Provider()
        codex.customModels = ["private-model"]
        codex.modelOrder = ["private-model", "gpt-visible"]
        codex.hiddenModels = ["gpt-hidden"]
        codex.aliases = ["private-model": "My API model"]
        config.providers["codex"] = codex
        let raw = AgentModelPreferences.encode(config)

        XCTAssertEqual(Array(AgentModelPreferences.orderedAgents(raw: raw).prefix(2)), ["local", "codex"])
        XCTAssertFalse(AgentModelPreferences.visibleAgents(raw: raw).contains("gemini"))
        XCTAssertEqual(AgentModelPreferences.models(agent: "codex",
                                                     base: ["gpt-visible", "gpt-hidden"],
                                                     raw: raw),
                       ["default", "private-model", "gpt-visible"])
        XCTAssertEqual(AgentModelPreferences.label(model: "private-model", agent: "codex",
                                                    fallback: "private-model", raw: raw),
                       "My API model")
    }

    @MainActor func testProviderDefaultsYieldToAndReturnAfterProjectOverride() {
        let project = "catalog-defaults-" + UUID().uuidString
        
        let modelKey = ChatModelPrefs.defaultKey + ".codex"
        let effortKey = ChatEffortPrefs.defaultKey + ".codex"
        let modeKey = ChatModePrefs.defaultKey + ".codex"
        let saved = [modelKey: defaults.object(forKey: modelKey),
                     effortKey: defaults.object(forKey: effortKey),
                     modeKey: defaults.object(forKey: modeKey)]
        defer {
            ChatModelPrefs.clearModel(for: project, agent: "codex")
            ChatEffortPrefs.clearEffort(for: project, agent: "codex")
            ChatModePrefs.clearMode(for: project, agent: "codex")
            for (key, value) in saved {
                if let value { defaults.set(value, forKey: key) }
                else { defaults.removeObject(forKey: key) }
            }
        }
        ChatModelPrefs.setGlobalModel("gpt-global", for: "codex")
        ChatEffortPrefs.setGlobalEffort("high", for: "codex")
        ChatModePrefs.setGlobalMode("plan", for: "codex")
        XCTAssertEqual(ChatModelPrefs.model(for: project, agent: "codex"), "gpt-global")
        XCTAssertEqual(ChatEffortPrefs.effort(for: project, agent: "codex"), "high")
        XCTAssertEqual(ChatModePrefs.mode(for: project, agent: "codex"), "plan")

        ChatModelPrefs.setModel("gpt-project", for: project, agent: "codex")
        ChatEffortPrefs.setEffort("low", for: project, agent: "codex")
        ChatModePrefs.setMode("acceptEdits", for: project, agent: "codex")
        XCTAssertEqual(ChatModelPrefs.model(for: project, agent: "codex"), "gpt-project")
        XCTAssertEqual(ChatEffortPrefs.effort(for: project, agent: "codex"), "low")
        XCTAssertEqual(ChatModePrefs.mode(for: project, agent: "codex"), "acceptEdits")

        ChatModelPrefs.clearModel(for: project, agent: "codex")
        ChatEffortPrefs.clearEffort(for: project, agent: "codex")
        ChatModePrefs.clearMode(for: project, agent: "codex")
        XCTAssertEqual(ChatModelPrefs.model(for: project, agent: "codex"), "gpt-global")
        XCTAssertEqual(ChatEffortPrefs.effort(for: project, agent: "codex"), "high")
        XCTAssertEqual(ChatModePrefs.mode(for: project, agent: "codex"), "plan")
    }

    @MainActor func testAntigravityNativeControlsAndResume() {
        XCTAssertTrue(ChatAgentPrefs.all.contains("antigravity"))
        XCTAssertEqual(ChatModePrefs.modes(for: "antigravity"), ["default", "acceptEdits", "plan", "bypassPermissions"])
        XCTAssertEqual(ChatModePrefs.modes(for: "gemini"), ["plan", "default", "acceptEdits", "bypassPermissions"])
        XCTAssertEqual(ChatModePrefs.effective("auto", agent: "gemini"), "default")
        XCTAssertEqual(ChatModePrefs.providerDescription("default", agent: "gemini"), "Gemini decides which edits and commands to ask about")
        XCTAssertEqual(ChatModePrefs.modes(for: "local"), ["plan", "default", "acceptEdits", "bypassPermissions"])
        XCTAssertEqual(ChatModePrefs.effective("auto", agent: "local"), "default")
        XCTAssertEqual(ChatModePrefs.providerDescription("default", agent: "local"), "project reads are confined; edits and commands ask")
        XCTAssertEqual(ChatModePrefs.providerLabel("bypassPermissions", agent: "antigravity"), "Full access")
        XCTAssertTrue(ChatModePrefs.providerDescription("bypassPermissions", agent: "antigravity").contains("every tool"))
        XCTAssertEqual(ChatEffortPrefs.all(for: "antigravity"), ["default", "low", "medium", "high"])
        let args = CommandemChat.launchArguments(project: "test", mode: "bypassPermissions", resume: "agy-thread",
                                                 fork: false, model: "custom-agy", effort: "high", agent: "antigravity")
        XCTAssertEqual(args, ["chat", "--agent", "antigravity", "--mode", "bypassPermissions", "--model", "custom-agy",
                              "--effort", "high", "--resume", "agy-thread", "test"])
        XCTAssertNil(CommandemChat.launchAutonomy(agent: "antigravity", configured: "full"))
        let project = "agy-resume-" + UUID().uuidString
        defer { ChatLiveSessionPrefs.clear(for: project, agent: "antigravity") }
        ChatLiveSessionPrefs.set("agy-thread", for: project, agent: "antigravity")
        XCTAssertEqual(CommandemChat.resumeID(agent: "antigravity", pick: .auto, project: project), "agy-thread")
        XCTAssertNil(CommandemChat.resumeID(agent: "antigravity", pick: .fresh, project: project))
        XCTAssertEqual(CommandemChat.resumeID(agent: "antigravity", pick: .providerResume("gemini", "foreign"), project: project), "agy-thread")
        XCTAssertEqual(ChatProviderModels.models(for: "antigravity", selected: "custom-agy"), ["default", "custom-agy"])
    }

    // Antigravity starts in Full access when nothing is stored (owner decision
    // 2026-11-18, 9bb126682: Full auto is the default for every agent). What must
    // stay true is isolation: a mode chosen for another provider never carries
    // over to Antigravity, and an explicit Antigravity choice is its own.
    @MainActor func testAntigravityModeIsItsOwnAndNeverInheritedFromAnotherProvider() {
        let key = "agy-mode-" + UUID().uuidString
        defer {
            for stored in defaults.dictionaryRepresentation().keys where stored.contains(key) {
                defaults.removeObject(forKey: stored)
            }
        }
        // Unset: Antigravity's own default (Accept edits in the beta; Full
        // access is off), whatever Claude has.
        XCTAssertEqual(ChatModePrefs.mode(for: key, agent: "antigravity"), "acceptEdits")
        ChatModePrefs.setMode("plan", for: key, agent: "claude")
        XCTAssertEqual(ChatModePrefs.mode(for: key, agent: "claude"), "plan")
        XCTAssertEqual(ChatModePrefs.mode(for: key, agent: "antigravity"), "acceptEdits",
                       "a Claude choice must not carry over to Antigravity")
        // An explicit Antigravity choice sticks, including Default, and leaves Claude alone.
        ChatModePrefs.setMode("default", for: key, agent: "antigravity")
        XCTAssertEqual(ChatModePrefs.mode(for: key, agent: "antigravity"), "default")
        XCTAssertEqual(ChatModePrefs.mode(for: key, agent: "claude"), "plan")
        ChatModePrefs.setMode("bypassPermissions", for: key, agent: "antigravity")
        XCTAssertEqual(ChatModePrefs.mode(for: key, agent: "antigravity"), "acceptEdits")
        XCTAssertEqual(ChatModePrefs.mode(for: key, agent: "claude"), "plan")
    }

    @MainActor func testSwitchingProviderRestoresItsOwnMode() {
        let project = "provider-mode-" + UUID().uuidString
        defer {
            for stored in defaults.dictionaryRepresentation().keys where stored.contains(project) {
                defaults.removeObject(forKey: stored)
            }
        }
        let state = ProjectViewState(project: project)
        state.chatMode = "plan"
        // Antigravity has not been chosen yet: it starts in its own default
        // (Accept edits in the beta), not in Claude's Plan.
        state.chatAgent = "antigravity"
        XCTAssertEqual(state.chatMode, "acceptEdits")
        state.chatMode = "default"
        // Claude gets its own mode back, then Antigravity gets its own.
        state.chatAgent = "claude"
        XCTAssertEqual(state.chatMode, "plan")
        state.chatAgent = "antigravity"
        XCTAssertEqual(state.chatMode, "default")
    }

    func testVendorEffortCatalog() {
        let data = Data(#"{"models":[{"slug":"test-model","supported_reasoning_levels":[{"effort":"low"},{"effort":"ultra"}]}]}"#.utf8)
        XCTAssertEqual(ChatProviderModels.decodeEfforts(data)["test-model"], ["low", "ultra"])
    }

    func testCatalogExcludesHiddenModelsAndDeduplicates() {
        let data = Data(#"{"models":[{"slug":"visible","visibility":"list"},{"slug":"internal","visibility":"hide"},{"slug":"visible","visibility":"list"}]}"#.utf8)
        XCTAssertEqual(ChatProviderModels.decode(data), ["visible"])
        XCTAssertEqual(ChatProviderModels.decode(Data("invalid".utf8)), [])
    }

    func testWireDecodeReadsTheGoContract() {
        // The CLI's `model --agent codex --json` shape (phase 395.4): the
        // desktop refresh consumes this, so pin it here next to the vendor
        // cache decoder.
        let data = Data(#"{"agent":"codex","models":["gpt-6-astra","gpt-5.5"],"fetched_at":"2026-09-12T00:00:00Z"}"#.utf8)
        XCTAssertEqual(ChatProviderModels.decodeWire(data), ["gpt-6-astra", "gpt-5.5"])
        XCTAssertNil(ChatProviderModels.decodeWire(Data("invalid".utf8)),
                     "a failed refresh must keep the current list, not blank it")
    }

    func testLocalWirePreservesHonestEvidenceStates() throws {
        let data = Data(#"{"agent":"local","server":"http://localhost:11434/v1","state":"ready","models":["safe","chat"],"evidence":[{"model":"safe","tier":"high","tier_source":"measured","grade_class":"tool-grade","grade_score":13,"grade_total":13,"conformance":"safe","use":"tools"},{"model":"chat","tier":"medium","tier_source":"measured","grade_class":"chat-grade","grade_score":8,"grade_total":13,"conformance":"unmeasured","use":"chat_only"}]}"#.utf8)
        let catalog = try XCTUnwrap(ChatProviderModels.decodeLocalWire(data))
        XCTAssertEqual(catalog.models, ["safe", "chat"])
        XCTAssertEqual(catalog.statusText, "Server reachable · 2 downloaded models")
        XCTAssertEqual(catalog.evidence[0].badge, "High · tools verified")
        XCTAssertEqual(catalog.evidence[1].badge, "Medium · chat only")

        let unreachable = try XCTUnwrap(ChatProviderModels.decodeLocalWire(Data(
            #"{"agent":"local","state":"unreachable","models":[],"evidence":[]}"#.utf8)))
        XCTAssertTrue(unreachable.statusText.contains("unreachable"))
        XCTAssertNil(ChatProviderModels.decodeLocalWire(Data("invalid".utf8)))
    }

    func testUnmeasuredLocalModelDoesNotClaimAConformancePass() throws {
        let data = Data(#"{"agent":"local","state":"ready","models":["mystery"],"evidence":[{"model":"mystery","tier":"low","tier_source":"inferred","conformance":"unmeasured","use":"unmeasured"}]}"#.utf8)
        let evidence = try XCTUnwrap(ChatProviderModels.decodeLocalWire(data)?.evidence.first)
        XCTAssertEqual(evidence.badge, "Low inferred · not graded")
        XCTAssertNotEqual(evidence.use, "tools")
    }

    @MainActor func testProviderDefaultsAndStoredModelSurviveMissingCatalog() {
        XCTAssertEqual(ChatProviderModels.label("default", agent: "codex"), "Codex's default")
        XCTAssertTrue(ChatProviderModels.models(for: "codex", selected: "custom-model").contains("custom-model"))
        XCTAssertFalse(ChatProviderModels.models(for: "codex").contains("opus"))
    }

    @MainActor func testSwitchingAgentRestoresItsOwnModel() {
        let project = "provider-test-" + UUID().uuidString
        defer {
            for key in defaults.dictionaryRepresentation().keys where key.contains(project) {
                defaults.removeObject(forKey: key)
            }
        }
        ChatAgentPrefs.setAgent("claude", for: project)
        let state = ProjectViewState(project: project)
        state.chatModel = "sonnet"
        state.chatAgent = "codex"
        XCTAssertNotEqual(state.chatModel, "sonnet")
        state.chatModel = "test-codex-model"
        state.chatAgent = "claude"
        XCTAssertEqual(state.chatModel, "sonnet")
        state.chatAgent = "codex"
        XCTAssertEqual(state.chatModel, "test-codex-model")
        XCTAssertEqual(ProjectViewState(project: project).chatModel, "test-codex-model")
    }

    // 395.1 updated this contract: codex now forwards its OWN reasoning-effort
    // vocabulary (the provider-isolated pref supplies it), while Claude-only
    // tiers still never leak. The original pin ("codex never carries effort")
    // used "high" -- ambiguous, since both vocabularies contain it -- so this
    // pins each direction with an unambiguous value.
    @MainActor func testCodexLaunchForwardsOwnEffortNeverClaudeTiers() {
        let codexValue = CommandemChat.launchArguments(project: "test", mode: "plan", resume: "thread-1",
                                                       fork: false, model: "test-model", effort: "minimal", agent: "codex")
        XCTAssertEqual(codexValue, ["chat", "--agent", "codex", "--mode", "plan", "--model", "test-model",
                                    "--effort", "minimal", "--resume", "thread-1", "test"])
        let claudeTier = CommandemChat.launchArguments(project: "test", mode: "plan", resume: "thread-1",
                                                       fork: false, model: "test-model", effort: "invalid", agent: "codex")
        XCTAssertEqual(claudeTier, ["chat", "--agent", "codex", "--mode", "plan", "--model", "test-model",
                                    "--resume", "thread-1", "test"])
    }

    @MainActor func testCodexReceivesConfiguredAutonomy() {
        XCTAssertEqual(CommandemChat.launchAutonomy(agent: "codex", configured: nil), "full")
        XCTAssertEqual(CommandemChat.launchAutonomy(agent: "codex", configured: "standard"), "standard")
        XCTAssertEqual(CommandemChat.launchAutonomy(agent: "codex", configured: "guarded-web"), "guarded-web")
        XCTAssertEqual(CommandemChat.launchAutonomy(agent: "gemini", configured: "full"), "full")
        XCTAssertEqual(CommandemChat.launchAutonomy(agent: "local", configured: "guarded-web"), "guarded-web")
        XCTAssertNil(CommandemChat.launchAutonomy(agent: "antigravity", configured: "full"))
    }

    @MainActor func testProviderResumeRecordsAndExplicitRouting() {
        let project = "resume-provider-" + UUID().uuidString
        defer {
            ChatLiveSessionPrefs.clear(for: project)
            ChatLiveSessionPrefs.clear(for: project, agent: "codex")
        }
        ChatLiveSessionPrefs.set("claude-thread", for: project)
        XCTAssertNil(CommandemChat.resumeID(agent: "codex", pick: .auto, project: project))
        ChatLiveSessionPrefs.set("codex-thread", for: project, agent: "codex")
        XCTAssertEqual(CommandemChat.resumeID(agent: "codex", pick: .auto, project: project), "codex-thread")
        XCTAssertEqual(CommandemChat.resumeID(agent: "claude", pick: .auto, project: project), "claude-thread")
        XCTAssertNil(CommandemChat.resumeID(agent: "codex", pick: .auto, project: project + "-other"))
        XCTAssertNil(CommandemChat.resumeID(agent: "codex", pick: .fresh, project: project))
        XCTAssertEqual(CommandemChat.resumeID(agent: "codex", pick: .resume("claude-history-id"), project: project), "codex-thread")
        ChatLiveSessionPrefs.clear(for: project, agent: "codex")
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: project), "claude-thread")
        let args = CommandemChat.launchArguments(project: project, mode: "plan", resume: nil,
                                                fork: false, model: "", effort: "", agent: "claude")
        XCTAssertEqual(Array(args.prefix(3)), ["chat", "--agent", "claude"])
    }

    @MainActor func testProviderPickerFitsComposerWidth() {
        let host = NSHostingView(rootView: ChatProviderPicker(agent: .constant("codex"), model: .constant("default")))
        host.frame = NSRect(x: 0, y: 0, width: 520, height: 48)
        host.layoutSubtreeIfNeeded()
        XCTAssertLessThanOrEqual(host.fittingSize.width, 520)
        XCTAssertLessThanOrEqual(host.fittingSize.height, 80)
    }

    @MainActor func testAntigravityPickerFitsComposer() {
        let host = NSHostingView(rootView: ChatProviderPicker(agent: .constant("antigravity"), model: .constant("default"), effort: .constant("high")))
        host.frame = NSRect(x: 0, y: 0, width: 520, height: 80)
        host.layoutSubtreeIfNeeded()
        XCTAssertLessThanOrEqual(host.fittingSize.width, 520)
        XCTAssertLessThanOrEqual(host.fittingSize.height, 80)
        let mode = NSHostingView(rootView: ModeMenu(mode: .constant("bypassPermissions"), agent: "antigravity"))
        mode.layoutSubtreeIfNeeded()
        XCTAssertLessThan(mode.fittingSize.width, 300)
    }

    @MainActor func testAdapterCapabilitiesControlMenuStateWithoutLosingLegacyClaude() {
        let chat = CommandemChat()
        XCTAssertTrue(chat.supportsAction("images", agent: "claude"))
        XCTAssertFalse(chat.supportsAction("images", agent: "codex"))
        chat.handle(Data(#"{"event":"hello","provider":"codex","capabilities":["interrupt"]}"#.utf8))
        let state = ComposerChatState(chat)
        XCTAssertTrue(state.supports("interrupt", agent: "codex"))
        for action in ["images", "compact", "fork", "approvals"] {
            XCTAssertFalse(chat.supportsAction(action, agent: "codex"))
            XCTAssertFalse(state.supports(action, agent: "codex"))
        }
        // An older backend hello must clear the previous advertised contract.
        chat.handle(Data(#"{"event":"hello"}"#.utf8))
        XCTAssertNil(chat.adapterCapabilities)
        XCTAssertTrue(chat.supportsAction("images", agent: "claude"))
        XCTAssertFalse(chat.supportsAction("images", agent: "codex"))
    }

    func testTranscriptProviderChangesInvalidateCachedHeader() {
        let message = CommandemChat.ChatMessage(role: "assistant", text: "Hello")
        var style = TranscriptDoc.Style(bodySize: 13, designName: "System", agentName: "Claude")
        let claude = TranscriptDoc.fragment(message, style: style).string
        style.agentName = "Codex"
        let codex = TranscriptDoc.fragment(message, style: style).string
        XCTAssertTrue(claude.contains("Claude"))
        XCTAssertTrue(codex.contains("Codex"))
        XCTAssertFalse(codex.contains("Claude"))
    }
}
