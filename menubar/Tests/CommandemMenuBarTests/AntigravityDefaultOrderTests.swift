import XCTest
@testable import CommandemMenuBar

/// Owner request: Antigravity is listed before Gemini CLI by default. Only the
/// default changes; an order the owner saved is returned exactly as saved.
final class AntigravityDefaultOrderTests: XCTestCase {
    func testDefaultAgentOrderPutsAntigravityBeforeGemini() {
        XCTAssertEqual(ChatAgentPrefs.builtIn, ["claude", "codex", "antigravity", "gemini", "local", "grok"])
        // ACP preset agents follow the built-ins (6a209536a).
        XCTAssertEqual(AgentModelPreferences.orderedAgents(raw: ""),
                       ["claude", "codex", "antigravity", "gemini", "local", "grok",
                        "acp:opencode", "acp:copilot", "acp:cursor"])
    }

    func testAccountAndUsageListsPutAntigravityBeforeGemini() {
        XCTAssertEqual(AgentAccountProfiles.supportedProviders,
                       ["claude", "codex", "antigravity", "gemini", "grok", "acp:copilot"])
        XCTAssertEqual(ProfileUsageText.providers, ["claude", "codex", "antigravity", "gemini"])
    }

    func testASavedOrderIsLeftExactlyAsSaved() {
        var config = AgentModelCatalogConfig()
        config.agentOrder = ["gemini", "antigravity", "codex", "claude", "local"]
        let raw = AgentModelPreferences.encode(config)
        // Agents the saved order has never seen (Grok, ACP presets) are appended, never reordered in.
        XCTAssertEqual(AgentModelPreferences.orderedAgents(raw: raw),
                       ["gemini", "antigravity", "codex", "claude", "local", "grok",
                        "acp:opencode", "acp:copilot", "acp:cursor"])
        XCTAssertEqual(AgentModelPreferences.visibleAgents(raw: raw),
                       ["gemini", "antigravity", "codex", "claude", "local", "grok",
                        "acp:opencode", "acp:copilot", "acp:cursor"])
    }
}
