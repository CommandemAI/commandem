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
    /// Declared team role (`persona.role`: orchestrator, developer, ...), ""
    /// when the template declares none. Display grouping only.
    var personaRole: String = ""

    var id: String { slug }

    enum CodingKeys: String, CodingKey {
        case slug, name, description, engine
        case hasOutcome = "has_outcome"
        case hasSchedule = "has_schedule"
        case hasArtifact = "has_artifact"
        case personaRole = "persona_role"
    }

    init(slug: String, name: String, description: String = "", engine: String = "",
        hasOutcome: Bool = false, hasSchedule: Bool = false, hasArtifact: Bool = false,
        personaRole: String = "") {
        self.slug = slug
        self.name = name
        self.description = description
        self.engine = engine
        self.hasOutcome = hasOutcome
        self.hasSchedule = hasSchedule
        self.hasArtifact = hasArtifact
        self.personaRole = personaRole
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
        personaRole = try c.decodeIfPresent(String.self, forKey: .personaRole) ?? ""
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
        /// Round 1 (additive Go field `missing`): the declared gate file does
        /// not exist yet. Not an error.
        var missing: Bool = false

        enum CodingKeys: String, CodingKey { case path, valid, error, claims, missing }

        init(path: String, valid: Bool = false, error: String = "", claims: Int = 0, missing: Bool = false) {
            self.path = path
            self.valid = valid
            self.error = error
            self.claims = claims
            self.missing = missing
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            path = try c.decode(String.self, forKey: .path)
            valid = try c.decodeIfPresent(Bool.self, forKey: .valid) ?? false
            error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
            claims = try c.decodeIfPresent(Int.self, forKey: .claims) ?? 0
            missing = try c.decodeIfPresent(Bool.self, forKey: .missing) ?? false
        }
    }
    let slug: String
    let valid: Bool
    var error: String = ""
    var gate: Gate? = nil
    /// Round 1: `none|ready|not_set_up|invalid` (AgentDefOutcomeCheckVocab);
    /// "" from a binary that predates the field.
    var outcomeCheck: String = ""
    /// Round 1: the command that sets up a not_set_up outcome check.
    var nextStep: String = ""

    enum CodingKeys: String, CodingKey {
        case slug, valid, error, gate
        case outcomeCheck = "outcome_check"
        case nextStep = "next_step"
    }

    init(slug: String, valid: Bool, error: String = "", gate: Gate? = nil,
        outcomeCheck: String = "", nextStep: String = "") {
        self.slug = slug
        self.valid = valid
        self.error = error
        self.gate = gate
        self.outcomeCheck = outcomeCheck
        self.nextStep = nextStep
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        slug = try c.decode(String.self, forKey: .slug)
        valid = try c.decode(Bool.self, forKey: .valid)
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
        gate = try c.decodeIfPresent(Gate.self, forKey: .gate)
        outcomeCheck = try c.decodeIfPresent(String.self, forKey: .outcomeCheck) ?? ""
        nextStep = try c.decodeIfPresent(String.self, forKey: .nextStep) ?? ""
    }
}

/// What the sheet shows for a validation: a distinct middle state so a gate
/// file that simply has not been written yet is never painted as INVALID.
/// Pure so the decision is unit-testable without a view.
enum AgentValidationStatus: Equatable {
    case ready(checks: [String])
    case outcomeNotSetUp(nextStep: String)
    case invalid(String)

