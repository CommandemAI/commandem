import SwiftUI

/// User-owned presentation layered over provider-owned model discovery.
/// Discovery remains authoritative for availability; this overlay only controls
/// order, visibility, aliases, and extra IDs the user knows their account serves.
struct AgentModelCatalogConfig: Codable, Equatable {
    static let accessPickerLabel = "Access"
    struct APIProfile: Codable, Equatable {
        var name: String
        var family: String
        var models: [String]
        var defaultModel: String

        enum CodingKeys: String, CodingKey {
            case name, family, models
            case defaultModel = "default_model"
        }
    }

    struct Provider: Codable, Equatable {
        var modelOrder: [String] = []
        var hiddenModels: [String] = []
        var customModels: [String] = []
        var aliases: [String: String] = [:]

        enum CodingKeys: String, CodingKey {
            case modelOrder, hiddenModels, customModels, aliases
        }

        init() {}
        init(from decoder: Decoder) throws {
            let values = try decoder.container(keyedBy: CodingKeys.self)
            modelOrder = try values.decodeIfPresent([String].self, forKey: .modelOrder) ?? []
            hiddenModels = try values.decodeIfPresent([String].self, forKey: .hiddenModels) ?? []
            customModels = try values.decodeIfPresent([String].self, forKey: .customModels) ?? []
            aliases = try values.decodeIfPresent([String: String].self, forKey: .aliases) ?? [:]
        }
    }

    var agentOrder: [String] = []
    var hiddenAgents: [String] = []
    var providers: [String: Provider] = [:]
    var apiProfiles: [APIProfile] = []

    enum CodingKeys: String, CodingKey { case agentOrder, hiddenAgents, providers, apiProfiles }

    init() {}
    init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        agentOrder = try values.decodeIfPresent([String].self, forKey: .agentOrder) ?? []
        hiddenAgents = try values.decodeIfPresent([String].self, forKey: .hiddenAgents) ?? []
        providers = try values.decodeIfPresent([String: Provider].self, forKey: .providers) ?? [:]
        apiProfiles = try values.decodeIfPresent([APIProfile].self, forKey: .apiProfiles) ?? []
    }
}

enum AgentModelPreferences {
    static let key = "commandem.agentModelCatalog"

    static func decode(_ raw: String? = nil) -> AgentModelCatalogConfig {
        let value = raw ?? TestPrefsOverride.defaults.string(forKey: key) ?? ""
        guard let data = value.data(using: .utf8),
              let config = try? JSONDecoder().decode(AgentModelCatalogConfig.self, from: data)
        else { return .init() }
        return config
    }

    static func encode(_ config: AgentModelCatalogConfig) -> String {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        guard let data = try? encoder.encode(config) else { return "" }
        return String(decoding: data, as: UTF8.self)
    }

    static func orderedAgents(raw: String? = nil) -> [String] {
        ordered(decode(raw).agentOrder, over: ChatAgentPrefs.all)
    }

    static func apiAgentID(_ name: String) -> String { "api:\(name)" }

    static func apiProfile(agent: String, raw: String? = nil) -> AgentModelCatalogConfig.APIProfile? {
        guard agent.hasPrefix("api:") else { return nil }
        let name = String(agent.dropFirst("api:".count))
        return decode(raw).apiProfiles.first { $0.name == name }
    }

    static func apiAgentIDs(raw: String? = nil) -> [String] {
        decode(raw).apiProfiles.map { apiAgentID($0.name) }
    }

    static func syncingAPIProfiles(_ profiles: [ProviderProfileWire], raw: String? = nil) -> String {
        var config = decode(raw)
        config.apiProfiles = profiles.map {
            .init(name: $0.name, family: $0.family, models: $0.models,
                  defaultModel: $0.defaultModel)
        }.sorted { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }
        return encode(config)
    }

    static func visibleAgents(raw: String? = nil, selected: String? = nil) -> [String] {
        let config = decode(raw)
        var result = ordered(config.agentOrder, over: ChatAgentPrefs.all)
            .filter { !config.hiddenAgents.contains($0) }
        if let selected, ChatAgentPrefs.all.contains(selected), !result.contains(selected) {
            result.append(selected)
        }
        if result.isEmpty { result = [selected ?? ChatAgentPrefs.globalAgent] }
        return result
    }

    static func models(agent: String, base: [String], selected: String = "default",
                       raw: String? = nil, includeHidden: Bool = false) -> [String] {
        let provider = decode(raw).providers[agent] ?? .init()
        var available = unique(["default"] + base.filter { $0 != "default" } + provider.customModels)
        available = ordered(provider.modelOrder, over: available)
        // "default" is semantic rather than a provider model and stays pinned
        // above the user-ordered catalog, even if imported preferences placed
        // it elsewhere.
        available.removeAll { $0 == "default" }
        available.insert("default", at: 0)
        if !includeHidden {
            available = available.filter { $0 == "default" || !provider.hiddenModels.contains($0) }
        }
        if !selected.isEmpty, !available.contains(selected) { available.append(selected) }
        return available
    }

