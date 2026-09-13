import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

final class ChatProviderModelsTests: XCTestCase {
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

    @MainActor func testProviderDefaultsAndStoredModelSurviveMissingCatalog() {
        XCTAssertEqual(ChatProviderModels.label("default", agent: "codex"), "Codex's default")
        XCTAssertTrue(ChatProviderModels.models(for: "codex", selected: "custom-model").contains("custom-model"))
        XCTAssertFalse(ChatProviderModels.models(for: "codex").contains("opus"))
    }

    @MainActor func testSwitchingAgentRestoresItsOwnModel() {
        let project = "provider-test-" + UUID().uuidString
        defer {
            for key in UserDefaults.standard.dictionaryRepresentation().keys where key.contains(project) {
                UserDefaults.standard.removeObject(forKey: key)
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
                                                       fork: false, model: "test-model", effort: "max", agent: "codex")
        XCTAssertEqual(claudeTier, ["chat", "--agent", "codex", "--mode", "plan", "--model", "test-model",
                                    "--resume", "thread-1", "test"])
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
        XCTAssertNil(CommandemChat.resumeID(agent: "codex", pick: .resume("claude-history-id"), project: project))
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
