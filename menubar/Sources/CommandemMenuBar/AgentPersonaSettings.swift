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
    /// "github" for a VS Code .github/agents file, which the CLI lists but
    /// never rewrites; nil for the editable set.
    var source: String? = nil
    var readOnly: Bool? = nil
    var id: String { path }
    var toolsText: String { (tools ?? []).joined(separator: ", ") }
    var isReadOnly: Bool { readOnly ?? false }
    /// A row from the shared persona library (`<support>/agents`), listed
    /// through a project with `--with-shared`. It is read-only THROUGH the
    /// project but editable in the library itself; a project file of the same
    /// name wins and never appears here as shared.
    var isShared: Bool { source == "shared" }
    /// A read-only VS Code `.github/agents` file (not the shared library).
    var isVSCode: Bool { isReadOnly && !isShared }

    enum CodingKeys: String, CodingKey {
        case path, name, description, model, tools, source
        case readOnly = "read_only"
    }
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
    /// The project the current `agents` list belongs to, so the pane can tell
    /// "loaded and empty" from "not loaded yet".
    private(set) var loadedProject: String? = nil
    /// Informational result of the last starter batch (not an error).
    private(set) var notice = ""
    private(set) var saving = false
    private var generation = 0

    static let railEntry = "Agents"

    /// Snapshot-harness seeding: a loaded list with no CLI round trip.
    func seedFixture(project: String, agents: [AgentPersonaFile]) {
        self.agents = agents
        loadedProject = project
    }

    func reload(path: String?, project: String) async {
        guard let path, !project.isEmpty else { agents = []; return }
        generation += 1
        let request = generation
        let result = await CommandemExec.capture(commandemPath: path, Self.listArgs(project: project))
        guard request == generation, !Task.isCancelled else { return }
        guard result.ok, let data = result.output.data(using: .utf8),
              let next = try? JSONDecoder().decode([AgentPersonaProjectEntry].self, from: data) else {
            agents = []
            error = result.ok ? "Unable to decode agents."
                : Self.failureText(result, fallback: "Listing personas failed.")
            return
        }
        agents = next.first?.agents ?? []
        loadedProject = project
        if !error.isEmpty { error = "" }
    }

    /// The listing argv: the project's files plus the shared library's
    /// personas the project does not name (project files win by name).
    nonisolated static func listArgs(project: String) -> [String] {
        ["agents", project, "--with-shared", "--json"]
    }

    /// Where a persona verb points: the project, or the shared library.
    nonisolated static func scopeArgs(project: String, shared: Bool) -> [String] {
        shared ? ["agents", "--shared"] : ["agents", project]
    }

    nonisolated static func deleteArgs(project: String, name: String, shared: Bool) -> [String] {
        // The app confirms in its own alert, so the CLI prompt is answered.
        scopeArgs(project: project, shared: shared) + ["--delete", name] + (shared ? ["--yes"] : [])
    }

    nonisolated static func showArgs(project: String, name: String, shared: Bool) -> [String] {
        scopeArgs(project: project, shared: shared) + ["--show", name]
    }

    /// Saves through `commandem agents`. Returns true on success (including an
    /// edit with nothing to change). On an edit only CHANGED fields are sent,
    /// because the Go side rewrites exactly the fields whose flags are present:
    /// an untouched body is never resent, and clearing the model sends an
    /// explicit `--model ""`, which removes the override.
    @discardableResult
    func save(path: String?, project: String, original: AgentPersonaDraft?,
              draft: AgentPersonaDraft, shared: Bool = false) async -> Bool {
        guard let path, !saving else { return false }
        guard let args = Self.saveArgs(project: project, original: original, draft: draft, shared: shared) else {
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
                                     draft: AgentPersonaDraft, shared: Bool = false) -> [String]? {
        let scope = scopeArgs(project: project, shared: shared)
        guard let original else {
            var args = scope + ["--create", draft.name,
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
        return scope + ["--edit", original.name] + changes
    }

    /// The CLI reports failures on stderr; stdout is usually empty then.
    nonisolated static func failureText(_ result: CommandemExec.Result, fallback: String) -> String {
        let err = result.stderr.trimmingCharacters(in: .whitespacesAndNewlines)
        if !err.isEmpty { return err }
        let out = result.output.trimmingCharacters(in: .whitespacesAndNewlines)
        return out.isEmpty ? fallback : out
    }

    @discardableResult
    func delete(path: String?, project: String, name: String, shared: Bool = false) async -> Bool {
        guard let path, !saving else { return false }
        saving = true
        defer { saving = false }
        let result = await CommandemExec.capture(commandemPath: path,
            Self.deleteArgs(project: project, name: name, shared: shared))
        guard result.ok else {
            error = Self.failureText(result, fallback: "Deleting the persona failed.")
            return false
        }
        await reload(path: path, project: project)
        return true
    }

    /// Creates each starter in order. A name the project already uses is
    /// skipped (the CLI refuses to overwrite), and any other failure stops
    /// the batch and is reported. Returns the names actually created.
    @discardableResult
    func addStarters(path: String?, project: String,
                     drafts: [AgentPersonaDraft]) async -> [String] {
        guard let path, !saving else { return [] }
        saving = true
        defer { saving = false }
        let taken = Set(agents.map { $0.name.lowercased() })
        var created: [String] = []
        var skipped: [String] = []
        for draft in drafts {
            // Any existing name is kept, including a read-only VS Code
            // persona a new file would otherwise shadow.
            if taken.contains(draft.name.lowercased()) {
                skipped.append(draft.name)
                continue
            }
            guard let args = Self.saveArgs(project: project, original: nil, draft: draft) else { continue }
            let result = await CommandemExec.capture(commandemPath: path, args)
            guard result.ok else {
                error = Self.failureText(result, fallback: "Adding \(draft.name) failed.")
                break
            }
            created.append(draft.name)
        }
        await reload(path: path, project: project)
        notice = skipped.isEmpty ? "" : "Kept the existing \(skipped.joined(separator: ", "))."
        return created
    }

    /// The full instructions body for editing -- reload()'s --json listing
    /// only carries name/description/model/tools, never the body. A failed
    /// read is reported as a failure, never as an empty body: the edit sheet
    /// must not let a load error turn into a Save that erases the file's body.
    static func loadInstructions(path: String?, project: String,
                                 name: String, shared: Bool = false) async -> AgentInstructionsLoad {
        guard let path else { return .failed("commandem path not resolved yet.") }
        let result = await CommandemExec.capture(commandemPath: path,
            showArgs(project: project, name: name, shared: shared))
        guard result.ok else {
            return .failed(failureText(result, fallback: "Loading the instructions failed."))
        }
        return .loaded(result.output)
    }
}

/// What the persona sheet is opened for. Duplicate starts a create from an
/// existing persona's fields; for a read-only VS Code persona the suggested
/// name is its own, which makes the new .claude file the editable copy.
struct AgentPersonaSheetRequest: Identifiable {
    enum Kind { case create, edit, duplicate }
    let id = UUID()
    let kind: Kind
    var source: AgentPersonaFile? = nil
    var suggestedName = ""

    static func duplicate(of agent: AgentPersonaFile) -> AgentPersonaSheetRequest {
        AgentPersonaSheetRequest(kind: .duplicate, source: agent,
                                 suggestedName: agent.isReadOnly ? agent.name : agent.name + "-copy")
    }
}

struct AgentPersonaSettingsPane: View {
    let project: String
    let commandemPath: String?
    @State private var model = AgentPersonaSettingsModel()
    @State private var sheet: AgentPersonaSheetRequest? = nil
    @State private var pendingDelete: AgentPersonaFile? = nil
    @State private var showStarters = false
    @State private var showBuilder = false
    /// Read once per mount, never observed: the picker auto-opens only for a
    /// project with no editable personas until the user adds or skips once.
    @State private var onboardingDone = true

    static let onboardingKey = "commandem.agentsOnboardingDone"
    private let fixture: Bool
    private let fixtureWorkType: AgentWorkType?
    /// Harness-only (LiveSnapshot): open the Agent Builder sheet as soon as
    /// this pane's own listing has loaded, so a scripted live capture can
    /// reach the sheet without synthesizing clicks through two levels of
    /// window (Profiles -> Personas -> Agent Builder).
    private let autoOpenBuilder: Bool

    init(project: String, commandemPath: String?, autoOpenBuilder: Bool = false) {
        self.project = project
        self.commandemPath = commandemPath
        fixture = false
        fixtureWorkType = nil
        self.autoOpenBuilder = autoOpenBuilder
    }

    /// Snapshot harness: render a seeded list (and optionally the starter
    /// picker with a work type chosen) without shelling the CLI.
    init(fixtureProject: String, agents: [AgentPersonaFile], starterWorkType: AgentWorkType? = nil) {
        project = fixtureProject
        commandemPath = nil
        fixture = true
        fixtureWorkType = starterWorkType
        autoOpenBuilder = false
        let seeded = AgentPersonaSettingsModel()
        seeded.seedFixture(project: fixtureProject, agents: agents)
        _model = State(initialValue: seeded)
        _showStarters = State(initialValue: starterWorkType != nil)
    }

    private var editableCount: Int { model.agents.filter { !$0.isReadOnly }.count }
    private var pickerVisible: Bool {
        guard !project.isEmpty, model.loadedProject == project else { return false }
        return showStarters || (!onboardingDone && editableCount == 0)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text("Personas").font(.headline)
                Spacer()
                Button("Starter personas…") { showStarters = true }
                    .disabled(project.isEmpty || commandemPath == nil || pickerVisible)
                Button("Agent Builder…") { showBuilder = true }
                    .disabled(project.isEmpty || commandemPath == nil)
                Button {
                    sheet = AgentPersonaSheetRequest(kind: .create)
                } label: {
                    Label("New persona", systemImage: "plus")
                }
                .disabled(project.isEmpty || commandemPath == nil)
            }
            if project.isEmpty {
                Text("Pick a project above to manage its personas.")
                    .font(.callout).foregroundStyle(.secondary)
            } else {
                if pickerVisible {
                    AgentStarterPicker(saving: model.saving, initialWorkType: fixtureWorkType, onAdd: { drafts in
                        Task {
                            await model.addStarters(path: commandemPath, project: project, drafts: drafts)
                            finishOnboarding()
                        }
                    }, onSkip: finishOnboarding)
                }
                if model.agents.isEmpty && model.error.isEmpty && !pickerVisible {
                    Text("No personas yet in this project's .claude/agents/.")
                        .font(.callout).foregroundStyle(.secondary)
                } else if !model.agents.isEmpty {
                    GroupBox {
                        VStack(alignment: .leading, spacing: 0) {
                            ForEach(Array(model.agents.enumerated()), id: \.element.id) { index, agent in
                                if index > 0 { Divider() }
                                agentRow(agent)
                            }
                        }
                    }
                }
            }
            if !model.notice.isEmpty { Text(model.notice).font(.caption).foregroundStyle(.secondary) }
            if !model.error.isEmpty { Text(model.error).font(.caption).foregroundStyle(.red) }
        }
        .task(id: project) {
            guard !fixture else { return }
            onboardingDone = UserDefaults.standard.bool(forKey: Self.onboardingKey)
            await model.reload(path: commandemPath, project: project)
            if autoOpenBuilder { showBuilder = true }
        }
        .sheet(item: $sheet) { request in
            AgentPersonaEditSheet(project: project, commandemPath: commandemPath,
                                  model: model, request: request)
        }
        .sheet(isPresented: $showBuilder) {
            if LiveSnapshot.enabled && LiveSnapshot.agentBuilderEditFixture {
                // Live harness only: the real assembled window with the Edit
                // tab open on an unsaved change (fixture data, no CLI writes).
                LiveSnapshot.agentBuilderEditSheet()
            } else {
                AgentBuilderSheet(project: project, commandemPath: commandemPath,
                                 existingAgents: model.agents) {
                    Task { await model.reload(path: commandemPath, project: project) }
                }
            }
        }
        .alert("Delete persona?", isPresented: Binding(
            get: { pendingDelete != nil }, set: { if !$0 { pendingDelete = nil } })) {
            Button("Cancel", role: .cancel) { pendingDelete = nil }
            Button("Delete", role: .destructive) {
                if let name = pendingDelete?.name {
                    let shared = pendingDelete?.isShared ?? false
                    Task { await model.delete(path: commandemPath, project: project, name: name, shared: shared) }
                }
                pendingDelete = nil
            }
        } message: {
            Text(pendingDelete?.isShared == true
                 ? "This removes \(pendingDelete?.name ?? "") from the shared library, so every project that relies on it loses it. A project persona of the same name is not touched. This cannot be undone."
                 : "This removes \(pendingDelete?.name ?? "")'s .claude/agents file and, if it was built in the Agent Builder, its definition and every other file Commandem generated from it. Files written by hand are left in place. This cannot be undone.")
        }
    }

    private func finishOnboarding() {
        UserDefaults.standard.set(true, forKey: Self.onboardingKey)
        onboardingDone = true
        showStarters = false
    }

    private func agentRow(_ agent: AgentPersonaFile) -> some View {
        HStack(alignment: .top) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(agent.name).font(.body.weight(.medium))
                    if agent.isVSCode {
                        Label("VS Code, read-only", systemImage: "lock")
                            .font(.caption2).foregroundStyle(.secondary)
                            .help("Read from .github/agents. Make an editable copy to change it here; the copy takes precedence.")
                    }
                    if agent.isShared {
                        Label("Shared", systemImage: "person.2")
                            .font(.caption2).foregroundStyle(.secondary)
                            .accessibilityIdentifier("persona.shared")
                            .help("From the shared library, available to every project. A persona in this project with the same name takes precedence.")
                    }
                }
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
            if agent.isVSCode {
                Button("Make editable copy") { sheet = .duplicate(of: agent) }.buttonStyle(.link)
            } else if agent.isShared {
                Button("Edit shared") { sheet = AgentPersonaSheetRequest(kind: .edit, source: agent) }
                    .buttonStyle(.link)
                Button("Override in project") { sheet = .duplicate(of: agent) }.buttonStyle(.link)
                Button(role: .destructive) { pendingDelete = agent } label: {
                    Image(systemName: "trash")
                }.buttonStyle(.plain).help("Delete from the shared library")
            } else {
                Button("Edit") { sheet = AgentPersonaSheetRequest(kind: .edit, source: agent) }
                    .buttonStyle(.link)
                Button("Duplicate") { sheet = .duplicate(of: agent) }.buttonStyle(.link)
                Button(role: .destructive) { pendingDelete = agent } label: {
                    Image(systemName: "trash")
                }.buttonStyle(.plain).help("Delete")
            }
        }
        .padding(10)
        .disabled(model.saving)
    }
}