    static func label(model: String, agent: String, fallback: String,
                      raw: String? = nil) -> String {
        let alias = decode(raw).providers[agent]?.aliases[model]?
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return alias.isEmpty ? fallback : alias
    }

    static func isAgentVisible(_ agent: String, raw: String? = nil) -> Bool {
        !decode(raw).hiddenAgents.contains(agent)
    }

    static func isModelVisible(_ model: String, agent: String, raw: String? = nil) -> Bool {
        model == "default" || !(decode(raw).providers[agent]?.hiddenModels.contains(model) ?? false)
    }

    private static func ordered(_ preferred: [String], over values: [String]) -> [String] {
        let allowed = Set(values)
        var seen = Set<String>()
        return preferred.filter { allowed.contains($0) && seen.insert($0).inserted }
            + values.filter { seen.insert($0).inserted }
    }

    private static func unique(_ values: [String]) -> [String] {
        var seen = Set<String>()
        return values.filter { !$0.isEmpty && seen.insert($0).inserted }
    }
}

/// One settings surface for provider order/visibility, model curation, and the
/// global -> project inheritance chain that the chat composer already uses.
struct AgentModelSettingsView: View {
    let projects: [String]
    let commandemPath: String?
    let rolesFixture: RolesSettingsPayload?
    /// Harness-only (LiveSnapshot): forwarded to the Personas pane so a
    /// scripted live capture can reach the Agent Builder sheet in one hop.
    let autoOpenBuilder: Bool

    @Environment(\.dismiss) private var dismiss
    @AppStorage(AgentModelPreferences.key) private var catalogRaw = ""
    @State private var selectedAgent = "claude"
    @State private var scopeProject = ""
    @State private var newModel = ""
    @State private var preferenceRevision = 0
    @State private var localServer = ""
    @State private var localProfileModel = ""
    @State private var localTier = ""
    @State private var localProfileStatus = ""
    @State private var localProfileBusy = false
    @ObservedObject private var localRefreshAction = LocalCatalogRefreshAction.shared
    @ObservedObject private var antigravityCatalog = AntigravityCatalogState.shared
    @ObservedObject private var geminiCatalog = AntigravityCatalogState.gemini
    @ObservedObject private var acpCatalogs = ACPPresetCatalogHub.shared
    @State private var agentAccounts: [AgentAccountProfiles.Account] = [.init(name: "default", managed: false)]
    @State private var showAgentAccounts = false

    init(projects: [String], commandemPath: String?, initialAgent: String = "claude",
        rolesFixture: RolesSettingsPayload? = nil, autoOpenBuilder: Bool = false,
        initialProject: String = "") {
        self.rolesFixture = rolesFixture
        self.projects = projects
        self.commandemPath = commandemPath
        self.autoOpenBuilder = autoOpenBuilder
        _selectedAgent = State(initialValue: initialAgent)
        _scopeProject = State(initialValue: initialProject)
    }

    private var orderedAgents: [String] {
        AgentModelPreferences.orderedAgents(raw: catalogRaw)
    }
    private var visibleAgents: [String] {
        AgentModelPreferences.visibleAgents(raw: catalogRaw)
    }
    private var allModels: [String] {
        ChatProviderModels.models(for: selectedAgent,
                                  selected: selectedModelValue.isEmpty ? "default" : selectedModelValue,
                                  preferencesRaw: catalogRaw, includeHidden: true,
                                  account: effectiveAgentAccount)
    }
    private var visibleModels: [String] {
        ChatProviderModels.models(for: selectedAgent,
                                  selected: selectedModelValue.isEmpty ? "default" : selectedModelValue,
                                  preferencesRaw: catalogRaw,
                                  account: effectiveAgentAccount)
    }
    private var providerConfig: AgentModelCatalogConfig.Provider {
        AgentModelPreferences.decode(catalogRaw).providers[selectedAgent] ?? .init()
    }
    private var isGlobal: Bool { scopeProject.isEmpty }
    private var defaultAgentChoices: [String] {
        let selected = isGlobal ? ChatAgentPrefs.globalAgent
            : ChatAgentPrefs.explicitAgent(for: scopeProject) ?? ""
        return AgentModelPreferences.visibleAgents(raw: catalogRaw, selected: selected)
    }

