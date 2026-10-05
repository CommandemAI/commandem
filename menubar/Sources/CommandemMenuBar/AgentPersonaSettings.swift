import SwiftUI

/// One `.claude/agents/*.md` entry: a persona (instructions + tool
/// allowlist + model) -- NOT the role bindings in RolesSettings.swift
/// (super/worker/research/trivial, which pick WHICH model answers a
/// request) and NOT the security directive bundle (Guardrail profile,
/// DirectivesSettingsPane -- which picks HOW permissive a run is). Mission
/// 660's Agents center: the menubar never parses or writes the markdown
/// itself ("the shell owns no business logic"); every read/write shells
/// `commandem agents` (cmd/commandem/agents.go), which already reads and
/// writes the same shared-core frontmatter format `.claude/agents` and
/// VS Code's `.github/agents` both use, so a persona authored here is
/// immediately usable from raw `claude` or VS Code too.
struct AgentPersonaFile: Decodable, Equatable, Identifiable {
    let path: String
    let name: String
    let description: String
    var model: String? = nil
    var tools: [String]? = nil
    var id: String { path }
    var toolsText: String { (tools ?? []).joined(separator: ", ") }
}

struct AgentPersonaProjectEntry: Decodable, Equatable {
    let project: String
    let dir: String
    var agents: [AgentPersonaFile]? = nil
}

/// The editable fields of one persona, as the sheet holds them.
struct AgentPersonaDraft: Equatable, Sendable {
    var name: String
    var description: String
    var model: String
    var tools: [String]
    var instructions: String
}

enum AgentInstructionsLoad: Equatable, Sendable {
    case loading
    case loaded(String)
    case failed(String)
}

@MainActor @Observable
final class AgentPersonaSettingsModel {
    private(set) var agents: [AgentPersonaFile] = []
    private(set) var error = ""
    private(set) var saving = false
    private var generation = 0

    static let railEntry = "Agents"

    func reload(path: String?, project: String) async {
        guard let path, !project.isEmpty else { agents = []; return }
        generation += 1
        let request = generation
        let result = await CommandemExec.capture(commandemPath: path, ["agents", project, "--json"])
        guard request == generation, !Task.isCancelled else { return }
        guard result.ok, let data = result.output.data(using: .utf8),
              let next = try? JSONDecoder().decode([AgentPersonaProjectEntry].self, from: data) else {
            agents = []
            error = result.ok ? "Unable to decode agents."
                : Self.failureText(result, fallback: "Listing personas failed.")
            return
        }
        agents = next.first?.agents ?? []
        if !error.isEmpty { error = "" }
    }

    /// Saves through `commandem agents`. Returns true on success (including an
    /// edit with nothing to change). On an edit only CHANGED fields are sent,
    /// because the Go side rewrites exactly the fields whose flags are present:
    /// an untouched body is never resent, and clearing the model sends an
    /// explicit `--model ""`, which removes the override.
    @discardableResult
    func save(path: String?, project: String, original: AgentPersonaDraft?,
              draft: AgentPersonaDraft) async -> Bool {
        guard let path, !saving else { return false }
        guard let args = Self.saveArgs(project: project, original: original, draft: draft) else {
            return true
        }
        saving = true
        defer { saving = false }
        let result = await CommandemExec.capture(commandemPath: path, args)
        guard result.ok else {
            error = Self.failureText(result, fallback: "Saving the persona failed.")
            return false
        }
        await reload(path: path, project: project)
        return true
    }

    /// The exact `commandem agents` argv for a save, or nil when an edit
    /// changes nothing. Pure, so the field-selection rules are unit-tested.
    nonisolated static func saveArgs(project: String, original: AgentPersonaDraft?,
                                     draft: AgentPersonaDraft) -> [String]? {
        guard let original else {
            var args = ["agents", project, "--create", draft.name,
                        "--description", draft.description]
            if !draft.model.isEmpty { args += ["--model", draft.model] }
            if !draft.tools.isEmpty { args += ["--tools", draft.tools.joined(separator: ",")] }
            if !draft.instructions.isEmpty { args += ["--instructions", draft.instructions] }
            return args
        }
        var changes: [String] = []
        if draft.description != original.description { changes += ["--description", draft.description] }
        if draft.model != original.model { changes += ["--model", draft.model] }
        if draft.tools != original.tools { changes += ["--tools", draft.tools.joined(separator: ",")] }
        if draft.instructions != original.instructions { changes += ["--instructions", draft.instructions] }
        guard !changes.isEmpty else { return nil }
        return ["agents", project, "--edit", original.name] + changes
    }

