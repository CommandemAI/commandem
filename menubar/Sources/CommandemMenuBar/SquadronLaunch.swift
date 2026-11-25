import Foundation

// Squadron launch sheet: pure logic (docs/render-performance.md: shells render
// and dispatch). The CLI is the authority. `swarm run NAME --param k=v --json`
// previews and `--execute --yes` launches. The CLI takes Loadouts ONLY through
// template parameters, so the sheet binds each picker to the `{{param}}` the
// template uses in its `loadout` field, and says so when a template has none.

/// Which template fields the sheet can drive, read from the template's TOML.
/// A line scanner, not a TOML parser: it only needs section headers and the
/// four keys below, and anything it cannot read simply yields no picker.
struct SquadronTemplateShape: Equatable {
    struct Worker: Equatable {
        let index: Int
        /// Single-line task text, for the picker label only.
        var taskHint: String?
        /// Declared parameter the worker's `loadout` is bound to.
        var loadoutParam: String?
        /// A literal Loadout the template fixes for this worker.
        var fixedLoadout: String?
    }
    var declaredParams: [String: String] = [:]   // name -> default
    var routingLoadoutParam: String?
    var routingFixedLoadout: String?
    var projectParam: String?
    var workers: [Worker] = []

    static let placeholder = try! NSRegularExpression(pattern: #"\{\{\s*([A-Za-z0-9_-]+)\s*\}\}"#)

    private static func placeholders(in s: String) -> [String] {
        let range = NSRange(s.startIndex..., in: s)
        return placeholder.matches(in: s, range: range).compactMap { m in
            Range(m.range(at: 1), in: s).map { String(s[$0]) }
        }
    }

    /// The first quoted string on a `key = 'value'` line.
    private static func quoted(_ line: String) -> String? {
        guard let eq = line.firstIndex(of: "=") else { return nil }
        let rest = line[line.index(after: eq)...].trimmingCharacters(in: .whitespaces)
        guard let q = rest.first, q == "'" || q == "\"" else { return nil }
        let body = rest.dropFirst()
        guard let end = body.lastIndex(of: q) else { return nil }
        return String(body[body.startIndex..<end])
    }

    static func parse(_ content: String) -> SquadronTemplateShape {
        enum Section { case other, param(String), routing, worker, targets }
        var shape = SquadronTemplateShape()
        var section = Section.other
        for raw in content.split(separator: "\n", omittingEmptySubsequences: false) {
            let line = raw.trimmingCharacters(in: .whitespaces)
            if line.hasPrefix("#") || line.isEmpty { continue }
            if line.hasPrefix("[") {
                let name = line.trimmingCharacters(in: CharacterSet(charactersIn: "[] "))
                if line.hasPrefix("[[") {
                    if name == "worker" {
                        section = .worker
                        shape.workers.append(Worker(index: shape.workers.count + 1))
                    } else { section = .other }
                } else if name == "routing" { section = .routing }
                else if name == "targets" { section = .targets }
                else if name.hasPrefix("params.") {
                    let p = String(name.dropFirst("params.".count)).trimmingCharacters(in: CharacterSet(charactersIn: "\"'"))
                    shape.declaredParams[p] = shape.declaredParams[p] ?? ""
                    section = .param(p)
                } else { section = .other }
                continue
            }
            let key = line.prefix { $0 != "=" && $0 != " " }
            switch (section, key) {
            case (.param(let p), "default"):
                shape.declaredParams[p] = quoted(line) ?? ""
            case (.routing, "loadout"):
                if let v = quoted(line) { shape.bindRouting(v) }
            case (.worker, "loadout"):
                if let v = quoted(line), !shape.workers.isEmpty { shape.bindWorker(v) }
            case (.worker, "task"):
                if let v = quoted(line), !shape.workers.isEmpty { shape.workers[shape.workers.count - 1].taskHint = v }
            case (.worker, "project"), (.targets, "projects"):
                if shape.projectParam == nil {
                    shape.projectParam = placeholders(in: line).first { !reservedPlaceholders.contains($0) }
                }
            default: break
            }
        }
        // A placeholder only drives a picker if the template declares it.
        let declared = Set(shape.declaredParams.keys)
        if let p = shape.projectParam, !declared.contains(p) { shape.projectParam = nil }
        if let p = shape.routingLoadoutParam, !declared.contains(p) { shape.routingLoadoutParam = nil }
        for i in shape.workers.indices {
            if let p = shape.workers[i].loadoutParam, !declared.contains(p) { shape.workers[i].loadoutParam = nil }
        }
        return shape
    }

    static let reservedPlaceholders: Set<String> = ["project", "cwd", "input", "diff", "staged", "status", "files"]

    private mutating func bindRouting(_ v: String) {
        if let p = Self.exactPlaceholder(v) { routingLoadoutParam = p } else if !v.isEmpty { routingFixedLoadout = v }
    }
    private mutating func bindWorker(_ v: String) {
        let i = workers.count - 1
        if let p = Self.exactPlaceholder(v) { workers[i].loadoutParam = p } else if !v.isEmpty { workers[i].fixedLoadout = v }
    }
    private static func exactPlaceholder(_ v: String) -> String? {
        let ps = placeholders(in: v)
        guard ps.count == 1, v.trimmingCharacters(in: .whitespaces).hasPrefix("{{"),
              v.trimmingCharacters(in: .whitespaces).hasSuffix("}}") else { return nil }
        return ps[0]
    }

    /// Why the Loadout pickers cannot change anything, or nil when some can.
    var noPickerReason: String? {
        if routingLoadoutParam != nil || workers.contains(where: { $0.loadoutParam != nil }) { return nil }
        return "This template does not take a Loadout as a parameter. Add loadout = \"{{loadout}}\" under [routing] (or in a [[worker]]) and declare [params.loadout] to choose one here."
    }
}

/// Everything the owner chose. Equality is the preview-match test: a preview
/// only unlocks Launch for the exact selection it was run with.
struct SquadronLaunchSelection: Equatable {
    var template: String = ""
    var version: Int = 0
    var project: String?
    var loadouts = SquadronLoadoutChoice()
}

enum SquadronLaunchArgv {
    /// `swarm run NAME --version N [--param k=v]... --json [--execute --yes]`.
    /// Returns nil with a reason when two pickers would write different values
    /// to one shared parameter (the CLI has one value per parameter).
    static func build(_ s: SquadronLaunchSelection, shape: SquadronTemplateShape,
                      execute: Bool) -> (args: [String], problem: String?) {
        var values: [(String, String)] = []
        var problem: String?
        func put(_ k: String, _ v: String) {
            if let existing = values.first(where: { $0.0 == k }) {
                if existing.1 != v { problem = "Two pickers share the template parameter \"\(k)\" but have different Loadouts." }
            } else { values.append((k, v)) }
        }
        if let p = shape.projectParam, let project = s.project { put(p, project) }
        if let p = shape.routingLoadoutParam, let l = s.loadouts.squadronWide { put(p, l) }
        for w in shape.workers {
            if let p = w.loadoutParam, let l = s.loadouts.perWorker[w.index] { put(p, l) }
        }
        var args = ["swarm", "run", s.template]
        if s.version > 0 { args += ["--version", String(s.version)] }
        for (k, v) in values { args += ["--param", "\(k)=\(v)"] }
        args.append("--json")
        if execute { args += ["--execute", "--yes"] }
        return (args, problem)
    }
}

// MARK: CLI shapes (internal/swarmtemplate, cmd/commandem/swarm_template*.go)

struct SquadronTemplateRow: Decodable, Equatable, Identifiable {
    struct Latest: Decodable, Equatable { var version: Int; var revision: String? }
    var name: String
    var description: String?
    var latest: Latest
    var id: String { name }
}

struct SquadronPreview: Decodable, Equatable {
    struct Routing: Decodable, Equatable {
        var role: String?; var agent: String?; var model: String?
        var effort: String?; var account: String?; var loadout: String?
    }
    struct LoadoutApplied: Decodable, Equatable {
        var name: String
        var source: String?
        var from_loadout: [String]?
        var skipped: String?
        var not_applied: [String]?
        var mode: String?
        var read_only: Bool?
        var mode_note: String?
        var privacy: String?
    }
    struct Worker: Decodable, Equatable {
        var project: String
        var task: String
        var routing: Routing?
        var verify: String?
        var loadout_applied: LoadoutApplied?
    }
    var workers: [Worker] = []
    var execution_available: Bool = false
    var execution_boundary: String?
    var loadout_blockers: [String]?
    var execution_blockers: [String]?

