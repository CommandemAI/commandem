import SwiftUI

// Agent Builder sheet (Mission m-ad137ec2 task t-04075665, U1 slice): reached
// from the Personas pane (AgentPersonaSettings.swift), lists the project's
// existing agents (reusing the SAME list the Personas pane already loaded --
// no second CLI call for the same rows) and creates a new commandem.agent v1
// definition from one of the built-in templates. The template gallery's
// visual cards, the Raw TOML/Managed toggle, and the DiffDoc compile preview
// are deliberately NOT here -- U2's job (docs/design-agent-builder.md
// section 8's U1/U2/U3 split). This slice is a plain list + form, same
// "short shallow Form" render class the rest of Settings uses.

/// One row in the template list. Equatable + closures excluded from `==`
/// (the `onSelect` callback is freshly captured on every parent body eval;
/// only the template's own value data and selection state should force a
/// re-render -- the same boundary AgentRunRow/MissionStageRow hold).
struct AgentTemplateRow: View, Equatable {
    let template: AgentTemplateInfo
    let selected: Bool
    var onSelect: () -> Void = {}

    // Test-only body-eval probe (PaneRowBoundaryTests pattern): nil in
    // production, one static nil-check per body eval.
    static var bodyEvalProbe: ((AgentTemplateInfo) -> Void)?

    static func == (l: AgentTemplateRow, r: AgentTemplateRow) -> Bool {
        l.template == r.template && l.selected == r.selected
    }

    var body: some View {
        let _ = Self.bodyEvalProbe?(template)
        Button(action: onSelect) {
            HStack(alignment: .top, spacing: 8) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(template.name).font(.body.weight(.medium))
                    if !template.description.isEmpty {
                        Text(template.description).font(.caption)
                            .foregroundStyle(.secondary).lineLimit(2)
                    }
                }
                Spacer()
                if !template.engine.isEmpty {
                    Text(template.engine).font(.caption2).foregroundStyle(.secondary)
                }
                Image(systemName: selected ? "checkmark.circle.fill" : "circle")
                    .foregroundStyle(selected ? Color.accentColor : Color.secondary.opacity(0.4))
            }
            .padding(.vertical, 5)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

struct AgentBuilderSheet: View {
    let project: String
    let commandemPath: String?
    /// The project's existing agents, as already loaded by the Personas pane
    /// this sheet extends (`AgentPersonaSettingsModel.agents`) -- a new
    /// template-created definition also compiles a claude target (the same
    /// --create parity the legacy path always had), so it already belongs to
    /// this same list rather than needing a separate commandem.agent listing
    /// call.
    let existingAgents: [AgentPersonaFile]
    /// Called once a definition was actually created, so the caller can
    /// reload its own (shared) listing.
    var onCreated: () -> Void = {}

    @Environment(\.dismiss) private var dismiss
    @State private var model = AgentBuilderModel()
    @State private var selectedTemplate: AgentTemplateInfo? = nil
    @State private var name = ""
    @State private var engine = "all"

    private let fixture: Bool

    init(project: String, commandemPath: String?, existingAgents: [AgentPersonaFile],
        onCreated: @escaping () -> Void = {}) {
        self.project = project
        self.commandemPath = commandemPath
        self.existingAgents = existingAgents
        self.onCreated = onCreated
        fixture = false
    }

    /// Snapshot/live-snapshot harness: a seeded template list, no CLI round
    /// trip. `preselect` lets a fixture show the "about to create" state;
    /// `created` lets it show the post-create summary state instead.
    init(fixtureProject: String, existingAgents: [AgentPersonaFile],
        templates: [AgentTemplateInfo], preselect: AgentTemplateInfo? = nil,
        name: String = "",
        created: (AgentCreatedDefinition, AgentValidateResult?, AgentCompileResult?)? = nil) {
        project = fixtureProject
        commandemPath = nil
        self.existingAgents = existingAgents
        onCreated = {}
        fixture = true
        let seeded = AgentBuilderModel()
        seeded.seedFixture(templates: templates)
        if let created {
            seeded.seedCreated(created.0, validation: created.1, compilePreview: created.2)
        }
        _model = State(initialValue: seeded)
        _selectedTemplate = State(initialValue: preselect)
        _name = State(initialValue: name)
    }