    /// The CLI reports failures on stderr; stdout is usually empty then.
    nonisolated static func failureText(_ result: CommandemExec.Result, fallback: String) -> String {
        let err = result.stderr.trimmingCharacters(in: .whitespacesAndNewlines)
        if !err.isEmpty { return err }
        let out = result.output.trimmingCharacters(in: .whitespacesAndNewlines)
        return out.isEmpty ? fallback : out
    }

    @discardableResult
    func delete(path: String?, project: String, name: String) async -> Bool {
        guard let path, !saving else { return false }
        saving = true
        defer { saving = false }
        let result = await CommandemExec.capture(commandemPath: path, ["agents", project, "--delete", name])
        guard result.ok else {
            error = Self.failureText(result, fallback: "Deleting the persona failed.")
            return false
        }
        await reload(path: path, project: project)
        return true
    }

    /// The full instructions body for editing -- reload()'s --json listing
    /// only carries name/description/model/tools, never the body. A failed
    /// read is reported as a failure, never as an empty body: the edit sheet
    /// must not let a load error turn into a Save that erases the file's body.
    static func loadInstructions(path: String?, project: String,
                                 name: String) async -> AgentInstructionsLoad {
        guard let path else { return .failed("commandem path not resolved yet.") }
        let result = await CommandemExec.capture(commandemPath: path,
            ["agents", project, "--show", name])
        guard result.ok else {
            return .failed(failureText(result, fallback: "Loading the instructions failed."))
        }
        return .loaded(result.output)
    }
}

struct AgentPersonaSettingsPane: View {
    let project: String
    let commandemPath: String?
    @State private var model = AgentPersonaSettingsModel()
    @State private var editing: AgentPersonaFile? = nil
    @State private var creating = false
    @State private var pendingDelete: AgentPersonaFile? = nil

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text("Personas").font(.headline)
                Spacer()
                Button {
                    creating = true
                } label: {
                    Label("New persona", systemImage: "plus")
                }
                .disabled(project.isEmpty || commandemPath == nil)
            }
            if project.isEmpty {
                Text("Pick a project above to manage its personas.")
                    .font(.callout).foregroundStyle(.secondary)
            } else if model.agents.isEmpty && model.error.isEmpty {
                Text("No personas yet in this project's .claude/agents/.")
                    .font(.callout).foregroundStyle(.secondary)
            } else {
                GroupBox {
                    VStack(alignment: .leading, spacing: 0) {
                        ForEach(Array(model.agents.enumerated()), id: \.element.id) { index, agent in
                            if index > 0 { Divider() }
                            agentRow(agent)
                        }
                    }
                }
            }
            if !model.error.isEmpty { Text(model.error).font(.caption).foregroundStyle(.red) }
        }
        .task(id: project) { await model.reload(path: commandemPath, project: project) }
        .sheet(item: $editing) { agent in
            AgentPersonaEditSheet(project: project, commandemPath: commandemPath,
                                  model: model, existing: agent)
        }
        .sheet(isPresented: $creating) {
            AgentPersonaEditSheet(project: project, commandemPath: commandemPath,
                                  model: model, existing: nil)
        }
        .alert("Delete persona?", isPresented: Binding(
            get: { pendingDelete != nil }, set: { if !$0 { pendingDelete = nil } })) {
            Button("Cancel", role: .cancel) { pendingDelete = nil }
            Button("Delete", role: .destructive) {
                if let name = pendingDelete?.name {
                    Task { await model.delete(path: commandemPath, project: project, name: name) }
                }
                pendingDelete = nil
            }
        } message: {
            Text("This removes \(pendingDelete?.name ?? "")'s .claude/agents file. This cannot be undone.")
        }
    }

    private func agentRow(_ agent: AgentPersonaFile) -> some View {
        HStack(alignment: .top) {
            VStack(alignment: .leading, spacing: 3) {
                Text(agent.name).font(.body.weight(.medium))
                Text(agent.description).font(.caption).foregroundStyle(.secondary).lineLimit(2)
                HStack(spacing: 8) {
                    if let model = agent.model, !model.isEmpty {
                        Label(model, systemImage: "cpu").font(.caption2).foregroundStyle(.secondary)
                    }
                    if !agent.toolsText.isEmpty {
                        Label(agent.toolsText, systemImage: "wrench.and.screwdriver")
                            .font(.caption2).foregroundStyle(.secondary).lineLimit(1)
                    }
                }
            }
            Spacer()
            Button("Edit") { editing = agent }.buttonStyle(.link)
            Button(role: .destructive) { pendingDelete = agent } label: {
                Image(systemName: "trash")
            }.buttonStyle(.plain)
        }
        .padding(10)
        .disabled(model.saving)
    }
}