    init(_ v: AgentValidateResult) {
        if !v.valid {
            self = .invalid(v.error.isEmpty ? (v.gate?.error.isEmpty == false ? v.gate!.error : "invalid") : v.error)
        } else if v.outcomeCheck == AgentDefOutcomeCheckVocab.notSetUp.rawValue || v.gate?.missing == true {
            self = .outcomeNotSetUp(nextStep: v.nextStep)
        } else {
            self = .ready(checks: ["schema", "fleet policy"] + (v.gate != nil ? ["outcome check"] : []))
        }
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
        /// Round 1 (additive): the agent is incompatible with this engine, so
        /// nothing was compiled for it. `skipReason` is the CLI's plain why.
        var skipped: Bool = false
        var skipReason: String = ""

        enum CodingKeys: String, CodingKey {
            case target, files, warnings, skipped
            case skipReason = "skip_reason"
        }

        init(target: String, files: [File] = [], warnings: [Warning] = [],
            skipped: Bool = false, skipReason: String = "") {
            self.target = target
            self.files = files
            self.warnings = warnings
            self.skipped = skipped
            self.skipReason = skipReason
        }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            target = try c.decode(String.self, forKey: .target)
            files = try c.decodeIfPresent([File].self, forKey: .files) ?? []
            warnings = try c.decodeIfPresent([Warning].self, forKey: .warnings) ?? []
            skipped = try c.decodeIfPresent(Bool.self, forKey: .skipped) ?? false
            skipReason = try c.decodeIfPresent(String.self, forKey: .skipReason) ?? ""
        }
    }
    let slug: String
    let applied: Bool
    var targets: [Target] = []

    /// Every warning across every target, flattened for a flat "N warnings"
    /// line -- the per-target DiffDoc breakdown is U2's job.
    var warningCount: Int { targets.reduce(0) { $0 + $1.warnings.count } }
    var fileCount: Int { targets.reduce(0) { $0 + $1.files.count } }
    var skippedTargets: [Target] { targets.filter(\.skipped) }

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

/// One row of `agents <project> --import <file> --json`'s mapping table
/// (cmd/commandem/agentsdef.go's `agentImportMappingRow`): how one
/// top-level Managed Agents field maps onto the local commandem.agent
/// schema. `class` is a Swift keyword, so the wire name is remapped to
/// `kind` -- the value is still exactly one of exact/mapped/lossy-import/
/// passthrough, Go's own vocabulary, never re-labelled here.
struct AgentImportMappingRow: Decodable, Equatable {
    let field: String
    let kind: String
    let note: String

    enum CodingKeys: String, CodingKey {
        case field, note
        case kind = "class"
    }
}

/// `agents <project> --import <file> --json`'s `import` object
/// (cmd/commandem/agentsdef.go's `agentImportResult`). `mapping` decodes
/// defensively to empty rather than failing outright on a JSON `null`:
/// the CLI's own `buildManagedImportMapping` can return a nil slice (which
/// Go marshals as `null`, not an omitted key) when its own independent
/// re-decode of the source bytes fails, even though the import itself
/// already succeeded -- a preview with no mapping rows is still a
/// legitimate dry run, never a decode failure for the whole sheet.
struct AgentImportResult: Decodable, Equatable {
    let slug: String
    let name: String
    var applied: Bool = false
    var mapping: [AgentImportMappingRow] = []
    /// Round 1 (additive): an agent with this slug already exists, so
    /// `--import --apply` refuses unless `--force` is passed.
    var exists: Bool = false

    enum CodingKeys: String, CodingKey { case slug, name, applied, mapping, exists }

    init(slug: String, name: String, applied: Bool = false, mapping: [AgentImportMappingRow] = [],
        exists: Bool = false) {
        self.slug = slug
        self.name = name
        self.applied = applied
        self.mapping = mapping
        self.exists = exists
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        slug = try c.decode(String.self, forKey: .slug)
        name = try c.decode(String.self, forKey: .name)
        applied = try c.decodeIfPresent(Bool.self, forKey: .applied) ?? false
        mapping = try c.decodeIfPresent([AgentImportMappingRow].self, forKey: .mapping) ?? []
        exists = try c.decodeIfPresent(Bool.self, forKey: .exists) ?? false
    }
}

/// `agents <project> --check-name <name> --json`'s `name_check` object. The
/// CLI normalizes the typed name exactly like `--create` ("My Reviewer" and
/// my-reviewer are one agent), so the app never re-implements the slug rules.
struct AgentNameCheck: Decodable, Equatable {
    let name: String
    var slug: String = ""
    var valid: Bool = false
    var exists: Bool = false
    /// "definition" or "legacy" when `exists`.
    var kind: String = ""

