import SwiftUI

struct RolesSettingsPayload: Decodable, Equatable {
    struct RoleBinding: Decodable, Equatable, Identifiable {
        let role: String
        let agent: String
        let model: String
        let source: String
        var effort: String? = nil
        var id: String { role }
        func withEffort(_ value: String) -> String {
            (model.isEmpty ? agent : "\(agent)/\(model)") + (value.isEmpty ? "" : "@" + value)
        }
        static func efforts(agent: String) -> [String] {
            switch agent {
            case "claude": return ["", "default", "low", "medium", "high", "xhigh", "max"]
            case "codex": return ["", "default", "minimal", "low", "medium", "high", "xhigh", "max", "ultra"]
            case "antigravity": return ["", "default", "low", "medium", "high"]
            default: return ["", "default"]
            }
        }
        var editable: Bool { role != "trivial" }
        var binding: String { (model.isEmpty ? agent : "\(agent)/\(model)") + (effort.map { "@" + $0 } ?? "") }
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
    struct RoleSpend: Decodable, Equatable { let role: String; let cost_usd: Double }
    var by_role: [RoleSpend]? = nil
    var delegated_edits: Int? = nil
    var demotions: Int? = nil
    var escalations: Int? = nil
    var spendCaption: String {
        let spend = (by_role ?? []).map { String(format: "%@ $%.2f", $0.role, $0.cost_usd) }.joined(separator: " · ")
        return "Spend by role (7d): " + (spend.isEmpty ? "no recorded spend" : spend)
            + " · edits delegated \(delegated_edits ?? 0) · requests demoted \(demotions ?? 0) · turns escalated \(escalations ?? 0)"
    }
    var super_floor: String? = nil
    var enforce_edits: String? = nil
    var read_cap_lines: Int? = nil
    // demotion_mode/demotion_countdown_seconds are GLOBAL-ONLY (no manifest
    // override exists, unlike super_floor/enforce_edits/read_cap_lines) --
    // `roles --json` always reflects the resolved global preference with its
    // built-in default applied, regardless of which project scope asked.
    var demotion_mode: String? = nil
    var demotion_countdown_seconds: Int? = nil
    var delegatesEdits: Bool { enforce_edits == "delegate" }
    static let enforcementExplanation = "In commandem chats and autopilot, the super agent delegates file edits to the worker role. Plan mode is exempt. Existing worker subagents are resumed when possible."
    static let readCapExplanation = "Warn on whole-file reads above this line count and suggest a ranged read. Reads remain allowed; 0 disables the warning."
    static func demotionModeHelp(_ mode: String) -> String {
        switch mode {
        case "ask":
            return "Before sending a demoted turn, show a countdown banner with a \"Keep super\" override. Pressing Escape or editing the draft cancels the send."
        case "never":
            return "Never demote an interactive chat turn off the super role, regardless of complexity (other callers like autopilot/review are unaffected)."
        default:
            return "Send a demoted turn immediately; a chip afterward lets you re-ask the same message on super."
        }
    }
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
    // Plain-language display names for the Command Center's quiet "Models"
    // affordance (coordinator critique, Mission m-c5179ff7 follow-up): the
    // body text used to show the raw `agent/model@effort` binding format
    // ("claude/opus@medium"), which reads as a developer leak on a screen
    // meant for plain language. These render "Claude Opus" / "Codex" the
    // way the critique's own example asked for -- agent name capitalized
    // via the existing ChatAgentPrefs.label, model name title-cased, effort
    // dropped (it is not meaningful to a reader deciding whether to trust
    // the fleet, and stays inspectable in full in Settings > Roles).
    var plannerDisplayName: String { Self.humanBinding(binding(for: "plan")) }
    var workersDisplayName: String { Self.humanAgentOnly(binding(for: "implement")) }
    static func humanBinding(_ raw: String) -> String {
        guard raw != "unavailable" else { return "Unavailable" }
        let withoutEffort = raw.split(separator: "@", maxSplits: 1).first.map(String.init) ?? raw
        let parts = withoutEffort.split(separator: "/", maxSplits: 1)
        let agent = parts.first.map(String.init) ?? withoutEffort
        let agentLabel = ChatAgentPrefs.label(agent)
        // Claude's model aliases are short, branded words (opus/sonnet/
        // haiku/fable) that read fine as copy ("Claude Opus"). Other
        // providers' model ids are raw SKU-shaped strings (e.g.
        // "gpt-5-codex") that would just re-introduce the "raw id" leak
        // this helper exists to avoid, so only claude's model name joins
        // the agent; every other agent shows by name alone.
        guard agent == "claude", parts.count > 1, !parts[1].isEmpty else { return agentLabel }
        let model = String(parts[1])
        let modelLabel = model.prefix(1).uppercased() + model.dropFirst()
        return "\(agentLabel) \(modelLabel)"
    }
    static func humanAgentOnly(_ raw: String) -> String {
        guard raw != "unavailable" else { return "Unavailable" }
        let withoutEffort = raw.split(separator: "@", maxSplits: 1).first.map(String.init) ?? raw
        let agent = withoutEffort.split(separator: "/", maxSplits: 1).first.map(String.init) ?? withoutEffort
        return ChatAgentPrefs.label(agent)
    }
    static let fixture = RolesSettingsPayload(
        roles: [
            .init(role: "super", agent: "claude", model: "opus", source: "default", effort: "medium"),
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

    static func enforcementArguments(project: String, key: String, value: String) -> [String] {
        ["prefs", "--set", "roles." + key, value] + (project.isEmpty ? [] : [project])
    }
    func writeEnforcement(path: String?, project: String, key: String, value: String) async {
        guard let path, !saving else { return }
        saving = true
        defer { saving = false }
        let result = await CommandemExec.capture(commandemPath: path,
            Self.enforcementArguments(project: project, key: key, value: value))
        guard result.ok else { error = result.output; return }
        await reload(path: path, project: project)
    }

    // demotion_mode/demotion_countdown_seconds have no manifest-override
    // path, so this NEVER appends a project argument (unlike
    // enforcementArguments) -- the write is always the global preference,
    // regardless of which project's pane is currently showing Settings.
    // `project` here only re-scopes the FOLLOWING reload, so the visible
    // pane reflects its own project's resolved roles afterward.
    static func globalPreferenceArguments(key: String, value: String) -> [String] {
        ["prefs", "--set", key, value]
    }
    func writeGlobalPreference(path: String?, project: String, key: String, value: String) async {
        guard let path, !saving else { return }
        saving = true
        defer { saving = false }
        let result = await CommandemExec.capture(commandemPath: path,
            Self.globalPreferenceArguments(key: key, value: value))
        guard result.ok else { error = result.output; return }
        await reload(path: path, project: project)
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
    @State private var readCapText = "0"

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
                    Grid(alignment: .leading, horizontalSpacing: 16, verticalSpacing: 12) {
                        ForEach(payload.tasks) { row in
                            GridRow {
                                VStack(alignment: .leading, spacing: 3) {
                                    Text(row.label)
                                    Text(row.source).font(.caption).foregroundStyle(.secondary)
                                }
                                Picker(row.label, selection: Binding(
                                    get: { row.role },
                                    set: { save(task: true, key: row.kind, value: $0) })) {
                                    ForEach(RolesSettingsPayload.roleNames, id: \.self) { Text($0).tag($0) }
                                }.labelsHidden()
                            }
                        }
                    }.padding(10)
                }
                GroupBox("Enforcement") {
                    VStack(alignment: .leading, spacing: 10) {
                        Picker("Super agent floor", selection: Binding(
                            get: { payload.super_floor ?? "hard" },
                            set: { saveEnforcement(key: "super_floor", value: $0) })) {
                            ForEach(["hard", "moderate", "off"], id: \.self) { Text($0).tag($0) }
                        }
                        Text("Requests below this complexity use a cheaper role. Summon @super to insist.")
                            .font(.caption).foregroundStyle(.secondary)
                        Text(payload.spendCaption).font(.caption).foregroundStyle(.secondary)
                        Toggle("Super agent delegates edits", isOn: Binding(
                            get: { payload.delegatesEdits },
                            set: { saveEnforcement(key: "enforce_edits", value: $0 ? "delegate" : "off") }))
                        Text(RolesSettingsPayload.enforcementExplanation).font(.caption).foregroundStyle(.secondary)
                        HStack {
                            Text("Read cap (lines)")
                            TextField("0", text: $readCapText).frame(width: 90)
                                .onSubmit { saveReadCap() }
                            Button("Apply") { saveReadCap() }
                                .disabled(Int(readCapText).map { $0 < 0 } ?? true)
                        }
                        Text(RolesSettingsPayload.readCapExplanation).font(.caption).foregroundStyle(.secondary)
                    }.padding(10)
                }
                .onAppear { readCapText = String(payload.read_cap_lines ?? 0) }
                .onChange(of: payload.read_cap_lines) { _, value in readCapText = String(value ?? 0) }
                // Global-only (no per-project manifest override exists for
                // this preference, unlike the Enforcement box above): shown
                // only under "Defaults for all projects" so a project-scoped
                // view never implies a write it cannot make.
                if isGlobal {
                    GroupBox("Demotion handling") {
                        VStack(alignment: .leading, spacing: 10) {
                            Picker("When a chat turn would demote", selection: Binding(
                                get: { payload.demotion_mode ?? "auto" },
                                set: { saveGlobal(key: "roles.demotion_mode", value: $0) })) {
                                Text("Ask first (countdown + override)").tag("ask")
                                Text("Send automatically (default)").tag("auto")
                                Text("Never demote in chat").tag("never")
                            }
                            Text(RolesSettingsPayload.demotionModeHelp(payload.demotion_mode ?? "auto"))
                                .font(.caption).foregroundStyle(.secondary)
                            if (payload.demotion_mode ?? "auto") == "ask" {
                                Stepper(value: Binding(
                                    get: { payload.demotion_countdown_seconds ?? 8 },
                                    set: { saveGlobal(key: "roles.demotion_countdown_seconds", value: String($0)) }),
                                    in: 3...30) {
                                    Text("Countdown: \(payload.demotion_countdown_seconds ?? 8)s")
                                }
                            }
                        }.padding(10)
                    }
                }
            } else if model.error.isEmpty {
                ProgressView("Loading roles…")
            }
            if !model.error.isEmpty { Text(model.error).font(.caption).foregroundStyle(.red) }
        }
        .disabled(model.saving || commandemPath == nil)
        .task(id: project) {
            await model.reload(path: commandemPath, project: project)
            // Roles can bind a role to `local/<model>` (internal/roles.Parse
            // already accepts it), so the Model picker below needs the SAME
            // discovered catalog the chat composer uses -- refreshLocal
            // self-limits to once/minute, so this is cheap even though every
            // settings-tab switch re-fires the .task.
            await ChatProviderModels.refreshLocal(commandemPath: commandemPath)
        }
    }

