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
            error = result.ok ? "Unable to decode agents." : result.output
            return
        }
        agents = next.first?.agents ?? []
        if !error.isEmpty { error = "" }
    }

    /// name is immutable once created (rename is the separate `--rename`
    /// verb, out of scope for the create/edit sheet); every other field
    /// may be empty, which createAgent/editAgent treat as "not set" /
    /// "unchanged" on the Go side.
    @discardableResult
    func save(path: String?, project: String, editing existingName: String?,
              name: String, description: String, model: String, tools: [String],
              instructions: String) async -> Bool {
        guard let path, !saving else { return false }
        saving = true
        defer { saving = false }
        var args = ["agents", project]
        args += existingName != nil ? ["--edit", existingName!] : ["--create", name]
        args += ["--description", description, "--instructions", instructions]
        if !model.isEmpty { args += ["--model", model] }
        args += ["--tools", tools.joined(separator: ",")]
        let result = await CommandemExec.capture(commandemPath: path, args)
        guard result.ok else { error = result.output; return false }
        await reload(path: path, project: project)
        return true
    }

    @discardableResult
    func delete(path: String?, project: String, name: String) async -> Bool {
        guard let path, !saving else { return false }
        saving = true
        defer { saving = false }
        let result = await CommandemExec.capture(commandemPath: path, ["agents", project, "--delete", name])
        guard result.ok else { error = result.output; return false }
        await reload(path: path, project: project)
        return true
    }

    /// The full instructions body for editing -- reload()'s --json listing
    /// only carries name/description/model/tools (the LISTING shape), never
    /// the body, so opening the edit sheet for an existing persona needs its
    /// own read. --json's `path` field is a host filesystem path the
    /// sandboxed menubar should not read directly; `--show` is the
    /// dedicated read-only round trip through commandem instead.
    static func loadInstructions(path: String?, project: String, name: String) async -> String? {
        guard let path else { return nil }
        let result = await CommandemExec.capture(commandemPath: path,
            ["agents", project, "--show", name])
        return result.ok ? result.output : nil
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
/// semantics, not something this sheet conflates with an edit.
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
    @State private var loadingInstructions = false
    @State private var saveError = ""

    private var isCreate: Bool { existing == nil }
    private var canSave: Bool {
        !name.trimmingCharacters(in: .whitespaces).isEmpty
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
            TextField("Model (optional)", text: $modelText)
            TextField("Tools, comma-separated (optional, e.g. Read, Grep, Bash)", text: $toolsText)
            Text("Instructions").font(.caption).foregroundStyle(.secondary)
            if loadingInstructions {
                ProgressView().frame(maxWidth: .infinity, minHeight: 160)
            } else {
                TextEditor(text: $instructions)
                    .font(.system(.body, design: .monospaced))
                    .frame(minHeight: 220)
                    .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator))
            }
            if !saveError.isEmpty { Text(saveError).font(.caption).foregroundStyle(.red) }
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                Button(isCreate ? "Create" : "Save") { save() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(!canSave || loadingInstructions || model.saving)
            }
        }
        .padding(20)
        .frame(width: 520)
        .task {
            guard let existing else { return }
            name = existing.name
            description = existing.description
            modelText = existing.model ?? ""
            toolsText = existing.toolsText
            loadingInstructions = true
            instructions = await AgentPersonaSettingsModel.loadInstructions(
                path: commandemPath, project: project, name: existing.name) ?? ""
            loadingInstructions = false
        }
    }

    private func save() {
        Task {
            let tools = toolsText.split(separator: ",").map { $0.trimmingCharacters(in: .whitespaces) }
                .filter { !$0.isEmpty }
            let ok = await model.save(path: commandemPath, project: project,
                editing: existing?.name, name: name, description: description,
                model: modelText, tools: tools, instructions: instructions)
            if ok { dismiss() } else { saveError = model.error }
        }
    }
}
