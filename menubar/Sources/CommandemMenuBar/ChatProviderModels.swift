import Foundation
import SwiftUI

private struct ChatAgentNameKey: EnvironmentKey {
    static let defaultValue = "Assistant"
}

extension EnvironmentValues {
    var chatAgentName: String {
        get { self[ChatAgentNameKey.self] }
        set { self[ChatAgentNameKey.self] = newValue }
    }
}

/// Only accepted choice/effort changes publish; render and stream updates do not.
@MainActor final class ProviderModelCatalogRevision: ObservableObject {
    static let shared = ProviderModelCatalogRevision()
    @Published private(set) var value = 0
    func publish() { value &+= 1 }
    func restoreForTesting(_ revision: Int) { if value != revision { value = revision } }
}

/// Passive discovery availability changes only when an accepted refresh starts
/// or finishes. Settings observes this owner rather than a static Boolean;
/// failure and successful delivery both leave the same idle state.
@MainActor
final class LocalCatalogRefreshState: ObservableObject {
    static let shared = LocalCatalogRefreshState()
    @Published fileprivate(set) var isRefreshing = false
}

/// In-memory discovery, not an authentication or entitlement certificate.
/// Explicit account checks and all model selectors observe this one owner.
@MainActor
final class AntigravityCatalogState: ObservableObject {
    /// One state object per agent that reports a catalog through `model --agent <id> --json`
    /// (Antigravity: its `models` TSV; Gemini: the models its ACP session reports).
    let agent: String
    /// ACP presets (`model --agent opencode|copilot|cursor`) read their list from the agent's own
    /// ACP session, so they share Gemini's looser model-id shape and skip the `clis --catalog` lookup.
    private var acpPreset: ACPPresetAgents.Preset? { ACPPresetAgents.lookup(presetID: agent) }
    private var label: String { acpPreset?.shortName ?? (agent == "gemini" ? "Gemini" : "Antigravity") }
    private var slugPattern: String {
        agent == "gemini" || acpPreset != nil ? "^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$" : "^[a-z0-9][a-z0-9._:-]{0,127}$"
    }
    init(agent: String = "antigravity") { self.agent = agent }
    enum State: Equatable { case notChecked, available, empty, unrecognized, unavailable }
    typealias Runner = @MainActor (String?, [String]) async -> CommandemExec.Result
    static let shared = AntigravityCatalogState()
    static let gemini = AntigravityCatalogState(agent: "gemini")
    /// One state per ACP preset, keyed by the preset id the Go verb reports.
    static let acpPresets: [String: AntigravityCatalogState] = Dictionary(
        uniqueKeysWithValues: ACPPresetAgents.all.map { ($0.preset, AntigravityCatalogState(agent: $0.preset)) })
    static let defaultAccount = "default"
    private static let copilotNoModelList = "Copilot does not share its model list; type a model id"

    /// One account's last-good discovery. A named profile can have a different
    /// plan (and so a different model list) from the default account.
    private struct Entry {
        var models: [String] = []
        var labels: [String: String] = [:]
        var families: [AntigravityModelFamily] = []
        var catalogText = ""
        var state: State = .notChecked
        var isRefreshing = false
    }

    // The default account keeps its original published properties, so every
    // existing observer and test sees byte-for-byte the same behaviour.
    @Published private(set) var models: [String] = []
    @Published private(set) var labels: [String: String] = [:]
    @Published private(set) var families: [AntigravityModelFamily] = []
    @Published private(set) var catalogText = ""
    @Published private(set) var state: State = .notChecked
    @Published private(set) var isRefreshing = false
    /// Named profiles only. Removing a profile drops only its own entry.
    @Published private var named: [String: Entry] = [:]
    private var lastRefresh: [String: Date] = [:]
    /// One counter for every account, so a ticket issued for one account can
    /// never equal the current ticket of another.
    private var revision: UInt64 = 0
    private var currentTicket: [String: UInt64] = [:]

    private func key(_ account: String) -> String { account.isEmpty ? Self.defaultAccount : account }
    private func read(_ account: String) -> Entry {
        let account = key(account)
        if account == Self.defaultAccount {
            return Entry(models: models, labels: labels, families: families, catalogText: catalogText,
                         state: state, isRefreshing: isRefreshing)
        }
        return named[account] ?? Entry()
    }
    private func write(_ account: String, _ entry: Entry) {
        let account = key(account)
        if account == Self.defaultAccount {
            models = entry.models; labels = entry.labels; families = entry.families; catalogText = entry.catalogText
            state = entry.state; isRefreshing = entry.isRefreshing
        } else {
            named[account] = entry
        }
    }

    func models(for account: String) -> [String] { read(account).models }
    /// Base-name families with exact effort variants (`model_families`), when
    /// the CLI reports them; empty for older CLIs and other agents.
    func families(for account: String) -> [AntigravityModelFamily] { read(account).families }
    func labels(for account: String) -> [String: String] { read(account).labels }
    func catalogText(for account: String) -> String { read(account).catalogText }
    func state(for account: String) -> State { read(account).state }
    func isRefreshing(for account: String) -> Bool { read(account).isRefreshing }
    var knownAccounts: [String] {
        var result: [String] = []
        if !models.isEmpty { result.append(Self.defaultAccount) }
        for k in named.keys.sorted() where !(named[k]?.models.isEmpty ?? true) {
            result.append(k)
        }
        return result
    }

    var statusText: String { statusText(for: Self.defaultAccount) }

    func statusText(for account: String) -> String {
        let entry = read(account)
        if entry.isRefreshing { return "Refreshing \(label) models…" }
        if agent == "copilot", entry.state == .notChecked || entry.catalogText == Self.copilotNoModelList {
            return Self.copilotNoModelList
        }
        switch entry.state {
        case .notChecked: return "Refresh models to check \(label)’s available choices."
        case .available: return "\(label) returned \(entry.models.count) model choices."
        case .empty: return "\(label) returned no model choices. Check sign-in, then refresh."
        case .unrecognized: return "\(label)’s catalog format was not recognized." + (agent == "gemini" ? "" : " View it in Account & sign-in.")
        case .unavailable: return "Could not refresh models. Check sign-in, then try Refresh models."
        }
    }

    /// Forgetting a named profile drops only that profile's catalogue. A
    /// response still in flight for it can no longer be accepted.
    func forget(account: String) {
        let account = key(account)
        guard account != Self.defaultAccount else { return }
        named[account] = nil
        lastRefresh[account] = nil
        currentTicket[account] = nil
    }

#if DEBUG
    /// Synchronous fixture injection only. Production responses require a
    /// ticket captured before launching their account-bound subprocess.
    @discardableResult
    func accept(_ data: Data, account: String = "default") -> Bool {
        accept(data, ticket: beginObservation(account: account), account: account)
    }
#endif

    func beginObservation(account: String = "default") -> UInt64 {
        revision &+= 1
        currentTicket[key(account)] = revision
        return revision
    }

    func isCurrent(_ ticket: UInt64, account: String = "default") -> Bool {
        currentTicket[key(account)] == ticket
    }

    @discardableResult
    func accept(_ data: Data, ticket: UInt64, account: String = "default") -> Bool {
        guard isCurrent(ticket, account: account) else { return false }
        return apply(data, account: account)
    }

    @discardableResult
    func markUnavailable(ticket: UInt64? = nil, account: String = "default") -> Bool {
        let ticket = ticket ?? beginObservation(account: account)
        guard isCurrent(ticket, account: account) else { return false }
        clear(.unavailable, account: account)
        return true
    }

