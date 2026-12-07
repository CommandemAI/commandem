import SwiftUI

// Bots section of the Design tab: personas (the existing editor, embedded) and
// squadron templates (list, builder, version history, Apply to project). Renders
// and dispatches only; BotsModel and the swarm verbs do the work.

/// Visible words for a squadron template slot (owner decision 2026-12-03:
/// Member, was Role). Stored keys (roles[].role, by_role) and the `roles` verb
/// are unchanged. Stage6MemberLabelsTests pins these to contract/vocab.json.
enum BotsSectionLabels {
    static let membersHeading = "Members"
    static let addMember = "Add member"
}

struct BotsSectionView<Personas: View>: View {
    @ObservedObject var model: BotsModel
    let project: String
    let projects: [String]
    var modes: [WorkMode] = WorkModeStore.all()
    var profiles: AgentProfilesModel? = nil
    /// The fleet page sets this: Apply needs an explicitly chosen project.
    var explicitApplyTarget = false
    @ViewBuilder var personas: () -> Personas

    var body: some View {
        ScrollView {
            BotsSectionContent(model: model, project: project, projects: projects, modes: modes,
                               profiles: profiles, explicitApplyTarget: explicitApplyTarget, personas: personas)
                .padding(Space.lg)
        }
        .task {
            await model.loadList()
            await model.loadDefault(project: project)
        }
    }
}

/// The section without its scroll view, so a snapshot can draw all of it.
struct BotsSectionContent<Personas: View>: View {
    @ObservedObject var model: BotsModel
    let project: String
    let projects: [String]
    var modes: [WorkMode] = WorkModeStore.all()
    var profiles: AgentProfilesModel? = nil
    var explicitApplyTarget = false
    @ViewBuilder var personas: () -> Personas
    @State private var applyTarget: String = ""

