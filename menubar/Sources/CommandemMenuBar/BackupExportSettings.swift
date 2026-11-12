import AppKit
import SwiftUI

// Backup & Export settings: the GUI surface for commandem's import/export -- the
// whole-state `backup` verb (surfaced in the app for the first time) and the
// per-workspace bundle (`workspace export/import`). Shell-the-CLI, no business
// logic Swift-side: the panels pick a file and hand the path to the verb.
struct BackupExportSection: View {
    let model: CommandemModel
    @State private var workspaces: [WorkspaceInfo] = []
    @State private var selectedWS = ""
    @State private var status = ""
    @State private var busy = false

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Button("Back up everything…") { backupAll() }.disabled(busy)
                if busy { ProgressView().controlSize(.small) }
                Spacer()
            }
            Text("Saves your project registry, roadmaps, memory and settings to one archive file you can move to another Mac.")
                .font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                .help("To restore, run in a terminal: commandem backup --restore <file>")

            Divider()

            HStack {
                Picker("Workspace", selection: $selectedWS) {
                    Text("(pick one)").tag("")
                    ForEach(workspaces) { Text("\($0.name) (\($0.count))").tag($0.name) }
                }.frame(maxWidth: 260)
                Button("Export…") { exportWorkspace() }.disabled(busy || selectedWS.isEmpty)
                Button("Import…") { importWorkspace() }.disabled(busy)
            }
            Text("Export ONE workspace as a portable bundle -- its projects, their roadmaps + comment threads, and scoped memory (chats excluded). Import merges a bundle back conservatively (never clobbers an existing roadmap).")
                .font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)

            if !status.isEmpty {
                Text(status).font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .task { await reload() }
    }

    private func reload() async {
        let (i, a) = await WorkspaceStore.list(commandemPath: model.commandemPath)
        workspaces = i
        if selectedWS.isEmpty { selectedWS = a }
    }

    private func backupAll() {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = "commandem-backup.tar.gz"
        panel.message = "Where to save the full commandem backup"
        guard panel.runModal() == .OK, let url = panel.url else { return }
        run(["backup", "--output", url.path], ok: "Backed up all state → \(url.lastPathComponent)")
    }

    private func exportWorkspace() {
        let panel = NSSavePanel()
        panel.allowedContentTypes = [.json]
        panel.nameFieldStringValue = "\(selectedWS)-workspace.json"
        panel.message = "Where to save the \(selectedWS) workspace bundle"
        guard panel.runModal() == .OK, let url = panel.url else { return }
        run(["workspace", "export", selectedWS, "--output", url.path],
            ok: "Exported \(selectedWS) → \(url.lastPathComponent)")
    }

    private func importWorkspace() {
        let panel = NSOpenPanel()
        panel.allowedContentTypes = [.json]
        panel.allowsMultipleSelection = false
        panel.message = "Choose a commandem workspace bundle (.json)"
        guard panel.runModal() == .OK, let url = panel.url else { return }
        run(["workspace", "import", url.path], ok: "") // the CLI prints its own summary
    }

    private func run(_ args: [String], ok: String) {
        Task {
            busy = true
            let r = await CommandemExec.capture(commandemPath: model.commandemPath, args)
            let out = r.output.trimmingCharacters(in: .whitespacesAndNewlines)
            status = r.ok ? (ok.isEmpty ? out : ok)
                          : "Failed: \(out.isEmpty ? "see the terminal for details" : out)"
            await reload()
            busy = false
        }
    }
}