    func refresh(commandemPath: String?, account: String = "default", force: Bool = false,
                 runner: Runner? = nil) async {
        let account = key(account)
        guard !read(account).isRefreshing else { return }
        guard let commandemPath, !commandemPath.isEmpty else { markUnavailable(account: account); return }
        if !force, let last = lastRefresh[account], Date().timeIntervalSince(last) < 60 { return }
        var entry = read(account)
        entry.isRefreshing = true
        write(account, entry)
        defer {
            if account == Self.defaultAccount || named[account] != nil {
                var done = read(account)
                done.isRefreshing = false
                write(account, done)
            }
        }
        lastRefresh[account] = Date()
        let ticket = beginObservation(account: account)
        let capture: Runner = runner ?? { path, arguments in
            await CommandemExec.capture(commandemPath: path, arguments, timeout: 35)
        }
        var arguments: [String]
        if acpPreset != nil {
            // Presets are not in `clis --catalog` (that listing is frozen); the one fixed,
            // read-only discovery argv is validated by construction.
            arguments = ["model", "--agent", agent, "--json"]
            // Reading an ACP agent's list opens an agent session, so the Go verb caches it
            // for 12 hours. `force` is the owner's own "Refresh models" button (the only
            // callers that pass it); only that asks the agent again. Launch, tab open and
            // post-sign-in refreshes pass no force and are served from the cache.
            if force { arguments.append("--refresh") }
        } else {
            let declaration = await capture(commandemPath, ["clis", "--catalog", "--json"])
            guard isCurrent(ticket, account: account) else { return }
            guard !Task.isCancelled else { clear(.unavailable, account: account); return }
            guard declaration.ok,
                  let declared = AgentCatalogDiscovery.arguments(
                    from: Data(declaration.output.utf8), selectedID: agent) else {
                clear(.unavailable, account: account)
                return
            }
            arguments = declared
        }
        // The declared shape is validated first; a named profile then adds only
        // the flag the Go verb already accepts.
        if account != Self.defaultAccount { arguments += ["--account", account] }
        let result = await capture(commandemPath, arguments)
        guard isCurrent(ticket, account: account) else { return }
        guard !Task.isCancelled else { clear(.unavailable, account: account); return }
        guard result.ok else { clear(.unavailable, account: account); return }
        _ = apply(Data(result.output.utf8), account: account)
    }

    private func clear(_ value: State, account: String) {
        var entry = read(account)
        entry.models = []
        entry.labels = [:]
        entry.catalogText = ""
        entry.state = value
        write(account, entry)
    }

    private func apply(_ data: Data, account: String) -> Bool {
        struct Wire: Decodable {
            let agent: String
            let models: [String]?
            let model_labels: [String: String]?
            let catalog_status: String?
            let catalog_text: String
            let model_families: [AntigravityModelFamily]?
        }
        guard data.count <= 1_048_576,
              let wire = try? JSONDecoder().decode(Wire.self, from: data),
              wire.agent == agent else {
            clear(.unavailable, account: account)
            return false
        }
        var entry = read(account)
        // An older CLI exposes vendor text only. Keep it inspectable, but do
        // not guess selectors by parsing a table a second time in the shell.
        if wire.models == nil, wire.catalog_status == nil {
            entry.models = []
            entry.labels = [:]
            entry.catalogText = wire.catalog_text
            entry.state = .unrecognized
            write(account, entry)
            return true
        }
        guard let freshModels = wire.models, freshModels.count <= 256,
              Set(freshModels).count == freshModels.count,
              freshModels.allSatisfy({ $0.range(of: slugPattern, options: .regularExpression) != nil
                  && !$0.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) }) }),
              (wire.model_labels ?? [:]).allSatisfy({ freshModels.contains($0.key)
                  && !$0.value.isEmpty && $0.value.utf8.count <= 256
                  && $0.value.trimmingCharacters(in: .whitespacesAndNewlines) == $0.value
                  && !$0.value.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) }) }) else {
            clear(.unavailable, account: account)
            return false
        }
        let next: State
        switch wire.catalog_status {
        case .some("available") where !freshModels.isEmpty: next = .available
        case .some("empty") where freshModels.isEmpty: next = .empty
        case .some("unrecognized") where freshModels.isEmpty: next = .unrecognized
        case .some("unavailable") where agent == "copilot" && freshModels.isEmpty
            && wire.catalog_text == Self.copilotNoModelList: next = .unavailable
        default:
            clear(.unavailable, account: account)
            return false
        }
        var freshLabels: [String: String] = [:]
        for model in freshModels { freshLabels[model] = wire.model_labels?[model] }
        entry.models = freshModels
        entry.labels = freshLabels
        // Families are only trusted when every variant is an offered model.
        let families = (wire.model_families ?? []).filter { f in
            !f.id.isEmpty && !f.variants.isEmpty && f.variants.values.allSatisfy { freshModels.contains($0) }
        }
        entry.families = families.count <= 256 ? families : []
        // The picker lists base ids; give each its family label ("Claude
        // Opus 5.5") without disturbing the exact selectors' own labels.
        for family in entry.families where entry.labels[family.id] == nil && !family.label.isEmpty {
            entry.labels[family.id] = family.label
        }
        entry.catalogText = wire.catalog_text
        entry.state = next
        write(account, entry)
        return true
    }
}

/// Codex owns model availability. Read its local discovery cache instead of
/// shipping a second catalog that drifts from the signed-in account.
enum ChatProviderModels {
    struct LocalEvidence: Decodable, Equatable {
        let model: String
        let tier: String
        let tierSource: String
        let gradeClass: String?
        let gradeScore: Int?
        let gradeTotal: Int?
        let conformance: String
        let use: String
        // Additive (2026-10-13, owner request: size/fit visible wherever a
        // local model is listed): parsed from the model NAME + this
        // machine's RAM, the same fields `model --json` ships for the Local
        // models pane. A custom decoder (below) defaults every one of these
        // so an OLDER CLI's response -- missing these keys entirely --
        // still decodes instead of failing the whole catalog.
        var isDefault = false
        var paramB: Int?
        var quant: String?
        var ramFit = ""
        var note = ""
        var estWeightsGB: Double?

        enum CodingKeys: String, CodingKey {
            case model, tier, conformance, use
            case tierSource = "tier_source"
            case gradeClass = "grade_class"
            case gradeScore = "grade_score"
            case gradeTotal = "grade_total"
            case isDefault = "is_default"
            case paramB = "param_b"
            case quant
            case ramFit = "ram_fit"
            case note
            case estWeightsGB = "est_weights_gb"
        }

        init(from decoder: Decoder) throws {
            let values = try decoder.container(keyedBy: CodingKeys.self)
            model = try values.decode(String.self, forKey: .model)
            tier = try values.decode(String.self, forKey: .tier)
            tierSource = try values.decode(String.self, forKey: .tierSource)
            gradeClass = try values.decodeIfPresent(String.self, forKey: .gradeClass)
            gradeScore = try values.decodeIfPresent(Int.self, forKey: .gradeScore)
            gradeTotal = try values.decodeIfPresent(Int.self, forKey: .gradeTotal)
            conformance = try values.decode(String.self, forKey: .conformance)
            use = try values.decode(String.self, forKey: .use)
            isDefault = try values.decodeIfPresent(Bool.self, forKey: .isDefault) ?? false
            paramB = try values.decodeIfPresent(Int.self, forKey: .paramB)
            quant = try values.decodeIfPresent(String.self, forKey: .quant)
            ramFit = try values.decodeIfPresent(String.self, forKey: .ramFit) ?? ""
            note = try values.decodeIfPresent(String.self, forKey: .note) ?? ""
            estWeightsGB = try values.decodeIfPresent(Double.self, forKey: .estWeightsGB)
        }

