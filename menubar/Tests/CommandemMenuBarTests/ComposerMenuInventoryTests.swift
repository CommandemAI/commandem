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
        Self.leaves(ComposerProviderPill.menuItems(context(agent: agent)))
    }

    func testEveryLeafActionIsListedPerAgent() {
        withScratchCatalog {
            for agent in Self.expected.keys.sorted() {
                XCTAssertEqual(inventory(agent), Self.expected[agent], "leaf actions for \(agent)")
            }
        }
    }

    static let expected: [String: [String]] = [
        "claude": [
            "Claude",
            "Codex",
            "Antigravity",
            "Gemini",
            "Local",
            "Grok Build (experimental)",
            "OpenCode (ACP, preview)",
            "Copilot CLI (ACP, preview)",
            "Cursor CLI (ACP, preview)",
            "Show all agents",
            "Account & sign-in…",
            "default",
            "Use default as the default for new chats",
            "Plan",
            "Ask",
            "Accept edits",
            "Auto",
            "Full access",
            "Claude's default",
            "Fable (latest)",
            "Opus (latest)",
            "Sonnet (latest)",
            "Haiku (latest)",
            "Opus 4.1 (pinned)",
            "Sonnet 4.5 (pinned)",
            "Other model…",
            "Reasoning effort",
            "Show thinking updates",
            "Opus (latest)",
            "Fable (latest)",
            "Sonnet (latest)",
            "Haiku (latest)",
            "claude-opus-4-1-20250805",
            "claude-sonnet-4-5",
            "Auto-continue",
            "1 min",
            "2 min",
            "3 min",
            "5 min",
            "10 min",
            "15 min",
            "30 min",
            "10",
            "25",
            "50",
            "100",
            "Reset nudge count",
            "Edit continuation message…",
            "Enable for new chats",
            "Save as default",
            "More auto-continue settings…",
            "Resume after limit (this tab)",
        ],
        "codex": [
            "Claude",
            "Codex",
            "Antigravity",
            "Gemini",
            "Local",
            "Grok Build (experimental)",
            "OpenCode (ACP, preview)",
            "Copilot CLI (ACP, preview)",
            "Cursor CLI (ACP, preview)",
            "Show all agents",
            "Account & sign-in…",
            "default",
            "Use default as the default for new chats",
            "Plan",
            "Ask",
            "Accept edits",
            "Auto",
            "Full access",
            "Codex's default",
            "Reasoning effort",
            "Show thinking updates",
            "Other model…",
            "Auto-continue",
            "1 min",
            "2 min",
            "3 min",
            "5 min",
            "10 min",
            "15 min",
            "30 min",
            "10",
            "25",
            "50",
            "100",
            "Reset nudge count",
            "Edit continuation message…",
            "Enable for new chats",
            "Save as default",
            "More auto-continue settings…",
            "Resume after limit (this tab)",
        ],
        "gemini": [
            "Claude",
            "Codex",
            "Antigravity",
            "Gemini",
            "Local",
            "Grok Build (experimental)",
            "OpenCode (ACP, preview)",
            "Copilot CLI (ACP, preview)",
            "Cursor CLI (ACP, preview)",
            "Show all agents",
            "Account & sign-in…",
            "default",
            "Use default as the default for new chats",
            "Ask",
            "Gemini can skip your Ask and Deny rules for commands or edits it trusts or runs through helper agents.",
            "Accept edits",
            "Gemini can skip your Ask and Deny rules for commands it trusts, edits it accepts, or actions run by helper agents.",
            "Full access",
            "In Full, Gemini can run commands and change files without checking your Ask and Deny rules.",
            "Gemini's default",
            "Show thinking updates",
            "Other model…",
            "Refresh models",
            "Auto-continue",
            "1 min",
            "2 min",
            "3 min",
            "5 min",
            "10 min",
            "15 min",
            "30 min",
            "10",
            "25",
            "50",
            "100",
            "Reset nudge count",
            "Edit continuation message…",
            "Enable for new chats",
            "Save as default",
            "More auto-continue settings…",
            "Resume after limit (this tab)",
        ],
    ]
}