    var body: some View {
        OverviewAppearanceBoundary(appearanceOverride: nil) {
            VStack(alignment: .leading, spacing: Space.md) {
                Text("Bots").font(.title3.weight(.semibold))
                Text("Set up the agents and squadrons you launch. Personas shape one agent. Templates describe a whole squadron.")
                    .font(.caption).foregroundStyle(.secondary)
                if let profiles { AgentProfilesCard(model: profiles) }
                personasCard
                templatesCard
                if model.draft != nil { builderCard }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private var personasCard: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Text("Personas belong to one project: \(project). Templates and Loadouts below are shared by every project.")
                .font(.caption).foregroundStyle(.secondary)
                .accessibilityIdentifier("bots.personas.scope")
            personas()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface()
        .accessibilityIdentifier("bots.personas")
    }

    // MARK: templates

    private var templatesCard: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack {
                Text("Squadron templates").font(.headline)
                Spacer()
                Button("New blank template") { model.startBlank() }
                    .accessibilityIdentifier("bots.newBlank")
            }
            if let e = model.listError { BotsNote(text: e, bad: true) }
            if let e = model.openError { BotsNote(text: e, bad: true) }
            if let line = BotsDefaultLine.text(template: model.defaultTemplate, readFor: model.defaultProject,
                                               target: BotsApplyTarget.resolve(picked: applyTarget, current: project, explicit: explicitApplyTarget),
                                               explicit: explicitApplyTarget) {
                Text(line).font(.caption).foregroundStyle(.secondary)
                    .accessibilityIdentifier("bots.projectDefault")
            }
            ForEach(model.rows) { row in
                VStack(alignment: .leading, spacing: 4) {
                    HStack(alignment: .firstTextBaseline) {
                        Text(row.name).font(.body.weight(.medium))
                        Text("v\(row.latest.version)").font(.caption).foregroundStyle(.secondary)
                        Text(row.sourceLabel).font(.caption).foregroundStyle(.secondary)
                        Spacer()
                        Button(row.builtin == true ? "View" : "Edit") { Task { await model.open(row) } }
                            .accessibilityLabel("Open \(row.name)")
                        Button("Copy") { Task { await model.startCopy(of: row) } }
                            .accessibilityLabel("Start a new template from \(row.name)")
                    }
                    if let d = row.description, !d.isEmpty {
                        Text(d).font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                    }
                }
                Divider()
            }
            if model.rows.isEmpty && model.listError == nil {
                BotsNote(text: "No templates yet. Start with a blank one.")
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface()
        .accessibilityIdentifier("bots.templates")
    }

    // MARK: builder

    private var draftBinding: Binding<SquadronTemplateDraft> {
        Binding(get: { model.draft ?? .blank() }, set: { model.draft = $0 })
    }

    private var builderCard: some View {
        let d = draftBinding
        return VStack(alignment: .leading, spacing: Space.sm) {
            Text(model.openedFrom == nil ? "New template" : "Edit template").font(.headline)
            if model.openedFrom?.builtin == true {
                BotsNote(text: "This is a built-in. Saving writes your own copy under the same name and leaves the built-in unchanged.")
            }
            Text("Name").font(.caption).foregroundStyle(.secondary)
            TextField("Name", text: d.name)
                .textFieldStyle(.roundedBorder)
                .accessibilityIdentifier("bots.builder.name")
            Text("What it is for").font(.caption).foregroundStyle(.secondary)
            TextField("What it is for", text: d.description)
                .textFieldStyle(.roundedBorder)
            if let why = d.wrappedValue.unsupportedReason { BotsNote(text: why) }
            Text(BotsSectionLabels.membersHeading).font(.subheadline.weight(.semibold))
            ForEach(Array(d.wrappedValue.workers.enumerated()), id: \.element.id) { index, worker in
                workerCard(index: index, id: worker.id, draft: d)
            }
            if d.wrappedValue.unsupportedReason == nil {
                Button(BotsSectionLabels.addMember) { model.draft?.addWorker() }
                    .accessibilityIdentifier("bots.builder.addRole")
            }
            if let p = d.wrappedValue.leaderProblem, d.wrappedValue.unsupportedReason == nil {
                BotsNote(text: p, bad: true).accessibilityIdentifier("bots.builder.leaderProblem")
            }
            saveRow
            applyRow
            historyList
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .overviewCardSurface()
        .accessibilityIdentifier("bots.builder")
    }

    private func binding(_ id: UUID, _ keyPath: WritableKeyPath<TemplateWorkerDraft, String>) -> Binding<String> {
        Binding(get: { model.draft?.workers.first { $0.id == id }?[keyPath: keyPath] ?? "" },
                set: { v in
                    guard let i = model.draft?.workers.firstIndex(where: { $0.id == id }) else { return }
                    model.draft?.workers[i][keyPath: keyPath] = v
                })
    }

    private func workerCard(index: Int, id: UUID, draft: Binding<SquadronTemplateDraft>) -> some View {
        let w = draft.wrappedValue.workers[index]
        let editable = draft.wrappedValue.unsupportedReason == nil
        return VStack(alignment: .leading, spacing: 6) {
            HStack {
                Text(w.leader ? "Squad leader" : "Worker \(index + 1)").font(.subheadline.weight(.semibold))
                if !w.role.isEmpty { Text(w.role).font(.caption).foregroundStyle(.secondary) }
                Spacer()
                if !w.leader && editable { Button("Make leader") { model.draft?.makeLeader(id) } }
                if editable { Button("Remove") { model.draft?.removeWorker(id) } }
            }
            HStack(spacing: Space.sm) {
                Picker("Agent", selection: binding(id, \.agent)) {
                    Text("From Loadout").tag("")
                    ForEach(AgentBuilderSheet.engineChoices, id: \.self) { Text(AgentBuilderSheet.engineLabels[$0] ?? $0).tag($0) }
                }
                .frame(maxWidth: 220)
                TextField("Model", text: binding(id, \.model)).textFieldStyle(.roundedBorder)
            }
            .disabled(!editable)
            Picker("Loadout", selection: Binding(
                get: { draft.wrappedValue.effectiveLoadout(of: w) },
                set: { model.draft?.setLoadout($0, for: id) })) {
                Text("None").tag("")
                ForEach(loadoutChoices(including: draft.wrappedValue.effectiveLoadout(of: w)), id: \.self) { Text($0).tag($0) }
            }
            .disabled(!editable)
            if let p = draft.wrappedValue.loadoutParam(of: w) {
                Text("Set by the template parameter \(p), so the launch sheet can change it per run.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            TextField("Verify command", text: binding(id, \.verify)).textFieldStyle(.roundedBorder).disabled(!editable)
            TextField("Task", text: binding(id, \.task), axis: .vertical)
                .lineLimit(2...5).textFieldStyle(.roundedBorder).disabled(!editable)
        }
        .padding(Space.sm)
        .background(RoundedRectangle(cornerRadius: Radius.sm).strokeBorder(Color.primary.opacity(0.12)))
        .accessibilityIdentifier("bots.builder.worker.\(index + 1)")
    }

    private func loadoutChoices(including current: String) -> [String] {
        var names = modes.map(\.name)
        if !current.isEmpty, !names.contains(current) { names.append(current) }
        return names
    }

    private var saveRow: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Button(model.saving ? "Saving" : "Save new version") { Task { await model.save() } }
                    .disabled(!model.canSave)
                    .accessibilityIdentifier("bots.builder.save")
                if let why = model.draft?.saveBlockReason, model.draft?.leaderProblem == nil || model.draft?.unsupportedReason != nil {
                    Text(why).font(.caption).foregroundStyle(.secondary)
                }
            }
            if let m = model.saveMessage { BotsNote(text: m).accessibilityIdentifier("bots.builder.saved") }
            if let e = model.saveError { BotsNote(text: e, bad: true).accessibilityIdentifier("bots.builder.saveError") }
        }
    }

    private var applyRow: some View {
        let target = BotsApplyTarget.resolve(picked: applyTarget, current: project, explicit: explicitApplyTarget)
        let name = (model.draft?.name ?? "").trimmingCharacters(in: .whitespaces)
        let saved = model.rows.contains { $0.name == name }
        return VStack(alignment: .leading, spacing: 4) {
            Divider()
            Text("Apply to project").font(.subheadline.weight(.semibold))
            Text("A project's default template opens ready in the launch sheet.").font(.caption).foregroundStyle(.secondary)
            HStack {
                Picker("Project", selection: Binding(get: { target ?? "" }, set: { applyTarget = $0 })) {
                    if target == nil { Text("Choose a project").tag("") }
                    ForEach(projects, id: \.self) { Text($0).tag($0) }
                }
                .frame(maxWidth: 260)
                .accessibilityIdentifier("bots.builder.applyProject")
                .onChange(of: applyTarget) { _, p in if !p.isEmpty { Task { await model.loadDefault(project: p) } } }
                Button("Apply") {
                    Task { await BotsApplyTarget.apply(model: model, picked: applyTarget, current: project,
                                                       explicit: explicitApplyTarget, template: name) }
                }
                    .disabled(!saved || target == nil)
                    .accessibilityIdentifier("bots.builder.apply")
                Button("Clear default") {
                    Task { await BotsApplyTarget.clear(model: model, picked: applyTarget, current: project,
                                                       explicit: explicitApplyTarget) }
                }
                    .disabled(target == nil)
            }
            if target == nil { Text("Pick the project this default is for.").font(.caption).foregroundStyle(.secondary) }
            if !saved { Text("Save the template first.").font(.caption).foregroundStyle(.secondary) }
            if let n = model.defaultNote { BotsNote(text: n) }
            if let e = model.defaultError { BotsNote(text: e, bad: true) }
        }
    }

    private var historyList: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let why = model.historyError {
                Divider()
                Text("Version history").font(.subheadline.weight(.semibold))
                Text(why).font(.caption).foregroundStyle(StatusPalette.bad).textSelection(.enabled)
                    .accessibilityIdentifier("bots.history.error")
                if let row = model.rows.first(where: { $0.name == model.openedFrom?.name }) {
                    Button("Retry") { Task { await model.open(row, version: model.openedFrom?.version) } }
                        .accessibilityLabel("Retry reading version history")
                }
            } else if !model.history.isEmpty {
                Divider()
                Text("Version history").font(.subheadline.weight(.semibold))
                ForEach(model.history) { h in
                    HStack {
                        Text("v\(h.version)").font(.body.monospacedDigit())
                        if let p = h.problem {
                            Text("unreadable: \(p)").font(.caption).foregroundStyle(.red)
                        } else {
                            Text(h.revision).font(.caption.monospaced()).foregroundStyle(.secondary)
                            Text(h.saved).font(.caption).foregroundStyle(.secondary)
                            Spacer()
                            if let row = model.rows.first(where: { $0.name == model.openedFrom?.name }) {
                                Button("Open") { Task { await model.open(row, version: h.version) } }
                                    .accessibilityLabel("Open version \(h.version)")
                            }
                        }
                    }
                }
            }
        }
        .accessibilityIdentifier("bots.history")
    }
}