    /// Why Launch is refused, or nil when the CLI says it can run.
    var launchBlockReason: String? {
        if let b = loadout_blockers, !b.isEmpty { return "A Loadout cannot be honored by unattended workers: " + b.joined(separator: "; ") }
        if let b = execution_blockers, !b.isEmpty { return "Execution is blocked: " + b.joined(separator: "; ") }
        if !execution_available { return execution_boundary ?? "The CLI reports execution is not available." }
        return nil
    }

    /// The disclosure the CLI prints at spawn, verbatim, per worker.
    var effectLines: [String] {
        var out: [String] = []
        for (i, w) in workers.enumerated() {
            guard let v = w.loadout_applied else { continue }
            let head = "Worker \(i + 1) (\(w.project)) Loadout \"\(v.name)\""
            if let note = v.mode_note, !note.isEmpty { out.append("\(head): \(note)") }
            if let s = v.skipped, !s.isEmpty { out.append("\(head) skipped: \(s)") }
            for n in v.not_applied ?? [] { out.append("\(head) not applied: \(n)") }
        }
        return out
    }

    static func decode(_ output: String) -> SquadronPreview? {
        struct Envelope: Decodable { var swarm_plan: SquadronPreview }
        return (try? JSONDecoder().decode(Envelope.self, from: Data(output.utf8)))?.swarm_plan
    }
}

struct SquadronLaunchResult: Equatable {
    var swarmID: String?
    var lines: [String]

