import Foundation
import XCTest
@testable import CommandemMenuBar

/// The picker offers exactly the modes contract/agent_modes.json lists as
/// available for each agent. Anything else it lists is disabled with a reason,
/// and a switch to it is refused. Before this, Claude and Codex offered Auto
/// (verification_pending), Codex offered Accept edits
/// (edits_still_require_approval) and Goose offered Plan, Accept edits and Auto.
final class ChatModeContractAvailabilityTests: XCTestCase {
    private struct Row { let available: Set<String>; let unavailable: [String: String] }

    private func contract() throws -> [String: Row] {
        let url = ProductLanguageRolloutTests.repoRoot().appendingPathComponent("contract/agent_modes.json")
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        let agents = try XCTUnwrap(json["agents"] as? [String: [String: Any]])
        return agents.mapValues {
            Row(available: Set(($0["available"] as? [String]) ?? []),
                unavailable: ($0["unavailable"] as? [String: String]) ?? [:])
        }
    }

    func testSelectableModesMatchTheContractForEveryAgent() throws {
        let rows = try contract()
        XCTAssertGreaterThanOrEqual(rows.count, 5, "contract read too few agents; the check would pass vacuously")
        for (agent, row) in rows {
            let listed = ChatModePrefs.modes(for: agent)
            let selectable = Set(listed.filter { ChatModePrefs.unavailableReason(for: $0, agent: agent) == nil })
            XCTAssertEqual(selectable, row.available, "\(agent): the picker's selectable modes differ from agent_modes.json")
            for mode in listed where !row.available.contains(mode) {
                let reason = ChatModePrefs.unavailableReason(for: mode, agent: agent) ?? ""
                XCTAssertGreaterThan(reason.count, 20, "\(agent) \(mode): a disabled mode must say why")
                XCTAssertFalse(reason.contains("\u{2014}"), "\(agent) \(mode): no em-dash in the reason")
            }
        }
    }

    func testClaudeAccessMenuShowsAutoDisabledWithItsReason() {
        let items = ComposerProviderPill.accessMenuItems(agent: "claude", mode: .constant("bypassPermissions"), chat: nil)
        let auto = items.filter { $0.title.hasPrefix("Auto") }
        XCTAssertFalse(auto.isEmpty, "Auto stays visible so the menu can say why it is off")
        XCTAssertTrue(auto.allSatisfy(\.disabled), "Auto is not selectable while verification is pending")
        XCTAssertTrue(items.contains { $0.disabled && $0.title.contains("verified") }, "the reason is shown")
    }

    @MainActor func testASwitchToAnUnverifiedModeIsRefused() {
        let chat = CommandemChat()
        let accepted = chat.requestAccessModeSwitch(to: "auto", agent: "claude", project: "p", preferenceKey: "p", onApply: { _ in })
        XCTAssertFalse(accepted)
        // The contract's reason, not the unattended-run guard, refused it.
        let notice = chat.notice ?? "no notice"
        XCTAssertTrue(notice.contains("verified"), notice)
    }
}