        /// Memberwise, for Snapshot fixtures and tests that build evidence
        /// directly instead of decoding JSON.
        init(model: String, tier: String, tierSource: String, gradeClass: String? = nil,
             gradeScore: Int? = nil, gradeTotal: Int? = nil, conformance: String, use: String,
             isDefault: Bool = false, paramB: Int? = nil, quant: String? = nil,
             ramFit: String = "", note: String = "", estWeightsGB: Double? = nil) {
            self.model = model
            self.tier = tier
            self.tierSource = tierSource
            self.gradeClass = gradeClass
            self.gradeScore = gradeScore
            self.gradeTotal = gradeTotal
            self.conformance = conformance
            self.use = use
            self.isDefault = isDefault
            self.paramB = paramB
            self.quant = quant
            self.ramFit = ramFit
            self.note = note
            self.estWeightsGB = estWeightsGB
        }

        var badge: String {
            let tierLabel = tier.prefix(1).uppercased() + tier.dropFirst()
            switch use {
            case "tools": return "\(tierLabel) · tools verified"
            case "chat_only": return "\(tierLabel) · chat only"
            default: return "\(tierLabel) inferred · not graded"
            }
        }

        /// The configured server may be remote. Name-derived estimates never
        /// disable model selection or certify the server's memory.
        var estimateAdvisory: String? { estWeightsGB == nil ? nil : "Name-based estimate; server memory and billing are unverified." }

        /// A short size/quant caption for a row that has room for one, e.g.
        /// "32B · q4_K_M". "" when the name carried neither.
        var sizeCaption: String {
            var parts: [String] = []
            if let paramB { parts.append("\(paramB)B") }
            if let quant, !quant.isEmpty { parts.append(quant) }
            return parts.joined(separator: " · ")
        }
    }

    struct LocalCatalog: Decodable, Equatable {
        let server: String?
        let state: String
        let models: [String]
        let evidence: [LocalEvidence]

        var statusText: String {
            switch state {
            case "ready": return "Server reachable · \(models.count) downloaded model\(models.count == 1 ? "" : "s")"
            case "no_models": return "Server reachable, but it has no downloaded models."
            default: return "Local model server is unreachable. Start it, then refresh."
            }
        }
    }

    struct Catalog: Decodable {
        struct Model: Decodable {
            let slug: String
            let visibility: String?
            struct Reasoning: Decodable { let effort: String }
            let supported_reasoning_levels: [Reasoning]?
        }
        let models: [Model]
    }

    static func decode(_ data: Data) -> [String] {
        guard let catalog = try? JSONDecoder().decode(Catalog.self, from: data) else { return [] }
        var seen = Set<String>()
        return catalog.models.filter {
            $0.visibility != "hide" && !$0.slug.isEmpty && seen.insert($0.slug).inserted
        }.map(\.slug)
    }

