import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Characterizes the chat options menu: every leaf action the owner can reach
/// per agent, recursing submenus. A restructure may move a row, never lose one.
/// Any row that leaves the menu must be named in the expected list below.
@MainActor
final class ComposerMenuInventoryTests: XCTestCase {
    static func leaves(_ items: [DeferredMenu.Item], path: [String] = []) -> [String] {
        items.flatMap { item -> [String] in
            if item.isSeparator || item.isHeader { return [] }
            if let sub = item.submenu { return leaves(sub, path: path + [item.title]) }
            // Disabled status lines (catalog freshness, unavailable reasons)
            // carry no action and follow shared catalog state; not leaf actions.
            return item.action != nil || item.customView != nil ? [item.title] : []
        }
    }

    /// A fixed context: shown-everywhere agents, a scratch catalog, a stand-in
    /// Profile section, and every optional control wired.
    func context(agent: String, model: String = "default", effort: String = "high") -> ComposerProviderPill.MenuContext {
        var c = ComposerProviderPill.MenuContext(agent: agent, model: model, account: "default", preferencesRaw: "")
        c.profileItems = [
            .init(title: "Account & sign-in…", action: {}),
            .init(title: "default", checked: true, action: {}),
            .separator,
            .init(title: "Use default as the default for new chats", action: {}),
        ]
        c.mode = .constant("default")
        c.chat = CommandemChat()
        c.effort = .constant(effort)
        c.canHandoff = true
        c.onHandoff = { _ in }
        c.supportsCustomModel = true
        c.showAllAgents = true
        c.installed = { _ in true }
        c.commandemPath = "/owned/not-executed"
        return c
    }

