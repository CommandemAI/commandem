#if DEBUG
import SwiftUI

extension Snapshot {
    /// COMMANDEM_SNAPSHOT_ONLY=loadout-chip: the composer's Loadout chip
    /// (normal and "(modified)") and the Loadout menu (diff lines, staged row,
    /// Update and Revert), light and dark. Seeds a private defaults suite only.
    static func renderLoadoutChipSamples(into dir: String) {
        let suite = "snapshot-loadout-chip-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suite) else { exit(78) }
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        let project = "Synthetic workspace"

        let matching = WorkMode(id: "deep", name: "Deep review", agent: "claude", model: "default",
                                effort: "high", permissionMode: "default")
        let drifting = WorkMode(id: "quick", name: "Quick fixes", agent: "claude", model: "default",
                                effort: "low", permissionMode: "default")
        WorkModeStore.saveCustom([matching, drifting])
        let m = fixtureModel()
        m.commandemPath = nil
        let chat = CommandemChat()
        chat.connected = true
        func pane() -> ChatPaneView {
            ChatPaneView(project: project, model: m, chat: chat,
                mode: .constant("default"), chatModel: .constant("default"),
                chatEffort: .constant("high"), chatAgent: .constant("claude"),
                chatWorkbench: .constant(false), pick: .constant(.fresh),
                reloadNonce: .constant(0), findRequest: .constant(0))
        }

        for (suffix, dark) in [("light", false), ("dark", true)] {
            defaults.set("deep", forKey: WorkModeStore.paneActiveKey(project))
            shot("loadout-chip-normal-\(suffix)", into: dir, size: CGSize(width: 820, height: 220)) {
                pane().composerBox.preferredColorScheme(dark ? .dark : .light)
            }
            defaults.set("quick", forKey: WorkModeStore.paneActiveKey(project))
            shot("loadout-chip-modified-\(suffix)", into: dir, size: CGSize(width: 820, height: 220)) {
                pane().composerBox.preferredColorScheme(dark ? .dark : .light)
            }
        }

        // The menu: current pane is claude/default/high/default; "Quick fixes"
        // is the drifted active Loadout, "Opus on Codex" is staged.
        let codex = WorkMode(id: "codex", name: "Codex full", agent: "codex", model: "default",
                             effort: "high", permissionMode: "bypassPermissions")
        let current = LoadoutPaneSettings(agent: "claude", model: "default", effort: "high",
                                          mode: "default", account: "default", privacy: .standard)
        var rows = ChatPaneView.loadoutMenuItems(
            workModes: [matching, drifting, codex], currentID: "quick", pendingID: "codex",
            pane: current) { _ in }
        rows += ChatPaneView.loadoutDriftItems(drifting, update: {}, revert: {})
        for (suffix, dark) in [("light", false), ("dark", true)] {
            shot("loadout-chip-menu-\(suffix)", into: dir, size: CGSize(width: 640, height: 220)) {
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(rows.indices, id: \.self) { i in
                        let row = rows[i]
                        if row.isSeparator {
                            Divider()
                        } else {
                            HStack(spacing: 6) {
                                Image(systemName: "checkmark").opacity(row.checked ? 1 : 0)
                                Text(row.title)
                            }
                        }
                    }
                }
                .padding(12)
                .frame(width: 600, alignment: .leading)
                .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }
}
#endif