    // Seeded synchronously from the local cache at launch (cheap, keeps the
    // first paint populated), then REFRESHED through the Go contract
    // (`commandem model --agent codex --json`, phase 395.4) whenever the
    // provider picker shows codex -- so the list is no longer frozen at
    // whatever the file held at process start (provider-audit finding 7),
    // and every client shares the CLI's catalog read. Main-actor: readers
    // are SwiftUI bodies; never perform file IO at token-render rate.
    private static let inheritedCodexModels: [String] = {
        let home = ProcessInfo.processInfo.environment["CODEX_HOME"].map { URL(fileURLWithPath: $0) }
            ?? FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".codex")
        guard let data = try? Data(contentsOf: home.appendingPathComponent("models_cache.json")) else { return [] }
        return decode(data)
    }()

    static func decodeEfforts(_ data: Data) -> [String: [String]] {
        guard let catalog = try? JSONDecoder().decode(Catalog.self, from: data) else { return [:] }
        var result: [String: [String]] = [:]
        for model in catalog.models where model.visibility != "hide" && !model.slug.isEmpty {
            result[model.slug] = model.supported_reasoning_levels?.map(\.effort).filter { !$0.isEmpty }
        }
        return result
    }
    private static let inheritedCodexEfforts: [String: [String]] = {
        let home = ProcessInfo.processInfo.environment["CODEX_HOME"].map { URL(fileURLWithPath: $0) }
            ?? FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".codex")
        guard let data = try? Data(contentsOf: home.appendingPathComponent("models_cache.json")) else { return [:] }
        return decodeEfforts(data)
    }()
    @MainActor private static var codexCatalogs: [String: [String]] = [:]
    @MainActor private static var codexEffortCatalogs: [String: [String: [String]]] = [:]
    @MainActor private static var codexGeneration: UInt64 = 0

    struct CodexFixtureState: Equatable {
        fileprivate var catalogs: [String: [String]]
        fileprivate var efforts: [String: [String: [String]]]
        fileprivate var lastRefresh: [String: Date]
        fileprivate var refreshing: Set<String>
        fileprivate var revision: Int
    }
    @MainActor static func snapshotCodexForTesting() -> CodexFixtureState {
        .init(catalogs: codexCatalogs, efforts: codexEffortCatalogs,
              lastRefresh: lastCodexRefresh, refreshing: codexRefreshInFlight,
              revision: ProviderModelCatalogRevision.shared.value)
    }
    @MainActor static func resetCodexForTesting() {
        codexGeneration &+= 1
        codexCatalogs = [:]; codexEffortCatalogs = [:]; lastCodexRefresh = [:]; codexRefreshInFlight = []
        ProviderModelCatalogRevision.shared.restoreForTesting(0)
    }
    @MainActor static func restoreCodexForTesting(_ state: CodexFixtureState) {
        codexGeneration &+= 1
        codexCatalogs = state.catalogs; codexEffortCatalogs = state.efforts
        lastCodexRefresh = state.lastRefresh; codexRefreshInFlight = state.refreshing
        ProviderModelCatalogRevision.shared.restoreForTesting(state.revision)
    }

    // MARK: Grok Build
    // Read-only discovery through `commandem model --agent grok --json`. The
    // list is whatever the installed Grok CLI reports; a missing, signed-out
    // or unreadable CLI is the explicit "unknown" state with its reason, and
    // no model is ever invented. Absent from the dictionary = never asked.
    struct GrokCatalog: Equatable {
        var models: [String]
        var defaultModel: String?
        var reason: String?
        var isKnown: Bool { reason == nil }
    }
    @MainActor private static var grokCatalogs: [String: GrokCatalog] = [:]
    @MainActor private static var grokRefreshInFlight: Set<String> = []
    @MainActor private static var lastGrokRefresh: [String: Date] = [:]

    static func decodeGrokWire(_ data: Data) -> GrokCatalog? {
        struct Wire: Decodable { let agent: String; let state: String; let models: [String]
                                 let `default`: String?; let reason: String? }
        guard let wire = try? JSONDecoder().decode(Wire.self, from: data), wire.agent == "grok" else { return nil }
        if wire.state == "ready", !wire.models.isEmpty {
            return GrokCatalog(models: wire.models, defaultModel: wire.default, reason: nil)
        }
        return GrokCatalog(models: [], defaultModel: nil,
                           reason: (wire.reason?.isEmpty == false ? wire.reason! : "Grok did not report a model list"))
    }
    @MainActor @discardableResult
    static func acceptGrokCatalog(_ data: Data, account: String = "default") -> Bool {
        guard let fresh = decodeGrokWire(data) else { return false }
        let changed = grokCatalogs[account] != fresh
        grokCatalogs[account] = fresh
        if changed { ProviderModelCatalogRevision.shared.publish() }
        return true
    }
    @MainActor static func grokModels(for account: String = "default") -> [String] {
        grokCatalogs[account]?.models ?? []
    }
    /// One honest line for the picker: nil when the list is known.
    @MainActor static func grokStatusText(for account: String = "default") -> String? {
        guard let catalog = grokCatalogs[account] else { return "Grok's model list has not been read yet." }
        guard let reason = catalog.reason else { return nil }
        return "Model list unknown: \(reason). Grok's default model is used."
    }
    @MainActor static func refreshGrok(commandemPath: String?, account: String = "default",
                                       force: Bool = false) async {
        guard let commandemPath, !grokRefreshInFlight.contains(account) else { return }
        if !force, grokCatalogs[account]?.isKnown == true, let last = lastGrokRefresh[account],
           Date().timeIntervalSince(last) < 60 { return }
        grokRefreshInFlight.insert(account)
        defer { grokRefreshInFlight.remove(account) }
        lastGrokRefresh[account] = Date()
        var args = ["model", "--agent", "grok", "--json"]
        if account != "default", !account.isEmpty { args += ["--account", account] }
        let result = await CommandemExec.capture(commandemPath: commandemPath, args)
        guard result.ok else { return }
        acceptGrokCatalog(Data(result.output.utf8), account: account)
    }
    @MainActor static func resetGrokForTesting() {
        grokCatalogs = [:]; grokRefreshInFlight = []; lastGrokRefresh = [:]
    }

    @MainActor static func codexModels(for account: String = "default") -> [String] {
        codexCatalogs[account] ?? []
    }

    @MainActor static func efforts(for agent: String, model: String,
                                   account: String = "default") -> [String] {
        guard agent == "codex" else { return ChatEffortPrefs.all(for: agent) }
        let catalog = codexEffortCatalogs[account] ?? [:]
        guard let values = catalog[model], !values.isEmpty else {
            let common = catalog.values.reduce(Set(ChatEffortPrefs.codexAll)) { $0.intersection($1) }
            return ["default"] + ChatEffortPrefs.codexAll.filter { $0 != "default" && common.contains($0) }
        }
        return ["default"] + values
    }

    /// The CLI wire shape ({"agent","models","fetched_at"}); pure for tests.
    static func decodeWire(_ data: Data) -> [String]? {
        struct Wire: Decodable { let models: [String] }
        return (try? JSONDecoder().decode(Wire.self, from: data))?.models
    }

    static func decodeLocalWire(_ data: Data) -> LocalCatalog? {
        try? JSONDecoder().decode(LocalCatalog.self, from: data)
    }

    /// The LOCAL server's live catalog (phase 412). Nothing to seed from disk
    /// -- the server is the source of truth and refreshLocal fills it when
    /// the picker shows the agent.
    @MainActor private(set) static var localModels: [String] = []
    @MainActor private(set) static var localCatalog = LocalCatalog(
        server: nil, state: "unreachable", models: [], evidence: [])

    @MainActor static func localEvidence(for model: String) -> LocalEvidence? {
        localCatalog.evidence.first { $0.model == model }
    }

    /// Snapshot mode is a supported release-build path, so its in-memory
    /// fixture seam must compile in both debug and optimized configurations.
    /// The caller is the explicit Snapshot renderer; no user preference or
    /// credential state is changed.
    @MainActor static func installLocalCatalogFixture(_ catalog: LocalCatalog) {
        acceptLocalCatalog(catalog)
    }

    @MainActor private static func acceptLocalCatalog(_ catalog: LocalCatalog) {
        let changed = localCatalog != catalog
        localCatalog = catalog
        localModels = catalog.models
        LocalModelTabCache.shared.replace(catalog)
        if changed {
            ChatTabCaptionRevision.shared.generation &+= 1
            MentionDirectory.shared.refreshCaptions()
        }
    }

    @MainActor private static var lastCodexRefresh: [String: Date] = [:]
    @MainActor private static var codexRefreshInFlight: Set<String> = []
    @MainActor private static var lastLocalRefresh: Date?
    @MainActor private static var localRefreshInFlight: Bool {
        get { LocalCatalogRefreshState.shared.isRefreshing }
        set { LocalCatalogRefreshState.shared.isRefreshing = newValue }
    }
    @MainActor static var isRefreshingLocalCatalog: Bool { localRefreshInFlight }

    /// The local twin of refreshCodex, through the same Go contract
    /// (`model --agent local --json`). Same discipline: one in flight, one
    /// per minute, a failed shell keeps the current list.
    @MainActor static func refreshLocal(commandemPath: String?, force: Bool = false) async {
        guard let commandemPath, !localRefreshInFlight else { return }
        if !force, let last = lastLocalRefresh, Date().timeIntervalSince(last) < 60 { return }
        localRefreshInFlight = true
        defer { localRefreshInFlight = false }
        lastLocalRefresh = Date()
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                 ["model", "--agent", "local", "--json"])
        guard result.ok, let fresh = decodeLocalWire(Data(result.output.utf8)) else { return }
        // Empty is meaningful: clear a stale picker when the server disappears
        // or has no downloaded models instead of implying yesterday's catalog
        // is still runnable.
        acceptLocalCatalog(fresh)
    }

    /// Refresh the codex catalog through the Go-owned contract. At most one
    /// in flight; at most one per minute (the vendor cache itself changes
    /// rarely -- this exists so a list fetched after launch is SEEN without
    /// an app restart, not to poll). A failed shell keeps the current list.
    @MainActor static func refreshCodex(commandemPath: String?, account: String = "default",
                                        force: Bool = false) async {
        guard let commandemPath, !codexRefreshInFlight.contains(account) else { return }
        if !force, !codexModels(for: account).isEmpty, let last = lastCodexRefresh[account],
           Date().timeIntervalSince(last) < 60 { return }
        let generation = codexGeneration
        codexRefreshInFlight.insert(account)
        defer { if generation == codexGeneration { codexRefreshInFlight.remove(account) } }
        lastCodexRefresh[account] = Date()
        var args = ["model", "--agent", "codex", "--json"]
        if account != "default", !account.isEmpty { args += ["--account", account] }
        let result = await CommandemExec.capture(commandemPath: commandemPath, args)
        struct Wire: Decodable { let agent: String; let account: String?; let efforts: [String: [String]]? }
        guard generation == codexGeneration else { return }
        guard result.ok, let wire = try? JSONDecoder().decode(Wire.self, from: Data(result.output.utf8)),
              wire.agent == "codex", wire.account == nil || wire.account == account,
              let fresh = decodeWire(Data(result.output.utf8)), !fresh.isEmpty else { return }
        let efforts = wire.efforts ?? [:]
        let changed = codexCatalogs[account] != fresh || codexEffortCatalogs[account] != efforts
        codexEffortCatalogs[account] = efforts
        codexCatalogs[account] = fresh
        if changed { ProviderModelCatalogRevision.shared.publish() }
    }

    /// Launch, composer and the legacy picker use one off-render refresh path.
    @MainActor static func refreshCatalogue(agent: String, account: String = "default",
                                            commandemPath: String?, force: Bool = false) async {
        switch agent {
        case "claude": await ClaudeModelCatalog.shared.refresh(commandemPath: commandemPath, account: account, force: force)
        case "codex": await refreshCodex(commandemPath: commandemPath, account: account, force: force)
        case "local": await refreshLocal(commandemPath: commandemPath)
        case "antigravity": await refreshAntigravity(commandemPath: commandemPath, account: account, force: force)
        case "gemini": await refreshGemini(commandemPath: commandemPath, account: account, force: force)
        case _ where ACPPresetAgents.isPreset(agent):
            await discoveredCatalog(for: agent)?.refresh(commandemPath: commandemPath, account: account, force: force)
        case "grok": await refreshGrok(commandemPath: commandemPath, account: account, force: force)
        default: break
        }
    }

    @MainActor static var antigravityCatalog: AntigravityCatalogState { .shared }
    @MainActor static var geminiCatalog: AntigravityCatalogState { .gemini }
    /// The discovered-catalog owner for an agent that reports one; nil for every other agent.
    @MainActor static func discoveredCatalog(for agent: String) -> AntigravityCatalogState? {
        switch agent {
        case "antigravity": return antigravityCatalog
        case "gemini": return geminiCatalog
        default:
            guard let preset = ACPPresetAgents.lookup(agent) else { return nil }
            return AntigravityCatalogState.acpPresets[preset.preset]
        }
    }
    @MainActor static func refreshGemini(commandemPath: String?, account: String = "default", force: Bool = false,
                                         runner: AntigravityCatalogState.Runner? = nil) async {
        await geminiCatalog.refresh(commandemPath: commandemPath, account: account, force: force, runner: runner)
    }

    @MainActor @discardableResult
    static func acceptAntigravityCatalog(_ data: Data, ticket: UInt64,
                                         account: String = "default") -> Bool {
        antigravityCatalog.accept(data, ticket: ticket, account: account)
    }

