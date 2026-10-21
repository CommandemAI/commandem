import Foundation

// Agent Builder (Mission m-ad137ec2, docs/design-agent-builder.md section 6.2):
// U1 slice. The Go core already ships the whole backend (A1-A4/T1-T4/F1-F3,
// all `done = true` on this Mission) -- `agents --templates --json` lists the
// built-in commandem.agent v1 templates, `agents <project> --create <name>
// --template <slug> --json` instantiates one, `--validate`/`--compile` check
// it. This file is the Swift-side READ model over those three calls; it owns
// no business logic, per the shell doctrine -- every decision (which
// templates exist, whether a definition is valid, what a compile preview
// warns about) is computed Go-side and only rendered here.
//
// "Existing agent definitions" are deliberately NOT re-fetched by this model:
// a template-created agent also compiles its claude target (--create's
// --engine parity), so it already appears in the SAME `agents <project>
// --json` listing `AgentPersonaSettingsModel` loads for the Personas pane
// this sheet extends. Reusing that list (passed in by the pane) avoids a
// second source of truth for the same rows.

/// One built-in Agent Builder template, decoded from `agents --templates
/// --json`'s `templates` array (cmd/commandem/agentsdef.go's
/// `agentTemplateSummary`).
///
/// A hand-rolled `init(from:)` is load-bearing here, not decoration: Swift's
/// SYNTHESIZED `Decodable` conformance does NOT treat a missing key as "use
/// this property's default value" (that default only applies to the
/// memberwise initializer) -- it still throws `keyNotFound` for any
/// non-Optional property, default or not. Every field below but slug/name
/// carries Go's `omitempty`, so a real `--templates --json` row omits it
/// outright at its zero value (see `internal/log` DefaultZero's doc comment
/// for the same fact about a different type). `decodeIfPresent(...) ?? zero`
/// is the fix, matching that precedent.
struct AgentTemplateInfo: Decodable, Equatable, Identifiable {
    let slug: String
    let name: String
    var description: String = ""
    var engine: String = ""
    var hasOutcome: Bool = false
    var hasSchedule: Bool = false
    var hasArtifact: Bool = false

    var id: String { slug }

    enum CodingKeys: String, CodingKey {
        case slug, name, description, engine
        case hasOutcome = "has_outcome"
        case hasSchedule = "has_schedule"
        case hasArtifact = "has_artifact"
    }

    init(slug: String, name: String, description: String = "", engine: String = "",
        hasOutcome: Bool = false, hasSchedule: Bool = false, hasArtifact: Bool = false) {
        self.slug = slug
        self.name = name
        self.description = description
        self.engine = engine
        self.hasOutcome = hasOutcome
        self.hasSchedule = hasSchedule
        self.hasArtifact = hasArtifact
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        slug = try c.decode(String.self, forKey: .slug)
        name = try c.decode(String.self, forKey: .name)
        description = try c.decodeIfPresent(String.self, forKey: .description) ?? ""
        engine = try c.decodeIfPresent(String.self, forKey: .engine) ?? ""
        hasOutcome = try c.decodeIfPresent(Bool.self, forKey: .hasOutcome) ?? false
        hasSchedule = try c.decodeIfPresent(Bool.self, forKey: .hasSchedule) ?? false
        hasArtifact = try c.decodeIfPresent(Bool.self, forKey: .hasArtifact) ?? false
    }
}

/// Wire envelope for `agents --templates --json`: `{"templates":[...]}`.
/// Decoded element-by-element (decodeLossyArray) so one malformed template
/// (a future engine this build doesn't know about yet, say) drops ONE row
/// from the gallery instead of blanking the whole sheet.
private struct AgentTemplatesWire: Decodable {
    let templates: [AgentTemplateInfo]
    let dropped: Int

    enum CodingKeys: String, CodingKey { case templates }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        var arr = try c.nestedUnkeyedContainer(forKey: .templates)
        (templates, dropped) = try decodeLossyArray(AgentTemplateInfo.self, from: &arr)
    }
}

