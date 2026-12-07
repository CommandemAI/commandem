import SwiftUI

/// Shows the action a selected agent will take when the owner continues setup.
struct FirstRunAgentSelectionRow: View {
    let label: String
    let installMethod: String
    let installed: Bool
    let skipped: Bool
    @Binding var selected: Bool

    static func nextAction(installMethod: String, installed: Bool, skipped: Bool) -> String {
        if skipped { return "Skipped" }
        if installed { return "Already installed" }
        if installMethod == "npm" { return "Install in ~/.local/bin" }
        return "Install manually"
    }

    var body: some View {
        Toggle(isOn: $selected) {
            VStack(alignment: .leading, spacing: Space.xs) {
                Text(label)
                if selected {
                    Text(Self.nextAction(installMethod: installMethod, installed: installed, skipped: skipped))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
        }
    }
}
