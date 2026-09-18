import SwiftUI

struct RolesSettingsPayload: Decodable, Equatable {
    struct RoleBinding: Decodable, Equatable, Identifiable {
        let role: String
        let agent: String
        let model: String
        let source: String
        var id: String { role }
        var editable: Bool { role != "trivial" }
        var binding: String { model.isEmpty ? agent : "\(agent)/\(model)" }
    }
    struct TaskPreference: Decodable, Equatable, Identifiable {
        let kind: String
        let role: String
        let source: String
        var id: String { kind }
        var label: String {
            switch kind {
            case "plan": return "Plan & decompose"
            case "review": return "Review & audit"
            case "implement": return "Implement"
            case "research": return "Research & plan-only runs"
            default: return "Commit messages & chips"
            }
        }
    }
    let roles: [RoleBinding]
    let tasks: [TaskPreference]
    static let roleNames = ["super", "worker", "research", "trivial"]
    static let trivialNote = "commit messages and chips use the free on-device tier"
    static let railEntry = "Roles"
    var editableBindings: [RoleBinding] { roles.filter(\.editable) }
    func binding(for kind: String) -> String {
        guard let task = tasks.first(where: { $0.kind == kind }),
              let binding = roles.first(where: { $0.role == task.role }) else { return "unavailable" }
        return binding.binding
    }
    var commandCenterCaption: String {
        "plan: \(binding(for: "plan")) · workers: \(binding(for: "implement"))"
    }
    static let fixture = RolesSettingsPayload(
        roles: [
            .init(role: "super", agent: "claude", model: "opus", source: "default"),
            .init(role: "worker", agent: "codex", model: "gpt-5-codex", source: "global"),
            .init(role: "research", agent: "claude", model: "haiku", source: "default"),
            .init(role: "trivial", agent: "apple", model: "", source: "default")
        ],
        tasks: [("plan", "super"), ("review", "super"), ("implement", "worker"),
                ("research", "research"), ("trivial", "trivial")].map {
            .init(kind: $0.0, role: $0.1, source: "default")
        })
}

@MainActor @Observable
final class RolesSettingsModel {
    private(set) var payload: RolesSettingsPayload?
    private(set) var error = ""
    private(set) var saving = false
    private var generation = 0
    init(fixture: RolesSettingsPayload? = nil) { payload = fixture }

    func reload(path: String?, project: String) async {
        guard let path else { return }
        generation += 1
        let request = generation
        let result = await CommandemExec.capture(commandemPath: path,
            ["roles", "--json"] + (project.isEmpty ? [] : [project]))
        guard request == generation, !Task.isCancelled else { return }
        guard result.ok, let data = result.output.data(using: .utf8),
              let next = try? JSONDecoder().decode(RolesSettingsPayload.self, from: data) else {
            if payload != nil { payload = nil }
            error = result.ok ? "Unable to decode role settings." : result.output
            return
        }
        if next != payload { payload = next }
        if !error.isEmpty { error = "" }
    }

    func write(path: String?, project: String, task: Bool, key: String, value: String) async {
        guard let path, !saving else { return }
        saving = true
        defer { saving = false }
        let result = await CommandemExec.capture(commandemPath: path,
            ["roles", task ? "set-task" : "set", key, value] + (project.isEmpty ? [] : [project]))
        guard result.ok else { error = result.output; return }
        await reload(path: path, project: project)
    }
}

struct RolesSettingsPane: View {
    let project: String
    let commandemPath: String?
    let shownAgents: [String]
    let catalogRaw: String
    @State private var model: RolesSettingsModel

    init(project: String, commandemPath: String?, shownAgents: [String],
         catalogRaw: String, fixture: RolesSettingsPayload? = nil) {
        self.project = project
        self.commandemPath = commandemPath
        self.shownAgents = shownAgents
        self.catalogRaw = catalogRaw
        _model = State(initialValue: RolesSettingsModel(fixture: fixture))
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 18) {
            if let payload = model.payload {
                GroupBox("Role bindings") {
                    VStack(alignment: .leading, spacing: 12) {
                        ForEach(payload.editableBindings) { row in bindingRow(row) }
                        if let trivial = payload.roles.first(where: { $0.role == "trivial" }) {
                            Text("trivial: \(trivial.binding) (\(trivial.source))")
                            Text(RolesSettingsPayload.trivialNote)
                                .font(.caption).foregroundStyle(.secondary)
                        }
                    }.padding(10)
                }
                GroupBox("Task preferences") {
                    VStack(alignment: .leading, spacing: 12) {
                        ForEach(payload.tasks) { row in
                            VStack(alignment: .leading, spacing: 3) {
                                Picker(row.label, selection: Binding(
                                    get: { row.role },
                                    set: { save(task: true, key: row.kind, value: $0) })) {
                                    ForEach(RolesSettingsPayload.roleNames, id: \.self) { Text($0).tag($0) }
                                }
                                Text(row.source).font(.caption).foregroundStyle(.secondary)
                            }
                        }
                    }.padding(10)
                }
            } else if model.error.isEmpty {
                ProgressView("Loading roles…")
            }
            if !model.error.isEmpty { Text(model.error).font(.caption).foregroundStyle(.red) }
        }
        .disabled(model.saving || commandemPath == nil)
        .task(id: project) { await model.reload(path: commandemPath, project: project) }
    }

    private func bindingRow(_ row: RolesSettingsPayload.RoleBinding) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack {
                Text(row.role).frame(width: 65, alignment: .leading)
                Picker("Agent", selection: Binding(get: { row.agent }, set: {
                    save(task: false, key: row.role, value: $0)
                })) {
                    ForEach(Array(Set(shownAgents + [row.agent])).sorted(), id: \.self) {
                        Text(ChatAgentPrefs.label($0)).tag($0)
                    }
                }.labelsHidden()
                Picker("Model", selection: Binding(get: { row.model.isEmpty ? "default" : row.model }, set: {
                    save(task: false, key: row.role, value: row.agent + ($0 == "default" ? "" : "/" + $0))
                })) {
                    ForEach(ChatProviderModels.models(for: row.agent,
                        selected: row.model.isEmpty ? "default" : row.model,
                        preferencesRaw: catalogRaw), id: \.self) {
                        Text(ChatProviderModels.label($0, agent: row.agent, preferencesRaw: catalogRaw)).tag($0)
                    }
                }.labelsHidden()
            }
            Text(row.source).font(.caption).foregroundStyle(.secondary)
        }
    }

    private func save(task: Bool, key: String, value: String) {
        Task { await model.write(path: commandemPath, project: project, task: task, key: key, value: value) }
    }
}

struct CommandCenterRoleCaption: View {
    let commandemPath: String?
    @State private var model = RolesSettingsModel()
    var body: some View {
        Text(model.payload.map { $0.commandCenterCaption + " (global defaults; projects may override)" }
             ?? (model.error.isEmpty ? "Loading role bindings…" : "Role bindings unavailable"))
            .font(.caption).foregroundStyle(.secondary)
            .task { await model.reload(path: commandemPath, project: "") }
    }
}
