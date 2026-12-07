import SwiftUI

// Agent Builder editor form (Mission m-ad137ec2, round 2). A short, flat list
// of fields (render doctrine: no nested scroller, no per-row composed lists),
// with the instructions in the existing TextKit editor at a FIXED height.
// Nothing saves on keystroke: edits live in `model.draft`, Go validates the
// draft (debounced, off the main thread), and Save / Revert are explicit.
struct AgentBuilderEditorView: View {
    let model: AgentEditorModel
    let project: String
    let commandemPath: String?
    var fixture = false
    /// Offered when the draft's outcome check is "not set up yet".
    var onDraftGate: () -> Void = {}
    var gateDraft = ""
    var drafting = false
    var onSaved: () -> Void = {}

    /// Crew stays hidden until it has a runtime (owner decision 2026-12-03).
    static let personaRoleNone = "Role: none"
    static let efforts = ["", "low", "medium", "high", "xhigh", "max"]
    static let modes = ["", "plan", "ask", "edit"]

    var body: some View {
        @Bindable var model = model
        VStack(alignment: .leading, spacing: 8) {
            if model.loading {
                ProgressView().frame(maxWidth: .infinity, minHeight: 120)
            } else if !model.loadError.isEmpty {
                Text(model.loadError).font(.caption).foregroundStyle(.red)
                    .fixedSize(horizontal: false, vertical: true)
            } else if model.isLoaded {
                form(draft: $model.draft)
                footer
            }
        }
        .task(id: "\(model.slug)|\(model.draftKey)") {
            guard !fixture, model.isDirty else { return }
            try? await Task.sleep(nanoseconds: 500_000_000)
            guard !Task.isCancelled else { return }
            await model.validate(path: commandemPath, project: project)
        }
    }

    private func label(_ text: String) -> some View {
        Text(text).font(.caption).foregroundStyle(.secondary).frame(width: 110, alignment: .trailing)
    }

