#if DEBUG
import AppKit
import SwiftUI

/// Off-screen sample of the setup step (COMMANDEM_SNAPSHOT_ONLY=setup-mode-choice): Claude with the
/// recommended choice selected, Antigravity and Grok with a choice they cannot apply, and Claude
/// after "Use this choice". Scratch defaults only; nothing is written to real preferences.
extension Snapshot {
    @MainActor static func renderAgentAutonomySamples(into dir: String) {
        let suite = "snapshot-autonomy-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suite) else { return }
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = prior
            defaults.removePersistentDomain(forName: suite)
        }
        for dark in [false, true] {
            shot("setup-mode-choice-\(dark ? "dark" : "light")", into: dir, size: CGSize(width: 680, height: 1180)) {
                VStack(alignment: .leading, spacing: Space.md) {
                    GroupBox { AgentAutonomyStepContent(agent: "claude", defaults: defaults).padding(Space.xs) }
                        label: { Text("5. How much agents may do on their own (Claude)").font(.headline) }
                    GroupBox { AgentAutonomyStepContent(agent: "antigravity", defaults: defaults).padding(Space.xs) }
                        label: { Text("5. Antigravity: no guarded tier").font(.headline) }
                    GroupBox { AgentAutonomyStepContent(agent: "grok", defaults: defaults).padding(Space.xs) }
                        label: { Text("4. Grok: one fixed mode").font(.headline) }
                    GroupBox { AgentAutonomyStepContent(agent: "codex", defaults: defaults, initial: .fullAccess, saved: true).padding(Space.xs) }
                        label: { Text("5. After confirming (Codex)").font(.headline) }
                }
                .font(.callout)
                .padding(Space.lg)
                .frame(width: 680, height: 1180, alignment: .topLeading)
                .background(Color(nsColor: .windowBackgroundColor))
                .defaultAppStorage(defaults)
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }
}

extension Snapshot {
    /// COMMANDEM_SNAPSHOT_ONLY=approvals-expired: one live card above two read-only expired rows.
    @MainActor static func renderApprovalsExpiredSamples(into dir: String) {
        let m = CommandemModel()
        m.pendingApprovals = [
            ApprovalItem(id: "a2", project: "web", tool: "Bash",
                         preview: "npm run lint --fix", diff: nil, pattern: "npm run lint *", kind: "gate"),
        ]
        let ledger = ExpiredApprovalLedger.shared
        ledger.fileURL = nil  // never persist or clear the real file from a render
        ledger.removeAll()
        ledger.record(project: "api", waited: "5 minutes", id: "snap-expired-1",
                      preview: "git push --force origin release/2026.11")
        ledger.record(project: "release", waited: "5 minutes", id: "snap-expired-2")
        defer { ledger.removeAll() }
        for dark in [false, true] {
            shot("approvals-expired-\(dark ? "dark" : "light")", into: dir, size: CGSize(width: 480, height: 380)) {
                ApprovalsInboxView(model: m)
                    .background(Color(nsColor: .windowBackgroundColor))
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }
}
#endif
