import Foundation

// Agent Builder editor model (Mission m-ad137ec2, round 2;
// docs/design-agent-builder-editor.md). The Go core owns every decision: the
// starting values come from `agents <project> --source <name> --json`
// (`fields`), an unsaved draft is judged by `--set` WITHOUT `--apply` (Go's
// PatchPreview + outcome-check verdict), and Save is `--set --apply`, which
// writes through the comment/encoding-preserving definition writer. Swift
// never parses TOML/YAML/JSON and never writes a definition itself.

/// The editable projection of a definition. Keys are the dotted names `--set`
/// accepts, so a changed field maps to its patch key one to one.
struct AgentEditorFields: Codable, Equatable {
    struct MCP: Codable, Equatable {
        var name: String = ""
        var type: String = ""
        var url: String = ""
        var commandem: Bool = false

        enum CodingKeys: String, CodingKey { case name, type, url, commandem }
        init(name: String = "", type: String = "", url: String = "", commandem: Bool = false) {
            self.name = name; self.type = type; self.url = url; self.commandem = commandem
        }
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
            type = try c.decodeIfPresent(String.self, forKey: .type) ?? ""
            url = try c.decodeIfPresent(String.self, forKey: .url) ?? ""
            commandem = try c.decodeIfPresent(Bool.self, forKey: .commandem) ?? false
        }
    }

    var name = ""
    var description = ""
    var system = ""
    var modelID = ""
    var modelEffort = ""
    var routingEngine = ""
    var routingRole = ""
    var personaRole = ""
    var toolsAllow: [String] = []
    var permissionMode = ""
    var allowWeb = false
    var outcomeGoal = ""
    var outcomeGate = ""
    var scheduleCron = ""
    var scheduleMode = ""
    /// Read-only context; the editor never changes MCP servers.
    var mcpServers: [MCP] = []

    enum CodingKeys: String, CodingKey {
        case name, description, system
        case modelID = "model.id", modelEffort = "model.effort"
        case routingEngine = "routing.engine", routingRole = "routing.role"
        case personaRole = "persona.role", toolsAllow = "tools.allow"
        case permissionMode = "permissions.mode", allowWeb = "permissions.allow_web"
        case outcomeGoal = "properties.outcome.goal", outcomeGate = "properties.outcome.gate"
        case scheduleCron = "properties.schedule.cron", scheduleMode = "properties.schedule.mode"
        case mcpServers = "mcp_servers"
    }

    init() {}

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        func s(_ k: CodingKeys) -> String { (try? c.decodeIfPresent(String.self, forKey: k)) ?? "" }
        name = s(.name); description = s(.description); system = s(.system)
        modelID = s(.modelID); modelEffort = s(.modelEffort)
        routingEngine = s(.routingEngine); routingRole = s(.routingRole)
        personaRole = s(.personaRole)
        toolsAllow = (try? c.decodeIfPresent([String].self, forKey: .toolsAllow)) ?? []
        permissionMode = s(.permissionMode)
        allowWeb = (try? c.decodeIfPresent(Bool.self, forKey: .allowWeb)) ?? false
        outcomeGoal = s(.outcomeGoal); outcomeGate = s(.outcomeGate)
        scheduleCron = s(.scheduleCron); scheduleMode = s(.scheduleMode)
        mcpServers = (try? c.decodeIfPresent([MCP].self, forKey: .mcpServers)) ?? []
    }

    /// The core capabilities the form offers as checkboxes (the vocabulary
    /// agentdef.Validate accepts); anything else in `toolsAllow` is kept.
    static let coreCapabilities = ["read", "grep", "glob", "edit", "write", "bash", "web_fetch", "web_search"]

    /// Patch keys whose value differs from `base`, as the `--set` stdin object.
    /// Schedule: a cron with no mode yet writes mode `stage` with it (the only
    /// mode the schema allows), so a new schedule is one coherent edit.
    static func patch(from base: AgentEditorFields, to draft: AgentEditorFields) -> [String: Any] {
        var p: [String: Any] = [:]
        if draft.name != base.name { p["name"] = draft.name }
        if draft.description != base.description { p["description"] = draft.description }
        if draft.system != base.system { p["system"] = draft.system }
        if draft.modelID != base.modelID { p["model.id"] = draft.modelID }
        if draft.modelEffort != base.modelEffort { p["model.effort"] = draft.modelEffort }
        if draft.routingEngine != base.routingEngine { p["routing.engine"] = draft.routingEngine }
        if draft.routingRole != base.routingRole { p["routing.role"] = draft.routingRole }
        if draft.personaRole != base.personaRole { p["persona.role"] = draft.personaRole }
        if draft.toolsAllow != base.toolsAllow { p["tools.allow"] = draft.toolsAllow }
        if draft.permissionMode != base.permissionMode { p["permissions.mode"] = draft.permissionMode }
        if draft.allowWeb != base.allowWeb { p["permissions.allow_web"] = draft.allowWeb }
        if draft.outcomeGoal != base.outcomeGoal { p["properties.outcome.goal"] = draft.outcomeGoal }
        if draft.outcomeGate != base.outcomeGate {
            p["properties.outcome.gate"] = draft.outcomeGate
            // The gate sits under the outcome table, which needs its goal.
            if base.outcomeGoal.isEmpty && draft.outcomeGoal.isEmpty { p["properties.outcome.goal"] = "" }
        }
        if draft.scheduleCron != base.scheduleCron {
            p["properties.schedule.cron"] = draft.scheduleCron
            if base.scheduleMode.isEmpty { p["properties.schedule.mode"] = "stage" }
        }
        return p
    }
}

