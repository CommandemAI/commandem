import Foundation

// Agent profiles: the model behind the Profiles part of the Bots section and
// every avatar. The Go verb (`commandem profile ls --json`) owns names, tags,
// ring and record; this file decodes and holds them. Search and filters run in
// Go (`profile ls <query>`), so a query means the same here as in the CLI.

struct AgentProfileRow: Decodable, Equatable, Identifiable {
    struct Picture: Decodable, Equatable {
        var kind: String
        var seed: String?
        var path: String?
    }
    struct Tags: Decodable, Equatable {
        var agent: String?
        var role: String?
        var model: String?
        var squadron: String?
        var loadout: String?
        var account: String?
        var workbench: String?

        /// The compact line shown under a name: agent, role, model, squadron, Loadout.
        var line: String {
            [agent, role, model, squadron, loadout].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " \u{00B7} ")
        }

        /// Every set tag as (label, value), for hover and the profile page.
        var full: [(label: String, value: String)] {
            [("Agent", agent), ("Role", role), ("Model", model), ("Squadron", squadron),
             ("Loadout", loadout), ("Account", account), ("Workbench", workbench)]
                .compactMap { l, v in (v ?? "").isEmpty ? nil : (l, v!) }
        }

        /// The query that filters to this tag (key:value), for tag chips.
        static func query(label: String, value: String) -> String {
            "\(label.lowercased()):\(value.contains(" ") ? String(value.split(separator: " ")[0]) : value)"
        }
    }
    struct Record: Decodable, Equatable {
        var squadrons: Int
        var tasks_done: Int
        var tasks_failed: Int
        var checks_reported: Int
        var missions: [String]?
        var evidence: [String]?
    }
    var id: String
    var name: String
    var picture: Picture
    var tags: Tags
    var tag_line: String?
    var ring: String
    var squadron_id: String?
    var project: String?
    var record: Record

    var ringState: AgentRing { AgentRing(rawValue: ring) ?? .idle }
    /// The hover text: the full tag set, one per line, under the stable id.
    var hoverText: String {
        ([name + " (" + id + ")"] + tags.full.map { "\($0.label): \($0.value)" }).joined(separator: "\n")
    }
}

/// Status ring of an avatar. The raw values are the verb's `ring` vocabulary.
enum AgentRing: String, CaseIterable {
    case busy, waiting, failed, idle
}

@MainActor
final class AgentProfilesModel: ObservableObject {
    @Published private(set) var rows: [AgentProfileRow] = []
    @Published private(set) var error: String?
    @Published var query = ""
    @Published var selectedID: String?
    /// Inline rename in progress: the id being edited and its text.
    @Published var renamingID: String?
    @Published var renameText = ""
    @Published private(set) var renameError: String?
    @Published private(set) var loading = false

    private let run: SquadronCLIRunner
    private var loadToken = 0
    private var fixed = false

    init(run: @escaping SquadronCLIRunner) { self.run = run }

    /// Snapshot harness only.
    func preloadForSnapshot(rows: [AgentProfileRow], selectedID: String? = nil, query: String = "") {
        fixed = true
        self.rows = rows
        self.selectedID = selectedID
        self.query = query
    }

    var selected: AgentProfileRow? { rows.first { $0.id == selectedID } }

    func load() async {
        if fixed { return }
        loadToken += 1
        let token = loadToken
        loading = true
        defer { if token == loadToken { loading = false } }
        var args = ["profile", "ls", "--json"]
        let words = query.split(separator: " ").map(String.init)
        args += words
        let r = await run(args)
        guard token == loadToken else { return }
        struct Envelope: Decodable { var profiles: [AgentProfileRow] }
        guard r.ok, let e = try? JSONDecoder().decode(Envelope.self, from: Data(r.output.utf8)) else {
            error = r.ok ? "The agent list could not be read." : Self.message(r)
            return
        }
        error = nil
        rows = e.profiles
        AgentProfileDirectory.shared.update(e.profiles)
        if let s = selectedID, !rows.contains(where: { $0.id == s }) { selectedID = nil }
    }

    /// A tag chip was tapped: filter the list to that tag.
    func filter(by tagQuery: String) async {
        query = tagQuery
        await load()
    }

    func beginRename(_ row: AgentProfileRow) {
        renamingID = row.id
        renameText = row.name
        renameError = nil
    }

    func cancelRename() {
        renamingID = nil
        renameError = nil
    }

    /// One click, one verb call; the verb refuses blanks and duplicates and its
    /// words are shown as they come.
    func commitRename() async {
        guard let id = renamingID else { return }
        let r = await run(["profile", "rename", id, renameText.trimmingCharacters(in: .whitespacesAndNewlines), "--json"])
        if r.ok {
            renamingID = nil
            renameError = nil
            await load()
        } else {
            renameError = Self.message(r)
        }
    }

    private static func message(_ r: CommandemExec.Result) -> String {
        let t = r.combined.trimmingCharacters(in: .whitespacesAndNewlines)
        return t.isEmpty ? "commandem exited with code \(r.exitCode)." : String(t.prefix(600))
    }
}

/// The last list the app read, keyed by stable id, so any surface can show an
/// agent's name and avatar without its own CLI call. Written when a list loads;
/// read on the main actor; a missing id falls back to the id itself.
@MainActor
final class AgentProfileDirectory: ObservableObject {
    static let shared = AgentProfileDirectory()
    @Published private(set) var byID: [String: AgentProfileRow] = [:]

    func update(_ rows: [AgentProfileRow]) {
        var m: [String: AgentProfileRow] = [:]
        for r in rows { m[r.id] = r }
        if m != byID { byID = m }
    }

    func name(for id: String) -> String { byID[id]?.name ?? id }
    func row(for id: String) -> AgentProfileRow? { byID[id] }
}
