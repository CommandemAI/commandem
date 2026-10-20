import XCTest
@testable import CommandemMenuBar

/// Pins the restart-vs-live-switch decision behind tier routing (2026-10-13:
/// 63 tier-route restarts in 24h, each a cold respawn + --resume).
final class ChatTierSwitchPlanTests: XCTestCase {
    private func plan(_ agent: String, _ model: String, _ effort: String, session: String = "",
                      to tAgent: String, _ tModel: String, _ tEffort: String?,
                      live: Bool = true) -> ChatTierRouting.SwitchPlan {
        ChatTierRouting.switchPlan(currentAgent: agent, currentModel: model, currentEffort: effort,
                                   sessionModel: session, targetAgent: tAgent, targetModel: tModel,
                                   targetEffort: tEffort, liveModelSwitch: live)
    }

    /// The convicted field bug: an opus@high pane routed to the super binding
    /// claude/opus (no effort) restarted onto the SAME model only to drop the
    /// user's effort -- on every pane start, even with demotion_mode=never.
    func testSameModelWithUnsetBindingEffortIsNoChange() {
        XCTAssertEqual(plan("claude", "opus", "high", to: "claude", "opus", nil), .none)
        XCTAssertEqual(plan("claude", "opus", "high", to: "claude", "opus", ""), .none)
        XCTAssertEqual(plan("claude", "opus", "high", to: "claude", "opus", "default"), .none)
        XCTAssertEqual(plan("claude", "opus", "default", to: "claude", "opus", nil), .none)
    }

    func testSameFamilyAndResolvedDefaultAreNoChange() {
        XCTAssertEqual(plan("claude", "claude-opus-5-5", "", to: "claude", "opus", nil), .none)
        XCTAssertEqual(plan("claude", "", "", session: "claude-opus-5-5", to: "claude", "opus", nil), .none)
        XCTAssertEqual(plan("claude", "default", "", session: "claude-opus-5-5", to: "claude", "opus", nil), .none)
    }

    func testDifferentExplicitVersionsAreNotCollapsedToOneFamily() {
        XCTAssertEqual(plan("claude", "claude-opus-5-5", "high",
                            to: "claude", "claude-opus-5-6", nil),
                       .liveModel("claude-opus-5-6"))
        XCTAssertEqual(plan("claude", "claude-sonnet-5", "high",
                            to: "claude", "claude-sonnet-6", nil, live: false), .restart)
    }

    /// The observed ping-pong (opus <-> sonnet) is a same-agent model change:
    /// live when the proxy advertises set_model, restart otherwise.
    func testSameAgentModelChangeSwitchesLive() {
        XCTAssertEqual(plan("claude", "opus", "high", to: "claude", "sonnet", nil), .liveModel("sonnet"))
        XCTAssertEqual(plan("claude", "sonnet", "high", to: "claude", "opus", nil), .liveModel("opus"))
        XCTAssertEqual(plan("claude", "opus", "high", to: "claude", "sonnet", nil, live: false), .restart)
    }

    func testRestartStillRequiredWhereLiveCannotApply() {
        // Agent change: a new provider process is genuinely required.
        XCTAssertEqual(plan("claude", "opus", "high", to: "codex", "gpt-6.1-sol", "xhigh"), .restart)
        // Explicit effort change: apply_flag_settings acks but is unverified.
        XCTAssertEqual(plan("claude", "opus", "high", to: "claude", "opus", "low"), .restart)
        XCTAssertEqual(plan("claude", "opus", "high", to: "claude", "sonnet", "low"), .restart)
        // Non-claude same-agent model change: no live path in those adapters.
        XCTAssertEqual(plan("codex", "gpt-a", "", to: "codex", "gpt-b", nil), .restart)
        // A binding resetting to the default model: claude's set_model
        // "default" means the SPAWN model, not the account default.
        XCTAssertEqual(plan("claude", "opus", "", to: "claude", "", nil), .restart)
    }

    func testRestartKeepsPaneEffortWhenBindingHasNone() {
        XCTAssertEqual(ChatTierRouting.restartEffort(currentAgent: "claude", currentEffort: "high",
                                                     targetAgent: "claude", targetEffort: nil), "high")
        XCTAssertEqual(ChatTierRouting.restartEffort(currentAgent: "claude", currentEffort: "high",
                                                     targetAgent: "claude", targetEffort: "low"), "low")
        XCTAssertEqual(ChatTierRouting.restartEffort(currentAgent: "claude", currentEffort: "high",
                                                     targetAgent: "codex", targetEffort: nil), "")
    }

    /// A live switch needs an EXPLICIT set_model capability from a claude
    /// proxy: an older proxy (no list) must keep the restart path.
    @MainActor
    func testLiveSwitchRequiresExplicitCapability() async {
        let chat = CommandemChat()
        defer { chat.stop() }
        XCTAssertFalse(chat.supportsLiveModelSwitch)
        chat.handle(Data(#"{"event":"hello","provider":"claude"}"#.utf8))
        XCTAssertFalse(chat.supportsLiveModelSwitch, "nil capabilities (older proxy) must not enable set_model")
        chat.handle(Data(#"{"event":"hello","provider":"claude","capabilities":["interrupt","images"]}"#.utf8))
        XCTAssertFalse(chat.supportsLiveModelSwitch)
        chat.handle(Data(#"{"event":"hello","provider":"claude","capabilities":["interrupt","set_model"]}"#.utf8))
        XCTAssertTrue(chat.supportsLiveModelSwitch)
        chat.handle(Data(#"{"event":"hello","provider":"codex","capabilities":["set_model"]}"#.utf8))
        XCTAssertFalse(chat.supportsLiveModelSwitch)
        // No running process: the switch reports failure immediately so the
        // caller falls back to the restart path instead of hanging.
        chat.handle(Data(#"{"event":"hello","provider":"claude","capabilities":["set_model"]}"#.utf8))
        let ok = await chat.liveSwitchModel("sonnet", timeoutSeconds: 0.2)
        XCTAssertFalse(ok)
    }
}