#if DEBUG
    /// Only synchronous fixtures may inject a response without launching a CLI.
    @MainActor @discardableResult
    static func acceptAntigravityCatalog(_ data: Data, account: String = "default") -> Bool {
        antigravityCatalog.accept(data, account: account)
    }
#endif

    @MainActor @discardableResult
    static func markAntigravityCatalogUnavailable(ticket: UInt64? = nil,
                                                  account: String = "default") -> Bool {
        antigravityCatalog.markUnavailable(ticket: ticket, account: account)
    }

    @MainActor static func beginAntigravityCatalogObservation(account: String = "default") -> UInt64 {
        antigravityCatalog.beginObservation(account: account)
    }

    @MainActor static func isCurrentAntigravityCatalogObservation(_ ticket: UInt64,
                                                                  account: String = "default") -> Bool {
        antigravityCatalog.isCurrent(ticket, account: account)
    }

    @MainActor static func refreshAntigravity(commandemPath: String?, account: String = "default",
                                             force: Bool = false,
                                             runner: AntigravityCatalogState.Runner? = nil) async {
        await antigravityCatalog.refresh(commandemPath: commandemPath, account: account,
                                         force: force, runner: runner)
    }

    @MainActor
    static func baseModels(for agent: String, account: String = "default") -> [String] {
        if let profile = AgentModelPreferences.apiProfile(agent: agent) {
            return ["default"] + profile.models
        }
        switch agent {
        case "claude": return ClaudeModelCatalog.choices(account: account)
        case "codex": return ["default"] + codexModels(for: account)
        case "local": return ["default"] + localModels
        case "antigravity":
            // Owner decision 2026-12-06: base names only; the effort control
            // picks the exact variant per turn (AntigravityTurnModel).
            let families = antigravityCatalog.families(for: account)
            return ["default"] + (families.isEmpty ? antigravityCatalog.models(for: account) : families.map(\.id))
        case "gemini": return ["default"] + geminiCatalog.models(for: account)
        case "grok": return ["default"] + grokModels(for: account)
        case _ where ACPPresetAgents.isPreset(agent):
            return ["default"] + (discoveredCatalog(for: agent)?.models(for: account) ?? [])
        default: return ["default"]
        }
    }

    @MainActor
    static func models(for agent: String, selected: String = "default",
                       preferencesRaw: String? = nil, includeHidden: Bool = false,
                       account: String = "default") -> [String] {
        let base = AgentModelPreferences.apiProfile(agent: agent, raw: preferencesRaw)
            .map { ["default"] + $0.models }
            ?? baseModels(for: agent, account: account)
        let presented = AgentModelPreferences.models(agent: agent, base: base,
                                     selected: selected, raw: preferencesRaw,
                                     includeHidden: includeHidden)
        guard agent == "claude" else { return presented }
        return ClaudeModelCatalog.builtInChoices + presented.filter { !ClaudeModelCatalog.builtInChoices.contains($0) }
    }

    static func label(_ model: String, agent: String, preferencesRaw: String? = nil,
                      discoveredLabel: String? = nil, account: String = "default") -> String {
        let fallback: String
        if agent == "claude" { fallback = ChatModelPrefs.label(model, account: account) }
        else if agent == "antigravity" || agent == "gemini" || ACPPresetAgents.isPreset(agent), model != "default", let discoveredLabel { fallback = discoveredLabel }
        else if agent.hasPrefix("api:"), model == "default" { fallback = "Profile default" }
        else if agent == "acp:copilot", model == "default" { fallback = "Auto" }
        else if agent == "grok", model == "default" { fallback = "Grok's default" }
        else { fallback = model == "default" ? "\(ChatAgentPrefs.label(agent))'s default" : model }
        return AgentModelPreferences.label(model: model, agent: agent,
                                           fallback: fallback, raw: preferencesRaw)
    }

    struct CrossAccountModel: Equatable {
        let model: String
        let account: String
        let label: String
        var menuTitle: String { "\(label) · on \(account)" }
    }

    @MainActor
    static func knownAccounts(for agent: String) -> [String] {
        var out: [String] = []
        func add(_ name: String) {
            let key = name.isEmpty ? "default" : name
            if !out.contains(key) { out.append(key) }
        }
        for acct in AgentAccountProfiles.accounts(for: agent) { add(acct.name) }
        switch agent {
        case "claude":
            for acct in ClaudeModelCatalog.knownAccounts() { add(acct) }
        case "codex":
            for acct in codexCatalogs.keys.sorted() where !(codexCatalogs[acct]?.isEmpty ?? true) { add(acct) }
        case "grok":
            for acct in grokCatalogs.keys.sorted() where !(grokCatalogs[acct]?.models.isEmpty ?? true) { add(acct) }
        default:
            if let catalog = discoveredCatalog(for: agent) {
                for acct in catalog.knownAccounts { add(acct) }
            }
        }
        if out.isEmpty { out.append("default") }
        return out
    }

    @MainActor
    private static func explicitModels(for agent: String, account: String) -> [String] {
        switch agent {
        case "claude":
            return ClaudeModelCatalog.discoveredOrDeclared(account: account)
        case "codex":
            return codexModels(for: account)
        case "antigravity":
            return antigravityCatalog.models(for: account)
        case "gemini":
            return geminiCatalog.models(for: account)
        case "grok":
            return grokModels(for: account)
        case _ where ACPPresetAgents.isPreset(agent):
            return discoveredCatalog(for: agent)?.models(for: account) ?? []
        default:
            return []
        }
    }

    /// Whether `account`'s loaded catalog offers `model`. Nil when it cannot be
    /// judged (default, a built-in Claude alias, or no explicit catalog loaded),
    /// so an unknown is never reported as a refusal.
    @MainActor
    static func accountOffers(_ model: String, agent: String, account: String) -> Bool? {
        let want = model.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !want.isEmpty, want != "default", AgentAccountProfiles.supports(agent),
              !ClaudeModelCatalog.builtInChoices.contains(model) else { return nil }
        let acct = account.isEmpty ? "default" : account
        let candidates = explicitModels(for: agent, account: acct)
        guard !candidates.isEmpty else { return nil }
        if agent == "claude" { return ClaudeModelCatalog.explicitlyOffers(model, account: acct) }
        let labels = discoveredCatalog(for: agent)?.labels(for: acct) ?? [:]
        return candidates.contains { $0.lowercased() == want || labels[$0]?.lowercased() == want }
    }

    @MainActor
    static func crossAccountModels(for agent: String, account: String = "default",
                                   preferencesRaw: String? = nil) -> [CrossAccountModel] {
        guard AgentAccountProfiles.supports(agent) else { return [] }
        let currentAccount = account.isEmpty ? "default" : account
        let currentSet = Set((baseModels(for: agent, account: currentAccount)
            + explicitModels(for: agent, account: currentAccount)).map { $0.lowercased() })
        let hidden = Set((AgentModelPreferences.decode(preferencesRaw).providers[agent]?.hiddenModels ?? []).map { $0.lowercased() })
        var seen = currentSet
        var result: [CrossAccountModel] = []
        for other in knownAccounts(for: agent) where other != currentAccount {
            let candidates = explicitModels(for: agent, account: other)
            let discoveredLabels = discoveredCatalog(for: agent)?.labels(for: other)
                ?? (agent == "claude" ? ClaudeModelCatalog.labels(account: other) : [:])
            for m in candidates {
                let lower = m.lowercased()
                guard m != "default", !hidden.contains(lower), seen.insert(lower).inserted else { continue }
                let lbl = label(m, agent: agent, preferencesRaw: preferencesRaw,
                                discoveredLabel: discoveredLabels[m], account: other)
                result.append(CrossAccountModel(model: m, account: other, label: lbl))
            }
        }
        return result
    }

    @MainActor
    static func accountOffering(model: String, agent: String,
                                excludingAccount currentAccount: String? = nil) -> String? {
        guard AgentAccountProfiles.supports(agent) else { return nil }
        let excluded = currentAccount.map { $0.isEmpty ? "default" : $0 }
        let want = model.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !want.isEmpty, want != "default" else { return nil }
        for acct in knownAccounts(for: agent) where acct != excluded {
            if agent == "claude" {
                if ClaudeModelCatalog.explicitlyOffers(model, account: acct) { return acct }
                continue
            }
            let candidates = explicitModels(for: agent, account: acct)
            let labels = discoveredCatalog(for: agent)?.labels(for: acct) ?? [:]
            if candidates.contains(where: { $0.lowercased() == want || labels[$0]?.lowercased() == want }) {
                return acct
            }
        }
        return nil
    }

    static func humanizeModelSlug(_ slug: String) -> String {
        let trimmed = slug.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, trimmed == trimmed.lowercased(), trimmed.contains("-") else { return trimmed }
        var parts = trimmed.split(separator: "-").map(String.init)
        guard parts.count >= 2 else { return trimmed }
        let efforts: Set<String> = ["minimal", "low", "medium", "high", "xhigh", "max", "ultra"]
        var effortSuffix: String?
        if let last = parts.last, efforts.contains(last) {
            effortSuffix = last == "xhigh" ? "XHigh" : last.capitalized
            parts.removeLast()
        }
        var words: [String] = []
        var i = 0
        while i < parts.count {
            let p = parts[i]
            if p == "gpt", i + 1 < parts.count, parts[i + 1] == "oss" {
                words.append("GPT-OSS")
                i += 2
                continue
            }
            if p == "gpt" {
                words.append("GPT")
                i += 1
                continue
            }
            if p.allSatisfy(\.isNumber) {
                var nums = [p]
                while i + 1 < parts.count, parts[i + 1].allSatisfy(\.isNumber) {
                    i += 1
                    nums.append(parts[i])
                }
                words.append(nums.joined(separator: "."))
                i += 1
                continue
            }
            if p.count > 1, p.dropLast().allSatisfy(\.isNumber), p.last == "b" {
                words.append(p.uppercased())
                i += 1
                continue
            }
            words.append(p.prefix(1).uppercased() + p.dropFirst())
            i += 1
        }
        let base = words.joined(separator: " ")
        if let effortSuffix { return "\(base) (\(effortSuffix))" }
        return base
    }

