import SwiftUI

/// Provider-specific permission facts that do not fit the shared mode names.
/// Antigravity's headless protocol cannot return an approval decision, so its
/// safe/default modes and Full access have a sharper boundary than Claude or
/// Codex. Keep that boundary identical in the composer menu, hover help, and
/// unified defaults manager.
enum ProviderPermissionDisclosure {
    static func menuNotice(agent: String, mode: String) -> String? {
        guard agent == "antigravity" else { return nil }
        if ChatModePrefs.effective(mode, agent: agent) == "bypassPermissions" {
            return "Full access: every tool is auto-approved; terminal sandbox off"
        }
        return "No approval cards: tools needing confirmation are denied"
    }

    static func detail(agent: String, mode: String) -> String? {
        guard agent == "antigravity" else { return nil }
        if ChatModePrefs.effective(mode, agent: agent) == "bypassPermissions" {
            return "Antigravity Full access auto-approves every tool and disables its terminal sandbox. Commandem cannot show live approval cards or apply shared grants to this provider."
        }
        return "Antigravity cannot return approval prompts to Commandem. Tools that require confirmation are denied. Use Full access only for turns where you intend to approve every tool and disable the vendor terminal sandbox."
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
