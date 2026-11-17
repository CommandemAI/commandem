import XCTest
@testable import CommandemMenuBar

/// Audit #7: an engine that reports no token counts (Antigravity sets
/// usageReported false every turn) must never show measured-looking zeros.
final class ChatHeaderUnreportedTokensTests: XCTestCase {
    func testUnreportedTokensNeverShowZeros() {
        for agent in ["antigravity", "gemini", "local"] {
            let text = ChatHeaderTelemetry.quotaOrTokensHoverText(
                agent: agent, claudeUsage: nil, codexQuota: nil, rateLimit: nil,
                promptTokens: 0, outputTokens: 0, tokenUsageReported: false,
                contextLabel: "unused", hasContext: false)
            XCTAssertFalse(text.contains("0 in"), text)
            XCTAssertFalse(text.contains("0 out"), text)
            XCTAssertTrue(text.contains("not reported by the provider yet"), text)
            XCTAssertTrue(text.hasPrefix(ChatAgentPrefs.label(agent) + ": "), text)
        }
    }

    func testReportedTokensKeepTheMeasuredLine() {
        let text = ChatHeaderTelemetry.quotaOrTokensHoverText(
            agent: "gemini", claudeUsage: nil, codexQuota: nil, rateLimit: nil,
            promptTokens: 4200, outputTokens: 310, tokenUsageReported: true,
            contextLabel: "x", hasContext: false)
        XCTAssertEqual(text, "Gemini CLI: 4200 in \u{00B7} 310 out")
    }

    func testOverflowLineMatchesTheHoverLine() {
        XCTAssertEqual(ChatHeaderTelemetry.otherAgentTokenLine(agent: "antigravity", input: 0, output: 0, reported: false),
                       "Antigravity: tokens unavailable (not reported by the provider yet)")
        XCTAssertEqual(ChatHeaderTelemetry.otherAgentTokenLine(agent: "local", input: 10, output: 3, reported: true),
                       "Local: 10 in \u{00B7} 3 out")
    }
}