    init(name: String, slug: String = "", valid: Bool = false, exists: Bool = false, kind: String = "") {
        self.name = name
        self.slug = slug
        self.valid = valid
        self.exists = exists
        self.kind = kind
    }

    enum CodingKeys: String, CodingKey { case name, slug, valid, exists, kind }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decode(String.self, forKey: .name)
        slug = try c.decodeIfPresent(String.self, forKey: .slug) ?? ""
        valid = try c.decodeIfPresent(Bool.self, forKey: .valid) ?? false
        exists = try c.decodeIfPresent(Bool.self, forKey: .exists) ?? false
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? ""
    }

    /// The inline message shown under the Name field, nil when the name is
    /// usable and free. Pure for unit tests.
    var message: String? {
        if !valid { return "\u{201c}\(name)\u{201d} is not a usable agent name. Use letters or digits." }
        if exists {
            return "An agent named \u{201c}\(slug)\u{201d} already exists in this project. Pick a different name."
        }
        return nil
    }
    var blocksCreate: Bool { !valid || exists }
}

private struct AgentNameCheckWire: Decodable {
    let nameCheck: AgentNameCheck
    enum CodingKeys: String, CodingKey { case nameCheck = "name_check" }
}

private struct AgentImportWire: Decodable {
    let importResult: AgentImportResult
    enum CodingKeys: String, CodingKey { case importResult = "import" }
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
    /// Which format the CURRENTLY DISPLAYED `managedExport` text is in --
    /// tracked so Save re-requests the same format from the CLI rather than
    /// guessing from the text, and a stale toggle flip can't disagree with
    /// what's actually on screen.
    private(set) var managedExportIsYAML = false
    private(set) var savingManagedExport = false
    private(set) var saveManagedExportError = ""
    /// Which slug the CURRENTLY DISPLAYED `managedExport` text belongs to.
    /// Coordinator review: `AgentSourceResult`/`AgentCompileResult` both
    /// carry their own `slug`, so the view can refuse to show one agent's
    /// result under a DIFFERENT agent's header (`compileSection` already
    /// guards on `preview.slug == slug`); a plain export string has no such
    /// identity, so this is the identity the raw-tab's Managed Agents mode
    /// guards on instead -- never show agent A's export labelled as agent
    /// B's, even for the one frame between B becoming focused and its own
    /// fetch completing.
    private(set) var managedExportSlug = ""

    private(set) var applying = false
    private(set) var applyError = ""
    private(set) var applyResult: AgentCompileResult? = nil

    // U3: importing a Managed Agents definition (dry-run preview, then the
    // separate, explicit `--apply` write), and previewing (never executing)
    // a Managed Agents `--deploy` create-agent request.
    private(set) var importing = false
    private(set) var importError = ""
    private(set) var importPreview: AgentImportResult? = nil
    private(set) var applyingImport = false
    private(set) var applyImportError = ""

    private(set) var loadingDeployPreview = false
    private(set) var deployPreviewText = ""
    private(set) var deployPreviewError = ""
    /// Which slug the CURRENTLY DISPLAYED `deployPreviewText` belongs to --
    /// the same identity guard as `managedExportSlug` above, for the
    /// Deploy tab.
    private(set) var deployPreviewSlug = ""

    // Round 1 (owner's-eye review fixes).
    /// The latest `--check-name` answer and the exact typed text it answers,
    /// so a stale answer for an older keystroke is never shown for the new one.
    private(set) var nameCheck: AgentNameCheck? = nil
    private(set) var nameCheckedText = ""
    private var nameCheckGeneration = 0

    /// The draft `--export --to outcome-gate` prints (stdout-only, unreviewed).
    private(set) var loadingGateDraft = false
    private(set) var gateDraft = ""
    private(set) var gateDraftSlug = ""
    private(set) var gateDraftError = ""