/// `agents <project> --create <name> --template <slug> --json`'s `create`
/// object. Carries the CLI-assigned slug back (never guessed client-side --
/// Go's `normalizeAgentName`/`NormalizeSlug` own that rule).
struct AgentCreatedDefinition: Decodable, Equatable {
    let slug: String
    let name: String
    let template: String
    let project: String
}

private struct AgentCreateWire: Decodable {
    let create: AgentCreatedDefinition
}

/// `agents <project> --validate <name> --json`'s `validate` object
/// (cmd/commandem/agentsdef.go's `agentValidateResult`). See
/// `AgentTemplateInfo`'s doc comment for why `omitempty` fields need a
/// hand-rolled decoder rather than a bare default value.
struct AgentValidateResult: Decodable, Equatable {
    struct Gate: Decodable, Equatable {
        let path: String
        var valid: Bool = false
        var error: String = ""
        var claims: Int = 0

        enum CodingKeys: String, CodingKey { case path, valid, error, claims }

        init(path: String, valid: Bool = false, error: String = "", claims: Int = 0) {
            self.path = path
            self.valid = valid
            self.error = error
            self.claims = claims
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            path = try c.decode(String.self, forKey: .path)
            valid = try c.decodeIfPresent(Bool.self, forKey: .valid) ?? false
            error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
            claims = try c.decodeIfPresent(Int.self, forKey: .claims) ?? 0
        }
    }
    let slug: String
    let valid: Bool
    var error: String = ""
    var gate: Gate? = nil

    enum CodingKeys: String, CodingKey { case slug, valid, error, gate }

    init(slug: String, valid: Bool, error: String = "", gate: Gate? = nil) {
        self.slug = slug
        self.valid = valid
        self.error = error
        self.gate = gate
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        slug = try c.decode(String.self, forKey: .slug)
        valid = try c.decode(Bool.self, forKey: .valid)
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
        gate = try c.decodeIfPresent(Gate.self, forKey: .gate)
    }
}

private struct AgentValidateWire: Decodable {
    let validate: AgentValidateResult
}

/// `agents <project> --compile <name> --json`'s `compile` object
/// (cmd/commandem/agentsdef.go's `agentCompileResult`). Dry-run by
/// construction here: this model never passes `--apply`, so a compile call
/// only PREVIEWS what per-engine targets/warnings a later `--apply` would
/// produce -- the "CLI's dry run" the builder step uses before anything is
/// written beyond the definition + its claude target (which `--create`
/// itself already writes, same as the legacy --create always did).
struct AgentCompileResult: Decodable, Equatable {
    struct Warning: Decodable, Equatable {
        let field: String
        let message: String
    }
    struct File: Decodable, Equatable {
        let path: String
        let status: String
        var markerHash: String = ""
        var written: Bool = false
        var refused: Bool = false
        enum CodingKeys: String, CodingKey {
            case path, status, written, refused
            case markerHash = "marker_hash"
        }

        init(path: String, status: String, markerHash: String = "",
            written: Bool = false, refused: Bool = false) {
            self.path = path
            self.status = status
            self.markerHash = markerHash
            self.written = written
            self.refused = refused
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            path = try c.decode(String.self, forKey: .path)
            status = try c.decode(String.self, forKey: .status)
            markerHash = try c.decodeIfPresent(String.self, forKey: .markerHash) ?? ""
            written = try c.decodeIfPresent(Bool.self, forKey: .written) ?? false
            refused = try c.decodeIfPresent(Bool.self, forKey: .refused) ?? false
        }
    }
    struct Target: Decodable, Equatable {
        let target: String
        var files: [File] = []
        var warnings: [Warning] = []

        enum CodingKeys: String, CodingKey { case target, files, warnings }

        init(target: String, files: [File] = [], warnings: [Warning] = []) {
            self.target = target
            self.files = files
            self.warnings = warnings
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            target = try c.decode(String.self, forKey: .target)
            files = try c.decodeIfPresent([File].self, forKey: .files) ?? []
            warnings = try c.decodeIfPresent([Warning].self, forKey: .warnings) ?? []
        }
    }
    let slug: String
    let applied: Bool
    var targets: [Target] = []

