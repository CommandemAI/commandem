import AppKit
import SwiftUI

// PolarisApp is the macOS menubar shell entrypoint. The shell is
// deliberately thin — it consumes the Go CLI's `polaris stream` NDJSON
// output and shells back to `polaris` for dispatch verbs. All
// state/source/dispatch logic lives in the Go core.
//
// Current scope (v0.1 of the shell): scaffolding only. A status item
// + placeholder menu, no stream consumption yet. Next iteration wires
// in `polaris stream`, renders attention/active project rows, and adds
// per-row dispatch actions.
@main
struct PolarisApp: App {
    var body: some Scene {
        MenuBarExtra("polaris", systemImage: "star.fill") {
            MenuContent()
        }
        .menuBarExtraStyle(.menu)
    }
}

struct MenuContent: View {
    var body: some View {
        Text("polaris menubar (v0.1 scaffold)")
            .font(.system(size: 12, weight: .medium))

        Divider()

        Text("Stream wiring + attention list land in the next iteration.")
            .font(.system(size: 11))
            .foregroundStyle(.secondary)

        Divider()

        Button("Quit polaris menubar") {
            NSApplication.shared.terminate(nil)
        }
        .keyboardShortcut("q")
    }
}