struct BotsNote: View {
    let text: String
    var bad = false
    var body: some View {
        Text(text).font(.caption)
            .foregroundStyle(bad ? Color.red : Color.secondary)
            .fixedSize(horizontal: false, vertical: true)
            .textSelection(.enabled)
    }
}

/// Owns the model for one project's Bots section.
struct BotsSectionHost: View {
    let project: String
    let commandemPath: String?
    let projects: [String]
    var explicitApplyTarget = false
    @StateObject private var model: BotsModel
    @StateObject private var profiles: AgentProfilesModel

    init(project: String, commandemPath: String?, projects: [String], explicitApplyTarget: Bool = false) {
        self.explicitApplyTarget = explicitApplyTarget
        self.project = project
        self.commandemPath = commandemPath
        self.projects = projects
        _model = StateObject(wrappedValue: BotsModel { args in
            await CommandemExec.capture(commandemPath: commandemPath, args, timeout: 60)
        })
        _profiles = StateObject(wrappedValue: AgentProfilesModel(run: { args in
            await CommandemExec.capture(commandemPath: commandemPath, args, timeout: 60)
        }, generateRun: { args in
            await CommandemExec.capture(commandemPath: commandemPath, args, timeout: 180)
        }))
    }

    var body: some View {
        BotsSectionView(model: model, project: project, projects: projects, profiles: profiles,
                        explicitApplyTarget: explicitApplyTarget) {
            AgentPersonaSettingsPane(project: project, commandemPath: commandemPath)
        }
    }
}

