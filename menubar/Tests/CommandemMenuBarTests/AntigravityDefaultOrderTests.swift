import XCTest
@testable import CommandemMenuBar

/// Owner request: Antigravity is listed before Gemini CLI by default. Only the
/// default changes; an order the owner saved is returned exactly as saved.
final class AntigravityDefaultOrderTests: XCTestCase {
    func testDefaultAgentOrderPutsAntigravityBeforeGemini() {
        XCTAssertEqual(ChatAgentPrefs.builtIn, ["claude", "codex", "antigravity", "gemini", "local", "grok"])
        XCTAssertEqual(AgentModelPreferences.orderedAgents(raw: ""),
                       ["claude", "codex", "antigravity", "gemini", "local", "grok"])
    }

    func testAccountAndUsageListsPutAntigravityBeforeGemini() {
        XCTAssertEqual(AgentAccountProfiles.supportedProviders,
                       ["claude", "codex", "antigravity", "gemini", "grok"])
        XCTAssertEqual(ProfileUsageText.providers, ["claude", "codex", "antigravity", "gemini"])
    }

    func testASavedOrderIsLeftExactlyAsSaved() {
        var config = AgentModelCatalogConfig()
        config.agentOrder = ["gemini", "antigravity", "codex", "claude", "local"]
        let raw = AgentModelPreferences.encode(config)
        // An agent the saved order has never seen (Grok) is appended, never reordered in.
        XCTAssertEqual(AgentModelPreferences.orderedAgents(raw: raw),
                       ["gemini", "antigravity", "codex", "claude", "local", "grok"])
        XCTAssertEqual(AgentModelPreferences.visibleAgents(raw: raw),
                       ["gemini", "antigravity", "codex", "claude", "local", "grok"])
    }
}
