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
        Toggle("Restore terminal history after relaunch", isOn: Binding(
            get: { restore },
            set: { enabled in
                restore = enabled
                if !enabled, TestPrefsOverride.active == nil { TerminalPersistence.purgeHistory() }
            }
        ))
        Text("Saves up to 2,000 lines per terminal in a private file. Restored history is labeled “Known secret formats were masked.” Skipped for Incognito, Strict Privacy, and confidential or restricted projects.")
            .font(.caption).foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
    }
}
