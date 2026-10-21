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
            Text(project.isEmpty ? "Create an agent from a template."
                : "Create an agent for \(project) from a template.")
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
                                    .lineLimit(1).truncationMode(.tail)
                                if !agent.description.isEmpty {
                                    Text(agent.description).font(.caption2)
                                        .foregroundStyle(.secondary)
                                        .lineLimit(2).truncationMode(.tail)
                                        .fixedSize(horizontal: false, vertical: true)
                                }
                            }
                            // Trailing room so a long name/description never
                            // crowds the HSplitView divider.
                            .padding(.trailing, 12)
                            .padding(.vertical, 4)
                        }
                    }
                }
            }
            Spacer(minLength: 0)
        }
        .padding(.trailing, 2)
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
                Text("Default (from template)").tag("all")
                ForEach(AgentBuilderSheet.engineChoices, id: \.self) { e in
                    Text(AgentBuilderSheet.engineLabels[e] ?? e.capitalized).tag(e)
                }
            }
            .frame(maxWidth: 320)
            Text("Sets which engine this agent is routed to. Create always writes a Claude file now; "
                + "other engines are added later from Compile.")
                .font(.caption2).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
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
    /// Plain display names for the engine picker. `.capitalized` already
    /// gets claude/codex/gemini/antigravity/local right; this exists so a
    /// future engine with an acronym or multi-word name (unlikely here, but
    /// the precedent other pickers in the app follow) doesn't silently get
    /// a wrong auto-capitalized label.
    static let engineLabels: [String: String] = [
        "claude": "Claude", "codex": "Codex", "gemini": "Gemini",
        "antigravity": "Antigravity", "local": "Local",
    ]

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

    /// How many of a compile dry-run's warnings to show as individual lines
    /// before collapsing the rest into a "+N more" line -- the same capped-
    /// list convention the design doc's affordance ledger specifies for
    /// warning rows (section 6.2).
    static let maxShownWarnings = 6

    private func createdSummary(_ created: AgentCreatedDefinition) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text("Created \(created.name).")
                .font(.caption).foregroundStyle(.green)
            if let validation = model.validation {
                if validation.valid {
                    let checks = ["schema", "fleet policy"] + (validation.gate != nil ? ["outcome check"] : [])
                    Text("Checks passed: \(checks.joined(separator: ", ")).")
                        .font(.caption2).foregroundStyle(.secondary)
                } else {
                    let detail = validation.error.isEmpty
                        ? (validation.gate?.error ?? "invalid") : validation.error
                    Text("Checks failed: \(detail)")
                        .font(.caption2).foregroundStyle(.red)
                }
            }
            if let compile = model.compilePreview {
                // --create already wrote the claude target (the legacy
                // --create parity); every OTHER target this compile preview
                // named is a real engine this definition could still be
                // added to, not yet written.
                let moreEngines = compile.targets.filter { $0.target != "claude" }.count
                if moreEngines > 0 {
                    Text("Ready to add for \(moreEngines) more "
                        + (moreEngines == 1 ? "engine" : "engines") + " (not written yet).")
                        .font(.caption2).foregroundStyle(.secondary)
                }
                let warnings = compile.targets.flatMap { target in
                    target.warnings.map { (target: target.target, warning: $0) }
                }
                if !warnings.isEmpty {
                    VStack(alignment: .leading, spacing: 2) {
                        ForEach(Array(warnings.prefix(Self.maxShownWarnings).enumerated()), id: \.offset) { _, row in
                            Text("\u{26A0} \(row.target): \(row.warning.message)")
                                .font(.caption2).foregroundStyle(.orange)
                                .lineLimit(2).fixedSize(horizontal: false, vertical: true)
                        }
                        if warnings.count > Self.maxShownWarnings {
                            Text("+\(warnings.count - Self.maxShownWarnings) more")
                                .font(.caption2).foregroundStyle(.secondary)
                        }
                    }
                }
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