/// `agents <project> --set <name> --json`'s `set` object.
struct AgentSetResult: Decodable, Equatable {
    var slug = ""
    var applied = false
    var changed = false
    var fields: [String] = []
    var valid = false
    var error = ""
    var outcomeCheck = ""
    var nextStep = ""
    var recompileNeeded = false
    var gate: AgentValidateResult.Gate? = nil

    enum CodingKeys: String, CodingKey {
        case slug, applied, changed, fields, valid, error, gate
        case outcomeCheck = "outcome_check", nextStep = "next_step", recompileNeeded = "recompile_needed"
    }
    init() {}
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        slug = try c.decodeIfPresent(String.self, forKey: .slug) ?? ""
        applied = try c.decodeIfPresent(Bool.self, forKey: .applied) ?? false
        changed = try c.decodeIfPresent(Bool.self, forKey: .changed) ?? false
        fields = try c.decodeIfPresent([String].self, forKey: .fields) ?? []
        valid = try c.decodeIfPresent(Bool.self, forKey: .valid) ?? false
        error = try c.decodeIfPresent(String.self, forKey: .error) ?? ""
        outcomeCheck = try c.decodeIfPresent(String.self, forKey: .outcomeCheck) ?? ""
        nextStep = try c.decodeIfPresent(String.self, forKey: .nextStep) ?? ""
        recompileNeeded = try c.decodeIfPresent(Bool.self, forKey: .recompileNeeded) ?? false
        gate = try c.decodeIfPresent(AgentValidateResult.Gate.self, forKey: .gate)
    }

    /// The same three-way status a saved definition gets from `--validate`.
    var status: AgentValidationStatus {
        AgentValidationStatus(AgentValidateResult(slug: slug, valid: valid, error: error, gate: gate,
                                                  outcomeCheck: outcomeCheck, nextStep: nextStep))
    }
}

private struct AgentSetWire: Decodable { let set: AgentSetResult }

@MainActor @Observable
final class AgentEditorModel {
    private(set) var slug = ""
    private(set) var loading = false
    private(set) var loadError = ""
    private(set) var baseline: AgentEditorFields? = nil
    var draft = AgentEditorFields()
    private(set) var verdict: AgentSetResult? = nil
    private(set) var validating = false
    private(set) var saving = false
    private(set) var saveError = ""
    private(set) var savedNote = ""
    private var loadGeneration = 0
    private var validateGeneration = 0

    var isLoaded: Bool { baseline != nil }
    var isDirty: Bool { baseline.map { $0 != draft } ?? false }
    /// Unsaved edits, as the patch Go would apply.
    var patch: [String: Any] {
        guard let baseline else { return [:] }
        return AgentEditorFields.patch(from: baseline, to: draft)
    }
    /// Stable key for the validation `.task(id:)`: changes with every edit.
    var draftKey: String { patchJSON ?? "" }

