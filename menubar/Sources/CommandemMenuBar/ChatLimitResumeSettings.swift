import Combine
import Foundation
import SwiftUI

enum ChatLimitResumeSettingsFailure: Error, LocalizedError {
    case writeUnconfirmed, newerSettingsAccepted

    var errorDescription: String? {
        switch self {
        case .writeUnconfirmed:
            return "Could not confirm the save. Your choice is kept; Retry."
        case .newerSettingsAccepted:
            return "Saved settings changed before confirmation. Your choice is kept; Retry."
        }
    }
}

// Stable ownership keeps the generic autosave draft separate from its accepted
// defaults mirror. Only the narrow control below observes draft changes.
@MainActor
final class ChatLimitResumeSettingsModel: ObservableObject {
    typealias Capture = @MainActor (String?, [String], TimeInterval) async -> CommandemExec.Result

    private final class CommandPath {
        var value: String?
        init(_ value: String?) { self.value = value }
    }

    let controller: SettingsAutosaveController<Bool>
    private let commandPath: CommandPath
    private let defaults: UserDefaults

    init(commandemPath: String?, defaults suppliedDefaults: UserDefaults? = nil,
         sync suppliedSync: PrefsSync? = nil, capture suppliedCapture: Capture? = nil) {
        let defaults = suppliedDefaults ?? TestPrefsOverride.defaults
        self.defaults = defaults
        let sync = suppliedSync ?? PrefsSync.shared
        let path = CommandPath(commandemPath)
        commandPath = path
        let capture: Capture = suppliedCapture ?? { path, arguments, timeout in
            await CommandemExec.capture(commandemPath: path, arguments, timeout: timeout)
        }
        controller = SettingsAutosaveController(
            initialValue: defaults.object(forKey: ChatLimitResumePrefs.defaultKey) as? Bool ?? true,
            writer: { enabled in
                let expectedRevision = sync.autoResumeAfterLimitRevision
                let result = await capture(path.value,
                    ["prefs", "auto_resume_after_limit", enabled ? "true" : "false"], 12)
                guard result.ok else { throw ChatLimitResumeSettingsFailure.writeUnconfirmed }
                guard sync.acknowledgeAutoResumeAfterLimit(enabled, expectedRevision: expectedRevision,
                                                         defaults: defaults) else {
                    throw ChatLimitResumeSettingsFailure.newerSettingsAccepted
                }
            })
    }

    func updateCommandemPath(_ path: String?) { commandPath.value = path }

    // Launch adoption can arrive after Settings opens. Hydrate only a pristine
    // editor; the generic controller refuses to replace an edited/failed draft.
    func hydrateFromAcceptedMirror() {
        let value = defaults.object(forKey: ChatLimitResumePrefs.defaultKey) as? Bool ?? true
        guard controller.draft != value || controller.persisted != value else { return }
        controller.hydrate(value)
    }
}

@MainActor
struct ChatLimitResumeSettings: View {
    let commandemPath: String?
    @StateObject private var model: ChatLimitResumeSettingsModel

    init(commandemPath: String?) {
        self.commandemPath = commandemPath
        _model = StateObject(wrappedValue: ChatLimitResumeSettingsModel(commandemPath: commandemPath))
    }

    var body: some View {
        ChatLimitResumeSettingsControl(controller: model.controller)
            .onAppear {
                model.updateCommandemPath(commandemPath)
                model.hydrateFromAcceptedMirror()
            }
            .onChange(of: commandemPath) { model.updateCommandemPath($0) }
            .onReceive(NotificationCenter.default.publisher(for: UserDefaults.didChangeNotification)) { _ in
                model.hydrateFromAcceptedMirror()
            }
    }
}

@MainActor
private struct ChatLimitResumeSettingsControl: View {
    @ObservedObject var controller: SettingsAutosaveController<Bool>

    private var enabled: Binding<Bool> {
        Binding(get: { controller.draft }, set: { controller.edit($0, kind: .discrete) })
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Toggle("Resume chats after a limit resets", isOn: enabled)
                .accessibilityIdentifier("settings.chat.autoResumeAfterLimit")
            Text("Continue interrupted replies when fresh usage confirms the allowance is available. Each tab can opt out. If usage is unavailable, the reply stays paused.")
                .font(.caption)
                .foregroundStyle(.secondary)
            SettingsAutosaveStatus(controller: controller)
        }
        .onDisappear { controller.flush() }
    }
}
