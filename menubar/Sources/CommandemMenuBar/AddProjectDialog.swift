import AppKit
import SwiftUI

struct AddProjectView: View {
    let model: CommandemModel
    /// Hands off to the guided "New project" wizard. This dialog only
    /// REGISTERS an existing directory, so without an escape hatch a user who
    /// hasn't created the project yet hits a dead end: they must cancel, find
    /// a differently-named command in another menu, and start over. Adding and
    /// creating are the same intent ("get this project into commandem") arriving
    /// from two different starting points, so the two dialogs link rather than
    /// making the user know which one they needed up front.
    var onCreateNew: (() -> Void)? = nil
    var onCreated: ((CreatedProjectOpenTarget) -> Void)? = nil
    @Environment(\.dismiss) private var dismiss

    @State private var dir = ""
    @State private var manifestText = ""
    @State private var loaded = false      // true once manifest text is in buffer
    @State private var working = false     // a subprocess (init/add) is in flight
    @State private var lastError: String?
    @State private var needsGit = false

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
            Text("Pick a project or documents folder, edit commandem.toml in place, then Register. No drop-to-editor required.")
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
            if needsGit {
                HStack {
                    Button("Install Command Line Tools") {
                        Task { await installCommandLineTools() }
                    }
                    .disabled(working)
                    LinkOpenWebLink(url: FirstRunDependency.commandLineToolsGuide) {
                        Text("Apple’s installation guide")
                    }
                    .buttonStyle(.link)
                }
            }

            HStack {
                if let onCreateNew {
                    Button {
                        dismiss()
                        onCreateNew()
                    } label: {
                        Label("Create a new project instead…", systemImage: "wand.and.stars")
                            .font(.callout)
                    }
                    .buttonStyle(.link)
                    .disabled(working)
                    .help("Create a documents workspace, blank project, website, or app from a template.")
                }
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
        chooseDirectory(message: "Choose the project or documents folder") { path in
            dir = path
        }
    }

    // loadOrScaffold runs `commandem init` if the manifest is absent
    // (idempotent: commandem init errors if it already exists, which
    // we treat as "already there, proceed to load"). Then reads the
    // file into manifestText so the user can edit it inline.
    private func loadOrScaffold() async {
        lastError = nil
        needsGit = false
        working = true
        defer { working = false }
        if !manifestExists {
            let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                              ["init", dir])
            if !r.ok {
                needsGit = FirstRunDependency.gitNeedsCommandLineTools(r.stderr)
                lastError = needsGit
                    ? "Git is unavailable. Install Apple’s Command Line Tools, then try again."
                    : "Scaffold failed: \(r.combined)"
                return
            }
        }
        do {
            manifestText = try String(contentsOfFile: manifestPath, encoding: .utf8)
        } catch {
            lastError = UserErrorText.describe(error, fallback: "Could not read the file.")
            return
        }
        loaded = true
    }

    private func installCommandLineTools() async {
        working = true
        defer { working = false }
        let result = await CommandemExec.captureRaw(
            binary: "/usr/bin/xcode-select", args: ["--install"], cwd: nil, timeout: 10)
        lastError = result.ok
            ? "Finish installing Command Line Tools in the macOS prompt, then try again."
            : "Could not open the Command Line Tools installer. Follow Apple’s installation guide."
    }

    private func register() async {
        lastError = nil
        // Snapshot actual registered roots before the first suspension. The
        // returned backend root (which may differ from this manifest folder)
        // determines whether this was already known, not a basename guess.
        let registrationContext = CreatedProjectRegistrationContext(projects: model.projects)
        working = true
        defer { working = false }
        // 1. Write the in-buffer edits to disk.
        do {
            try manifestText.write(toFile: manifestPath,
                                   atomically: true, encoding: .utf8)
        } catch {
            lastError = UserErrorText.describe(error, fallback: "Could not save the file.")
            return
        }
        // 2. Register the project (re-syncs the central registry from
        // the just-written manifest).
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                          ["add", dir, "--json"])
        if !r.ok {
            lastError = "commandem add failed: \(r.combined)"
            return
        }
        model.flash("Registered project at \(dir)")
        // Show it NOW rather than waiting on the next stream tick -- a brand-new
        // project's dir isn't in the stream's connect-time FS-watch set, so
        // without this pull it could sit invisible until the app relaunched.
        model.refreshProjectsFromStatus()
        if let target = CreatedProjectRegistrationReceipt.target(from: r.output) {
            if !registrationContext.wasKnown(target) { onCreated?(target) }
        } else {
            model.flash("Registered project, but the backend returned no valid project identity")
        }
        dismiss()
    }
}
