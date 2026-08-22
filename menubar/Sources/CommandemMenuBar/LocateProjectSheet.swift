import AppKit
import SwiftUI

// LocateProjectSheet repoints a project whose working_dir went missing (moved or
// renamed on disk -- the classic `commandem doctor` stale-dir case). The user
// browses to, or pastes, the project's new location; `commandem add <path>`
// re-reads that folder's manifest and overwrites the registry entry with the
// corrected working_dir. This closes the gap where doctor's auto-guess can't
// resolve a full-basename rename and there was no in-app way to fix it.
struct LocateProjectSheet: View {
    let projectName: String
    let oldPath: String
    let model: CommandemModel
    var onDone: () -> Void

    @State private var path = ""
    @State private var error: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Locate \(projectName)").font(.title2).bold()
            Text("Its folder is missing:\n\(oldPath)\n\nBrowse to (or paste) the project's new location. Commandem re-registers it from that folder's commandem.toml.")
                .font(.callout).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)

            HStack(spacing: 8) {
                TextField("/path/to/the/moved/project", text: $path)
                    .textFieldStyle(.roundedBorder)
                    .font(.system(.body, design: .monospaced))
                    .autocorrectionDisabled()
                Button("Browse…") { browse() }
            }

            if let error {
                Label(error, systemImage: "exclamationmark.triangle.fill")
                    .font(.callout).foregroundStyle(StatusPalette.warn)
                    .fixedSize(horizontal: false, vertical: true)
            }

            HStack {
                Spacer()
                Button("Cancel") { onDone() }
                    .keyboardShortcut(.cancelAction)
                Button("Repoint") { repoint() }
                    .buttonStyle(.borderedProminent)
                    .keyboardShortcut(.defaultAction)
                    .disabled(path.trimmingCharacters(in: .whitespaces).isEmpty)
            }
        }
        .padding(20)
        .frame(width: 470)
        // Pre-fill the old parent dir as a sensible browse/edit starting point.
        .onAppear { if path.isEmpty { path = (oldPath as NSString).deletingLastPathComponent } }
    }

    private func browse() {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = false
        panel.prompt = "Choose"
        panel.message = "Choose the project's folder"
        if !path.isEmpty { panel.directoryURL = URL(fileURLWithPath: path) }
        if panel.runModal() == .OK, let url = panel.url {
            path = url.path
            error = nil
        }
    }

    private func repoint() {
        let p = path.trimmingCharacters(in: .whitespaces)
        guard !p.isEmpty else { return }
        var isDir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: p, isDirectory: &isDir), isDir.boolValue else {
            error = "That folder doesn't exist."
            return
        }
        // `commandem add` reads the folder's manifest; require one so the repoint
        // resolves to a real project rather than erroring in the subprocess.
        guard commandemManifestExists(inDir: p) else {
            error = "No commandem.toml (or legacy polaris.toml) in that folder -- pick the project's root."
            return
        }
        model.runCaptured(["add", p], path: model.commandemPath,
                          success: "Repointed \(projectName) → \(p)",
                          failure: "Repoint failed",
                          refreshOnSuccess: true)
        onDone()
    }
}