    /// The CLI's plain error for a compile preview that could not be built
    /// (shown verbatim instead of an endless spinner).
    private(set) var compileError = ""

    private(set) var renaming = false
    private(set) var deleting = false
    private(set) var lifecycleError = ""

    private var gateDraftGeneration = 0
    private var generation = 0
    private var sourceGeneration = 0
    private var managedExportGeneration = 0
    private var compileGeneration = 0
    private var importGeneration = 0
    private var deployPreviewGeneration = 0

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

    /// Snapshot-harness seeding: a `--check-name` answer.
    func seedNameCheck(_ check: AgentNameCheck, text: String) {
        nameCheck = check
        nameCheckedText = text
    }
    func seedGateDraft(_ text: String, slug: String) {
        gateDraft = text
        gateDraftSlug = slug
    }
    func seedLifecycleError(_ text: String) { lifecycleError = text }

    /// Snapshot-harness seeding: the Raw tab's two read-only texts, with no
    /// CLI round trip.
    func seedSource(_ source: AgentSourceResult) {
        self.source = source
    }
    /// `slug` must match the fixture's `inspecting`/`created` slug or the
    /// view's `managedExportSlug == slug` guard will correctly refuse to
    /// show it (the same guard a real mismatched load would hit) -- the
    /// U3 coordinator review's "confirm in code" ask, now also true of
    /// fixtures, not just live loads.
    func seedManagedExport(_ text: String, slug: String) {
        managedExport = text
        managedExportSlug = slug
    }
    /// Snapshot-harness seeding: the Compile tab's preview for an EXISTING
    /// agent being inspected (not one just created -- `seedCreated` already
    /// covers that case), with no CLI round trip.
    func seedCompilePreview(_ preview: AgentCompileResult) {
        compilePreview = preview
    }
    /// Snapshot-harness seeding: the Import tab's mapping-row preview, with
    /// no CLI round trip.
    func seedImportPreview(_ preview: AgentImportResult) {
        importPreview = preview
    }
    /// Snapshot-harness seeding: the Deploy tab's literal CLI-text preview,
    /// with no CLI round trip.
    /// `slug` must match the fixture's `inspecting`/`created` slug -- see
    /// `seedManagedExport`'s doc comment.
    func seedDeployPreview(_ text: String, slug: String) {
        deployPreviewText = text
        deployPreviewSlug = slug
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
        await compileOutcome(path: path, project: project, slug: slug, engine: engine).result
    }

