import XCTest
@testable import CommandemMenuBar

final class UsageProviderLabelReceivingTests: XCTestCase {
    func testUsageUsesFriendlyKnownProviderNamesAndPreservesUnknownSeries() {
        XCTAssertEqual(UsageFormat.agent("antigravity"), "Antigravity")
        XCTAssertEqual(UsageFormat.agent("copilot"), "GitHub Copilot")
        XCTAssertEqual(UsageFormat.agent("claude"), "Claude")
        XCTAssertEqual(UsageFormat.agent("codex"), "Codex")
        XCTAssertEqual(UsageFormat.agent("gemini"), "Gemini CLI")
        XCTAssertEqual(UsageFormat.agent(""), "Unknown agent")
        XCTAssertEqual(UsageFormat.agent("owned-unknown-adapter"), "owned-unknown-adapter")
        XCTAssertEqual(UsageFormat.agent("Antigravity"), "Antigravity")
    }
}