    /// Every warning across every target, flattened for a flat "N warnings"
    /// line -- the per-target DiffDoc breakdown is U2's job.
    var warningCount: Int { targets.reduce(0) { $0 + $1.warnings.count } }
    var fileCount: Int { targets.reduce(0) { $0 + $1.files.count } }

    enum CodingKeys: String, CodingKey { case slug, applied, targets }

    init(slug: String, applied: Bool, targets: [Target] = []) {
        self.slug = slug
        self.applied = applied
        self.targets = targets
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        slug = try c.decode(String.self, forKey: .slug)
        applied = try c.decode(Bool.self, forKey: .applied)
        targets = try c.decodeIfPresent([Target].self, forKey: .targets) ?? []
    }
}

private struct AgentCompileWire: Decodable {
    let compile: AgentCompileResult
}

/// `agents <project> --source <name> --json`'s `source` object
/// (cmd/commandem/agentsdef.go's `agentSourceResult`, U2's Raw-toggle
/// backend). The EXACT stored bytes of the definition -- whichever of the
/// three encodings it actually lives in -- never a re-encode. Swift never
/// parses `data`; it is only ever displayed, read-only, in
/// `CommandemSourceEditor`.
struct AgentSourceResult: Decodable, Equatable {
    let slug: String
    let path: String
    let format: String
    let data: String
}

private struct AgentSourceWire: Decodable {
    let source: AgentSourceResult
}

@MainActor @Observable
final class AgentBuilderModel {
    private(set) var templates: [AgentTemplateInfo] = []
    private(set) var templatesError = ""
    private(set) var loadingTemplates = false

    private(set) var creating = false
    private(set) var createError = ""
    private(set) var created: AgentCreatedDefinition? = nil
    private(set) var validation: AgentValidateResult? = nil
    private(set) var compilePreview: AgentCompileResult? = nil

    // U2: the Raw toggle (local source + Managed Agents export preview) and
    // the explicit, separate Apply action over a compile preview that was
    // already shown. Each has its own loading/error pair (not folded into
    // `creating`/`createError`) because they're triggered independently --
    // flipping to the Raw tab must never block on, or clear, the create
    // flow's own state.
    private(set) var loadingSource = false
    private(set) var source: AgentSourceResult? = nil
    private(set) var sourceError = ""

    private(set) var loadingManagedExport = false
    private(set) var managedExport = ""
    private(set) var managedExportError = ""

    private(set) var applying = false
    private(set) var applyError = ""
    private(set) var applyResult: AgentCompileResult? = nil

    private var generation = 0
    private var sourceGeneration = 0
    private var managedExportGeneration = 0
    private var compileGeneration = 0

    /// Snapshot-harness seeding: a loaded template list with no CLI round trip.
    func seedFixture(templates: [AgentTemplateInfo]) {
        self.templates = templates
    }

    /// Snapshot-harness seeding: the post-create state (create + its
    /// validate/compile dry-run preview), with no CLI round trip -- so the
    /// off-screen/live harnesses can render `createdSummary` without
    /// actually writing a definition.
    func seedCreated(_ created: AgentCreatedDefinition,
                     validation: AgentValidateResult? = nil,
                     compilePreview: AgentCompileResult? = nil) {
        self.created = created
        self.validation = validation
        self.compilePreview = compilePreview
    }

    /// Snapshot-harness seeding: the Raw tab's two read-only texts, with no
    /// CLI round trip.
    func seedSource(_ source: AgentSourceResult) {
        self.source = source
    }
    func seedManagedExport(_ text: String) {
        managedExport = text
    }
    /// Snapshot-harness seeding: the Compile tab's preview for an EXISTING
    /// agent being inspected (not one just created -- `seedCreated` already
    /// covers that case), with no CLI round trip.
    func seedCompilePreview(_ preview: AgentCompileResult) {
        compilePreview = preview
    }