    static func decode(_ output: String) -> SquadronLaunchResult? {
        struct Envelope: Decodable {
            struct Exec: Decodable {
                struct Row: Decodable { var project: String?; var err: String?; var skipped: Bool? }
                var swarm_id: String?
                var results: [Row]?
            }
            var swarm_execution: Exec
        }
        guard let e = (try? JSONDecoder().decode(Envelope.self, from: Data(output.utf8)))?.swarm_execution else { return nil }
        let lines = (e.results ?? []).enumerated().map { i, r in
            "Worker \(i + 1) \(r.project ?? ""): " + ((r.err ?? "").isEmpty ? (r.skipped == true ? "skipped" : "dispatched") : r.err!)
        }
        return SquadronLaunchResult(swarmID: e.swarm_id, lines: lines)
    }
}

// MARK: model

/// Runs one `commandem` argv off the main actor. Injected so tests never
/// dispatch anything; the app passes `CommandemExec.capture`.
typealias SquadronCLIRunner = @Sendable ([String]) async -> CommandemExec.Result

@MainActor
final class SquadronLaunchModel: ObservableObject {
    enum Phase: Equatable {
        case idle, running
        case ready(SquadronPreview)
        case failed(String)
    }
    enum LaunchPhase: Equatable {
        case idle, running
        case done(SquadronLaunchResult)
        case failed(String)
    }

    @Published var templates: [SquadronTemplateRow] = []
    @Published var loadError: String?
    @Published private(set) var shape = SquadronTemplateShape()
    @Published private(set) var preview: Phase = .idle
    @Published private(set) var launch: LaunchPhase = .idle
    /// The selection the current preview was run for.
    private(set) var previewedFor: SquadronLaunchSelection?
    @Published var selection = SquadronLaunchSelection() {
        didSet {
            guard selection != oldValue else { return }
            // Any change voids the preview and any earlier launch result.
            if previewedFor != selection {
                preview = .idle
                previewedFor = nil
            }
            if case .done = launch { launch = .idle }
            if case .failed = launch { launch = .idle }
        }
    }

    private let run: SquadronCLIRunner

    /// Snapshot harness only: put the model in a fixed state without a CLI.
    func preloadForSnapshot(templates: [SquadronTemplateRow], selection: SquadronLaunchSelection,
                            shape: SquadronTemplateShape, preview: SquadronPreview?) {
        self.templates = templates
        self.shape = shape
        self.selection = selection
        if let preview { self.preview = .ready(preview); previewedFor = selection }
    }

    init(run: @escaping SquadronCLIRunner) { self.run = run }

    /// Why the sheet opened on this template (the project's default), or nil.
    @Published private(set) var prefillNote: String?