/// Which project an Apply or Clear acts on. Pure, so a test can prove the
/// picked project (not the page's current one) is the one that is written.
enum BotsApplyTarget {
    /// The picked project when there is one; otherwise the current project,
    /// unless the page needs an explicit choice (the fleet page), then nil.
    static func resolve(picked: String, current: String, explicit: Bool) -> String? {
        if !picked.isEmpty { return picked }
        return explicit ? nil : current
    }

    /// What the Apply button runs: resolve the target, then write that project's
    /// default. Never writes when no project was chosen.
    @MainActor static func apply(model: BotsModel, picked: String, current: String, explicit: Bool,
                                 template: String) async {
        guard let target = resolve(picked: picked, current: current, explicit: explicit) else { return }
        await model.applyToProject(target, template: template)
    }

    /// What "Clear default" runs; same target rule as Apply.
    @MainActor static func clear(model: BotsModel, picked: String, current: String, explicit: Bool) async {
        guard let target = resolve(picked: picked, current: current, explicit: explicit) else { return }
        await model.clearDefault(project: target)
    }
}

/// The launch sheet's "Manage templates" link: close the sheet, then queue the
/// Bots page. Pure so a test can prove both effects and the route.
enum BotsLaunchLink {
    static func open(sheetShown: inout Bool, queue: (String) -> Void) {
        sheetShown = false
        queue(WorkPane.bots.command)
    }
}

/// The "Default for ..." line of the templates card.
enum BotsDefaultLine {
    /// `readFor` is the project `template` was read for. The line speaks only
    /// about `target` (the Apply picker's project), never about another one.
    static func text(template: String?, readFor: String?, target: String?, explicit: Bool) -> String? {
        guard let target else { return explicit ? "Pick a project to see its default." : nil }
        guard readFor == target, let template else { return nil }
        return "Default for \(target): \(template)"
    }
}