    var body: some View {
        let _ = preferenceRevision
        VStack(spacing: 0) {
            HStack {
                Label("Profiles, agents & models", systemImage: "person.crop.circle")
                    .font(.headline)
                Spacer()
                Picker("Defaults", selection: $scopeProject) {
                    Text("All projects").tag("")
                    Divider()
                    ForEach(projects.sorted(), id: \.self) { Text($0).tag($0) }
                }
                .frame(width: 230)
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            Divider()
            // The optional Commandem account, above and apart from the agent
            // accounts. Draws nothing until an account service is configured.
            CommandemAccountSection(model: .shared, link: .shared)

            HSplitView {
                agentList
                    .frame(minWidth: 190, idealWidth: 220, maxWidth: 250)
                ScrollView {
                    VStack(alignment: .leading, spacing: 18) {
                        if selectedAgent == "personas" {
                            AgentPersonaSettingsPane(project: scopeProject, commandemPath: commandemPath,
                                                     autoOpenBuilder: autoOpenBuilder)
                                .id(scopeProject)
                        } else if selectedAgent == "roles" {
                            RolesSettingsPane(project: scopeProject, commandemPath: commandemPath,
                                              shownAgents: visibleAgents, catalogRaw: catalogRaw,
                                              fixture: rolesFixture)
                                .id(scopeProject)
                        } else if selectedAgent == "providers" {
                            ProviderProfilesSettingsPane(commandemPath: commandemPath)
                        } else {
                        defaultsSection
                        agentSection
                        if AgentAccountProfiles.supports(selectedAgent) { agentAccountsSection }
                        if selectedAgent == "local" { localServerSection }
                        modelsSection
                        }
                    }
                    .padding(18)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(minWidth: 470)
            }
        }
        .frame(minWidth: 760, idealWidth: 860, minHeight: 560, idealHeight: 680)
        .background(Color(nsColor: .windowBackgroundColor))
        .onReceive(NotificationCenter.default.publisher(for: AgentAccountProfiles.didChange)) { note in
            guard (note.object as? String) == selectedAgent else { return }
            let fresh = AgentAccountProfiles.accounts(for: selectedAgent)
            if fresh != agentAccounts { agentAccounts = fresh }
        }
        .task(id: selectedAgent) {
            if selectedAgent == "providers" || selectedAgent == "roles" || selectedAgent == "personas" {
                return
            } else if AgentAccountProfiles.supports(selectedAgent) {
                // Swap to this provider's cached catalog before the CLI
                // refresh finishes; never flash the previous agent's names.
                agentAccounts = AgentAccountProfiles.accounts(for: selectedAgent)
                await AgentAccountProfiles.refresh(selectedAgent, commandemPath: commandemPath)
                agentAccounts = AgentAccountProfiles.accounts(for: selectedAgent)
                if selectedAgent == "codex" {
                    await ChatProviderModels.refreshCodex(commandemPath: commandemPath,
                                                          account: effectiveAgentAccount)
                }
            } else if selectedAgent == "antigravity" || selectedAgent == "gemini" {
                await ChatProviderModels.refreshCatalogue(agent: selectedAgent, commandemPath: commandemPath)
            } else if selectedAgent == "local" {
                await ChatProviderModels.refreshLocal(commandemPath: commandemPath)
                preferenceRevision += 1
                await loadLocalProfile()
            }
        }
        .sheet(isPresented: $showAgentAccounts, onDismiss: {
            Task {
                await AgentAccountProfiles.refresh(selectedAgent, commandemPath: commandemPath)
                agentAccounts = AgentAccountProfiles.accounts(for: selectedAgent)
                if !agentAccounts.contains(where: { $0.name == effectiveAgentAccount }) {
                    if isGlobal { AgentAccountPrefs.setGlobal("default", agent: selectedAgent) }
                    else { AgentAccountPrefs.clear(agent: selectedAgent, for: scopeProject) }
                    preferenceRevision += 1
                }
            }
        }) {
            ProviderAccountView(provider: selectedAgent, account: effectiveAgentAccount,
                                projects: projects,
                                commandemPath: commandemPath)
        }
    }

    private var agentList: some View {
        VStack(spacing: 0) {
            ScrollView {
                LazyVStack(spacing: 4) {
                    Button { selectedAgent = "personas" } label: {
                        Label(AgentPersonaSettingsModel.railEntry, systemImage: "person.text.rectangle")
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(9)
                            .background(selectedAgent == "personas" ? Color.accentColor.opacity(0.13) : .clear,
                                        in: RoundedRectangle(cornerRadius: 7))
                    }.buttonStyle(.plain)
                    Button { selectedAgent = "roles" } label: {
                        Label(RolesSettingsPayload.railEntry, systemImage: "person.3.sequence")
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(9)
                            .background(selectedAgent == "roles" ? Color.accentColor.opacity(0.13) : .clear,
                                        in: RoundedRectangle(cornerRadius: 7))
                    }.buttonStyle(.plain)
                    Button { selectedAgent = "providers" } label: {
                        Label("API providers", systemImage: "network")
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(9)
                            .background(selectedAgent == "providers" ? Color.accentColor.opacity(0.13) : .clear,
                                        in: RoundedRectangle(cornerRadius: 7))
                    }.buttonStyle(.plain)
                    Divider()
                    ForEach(orderedAgents, id: \.self) { agent in
                        Button { selectedAgent = agent } label: {
                            HStack(spacing: 8) {
                                Image(systemName: AgentModelPreferences.isAgentVisible(agent, raw: catalogRaw)
                                      ? "circle.fill" : "circle.slash")
                                    .font(.system(size: 8))
                                    .foregroundStyle(AgentModelPreferences.isAgentVisible(agent, raw: catalogRaw)
                                                     ? Color.green : Color.secondary)
                                Text(ChatAgentPrefs.label(agent))
                                Spacer()
                                if ChatAgentPrefs.globalAgent == agent {
                                    Text("DEFAULT").font(.system(size: 8, weight: .bold))
                                        .foregroundStyle(.secondary)
                                }
                            }
                            .padding(.horizontal, 9)
                            .padding(.vertical, 8)
                            .contentShape(Rectangle())
                            .background(selectedAgent == agent ? Color.accentColor.opacity(0.13) : .clear,
                                        in: RoundedRectangle(cornerRadius: 7))
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(8)
            }
            Divider()
            HStack {
                Button { moveAgent(-1) } label: { Image(systemName: "arrow.up") }
                    .disabled(selectedAgent == "roles" || selectedAgent == "providers" || orderedAgents.first == selectedAgent)
                    .help("Move earlier")
                Button { moveAgent(1) } label: { Image(systemName: "arrow.down") }
                    .disabled(selectedAgent == "roles" || selectedAgent == "providers" || orderedAgents.last == selectedAgent)
                    .help("Move later")
                Spacer()
                Text("\(visibleAgents.count) shown")
                    .font(.caption).foregroundStyle(.secondary)
            }
            .buttonStyle(.borderless)
            .padding(10)
        }
    }

    private var defaultsSection: some View {
        GroupBox(isGlobal ? "Defaults for all projects" : "Overrides for \(scopeProject)") {
            VStack(alignment: .leading, spacing: 12) {
                Picker("Agent", selection: defaultAgentBinding) {
                    if !isGlobal {
                        Text("Use inherited (\(ChatAgentPrefs.label(ChatAgentPrefs.agent(for: scopeProject))))").tag("")
                    }
                    ForEach(defaultAgentChoices, id: \.self) { Text(ChatAgentPrefs.label($0)).tag($0) }
                }
                Divider()
                Text("\(ChatAgentPrefs.label(selectedAgent)) defaults")
                    .font(.subheadline.bold())
                Picker("Model", selection: defaultModelBinding) {
                    if !isGlobal {
                        Text("Inherit global (\(modelLabel(ChatModelPrefs.globalModel(for: selectedAgent))))").tag("")
                    }
                    ForEach(visibleModels, id: \.self) { Text(modelLabel($0)).tag($0) }
                }
                Picker("Effort", selection: defaultEffortBinding) {
                    if !isGlobal {
                        Text("Inherit global (\(effortLabel(ChatEffortPrefs.globalEffort(for: selectedAgent))))").tag("")
                    }
                    ForEach(ChatProviderModels.efforts(for: selectedAgent,
                                                       model: effectiveModelForEffort,
                                                       account: effectiveAgentAccount), id: \.self) {
                        Text(effortLabel($0)).tag($0)
                    }
                }
                Picker(AgentModelCatalogConfig.accessPickerLabel, selection: defaultModeBinding) {
                    if !isGlobal {
                        Text("Inherit global (\(ChatModePrefs.providerLabel(ChatModePrefs.globalMode(for: selectedAgent), agent: selectedAgent)))").tag("")
                    }
                    ForEach(ChatModePrefs.modes(for: selectedAgent), id: \.self) {
                        Text(ChatModePrefs.providerLabel($0, agent: selectedAgent)).tag($0)
                    }
                }
                ProviderPermissionDisclosureView(
                    agent: selectedAgent,
                    mode: effectiveModeForDisclosure)
                Text(isGlobal
                     ? "These values apply when a project has no override."
                     : "Use inherited removes the app override. The project's manifest can still override the global agent; model, effort, and tools inherit their global values.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            .padding(10)
        }
    }

    private var agentSection: some View {
        GroupBox("\(ChatAgentPrefs.label(selectedAgent)) in menus") {
            VStack(alignment: .leading, spacing: 10) {
                Toggle("Show this agent", isOn: Binding(
                    get: { AgentModelPreferences.isAgentVisible(selectedAgent, raw: catalogRaw) },
                    set: { setAgentVisible($0) }))
                    .disabled(AgentModelPreferences.isAgentVisible(selectedAgent, raw: catalogRaw)
                              && visibleAgents.count == 1)
                Text("Hidden agents stay configured and existing chats can still show their current selection. New menus omit them.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            .padding(10)
        }
    }

    private var localServerSection: some View {
        GroupBox("OpenAI-compatible server") {
            VStack(alignment: .leading, spacing: 10) {
                TextField("Server URL (blank to auto-discover)", text: $localServer)
                    .textFieldStyle(.roundedBorder)
                TextField("Model ID", text: $localProfileModel)
                    .textFieldStyle(.roundedBorder)
                Picker("Capability tier", selection: $localTier) {
                    Text("Automatic").tag("")
                    Text("Low").tag("low")
                    Text("Medium").tag("medium")
                    Text("High").tag("high")
                }
                HStack {
                    Button(localProfileBusy ? "Saving…" : "Save server") {
                        Task { await saveLocalProfile() }
                    }
                    .disabled(localProfileBusy || localProfileModel.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    LocalCatalogRefreshControl(commandemPath: commandemPath)
                    if !localProfileStatus.isEmpty {
                        Text(localProfileStatus).font(.caption).foregroundStyle(.secondary)
                    }
                }
                Text(ChatProviderModels.localCatalog.statusText)
                    .font(.caption)
                    .foregroundStyle(ChatProviderModels.localCatalog.state == "ready"
                                     ? Color.secondary : Color.orange)
                if ChatProviderModels.localCatalog.state == "no_models" {
                    Text("Download in your server, for example: ollama pull qwen2.5-coder:14b")
                        .font(.system(.caption, design: .monospaced))
                        .textSelection(.enabled)
                }
                Text("The URL may be Ollama, LM Studio, llama.cpp, vLLM, or another OpenAI-compatible endpoint. Saving also makes this model the all-project Local chat default.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            .padding(10)
        }
    }

    private var effectiveAgentAccount: String {
        if isGlobal { return AgentAccountPrefs.global(agent: selectedAgent) }
        return AgentAccountPrefs.account(agent: selectedAgent, for: scopeProject)
    }

    private var agentAccountsSection: some View {
        GroupBox("\(ChatAgentPrefs.label(selectedAgent)) profiles") {
            VStack(alignment: .leading, spacing: 10) {
                Picker(isGlobal ? "Default account" : "Account for \(scopeProject)",
                       selection: Binding(get: {
                           if isGlobal { return AgentAccountPrefs.global(agent: selectedAgent) }
                           return AgentAccountPrefs.hasOverride(agent: selectedAgent, for: scopeProject)
                               ? AgentAccountPrefs.account(agent: selectedAgent, for: scopeProject) : ""
                       }, set: { value in
                           if isGlobal { AgentAccountPrefs.setGlobal(value, agent: selectedAgent) }
                           else if value.isEmpty { AgentAccountPrefs.clear(agent: selectedAgent, for: scopeProject) }
                           else { AgentAccountPrefs.set(value, agent: selectedAgent, for: scopeProject) }
                           preferenceRevision += 1
                           Task { await ChatProviderModels.refreshCodex(
                               commandemPath: commandemPath, account: effectiveAgentAccount, force: true) }
                       })) {
                    if !isGlobal { Text("Inherited (\(AgentAccountPrefs.global(agent: selectedAgent)))").tag("") }
                    ForEach(agentAccounts) { Text($0.name).tag($0.name) }
                }
                Button("Manage profiles…") { showAgentAccounts = true }
                Text("Each profile uses the agent's documented state root, keeping authentication, conversations, settings, and provider metadata separate.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            .padding(10)
        }
    }

    private var modelsSection: some View {
        GroupBox("Models") {
            VStack(alignment: .leading, spacing: 8) {
                if let catalog = ChatProviderModels.discoveredCatalog(for: selectedAgent) {
                    HStack {
                        Text(catalog.statusText(for: effectiveAgentAccount)).font(.caption).foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                        Spacer()
                        Button("Refresh models") {
                            Task { await ChatProviderModels.refreshCatalogue(agent: selectedAgent, account: effectiveAgentAccount, commandemPath: commandemPath, force: true) }
                        }
                        .disabled(catalog.isRefreshing(for: effectiveAgentAccount) || commandemPath == nil)
                    }
                }
                ForEach(allModels, id: \.self) { model in
                    let localEvidence = selectedAgent == "local" && model != "default"
                        ? ChatProviderModels.localEvidence(for: model) : nil
                    VStack(alignment: .leading, spacing: 6) {
                        HStack(spacing: 8) {
                            Toggle("", isOn: Binding(
                                get: { AgentModelPreferences.isModelVisible(model, agent: selectedAgent,
                                                                             raw: catalogRaw) },
                                set: { setModelVisible(model, visible: $0) }))
                                .labelsHidden()
                                .disabled(model == "default")
                            VStack(alignment: .leading, spacing: 2) {
                                if selectedAgent == "local", model != "default" {
                                    Label(modelLabel(model), systemImage: LocalModelBadge.symbolName)
                                        .fontWeight(.medium)
                                        .help(LocalModelBadge.tooltip)
                                } else {
                                    Text(modelLabel(model)).fontWeight(.medium)
                                }
                                if modelLabel(model) != ChatProviderModels.label(model, agent: selectedAgent,
                                                                                 preferencesRaw: "") {
                                    Text(model).font(.caption).foregroundStyle(.secondary)
                                }
                                if let localEvidence {
                                    HStack(spacing: 6) {
                                        Text(localEvidence.badge)
                                        if !localEvidence.sizeCaption.isEmpty {
                                            Text("· \(localEvidence.sizeCaption)")
                                        }
                                    }
                                    .font(.caption)
                                    .foregroundStyle(localEvidence.use == "tools" ? Color.green : Color.secondary)
                                    if let advisory = localEvidence.estimateAdvisory {
                                        Text(advisory).font(.caption).foregroundStyle(.secondary)
                                    }
                                }
                            }
                            Spacer()
                            TextField("Display name", text: aliasBinding(model))
                                .textFieldStyle(.roundedBorder)
                                .frame(width: 150)
                            if selectedAgent == "local", model != "default", !modelIsSelected(model) {
                                Button(isGlobal ? "Use globally" : "Use here") { useModel(model) }
                                    .help(isGlobal ? "Make this the default Local model for all projects"
                                                  : "Use this Local model for \(scopeProject)")
                            }
                            Button { moveModel(model, by: -1) } label: { Image(systemName: "arrow.up") }
                                .disabled(model == "default" || allModels.firstIndex(of: model) == 1)
                                .help("Move earlier")
                            Button { moveModel(model, by: 1) } label: { Image(systemName: "arrow.down") }
                                .disabled(model == "default" || allModels.last == model)
                                .help("Move later")
                            if providerConfig.customModels.contains(model) {
                                Button(role: .destructive) { removeCustomModel(model) } label: {
                                    Image(systemName: "trash")
                                }
                                .help("Remove custom model")
                            }
                        }
                        if selectedAgent == "local", model != "default" {
                            LocalModelActionsRow(model: model, commandemPath: commandemPath,
                                onGraded: {
                                    Task {
                                        await ChatProviderModels.refreshLocal(commandemPath: commandemPath, force: true)
                                        preferenceRevision += 1
                                    }
                                },
                                onChat: { chatWithModel(model) })
                        }
                    }
                    if model != allModels.last { Divider() }
                }
                HStack {
                    TextField("Custom model ID", text: $newModel)
                        .onSubmit { addCustomModel() }
                    Button("Add") { addCustomModel() }
                        .disabled(newModel.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
                Text(modelHelp)
                    .font(.caption).foregroundStyle(.secondary)
            }
            .buttonStyle(.borderless)
            .padding(10)
        }
    }

    private var modelHelp: String {
        if selectedAgent == "local" {
            return "Models discovered from the configured OpenAI-compatible server appear automatically. Add an ID for a server model that discovery omits; configure the server URL and measured tier with commandem model."
        }
        return "Discovered models remain provider-owned. Custom IDs, ordering, aliases, and visibility are your overlay and survive catalog refreshes."
    }

    private var selectedModelValue: String {
        if isGlobal { return ChatModelPrefs.globalModel(for: selectedAgent) }
        return ChatModelPrefs.explicitModel(for: scopeProject, agent: selectedAgent) ?? ""
    }
    private var effectiveModelForEffort: String {
        selectedModelValue.isEmpty ? ChatModelPrefs.globalModel(for: selectedAgent) : selectedModelValue
    }
    private var effectiveModeForDisclosure: String {
        let selected = defaultModeBinding.wrappedValue
        return selected.isEmpty ? ChatModePrefs.globalMode(for: selectedAgent) : selected
    }

    private var defaultAgentBinding: Binding<String> {
        Binding(get: {
            isGlobal ? ChatAgentPrefs.globalAgent : ChatAgentPrefs.explicitAgent(for: scopeProject) ?? ""
        }, set: { value in
            if isGlobal { setGlobalAgent(value) }
            else if value.isEmpty { ChatAgentPrefs.clearAgent(for: scopeProject) }
            else { ChatAgentPrefs.setAgent(value, for: scopeProject) }
            preferenceRevision += 1
        })
    }
    private var defaultModelBinding: Binding<String> {
        Binding(get: { selectedModelValue }, set: { value in
            if isGlobal { ChatModelPrefs.setGlobalModel(value, for: selectedAgent) }
            else if value.isEmpty { ChatModelPrefs.clearModel(for: scopeProject, agent: selectedAgent) }
            else { ChatModelPrefs.setModel(value, for: scopeProject, agent: selectedAgent) }
            preferenceRevision += 1
        })
    }
    private var defaultEffortBinding: Binding<String> {
        Binding(get: {
            if isGlobal { return ChatEffortPrefs.globalEffort(for: selectedAgent) }
            return ChatEffortPrefs.explicitEffort(for: scopeProject, agent: selectedAgent) ?? ""
        }, set: { value in
            if isGlobal { ChatEffortPrefs.setGlobalEffort(value, for: selectedAgent) }
            else if value.isEmpty { ChatEffortPrefs.clearEffort(for: scopeProject, agent: selectedAgent) }
            else { ChatEffortPrefs.setEffort(value, for: scopeProject, agent: selectedAgent) }
            preferenceRevision += 1
        })
    }
    private var defaultModeBinding: Binding<String> {
        Binding(get: {
            if isGlobal { return ChatModePrefs.globalMode(for: selectedAgent) }
            return ChatModePrefs.explicitMode(for: scopeProject, agent: selectedAgent) ?? ""
        }, set: { value in
            if isGlobal { ChatModePrefs.setGlobalMode(value, for: selectedAgent) }
            else if value.isEmpty { ChatModePrefs.clearMode(for: scopeProject, agent: selectedAgent) }
            else { ChatModePrefs.setMode(value, for: scopeProject, agent: selectedAgent) }
            preferenceRevision += 1
        })
    }

    private func modelLabel(_ model: String) -> String {
        ChatProviderModels.label(model, agent: selectedAgent, preferencesRaw: catalogRaw,
                                 discoveredLabel: ChatProviderModels.discoveredCatalog(for: selectedAgent)?.labels(for: effectiveAgentAccount)[model])
    }
    private func effortLabel(_ effort: String) -> String {
        effort == "default" ? "Provider default" : effort.capitalized
    }
    private func modelIsSelected(_ model: String) -> Bool {
        let effective = selectedModelValue.isEmpty
            ? ChatModelPrefs.globalModel(for: selectedAgent) : selectedModelValue
        return effective == model
    }
    private func useModel(_ model: String) {
        if isGlobal { ChatModelPrefs.setGlobalModel(model, for: selectedAgent) }
        else { ChatModelPrefs.setModel(model, for: scopeProject, agent: selectedAgent) }
        preferenceRevision += 1
    }
    /// "Chat with it": makes `model` the default Local agent+model for the
    /// current scope (the same two writes "Use globally"/"Set agent" already
    /// make separately), then closes Settings so the user lands back on the
    /// Chat tab with it selected.
    private func chatWithModel(_ model: String) {
        useModel(model)
        if isGlobal { setGlobalAgent("local") }
        else { ChatAgentPrefs.setAgent("local", for: scopeProject) }
        preferenceRevision += 1
        dismiss()
    }
    private func aliasBinding(_ model: String) -> Binding<String> {
        Binding(get: { providerConfig.aliases[model] ?? "" }, set: { alias in
            mutateProvider { provider in
                let clean = alias.trimmingCharacters(in: .whitespacesAndNewlines)
                if clean.isEmpty { provider.aliases.removeValue(forKey: model) }
                else { provider.aliases[model] = alias }
            }
        })
    }

    private func setAgentVisible(_ visible: Bool) {
        if !visible, AgentModelPreferences.isAgentVisible(selectedAgent, raw: catalogRaw),
           visibleAgents.count == 1 { return }
        var config = AgentModelPreferences.decode(catalogRaw)
        config.hiddenAgents.removeAll { $0 == selectedAgent }
        if !visible { config.hiddenAgents.append(selectedAgent) }
        catalogRaw = AgentModelPreferences.encode(config)
        if !visible, ChatAgentPrefs.globalAgent == selectedAgent,
           let replacement = AgentModelPreferences.visibleAgents(raw: catalogRaw).first {
            setGlobalAgent(replacement)
        }
    }
    private func moveAgent(_ delta: Int) {
        var config = AgentModelPreferences.decode(catalogRaw)
        var order = orderedAgents
        guard let index = order.firstIndex(of: selectedAgent) else { return }
        let destination = index + delta
        guard order.indices.contains(destination) else { return }
        order.swapAt(index, destination)
        config.agentOrder = order
        catalogRaw = AgentModelPreferences.encode(config)
    }
    private func setModelVisible(_ model: String, visible: Bool) {
        guard model != "default" else { return }
        mutateProvider { provider in
            provider.hiddenModels.removeAll { $0 == model }
            if !visible { provider.hiddenModels.append(model) }
        }
    }
    private func moveModel(_ model: String, by delta: Int) {
        guard model != "default" else { return }
        var movable = allModels.filter { $0 != "default" }
        guard let index = movable.firstIndex(of: model) else { return }
        let destination = index + delta
        guard movable.indices.contains(destination) else { return }
        movable.swapAt(index, destination)
        mutateProvider { $0.modelOrder = ["default"] + movable }
    }
    private func addCustomModel() {
        let model = newModel.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !model.isEmpty, model != "default" else { return }
        mutateProvider { provider in
            if !provider.customModels.contains(model) { provider.customModels.append(model) }
            provider.hiddenModels.removeAll { $0 == model }
            if !provider.modelOrder.contains(model) { provider.modelOrder.append(model) }
        }
        newModel = ""
    }
    private func removeCustomModel(_ model: String) {
        mutateProvider { provider in
            provider.customModels.removeAll { $0 == model }
            provider.modelOrder.removeAll { $0 == model }
            provider.hiddenModels.removeAll { $0 == model }
            provider.aliases.removeValue(forKey: model)
        }
    }
    private func mutateProvider(_ change: (inout AgentModelCatalogConfig.Provider) -> Void) {
        var config = AgentModelPreferences.decode(catalogRaw)
        var provider = config.providers[selectedAgent] ?? .init()
        change(&provider)
        config.providers[selectedAgent] = provider
        catalogRaw = AgentModelPreferences.encode(config)
    }

    private func setGlobalAgent(_ agent: String) {
        ChatAgentPrefs.setGlobalAgent(agent)
        let path = commandemPath
        Task.detached(priority: .utility) {
            _ = await CommandemExec.capture(commandemPath: path, ["prefs", "agent", agent])
        }
    }

    @MainActor private func loadLocalProfile() async {
        guard let commandemPath else { return }
        let modelResult = await CommandemExec.capture(commandemPath: commandemPath, ["model", "--json"])
        if modelResult.ok, let data = modelResult.output.data(using: .utf8) {
            struct ModelEnvelope: Decodable { let server: String; let current: String }
            if let envelope = try? JSONDecoder().decode(ModelEnvelope.self, from: data) {
                localServer = envelope.server
                localProfileModel = envelope.current
            }
        }
        let prefsResult = await CommandemExec.capture(commandemPath: commandemPath, ["prefs", "--json"])
        if prefsResult.ok, let data = prefsResult.output.data(using: .utf8) {
            struct PrefEnvelope: Decodable {
                struct Settings: Decodable { let localLlmTier: String? }
                let settings: Settings
            }
            let decoder = JSONDecoder(); decoder.keyDecodingStrategy = .convertFromSnakeCase
            if let envelope = try? decoder.decode(PrefEnvelope.self, from: data) {
                localTier = envelope.settings.localLlmTier ?? ""
            }
        }
    }

    @MainActor private func saveLocalProfile() async {
        guard let commandemPath else {
            localProfileStatus = "Commandem CLI is unavailable."
            return
        }
        let model = localProfileModel.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !model.isEmpty else { return }
        localProfileBusy = true
        defer { localProfileBusy = false }
        var args = ["model", model, "--force"]
        let url = localServer.trimmingCharacters(in: .whitespacesAndNewlines)
        if !url.isEmpty { args += ["--url", url] }
        if !localTier.isEmpty { args += ["--tier", localTier] }
        let result = await CommandemExec.capture(commandemPath: commandemPath, args)
        guard result.ok else {
            localProfileStatus = result.output.trimmingCharacters(in: .whitespacesAndNewlines)
            return
        }
        ChatModelPrefs.setGlobalModel(model, for: "local")
        var config = AgentModelPreferences.decode(catalogRaw)
        var provider = config.providers["local"] ?? .init()
        if !provider.customModels.contains(model) { provider.customModels.append(model) }
        provider.hiddenModels.removeAll { $0 == model }
        if !provider.modelOrder.contains(model) { provider.modelOrder.append(model) }
        config.providers["local"] = provider
        catalogRaw = AgentModelPreferences.encode(config)
        localProfileStatus = "Saved for the CLI and app."
        await ChatProviderModels.refreshLocal(commandemPath: commandemPath, force: true)
        preferenceRevision += 1
    }
}