    private func bindingRow(_ row: RolesSettingsPayload.RoleBinding) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack {
                Text(row.role).frame(width: 65, alignment: .leading)
                Picker("Agent", selection: Binding(get: { row.agent }, set: {
                    save(task: false, key: row.role, value: $0)
                })) {
                    ForEach(Array(Set(shownAgents + [row.agent])).sorted(), id: \.self) { agentChoice in
                        agentPickerLabel(agentChoice).tag(agentChoice)
                    }
                }.labelsHidden()
                Picker("Model", selection: Binding(get: { row.model.isEmpty ? "default" : row.model }, set: {
                    save(task: false, key: row.role, value: row.agent + ($0 == "default" ? "" : "/" + $0) + (row.effort.map { "@" + $0 } ?? ""))
                })) {
                    ForEach(ChatProviderModels.models(for: row.agent,
                        selected: row.model.isEmpty ? "default" : row.model,
                        preferencesRaw: catalogRaw), id: \.self) { modelChoice in
                        modelPickerLabel(modelChoice, agent: row.agent).tag(modelChoice)
                    }
                }.labelsHidden()
                Picker("Effort", selection: Binding(get: { row.effort ?? "" }, set: {
                    save(task: false, key: row.role, value: row.withEffort($0))
                })) {
                    ForEach(RolesSettingsPayload.RoleBinding.efforts(agent: row.agent), id: \.self) {
                        Text($0.isEmpty ? "agent default" : $0).tag($0)
                    }
                }
            }
            Text("\(row.binding) (\(row.source))").font(.caption).foregroundStyle(.secondary)
        }
    }

    /// The shared LOCAL badge on the "local" row of a role's AGENT picker.
    @ViewBuilder
    private func agentPickerLabel(_ agent: String) -> some View {
        if agent == "local" {
            Label(ChatAgentPrefs.label(agent), systemImage: LocalModelBadge.symbolName)
                .help(LocalModelBadge.tooltip)
        } else {
            Text(ChatAgentPrefs.label(agent))
        }
    }

    /// The shared LOCAL badge on each model of a `local`-agent role's MODEL
    /// picker, with the discovered tier inline where there's room.
    @ViewBuilder
    private func modelPickerLabel(_ modelName: String, agent: String) -> some View {
        let label = ChatProviderModels.label(modelName, agent: agent, preferencesRaw: catalogRaw)
        if agent == "local", modelName != "default" {
            let evidence = ChatProviderModels.localEvidence(for: modelName)
            Label(label + (evidence.map { LocalModelBadge.inlineTier($0.tier) } ?? ""),
                  systemImage: LocalModelBadge.symbolName)
                .help(evidence?.estimateAdvisory ?? LocalModelBadge.tooltip)
        } else {
            Text(label)
        }
    }

    private var isGlobal: Bool { project.isEmpty }

    private func saveReadCap() {
        guard let n = Int(readCapText), n >= 0 else { return }
        saveEnforcement(key: "read_cap_lines", value: String(n))
    }
    private func saveEnforcement(key: String, value: String) {
        Task { await model.writeEnforcement(path: commandemPath, project: project, key: key, value: value) }
    }
    private func saveGlobal(key: String, value: String) {
        Task { await model.writeGlobalPreference(path: commandemPath, project: project, key: key, value: value) }
    }

    private func save(task: Bool, key: String, value: String) {
        Task { await model.write(path: commandemPath, project: project, task: task, key: key, value: value) }
    }
}