#if DEBUG
    @MainActor
    static func acceptCodexCatalogForTesting(_ models: [String],
                                             efforts: [String: [String]] = [:],
                                             account: String = "default") {
        codexCatalogs[account] = models
        codexEffortCatalogs[account] = efforts
    }
#endif
}

/// Keep provider selection visible instead of hiding it in the slash menu.
///
/// `leading`/`trailing` fold the rest of the chat's per-conversation controls
/// (Loadout, privacy, Profile, workbench, live telemetry, session) into this
/// SAME row (owner, 2026-10-05: "why can't you consolidate that into this
/// row" -- the Agent/Model/Effort row already existed, so the standalone
/// header row above the transcript was redundant with it). Type-erased
/// (AnyView), not generic: a defaulted generic type parameter is not
/// supported Swift syntax, and every other call site (tests, off-screen
/// snapshots) wants the plain default with no inference burden.
struct ChatProviderPicker: View {
    @Binding var agent: String
    @Binding var model: String
    // For the codex catalog refresh through the Go contract; nil skips
    // (CommandemExec.capture refuses a nil path cleanly).
    var commandemPath: String? = nil
    var effort: Binding<String>? = nil
    var account: String = "default"
    var canHandoff = false
    var onHandoff: ((String) -> Void)? = nil
    var onOpenSettings: (() -> Void)? = nil
    var leading: () -> AnyView = { AnyView(EmptyView()) }
    var trailing: () -> AnyView = { AnyView(EmptyView()) }
    @ObservedObject private var localRefreshAction = LocalCatalogRefreshAction.shared
    @ObservedObject private var antigravityCatalog = AntigravityCatalogState.shared
    @ObservedObject private var geminiCatalog = AntigravityCatalogState.gemini
    @ObservedObject private var acpCatalogs = ACPPresetCatalogHub.shared
    @ObservedObject private var claudeCatalog = ClaudeModelCatalog.shared
    @State private var editingModel = false
    @State private var customModel = ""
    /// One confirmation line after "Use for all chats", cleared after a while.
    @State private var bulkStatus: String?
    /// A model the catalog gained since it was last seen; nil when none.
    @State private var pendingNewModel: String?
    @AppStorage(AgentModelPreferences.key) private var preferencesRaw = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            pickerRow
            if let bulkStatus { BulkStatusLine(text: bulkStatus) }
            if let pending = pendingNewModel {
                NewModelNoticeRow(agent: ChatAgentPrefs.label(agent),
                                  model: ChatProviderModels.label(pending, agent: agent, preferencesRaw: preferencesRaw, account: account),
                                  onUse: { useNewModel(pending) },
                                  onDismiss: { dismissNewModel(pending) })
            }
        }
    }

    private var pickerRow: some View {
        HStack(spacing: 4) {
            leading()
            ProviderSelectionMenu(title: "Agent", symbol: "sparkles", selection: $agent,
                                  choices: AgentModelPreferences.visibleAgents(raw: preferencesRaw,
                                                                               selected: agent),
                                  label: ChatAgentPrefs.label,
                                  choicesWhenOpened: {
                                      AgentPickerMenu.visible(
                                          AgentModelPreferences.visibleAgents(raw: preferencesRaw, selected: agent),
                                          selected: agent, showAll: AgentPickerPrefs.showAll,
                                          installed: { AgentInstallCache.shared.isInstalled($0) })
                                  },
                                  primaryItemsWhenOpened: {
                                      AgentPickerMenu.items(preferencesRaw: preferencesRaw, selected: agent) { agent = $0 }
                                  },
                                  handoffAction: canHandoff ? onHandoff : nil,
                                  settingsActionTitle: "Agents & Models Settings…",
                                  onSettingsAction: onOpenSettings,
                                  symbolFor: { $0 == "local" ? LocalModelBadge.symbolName : nil })
            ProviderSelectionMenu(title: "Model", symbol: "cpu", selection: $model,
                                  choices: ChatProviderModels.models(for: agent, selected: model,
                                                                    preferencesRaw: preferencesRaw,
                                                                    account: account),
                                  label: { ChatProviderModels.label($0, agent: agent,
                                                                    preferencesRaw: preferencesRaw,
                                                                    discoveredLabel: ChatProviderModels.discoveredCatalog(for: agent)?.labels(for: account)[$0], account: account) },
                                  choicesWhenOpened: {
                                      ChatProviderModels.models(for: agent, selected: model,
                                                                preferencesRaw: preferencesRaw,
                                                                account: account)
                                  },
                                  contextActionTitle: supportsCustomModel
                                      ? "Enter Custom \(ChatAgentPrefs.label(agent)) Model…" : nil,
                                  onContextAction: supportsCustomModel ? beginEditingCustomModel : nil,
                                  settingsActionTitle: "Agents & Models Settings…",
                                  onSettingsAction: onOpenSettings,
                                  refreshActionTitle: (agent == "local" || agent == "antigravity" || agent == "gemini") ? "Refresh models" : nil,
                                  refreshDisabledWhenOpened: {
                                      ChatProviderModels.discoveredCatalog(for: agent).map { $0.isRefreshing(for: account) || commandemPath == nil }
                                          ?? !localRefreshAction.canRefresh(commandemPath: commandemPath)
                                  },
                                  onRefreshAction: modelRefreshAction,
                                  bulkActionTitle: supportsBulkModel
                                      ? "Use \(ChatProviderModels.label(model, agent: agent, preferencesRaw: preferencesRaw, account: account)) for all \(ChatAgentPrefs.label(agent)) chats" : nil,
                                  onBulkAction: supportsBulkModel ? { bulkApply(model) } : nil,
                                  statusWhenOpened: { ChatProviderModels.discoveredCatalog(for: agent)?.statusText(for: account) ?? (agent == "claude" ? claudeCatalog.status(account: account) : (agent == "grok" ? ChatProviderModels.grokStatusText(for: account) : nil)) },
                                  symbolFor: { agent == "local" && $0 != "default" ? LocalModelBadge.symbolName : nil })
                .popover(isPresented: $editingModel) {
                    VStack(alignment: .leading, spacing: 8) {
                        Text("\(ChatAgentPrefs.label(agent)) model ID").font(.headline)
                        TextField("Model ID", text: $customModel)
                            .onSubmit { applyCustomModel() }
                        Text("Use a model ID available to your \(ChatAgentPrefs.label(agent)) account, or choose the provider default.")
                            .font(.caption).foregroundStyle(.secondary)
                        Button("Use model") { applyCustomModel() }
                            .disabled(customModel.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    }
                    .padding().frame(width: 300)
                }
            // Same chip as every other control in this row (ComposerChip).
            if let effort, agent == "codex" || agent == "antigravity" || agent == "claude" || agent.isEmpty {
                ProviderSelectionMenu(
                    title: "Effort", symbol: "gauge.with.dots.needle.50percent", selection: effort,
                    choices: ChatProviderModels.efforts(for: agent, model: model,
                                                        account: account),
                    label: { value in
                        value == "default" ? "Provider default" : ChatEffortPrefs.label(value)
                    },
                    settingsActionTitle: "Agents & Models Settings…",
                    onSettingsAction: onOpenSettings)
            } else if effort != nil, agent == "grok" {
                Label("Default effort", systemImage: "gauge.with.dots.needle.50percent")
                    .foregroundStyle(.secondary)
                    .help("Grok's ACP route has not verified explicit effort selection. The provider chooses the effort.")
                    .accessibilityHint("Explicit effort selection is unavailable for this Grok connection.")
            }
            Spacer(minLength: 6)
            trailing()
        }
        .font(.caption)
        .help("Choose the agent, model, and effort. Right-click a selector for Agents & Models Settings.")
        .padding(.horizontal, 8)
        .padding(.vertical, 5)
        // Refresh the codex catalog when the picker shows codex (appear or a
        // provider change) -- an event path, not a render path; .task dies
        // with the view and refreshCodex self-limits to one shell per minute.
        .task(id: agent + "|" + account + "|" + (commandemPath ?? "")) {
            if let profiles = await loadAPIProfiles() {
                let updated = AgentModelPreferences.syncingAPIProfiles(profiles, raw: preferencesRaw)
                if updated != preferencesRaw { preferencesRaw = updated }
                if agent.hasPrefix("api:"), !AgentModelPreferences.apiAgentIDs(raw: updated).contains(agent) {
                    agent = "claude"
                    model = "default"
                }
            }
            await ChatProviderModels.refreshCatalogue(agent: agent, account: account, commandemPath: commandemPath)
            refreshNewModelNotice()
        }
        // Install evidence for the agent list: single-flight, 5-minute TTL,
        // off the render path. The menu only ever reads the cached answer.
        .task(id: commandemPath ?? "") {
            await AgentInstallCache.shared.refreshIfStale(commandemPath: commandemPath)
        }
    }

    private var modelRefreshAction: (() -> Void)? {
        if agent == "local" {
            return { _ = localRefreshAction.refresh(commandemPath: commandemPath) }
        }
        if ChatProviderModels.discoveredCatalog(for: agent) != nil {
            return { Task { await ChatProviderModels.refreshCatalogue(agent: agent, account: account, commandemPath: commandemPath, force: true) } }
        }
        return nil
    }

    private var supportsBulkModel: Bool { ChatAgentPrefs.builtIn.contains(agent) && model != "default" }

    private func isListed(_ model: String, account: String) -> Bool {
        ChatProviderModels.models(for: agent, selected: "default", preferencesRaw: preferencesRaw,
                                  includeHidden: true, account: account).contains(model)
    }

    /// Sets `chosen` for every open and saved tab of this agent plus its
    /// default for new chats, once per action, through the app's prefs path.
    private func bulkApply(_ chosen: String) {
        let tabs = ChatModelBulk.tabs(agent: agent, states: ChatTabModel.shared.states)
        let outcome = ChatModelBulk.apply(
            model: chosen, agent: agent, tabs: tabs,
            isListed: { tab in
                let tabAccount = AgentAccountPrefs.supports(agent)
                    ? AgentAccountPrefs.account(agent: agent, for: tab.project, preferenceKey: tab.namespace) : "default"
                return isListed(chosen, account: tabAccount)
            },
            defaultListed: isListed(chosen, account: "default"))
        if outcome.changed > 0, model != chosen, isListed(chosen, account: account) { model = chosen }
        bulkStatus = outcome.line(agent: ChatAgentPrefs.label(agent),
                                  model: ChatProviderModels.label(chosen, agent: agent, preferencesRaw: preferencesRaw, account: account))
        Task {
            try? await Task.sleep(for: .seconds(8))
            bulkStatus = nil
        }
    }

    private func refreshNewModelNotice() {
        guard ChatAgentPrefs.builtIn.contains(agent) else { pendingNewModel = nil; return }
        let catalog = ChatProviderModels.models(for: agent, selected: "default", preferencesRaw: preferencesRaw,
                                                includeHidden: false, account: account)
        pendingNewModel = NewModelWatch.pending(agent: agent, catalog: catalog)
    }

    private func useNewModel(_ chosen: String) {
        NewModelWatch.markHandled(agent: agent, model: chosen)
        pendingNewModel = nil
        bulkApply(chosen)
        refreshNewModelNotice()
    }

    private func dismissNewModel(_ chosen: String) {
        NewModelWatch.markHandled(agent: agent, model: chosen)
        pendingNewModel = nil
        refreshNewModelNotice()
    }

    private var supportsCustomModel: Bool {
        agent == "claude" || agent == "codex" || agent == "gemini" || agent == "antigravity" || agent == "acp:copilot" || agent.hasPrefix("api:")
    }

    @MainActor private func loadAPIProfiles() async -> [ProviderProfileWire]? {
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                 ["provider", "ls", "--json"])
        guard result.ok,
              let envelope = try? JSONDecoder().decode(ProviderProfilesEnvelope.self,
                                                        from: Data(result.output.utf8))
        else { return nil }
        return envelope.profiles
    }

    private func beginEditingCustomModel() {
        customModel = model == "default" ? "" : model
        editingModel = true
    }

    private func applyCustomModel() {
        let value = customModel
        guard !value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        var config = AgentModelPreferences.decode(preferencesRaw)
        var provider = config.providers[agent] ?? .init()
        if !provider.customModels.contains(value) { provider.customModels.append(value) }
        provider.hiddenModels.removeAll { $0 == value }
        if !provider.modelOrder.contains(value) { provider.modelOrder.append(value) }
        config.providers[agent] = provider
        preferencesRaw = AgentModelPreferences.encode(config)
        model = value
        editingModel = false
    }
}