/// Create/edit sheet. `existing == nil` means create (name is editable and
/// becomes the new file's identity); otherwise name is shown read-only --
/// renaming is the separate `--rename` verb with its own file-move
/// semantics, not something this sheet conflates with an edit. When editing,
/// Save stays disabled until the instructions body has actually loaded: a
/// failed read shows its error and a Retry, never an empty editor.
private struct AgentPersonaEditSheet: View {
    let project: String
    let commandemPath: String?
    let model: AgentPersonaSettingsModel
    let existing: AgentPersonaFile?

    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var description = ""
    @State private var modelText = ""
    @State private var toolsText = ""
    @State private var instructions = ""
    @State private var load: AgentInstructionsLoad = .loading
    @State private var saveError = ""

    private var isCreate: Bool { existing == nil }
    private var bodyReady: Bool {
        if isCreate { return true }
        if case .loaded = load { return true }
        return false
    }
    private var canSave: Bool {
        bodyReady
            && !name.trimmingCharacters(in: .whitespaces).isEmpty
            && !description.trimmingCharacters(in: .whitespaces).isEmpty
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(isCreate ? "New persona" : "Edit \(existing?.name ?? "")")
                .font(.headline)
            if isCreate {
                TextField("Name (e.g. reviewer)", text: $name)
            }
            TextField("Description", text: $description)
            TextField("Model (optional; clear to remove an override)", text: $modelText)
            TextField("Tools, comma-separated (optional, e.g. Read, Grep, Bash)", text: $toolsText)
            Text("Instructions").font(.caption).foregroundStyle(.secondary)
            instructionsEditor
            if !saveError.isEmpty { Text(saveError).font(.caption).foregroundStyle(.red) }
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                Button(isCreate ? "Create" : "Save") { save() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(!canSave || model.saving)
            }
        }
        .padding(20)
        .frame(width: 520)
        .task {
            guard let existing else { load = .loaded(""); return }
            name = existing.name
            description = existing.description
            modelText = existing.model ?? ""
            toolsText = existing.toolsText
            await loadBody(existing.name)
        }
    }

    @ViewBuilder private var instructionsEditor: some View {
        switch load {
        case .loading:
            ProgressView().frame(maxWidth: .infinity, minHeight: 160)
        case .failed(let message):
            VStack(alignment: .leading, spacing: 8) {
                Text("Could not load this persona's instructions, so saving is disabled to avoid replacing them.")
                    .font(.callout)
                Text(message).font(.caption).foregroundStyle(.red)
                Button("Retry") {
                    if let existing { Task { await loadBody(existing.name) } }
                }
            }
            .frame(maxWidth: .infinity, minHeight: 160, alignment: .topLeading)
        case .loaded:
            TextEditor(text: $instructions)
                .font(.system(.body, design: .monospaced))
                .frame(minHeight: 220)
                .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator))
        }
    }

    private func loadBody(_ agentName: String) async {
        load = .loading
        let result = await AgentPersonaSettingsModel.loadInstructions(
            path: commandemPath, project: project, name: agentName)
        if case .loaded(let text) = result { instructions = text }
        load = result
    }

    private func draft() -> AgentPersonaDraft {
        AgentPersonaDraft(
            name: name.trimmingCharacters(in: .whitespaces),
            description: description,
            model: modelText.trimmingCharacters(in: .whitespaces),
            tools: Self.parseTools(toolsText),
            instructions: instructions)
    }

    /// The persona as loaded, for change detection. Built only once the body
    /// has loaded, so `instructions` is the file's real body.
    private func original() -> AgentPersonaDraft? {
        guard let existing, case .loaded(let body) = load else { return nil }
        return AgentPersonaDraft(name: existing.name, description: existing.description,
                                 model: existing.model ?? "", tools: existing.tools ?? [],
                                 instructions: body)
    }

    static func parseTools(_ text: String) -> [String] {
        text.split(separator: ",").map { $0.trimmingCharacters(in: .whitespaces) }
            .filter { !$0.isEmpty }
    }

    private func save() {
        guard canSave else { return }
        let original = original()
        // An edit must never fall through to the create path.
        if !isCreate && original == nil { return }
        Task {
            let ok = await model.save(path: commandemPath, project: project,
                                      original: original, draft: draft())
            if ok { dismiss() } else { saveError = model.error }
        }
    }
}