/// The first-run "what's most of your work?" picker. It previews exactly the
/// personas it would add and writes nothing until Add is pressed; Skip
/// leaves the project untouched.
struct AgentStarterPicker: View {
    let saving: Bool
    let onAdd: ([AgentPersonaDraft]) -> Void
    let onSkip: () -> Void
    @State private var workType: AgentWorkType?
    @State private var detail = ""

    init(saving: Bool, initialWorkType: AgentWorkType? = nil,
         onAdd: @escaping ([AgentPersonaDraft]) -> Void, onSkip: @escaping () -> Void) {
        self.saving = saving
        self.onAdd = onAdd
        self.onSkip = onSkip
        _workType = State(initialValue: initialWorkType)
    }

    private var drafts: [AgentPersonaDraft] {
        guard let workType else { return [] }
        return AgentStarterCatalog.starters(for: workType, detail: workType == .other ? detail : "")
    }

    var body: some View {
        GroupBox {
            VStack(alignment: .leading, spacing: 10) {
                Text("What's most of your work in this project?").font(.callout.weight(.medium))
                Text("Pick one to preview starter personas. Nothing is added until you confirm.")
                    .font(.caption).foregroundStyle(.secondary)
                LazyVGrid(columns: [GridItem(.adaptive(minimum: 130), spacing: 8)], spacing: 8) {
                    ForEach(AgentWorkType.allCases) { type in
                        Button { workType = type } label: {
                            Label(type.title, systemImage: type.icon)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(8)
                                .background(workType == type ? Color.accentColor.opacity(0.15)
                                                             : Color.secondary.opacity(0.06),
                                            in: RoundedRectangle(cornerRadius: 7))
                        }
                        .buttonStyle(.plain)
                    }
                }
                if workType == .other {
                    TextField("Describe your work (optional)", text: $detail)
                }
                if !drafts.isEmpty {
                    VStack(alignment: .leading, spacing: 4) {
                        ForEach(drafts, id: \.name) { d in
                            HStack(alignment: .firstTextBaseline, spacing: 6) {
                                Text(d.name).font(.caption.weight(.medium))
                                Text(d.description).font(.caption).foregroundStyle(.secondary)
                            }
                        }
                    }
                    Text("These are written to .claude/agents/ in this project.")
                        .font(.caption2).foregroundStyle(.secondary)
                }
                HStack {
                    Spacer()
                    Button("Skip", action: onSkip)
                    Button("Add \(drafts.count) personas") { onAdd(drafts) }
                        .keyboardShortcut(.defaultAction)
                        .disabled(drafts.isEmpty || saving)
                }
            }
            .padding(6)
        }
    }
}

