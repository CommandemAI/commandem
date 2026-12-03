import Foundation

// Bots section model: lists, opens, edits and saves squadron templates and
// applies one as a project's default. Every CLI call goes through the injected
// runner (off the main actor); the verbs own validation and storage. Error text
// from the verbs is shown verbatim.

struct BotsTemplateRow: Decodable, Equatable, Identifiable {
    struct Latest: Decodable, Equatable { var version: Int; var revision: String? }
    var name: String
    var description: String?
    var latest: Latest
    var builtin: Bool?
    var shadows_builtin: Bool?
    var id: String { name }

    /// Where the template comes from, in words.
    var sourceLabel: String {
        if builtin == true { return "Built-in" }
        if shadows_builtin == true { return "Yours, replaces the built-in" }
        return "Yours"
    }
}

struct BotsHistoryRow: Equatable, Identifiable {
    var version: Int
    var revision: String
    var saved: String
    var problem: String?
    var id: Int { version }
}

/// Writes the TOML for one save to a private temp file and returns its path.
typealias BotsTempWriter = @Sendable (String) -> String?

@MainActor
final class BotsModel: ObservableObject {
    @Published private(set) var rows: [BotsTemplateRow] = []
    @Published private(set) var listError: String?
    @Published var draft: SquadronTemplateDraft?
    /// The template and version the draft was opened from (nil for a new one).
    @Published private(set) var openedFrom: (name: String, version: Int, builtin: Bool)?
    @Published private(set) var history: [BotsHistoryRow] = []
    /// Why the version history is not shown, when the read or decode failed.
    @Published private(set) var historyError: String?
    @Published private(set) var saving = false
    @Published private(set) var saveMessage: String?
    @Published private(set) var saveError: String?
    @Published private(set) var openError: String?
    /// The default template of `defaultProject`, as the manifest records it.
    @Published private(set) var defaultTemplate: String?
    /// The project `defaultTemplate` was read for, so a view never shows one project's default under another.
    @Published private(set) var defaultProject: String?
    @Published private(set) var defaultError: String?
    @Published private(set) var defaultNote: String?

    private let run: SquadronCLIRunner
    private let writeTemp: BotsTempWriter
    private var openToken = 0

    init(run: @escaping SquadronCLIRunner, writeTemp: @escaping BotsTempWriter = BotsModel.writeTempFile) {
        self.run = run
        self.writeTemp = writeTemp
    }

    /// Snapshot harness only: a fixed state without a CLI.
    func preloadForSnapshot(rows: [BotsTemplateRow], draft: SquadronTemplateDraft? = nil,
                            openedFrom: (name: String, version: Int, builtin: Bool)? = nil,
                            history: [BotsHistoryRow] = [], historyError: String? = nil,
                            defaultTemplate: String? = nil, defaultProject: String? = nil) {
        self.rows = rows
        self.historyError = historyError
        self.draft = draft
        self.openedFrom = openedFrom
        self.history = history
        self.defaultTemplate = defaultTemplate
        self.defaultProject = defaultProject
    }

    // MARK: list and open

    func loadList() async {
        let r = await run(["swarm", "template", "ls", "--json"])
        struct Envelope: Decodable { var templates: [BotsTemplateRow] }
        guard r.ok, let e = try? JSONDecoder().decode(Envelope.self, from: Data(r.output.utf8)) else {
            listError = r.ok ? "The template list could not be read." : Self.message(r)
            return
        }
        rows = e.templates
        listError = nil
    }

    func startBlank() {
        openToken += 1
        draft = .blank()
        openedFrom = nil
        history = []
        historyError = nil
        clearMessages()
    }

    /// Open a saved or built-in template for editing (latest, or a given version).
    func open(_ row: BotsTemplateRow, version: Int? = nil) async {
        openToken += 1
        let token = openToken
        let v = version ?? row.latest.version
        let r = await run(["swarm", "template", "show", row.name, "--version", String(v), "--json"])
        guard token == openToken else { return }
        guard r.ok, let d = SquadronTemplateDraft.decode(showOutput: r.output) else {
            openError = r.ok ? "The template could not be read." : Self.message(r)
            return
        }
        openError = nil
        clearMessages()
        draft = d
        openedFrom = (row.name, v, row.builtin == true)
        await loadHistory(name: row.name, token: token)
    }

    /// Start a new template from a copy of `row`, under a new name.
    func startCopy(of row: BotsTemplateRow) async {
        await open(row)
        guard var d = draft, openedFrom?.name == row.name else { return }
        d.name = Self.copyName(of: row.name, existing: Set(rows.map(\.name)))
        draft = d
        openedFrom = nil
        history = []
        historyError = nil
    }

    static func copyName(of name: String, existing: Set<String>) -> String {
        var candidate = name + "-custom"
        var n = 2
        while existing.contains(candidate) { candidate = "\(name)-custom-\(n)"; n += 1 }
        return candidate
    }

    private func loadHistory(name: String, token: Int) async {
        let r = await run(["swarm", "template", "history", name, "--json"])
        guard token == openToken else { return }
        guard r.ok else {
            history = []
            historyError = "Version history could not be read: " + Self.message(r)
            return
        }
        guard let rows = Self.decodeHistory(r.output) else {
            history = []
            historyError = "Version history could not be read: the output was not understood."
            return
        }
        history = rows
        historyError = nil
    }