/// Compact menu-backed selector with an explicit label. SwiftUI's native
/// menu-style Picker can preserve a dark title color inside nested
/// NSHostingViews even when its surrounding palette is light; drawing the
/// label here keeps the two provider controls legible in either appearance.
private struct ProviderSelectionMenu: View {
    let title: String
    let symbol: String
    @Binding var selection: String
    let choices: [String]
    let label: (String) -> String
    // Discovery completes asynchronously without publishing a SwiftUI change.
    // Resolve the in-memory catalog when the deferred menu opens, so a mounted
    // picker does not retain its pre-discovery list. This must never perform IO.
    var choicesWhenOpened: (() -> [String])? = nil
    // Replaces the plain one-row-per-choice list (agent picker: subtitles,
    // not-installed marks, the Show all toggle). Built at open, never IO.
    var primaryItemsWhenOpened: (() -> [DeferredMenu.Item])? = nil
    var contextActionTitle: String? = nil
    var onContextAction: (() -> Void)? = nil
    var handoffAction: ((String) -> Void)? = nil
    var settingsActionTitle: String? = nil
    var onSettingsAction: (() -> Void)? = nil
    var refreshActionTitle: String? = nil
    var refreshDisabledWhenOpened: (() -> Bool)? = nil
    var onRefreshAction: (() -> Void)? = nil
    var bulkActionTitle: String? = nil
    var onBulkAction: (() -> Void)? = nil
    var statusWhenOpened: (() -> String?)? = nil
    var symbolFor: ((String) -> String?)? = nil

