import Foundation
import SwiftUI

// Read/write bridge for the durable per-agent worktrees owned by the Go core.
// Chat keeps the BASE project as its pane and preference identity; --workbench
// changes only the checkout in which the provider executes.
enum CommandemWorkbench {
    struct Info: Decodable, Equatable, Identifiable {
        var id: String { agent }
        let agent: String
        let branch: String
        let dir: String
        let trunk: String
        let dirty: Bool
        let ahead: Int
        let behind: Int
        let summary: String

        var canLand: Bool { !dirty && (ahead > 0 || behind > 0) }
        var detail: String {
            "\(branch) · \(summary) · \(dir)"
        }
    }

    private struct Report: Decodable {
        let project: String
        let workbenches: [Info]
    }

    static func list(commandemPath: String?, project: String) async -> [Info]? {
        let r = await CommandemExec.capture(
            commandemPath: commandemPath,
            ["workbench", "ls", "--json", project])
        guard r.ok, let data = r.output.data(using: .utf8),
              let report = try? JSONDecoder().decode(Report.self, from: data) else {
            return nil
        }
        return report.workbenches
    }

    static func create(commandemPath: String?, project: String, agent: String) async -> CommandemExec.Result {
        await CommandemExec.capture(
            commandemPath: commandemPath,
            ["workbench", "new", agent, project])
    }

    static func land(commandemPath: String?, project: String, agent: String) async -> CommandemExec.Result {
        await CommandemExec.capture(
            commandemPath: commandemPath,
            ["workbench", "land", agent, project])
    }
}

// Compact checkout switcher for the chat header. Kept independent of the
// subprocess bridge so the snapshot harness can render the exact shipped
// states without touching git or starting an agent.
struct ChatWorkbenchControls: View {
    let agent: String
    let info: CommandemWorkbench.Info?
    let active: Bool
    let workbenchBusy: Bool
    let chatBusy: Bool
    let commandemAvailable: Bool
    let onEnable: () -> Void
    let onLand: () -> Void
    let onMain: () -> Void
    /// Composer redesign narrow-width collapse (coordinator review round 2,
    /// 2026-10-20): the inactive/"enable" state was a bare stacked-layers
    /// icon with NO text at any width -- "an icon-only chip at full width
    /// is ambiguous" (mistaken for account/profile in review). A short
    /// "Workbench" label now rides alongside it except when compact, where
    /// icon-only matches every other pill's narrow-width form; the tooltip
    /// and accessibility label were already there and are unchanged.
    var compact: Bool = false

    var body: some View {
        if agent != "claude" && agent != "local" {
            if active {
                // The header's chip shape (ComposerChip), tinted purple to
                // keep "you are in a workbench" visible at a glance.
                Text(info?.branch ?? "agent/\(agent)")
                    .font(.system(size: ComposerChip.fontSize()).monospaced().weight(.semibold))
                    .padding(.horizontal, 6).padding(.vertical, 2)
                    .background(Color.purple.opacity(0.16), in: RoundedRectangle(cornerRadius: 5))
                    .help(info?.detail ?? "Running in the agent workbench")
                Button(action: onLand) {
                    Image(systemName: "arrow.triangle.merge")
                        .font(.system(size: ComposerChip.fontSize()))
                        .composerChip()
                }
                .buttonStyle(.borderless)
                .disabled(workbenchBusy || chatBusy || info?.canLand != true)
                .help(info?.dirty == true
                      ? "Commit the workbench changes before landing"
                      : "Land this workbench onto \(info?.trunk ?? "trunk")")
                Button(action: onMain) {
                    Image(systemName: "arrow.uturn.backward.circle")
                        .font(.system(size: ComposerChip.fontSize()))
                        .composerChip()
                }
                .buttonStyle(.borderless)
                .disabled(chatBusy)
                .help("Return this provider to the main checkout")
            } else {
                Button(action: onEnable) {
                    HStack(spacing: 3) {
                        Image(systemName: "square.stack.3d.up")
                        if !compact { Text("Workbench") }
                    }
                    .font(.system(size: ComposerChip.fontSize()))
                    .composerChip()
                }
                .buttonStyle(.borderless)
                .disabled(workbenchBusy || chatBusy || !commandemAvailable)
                .help(info == nil
                      ? "Create and use an isolated \(ChatAgentPrefs.label(agent)) workbench"
                      : "Run \(ChatAgentPrefs.label(agent)) in \(info!.branch)")
                .accessibilityLabel(info == nil
                    ? "Create isolated \(ChatAgentPrefs.label(agent)) workbench"
                    : "Use isolated \(ChatAgentPrefs.label(agent)) workbench")
            }
        }
    }
}
