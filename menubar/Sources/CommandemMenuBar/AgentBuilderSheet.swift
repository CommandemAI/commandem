import SwiftUI

// Agent Builder sheet (Mission m-ad137ec2, docs/design-agent-builder.md
// section 8's U1/U2/U3 split): reached from the Personas pane
// (AgentPersonaSettings.swift), lists the project's existing agents (reusing
// the SAME list the Personas pane already loaded -- no second CLI call for
// the same rows) and creates a new commandem.agent v1 definition from one of
// the built-in templates.
//
// U1 (task t-04075665) shipped the plain list + form. U2 (task t-761b418c)
// adds: the template GALLERY (`AgentTemplateGallery`/`AgentTemplateCard` in
// AgentBuilderGallery.swift -- cards grouped by category, with a search box,
// replacing the cramped scrolling list `AgentTemplateRow` used); the RAW
// toggle below (`rawSection`: the local definition's exact stored source via
// the CLI's `--source`, or a preview of its Managed Agents export, both
// read-only in `CommandemSourceEditor`); and the COMPILE PREVIEW
// (`compileSection` -> `AgentCompilePreviewView` in
// AgentBuilderCompileView.swift, a one-document DiffDoc/DiffText-style
// render of what every engine target would write, plus an explicit, separate
// Apply action). `AgentTemplateRow` stays defined below for
// `AgentBuilderModelTests`; the sheet itself no longer renders it.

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

/// Which definition the Inspector (Raw / Compile preview) below the
/// create form is currently showing: the one just created, or an existing
/// agent the user tapped in the left list. Deliberately separate state from
/// `model.created` -- selecting an existing agent must not disturb the
/// create form's own success banner, and vice versa.
enum AgentBuilderFocus {
    case created(AgentCreatedDefinition)
    case existing(AgentPersonaFile)

    var slug: String {
        switch self {
        case .created(let c): return c.slug
        case .existing(let a): return AgentBuilderFocus.slugFromPath(a.path)
        }
    }
    var name: String {
        switch self {
        case .created(let c): return c.name
        case .existing(let a): return a.name
        }
    }

    /// A template-created definition's `.claude/agents/<slug>.md` filename
    /// IS its commandem.agent slug (compile writes both from the same
    /// slug) -- so for a legacy/hand-authored persona with no matching
    /// `.commandem/agents/<slug>.*`, this is a best-effort guess that
    /// `--source`/`--compile` will cleanly refuse on (surfaced as a plain
    /// error, never a crash), not a guarantee every existing row has one.
    static func slugFromPath(_ path: String) -> String {
        let base = (path as NSString).lastPathComponent
        return (base as NSString).deletingPathExtension
    }
}

/// Raw tab: the local definition's exact stored source, or a preview of its
/// Managed Agents export -- the design doc's "a second read-only Raw tab
/// previews the Managed Agents export" (section 6.2).
enum AgentBuilderRawMode { case local, managed }