/// Create/edit sheet. `existing == nil` means create (name is editable and
/// becomes the new file's identity); otherwise name is shown read-only --
/// renaming is the separate `--rename` verb with its own file-move
/// semantics, not something this sheet conflates with an edit. When editing,
/// Save stays disabled until the instructions body has actually loaded: a
/// failed read shows its error and a Retry, never an empty editor.
struct AgentPersonaEditSheet: View {
    let project: String
    let commandemPath: String?
    let model: AgentPersonaSettingsModel
    let request: AgentPersonaSheetRequest
    /// Snapshot harness: a pre-loaded body instead of the --show round trip.
    var fixtureBody: String? = nil

    /// The persona being edited in place; nil for create and duplicate.
    private var existing: AgentPersonaFile? { request.kind == .edit ? request.source : nil }
    /// A duplicate's source, whose body is loaded but never written to.
    private var template: AgentPersonaFile? { request.kind == .duplicate ? request.source : nil }

    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var description = ""
    @State private var modelText = ""
    @State private var toolsText = ""
    @State private var instructions = ""
    @State private var load: AgentInstructionsLoad = .loading
    @State private var saveError = ""

    /// Editing a shared persona writes the library; for create and duplicate
    /// the owner picks the scope with the toggle (a project copy by default).
    @State private var saveToShared = false
    private var isCreate: Bool { existing == nil }
    private var targetsShared: Bool { existing?.isShared ?? saveToShared }
    private var title: String {
        if let template {
            if template.isShared { return "Project copy of \(template.name)" }
            return template.isReadOnly ? "Editable copy of \(template.name)" : "Duplicate \(template.name)"
        }
        if existing?.isShared == true { return "Edit shared persona \(existing?.name ?? "")" }
        return isCreate ? "New persona" : "Edit \(existing?.name ?? "")"
    }
    /// A VS Code persona's tool names (search, fetch) and model names are not
    /// the vocabulary a .claude/agents file uses, so they are named here but
    /// not copied into the editable file.
    private var droppedNote: String {
        guard let template, template.isVSCode else { return "" }
        var parts: [String] = []
        if !template.toolsText.isEmpty { parts.append("tools (\(template.toolsText))") }
        if let m = template.model, !m.isEmpty { parts.append("model (\(m))") }
        guard !parts.isEmpty else { return "" }
        return "Not copied from VS Code: \(parts.joined(separator: " and ")). This file uses names "
            + "like Read, Grep, Edit and Bash; leave them empty to keep the defaults."
    }
    private var bodyReady: Bool {
        if isCreate && template == nil { return true }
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
            Text(title)
                .font(.headline)
            if isCreate {
                TextField("Name (e.g. reviewer)", text: $name)
            }
            TextField("Description", text: $description)
            TextField("Model (optional; clear to remove an override)", text: $modelText)
            TextField("Tools, comma-separated (optional, e.g. Read, Grep, Bash)", text: $toolsText)
            if !droppedNote.isEmpty {
                Text(droppedNote)
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if existing?.isShared == true {
                Label("Shared library: every project that does not have its own persona of this name uses this one.",
                      systemImage: "person.2")
                    .font(.caption).foregroundStyle(.secondary)
            } else if isCreate && template?.isShared != true {
                Toggle("Add to the shared library (available to every project)", isOn: $saveToShared)
                    .font(.caption)
            }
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
            guard let source = existing ?? template else { load = .loaded(""); return }
            name = template != nil ? request.suggestedName : source.name
            description = source.description
            let fromVSCode = source.isVSCode && template != nil
            modelText = fromVSCode ? "" : (source.model ?? "")
            toolsText = fromVSCode ? "" : source.toolsText
            if let fixtureBody {
                instructions = fixtureBody
                load = .loaded(fixtureBody)
                return
            }
            await loadBody(source)
        }
    }

    @ViewBuilder private var instructionsEditor: some View {
        switch load {
        case .loading:
            ProgressView().frame(maxWidth: .infinity, minHeight: 160)
        case .failed(let message):
            VStack(alignment: .leading, spacing: 8) {
                Text("Could not load the instructions, so saving is disabled rather than writing an empty body.")
                    .font(.callout)
                Text(message).font(.caption).foregroundStyle(.red)
                Button("Retry") {
                    if let source = existing ?? template { Task { await loadBody(source) } }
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

    private func loadBody(_ source: AgentPersonaFile) async {
        load = .loading
        let result = await AgentPersonaSettingsModel.loadInstructions(
            path: commandemPath, project: project, name: source.name, shared: source.isShared)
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
                                      original: original, draft: draft(), shared: targetsShared)
            if ok { dismiss() } else { saveError = model.error }
        }
    }
}