    /// Long model ids would otherwise widen the whole row; the full value is
    /// in the menu, the tooltip, and VoiceOver.
    static let titleCap = 24

    // A DeferredMenu chip, the same control Loadout/privacy/Profile use, so
    // the whole row is ONE design (owner, 2026-10-08). The SwiftUI Menu this
    // replaced rendered its label through AppKit, which dropped the chip fill
    // and font, and its maxWidth frame spread the three selectors across the
    // row. No visible "Agent"/"Model"/"Effort" caption: the symbol identifies
    // the control; the name rides the tooltip and VoiceOver.
    var body: some View {
        let current = label(selection)
        DeferredMenu(title: ChatPaneView.compactHeaderValue(current, cap: Self.titleCap),
                     symbolName: symbol,
                     accessibilityLabel: "\(title): \(current)",
                     tint: ComposerChip.foreground,
                     contextItems: contextItems) {
            let currentChoices = choicesWhenOpened?() ?? choices
            var items = primaryItemsWhenOpened?() ?? currentChoices.map { value -> DeferredMenu.Item in
                var item = DeferredMenu.Item(title: label(value), checked: value == selection) {
                    selection = value
                }
                item.symbolName = symbolFor?(value)
                item.symbolAccessibilityLabel = item.symbolName == nil ? nil : LocalModelBadge.accessibilityLabel
                item.toolTip = item.symbolName == nil ? nil : LocalModelBadge.tooltip
                return item
            }
            let others = currentChoices.filter { $0 != selection }
            if let handoffAction, !others.isEmpty {
                items.append(.separator)
                items.append(DeferredMenu.Item(
                    title: "Continue this conversation with…",
                    submenu: others.map { value in
                        DeferredMenu.Item(title: label(value)) { handoffAction(value) }
                    }))
            }
            if let status = statusWhenOpened?(), !status.isEmpty {
                items.append(.separator)
                items.append(.init(title: status, disabled: true))
            }
            if let bulkActionTitle, let onBulkAction {
                items.append(.separator)
                items.append(.init(title: bulkActionTitle, action: onBulkAction))
            }
            if let refreshActionTitle, let onRefreshAction {
                items.append(.separator)
                items.append(.init(title: refreshActionTitle,
                                   disabled: refreshDisabledWhenOpened?() ?? false,
                                   action: onRefreshAction))
            }
            return items
        }
        .fixedSize()
        .composerChip()
        .help("\(title): \(current). Right-click for settings.")
    }

    private var contextItems: (() -> [DeferredMenu.Item])? {
        var list: [DeferredMenu.Item] = []
        if let contextActionTitle, let onContextAction {
            list.append(.init(title: contextActionTitle, action: onContextAction))
        }
        if let settingsActionTitle, let onSettingsAction {
            if !list.isEmpty { list.append(.separator) }
            list.append(.init(title: settingsActionTitle, action: onSettingsAction))
        }
        return list.isEmpty ? nil : { list }
    }
}

/// One calm line when an agent's catalog gains a model: Use sets it for all of
/// that agent's chats, Dismiss never asks about this model again.
struct NewModelNoticeRow: View {
    let agent: String
    let model: String
    let onUse: () -> Void
    let onDismiss: () -> Void

    var body: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: "sparkles").foregroundStyle(.secondary).accessibilityHidden(true)
            Text("New \(agent) model: \(model). Use it for all \(agent) chats?")
                .font(.caption).lineLimit(2)
                .frame(maxWidth: .infinity, alignment: .leading)
            Button("Use", action: onUse)
                .font(.caption).accessibilityLabel("Use \(model) for all \(agent) chats")
            Button("Dismiss", action: onDismiss)
                .font(.caption).accessibilityLabel("Dismiss the new \(agent) model notice")
        }
        .padding(.horizontal, Space.sm)
        .padding(.vertical, Space.xs)
        .background(Color.secondary.opacity(0.08))
        .accessibilityElement(children: .contain)
    }
}

/// The one confirmation line after "Use for all <Agent> chats".
struct BulkStatusLine: View {
    let text: String
    var body: some View {
        Text(text).font(.caption).foregroundStyle(.secondary)
            .padding(.horizontal, 8)
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityLabel(text)
    }
}


/// One base model in the Antigravity picker with its exact effort variants,
/// as `model --agent antigravity --json` reports them (internal/agymodel).
struct AntigravityModelFamily: Decodable, Equatable {
    let id: String
    let label: String
    let variants: [String: String]
    let choices: [String: AntigravityModelChoice]?
}

struct AntigravityModelChoice: Decodable, Equatable {
    let selector: String
    let requested_effort: String?
    let applied_effort: String?
}

/// Resolves the tab's current picker model and effort to the exact selector
/// sent with each Antigravity turn (`antigravity_model`). The mapping itself
/// is computed in Go; this only looks it up.
enum AntigravityTurnModel {
    static func payload(families: [AntigravityModelFamily], model: String, effort: String) -> [String: String]? {
        let model = model.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !model.isEmpty, model != "default" else { return nil }
        // A base id, or (for an older pref) an exact selector of a family.
        guard let family = families.first(where: { $0.id == model })
                ?? families.first(where: { $0.variants.values.contains(model) }) else { return nil }
        if family.id != model { return ["selector": model] }
        let key = (effort.isEmpty || effort == "default") ? "default" : effort
        guard let choice = family.choices?[key] ?? family.choices?["default"], !choice.selector.isEmpty else { return nil }
        var out = ["selector": choice.selector]
        if let r = choice.requested_effort, !r.isEmpty { out["requested_effort"] = r }
        if let a = choice.applied_effort, !a.isEmpty { out["applied_effort"] = a }
        return out
    }
}
