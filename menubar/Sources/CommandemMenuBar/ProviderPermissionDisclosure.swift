import SwiftUI

/// These mode facts describe both the optional watched PreToolUse gate and
/// native-only headless turns. The gate is a best-effort name guard, not an
/// OS boundary. Plan is inert while slash-command expansion is disabled.
enum ProviderPermissionDisclosure {
    static func menuNotice(agent: String, mode: String) -> String? {
        guard agent == "antigravity" else { return nil }
        switch ChatModePrefs.effective(mode, agent: agent) {
        case "plan":
            return "Plan has no effect in headless Antigravity"
        case "acceptEdits":
            return "With approvals armed: inside-workspace edits apply automatically; approval cards for other guarded calls"
        case "bypassPermissions":
            return "Full access auto-approves ordinary calls; approval cards for guarded exceptions when armed"
        default:
            return "Commandem approval cards and eligible shared project grants when approvals are armed"
        }
    }

    static func detail(agent: String, mode: String) -> String? {
        guard agent == "antigravity" else { return nil }
        let mode = ChatModePrefs.effective(mode, agent: agent)
        if mode == "plan" {
            return "Plan has no effect here because Commandem disables the slash-command expansion Antigravity needs for Plan. No Commandem approval hook runs in plan mode. Native permissions and the terminal sandbox apply; Plan does not provide a read-only boundary."
        }
        let gate = "With approvals armed, Commandem installs a PreToolUse hook and delegates native permissions to it. Known read tools pass automatically. "
        let boundary = " Protected gate controls and unclassifiable shell execution require a one-call decision and cannot use or save grants. Recognized hard-floor commands are denied before grants, with no override. This guard is best effort by name, not an OS boundary; scripts, races and native hook failure remain outside that guarantee. "
        switch mode {
        case "acceptEdits":
            return gate + "Resolved mapped edits inside the workspace apply automatically. Outside, missing or unresolvable edit targets require a one-call decision. Commands and other tools require approval unless an eligible shared grant applies." + boundary + "Without approvals, Antigravity uses native Accept edits: edits may apply automatically, and headless calls needing approval are denied."
        case "bypassPermissions":
            return gate + "Full access ordinary calls auto-approve, including unknown non-floor tools." + boundary + "Without approvals, native Full access auto-approves every tool and disables the terminal sandbox; Commandem cards, grants and this hook guard are unavailable."
        default:
            return gate + "Default asks about writes, commands and other tools unless an eligible shared grant applies. Unknown tools cannot reuse or save a grant." + boundary + "Without approvals, native permissions and the terminal sandbox apply; headless calls needing approval are denied and Commandem cards and grants are unavailable."
        }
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