    /// `contextProject`: the project the owner is looking at. When it records a
    /// default squadron template (`swarm template default`), the sheet opens on
    /// that template with the project already chosen.
    func loadTemplates(contextProject: String? = nil) async {
        let r = await run(["swarm", "template", "ls", "--json"])
        struct Envelope: Decodable { var templates: [SquadronTemplateRow] }
        guard r.ok, let e = try? JSONDecoder().decode(Envelope.self, from: Data(r.output.utf8)) else {
            loadError = r.ok ? "The template list could not be read." : Self.message(r)
            return
        }
        templates = e.templates
        loadError = nil
        guard selection.template.isEmpty else { return }
        var staleNote: String?
        if let project = contextProject, let name = await defaultTemplate(for: project) {
            if let row = e.templates.first(where: { $0.name == name }) {
                await chooseTemplate(row)
                if shape.projectParam != nil { selection.project = project }
                prefillNote = "Opened with \(name), the default template for \(project)."
                return
            }
            staleNote = "\(project) names \(name) as its default, but no such template exists."
        }
        if let first = e.templates.first { await chooseTemplate(first) }
        prefillNote = staleNote
    }

    private func defaultTemplate(for project: String) async -> String? {
        let r = await run(["swarm", "template", "default", project, "--json"])
        struct Envelope: Decodable { struct D: Decodable { var template: String }; var template_default: D }
        guard r.ok, let e = try? JSONDecoder().decode(Envelope.self, from: Data(r.output.utf8)) else { return nil }
        return e.template_default.template.isEmpty ? nil : e.template_default.template
    }

    func chooseTemplate(_ row: SquadronTemplateRow) async {
        prefillNote = nil
        var s = SquadronLaunchSelection()
        s.template = row.name
        s.version = row.latest.version
        selection = s
        shape = SquadronTemplateShape()
        let r = await run(["swarm", "template", "show", row.name, "--version", String(row.latest.version), "--json"])
        struct Envelope: Decodable { struct T: Decodable { var content: String }; var template: T }
        guard selection.template == row.name else { return }   // a newer choice won
        if r.ok, let e = try? JSONDecoder().decode(Envelope.self, from: Data(r.output.utf8)) {
            shape = SquadronTemplateShape.parse(e.template.content)
            loadError = nil
        } else {
            loadError = r.ok ? "The template could not be read." : Self.message(r)
        }
    }

    var previewProblem: String? {
        if selection.template.isEmpty { return "Pick a template." }
        if shape.projectParam != nil, selection.project == nil { return "Pick a project." }
        return SquadronLaunchArgv.build(selection, shape: shape, execute: false).problem
    }
    var canPreview: Bool { previewProblem == nil && preview != .running && launch != .running }

    var currentPreview: SquadronPreview? {
        if case .ready(let p) = preview, previewedFor == selection { return p }
        return nil
    }
    /// Launch needs a successful preview of exactly this selection, and the
    /// CLI's own go-ahead in it.
    var launchBlockReason: String? {
        guard let p = currentPreview else { return "Run Preview for these selections first." }
        if launch == .running { return "Launching." }
        if case .done = launch { return "Already launched. Change a selection to launch again." }
        return p.launchBlockReason
    }
    var canLaunch: Bool { launchBlockReason == nil }

    func runPreview() async {
        guard canPreview else { return }
        let chosen = selection
        let argv = SquadronLaunchArgv.build(chosen, shape: shape, execute: false).args
        preview = .running
        previewedFor = nil
        let r = await run(argv)
        guard selection == chosen else { return }   // changed meanwhile: discard
        if r.ok, let p = SquadronPreview.decode(r.output) {
            previewedFor = chosen
            preview = .ready(p)
        } else {
            preview = .failed(r.ok ? "The preview could not be read." : Self.message(r))
        }
    }

    func runLaunch() async {
        guard canLaunch else { return }
        let chosen = selection
        let argv = SquadronLaunchArgv.build(chosen, shape: shape, execute: true).args
        launch = .running
        let r = await run(argv)
        if let result = SquadronLaunchResult.decode(r.output), r.ok || result.swarmID != nil {
            launch = .done(result)
        } else {
            launch = .failed(Self.message(r))
        }
    }

    private static func message(_ r: CommandemExec.Result) -> String {
        let t = r.combined.trimmingCharacters(in: .whitespacesAndNewlines)
        return t.isEmpty ? "commandem exited with code \(r.exitCode)." : String(t.prefix(600))
    }
}
