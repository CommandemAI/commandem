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
    /// squadron_member or chat_lane (additive; nil from an older binary).
    var kind: String? = nil
    /// A chat lane's durable tab key; tabs match on (project, preference_key).
    var preference_key: String? = nil
    /// A chat lane's current address, for matching a Bridge lane at read time.
    var address: String? = nil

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

    @Published private(set) var imageProvider: AgentImageProviderSetting?
    @Published var providerReference = ""
    @Published var providerCommand = ""
    @Published private(set) var providerError: String?

    private let run: SquadronCLIRunner
    /// Runs `profile generate`, which waits on a provider and needs a longer limit.
    private let generateRun: SquadronCLIRunner
    private var loadToken = 0
    private var fixed = false

    init(run: @escaping SquadronCLIRunner, generateRun: SquadronCLIRunner? = nil) {
        self.run = run
        self.generateRun = generateRun ?? run
    }

    /// The sheet's model for one agent; its runner is the long-limit one.
    func makePictureGenerator(for row: AgentProfileRow) -> AgentPictureGeneratorModel {
        let plain = run, long = generateRun
        return AgentPictureGeneratorModel(agentID: row.id, previous: row.picture,
                                          run: { args in args.contains("generate") ? await long(args) : await plain(args) })
    }

    /// Snapshot harness only.
    func preloadImageProviderForSnapshot(_ s: AgentImageProviderSetting) {
        fixed = true
        imageProvider = s
        providerReference = s.credential_ref ?? ""
        providerCommand = s.command ?? ""
    }

    func loadImageProvider() async {
        if fixed { return }
        applyProvider(await run(["profile", "image-provider", "--json"]))
    }

    func setImageProvider(_ provider: String) async {
        applyProvider(await run(["profile", "image-provider", provider, "--json"]))
    }

    func saveProviderReference() async {
        applyProvider(await run(["profile", "image-provider", "--credential-ref", providerReference.trimmingCharacters(in: .whitespaces), "--json"]))
    }

    func saveProviderCommand() async {
        applyProvider(await run(["profile", "image-provider", "--command", providerCommand.trimmingCharacters(in: .whitespaces), "--json"]))
    }

    private func applyProvider(_ r: CommandemExec.Result) {
        struct Envelope: Decodable { var image_provider: AgentImageProviderSetting }
        guard r.ok, let e = try? JSONDecoder().decode(Envelope.self, from: Data(r.output.utf8)) else {
            providerError = Self.message(r)
            return
        }
        providerError = nil
        imageProvider = e.image_provider
        providerReference = e.image_provider.credential_ref ?? ""
        providerCommand = e.image_provider.command ?? ""
    }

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
        // The query filters real agents; the fixed Admiral shows only when it matches or there is no query.
        rows = (words.isEmpty || "admiral orchestrator".contains(words.joined(separator: " ").lowercased()))
            ? AdmiralProfile.listed(e.profiles) : e.profiles
        AgentProfileDirectory.shared.update(e.profiles)
        if let s = selectedID, !rows.contains(where: { $0.id == s }) { selectedID = nil }
    }

    /// A tag chip was tapped: filter the list to that tag.
    func filter(by tagQuery: String) async {
        query = tagQuery
        await load()
    }

    func beginRename(_ row: AgentProfileRow) {
        guard !AdmiralProfile.isAdmiral(row.id) else { return }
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
        guard let id = renamingID, !AdmiralProfile.isAdmiral(id) else { return }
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
    private(set) var index = AgentNameIndex.empty

    func update(_ rows: [AgentProfileRow]) {
        var m: [String: AgentProfileRow] = [:]
        for r in rows { m[r.id] = r }
        if m != byID {
            byID = m
            index = AgentNameIndex(rows: rows)
        }
    }

    /// The profile of a chat tab, matched by project and durable tab key.
    func row(project: String, preferenceKey: String) -> AgentProfileRow? {
        index.tab(project: project, preferenceKey: preferenceKey)
    }

    func name(for id: String) -> String { byID[id]?.name ?? id }
    func row(for id: String) -> AgentProfileRow? { byID[id] }
}

/// Name lookups over one `profile ls --json` read. Pure and value-typed, so a
/// document or card builder takes it as input and an identical input rebuilds
/// nothing. The Go verb owns identity (ids, names, tags); this only matches a
/// surface's own facts (squadron member id, chat tab key, lane address) to a
/// row. A miss means the surface keeps its own caption.
struct AgentNameIndex: Equatable {
    static let empty = AgentNameIndex(rows: [])
    private let byID: [String: AgentProfileRow]
    private let byTab: [String: AgentProfileRow]
    private let byAddress: [String: AgentProfileRow]

    init(rows: [AgentProfileRow]) {
        var id: [String: AgentProfileRow] = [:], tab: [String: AgentProfileRow] = [:], addr: [String: AgentProfileRow] = [:]
        for r in rows {
            id[r.id] = r
            if let k = r.preference_key, !k.isEmpty { tab[Self.tabKey(r.project ?? "", k)] = r }
            if let a = r.address, !a.isEmpty { addr[a] = r }
        }
        byID = id; byTab = tab; byAddress = addr
    }

    private static func tabKey(_ project: String, _ key: String) -> String { project + "\u{0}" + key }

    func tab(project: String, preferenceKey: String) -> AgentProfileRow? { byTab[Self.tabKey(project, preferenceKey)] }

    /// A squadron member's profile (members are keyed by their stable id).
    func member(_ id: String) -> AgentProfileRow? {
        guard let r = byID[id], r.kind != "chat_lane" else { return nil }
        return r
    }

    func lane(address: String?) -> AgentProfileRow? { address.flatMap { byAddress[$0] } }

    /// "Skipper (claude-4)": the name with the stable handle after it, so the
    /// name never hides which lane it is.
    static func label(name: String, handle: String, limit: Int = 44) -> String {
        let text = name == handle || handle.isEmpty ? name : "\(name) (\(handle))"
        return text.count > limit ? String(text.prefix(limit - 1)) + "\u{2026}" : text
    }
}

/// Reads `profile ls --json` off the main actor. The Bridge calls this once per
/// refresh, never per row; the runner is injected so a test proves it.
enum AgentProfileLoader {
    static func load(run: @escaping SquadronCLIRunner) async -> [AgentProfileRow]? {
        let r = await run(["profile", "ls", "--json"])
        guard r.ok else { return nil }
        return await Task.detached(priority: .utility) {
            struct Envelope: Decodable { var profiles: [AgentProfileRow] }
            return (try? JSONDecoder().decode(Envelope.self, from: Data(r.output.utf8)))?.profiles
        }.value
    }

    static func load(commandemPath: String?) async -> [AgentProfileRow]? {
        await load(run: { args in await CommandemExec.capture(commandemPath: commandemPath, args, timeout: 20) })
    }
}