    private var trimmedName: String { name.trimmingCharacters(in: .whitespaces) }
    private var nameTaken: Bool {
        !trimmedName.isEmpty
            && existingAgents.contains { $0.name.caseInsensitiveCompare(trimmedName) == .orderedSame }
    }
    private var canCreate: Bool {
        selectedTemplate != nil && !trimmedName.isEmpty && !nameTaken && !model.creating
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Text("Agent Builder").font(.headline)
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            Text(project.isEmpty ? "Commandem-compatible agent definitions, built from a template."
                : "Commandem-compatible agent definitions for \(project), built from a template.")
                .font(.caption).foregroundStyle(.secondary)

            HSplitView {
                existingSection.frame(minWidth: 200, idealWidth: 230, maxHeight: .infinity, alignment: .top)
                newFromTemplateSection.frame(minWidth: 340, maxHeight: .infinity, alignment: .top)
            }
            .frame(minHeight: 320)

            if let created = model.created {
                createdSummary(created)
            }
            if !model.createError.isEmpty {
                Text(model.createError).font(.caption).foregroundStyle(.red)
            }
        }
        .padding(20)
        .frame(width: 700, height: 540)
        .task {
            guard !fixture else { return }
            await model.loadTemplates(path: commandemPath)
        }
    }

    private var existingSection: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("Existing").font(.subheadline.weight(.medium))
            if existingAgents.isEmpty {
                Text("No agents yet in this project.")
                    .font(.caption).foregroundStyle(.secondary)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) {
                        ForEach(existingAgents) { agent in
                            VStack(alignment: .leading, spacing: 1) {
                                Text(agent.name).font(.callout)
                                if !agent.description.isEmpty {
                                    Text(agent.description).font(.caption2)
                                        .foregroundStyle(.secondary).lineLimit(1)
                                }
                            }
                            .padding(.vertical, 4)
                        }
                    }
                }
            }
            Spacer(minLength: 0)
        }
    }

    private var newFromTemplateSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("New from template").font(.subheadline.weight(.medium))
            templateList
            TextField("Name", text: $name)
            if nameTaken {
                Text("An agent named \u{201c}\(trimmedName)\u{201d} already exists in this project.")
                    .font(.caption2).foregroundStyle(.orange)
            }
            Picker("Engine", selection: $engine) {
                Text("All (claude + compile targets later)").tag("all")
                ForEach(AgentBuilderSheet.engineChoices, id: \.self) { e in
                    Text(e.capitalized).tag(e)
                }
            }
            .frame(maxWidth: 320)
            HStack {
                Spacer()
                if model.creating { ProgressView().controlSize(.small) }
                Button("Create") { create() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(!canCreate)
            }
        }
    }

    static let engineChoices = ["claude", "codex", "gemini", "antigravity", "local"]

    @ViewBuilder private var templateList: some View {
        if model.loadingTemplates {
            ProgressView().frame(maxWidth: .infinity, minHeight: 120)
        } else if !model.templatesError.isEmpty {
            Text(model.templatesError).font(.caption).foregroundStyle(.red)
        } else if model.templates.isEmpty {
            Text("No built-in templates available.").font(.caption).foregroundStyle(.secondary)
        } else {
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(model.templates) { template in
                        AgentTemplateRow(template: template,
                                         selected: selectedTemplate?.slug == template.slug) {
                            selectedTemplate = template
                            if trimmedName.isEmpty { name = template.name }
                        }
                        .equatable()
                        if template.id != model.templates.last?.id { Divider() }
                    }
                }
            }
            .frame(maxHeight: 190)
            .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator))
        }
    }

    private func createdSummary(_ created: AgentCreatedDefinition) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text("Created \u{201c}\(created.name)\u{201d} (\(created.slug)) from the \(created.template) template.")
                .font(.caption).foregroundStyle(.green)
            if let validation = model.validation {
                if validation.valid {
                    Text("Validated: schema, fleet policy, and its outcome gate (if any) all check out.")
                        .font(.caption2).foregroundStyle(.secondary)
                } else {
                    let detail = validation.error.isEmpty
                        ? (validation.gate?.error ?? "invalid") : validation.error
                    Text("Validation found a problem: \(detail)")
                        .font(.caption2).foregroundStyle(.red)
                }
            }
            if let compile = model.compilePreview {
                Text("Compile preview (nothing written yet beyond the claude target --create already wrote): "
                    + "\(compile.fileCount) file(s) across \(compile.targets.count) engine target(s), "
                    + "\(compile.warningCount) warning(s).")
                    .font(.caption2).foregroundStyle(.secondary)
            }
        }
    }

    private func create() {
        guard canCreate, let template = selectedTemplate else { return }
        Task {
            let ok = await model.createFromTemplate(path: commandemPath, project: project,
                                                     name: trimmedName, templateSlug: template.slug,
                                                     engine: engine)
            if ok { onCreated() }
        }
    }
}
