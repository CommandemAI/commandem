import SwiftUI

/// Loadout choices for a squadron launch: one squadron-wide Loadout and an
/// optional per-worker Loadout. Pure data and wording; the CLI (`swarm run`)
/// does the real resolution and refuses what an unattended worker cannot honor.
/// Precedence mirrors Go: a worker's own Loadout beats the squadron-wide one.
struct SquadronLoadoutChoice: Equatable {
    /// Loadout name (`[routing] loadout`), nil for none.
    var squadronWide: String?
    /// Worker index -> Loadout name (`[[worker]] loadout`).
    var perWorker: [Int: String] = [:]

    func effective(worker index: Int) -> String? { perWorker[index] ?? squadronWide }

    /// The template lines this choice adds. Names are TOML-escaped.
    var routingLine: String? { squadronWide.map { "loadout = \(Self.quote($0))" } }
    func workerLine(_ index: Int) -> String? { perWorker[index].map { "loadout = \(Self.quote($0))" } }

    static func quote(_ s: String) -> String {
        let esc = s.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "\\\"")
        return "\"\(esc)\""
    }

    /// What applying this Loadout to an UNATTENDED worker changes, in words.
    /// Same mapping as `internal/loadout.ResolveMode`: nothing lifts the floor.
    static func unattendedEffect(of mode: WorkMode) -> String {
        var parts = [mode.menuDetail()]
        switch mode.permissionMode {
        case "bypassPermissions", "acceptEdits", "":
            parts.append("runs as any unattended worker: the tool floor stays")
        case "plan", "default":
            parts.append("not engine-enforced read-only: standard unattended access, told not to edit, fails if the repo changed; workers on other engines still need a verify command")
        default:
            parts.append("refused for unattended workers (mode not supported)")
        }
        if mode.privacyMode != .standard {
            parts.append("refused: \(mode.privacyMode.label) is not supported for unattended workers")
        }
        return parts.joined(separator: " · ")
    }
}

/// One picker row: "None" plus every saved Loadout, with the effect line below.
struct SquadronLoadoutPickerRow: View {
    let title: String
    @Binding var selection: String?
    var modes: [WorkMode] = WorkModeStore.all()

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Picker(title, selection: $selection) {
                Text("None").tag(String?.none)
                ForEach(modes) { Text($0.name).tag(String?.some($0.name)) }
            }
            if let name = selection, let mode = modes.first(where: { $0.name == name }) {
                Text(SquadronLoadoutChoice.unattendedEffect(of: mode))
                    .font(.caption).foregroundStyle(.secondary)
            }
        }
    }
}