    /// `compile` plus the CLI's plain refusal text when it produced no plan
    /// (an explicit engine the agent cannot compile for, an invalid
    /// definition), so the Compile tab can show it verbatim.
    func compileOutcome(path: String?, project: String, slug: String,
                        engine: String = "all") async -> (result: AgentCompileResult?, error: String) {
        guard let path else { return (nil, "") }
        var args = ["agents", project, "--compile", slug, "--json"]
        if !engine.isEmpty, engine != "all" { args += ["--engine", engine] }
        let result = await CommandemExec.capture(commandemPath: path, args)
        guard let data = result.output.data(using: .utf8),
              let wire = decodeJSON(AgentCompileWire.self, from: data, context: "agent-compile") else {
            return (nil, Self.plainLanguageError(result, fallback: "Previewing the compile failed."))
        }
        return (wire.compile, "")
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
        // Clear the stale value as early as possible (belt, not suspenders
        // -- see the view side's `source?.slug == slug` guard, which is
        // the STRUCTURAL half of this: a `.task(id:)` re-invocation can
        // render the view with the NEW slug before this function's body
        // even starts running, so clearing in here alone cannot close that
        // window by itself).
        source = nil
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
    /// --to managed-agents [--yaml]` prints the canonical wire object
    /// directly (no `--json` envelope -- that flag means something
    /// different elsewhere on this verb, see cmdAgentsExport), so this
    /// captures stdout as-is rather than decoding a typed shape.
    func loadManagedExport(path: String?, project: String, slug: String, yaml: Bool = false) async {
        guard let path else { managedExport = ""; managedExportSlug = ""; return }
        managedExportGeneration += 1
        let request = managedExportGeneration
        loadingManagedExport = true
        managedExport = ""  // belt; the view's `managedExportSlug == slug` guard is the structural half
        var args = ["agents", project, "--export", slug, "--to", "managed-agents"]
        if yaml { args.append("--yaml") }
        let result = await CommandemExec.capture(commandemPath: path, args)
        guard request == managedExportGeneration else { return }
        loadingManagedExport = false
        guard result.ok else {
            managedExport = ""
            managedExportSlug = ""
            managedExportError = Self.plainLanguageError(result,
                fallback: "Previewing the Managed Agents export failed.")
            return
        }
        managedExport = result.output
        managedExportIsYAML = yaml
        managedExportSlug = slug
        managedExportError = ""
    }

    /// Writes the Managed Agents export to a file through the CLI's OWN
    /// `--output F`, never a Swift-side write of the already-fetched
    /// preview text -- the saved bytes come from the exact same code path
    /// `--export --output F` always has, so the file on disk can never
    /// silently drift from what `--export` itself would produce.
    @discardableResult
    func saveManagedExport(path: String?, project: String, slug: String, yaml: Bool, to output: String) async -> Bool {
        guard let path, !savingManagedExport else { return false }
        savingManagedExport = true
        saveManagedExportError = ""
        defer { savingManagedExport = false }
        var args = ["agents", project, "--export", slug, "--to", "managed-agents", "--output", output]
        if yaml { args.append("--yaml") }
        let result = await CommandemExec.capture(commandemPath: path, args)
        guard result.ok else {
            saveManagedExportError = Self.plainLanguageError(result, fallback: "Saving the Managed Agents export failed.")
            return false
        }
        return true
    }

    /// Dry-run only, and the ONLY call this app makes toward a Managed
    /// Agents `--deploy`: `--export <name> --to managed-agents --deploy`
    /// WITHOUT `--execute`. The CLI's dry run touches no network and sends
    /// nothing anywhere -- it just prints the exact request body it WOULD
    /// send. This captures that literal stdout (the "Would create..." line
    /// plus the indented JSON body) rather than re-deriving a shape, so the
    /// sheet shows precisely what the CLI prints. Actually EXECUTING a
    /// deploy (`--execute`, which mints a real hosted agent and is an
    /// outward write) is deliberately not exposed anywhere in this app yet
    /// -- see AgentBuilderSheet's deploy tab copy.
    func loadDeployPreview(path: String?, project: String, slug: String) async {
        guard let path else { deployPreviewText = ""; deployPreviewSlug = ""; return }
        deployPreviewGeneration += 1
        let request = deployPreviewGeneration
        loadingDeployPreview = true
        deployPreviewText = ""  // belt; the view's `deployPreviewSlug == slug` guard is the structural half
        let result = await CommandemExec.capture(commandemPath: path,
            ["agents", project, "--export", slug, "--to", "managed-agents", "--deploy"])
        guard request == deployPreviewGeneration else { return }
        loadingDeployPreview = false
        guard result.ok else {
            deployPreviewText = ""
            deployPreviewSlug = ""
            deployPreviewError = Self.plainLanguageError(result,
                fallback: "Previewing the Managed Agents deploy request failed.")
            return
        }
        deployPreviewText = result.output
        deployPreviewSlug = slug
        deployPreviewError = ""
    }

    /// Clears a stale import preview (and its error) the moment the user
    /// picks a DIFFERENT file or edits the name/encoding -- so a slow
    /// in-flight preview for the OLD selection can never land on screen
    /// labelled as the new one's mapping.
    func resetImportPreview() {
        importGeneration += 1
        importPreview = nil
        importError = ""
        applyImportError = ""
    }

    /// Dry-run only: `agents <project> --import <file> --json` WITHOUT
    /// `--apply`. Nothing is written by this call -- `applyImport` below is
    /// the separate, explicit write action a preview (already shown to the
    /// user) graduates into, mirroring `compile`/`applyCompile`'s split.
    @discardableResult
    func previewImport(path: String?, project: String, file: String,
                       nameOverride: String = "", encoding: String = "") async -> Bool {
        guard let path, !importing else { return false }
        importGeneration += 1
        let request = importGeneration
        importing = true
        importError = ""
        importPreview = nil
        defer { importing = false }
        var args = ["agents", project, "--import", file, "--json"]
        if !nameOverride.isEmpty { args += ["--name", nameOverride] }
        if !encoding.isEmpty { args += ["--encoding", encoding] }
        let result = await CommandemExec.capture(commandemPath: path, args)
        guard request == importGeneration else { return false }
        guard result.ok, let data = result.output.data(using: .utf8),
              let wire = decodeJSON(AgentImportWire.self, from: data, context: "agent-import") else {
            importError = result.ok ? "Unable to decode the import preview."
                : Self.plainLanguageError(result, fallback: "Previewing this import failed.")
            return false
        }
        importPreview = wire.importResult
        return true
    }

    /// The explicit, separate write action an import PREVIEW (dry-run,
    /// already shown to the user) graduates into: `--import --apply
    /// --json`. There is no `--force` on this CLI mode (unlike
    /// `--compile --apply`) -- a same-slug/same-encoding import silently
    /// overwrites the existing file, which is why the sheet's confirmation
    /// states that risk explicitly before calling this rather than
    /// inventing a force flag the CLI doesn't have. Never implicit --
    /// nothing here runs unless this method is called, and the sheet only
    /// calls it from an explicit confirmed action.
    @discardableResult
    func applyImport(path: String?, project: String, file: String,
                     nameOverride: String = "", encoding: String = "",
                     force: Bool = false) async -> Bool {
        guard let path, !applyingImport else { return false }
        applyingImport = true
        applyImportError = ""
        defer { applyingImport = false }
        var args = ["agents", project, "--import", file, "--apply", "--json"]
        // `--force` only ever rides along after the owner confirmed replacing
        // an existing agent in the overwrite prompt; the CLI refuses without it.
        if force { args.append("--force") }
        if !nameOverride.isEmpty { args += ["--name", nameOverride] }
        if !encoding.isEmpty { args += ["--encoding", encoding] }
        let result = await CommandemExec.capture(commandemPath: path, args)
        guard result.ok, let data = result.output.data(using: .utf8),
              let wire = decodeJSON(AgentImportWire.self, from: data, context: "agent-import-apply") else {
            applyImportError = Self.plainLanguageError(result, fallback: "Saving this import failed.")
            return false
        }
        importPreview = wire.importResult
        if !wire.importResult.applied {
            applyImportError = "The import did not report as saved."
            return false
        }
        return true
    }

    /// Debounce-free core of the inline name-collision message: ONE
    /// `agents <project> --check-name <name> --json` call (read-only, runs off
    /// the main thread via CommandemExec). The view debounces by cancelling
    /// and restarting its `.task(id:)`; `nameCheckGeneration` additionally
    /// guarantees a slow answer for an older keystroke never lands on a newer
    /// one. Never called from a render path.
    func checkName(path: String?, project: String, name: String) async {
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        nameCheckGeneration += 1
        let request = nameCheckGeneration
        guard let path, !trimmed.isEmpty else {
            nameCheck = nil
            nameCheckedText = ""
            return
        }
        let result = await CommandemExec.capture(commandemPath: path,
            ["agents", project, "--check-name", trimmed, "--json"])
        guard request == nameCheckGeneration, !Task.isCancelled else { return }
        guard result.ok, let data = result.output.data(using: .utf8),
              let wire = decodeJSON(AgentNameCheckWire.self, from: data, context: "agent-check-name") else {
            // An older binary (no --check-name) or a transient failure: say
            // nothing rather than block Create on a check we could not run.
            nameCheck = nil
            nameCheckedText = ""
            return
        }
        nameCheck = wire.nameCheck
        nameCheckedText = trimmed
    }

    /// The check answers THIS typed text (never a previous keystroke's).
    func nameCheck(for typed: String) -> AgentNameCheck? {
        let trimmed = typed.trimmingCharacters(in: .whitespaces)
        guard let nameCheck, nameCheckedText == trimmed else { return nil }
        return nameCheck
    }

    /// Next step for a not-set-up outcome check: the existing stdout-only
    /// outcome-gate DRAFT (`--export --to outcome-gate`). Writes nothing; the
    /// owner reviews the draft and saves it where the agent's gate path points.
    func loadGateDraft(path: String?, project: String, slug: String) async {
        guard let path else { return }
        gateDraftGeneration += 1
        let request = gateDraftGeneration
        loadingGateDraft = true
        gateDraft = ""
        gateDraftError = ""
        let result = await CommandemExec.capture(commandemPath: path,
            ["agents", project, "--export", slug, "--to", "outcome-gate"])
        guard request == gateDraftGeneration else { return }
        loadingGateDraft = false
        guard result.ok else {
            gateDraftSlug = ""
            gateDraftError = Self.plainLanguageError(result, fallback: "Drafting the outcome check failed.")
            return
        }
        gateDraft = result.output
        gateDraftSlug = slug
    }

    /// Rename through the CLI's definition-aware `--rename`: it moves the
    /// definition and every Commandem-generated compiled file together and
    /// leaves hand-authored files alone. Refusals change nothing and arrive
    /// as plain sentences, shown verbatim.
    @discardableResult
    func rename(path: String?, project: String, slug: String, to newName: String) async -> Bool {
        guard let path, !renaming, !deleting else { return false }
        renaming = true
        lifecycleError = ""
        defer { renaming = false }
        let result = await CommandemExec.capture(commandemPath: path,
            ["agents", project, "--rename", slug, "--to", newName])
        guard result.ok else {
            lifecycleError = Self.plainLanguageError(result, fallback: "Renaming the agent failed.")
            return false
        }
        return true
    }

    /// Delete through the CLI's definition-aware `--delete`: the definition
    /// plus every Commandem-generated compiled file; hand-authored files stay.
    @discardableResult
    func delete(path: String?, project: String, slug: String) async -> Bool {
        guard let path, !renaming, !deleting else { return false }
        deleting = true
        lifecycleError = ""
        defer { deleting = false }
        let result = await CommandemExec.capture(commandemPath: path,
            ["agents", project, "--delete", slug])
        guard result.ok else {
            lifecycleError = Self.plainLanguageError(result, fallback: "Deleting the agent failed.")
            return false
        }
        return true
    }

    func clearLifecycleError() { lifecycleError = "" }

    /// Loads (or refreshes) the Compile tab's dry-run preview for an
    /// arbitrary slug -- used when the Inspector is showing an EXISTING
    /// agent (a template-created one already gets its first preview inline
    /// from `createFromTemplate`; this re-fetches the same thing, which is
    /// idempotent). Generation-guarded like `loadSource`.
    func loadCompilePreview(path: String?, project: String, slug: String, engine: String = "all") async {
        compileGeneration += 1
        let request = compileGeneration
        compileError = ""
        let outcome = await compileOutcome(path: path, project: project, slug: slug, engine: engine)
        guard request == compileGeneration else { return }
        compilePreview = outcome.result
        compileError = outcome.error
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
        // Every other refusal (name already taken, import would replace an
        // agent, incompatible engine, Managed export/deploy) is already a
        // plain sentence with its next step as of the Round 1 CLI fixes, so
        // it is shown verbatim below, not paraphrased here.
        var text = raw
        let prefix = "commandem: "
        if text.hasPrefix(prefix) { text.removeFirst(prefix.count) }
        return text.isEmpty ? fallback : text
    }
}
