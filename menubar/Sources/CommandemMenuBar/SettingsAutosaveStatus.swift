import SwiftUI

// Quiet, editor-local store acceptance. No alerts, clocks or persistence in body.
// The UserDefaults adapters do not claim an eventual physical-disk/fsync result.
@MainActor
struct SettingsAutosaveStatus<Value: Equatable>: View {
    @ObservedObject var controller: SettingsAutosaveController<Value>

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            if controller.revision > 0 {
                switch controller.phase {
                case .saved:
                    Text("Saved").foregroundStyle(.secondary)
                case .editing:
                    Text("Not saved yet").foregroundStyle(.secondary)
                case .saving:
                    Text("Saving…").foregroundStyle(.secondary)
                case .failed:
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Text("Not saved. " + (controller.errorMessage ?? "Try again."))
                            .foregroundStyle(.red)
                            .fixedSize(horizontal: false, vertical: true)
                        Button("Retry") { controller.retry() }
                            .buttonStyle(.borderless)
                    }
                }
            }
        }
        .font(.caption)
        .accessibilityIdentifier("settings.autosave.status")
    }
}
