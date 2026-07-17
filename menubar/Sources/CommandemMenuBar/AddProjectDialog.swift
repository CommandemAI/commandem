import AppKit
import SwiftUI

struct AddProjectView: View {
    @ObservedObject var model: CommandemModel
    @Environment(\.dismiss) private var dismiss

    @State private var dir = ""
    @State private var manifestText = ""
    @State private var loaded = false      // true once manifest text is in buffer
    @State private var working = false     // a subprocess (init/add) is in flight
    @State private var lastError: String?

    private var manifestPath: String {
        guard !dir.isEmpty else { return "" }
        // Prefer the canonical commandem.toml; fall back to a legacy
        // polaris.toml if that's what an existing project carries; otherwise
        // default to commandem.toml (the name we scaffold a new one under).
        let canonical = (dir as NSString).appendingPathComponent("commandem.toml")
        let legacy = (dir as NSString).appendingPathComponent("polaris.toml")
        if FileManager.default.fileExists(atPath: canonical) { return canonical }
        if FileManager.default.fileExists(atPath: legacy) { return legacy }
        return canonical
    }

    private var manifestExists: Bool {
        !manifestPath.isEmpty &&
            FileManager.default.fileExists(atPath: manifestPath)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Add a project").font(.title2).bold()
            Text("Pick a code directory, edit the scaffolded commandem.toml in place, then Register. No drop-to-editor required.")
                .font(.callout).foregroundStyle(.secondary)

            HStack {
                TextField("Project directory", text: $dir)
                    .textFieldStyle(.roundedBorder)
                    .disabled(loaded || working)
                Button("Choose…") { chooseDir() }
                    .disabled(loaded || working)
            }

            if loaded {
                HStack(spacing: 6) {
                    Image(systemName: "doc.text").foregroundStyle(.secondary)
                    Text(manifestPath).font(.caption.monospaced())
                        .foregroundStyle(.secondary).textSelection(.enabled)
                        .lineLimit(1).truncationMode(.middle)
                    Spacer()
                }
                // Real tree-sitter source editor, TOML-highlighted + TOML-safe.
                CommandemSourceEditor(text: $manifestText, languageHint: "toml")
                    // Greedy above the floor -- NEVER a floor-only/banded flex
                    // frame here: CodeEditSourceEditor wraps an NSScrollView
                    // whose fitting size depends on its current bounds, and a
                    // flex band consults that answer per layout pass -- the
                    // ComposerField render-storm recipe (see its sizeThatFits).
                    .frame(minHeight: 240, maxHeight: .infinity)
                    .overlay(RoundedRectangle(cornerRadius: Radius.sm)
                        .stroke(Color.secondary.opacity(0.3)))
            }

            if let err = lastError {
                Text(err).font(.caption).foregroundStyle(.red)
            }

            HStack {
                Spacer()
                Button("Cancel") { dismiss() }
                    .disabled(working)
                if loaded {
                    Button("Register") {
                        Task { await register() }
                    }
                    .keyboardShortcut(.defaultAction)
                    .disabled(working ||
                        manifestText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                } else {
                    Button(manifestExists ? "Edit & Register" : "Scaffold & Edit") {
                        Task { await loadOrScaffold() }
                    }
                    .keyboardShortcut(.defaultAction)
                    .disabled(working ||
                        dir.trimmingCharacters(in: .whitespaces).isEmpty)
                }
                if working { ProgressView().controlSize(.small) }
            }
        }
        .padding(20)
        .frame(minWidth: 620, idealWidth: 620)
    }

    private func chooseDir() {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.allowsMultipleSelection = false
        panel.prompt = "Choose"
        panel.message = "Choose the project's code directory"
        if panel.runModal() == .OK, let url = panel.url {
            dir = url.path
        }
    }

    // loadOrScaffold runs `commandem init` if the manifest is absent
    // (idempotent: commandem init errors if it already exists, which
    // we treat as "already there, proceed to load"). Then reads the
    // file into manifestText so the user can edit it inline.
    private func loadOrScaffold() async {
        lastError = nil
        working = true
        defer { working = false }
        if !manifestExists {
            let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                              ["init", dir])
            if !r.ok {
                lastError = "scaffold failed: \(r.combined)"
                return
            }
        }
        do {
            manifestText = try String(contentsOfFile: manifestPath, encoding: .utf8)
        } catch {
            lastError = "read failed: \(error.localizedDescription)"
            return
        }
        loaded = true
    }

    private func register() async {
        lastError = nil
        working = true
        defer { working = false }
        // 1. Write the in-buffer edits to disk.
        do {
            try manifestText.write(toFile: manifestPath,
                                   atomically: true, encoding: .utf8)
        } catch {
            lastError = "write failed: \(error.localizedDescription)"
            return
        }
        // 2. Register the project (re-syncs the central registry from
        // the just-written manifest).
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                          ["add", dir])
        if !r.ok {
            lastError = "commandem add failed: \(r.combined)"
            return
        }
        model.flash("Registered project at \(dir)")
        dismiss()
    }
}
