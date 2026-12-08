import Foundation
import XCTest
@testable import CommandemMenuBar

/// A tab stored in a mode the picker no longer offers (Don't ask) must say
/// Legacy, not pass for Ask. The stored key is untouched: this is a label.
final class ChatModeLegacyLabelTests: XCTestCase {
    /// The removed modes are exactly the ones contract/agent_modes.json marks
    /// legacy_only, so a newly removed mode cannot silently read as Ask.
    func testLegacyModesMatchTheContract() throws {
        let url = ProductLanguageRolloutTests.repoRoot().appendingPathComponent("contract/agent_modes.json")
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        let agents = try XCTUnwrap(json["agents"] as? [String: [String: Any]])
        var legacy: Set<String> = []
        for (_, row) in agents {
            for (mode, reason) in (row["unavailable"] as? [String: String]) ?? [:] where reason == "legacy_only" {
                legacy.insert(mode)
            }
        }
        XCTAssertFalse(legacy.isEmpty, "the contract names no legacy mode; the check would pass vacuously")
        XCTAssertEqual(ChatModePrefs.legacyModes, legacy)
    }

    func testStoredDontAskShowsLegacyOnEveryLabel() {
        for agent in ["claude", "codex", "gemini", "antigravity", "grok"] {
            XCTAssertEqual(ChatModePrefs.providerLabel("dontAsk", agent: agent), "Legacy", agent)
            XCTAssertEqual(ChatModePrefs.badgeLabel("dontAsk", agent: agent), "Legacy", agent)
        }
        XCTAssertEqual(ChatModePrefs.label("dontAsk"), "Legacy")
        // Current modes keep their labels.
        XCTAssertEqual(ChatModePrefs.providerLabel("default", agent: "claude"), "Ask")
        XCTAssertEqual(ChatModePrefs.badgeLabel("default", agent: "claude"), "Ask")
        XCTAssertEqual(ChatModePrefs.label("plan"), "Plan")
    }

    /// The Access menu header names the legacy mode, and no current row is
    /// ticked, so the menu does not claim the tab runs in a mode it was not set to.
    func testAccessMenuHeaderSaysLegacyAndTicksNothing() {
        let items = ComposerProviderPill.accessMenuItems(agent: "claude", mode: .constant("dontAsk"), chat: nil)
        XCTAssertEqual(items.first?.title, "Access: Legacy")
        XCTAssertFalse(items.dropFirst().contains { $0.checked })
    }
}