    var patchJSON: String? {
        let p = patch
        guard !p.isEmpty, let data = try? JSONSerialization.data(withJSONObject: p, options: [.sortedKeys]) else { return nil }
        return String(data: data, encoding: .utf8)
    }

    /// Save is allowed for a changed draft Go judged valid, not mid-flight.
    var canSave: Bool {
        isDirty && !saving && !validating && verdict?.valid == true && verdict?.changed != false
    }

    func seedLoaded(_ fields: AgentEditorFields, slug: String, draft: AgentEditorFields? = nil,
                    verdict: AgentSetResult? = nil, saveError: String = "") {
        self.slug = slug
        baseline = fields
        self.draft = draft ?? fields
        self.verdict = verdict
        self.saveError = saveError
    }

    func load(path: String?, project: String, slug: String) async {
        guard let path else { return }
        loadGeneration += 1
        let request = loadGeneration
        loading = true
        loadError = ""
        savedNote = ""
        self.slug = slug
        baseline = nil
        verdict = nil
        let result = await CommandemExec.capture(commandemPath: path,
            ["agents", project, "--source", slug, "--json"])
        guard request == loadGeneration else { return }
        loading = false
        guard result.ok, let data = result.output.data(using: .utf8),
              let wire = decodeJSON(AgentSourceEnvelope.self, from: data, context: "agent-editor-source"),
              let fields = wire.source.fields else {
            loadError = result.ok ? "This Commandem is too old to edit agents from here. Update it, or edit the file directly."
                : AgentBuilderModel.plainLanguageError(result, fallback: "Reading this agent failed.")
            return
        }
        baseline = fields
        draft = fields
    }

    /// Asks Go whether the CURRENT draft is valid (dry run, never writes).
    func validate(path: String?, project: String) async {
        guard let path, let json = patchJSON else { verdict = nil; return }
        validateGeneration += 1
        let request = validateGeneration
        validating = true
        let result = await CommandemExec.capture(commandemPath: path,
            ["agents", project, "--set", slug, "--json"], stdin: json)
        guard request == validateGeneration, !Task.isCancelled else { return }
        validating = false
        if let data = result.output.data(using: .utf8),
           let wire = decodeJSON(AgentSetWire.self, from: data, context: "agent-set-preview") {
            verdict = wire.set
        } else {
            var failed = AgentSetResult()
            failed.error = AgentBuilderModel.plainLanguageError(result, fallback: "Checking the edit failed.")
            verdict = failed
        }
    }

    /// Explicit Save: `--set --apply`. On success the saved source is reloaded
    /// as the new baseline.
    @discardableResult
    func save(path: String?, project: String) async -> Bool {
        guard let path, canSave, let json = patchJSON else { return false }
        saving = true
        saveError = ""
        defer { saving = false }
        let result = await CommandemExec.capture(commandemPath: path,
            ["agents", project, "--set", slug, "--apply", "--json"], stdin: json)
        guard let data = result.output.data(using: .utf8),
              let wire = decodeJSON(AgentSetWire.self, from: data, context: "agent-set-apply"),
              wire.set.applied else {
            if let data = result.output.data(using: .utf8),
               let wire = decodeJSON(AgentSetWire.self, from: data, context: "agent-set-apply"), !wire.set.error.isEmpty {
                saveError = wire.set.error
            } else {
                saveError = AgentBuilderModel.plainLanguageError(result, fallback: "Saving the agent failed.")
            }
            return false
        }
        savedNote = "Saved. Generated engine files are out of date; refresh them from the Compile tab."
        verdict = nil
        await load(path: path, project: project, slug: slug)
        savedNote = "Saved. Generated engine files are out of date; refresh them from the Compile tab."
        return true
    }

    func revert() {
        guard let baseline else { return }
        draft = baseline
        verdict = nil
        saveError = ""
    }
}

private struct AgentSourceEnvelope: Decodable {
    struct Source: Decodable { let fields: AgentEditorFields? }
    let source: Source
}