    func loadTemplates(path: String?) async {
        guard let path else { templates = []; return }
        generation += 1
        let request = generation
        loadingTemplates = true
        let result = await CommandemExec.capture(commandemPath: path, ["agents", "--templates", "--json"])
        guard request == generation, !Task.isCancelled else { return }
        loadingTemplates = false
        guard result.ok, let data = result.output.data(using: .utf8),
              let wire = decodeJSON(AgentTemplatesWire.self, from: data, context: "agent-templates") else {
            templates = []
            templatesError = result.ok ? "Unable to decode the agent template list."
                : Self.plainLanguageError(result, fallback: "Listing agent templates failed.")
            return
        }
        templates = wire.templates
        templatesError = ""
    }

    /// Creates a new commandem.agent v1 definition from a built-in template,
    /// then -- the CLI's dry run where one exists -- validates it and
    /// previews its per-engine compile (no `--apply`, so nothing beyond the
    /// definition + its claude target, which `--create` itself already
    /// writes, lands on disk). Returns true only once `--create` itself
    /// succeeded; a validate/compile failure is recorded but does not
    /// retroactively undo the create (there is no CLI undo), the same way a
    /// failed instructions-body load never blocks the Personas sheet from
    /// having already written the file.
    @discardableResult
    func createFromTemplate(path: String?, project: String, name: String,
                            templateSlug: String, engine: String?) async -> Bool {
        guard let path, !creating else { return false }
        creating = true
        createError = ""
        created = nil
        validation = nil
        compilePreview = nil
        defer { creating = false }

        var args = ["agents", project, "--create", name, "--template", templateSlug, "--json"]
        if let engine, !engine.isEmpty, engine != "all" {
            args += ["--engine", engine]
        }
        let result = await CommandemExec.capture(commandemPath: path, args)
        guard result.ok, let data = result.output.data(using: .utf8),
              let wire = decodeJSON(AgentCreateWire.self, from: data, context: "agent-create") else {
            createError = result.ok ? "Unable to decode the create response."
                : Self.plainLanguageError(result, fallback: "Creating the agent failed.")
            return false
        }
        created = wire.create

        // Dry-run preview: validate + compile concurrently, both read-only.
        async let v = validate(path: path, project: project, slug: wire.create.slug)
        async let c = compile(path: path, project: project, slug: wire.create.slug)
        validation = await v
        compilePreview = await c
        return true
    }

    func validate(path: String?, project: String, slug: String) async -> AgentValidateResult? {
        guard let path else { return nil }
        let result = await CommandemExec.capture(commandemPath: path,
            ["agents", project, "--validate", slug, "--json"])
        guard let data = result.output.data(using: .utf8),
              let wire = decodeJSON(AgentValidateWire.self, from: data, context: "agent-validate") else {
            return nil
        }
        return wire.validate
    }

    /// Dry-run only: never passes `--apply`, so this previews warnings/
    /// planned files without writing any engine target.
    func compile(path: String?, project: String, slug: String,
                engine: String = "all") async -> AgentCompileResult? {
        guard let path else { return nil }
        var args = ["agents", project, "--compile", slug, "--json"]
        if !engine.isEmpty, engine != "all" { args += ["--engine", engine] }
        let result = await CommandemExec.capture(commandemPath: path, args)
        guard let data = result.output.data(using: .utf8),
              let wire = decodeJSON(AgentCompileWire.self, from: data, context: "agent-compile") else {
            return nil
        }
        return wire.compile
    }

    /// Loads the Raw tab's LOCAL definition text: the exact on-disk bytes of
    /// `slug`, in whichever encoding it actually lives in. `generation`-
    /// guarded the same way `loadTemplates` is, so flipping between two
    /// agents quickly can't have a slow first load overwrite a faster
    /// second one.
    func loadSource(path: String?, project: String, slug: String) async {
        guard let path else { source = nil; return }
        sourceGeneration += 1
        let request = sourceGeneration
        loadingSource = true
        let result = await CommandemExec.capture(commandemPath: path,
            ["agents", project, "--source", slug, "--json"])
        guard request == sourceGeneration else { return }
        loadingSource = false
        guard let data = result.output.data(using: .utf8),
              let wire = decodeJSON(AgentSourceWire.self, from: data, context: "agent-source") else {
            source = nil
            sourceError = Self.plainLanguageError(result, fallback: "Reading this agent's definition failed.")
            return
        }
        source = wire.source
        sourceError = ""
    }