    /// nil = the output could not be decoded; [] = read, no versions.
    static func decodeHistory(_ output: String) -> [BotsHistoryRow]? {
        struct Envelope: Decodable {
            struct H: Decodable {
                struct V: Decodable { var version: Int; var revision: String?; var saved_at: String? }
                struct P: Decodable { var version: Int; var error: String? }
                var versions: [V]?
                var problems: [P]?
            }
            var template_history: H
        }
        guard let h = (try? JSONDecoder().decode(Envelope.self, from: Data(output.utf8)))?.template_history else { return nil }
        var rows = (h.versions ?? []).map {
            BotsHistoryRow(version: $0.version, revision: String(($0.revision ?? "").prefix(8)),
                           saved: displayDate($0.saved_at))
        }
        rows += (h.problems ?? []).map {
            BotsHistoryRow(version: $0.version, revision: "", saved: "", problem: $0.error ?? "unreadable")
        }
        return rows.sorted { $0.version > $1.version }
    }

    private static func displayDate(_ iso: String?) -> String {
        guard let iso, let d = ISO8601DateFormatter().date(from: iso), d.timeIntervalSince1970 > 86_400 else { return "shipped with the app" }
        let f = DateFormatter()
        f.dateStyle = .medium
        f.timeStyle = .short
        return f.string(from: d)
    }

    // MARK: save

    var canSave: Bool { draft?.saveBlockReason == nil && !saving }

    /// Save the draft as a new version through the verb. A validation refusal is
    /// shown exactly as the verb printed it.
    func save() async {
        guard let d = draft, d.saveBlockReason == nil, !saving else { return }
        saving = true
        clearMessages()
        let toml = d.toml
        let writer = writeTemp
        guard let path = await Task.detached(operation: { writer(toml) }).value else {
            saving = false
            saveError = "The template could not be prepared for saving."
            return
        }
        let r = await run(d.saveArgv(file: path))
        try? FileManager.default.removeItem(atPath: path)
        saving = false
        if r.ok {
            struct Envelope: Decodable { struct V: Decodable { var name: String; var version: Int }; var template_saved: V }
            if let e = try? JSONDecoder().decode(Envelope.self, from: Data(r.output.utf8)) {
                saveMessage = "Saved \(e.template_saved.name) as version \(e.template_saved.version)."
                openedFrom = (e.template_saved.name, e.template_saved.version, false)
            } else {
                saveMessage = "Saved \(d.name)."
            }
            await loadList()
            openToken += 1
            await loadHistory(name: d.name.trimmingCharacters(in: .whitespaces), token: openToken)
        } else {
            saveError = r.combined.trimmingCharacters(in: .whitespacesAndNewlines)
            if saveError?.isEmpty == true { saveError = "commandem exited with code \(r.exitCode)." }
        }
    }

    private func clearMessages() {
        saveMessage = nil
        saveError = nil
        openError = nil
    }

    // MARK: project default

    func loadDefault(project: String) async {
        let r = await run(["swarm", "template", "default", project, "--json"])
        applyDefault(r, project: project, verb: nil)
    }

    /// Record `name` as `project`'s default squadron template.
    func applyToProject(_ project: String, template name: String) async {
        let r = await run(["swarm", "template", "default", project, name, "--json"])
        applyDefault(r, project: project, verb: "set")
    }

    func clearDefault(project: String) async {
        let r = await run(["swarm", "template", "default", project, "--clear", "--json"])
        applyDefault(r, project: project, verb: "cleared")
    }

    private func applyDefault(_ r: CommandemExec.Result, project: String, verb: String?) {
        struct Envelope: Decodable { struct D: Decodable { var project: String; var template: String }; var template_default: D }
        guard r.ok, let e = try? JSONDecoder().decode(Envelope.self, from: Data(r.output.utf8)) else {
            defaultError = r.ok ? "The project default could not be read." : r.combined.trimmingCharacters(in: .whitespacesAndNewlines)
            defaultNote = nil
            return
        }
        defaultError = nil
        defaultTemplate = e.template_default.template.isEmpty ? nil : e.template_default.template
        defaultProject = project
        if let verb {
            defaultNote = verb == "cleared"
                ? "\(project) no longer has a default template."
                : "\(e.template_default.template) is now the default for \(project)."
        }
    }

    // MARK: helpers

    private static func message(_ r: CommandemExec.Result) -> String {
        let t = r.combined.trimmingCharacters(in: .whitespacesAndNewlines)
        return t.isEmpty ? "commandem exited with code \(r.exitCode)." : String(t.prefix(600))
    }

    nonisolated static func writeTempFile(_ text: String) -> String? {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("commandem-bots", isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true,
                                                 attributes: [.posixPermissions: 0o700])
        let url = dir.appendingPathComponent(UUID().uuidString + ".toml")
        guard FileManager.default.createFile(atPath: url.path, contents: Data(text.utf8),
                                             attributes: [.posixPermissions: 0o600]) else { return nil }
        return url.path
    }
}