struct CommandCenterRoleCaption: View {
    let commandemPath: String?
    @State private var model: RolesSettingsModel

    // Injected fixture for the snapshot harness (same convention as
    // RolesSettingsPane's init below): `reload` no-ops on a nil
    // `commandemPath` (its own `guard let path else { return }`), so a
    // caller that seeds a fixture AND passes a nil commandemPath (the
    // fixtureModel()/reviewQueueFixtureModel() "dispatch inert"
    // convention) gets the fixture's payload rendered immediately and the
    // unconditional `.task` below is a harmless no-op. Without a seeded
    // fixture, a nil commandemPath otherwise left this stuck on "Loading
    // role bindings..." forever -- exactly what a bare off-screen capture
    // with no real CLI showed in the published 01-command-center-
    // current.png regression (Mission 697).
    init(commandemPath: String?, previewPayload: RolesSettingsPayload? = nil) {
        self.commandemPath = commandemPath
        _model = State(initialValue: RolesSettingsModel(fixture: previewPayload))
    }

    // Model routing is a QUIET SECONDARY affordance here (coordinator
    // critique): the Command Center's job is to say what happens when you
    // click Plan fleet, not to recite `agent/model@effort` bindings as body
    // prose. This renders as a small capsule chip (PostureChip's own
    // convention, same file family) carrying only "Claude Opus · Codex";
    // the full "Planner: ... Workers: ..." sentence lives in .help, a hover
    // away, exactly where a developer-facing detail belongs.
    private var summary: String {
        guard let payload = model.payload else {
            return model.error.isEmpty ? "Loading models…" : "Models unavailable"
        }
        return "\(payload.plannerDisplayName) · \(payload.workersDisplayName)"
    }
    private var detail: String {
        guard let payload = model.payload else {
            return model.error.isEmpty ? "Loading which models plan and run this work…" : "Couldn't load model routing."
        }
        return "Planner: \(payload.plannerDisplayName). Workers: \(payload.workersDisplayName). "
            + "These are your global defaults; a project can use different ones in Roles settings."
    }

    var body: some View {
        HStack(spacing: 4) {
            Image(systemName: "cpu").imageScale(.small)
            Text(summary)
        }
        .font(.caption2)
        .foregroundStyle(.secondary)
        .padding(.horizontal, 6).padding(.vertical, 2)
        .background(Color.secondary.opacity(0.10), in: Capsule())
        .help(detail)
        .accessibilityElement(children: .combine)
        .accessibilityLabel(detail)
        .task { await model.reload(path: commandemPath, project: "") }
    }
}
