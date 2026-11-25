import SwiftUI

enum TerminalHistoryPreference {
    static let key = "commandem.terminalRestoreHistory"

    static func isOn(_ defaults: UserDefaults = TestPrefsOverride.defaults) -> Bool {
        defaults.object(forKey: key) == nil || defaults.bool(forKey: key)
    }
}

struct TerminalHistorySettingsRow: View {
    @AppStorage(TerminalHistoryPreference.key, store: TestPrefsOverride.active) private var restore = true

    var body: some View {
        Toggle("Restore terminal history after relaunch", isOn: $restore)
        Text("Saves up to 2,000 lines per terminal with secrets masked, in a private file. Skipped for Incognito, Strict Privacy, and confidential or restricted projects.")
            .font(.caption).foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
    }
}