    /// Loads the Raw tab's SECOND, Managed-Agents-export preview: `--export
    /// --to managed-agents` prints the canonical wire object directly (no
    /// `--json` envelope -- that flag means something different elsewhere on
    /// this verb, see cmdAgentsExport), so this captures stdout as-is rather
    /// than decoding a typed shape.
    func loadManagedExport(path: String?, project: String, slug: String) async {
        guard let path else { managedExport = ""; return }
        managedExportGeneration += 1
        let request = managedExportGeneration
        loadingManagedExport = true
        let result = await CommandemExec.capture(commandemPath: path,
            ["agents", project, "--export", slug, "--to", "managed-agents"])
        guard request == managedExportGeneration else { return }
        loadingManagedExport = false
        guard result.ok else {
            managedExport = ""
            managedExportError = Self.plainLanguageError(result,
                fallback: "Previewing the Managed Agents export failed.")
            return
        }
        managedExport = result.output
        managedExportError = ""
    }

    /// Loads (or refreshes) the Compile tab's dry-run preview for an
    /// arbitrary slug -- used when the Inspector is showing an EXISTING
    /// agent (a template-created one already gets its first preview inline
    /// from `createFromTemplate`; this re-fetches the same thing, which is
    /// idempotent). Generation-guarded like `loadSource`.
    func loadCompilePreview(path: String?, project: String, slug: String, engine: String = "all") async {
        compileGeneration += 1
        let request = compileGeneration
        let result = await compile(path: path, project: project, slug: slug, engine: engine)
        guard request == compileGeneration else { return }
        compilePreview = result
    }

    /// The explicit, separate write action a compile PREVIEW (dry-run,
    /// already shown to the user) graduates into: `--compile --apply`, with
    /// `--force` only ever sent when the caller passed it, which the sheet
    /// only does after the user has seen the hand-authored-file warning and
    /// opted in. Never implicit -- nothing here runs unless this method is
    /// called, and it is only ever called from an explicit "Apply" tap.
    @discardableResult
    func applyCompile(path: String?, project: String, slug: String,
                      engine: String = "all", force: Bool = false) async -> Bool {
        guard let path, !applying else { return false }
        applying = true
        applyError = ""
        defer { applying = false }
        var args = ["agents", project, "--compile", slug, "--engine", engine, "--apply", "--json"]
        if force { args.append("--force") }
        let result = await CommandemExec.capture(commandemPath: path, args)
        guard let data = result.output.data(using: .utf8),
              let wire = decodeJSON(AgentCompileWire.self, from: data, context: "agent-compile-apply") else {
            applyError = Self.plainLanguageError(result, fallback: "Writing the compiled files failed.")
            return false
        }
        applyResult = wire.compile
        compilePreview = wire.compile
        let stillRefused = wire.compile.targets.contains { $0.files.contains { $0.refused } }
        if stillRefused {
            applyError = "Some files are hand-authored (no commandem marker) and were left untouched."
            return false
        }
        return true
    }

    /// Translates a few known CLI refusals into plain language; everything
    /// else is the CLI's own stderr line, which is already written as a
    /// plain sentence (project convention -- `commandem: <sentence>.`).
    nonisolated static func plainLanguageError(_ result: CommandemExec.Result, fallback: String) -> String {
        let raw = AgentPersonaSettingsModel.failureText(result, fallback: fallback)
        if raw.contains("is refused inside an unattended agent run") {
            return "Agent definitions can only be created from this interactive session, not an automated run."
        }
        if raw.contains("already exists in") {
            return "An agent with that name already exists in this project. Pick a different name, or edit the existing one from Personas."
        }
        var text = raw
        let prefix = "commandem: "
        if text.hasPrefix(prefix) { text.removeFirst(prefix.count) }
        return text.isEmpty ? fallback : text
    }
}