/// Inspector tab: Raw source, or the compile dry-run preview.
enum AgentBuilderInspectorTab { case raw, compile }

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

    // U2: the Inspector below the create form (Raw / Compile preview), and
    // which definition it is currently showing.
    @State private var focus: AgentBuilderFocus? = nil
    @State private var rawMode: AgentBuilderRawMode = .local
    @State private var inspectorTab: AgentBuilderInspectorTab = .raw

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
    /// `inspecting` + `rawSource`/`managedExport`/`compilePreview` seed the
    /// U2 Inspector states (Raw/Compile) without a CLI round trip either.
    init(fixtureProject: String, existingAgents: [AgentPersonaFile],
        templates: [AgentTemplateInfo], preselect: AgentTemplateInfo? = nil,
        name: String = "",
        created: (AgentCreatedDefinition, AgentValidateResult?, AgentCompileResult?)? = nil,
        inspecting: AgentBuilderFocus? = nil,
        inspectorTab: AgentBuilderInspectorTab = .raw,
        rawMode: AgentBuilderRawMode = .local,
        rawSource: AgentSourceResult? = nil,
        managedExport: String? = nil,
        compilePreview: AgentCompileResult? = nil) {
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
        if let rawSource { seeded.seedSource(rawSource) }
        if let managedExport { seeded.seedManagedExport(managedExport) }
        if let compilePreview { seeded.seedCompilePreview(compilePreview) }
        _model = State(initialValue: seeded)
        _selectedTemplate = State(initialValue: preselect)
        _name = State(initialValue: name)
        _focus = State(initialValue: inspecting ?? created.map { .created($0.0) })
        _inspectorTab = State(initialValue: inspectorTab)
        _rawMode = State(initialValue: rawMode)
    }

    private var trimmedName: String { name.trimmingCharacters(in: .whitespaces) }
    private var nameTaken: Bool {
        !trimmedName.isEmpty
            && existingAgents.contains { $0.name.caseInsensitiveCompare(trimmedName) == .orderedSame }
    }
    private var canCreate: Bool {
        selectedTemplate != nil && !trimmedName.isEmpty && !nameTaken && !model.creating
    }

    // Owner review (coordinator follow-up, same day): the Inspector's added
    // height was squeezing the VStack above it -- a plain VStack has no
    // notion of "this part is fixed, that part scrolls," so once total
    // content exceeded the sheet's fixed 760pt frame, the title/subtitle at
    // the TOP got pushed off-screen and overlapped the "Existing" label
    // instead of the BOTTOM simply clipping. The fix is a stable two-region
    // layout: a FIXED header (title, Done, subtitle -- never inside a
    // scroller, so it can never move) and a ScrollView for everything whose
    // height varies with state (the create form AND the Inspector). This is
    // the render doctrine's "fixed heights / no flexible frames inside
    // nested stacks" rule applied at the SHEET level, not just per-document.
    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            header
            Divider()
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    HSplitView {
                        existingSection.frame(minWidth: 220, idealWidth: 260, maxHeight: .infinity, alignment: .top)
                        newFromTemplateSection.frame(minWidth: 440, idealWidth: 540, maxHeight: .infinity, alignment: .top)
                    }
                    // A FIXED height, not a `minHeight` floor: inside a
                    // vertical ScrollView the parent offers unbounded
                    // height, so a bare floor has nothing to measure
                    // against and the split can collapse unpredictably.
                    .frame(height: 360)

                    if let created = model.created {
                        createdSummary(created)
                    }
                    if !model.createError.isEmpty {
                        Text(model.createError).font(.caption).foregroundStyle(.red)
                    }

                    if let focus {
                        Divider()
                        inspectorSection(focus)
                    }
                }
                .padding(20)
            }
        }
        .frame(width: 880, height: 760)
        .task {
            guard !fixture else { return }
            await model.loadTemplates(path: commandemPath)
        }
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text("Agent Builder").font(.headline)
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            Text(project.isEmpty ? "Create an agent from a template."
                : "Create an agent for \(project) from a template.")
                .font(.caption).foregroundStyle(.secondary)
        }
        .padding(20)
        .padding(.bottom, 12)
    }

    private func isFocused(_ agent: AgentPersonaFile) -> Bool {
        if case .existing(let current) = focus { return current.id == agent.id }
        return false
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
                            Button {
                                if isFocused(agent) { focus = nil } else { focus = .existing(agent) }
                            } label: {
                                HStack(alignment: .top, spacing: 6) {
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
                                    Spacer(minLength: 0)
                                    if isFocused(agent) {
                                        Image(systemName: "checkmark.circle.fill")
                                            .font(.caption2).foregroundStyle(Color.accentColor)
                                    }
                                }
                                // Trailing room so a long name/description never
                                // crowds the HSplitView divider.
                                .padding(.trailing, 4)
                                .padding(.vertical, 4)
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                        }
                    }
                }
            }
            Spacer(minLength: 0)
            Text("Tap an existing agent to inspect its raw definition or compile preview below.")
                .font(.caption2).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(.trailing, 2)
    }

    private var newFromTemplateSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("New from template").font(.subheadline.weight(.medium))
            galleryArea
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

    /// U2: the gallery replaces the plain scrolling list (`AgentTemplateRow`
    /// stays defined above, still exercised by `AgentBuilderModelTests` --
    /// a row-shaped fallback worth keeping tested even though the sheet no
    /// longer renders it directly).
    @ViewBuilder private var galleryArea: some View {
        if model.loadingTemplates {
            ProgressView().frame(maxWidth: .infinity, minHeight: 200)
        } else if !model.templatesError.isEmpty {
            Text(model.templatesError).font(.caption).foregroundStyle(.red)
        } else {
            AgentTemplateGallery(templates: model.templates, selected: selectedTemplate) { template in
                selectedTemplate = template
                if trimmedName.isEmpty { name = template.name }
            }
            .frame(minHeight: 230, maxHeight: 320)
            .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator))
        }
    }

    /// The compile preview (what every other engine target would write, and
    /// its warnings) used to be rendered here as individual capped
    /// SwiftUI rows; U2 moved that into the Inspector's Compile tab below,
    /// through `AgentCompilePreviewView`'s one-document render (never a
    /// `ForEach` of warning rows). This stays the plain create-result
    /// banner: created + schema/policy/gate validity only.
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
            Text("See the compile preview below for what every other engine would write.")
                .font(.caption2).foregroundStyle(.secondary)
        }
    }

    private func create() {
        guard canCreate, let template = selectedTemplate else { return }
        Task {
            let ok = await model.createFromTemplate(path: commandemPath, project: project,
                                                     name: trimmedName, templateSlug: template.slug,
                                                     engine: engine)
            if ok, let created = model.created {
                focus = .created(created)
                rawMode = .local
                inspectorTab = .compile
            }
            if ok { onCreated() }
        }
    }

    // MARK: - Inspector (U2: Raw toggle + Compile preview)

    /// `focus`'s panel: a Raw/Compile segmented picker over whichever
    /// definition is focused (just created, or an existing agent tapped in
    /// the left list). Each sub-view loads its own data lazily via its own
    /// `.task(id:)`, so switching tabs/modes never re-fetches data the user
    /// hasn't asked to see yet.
    private func inspectorSection(_ focus: AgentBuilderFocus) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text("Inspecting \(focus.name)").font(.subheadline.weight(.medium))
                Spacer()
                Picker("", selection: $inspectorTab) {
                    Text("Raw").tag(AgentBuilderInspectorTab.raw)
                    Text("Compile preview").tag(AgentBuilderInspectorTab.compile)
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .frame(width: 220)
            }
            switch inspectorTab {
            case .raw: rawSection(focus.slug)
            case .compile: compileSection(focus.slug)
            }
        }
    }

    /// Raw tab: the local definition's exact stored source (TOML/YAML/JSON,
    /// read via the CLI's `--source`, never parsed Swift-side), or a
    /// preview of its Managed Agents export (`--export --to
    /// managed-agents`) -- the design doc's "a second read-only Raw tab
    /// previews the Managed Agents export" (section 6.2). `.constant(...)`
    /// makes `CommandemSourceEditor` read-only here: nothing ever reads the
    /// binding back, so a stray keystroke in the preview has nowhere to go.
    private func rawSection(_ slug: String) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Picker("", selection: $rawMode) {
                Text("Local definition").tag(AgentBuilderRawMode.local)
                Text("Managed Agents export").tag(AgentBuilderRawMode.managed)
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .frame(width: 280)

            switch rawMode {
            case .local:
                if model.loadingSource {
                    ProgressView().frame(maxWidth: .infinity, minHeight: 100)
                } else if !model.sourceError.isEmpty {
                    Text(model.sourceError).font(.caption).foregroundStyle(.red)
                } else if let source = model.source {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("\(source.path)  \u{00b7}  \(source.format)")
                            .font(.caption2).foregroundStyle(.secondary)
                        CommandemSourceEditor(text: .constant(source.data), languageHint: source.format)
                            // A fixed height, never a floor-only/banded flex
                            // frame: CommandemSourceEditor's fitting size is
                            // bounds-dependent, and `.frame(minHeight:
                            // maxHeight:)` with a finite max consults it on
                            // every layout pass -- the ComposerField storm
                            // class (RenderStormGuardTests.
                            // testSourceEditorNeverUnderFloorOnlyFlexFrame).
                            .frame(height: 190)
                            .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator))
                    }
                } else {
                    ProgressView().frame(maxWidth: .infinity, minHeight: 100)
                }
            case .managed:
                if model.loadingManagedExport {
                    ProgressView().frame(maxWidth: .infinity, minHeight: 100)
                } else if !model.managedExportError.isEmpty {
                    Text(model.managedExportError).font(.caption).foregroundStyle(.red)
                } else {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Preview only. Nothing is sent to Managed Agents from here.")
                            .font(.caption2).foregroundStyle(.secondary)
                        CommandemSourceEditor(text: .constant(model.managedExport), languageHint: "json")
                            // Fixed height; see the matching comment above.
                            .frame(height: 190)
                            .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator))
                    }
                }
            }
        }
        .task(id: "\(slug)|\(String(describing: rawMode))") {
            guard !fixture else { return }
            switch rawMode {
            case .local:
                await model.loadSource(path: commandemPath, project: project, slug: slug)
            case .managed:
                await model.loadManagedExport(path: commandemPath, project: project, slug: slug)
            }
        }
    }

    /// Compile tab: the dry-run preview of what every engine target WOULD
    /// write, through `AgentCompilePreviewView`'s one-document render.
    /// Nothing is written until the user taps Apply there -- a separate,
    /// explicit action from merely viewing this tab.
    private func compileSection(_ slug: String) -> some View {
        Group {
            // Guard on `preview.slug == slug`: switching focus before a
            // slower previous load finishes must never show stale data for
            // the WRONG agent under the newly selected one's name.
            if let preview = model.compilePreview, preview.slug == slug {
                AgentCompilePreviewView(result: preview, applying: model.applying,
                                        applyError: model.applyError) { force in
                    Task {
                        await model.applyCompile(path: commandemPath, project: project,
                                                 slug: slug, engine: "all", force: force)
                    }
                }
            } else {
                ProgressView().frame(maxWidth: .infinity, minHeight: 140)
            }
        }
        .task(id: slug) {
            guard !fixture else { return }
            await model.loadCompilePreview(path: commandemPath, project: project, slug: slug)
        }
    }
}