    @ViewBuilder private func form(draft: Binding<AgentEditorFields>) -> some View {
        let d = draft
        VStack(alignment: .leading, spacing: 6) {
            HStack { label("Name"); TextField("Name", text: d.name) }
            Text("This is the display name. The name it is invoked by stays \(model.slug); use Rename to change that.")
                .font(.caption2).foregroundStyle(.secondary).padding(.leading, 116)
            HStack { label("Description"); TextField("Description", text: d.description) }
            HStack {
                label("Engine")
                Picker("", selection: d.routingEngine) {
                    Text("Default").tag("")
                    ForEach(AgentBuilderSheet.engineChoices, id: \.self) { e in
                        Text(AgentBuilderSheet.engineLabels[e] ?? e.capitalized).tag(e)
                    }
                }.labelsHidden().frame(width: 150)
                Text("Model").font(.caption).foregroundStyle(.secondary)
                TextField("Model id", text: d.modelID).frame(minWidth: 140)
                Picker("", selection: d.modelEffort) {
                    ForEach(Self.efforts, id: \.self) { Text($0.isEmpty ? "Effort: default" : $0).tag($0) }
                }.labelsHidden().frame(width: 130)
            }
            HStack {
                label("Routing role")
                TextField("Used when no model id is set", text: d.routingRole)
                Picker("", selection: d.personaRole) {
                    Text(Self.personaRoleNone).tag("")
                    ForEach(AgentDefPersonaRoleVocab.allCases, id: \.rawValue) { Text($0.rawValue.capitalized).tag($0.rawValue) }
                }.labelsHidden().frame(width: 170)
            }
            HStack(alignment: .top) {
                label("Instructions")
                CommandemSourceEditor(text: d.system, languageHint: "md")
                    // Fixed height, never a floor-only flex frame (ComposerField storm class).
                    .frame(height: 150)
                    .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator))
            }
            HStack(alignment: .top) {
                label("Capabilities")
                capabilityGrid(d.toolsAllow)
            }
            HStack {
                label("Permissions")
                Picker("", selection: d.permissionMode) {
                    Text("Default").tag("")
                    ForEach(["plan", "ask", "edit"], id: \.self) { Text($0.capitalized).tag($0) }
                }.labelsHidden().frame(width: 120)
                Toggle("Allow web", isOn: d.allowWeb)
            }
            HStack {
                label("Outcome check")
                TextField("Goal: what done means", text: d.outcomeGoal)
            }
            HStack {
                label("")
                TextField("Check file (e.g. .commandem/gates/name.json)", text: d.outcomeGate)
            }
            HStack {
                label("Schedule")
                TextField("Cron, e.g. 0 9 * * 1 (stages a run, never starts one)", text: d.scheduleCron)
            }
            HStack(alignment: .top) {
                label("MCP servers")
                Text(Self.mcpSummary(model.baseline?.mcpServers ?? []))
                    .font(.caption2).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    /// Core capabilities as toggles; unknown entries stay in the list untouched.
    private func capabilityGrid(_ tools: Binding<[String]>) -> some View {
        let extras = tools.wrappedValue.filter { !AgentEditorFields.coreCapabilities.contains($0) }
        return VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 10) {
                ForEach(AgentEditorFields.coreCapabilities.prefix(4), id: \.self) { cap in toggle(cap, tools) }
            }
            HStack(spacing: 10) {
                ForEach(AgentEditorFields.coreCapabilities.suffix(4), id: \.self) { cap in toggle(cap, tools) }
            }
            if !extras.isEmpty {
                Text("Also allowed (kept as is): \(extras.joined(separator: ", "))")
                    .font(.caption2).foregroundStyle(.secondary)
            }
        }
    }

    private func toggle(_ cap: String, _ tools: Binding<[String]>) -> some View {
        Toggle(cap, isOn: Binding(
            get: { tools.wrappedValue.contains(cap) },
            set: { on in tools.wrappedValue = Self.setting(cap, on: on, in: tools.wrappedValue) }))
            .toggleStyle(.checkbox).font(.caption)
    }

    /// Adds/removes `cap`, keeping every other entry (and their order) as is.
    static func setting(_ cap: String, on: Bool, in list: [String]) -> [String] {
        var out = list.filter { $0 != cap }
        if on { out.append(cap) }
        let core = AgentEditorFields.coreCapabilities
        return out.filter { core.contains($0) }.sorted { core.firstIndex(of: $0)! < core.firstIndex(of: $1)! }
            + out.filter { !core.contains($0) }
    }

    static func mcpSummary(_ servers: [AgentEditorFields.MCP]) -> String {
        if servers.isEmpty { return "None. MCP servers are not editable here; edit the agent's file to change them." }
        let names = servers.map { $0.commandem ? "\($0.name) (Commandem)" : "\($0.name) (\($0.url))" }
        return names.joined(separator: ", ") + ". Not editable here; edit the agent's file to change them."
    }

    private var footer: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let verdict = model.verdict, model.isDirty {
                AgentValidationStatusView(status: verdict.status,
                    gatePath: verdict.gate?.path ?? model.draft.outcomeGate,
                    draft: gateDraft, drafting: drafting, draftError: "", onDraft: onDraftGate)
            } else if model.validating {
                Text("Checking\u{2026}").font(.caption2).foregroundStyle(.secondary)
            }
            if !model.saveError.isEmpty {
                Text(model.saveError).font(.caption).foregroundStyle(.red)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if !model.savedNote.isEmpty && !model.isDirty {
                Text(model.savedNote).font(.caption2).foregroundStyle(.secondary)
            }
            HStack(spacing: 8) {
                Spacer()
                if model.saving { ProgressView().controlSize(.small) }
                Button("Revert") { model.revert() }.disabled(!model.isDirty || model.saving)
                Button("Save") {
                    Task { if await model.save(path: commandemPath, project: project) { onSaved() } }
                }
                .keyboardShortcut("s", modifiers: .command)
                .disabled(!model.canSave)
            }
        }
    }
}
