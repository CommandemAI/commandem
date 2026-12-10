import XCTest
@testable import CommandemMenuBar

/// The Ultracode toggle sends the keyword; it must never touch other agents,
/// slash commands, empty text, or text that already carries the keyword.
@MainActor
final class UltracodeKeywordTests: XCTestCase {
    func testOffLeavesTextUnchanged() {
        XCTAssertEqual(UltracodeKeyword.outgoing("fix the bug", agent: "claude", enabled: false), "fix the bug")
    }

    func testOnPrependsKeywordForClaude() {
        XCTAssertEqual(UltracodeKeyword.outgoing("fix the bug", agent: "claude", enabled: true),
                       "ultracode fix the bug")
    }

    func testNonClaudeIsNeverChanged() {
        for agent in ["codex", "gemini", "local", "antigravity"] {
            XCTAssertEqual(UltracodeKeyword.outgoing("fix", agent: agent, enabled: true), "fix", agent)
        }
    }

    func testAlreadyPrefixedEmptyAndSlashAreUnchanged() {
        XCTAssertEqual(UltracodeKeyword.outgoing("Ultracode do it", agent: "claude", enabled: true), "Ultracode do it")
        XCTAssertEqual(UltracodeKeyword.outgoing("   ", agent: "claude", enabled: true), "   ")
        XCTAssertEqual(UltracodeKeyword.outgoing("/code-review", agent: "claude", enabled: true), "/code-review")
    }

    func testKeywordLikeWordIsStillPrefixed() {
        XCTAssertEqual(UltracodeKeyword.outgoing("ultracodes are fun", agent: "claude", enabled: true),
                       "ultracode ultracodes are fun")
    }

    func testToggleIsOffByDefaultAndMenuRowOnlyForClaude() {
        let chat = CommandemChat()
        XCTAssertFalse(chat.ultracode)
        var c = ComposerProviderPill.MenuContext(agent: "claude", model: "default", account: "default", preferencesRaw: "")
        c.chat = chat
        let claude = ComposerMenuInventoryTests.leaves(ComposerProviderPill.menuItems(c))
        XCTAssertTrue(claude.contains(UltracodeKeyword.menuTitle))
        c.agent = "codex"
        let codex = ComposerMenuInventoryTests.leaves(ComposerProviderPill.menuItems(c))
        XCTAssertFalse(codex.contains(UltracodeKeyword.menuTitle))
    }

    func testEffortLabelIsMaxNotUltracode() {
        XCTAssertEqual(ChatEffortPrefs.label("max"), "Max")
        XCTAssertEqual(ComposerEffortSliderView.label("max", agent: "claude"), "Max")
    }
}
