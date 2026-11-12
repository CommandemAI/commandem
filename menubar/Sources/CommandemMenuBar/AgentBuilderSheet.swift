import AppKit
import SwiftUI
import UniformTypeIdentifiers

// Agent Builder sheet (Mission m-ad137ec2, docs/design-agent-builder.md
// section 8's U1/U2/U3 split): reached from the Personas pane
// (AgentPersonaSettings.swift), lists the project's existing agents (reusing
// the SAME list the Personas pane already loaded -- no second CLI call for
// the same rows) and creates a new commandem.agent v1 definition from one of
// the built-in templates, or imports one from a Managed Agents file.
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
//
// U3 (task t-a955b0d5) adds a second "New agent" starting point alongside
// the template gallery: IMPORT a Managed Agents YAML/JSON file
// (`importFileSection` -> `AgentImportPreviewView` in
// AgentBuilderImport.swift, the same document-not-rows mapping table the
// design doc's affordance ledger calls for). It also extends the existing
// Raw toggle with a third mode -- a Managed Agents DEPLOY preview -- plus
// copy/save actions on the Managed export mode. Executing a deploy
// (`--execute`, which actually mints a hosted agent) is deliberately not
// reachable from this app; see `rawSection`'s `.deploy` case for the exact
// copy stating that.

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
    /// U3: a definition just IMPORTED (and saved via `--import --apply`) --
    /// kept as its own case rather than reusing `.created`, since an import
    /// result carries no `template` field.
    case imported(AgentImportResult)
    case existing(AgentPersonaFile)

    var slug: String {
        switch self {
        case .created(let c): return c.slug
        case .imported(let i): return i.slug
        case .existing(let a): return AgentBuilderFocus.slugFromPath(a.path)
        }
    }
    var name: String {
        switch self {
        case .created(let c): return c.name
        case .imported(let i): return i.name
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

/// Raw tab: the local definition's exact stored source, a preview of its
/// Managed Agents export, or (U3) a preview of its Managed Agents DEPLOY
/// request -- the design doc's "a second read-only Raw tab previews the
/// Managed Agents export" (section 6.2), extended with the deploy preview
/// this unit adds.
enum AgentBuilderRawMode { case local, managed, deploy }

/// Inspector tab: Raw source, or the compile dry-run preview.
enum AgentBuilderInspectorTab { case edit, raw, compile }

/// U3: which "New agent" starting point the create section currently shows
/// -- the existing template gallery, or importing a Managed Agents file.
/// What the "Discard unsaved changes?" prompt will do once confirmed.
enum AgentBuilderPendingNav { case focus(AgentBuilderFocus?), close }

enum AgentBuilderCreationMode { case template, importFile }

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
    // Round 2: the field editor for the focused agent, and the "discard
    // unsaved changes?" guard when focus would move away from a dirty draft.
    @State private var editor = AgentEditorModel()
    @State private var pendingNav: AgentBuilderPendingNav? = nil
    @State private var selectedTemplate: AgentTemplateInfo? = nil
    @State private var name = ""
    @State private var engine = "all"

    // U2: the Inspector below the create form (Raw / Compile preview), and
    // which definition it is currently showing.
    @State private var focus: AgentBuilderFocus? = nil
    @State private var rawMode: AgentBuilderRawMode = .local
    @State private var inspectorTab: AgentBuilderInspectorTab = .edit
    // U2 Raw/Managed export: which wire format is currently requested.
    @State private var managedExportYAML = false

    // U3: the "New agent" starting point (template gallery vs importing a
    // Managed Agents file), and the import form's own fields.
    @State private var creationMode: AgentBuilderCreationMode = .template
    @State private var importFileURL: URL? = nil
    @State private var importNameOverride = ""
    @State private var importEncoding = ""

    // Round 1: rename/delete of the focused agent (definition-level CLI).
    @State private var renameTarget: AgentBuilderFocus? = nil
    @State private var renameText = ""
    @State private var deleteTarget: AgentBuilderFocus? = nil

    private let fixture: Bool
    /// 760 in the app; a taller value only for the off-screen snapshot of the
    /// editor, which cannot scroll to show its lower fields.
    private var sheetHeight: CGFloat = 760
    private var editingFocused: Bool { focus != nil && inspectorTab == .edit }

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
    /// U3 adds `creationMode` (show the import form instead of the
    /// template gallery), `importFileName` (the import form's "Choose
    /// file..." row -- must name the SAME file `importPreview` was
    /// generated from, or the fixture shows a mismatch exactly like the
    /// one the coordinator review caught), `importPreview` (the
    /// mapping-document state, pre- or post-apply per its own `applied`
    /// field) and `deployPreviewText` (the Raw tab's Deploy mode).
    init(fixtureProject: String, existingAgents: [AgentPersonaFile],
        templates: [AgentTemplateInfo], preselect: AgentTemplateInfo? = nil,
        name: String = "",
        created: (AgentCreatedDefinition, AgentValidateResult?, AgentCompileResult?)? = nil,
        inspecting: AgentBuilderFocus? = nil,
        inspectorTab: AgentBuilderInspectorTab = .raw,
        rawMode: AgentBuilderRawMode = .local,
        rawSource: AgentSourceResult? = nil,
        managedExport: String? = nil,
        compilePreview: AgentCompileResult? = nil,
        creationMode: AgentBuilderCreationMode = .template,
        importFileName: String? = nil,
        importPreview: AgentImportResult? = nil,
        deployPreviewText: String? = nil,
        nameCheck: AgentNameCheck? = nil,
        gateDraft: String? = nil,
        lifecycleError: String = "",
        editorFields: AgentEditorFields? = nil,
        editorDraft: AgentEditorFields? = nil,
        editorVerdict: AgentSetResult? = nil,
        editorSaveError: String = "",
        sheetHeight: CGFloat = 760) {
        project = fixtureProject
        self.sheetHeight = sheetHeight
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
        if let compilePreview { seeded.seedCompilePreview(compilePreview) }
        if let importPreview { seeded.seedImportPreview(importPreview) }
        if let nameCheck { seeded.seedNameCheck(nameCheck, text: name.trimmingCharacters(in: .whitespaces)) }
        if !lifecycleError.isEmpty { seeded.seedLifecycleError(lifecycleError) }
        // An import preview only becomes a real, on-disk definition the
        // Inspector (Raw/Compile) can read once `applied` is true -- a
        // not-yet-saved preview stays in the import form's own mapping
        // view instead, never promoted to `focus`.
        let resolvedFocus = inspecting ?? created.map { .created($0.0) }
            ?? (importPreview?.applied == true ? importPreview.map { .imported($0) } : nil)
        // Coordinator review (U3): `seedManagedExport`/`seedDeployPreview`
        // now require the slug the content belongs to, the same identity
        // guard a real load tags -- so a FIXTURE can no longer show one
        // agent's Managed export/deploy text under a DIFFERENT agent's
        // "Inspecting X" header either (58p's reported inconsistency).
        // Pass the RESOLVED focus's slug, never a caller-guessed one, so a
        // fixture that forgets to keep `inspecting`/`rawMode`/`managedExport`
        // in sync fails CLOSED (shows nothing) rather than silently
        // mismatched.
        if let managedExport, let slug = resolvedFocus?.slug {
            seeded.seedManagedExport(managedExport, slug: slug)
        }
        if let deployPreviewText, let slug = resolvedFocus?.slug {
            seeded.seedDeployPreview(deployPreviewText, slug: slug)
        }
        if let gateDraft, let slug = resolvedFocus?.slug ?? created?.0.slug {
            seeded.seedGateDraft(gateDraft, slug: slug)
        }
        if let editorFields, let slug = resolvedFocus?.slug {
            let e = AgentEditorModel()
            e.seedLoaded(editorFields, slug: slug, draft: editorDraft, verdict: editorVerdict, saveError: editorSaveError)
            _editor = State(initialValue: e)
        }
        _model = State(initialValue: seeded)
        _selectedTemplate = State(initialValue: preselect)
        _name = State(initialValue: name)
        _focus = State(initialValue: resolvedFocus)
        _inspectorTab = State(initialValue: inspectorTab)
        _rawMode = State(initialValue: rawMode)
        _creationMode = State(initialValue: creationMode)
        _importFileURL = State(initialValue: importFileName.map { URL(fileURLWithPath: "/tmp/\($0)") })
    }

    private var trimmedName: String { name.trimmingCharacters(in: .whitespaces) }
    private var nameTaken: Bool {
        !trimmedName.isEmpty
            && existingAgents.contains { $0.name.caseInsensitiveCompare(trimmedName) == .orderedSame }
    }
    /// The CLI's `--check-name` answer for exactly the text typed now (nil
    /// until the debounced check lands, or on an older binary).
    private var nameCheck: AgentNameCheck? { model.nameCheck(for: name) }
    /// Inline message under the Name field: the CLI's normalized check wins;
    /// the already-loaded list is the instant fallback while it is in flight.
    private var nameMessage: String? {
        if let nameCheck { return nameCheck.message }
        if nameTaken { return "An agent named \u{201c}\(trimmedName)\u{201d} already exists in this project." }
        return nil
    }
    private var canCreate: Bool {
        selectedTemplate != nil && !trimmedName.isEmpty && !nameTaken
            && !(nameCheck?.blocksCreate ?? false) && !model.creating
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
    // Coordinator review follow-up (U3 off-screen snapshots): "clipping is
    // back," and it turned out NOT to be content-height overflow -- 58i (no
    // Inspector at all, well under the 760pt budget) clipped the exact same
    // way. The real cause: this ScrollView's content starts scrolled a
    // fixed ~65pt down, which is exactly the "Existing"/"New agent" header
    // row's own height -- consistent with AppKit auto-scrolling to reveal
    // whichever control becomes first responder (the gallery's search
    // TextField is the obvious candidate) ABOVE Snapshot.swift's existing
    // `makeFirstResponder(nil)` guard clearing it again, or simply
    // independent of focus entirely. Rather than chase the exact AppKit
    // mechanism, this pins the scroll position directly: an invisible
    // top-anchor view plus one `scrollTo` on appear, the standard SwiftUI
    // answer to "this ScrollView must always start at the top, regardless
    // of what else wants to steal its position." CONFIRMED a second time:
    // a SECOND NSScrollView anywhere in the window (even a small, bounded
    // one added to cap the Inspector's height) reintroduces this exact
    // clip, including on panels with no TextField/editor at all -- see
    // `inspectorSection`'s own comment. No nested ScrollView exists
    // anywhere in this sheet now.
    private static let scrollTopAnchor = "agent-builder-scroll-top"

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            header
            Divider()
            ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    Color.clear.frame(height: 0).id(Self.scrollTopAnchor)
                    if editingFocused {
                        // While the field editor is open the create form steps
                        // aside so Save and the fields sit near the top, not
                        // below a 360pt split. Tapping the agent again closes
                        // the editor and brings the create form back.
                        existingSection.frame(height: 110, alignment: .top)
                    } else {
                        HSplitView {
                            existingSection.frame(minWidth: 220, idealWidth: 260, maxHeight: .infinity, alignment: .top)
                            newFromTemplateSection.frame(minWidth: 440, idealWidth: 540, maxHeight: .infinity, alignment: .top)
                        }
                        // A FIXED height, not a `minHeight` floor: inside a
                        // vertical ScrollView the parent offers unbounded
                        // height, so a bare floor has nothing to measure
                        // against and the split can collapse unpredictably.
                        .frame(height: 360)
                    }

                    if let created = model.created {
                        createdSummary(created)
                    }
                    if !model.createError.isEmpty {
                        Text(model.createError).font(.caption).foregroundStyle(.red)
                    }

                    // U3: the import mapping-document preview + explicit
                    // Save action, shown as soon as a chosen file previews
                    // -- BEFORE anything is written, so it sits beside
                    // `createdSummary` above rather than inside the
                    // Inspector (which needs a real on-disk definition
                    // `--source`/`--compile` can read).
                    if creationMode == .importFile, let importPreview = model.importPreview {
                        importPreviewPanel(importPreview)
                    }

                    if let focus {
                        Divider()
                        inspectorSection(focus)
                    }
                }
                .padding(20)
            }
            .task {
                // Pin the scroll position EVERY time this view appears,
                // regardless of fixture/live, so a focus-driven scroll
                // (from the gallery's search field, or anything else) can
                // never leave the header looking clipped. A plain
                // `.onAppear` races the SAME first-responder assignment
                // that causes the drift; running this from `.task` (which
                // the harness's `settleUntilStable` already waits out, and
                // which SwiftUI schedules after the initial layout pass)
                // consistently wins that race in most cases.
                proxy.scrollTo(Self.scrollTopAnchor, anchor: .top)
                // A SECOND assertion, after a short delay: when the sheet
                // opens with an Inspector already focused (a fixture
                // seeding `inspecting`/`rawMode`, or a future deep link),
                // its editor (CommandemSourceEditor, a TextKit-backed view)
                // mounts slightly LATER than this `.task` runs and can
                // request first responder itself, re-triggering AppKit's
                // scroll-to-reveal-focus a second time -- reproduced by
                // 58p (an Inspector + editor open from the start, still
                // clipped after the first assertion alone) vs 58i (no
                // editor, never clipped). This fires ONCE per sheet
                // appearance (not per tab switch), so it never fights a
                // user's later, deliberate scroll or tab change.
                try? await Task.sleep(nanoseconds: 250_000_000)
                proxy.scrollTo(Self.scrollTopAnchor, anchor: .top)
            }
            }
        }
        .frame(width: 880, height: sheetHeight)
        .alert("Discard unsaved changes?", isPresented: Binding(
            get: { pendingNav != nil }, set: { if !$0 { pendingNav = nil } })) {
            Button("Keep editing", role: .cancel) { pendingNav = nil }
            Button("Discard", role: .destructive) {
                let nav = pendingNav
                editor.revert()
                pendingNav = nil
                switch nav {
                case .focus(let next): focus = next
                case .close: dismiss()
                case nil: break
                }
            }
        } message: {
            Text("The edits to \(editor.draft.name) have not been saved.")
        }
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
                Button("Done") {
                    if editor.isDirty { pendingNav = .close } else { dismiss() }
                }.keyboardShortcut(.cancelAction)
            }
            Text(project.isEmpty ? "Create an agent from a template, or import one from Managed Agents."
                : "Create an agent for \(project) from a template, or import one from Managed Agents.")
                .font(.caption).foregroundStyle(.secondary)
        }
        .padding(20)
        .padding(.bottom, 12)
    }

    /// Moves the inspector to another agent (or none), asking first when the
    /// editor holds unsaved changes.
    private func requestFocus(_ next: AgentBuilderFocus?) {
        if editor.isDirty { pendingNav = .focus(next) } else { focus = next }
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
                                requestFocus(isFocused(agent) ? nil : .existing(agent))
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

    /// U3: "New agent" grew a second starting point alongside the template
    /// gallery -- a segmented Picker switches between the two forms below.
    /// Everything about the TEMPLATE path (`templateCreateForm`) is
    /// byte-identical to the U1/U2 body that used to live directly under
    /// this header; only the mode switch and the import form are new.
    private var newFromTemplateSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text("New agent").font(.subheadline.weight(.medium))
                Spacer()
                Picker("", selection: $creationMode) {
                    Text("From template").tag(AgentBuilderCreationMode.template)
                    Text("Import file").tag(AgentBuilderCreationMode.importFile)
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .frame(width: 220)
            }
            switch creationMode {
            case .template: templateCreateForm
            case .importFile: importFileForm
            }
        }
    }

    private var templateCreateForm: some View {
        VStack(alignment: .leading, spacing: 8) {
            galleryArea
            TextField("Name", text: $name)
                // Debounced (restarting the task cancels the sleep) and off
                // the main thread (CommandemExec), never on a render path.
                .task(id: trimmedName) {
                    guard !fixture else { return }
                    try? await Task.sleep(nanoseconds: 300_000_000)
                    guard !Task.isCancelled else { return }
                    await model.checkName(path: commandemPath, project: project, name: trimmedName)
                }
            if let nameMessage {
                Text(nameMessage).font(.caption2).foregroundStyle(.orange)
                    .fixedSize(horizontal: false, vertical: true)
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
    /// Plain display names for the engine picker, derived from the SAME
    /// `ChatAgentPrefs.label` every selected-agent label in the app already
    /// goes through (AgentCopyGuardTests' testNoHardcodedAgentCopy), rather
    /// than a hand-maintained dictionary of hardcoded strings -- it already
    /// produces the identical capitalize-first-letter output for every
    /// current engine, and this exists only so a future engine with an
    /// acronym or multi-word name (unlikely here, but the precedent other
    /// pickers in the app follow) can still override a wrong auto label.
    static let engineLabels: [String: String] = Dictionary(
        uniqueKeysWithValues: engineChoices.map { ($0, ChatAgentPrefs.label($0)) })

    /// U3: the Import-from-file form. Choosing a file auto-previews
    /// (read-only, `--import --json` without `--apply`, never a write) via
    /// the `.task(id:)` below -- the same lazy-reload-on-change idiom
    /// `rawSection`'s tabs already use; the resulting mapping document +
    /// explicit Save action render separately in `importPreviewPanel`,
    /// below the HSplitView, once a preview exists.
    static let encodingChoices = ["toml", "yaml", "json"]

    private var importFileForm: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Button("Choose file\u{2026}") { chooseImportFile() }
                if let importFileURL {
                    Text(importFileURL.lastPathComponent)
                        .font(.caption).foregroundStyle(.secondary)
                        .lineLimit(1).truncationMode(.middle)
                } else {
                    Text("No file selected.").font(.caption).foregroundStyle(.secondary)
                }
            }
            Text("Choose a Managed Agents agent definition (.json or .yaml) exported from the Console or the API. "
                + "Nothing is written until you review the preview below and choose Save.")
                .font(.caption2).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            TextField("Name override (optional)", text: $importNameOverride)
                // Coordinator review (U3): clear the stale preview the
                // INSTANT the override changes, synchronously here rather
                // than only inside the async reload `.task(id:)` below
                // triggers -- `chooseImportFile` already does this for a
                // file change; this closes the same window for an edited
                // override (a preview for the OLD override text must never
                // sit on screen looking current for the new one).
                .onChange(of: importNameOverride) { _, _ in model.resetImportPreview() }
            Picker("Save as", selection: $importEncoding) {
                Text("Default (project preference)").tag("")
                ForEach(AgentBuilderSheet.encodingChoices, id: \.self) { e in
                    Text(e.uppercased()).tag(e)
                }
            }
            .frame(maxWidth: 320)
            .onChange(of: importEncoding) { _, _ in model.resetImportPreview() }
            if model.importing {
                HStack {
                    ProgressView().controlSize(.small)
                    Text("Previewing\u{2026}").font(.caption2).foregroundStyle(.secondary)
                }
            }
            if !model.importError.isEmpty {
                Text(model.importError).font(.caption).foregroundStyle(.red)
            }
            if importFileURL == nil {
                Text("Pick a file above to preview what it would import.")
                    .font(.caption2).foregroundStyle(.secondary)
            }
        }
        .task(id: importTaskID) {
            guard !fixture, let importFileURL else { return }
            await model.previewImport(path: commandemPath, project: project, file: importFileURL.path,
                                      nameOverride: importNameOverride, encoding: importEncoding)
        }
    }

    /// Everything the import preview depends on: re-running `.task(id:)`
    /// when any of these changes re-previews against the new inputs (never
    /// stale against an old file/override/encoding combination).
    private var importTaskID: String {
        "\(importFileURL?.path ?? "")|\(importNameOverride)|\(importEncoding)"
    }

    private func chooseImportFile() {
        let panel = NSOpenPanel()
        panel.title = "Choose a Managed Agents agent definition"
        var types: [UTType] = [.json]
        if let yaml = UTType(filenameExtension: "yaml") { types.append(yaml) }
        if let yml = UTType(filenameExtension: "yml") { types.append(yml) }
        panel.allowedContentTypes = types
        panel.canChooseDirectories = false
        panel.canChooseFiles = true
        panel.allowsMultipleSelection = false
        guard panel.runModal() == .OK, let url = panel.url else { return }
        // Clear immediately rather than waiting for the task-id change to
        // land -- a stale OLD file's mapping document must never show, even
        // briefly, labelled as the newly chosen file's preview.
        model.resetImportPreview()
        importFileURL = url
    }

    /// The import mapping-document panel: one `AgentImportPreviewView`
    /// (the document, a plain-words outcome line, and the explicit Save
    /// action) over whatever `--import --json` most recently previewed.
    /// `collisionName` is computed from the ALREADY-LOADED `existingAgents`
    /// list (no extra CLI call) so the Save confirmation can name the
    /// agent an overwrite would replace, since `--import --apply` has no
    /// `--force` of its own to gate that behind.
    private func importPreviewPanel(_ result: AgentImportResult) -> some View {
        AgentImportPreviewView(result: result, collisionName: importCollisionName(result),
                               applying: model.applyingImport, applyError: model.applyImportError) { force in
            Task {
                let ok = await model.applyImport(path: commandemPath, project: project,
                                                 file: importFileURL?.path ?? "",
                                                 nameOverride: importNameOverride, encoding: importEncoding,
                                                 force: force)
                if ok, let saved = model.importPreview {
                    focus = .imported(saved)
                    rawMode = .local
                    inspectorTab = .compile
                    onCreated()
                }
            }
        }
    }

    private func importCollisionName(_ result: AgentImportResult) -> String? {
        existingAgents.first { AgentBuilderFocus.slugFromPath($0.path) == result.slug }?.name
    }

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
                AgentValidationStatusView(
                    status: AgentValidationStatus(validation),
                    gatePath: validation.gate?.path ?? "",
                    draft: model.gateDraftSlug == created.slug ? model.gateDraft : "",
                    drafting: model.loadingGateDraft,
                    draftError: model.gateDraftError,
                    onDraft: {
                        Task { await model.loadGateDraft(path: commandemPath, project: project, slug: created.slug) }
                    })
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
    // Coordinator review (U3 off-screen snapshots 58o/58p): "clipping is
    // back." The FIRST diagnosis (content-height overflow) was WRONG --
    // 58i, with no Inspector at all and well under the 760pt budget, showed
    // the exact same clipped header, which ruled out total content height
    // as the cause entirely. The real mechanism: on first layout, AppKit
    // scrolls this sheet's outer ScrollView down by a fixed amount (roughly
    // the "Existing"/"New agent" header row's own height), independent of
    // content below it -- reproduced with NO Inspector open at all, and
    // confirmed to correlate with a SECOND NSScrollView existing anywhere
    // in the window becoming scroll-focus-eligible (an attempted fix that
    // wrapped the Inspector's mode content in its OWN bounded ScrollView
    // reintroduced the identical clip on 58m, which has no text-editing
    // control, only a plain `Text`/`ScrollView` doc). The actual fix is in
    // `body`: a `ScrollViewReader` + an explicit `scrollTo` of a top anchor,
    // run twice (immediately and after a short delay, since an Inspector's
    // own content can mount slightly later and re-trigger the same
    // auto-scroll). `inspectorSection` itself needs no height cap at all --
    // see its own comment.

    private func inspectorSection(_ focus: AgentBuilderFocus) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text("Inspecting \(focus.name)").font(.subheadline.weight(.medium))
                Spacer()
                Menu {
                    Button("Rename\u{2026}") { renameText = focus.name; renameTarget = focus }
                    Button("Delete\u{2026}", role: .destructive) { deleteTarget = focus }
                } label: {
                    Image(systemName: "ellipsis.circle")
                }
                .menuStyle(.borderlessButton)
                .fixedSize()
                .disabled(model.renaming || model.deleting)
                .help("Rename or delete this agent")
                Picker("", selection: $inspectorTab) {
                    Text("Edit").tag(AgentBuilderInspectorTab.edit)
                    Text("Raw").tag(AgentBuilderInspectorTab.raw)
                    Text("Compile").tag(AgentBuilderInspectorTab.compile)
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .frame(width: 260)
                .onChange(of: inspectorTab) { _, new in
                    // Leaving Edit with unsaved changes would hide them; stay.
                    if new != .edit && editor.isDirty { inspectorTab = .edit }
                }
            }
            // NO height cap here, and deliberately NOT a nested ScrollView.
            // Measured finding (U3 coordinator review, re-tested twice):
            // wrapping this switch content in ITS OWN ScrollView -- even
            // bounded to a fixed height -- reintroduced the exact
            // header-clipping bug the review reported, on panels with NO
            // text-editing control at all (58m's compile preview, a plain
            // `Text` over an `AttributedString`). A second NSScrollView
            // becoming scroll-eligible in the window is evidently enough to
            // drag the OUTER ScrollView's position down by itself. Each
            // mode's own dominant content (CommandemSourceEditor /
            // AgentCompilePreviewView) already carries its own internal
            // fixed-height scroller, so this VStack's natural height is
            // bounded in practice without an extra cap; the OUTER
            // ScrollView (the sheet's single scrolling region, per the
            // render doctrine -- see `body`'s own scroll-to-top fix) is
            // what carries any overflow, exactly as it already did for
            // U2's compile preview before this review.
            if editor.isDirty && inspectorTab == .edit {
                // Own row: beside the title, menu and tab picker it overflowed
                // the 880pt sheet (seen in the live capture).
                HStack(spacing: 8) {
                    Text("Unsaved changes").font(.caption).foregroundStyle(StatusPalette.warn)
                    Spacer()
                    Button("Revert") { editor.revert() }.disabled(editor.saving)
                    Button("Save") {
                        Task {
                            if await editor.save(path: commandemPath, project: project) {
                                inspectorTab = .compile
                                onCreated()
                            }
                        }
                    }.disabled(!editor.canSave)
                }
            }
            if !model.lifecycleError.isEmpty {
                Text(model.lifecycleError).font(.caption).foregroundStyle(.red)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if inspectorTab == .edit, editor.isDirty, let verdict = editor.verdict,
               case .invalid(let detail) = verdict.status {
                Text("Cannot save yet: \(detail)").font(.caption).foregroundStyle(.red)
                    .fixedSize(horizontal: false, vertical: true)
            }
            switch inspectorTab {
            case .edit: editSection(focus)
            case .raw: rawSection(focus.slug)
            case .compile: compileSection(focus.slug)
            }
        }
        .alert("Rename agent", isPresented: Binding(
            get: { renameTarget != nil }, set: { if !$0 { renameTarget = nil } })) {
            TextField("New name", text: $renameText)
            Button("Cancel", role: .cancel) { renameTarget = nil }
            Button("Rename") {
                if let target = renameTarget {
                    let newName = renameText.trimmingCharacters(in: .whitespaces)
                    Task {
                        if await model.rename(path: commandemPath, project: project, slug: target.slug, to: newName) {
                            self.focus = nil
                            onCreated()
                        }
                    }
                }
                renameTarget = nil
            }
        } message: {
            Text("Renames the agent and moves the files Commandem generated for it. Files written by hand are left alone.")
        }
        .alert("Delete agent?", isPresented: Binding(
            get: { deleteTarget != nil }, set: { if !$0 { deleteTarget = nil } })) {
            Button("Cancel", role: .cancel) { deleteTarget = nil }
            Button("Delete", role: .destructive) {
                if let target = deleteTarget {
                    Task {
                        if await model.delete(path: commandemPath, project: project, slug: target.slug) {
                            self.focus = nil
                            onCreated()
                        }
                    }
                }
                deleteTarget = nil
            }
        } message: {
            Text("This removes \(deleteTarget?.name ?? "this agent")'s definition and every file Commandem "
                + "generated from it. Files written by hand are left in place. This cannot be undone.")
        }
    }

    /// Edit tab (round 2): the field form for the focused agent. Loads its
    /// fields from the CLI; Save writes through `--set --apply`.
    private func editSection(_ focus: AgentBuilderFocus) -> some View {
        let slug = focus.slug
        return AgentBuilderEditorView(
            model: editor, project: project, commandemPath: commandemPath, fixture: fixture,
            onDraftGate: { Task { await model.loadGateDraft(path: commandemPath, project: project, slug: slug) } },
            gateDraft: model.gateDraftSlug == slug ? model.gateDraft : "",
            drafting: model.loadingGateDraft,
            onSaved: {
                inspectorTab = .compile
                onCreated()
            })
        .task(id: slug) {
            guard !fixture else { return }
            await editor.load(path: commandemPath, project: project, slug: slug)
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
                Text("Deploy preview").tag(AgentBuilderRawMode.deploy)
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .frame(width: 400)

            switch rawMode {
            case .local:
                if model.loadingSource {
                    ProgressView().frame(maxWidth: .infinity, minHeight: 100)
                } else if !model.sourceError.isEmpty {
                    Text(model.sourceError).font(.caption).foregroundStyle(.red)
                // Coordinator review (U3): `source.slug == slug` -- never
                // show agent A's raw source under agent B's "Inspecting B"
                // header. `AgentSourceResult` already carries its own
                // `slug` (the compileSection precedent this mirrors); a
                // mismatch falls back to the spinner, same as "still
                // loading" from the user's point of view.
                } else if let source = model.source, source.slug == slug {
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
                // Coordinator review (U3): `managedExportSlug == slug` --
                // a plain export string has no identity of its own, so the
                // model tags which slug it belongs to and the view checks
                // it here, the same guard `.local` above has through
                // `AgentSourceResult.slug`.
                } else if model.managedExportSlug == slug {
                    VStack(alignment: .leading, spacing: 4) {
                        HStack {
                            Text("Preview only. Nothing is sent to Managed Agents from here.")
                                .font(.caption2).foregroundStyle(.secondary)
                            Spacer()
                            Picker("", selection: $managedExportYAML) {
                                Text("JSON").tag(false)
                                Text("YAML").tag(true)
                            }
                            .pickerStyle(.segmented)
                            .labelsHidden()
                            .frame(width: 120)
                        }
                        CommandemSourceEditor(text: .constant(model.managedExport),
                                              languageHint: model.managedExportIsYAML ? "yaml" : "json")
                            // Fixed height; see the matching comment above.
                            .frame(height: 190)
                            .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator))
                        HStack(spacing: 8) {
                            Button("Copy") { copyToClipboard(model.managedExport) }
                                .disabled(model.managedExport.isEmpty)
                            Button("Save\u{2026}") { saveManagedExport(slug: slug) }
                                .disabled(model.managedExport.isEmpty || model.savingManagedExport)
                            if model.savingManagedExport { ProgressView().controlSize(.small) }
                            if !model.saveManagedExportError.isEmpty {
                                Text(model.saveManagedExportError).font(.caption2).foregroundStyle(.red)
                            }
                        }
                    }
                } else {
                    ProgressView().frame(maxWidth: .infinity, minHeight: 100)
                }
            case .deploy:
                if model.loadingDeployPreview {
                    ProgressView().frame(maxWidth: .infinity, minHeight: 100)
                } else if !model.deployPreviewError.isEmpty {
                    Text(model.deployPreviewError).font(.caption).foregroundStyle(.red)
                // Coordinator review (U3): `deployPreviewSlug == slug` --
                // the EXACT bug class the review caught (58p showed
                // "Inspecting code-reviewer" over a "fable-x" deploy
                // body). Same guard shape as `.managed` above.
                } else if model.deployPreviewSlug == slug {
                    let split = AgentBuilderSheet.splitDeployPreview(model.deployPreviewText)
                    VStack(alignment: .leading, spacing: 4) {
                        // Say plainly, every time this tab shows, what it
                        // does NOT do: no network call, nothing created or
                        // published, and executing a real deploy is not
                        // reachable from this app yet.
                        Text("Preview only. No network call is made and nothing is created or published here. "
                            + "To actually create this agent, run `commandem agents \(project) --export \(slug) "
                            + "--to managed-agents --deploy --execute` from the terminal.")
                            .font(.caption2).foregroundStyle(.orange)
                            .fixedSize(horizontal: false, vertical: true)
                        if !split.intro.isEmpty {
                            Text(split.intro).font(.caption2).foregroundStyle(.secondary)
                        }
                        CommandemSourceEditor(text: .constant(split.body), languageHint: "json")
                            .frame(height: 170)
                            .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator))
                        Button("Copy") { copyToClipboard(model.deployPreviewText) }
                            .disabled(model.deployPreviewText.isEmpty)
                    }
                } else {
                    ProgressView().frame(maxWidth: .infinity, minHeight: 100)
                }
            }
        }
        .task(id: "\(slug)|\(String(describing: rawMode))|\(managedExportYAML)") {
            guard !fixture else { return }
            switch rawMode {
            case .local:
                await model.loadSource(path: commandemPath, project: project, slug: slug)
            case .managed:
                await model.loadManagedExport(path: commandemPath, project: project, slug: slug, yaml: managedExportYAML)
            case .deploy:
                await model.loadDeployPreview(path: commandemPath, project: project, slug: slug)
            }
        }
    }

    private func copyToClipboard(_ text: String) {
        guard !text.isEmpty else { return }
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
    }

    /// Save via the CLI's OWN `--output F` (see
    /// `AgentBuilderModel.saveManagedExport`'s doc comment) -- never a
    /// Swift-side write of the text already shown in the editor.
    private func saveManagedExport(slug: String) {
        let panel = NSSavePanel()
        let yamlType = UTType(filenameExtension: "yaml") ?? .json
        panel.allowedContentTypes = [managedExportYAML ? yamlType : .json]
        panel.nameFieldStringValue = "\(slug).\(managedExportYAML ? "yaml" : "json")"
        panel.message = "Where to save this agent's Managed Agents export"
        guard panel.runModal() == .OK, let url = panel.url else { return }
        Task {
            await model.saveManagedExport(path: commandemPath, project: project, slug: slug,
                                          yaml: managedExportYAML, to: url.path)
        }
    }

    /// Splits the Deploy tab's literal CLI stdout into its plain-English
    /// intro line ("Would create a Managed Agents agent from ... (dry run;
    /// ...):\n") and the indented JSON request body that follows it -- so
    /// the editor shows ONLY the JSON (a real, syntax-highlightable
    /// document) while the intro renders as a plain caption above it. Pure
    /// + static so the split is unit-testable without mounting a view.
    static func splitDeployPreview(_ text: String) -> (intro: String, body: String) {
        guard let newline = text.firstIndex(of: "\n") else { return ("", text) }
        let intro = String(text[text.startIndex..<newline])
        let body = String(text[text.index(after: newline)...])
        return (intro, body)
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
            } else if !model.compileError.isEmpty {
                // The CLI's plain refusal, verbatim, instead of a spinner.
                Text(model.compileError).font(.caption).foregroundStyle(.red)
                    .fixedSize(horizontal: false, vertical: true)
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
