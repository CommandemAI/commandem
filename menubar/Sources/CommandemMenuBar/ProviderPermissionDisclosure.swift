import SwiftUI

/// Provider-specific permission facts that do not fit the shared mode names.
/// Antigravity's headless protocol has no bidirectional RPC transport, so
/// Commandem answers its tool calls through a PreToolUse hook it installs
/// into the project's `.agents/hooks.json` instead (internal/agents/
/// antigravityapproval.go) -- live only when this chat's approvals are armed
/// (Settings/composer "approve" state, mirrored here by the live
/// Permissions menu's "approvals" capability once `hello` reports it; Plan
/// mode never arms it, matching Antigravity's own "Plan is an instruction,
/// not read-only enforcement" semantics). Keep that boundary identical in
/// the composer menu, hover help, and unified defaults manager.
enum ProviderPermissionDisclosure {
    static func menuNotice(agent: String, mode: String) -> String? {
        guard agent == "antigravity" else { return nil }
        if ChatModePrefs.effective(mode, agent: agent) == "plan" {
            return "Plan is a planning instruction, not a read-only boundary"
        }
        return "Commandem approval cards + shared project grants (native permissions delegated to Commandem)"
    }

    static func detail(agent: String, mode: String) -> String? {
        guard agent == "antigravity" else { return nil }
        if ChatModePrefs.effective(mode, agent: agent) == "plan" {
            return "Plan mode is a planning instruction only; Antigravity does not enforce it as a read-only boundary. No Commandem approval hook runs in plan mode."
        }
        return "Commandem installs a PreToolUse hook and runs Antigravity with native permissions fully delegated to Commandem (--dangerously-skip-permissions). Shell and file-writing tool calls show a live approval card here, with the same shared project grants other agents use. The hard guardrail floor is never lifted (no override is wired for Antigravity)."
    }
}

struct ProviderPermissionDisclosureView: View {
    let agent: String
    let mode: String

    var body: some View {
        if let text = ProviderPermissionDisclosure.detail(agent: agent, mode: mode) {
            Label(text, systemImage: mode == "bypassPermissions"
                  ? "exclamationmark.shield.fill" : "shield.slash")
                .font(.caption)
                .foregroundStyle(mode == "bypassPermissions" ? Color.orange : Color.secondary)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityLabel(text)
        }
    }
}