    private func withScratchCatalog(_ body: () throws -> Void) rethrows {
        let state = ClaudeModelCatalog.shared, saved = state.snapshotForTesting()
        state.resetForTesting(directory: nil)
        defer { state.restoreForTesting(saved) }
        _ = state.accept(Data(#"{"catalog":[{"id":"claude-opus-4-1-20250805"},{"id":"claude-sonnet-4-5"}]}"#.utf8))
        try body()
    }

    func inventory(_ agent: String) -> [String] {
        Array(Set(Self.leaves(ComposerProviderPill.menuItems(context(agent: agent))))).sorted()
    }

    func testEveryLeafActionIsListedPerAgent() {
        withScratchCatalog {
            for agent in Self.expected.keys.sorted() {
                XCTAssertEqual(inventory(agent), Self.expected[agent], "leaf actions for \(agent)")
            }
        }
    }

    /// Restructure 2026-11-29 (Mission "Chat options menu redesign"), disclosed:
    /// "Show thinking updates" left this menu (it stays in the "/" menu); the
    /// slider row is titled "Effort"; keyboard radio rows now repeat each level.
    /// Order is not asserted: the same leaves, sorted and de-duplicated.
    /// Mode labels come from the vocabulary (ChatModeDisplayLabel mirrors
    /// contract/vocab.json chat_mode_display_labels), never from literals here;
    /// `expected` merges them into the fixed leaves below.
    private static let vocabLeaves: [String: [String]] = [
        "claude": [ChatModeDisplayLabel.claudeAuto.rawValue, ChatModeDisplayLabel.fullAuto.rawValue],
        "codex": [ChatModeDisplayLabel.fullAuto.rawValue],
        "gemini": [ChatModeDisplayLabel.geminiYOLO.rawValue],
    ]
    /// Gemini's other two modes keep their own ChatModePrefs labels.
    static let expected: [String: [String]] = baseline.reduce(into: [:]) { result, entry in
        var leaves = entry.value + (vocabLeaves[entry.key] ?? [])
        if entry.key == "gemini" { leaves += ["Auto Edit", "Default"] }
        // 7065c79bf: modes the contract does not offer render as disabled
        // "<mode> unavailable" rows, not actions, so they are not leaves.
        for mode in ChatModePrefs.contractUnavailable[entry.key]?.keys.sorted() ?? [] {
            let label = ChatModePrefs.providerLabel(mode, agent: entry.key)
            leaves.removeAll { $0 == label }
        }
        result[entry.key] = Array(Set(leaves)).sorted()
    }

    private static let baseline: [String: [String]] = [
        "claude": [
            "1 min",
            "10",
            "10 min",
            "100",
            "15 min",
            "2 min",
            "25",
            "3 min",
            "30 min",
            "5 min",
            "50",
            "Accept edits",
            "Account & sign-in…",
            "Antigravity",
            "Ask",
            "Auto-continue",
            "Claude",
            "Claude's default",
            "Codex",
            "Copilot CLI (ACP, preview)",
            "Cursor CLI (ACP, preview)",
            "Edit continuation message…",
            "Effort",
            "Enable for new chats",
            "Extra high",
            "Fable (latest)",
            "Gemini",
            "Grok Build (experimental)",
            "Haiku (latest)",
            "High",
            "Local",
            "Low",
            "Max",
            "Medium",
            "More auto-continue settings…",
            "OpenCode (ACP, preview)",
            "Opus (latest)",
            "Opus 4.1 (pinned)",
            "Other model…",
            "Plan",
            "Provider default",
            "Reset nudge count",
            "Resume after limit (this tab)",
            "Save as default",
            "Show all agents",
            "Sonnet (latest)",
            "Sonnet 4.5 (pinned)",
            "Ultracode (this chat)",
            "Use default as the default for new chats",
            "claude-opus-4-1-20250805",
            "claude-sonnet-4-5",
            "default",
        ],
        "codex": [
            "1 min",
            "10",
            "10 min",
            "100",
            "15 min",
            "2 min",
            "25",
            "3 min",
            "30 min",
            "5 min",
            "50",
            "Accept edits",
            "Account & sign-in…",
            "Antigravity",
            "Ask",
            "Auto",
            "Auto-continue",
            "Claude",
            "Codex",
            "Codex's default",
            "Copilot CLI (ACP, preview)",
            "Cursor CLI (ACP, preview)",
            "Edit continuation message…",
            "Effort",
            "Enable for new chats",
            "Extra high",
            "Gemini",
            "Grok Build (experimental)",
            "High",
            "Local",
            "Low",
            "Max",
            "Medium",
            "Minimal",
            "More auto-continue settings…",
            "OpenCode (ACP, preview)",
            "Other model…",
            "Plan",
            "Provider default",
            "Reset nudge count",
            "Resume after limit (this tab)",
            "Save as default",
            "Show all agents",
            "Ultra",
            "Use default as the default for new chats",
            "default",
        ],
        "gemini": [
            "1 min",
            "10",
            "10 min",
            "100",
            "15 min",
            "2 min",
            "25",
            "3 min",
            "30 min",
            "5 min",
            "50",
            "Account & sign-in…",
            "Antigravity",
            "Auto-continue",
            "Claude",
            "Codex",
            "Copilot CLI (ACP, preview)",
            "Cursor CLI (ACP, preview)",
            "Edit continuation message…",
            "Enable for new chats",
            "Gemini",
            "Gemini can skip your Ask and Deny rules for commands it trusts, edits it accepts, or actions run by helper agents.",
            "Gemini can skip your Ask and Deny rules for commands or edits it trusts or runs through helper agents.",
            "Gemini's default",
            "Grok Build (experimental)",
            "In YOLO, Gemini can run commands and change files without checking your Ask and Deny rules.",
            "Local",
            "More auto-continue settings…",
            "OpenCode (ACP, preview)",
            "Other model…",
            "Refresh models",
            "Reset nudge count",
            "Resume after limit (this tab)",
            "Save as default",
            "Show all agents",
            "Use default as the default for new chats",
            "default",
        ],
    ]
}
