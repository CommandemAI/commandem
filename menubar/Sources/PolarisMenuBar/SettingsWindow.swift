import SwiftUI

// SettingsWindowView is the REAL Settings surface (a Settings scene: app menu
// "Settings…", Cmd-comma, the window-toolbar gear, and the palette all land
// here). It surfaces the highest-traffic preferences as a normal macOS
// settings form -- previously these lived only as a submenu of the TRAY
// dropdown, which made "change the default model" a two-click hunt behind the
// menu-bar icon. The tray submenu remains as a convenience mirror; both read
// the same @AppStorage keys, so there is no drift surface.
struct SettingsWindowView: View {
    @AppStorage(ChatModelPrefs.defaultKey) private var defaultModel = "default"
    @AppStorage(ChatModePrefs.defaultKey) private var defaultMode = "default"
    @AppStorage(ChatEffortPrefs.defaultKey) private var defaultEffort = "default"
    @AppStorage(ThemePrefs.modeKey) private var appearanceMode = "system"
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    @AppStorage(StatusPalette.styleKey) private var statusStyle = StatusPalette.style.rawValue
    @AppStorage("polaris.chatAllowElevated") private var allowElevated = false
    @State private var loginItemError: String?

    var body: some View {
        Form {
            Section("Chat defaults") {
                Picker("Default model", selection: $defaultModel) {
                    ForEach(ChatModelPrefs.all, id: \.self) { Text($0).tag($0) }
                }
                Picker("Default mode", selection: $defaultMode) {
                    ForEach(ChatModePrefs.all, id: \.self) { Text($0).tag($0) }
                }
                Picker("Default effort", selection: $defaultEffort) {
                    ForEach(ChatEffortPrefs.all, id: \.self) { Text($0).tag($0) }
                }
                Text("New chats start with these; each project can override them in its composer bar.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            Section("Chat security") {
                Toggle("Allow elevated tools (with per-tool approval)", isOn: $allowElevated)
                Text("Normally-blocked tools (git push, gh, curl, wget, WebFetch) will PROMPT for your Allow/Deny instead of being silently denied. The hard floor (history rewrite, ssh/scp/rsync, package publishers, cloud CLIs) stays blocked. Applies to new chat sessions; unattended agents are never affected.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            Section("Appearance") {
                Picker("Appearance", selection: $appearanceMode) {
                    ForEach(AppearanceMode.allCases, id: \.rawValue) { Text($0.label).tag($0.rawValue) }
                }
                Picker("Accent", selection: $accentName) {
                    ForEach(AccentChoice.allCases, id: \.rawValue) { Text($0.label).tag($0.rawValue) }
                }
                Picker("Status colors", selection: $statusStyle) {
                    ForEach(StatusPaletteStyle.allCases) { Text($0.label).tag($0.rawValue) }
                }
            }
            Section("System") {
                Toggle("Launch at Login", isOn: Binding(
                    get: { LoginItem.isEnabled },
                    set: { want in
                        do { try LoginItem.setEnabled(want); loginItemError = nil }
                        catch { loginItemError = error.localizedDescription }
                    }))
                if let e = loginItemError {
                    Text(e).font(.caption).foregroundStyle(.red)
                }
                Text("On-device AI: \(FoundationModelSupport.status().reason)")
                    .font(.caption).foregroundStyle(.secondary)
            }
        }
        .formStyle(.grouped)
        .frame(width: 440)
        .fixedSize(horizontal: false, vertical: true)
    }
}
