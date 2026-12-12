#if DEBUG
import SwiftUI

extension Snapshot {
    static func renderTerminalExtrasSamples(into dir: String) {
        shot("terminal-commands-menu", into: dir, size: CGSize(width: 400, height: 260)) {
            TerminalCommandsList(commands: [
                .init(name: "Git status", command: "git status", source: "saved"),
                .init(name: "Check", command: "go test ./...", source: "repo")
            ], selected: { _ in }).padding()
        }
        shot("terminal-history-settings", into: dir, size: CGSize(width: 640, height: 150)) {
            Form { TerminalHistorySettingsRow() }.formStyle(.grouped)
        }
    }
}
#endif
