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

        enum CodingKeys: String, CodingKey {
            case model, tier, conformance, use
            case tierSource = "tier_source"
            case gradeClass = "grade_class"
            case gradeScore = "grade_score"
            case gradeTotal = "grade_total"
        }

        var badge: String {
            let tierLabel = tier.prefix(1).uppercased() + tier.dropFirst()
            switch use {
            case "tools": return "\(tierLabel) · tools verified"
            case "chat_only": return "\(tierLabel) · chat only"
            default: return "\(tierLabel) inferred · not graded"
            }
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
    @MainActor private static var codexCatalogs: [String: [String]] = ["default": inheritedCodexModels]
    @MainActor private static var codexEffortCatalogs: [String: [String: [String]]] = ["default": inheritedCodexEfforts]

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
        localCatalog = catalog
        localModels = catalog.models
    }

    @MainActor private static var lastCodexRefresh: [String: Date] = [:]
    @MainActor private static var codexRefreshInFlight: Set<String> = []
    @MainActor private static var lastLocalRefresh: Date?
    @MainActor private static var localRefreshInFlight = false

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
        localCatalog = fresh
        localModels = fresh.models
    }

    /// Refresh the codex catalog through the Go-owned contract. At most one
    /// in flight; at most one per minute (the vendor cache itself changes
    /// rarely -- this exists so a list fetched after launch is SEEN without
    /// an app restart, not to poll). A failed shell keeps the current list.
    @MainActor static func refreshCodex(commandemPath: String?, account: String = "default",
                                        force: Bool = false) async {
        guard let commandemPath, !codexRefreshInFlight.contains(account) else { return }
        if !force, let last = lastCodexRefresh[account],
           Date().timeIntervalSince(last) < 60 { return }
        codexRefreshInFlight.insert(account)
        defer { codexRefreshInFlight.remove(account) }
        lastCodexRefresh[account] = Date()
        var args = ["model", "--agent", "codex", "--json"]
        if account != "default", !account.isEmpty { args += ["--account", account] }
        let result = await CommandemExec.capture(commandemPath: commandemPath, args)
        guard result.ok, let fresh = decodeWire(Data(result.output.utf8)) else { return }
        struct Wire: Decodable { let efforts: [String: [String]]? }
        if let wire = try? JSONDecoder().decode(Wire.self, from: Data(result.output.utf8)) {
            codexEffortCatalogs[account] = wire.efforts ?? [:]
        }
        codexCatalogs[account] = fresh
    }

    @MainActor
    static func baseModels(for agent: String, account: String = "default") -> [String] {
        if let profile = AgentModelPreferences.apiProfile(agent: agent) {
            return ["default"] + profile.models
        }
        switch agent {
        case "claude": return ChatModelPrefs.all
        case "codex": return ["default"] + codexModels(for: account)
        case "local": return ["default"] + localModels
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
        return AgentModelPreferences.models(agent: agent, base: base,
                                     selected: selected, raw: preferencesRaw,
                                     includeHidden: includeHidden)
    }

    static func label(_ model: String, agent: String, preferencesRaw: String? = nil) -> String {
        let fallback: String
        if agent == "claude" { fallback = ChatModelPrefs.label(model) }
        else if agent.hasPrefix("api:"), model == "default" { fallback = "Profile default" }
        else { fallback = model == "default" ? "\(ChatAgentPrefs.label(agent))'s default" : model }
        return AgentModelPreferences.label(model: model, agent: agent,
                                           fallback: fallback, raw: preferencesRaw)
    }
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
    @State private var editingModel = false
    @State private var customModel = ""
    @AppStorage(AgentModelPreferences.key) private var preferencesRaw = ""

    // Native menu-style Pickers can retain their AppKit title color across a
    // nested hosting boundary. Pin the imported palette foreground directly;
    // the visual light-theme audit caught white titles on a pale control.
    private var pickerForeground: Color {
        ThemeStore.current.map { Color(hex: $0.foreground) } ?? .primary
    }

    var body: some View {
        HStack {
            leading()
            ProviderSelectionMenu(title: "Agent", selection: $agent,
                                  choices: AgentModelPreferences.visibleAgents(raw: preferencesRaw,
                                                                               selected: agent),
                                  label: ChatAgentPrefs.label, maxWidth: 120,
                                  foreground: pickerForeground,
                                  handoffAction: canHandoff ? onHandoff : nil,
                                  settingsActionTitle: "Agents & Models Settings…",
                                  onSettingsAction: onOpenSettings)
            ProviderSelectionMenu(title: "Model", selection: $model,
                                  choices: ChatProviderModels.models(for: agent, selected: model,
                                                                    preferencesRaw: preferencesRaw,
                                                                    account: account),
                                  label: { ChatProviderModels.label($0, agent: agent,
                                                                    preferencesRaw: preferencesRaw) },
                                  maxWidth: 190, foreground: pickerForeground,
                                  contextActionTitle: supportsCustomModel
                                      ? "Enter Custom \(ChatAgentPrefs.label(agent)) Model…" : nil,
                                  onContextAction: supportsCustomModel ? beginEditingCustomModel : nil,
                                  settingsActionTitle: "Agents & Models Settings…",
                                  onSettingsAction: onOpenSettings)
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
            // Use the same selector chrome as Agent and Model. Effort was
            // originally added with DeferredMenu, whose native accessory-bar
            // bezel made one member of this three-control group look unrelated.
            // This picker is already isolated with the other provider controls,
            // and its bounded 4-6 choices stay well below the eager-menu cost
            // that DeferredMenu exists to avoid in streaming row subtrees.
            if let effort, agent == "codex" || agent == "antigravity" || agent == "claude" || agent.isEmpty {
                ProviderSelectionMenu(
                    title: "Effort", selection: effort,
                    choices: ChatProviderModels.efforts(for: agent, model: model,
                                                        account: account),
                    label: { value in
                        value == "default" ? "Provider default" : ChatEffortPrefs.label(value)
                    },
                    maxWidth: 150, foreground: pickerForeground,
                    settingsActionTitle: "Agents & Models Settings…",
                    onSettingsAction: onOpenSettings)
            }
            Spacer(minLength: 8)
            trailing()
        }
        .font(.caption)
        .help("Choose the agent, model, and effort. Right-click a selector for Agents & Models Settings.")
        .padding(8)
        // Refresh the codex catalog when the picker shows codex (appear or a
        // provider change) -- an event path, not a render path; .task dies
        // with the view and refreshCodex self-limits to one shell per minute.
        .task(id: agent + "|" + account) {
            if let profiles = await loadAPIProfiles() {
                let updated = AgentModelPreferences.syncingAPIProfiles(profiles, raw: preferencesRaw)
                if updated != preferencesRaw { preferencesRaw = updated }
                if agent.hasPrefix("api:"), !AgentModelPreferences.apiAgentIDs(raw: updated).contains(agent) {
                    agent = "claude"
                    model = "default"
                }
            }
            if agent == "codex" {
                await ChatProviderModels.refreshCodex(commandemPath: commandemPath,
                                                      account: account)
            } else if agent == "local" {
                await ChatProviderModels.refreshLocal(commandemPath: commandemPath)
            }
        }
    }

    private var supportsCustomModel: Bool {
        agent == "codex" || agent == "gemini" || agent == "antigravity" || agent.hasPrefix("api:")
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
        let value = customModel.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !value.isEmpty else { return }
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
    @Binding var selection: String
    let choices: [String]
    let label: (String) -> String
    let maxWidth: CGFloat
    let foreground: Color
    var contextActionTitle: String? = nil
    var onContextAction: (() -> Void)? = nil
    var handoffAction: ((String) -> Void)? = nil
    var settingsActionTitle: String? = nil
    var onSettingsAction: (() -> Void)? = nil

    var body: some View {
        HStack(spacing: 5) {
            Text(title).lineLimit(1).fixedSize()
            Menu {
                ForEach(choices, id: \.self) { value in
                    Button {
                        selection = value
                    } label: {
                        if selection == value {
                            Text("✓  " + label(value))
                        } else {
                            Text(label(value))
                        }
                    }
                }
                if let handoffAction, choices.contains(where: { $0 != selection }) {
                    Divider()
                    Menu("Continue this conversation with…") {
                        ForEach(choices.filter { $0 != selection }, id: \.self) { value in
                            Button(label(value)) { handoffAction(value) }
                        }
                    }
                }
            } label: {
                Text(label(selection)).lineLimit(1)
                    .foregroundStyle(foreground)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 4)
                    .background(Surface.elevated.color ?? Color(nsColor: .controlBackgroundColor),
                                in: RoundedRectangle(cornerRadius: 6))
            }
            .menuStyle(.borderlessButton)
            .menuIndicator(.hidden)
            .accessibilityLabel(title)
        }
        .frame(maxWidth: maxWidth)
        .contextMenu {
            if let contextActionTitle, let onContextAction {
                Button(contextActionTitle, action: onContextAction)
            }
            if contextActionTitle != nil, settingsActionTitle != nil { Divider() }
            if let settingsActionTitle, let onSettingsAction {
                Button(settingsActionTitle, action: onSettingsAction)
            }
        }
    }
}
