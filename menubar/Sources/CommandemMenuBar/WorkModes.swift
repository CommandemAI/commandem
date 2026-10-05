import Foundation
import SwiftUI

enum PrivacyMode: String, Codable, CaseIterable, Identifiable {
    case standard
    case incognito
    case strict

    var id: String { rawValue }
    var label: String {
        switch self {
        case .standard: "Standard"
        case .incognito: "Incognito"
        case .strict: "Strict Privacy"
        }
    }
    var symbol: String {
        switch self {
        case .standard: "shield"
        case .incognito: "eye.slash"
        case .strict: "lock.shield.fill"
        }
    }
    var usesEphemeralRetention: Bool { self != .standard }
    var explanation: String {
        switch self {
        case .standard:
            "Normal local history. The project Data Use Gate still applies."
        case .incognito:
            "Fresh session; Commandem-owned conversation artifacts are purged when it ends."
        case .strict:
            "Incognito retention plus a no-training or local Profile. Unknown and training-eligible Profiles are blocked."
        }
    }

    func isSupported(agent: String) -> Bool {
        self == .standard || agent == "claude"
    }
}

enum PrivacyModePrefs {
    static let globalKey = "commandem.privacyMode"
    static func projectKey(_ project: String) -> String { "commandem.privacyMode.project." + project }
    static func paneKey(_ key: String) -> String { "commandem.privacyMode.pane." + key }

    static func effective(project: String? = nil, paneKey: String? = nil,
                          defaults: UserDefaults = .standard) -> PrivacyMode {
        let raw = paneKey.flatMap { defaults.string(forKey: self.paneKey($0)) }
            ?? project.flatMap { defaults.string(forKey: projectKey($0)) }
            ?? defaults.string(forKey: globalKey)
            ?? PrivacyMode.standard.rawValue
        return PrivacyMode(rawValue: raw) ?? .standard
    }

    static func set(_ mode: PrivacyMode, project: String? = nil, paneKey: String? = nil,
                    defaults: UserDefaults = .standard) {
        if let paneKey { defaults.set(mode.rawValue, forKey: self.paneKey(paneKey)) }
        else if let project { defaults.set(mode.rawValue, forKey: projectKey(project)) }
        else { defaults.set(mode.rawValue, forKey: globalKey) }
        NotificationCenter.default.post(name: .commandemPrivacyModeChanged, object: mode.rawValue)
    }
}

/// A Loadout is a reusable execution setup, distinct from an account profile.
/// Account profiles own credentials; Loadouts only remember a provider
/// account's non-secret name. The WorkMode type and storage keys remain for
/// compatibility with already-saved configurations.
struct WorkMode: Codable, Equatable, Identifiable {
    var id: String
    var name: String
    var symbol: String
    var summary: String
    var builtIn: Bool

    // Interactive chat routing.
    var agent: String
    var model: String
    var effort: String
    var account: String
    // Unattended roles can span providers, so their Profile choices cannot be
    // represented by the interactive agent's single account field. Fallbacks
    // are declarations only; the runtime receipts any identity switch.
    var providerAccounts: [String: String]
    var providerFallbackAccounts: [String: String]
    var permissionMode: String

    // Fleet routing. Values use the same agent/model@effort spelling as
    // `commandem roles set`; taskRoles maps task kind -> role.
    var roleBindings: [String: String]
    var taskRoles: [String: String]

    // Security + chat behavior. Persona is applied only at app scope because
    // today it changes fleet-wide directives and policy.
    var persona: String
    var autonomy: String
    var allowElevated: Bool
    var allowOverride: Bool
    var privacyMode: PrivacyMode
    var showThinking: Bool
    var suggestions: Bool
    var smartReplies: Bool

    // App-scoped presentation and audio.
    var themePreset: String
    var statusPalette: String
    var controlDensity: String
    var voiceID: String
    var speechRate: Double
    var speechVolume: Double
    var autoReadResponses: Bool
    var microphoneUID: String

    // A named tool shelf. Plugins and recipes are invoked explicitly, and MCP
    // attachment remains project-owned, so applying a mode records the shelf
    // for discovery/context without mutating or deleting provider config.
    var integrations: [String]
    var shortcuts: [String: String]

    init(id: String = UUID().uuidString, name: String, symbol: String = "slider.horizontal.3",
         summary: String = "", builtIn: Bool = false, agent: String = "claude",
         model: String = "default", effort: String = "default", account: String = "default",
         providerAccounts: [String: String] = [:], providerFallbackAccounts: [String: String] = [:],
         permissionMode: String = "bypassPermissions", roleBindings: [String: String] = [:],
         taskRoles: [String: String] = [:], persona: String = "balanced",
         autonomy: String = "guarded", allowElevated: Bool = false,
         allowOverride: Bool = false, privacyMode: PrivacyMode = .standard,
         showThinking: Bool = true,
         suggestions: Bool = true, smartReplies: Bool = false,
         themePreset: String = "system", statusPalette: String = "standard",
         controlDensity: String = ControlDensityPrefs.defaultName, voiceID: String = "",
         speechRate: Double = SpeechPlaybackPrefs.defaultRate,
         speechVolume: Double = SpeechPlaybackPrefs.defaultVolume,
         autoReadResponses: Bool = false,
         microphoneUID: String = "", integrations: [String] = [],
         shortcuts: [String: String] = [:]) {
        self.id = id; self.name = name; self.symbol = symbol; self.summary = summary
        self.builtIn = builtIn; self.agent = agent; self.model = model; self.effort = effort
        self.account = account; self.providerAccounts = providerAccounts
        self.providerFallbackAccounts = providerFallbackAccounts
        self.permissionMode = permissionMode
        self.roleBindings = roleBindings; self.taskRoles = taskRoles; self.persona = persona
        self.autonomy = autonomy; self.allowElevated = allowElevated
        self.allowOverride = allowOverride; self.privacyMode = privacyMode
        self.showThinking = showThinking
        self.suggestions = suggestions; self.smartReplies = smartReplies
        self.themePreset = themePreset; self.statusPalette = statusPalette
        self.controlDensity = controlDensity; self.voiceID = voiceID
        self.speechRate = speechRate; self.speechVolume = speechVolume
        self.autoReadResponses = autoReadResponses
        self.microphoneUID = microphoneUID; self.integrations = integrations
        self.shortcuts = shortcuts
    }

    enum CodingKeys: String, CodingKey {
        case id, name, symbol, summary, builtIn, agent, model, effort, account
        case providerAccounts, providerFallbackAccounts, permissionMode
        case roleBindings, taskRoles, persona, autonomy, allowElevated, allowOverride, privacyMode
        case showThinking, suggestions, smartReplies, themePreset, statusPalette, controlDensity
        case voiceID, speechRate, speechVolume, autoReadResponses, microphoneUID, integrations, shortcuts
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? UUID().uuidString
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? "Loadout"
        symbol = try c.decodeIfPresent(String.self, forKey: .symbol) ?? "slider.horizontal.3"
        summary = try c.decodeIfPresent(String.self, forKey: .summary) ?? ""
        builtIn = try c.decodeIfPresent(Bool.self, forKey: .builtIn) ?? false
        agent = try c.decodeIfPresent(String.self, forKey: .agent) ?? "claude"
        model = try c.decodeIfPresent(String.self, forKey: .model) ?? "default"
        effort = try c.decodeIfPresent(String.self, forKey: .effort) ?? "default"
        account = try c.decodeIfPresent(String.self, forKey: .account) ?? "default"
        providerAccounts = try c.decodeIfPresent([String: String].self, forKey: .providerAccounts) ?? [:]
        providerFallbackAccounts = try c.decodeIfPresent([String: String].self, forKey: .providerFallbackAccounts) ?? [:]
        permissionMode = try c.decodeIfPresent(String.self, forKey: .permissionMode) ?? "default"
        roleBindings = try c.decodeIfPresent([String: String].self, forKey: .roleBindings) ?? [:]
        taskRoles = try c.decodeIfPresent([String: String].self, forKey: .taskRoles) ?? [:]
        persona = try c.decodeIfPresent(String.self, forKey: .persona) ?? "balanced"
        autonomy = try c.decodeIfPresent(String.self, forKey: .autonomy) ?? "guarded"
        allowElevated = try c.decodeIfPresent(Bool.self, forKey: .allowElevated) ?? false
        allowOverride = try c.decodeIfPresent(Bool.self, forKey: .allowOverride) ?? false
        privacyMode = try c.decodeIfPresent(PrivacyMode.self, forKey: .privacyMode) ?? .standard
        showThinking = try c.decodeIfPresent(Bool.self, forKey: .showThinking) ?? true
        suggestions = try c.decodeIfPresent(Bool.self, forKey: .suggestions) ?? true
        smartReplies = try c.decodeIfPresent(Bool.self, forKey: .smartReplies) ?? false
        themePreset = try c.decodeIfPresent(String.self, forKey: .themePreset) ?? "system"
        statusPalette = try c.decodeIfPresent(String.self, forKey: .statusPalette) ?? "standard"
        controlDensity = try c.decodeIfPresent(String.self, forKey: .controlDensity) ?? ControlDensityPrefs.defaultName
        voiceID = try c.decodeIfPresent(String.self, forKey: .voiceID) ?? ""
        speechRate = try c.decodeIfPresent(Double.self, forKey: .speechRate) ?? SpeechPlaybackPrefs.defaultRate
        speechVolume = try c.decodeIfPresent(Double.self, forKey: .speechVolume) ?? SpeechPlaybackPrefs.defaultVolume
        autoReadResponses = try c.decodeIfPresent(Bool.self, forKey: .autoReadResponses) ?? false
        microphoneUID = try c.decodeIfPresent(String.self, forKey: .microphoneUID) ?? ""
        integrations = try c.decodeIfPresent([String].self, forKey: .integrations) ?? []
        shortcuts = try c.decodeIfPresent([String: String].self, forKey: .shortcuts) ?? [:]
    }

    func dispatchAccount(for provider: String) -> String {
        if let configured = providerAccounts[provider] { return configured }
        // Preserve existing custom Loadouts: their original single Profile is
        // also the unattended choice when a role uses that same provider.
        if provider == agent && account != "default" { return account }
        return ""
    }

    func dispatchFallbackAccount(for provider: String) -> String {
        providerFallbackAccounts[provider] ?? ""
    }
}

enum WorkModeScope: String, CaseIterable, Identifiable {
    case app, project
    var id: String { rawValue }
    var label: String { self == .app ? "Global defaults" : "One project" }
}

enum WorkModeStore {
    static let customKey = "commandem.workModes.custom"
    static let activeGlobalKey = "commandem.workModes.active.global"
    static let integrationGlobalKey = "commandem.workModes.integrations.global"

    static let builtIns: [WorkMode] = [
        WorkMode(id: "deep-research", name: "Deep Research", symbol: "books.vertical",
                 summary: "Careful research and planning with the strongest orchestrator.", builtIn: true,
                 agent: "claude", model: "opus", effort: "high", permissionMode: "plan",
                 roleBindings: ["super": "claude/opus@high", "worker": "claude/sonnet@medium", "research": "claude/opus@high"],
                 taskRoles: ["plan": "super", "review": "super", "implement": "worker", "research": "research", "trivial": "trivial"],
                 persona: "balanced", autonomy: "guarded", themePreset: "midnight",
                 integrations: ["web research", "MCP knowledge sources", "research recipes"]),
        WorkMode(id: "fast-coding", name: "Fast Coding", symbol: "bolt.fill",
                 summary: "A capable worker with guarded automation and concise UI.", builtIn: true,
                 agent: "codex", model: "default", effort: "medium", permissionMode: "bypassPermissions",
                 roleBindings: ["super": "claude/opus@medium", "worker": "codex@medium", "research": "claude/haiku@low"],
                 taskRoles: ["plan": "super", "review": "super", "implement": "worker", "research": "research", "trivial": "trivial"],
                 persona: "solo", autonomy: "guarded", showThinking: true,
                 themePreset: "system", controlDensity: "compact",
                 integrations: ["developer MCP servers", "implementation recipes"]),
        WorkMode(id: "private-local", name: "Private / Local", symbol: "lock.shield",
                 summary: "Local model, restrictive permissions, and minimal outward access.", builtIn: true,
                 agent: "local", model: "default", effort: "default", permissionMode: "default",
                 roleBindings: ["super": "local", "worker": "local", "research": "local"],
                 taskRoles: ["plan": "super", "review": "super", "implement": "worker", "research": "research", "trivial": "trivial"],
                 persona: "regulated", autonomy: "standard", suggestions: false,
                 themePreset: "graphite", integrations: []),
        WorkMode(id: "release-review", name: "Release Review", symbol: "checkmark.seal",
                 summary: "Read-first review posture with strong planning and audit roles.", builtIn: true,
                 agent: "claude", model: "opus", effort: "xhigh", permissionMode: "plan",
                 roleBindings: ["super": "claude/opus@xhigh", "worker": "codex@high", "research": "claude/sonnet@high"],
                 taskRoles: ["plan": "super", "review": "super", "implement": "worker", "research": "research", "trivial": "trivial"],
                 persona: "oss", autonomy: "standard", allowElevated: false,
                 themePreset: "hc-dark", statusPalette: "colorBlind",
                 integrations: ["release recipes", "GitHub tools"])
    ]

    static func custom(defaults: UserDefaults = .standard) -> [WorkMode] {
        guard let data = defaults.data(forKey: customKey),
              let modes = try? JSONDecoder().decode([WorkMode].self, from: data) else { return [] }
        return modes.map { mode in var m = mode; m.builtIn = false; return m }
    }

    static func all(defaults: UserDefaults = .standard) -> [WorkMode] { builtIns + custom(defaults: defaults) }

    static func loadouts(provider: String, account: String,
                         defaults: UserDefaults = .standard) -> [WorkMode] {
        let target = account.isEmpty ? "default" : account
        return all(defaults: defaults).filter {
            ($0.agent == provider && ($0.account.isEmpty ? "default" : $0.account) == target)
                || $0.providerAccounts[provider] == target
                || $0.providerFallbackAccounts[provider] == target
        }
    }

    /// Account removal must not leave a saved Loadout pointing at a profile
    /// that can no longer be selected. Built-ins use the inherited account;
    /// only user-owned Loadouts can require migration.
    @discardableResult
    static func replaceAccountReferences(provider: String, account: String,
                                         with replacement: String = "default",
                                         defaults: UserDefaults = .standard) -> Int {
        var modes = custom(defaults: defaults)
        var changed = 0
        for index in modes.indices {
            var touched = false
            if modes[index].agent == provider && modes[index].account == account {
                modes[index].account = replacement
                touched = true
            }
            if modes[index].providerAccounts[provider] == account {
                modes[index].providerAccounts[provider] = replacement
                touched = true
            }
            if modes[index].providerFallbackAccounts[provider] == account {
                modes[index].providerFallbackAccounts.removeValue(forKey: provider)
                touched = true
            }
            if touched { changed += 1 }
        }
        guard changed > 0 else { return 0 }
        saveCustom(modes, defaults: defaults)
        NotificationCenter.default.post(name: .commandemWorkModeChanged, object: nil)
        return changed
    }

    static func saveCustom(_ modes: [WorkMode], defaults: UserDefaults = .standard) {
        let clean = modes.map { mode -> WorkMode in var m = mode; m.builtIn = false; return m }
        if let data = try? JSONEncoder().encode(clean) { defaults.set(data, forKey: customKey) }
    }

    static func projectActiveKey(_ project: String) -> String { "commandem.workModes.active.project." + project }
    static func paneActiveKey(_ key: String) -> String { "commandem.workModes.active.pane." + key }
    static func integrationProjectKey(_ project: String) -> String { "commandem.workModes.integrations.project." + project }
    static func integrationPaneKey(_ key: String) -> String { "commandem.workModes.integrations.pane." + key }

    static func activeID(project: String? = nil, paneKey: String? = nil,
                         defaults: UserDefaults = .standard) -> String? {
        if let paneKey, let value = defaults.string(forKey: paneActiveKey(paneKey)) { return value }
        if let project, let value = defaults.string(forKey: projectActiveKey(project)) { return value }
        return defaults.string(forKey: activeGlobalKey)
    }

    static func shortcutSnapshot(defaults: UserDefaults = .standard) -> [String: String] {
        var result: [String: String] = [:]
        for action in KBAction.allCases {
            result[KeyBindingsPrefs.storeKey(action)] = KeyBindingsPrefs.binding(for: action).serialized
        }
        for action in KBCommandAction.all {
            result[KBCommandPrefs.storeKey(action)] = KBCommandPrefs.binding(for: action)?.serialized ?? ""
        }
        return result
    }
}

struct WorkModeApplyPlan: Equatable {
    var commands: [[String]]
    var appliesAppPresentation: Bool
    var warning: String?
}

enum WorkModeApplier {
    static func plan(_ mode: WorkMode, scope: WorkModeScope, project: String) -> WorkModeApplyPlan {
        var commands: [[String]] = []
        for role in ["super", "worker", "research"] {
            guard let value = mode.roleBindings[role], !value.isEmpty else { continue }
            let provider = roleProvider(value)
            var command = ["roles", "set", role, value]
            let account = mode.dispatchAccount(for: provider)
            let fallback = mode.dispatchFallbackAccount(for: provider)
            if !account.isEmpty { command += ["--account", account] }
            if !fallback.isEmpty { command += ["--fallback-account", fallback] }
            if scope == .project { command.append(project) }
            commands.append(command)
        }
        for kind in ["plan", "review", "implement", "research", "trivial"] {
            guard let value = mode.taskRoles[kind], !value.isEmpty else { continue }
            commands.append(["roles", "set-task", kind, value] + (scope == .project ? [project] : []))
        }
        if scope == .app {
            if !mode.persona.isEmpty {
                commands.append(["persona", "apply", mode.persona, "--yes"])
            }
            // Keep CLI automation and app chats on the same permission posture.
            // Persona owns a baseline autonomy posture; the Loadout's explicit
            // value follows it and therefore wins intentionally.
            commands.append(["prefs", "--set", "autonomy", mode.autonomy])
            commands.append(["prefs", "--set", "default_mode", mode.permissionMode])
        }
        return WorkModeApplyPlan(
            commands: commands,
            appliesAppPresentation: scope == .app,
            warning: scope == .project && !mode.persona.isEmpty
                ? "The guardrail profile and app appearance remain global; this project received routing and chat defaults only."
                : nil)
    }

    private static func roleProvider(_ binding: String) -> String {
        let core = binding.split(separator: ";", maxSplits: 1).first.map(String.init) ?? binding
        let beforeModel = core.split(separator: "/", maxSplits: 1).first.map(String.init) ?? core
        return beforeModel.split(separator: "@", maxSplits: 1).first.map(String.init) ?? beforeModel
    }

    @MainActor static func apply(_ mode: WorkMode, scope: WorkModeScope, project: String,
                                 commandemPath: String?) async -> String? {
        guard scope == .app || !project.isEmpty else { return "Choose a project." }
        let applyPlan = plan(mode, scope: scope, project: project)
        for args in applyPlan.commands {
            let result = await CommandemExec.capture(commandemPath: commandemPath, args)
            guard result.ok else { return result.combined.isEmpty ? "Could not apply (mode.name)." : result.combined }
        }

        let d = UserDefaults.standard
        if scope == .app {
            ChatAgentPrefs.setGlobalAgent(mode.agent)
            ChatModelPrefs.setGlobalModel(mode.model, for: mode.agent)
            ChatEffortPrefs.setGlobalEffort(mode.effort, for: mode.agent)
            ChatModePrefs.setGlobalMode(mode.permissionMode, for: mode.agent)
            if AgentAccountPrefs.supports(mode.agent) { AgentAccountPrefs.setGlobal(mode.account, agent: mode.agent) }
            d.set(mode.autonomy, forKey: "commandem.chatAutonomy")
            d.set(mode.allowElevated, forKey: "commandem.chatAllowElevated")
            d.set(mode.allowOverride, forKey: "commandem.chatAllowOverride")
            PrivacyModePrefs.set(mode.privacyMode, defaults: d)
            d.set(mode.showThinking, forKey: ChatAppearancePrefs.showThinkingKey)
            d.set(mode.suggestions, forKey: "commandem.chatSuggestions")
            d.set(mode.smartReplies, forKey: "commandem.chatSmartReplies")
            if let theme = ThemeCatalog.byID(mode.themePreset) { ThemePrefs.apply(theme) }
            d.set(mode.statusPalette, forKey: StatusPalette.styleKey)
            d.set(mode.controlDensity, forKey: ControlDensityPrefs.key)
            d.set(mode.voiceID, forKey: SpeechPlaybackPrefs.voiceKey)
            d.set(mode.speechRate, forKey: SpeechPlaybackPrefs.rateKey)
            d.set(mode.speechVolume, forKey: SpeechPlaybackPrefs.volumeKey)
            d.set(mode.autoReadResponses, forKey: SpeechPlaybackPrefs.autoReadKey)
            d.set(mode.microphoneUID, forKey: micDeviceUIDKey)
            for (key, value) in mode.shortcuts { d.set(value, forKey: key) }
            d.set(mode.integrations, forKey: WorkModeStore.integrationGlobalKey)
            d.set(mode.id, forKey: WorkModeStore.activeGlobalKey)
        } else {
            ChatAgentPrefs.setAgent(mode.agent, for: project)
            ChatModelPrefs.setModel(mode.model, for: project, agent: mode.agent)
            ChatEffortPrefs.setEffort(mode.effort, for: project, agent: mode.agent)
            ChatModePrefs.setMode(mode.permissionMode, for: project, agent: mode.agent)
            if AgentAccountPrefs.supports(mode.agent) {
                AgentAccountPrefs.set(mode.account, agent: mode.agent, for: project)
            }
            PrivacyModePrefs.set(mode.privacyMode, project: project, defaults: d)
            d.set(mode.integrations, forKey: WorkModeStore.integrationProjectKey(project))
            d.set(mode.id, forKey: WorkModeStore.projectActiveKey(project))
        }
        NotificationCenter.default.post(name: .commandemWorkModeChanged, object: mode.id)
        return applyPlan.warning
    }
}

extension Notification.Name {
    static let commandemWorkModeChanged = Notification.Name("CommandemWorkModeChanged")
    static let commandemPrivacyModeChanged = Notification.Name("CommandemPrivacyModeChanged")
}

struct WorkModesManagerView: View {
    let projects: [String]
    let commandemPath: String?
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Label("Loadouts", systemImage: "slider.horizontal.3")
                    .font(.headline)
                Text("Reusable agent, model, account, permission, and tool setups")
                    .font(.caption).foregroundStyle(.secondary)
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            Divider()
            WorkModesSettingsView(projects: projects, commandemPath: commandemPath)
        }
        .frame(minWidth: 760, idealWidth: 860, minHeight: 600, idealHeight: 720)
        .background(Color(nsColor: .windowBackgroundColor))
    }
}

struct WorkModesSettingsView: View {
    let projects: [String]
    let commandemPath: String?
    @State private var customModes: [WorkMode] = WorkModeStore.custom()
    @State private var selectedID = WorkModeStore.builtIns.first?.id ?? ""
    @State private var draft = WorkModeStore.builtIns.first!
    @State private var scope: WorkModeScope = .app
    @State private var project = ""
    @State private var status = ""
    @State private var applying = false
    @AppStorage(AgentModelPreferences.key) private var catalogRaw = ""

    private var modes: [WorkMode] { WorkModeStore.builtIns + customModes }
    private var agents: [String] { AgentModelPreferences.visibleAgents(raw: catalogRaw, selected: draft.agent) }
    private var models: [String] {
        ChatProviderModels.models(for: draft.agent, selected: draft.model, preferencesRaw: catalogRaw,
                                  account: draft.account)
    }
    private var accounts: [AgentAccountProfiles.Account] {
        var values = AgentAccountProfiles.accounts(for: draft.agent)
        if !values.contains(where: { $0.name == draft.account }) {
            values.append(.init(name: draft.account, managed: false))
        }
        return values
    }

    var body: some View {
        HSplitView {
            VStack(alignment: .leading, spacing: 8) {
                List(selection: $selectedID) {
                    Section("Built in") {
                        ForEach(WorkModeStore.builtIns) { row in modeLabel(row).tag(row.id) }
                    }
                    if !customModes.isEmpty {
                        Section("Custom") { ForEach(customModes) { row in modeLabel(row).tag(row.id) } }
                    }
                }
                HStack {
                    Button { duplicateDraft() } label: { Label("New", systemImage: "plus") }
                    Spacer()
                    if !draft.builtIn {
                        Button(role: .destructive) { deleteDraft() } label: { Image(systemName: "trash") }
                    }
                }.padding(.horizontal, 8).padding(.bottom, 8)
            }
            .frame(minWidth: 185, idealWidth: 210, maxWidth: 230)

            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    editorHeader
                    routingEditor
                    securityEditor
                    appEditor
                    integrationsEditor
                    applyEditor
                }
                .padding(16)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(minWidth: 430)
        }
        .frame(minHeight: 540)
        .onChange(of: selectedID) { _, value in load(value) }
        .onAppear {
            if project.isEmpty { project = projects.sorted().first ?? "" }
            load(selectedID)
        }
        .task(id: draft.agent) {
            guard AgentAccountProfiles.supports(draft.agent) else { return }
            await AgentAccountProfiles.refresh(draft.agent, commandemPath: commandemPath)
            if draft.agent == "codex" {
                await ChatProviderModels.refreshCodex(commandemPath: commandemPath, account: draft.account)
            }
        }
    }

    private func modeLabel(_ row: WorkMode) -> some View {
        Label {
            VStack(alignment: .leading, spacing: 1) {
                Text(row.name)
                Text("\(ChatAgentPrefs.label(row.agent)) · \(ChatModePrefs.providerLabel(row.permissionMode, agent: row.agent))")
                    .font(.caption2).foregroundStyle(.secondary)
            }
        } icon: { Image(systemName: row.symbol) }
    }

    private var editorHeader: some View {
        GroupBox("Loadout") {
            VStack(alignment: .leading, spacing: 8) {
                TextField("Name", text: $draft.name).disabled(draft.builtIn)
                TextField("What this mode is for", text: $draft.summary).disabled(draft.builtIn)
                HStack {
                    if draft.builtIn { Text("Built-in Loadouts are stable templates. Duplicate one to customize it.").font(.caption).foregroundStyle(.secondary) }
                    Spacer()
                    if draft.builtIn { Button("Duplicate…") { duplicateDraft() } }
                    else { Button("Save changes") { saveDraft() } }
                }
            }.padding(8)
        }
    }

    private var routingEditor: some View {
        GroupBox("Agent routing") {
            VStack(alignment: .leading, spacing: 10) {
                Picker("Interactive agent", selection: $draft.agent) {
                    ForEach(agents, id: \.self) { Text(ChatAgentPrefs.label($0)).tag($0) }
                }.onChange(of: draft.agent) { _, value in
                    draft.model = "default"; draft.effort = "default"
                    draft.permissionMode = ChatModePrefs.globalMode(for: value)
                    draft.account = "default"
                }
                Picker("Model", selection: $draft.model) {
                    ForEach(models, id: \.self) { Text(ChatProviderModels.label($0, agent: draft.agent, preferencesRaw: catalogRaw)).tag($0) }
                }
                Picker("Effort", selection: $draft.effort) {
                    ForEach(ChatProviderModels.efforts(for: draft.agent, model: draft.model, account: draft.account), id: \.self) {
                        Text($0.isEmpty ? "default" : $0).tag($0)
                    }
                }
                if AgentAccountProfiles.supports(draft.agent) {
                    Picker("Account profile", selection: $draft.account) {
                        ForEach(accounts) { Text($0.name).tag($0.name) }
                    }
                    Text("Stores the profile name only. Authentication remains in the provider-owned profile.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                Divider()
                ForEach(["super", "worker", "research"], id: \.self) { role in
                    HStack {
                        Text(role.capitalized).frame(width: 72, alignment: .leading)
                        TextField("agent/model@effort", text: dictionaryBinding($draft.roleBindings, role))
                    }
                }
                Divider()
                Text("Unattended Profiles").font(.subheadline.weight(.semibold))
                Grid(alignment: .leading, horizontalSpacing: 12, verticalSpacing: 8) {
                    ForEach(["claude", "codex", "gemini"], id: \.self) { provider in
                        GridRow {
                            Text(ChatAgentPrefs.label(provider))
                            Picker("Primary", selection: dictionaryBinding($draft.providerAccounts, provider)) {
                                Text("Role default").tag("")
                                ForEach(dispatchAccounts(provider: provider,
                                                         selected: draft.providerAccounts[provider] ?? "")) {
                                    Text($0.name).tag($0.name)
                                }
                            }.labelsHidden()
                            Picker("Fallback", selection: dictionaryBinding($draft.providerFallbackAccounts, provider)) {
                                Text("No failover").tag("")
                                ForEach(dispatchAccounts(provider: provider,
                                                         selected: draft.providerFallbackAccounts[provider] ?? "")) {
                                    Text($0.name).tag($0.name)
                                }
                            }.labelsHidden()
                        }
                    }
                }
                Grid(alignment: .leading, horizontalSpacing: 12, verticalSpacing: 8) {
                    ForEach(["plan", "review", "implement", "research", "trivial"], id: \.self) { task in
                        GridRow {
                            Text(task.capitalized)
                            Picker(task, selection: dictionaryBinding($draft.taskRoles, task)) {
                                ForEach(RolesSettingsPayload.roleNames, id: \.self) { Text($0).tag($0) }
                            }.labelsHidden()
                        }
                    }
                }
                Text("Role values use agent/model@effort. Profile names select provider-owned credentials; a fallback only authorizes a receipted retry after quota exhaustion.")
                    .font(.caption).foregroundStyle(.secondary)
            }.padding(8)
        }
    }

    private var securityEditor: some View {
        GroupBox("Security and chat") {
            VStack(alignment: .leading, spacing: 10) {
                Picker("Tool permissions", selection: $draft.permissionMode) {
                    ForEach(ChatModePrefs.modes(for: draft.agent), id: \.self) {
                        Text(ChatModePrefs.providerLabel($0, agent: draft.agent)).tag($0)
                    }
                }
                Picker("Security baseline", selection: $draft.persona) {
                    Text("Regulated").tag("regulated"); Text("Balanced").tag("balanced")
                    Text("Open-source maintainer").tag("oss"); Text("Solo / trusted").tag("solo")
                }
                Picker("Full-auto behavior", selection: $draft.autonomy) {
                    Text("Standard").tag("standard"); Text("Guarded").tag("guarded"); Text("Full").tag("full")
                }
                Toggle("Arm elevated commands", isOn: $draft.allowElevated)
                Toggle("Arm hard-floor override prompts", isOn: $draft.allowOverride)
                Picker("Privacy mode", selection: $draft.privacyMode) {
                    ForEach(PrivacyMode.allCases) { mode in
                        Text(mode.label).tag(mode)
                    }
                }
                Text(draft.privacyMode.explanation)
                    .font(.caption)
                    .foregroundStyle(draft.privacyMode.isSupported(agent: draft.agent)
                        ? Color.secondary : Color.orange)
                if !draft.privacyMode.isSupported(agent: draft.agent) {
                    Text("This provider has no verified Incognito adapter. Applying this Loadout will block rather than silently use standard retention.")
                        .font(.caption).foregroundStyle(.orange)
                }
                Toggle("Show thinking updates", isOn: $draft.showThinking)
                Toggle("Show suggestion chips", isOn: $draft.suggestions)
                Toggle("Generate smart replies", isOn: $draft.smartReplies)
                Text("Security baselines, elevated arms, and autonomy are fleet-wide and apply only to Global defaults. Tool permissions can apply per project or pane.")
                    .font(.caption).foregroundStyle(.secondary)
            }.padding(8)
        }
    }

    private var appEditor: some View {
        GroupBox("Interface, audio, and shortcuts") {
            VStack(alignment: .leading, spacing: 10) {
                Picker("Theme", selection: $draft.themePreset) {
                    ForEach(ThemeCatalog.all) { Text($0.name).tag($0.id) }
                }
                Picker("Status colors", selection: $draft.statusPalette) {
                    ForEach(StatusPaletteStyle.allCases) { Text($0.label).tag($0.rawValue) }
                }
                Picker("Control density", selection: $draft.controlDensity) {
                    Text("Compact").tag("compact"); Text("Regular").tag("regular"); Text("Large").tag("large")
                }
                TextField("Speech voice identifier (blank = system)", text: $draft.voiceID)
                Slider(value: $draft.speechVolume, in: 0...1) { Text("Speech volume") }
                Toggle("Automatically read completed responses", isOn: $draft.autoReadResponses)
                TextField("Microphone device UID (blank = system)", text: $draft.microphoneUID)
                HStack {
                    Text("Shortcuts: \(draft.shortcuts.count) captured")
                    Spacer()
                    Button("Capture current shortcuts") { draft.shortcuts = WorkModeStore.shortcutSnapshot() }
                    if !draft.shortcuts.isEmpty { Button("Clear") { draft.shortcuts = [:] } }
                }
                Text("These app-wide values are applied only to Global defaults.")
                    .font(.caption).foregroundStyle(.secondary)
            }.padding(8)
        }
    }

    private var integrationsEditor: some View {
        GroupBox("Preferred integrations") {
            VStack(alignment: .leading, spacing: 8) {
                TextField("MCP servers, plugins, and recipes (comma separated)", text: Binding(
                    get: { draft.integrations.joined(separator: ", ") },
                    set: { draft.integrations = $0.split(separator: ",").map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty } }))
                Text("A Loadout records the tool shelf you want for this context. It never installs code, copies tokens, or removes a project's .mcp.json entries when you switch Loadouts.")
                    .font(.caption).foregroundStyle(.secondary)
            }.padding(8)
        }
    }

    private var applyEditor: some View {
        GroupBox("Apply") {
            VStack(alignment: .leading, spacing: 10) {
                Picker("Scope", selection: $scope) {
                    ForEach(WorkModeScope.allCases) { Text($0.label).tag($0) }
                }.pickerStyle(.segmented)
                if scope == .project {
                    Picker("Project", selection: $project) {
                        ForEach(projects.sorted(), id: \.self) { Text($0).tag($0) }
                    }
                }
                HStack {
                    Button(applying ? "Applying…" : "Apply \(draft.name)") { applyDraft() }
                        .buttonStyle(.borderedProminent).disabled(applying || (scope == .project && project.isEmpty))
                    if !status.isEmpty { Text(status).font(.caption).foregroundStyle(status.hasPrefix("Could") ? .red : .secondary) }
                }
            }.padding(8)
        }
    }

    private func dictionaryBinding(_ source: Binding<[String: String]>, _ key: String) -> Binding<String> {
        Binding(get: { source.wrappedValue[key] ?? "" }, set: { source.wrappedValue[key] = $0 })
    }

    private func dispatchAccounts(provider: String, selected: String) -> [AgentAccountProfiles.Account] {
        var values = AgentAccountProfiles.accounts(for: provider)
        if !selected.isEmpty && !values.contains(where: { $0.name == selected }) {
            values.append(.init(name: selected, managed: false))
        }
        return values
    }

    private func load(_ id: String) {
        guard let row = modes.first(where: { $0.id == id }) else { return }
        draft = row; status = ""
    }
    private func duplicateDraft() {
        var copy = draft
        copy.id = UUID().uuidString; copy.name += " Copy"; copy.builtIn = false
        customModes.append(copy); WorkModeStore.saveCustom(customModes)
        selectedID = copy.id; draft = copy
        NotificationCenter.default.post(name: .commandemWorkModeChanged, object: copy.id)
    }
    private func saveDraft() {
        guard let i = customModes.firstIndex(where: { $0.id == draft.id }) else { return }
        customModes[i] = draft; WorkModeStore.saveCustom(customModes); status = "Saved."
        NotificationCenter.default.post(name: .commandemWorkModeChanged, object: draft.id)
    }
    private func deleteDraft() {
        customModes.removeAll { $0.id == draft.id }; WorkModeStore.saveCustom(customModes)
        selectedID = WorkModeStore.builtIns.first?.id ?? ""; load(selectedID)
        NotificationCenter.default.post(name: .commandemWorkModeChanged, object: nil)
    }
    private func applyDraft() {
        applying = true; status = ""
        Task { @MainActor in
            let warning = await WorkModeApplier.apply(draft, scope: scope, project: project,
                                                      commandemPath: commandemPath)
            status = warning ?? "Applied to \(scope == .app ? "global defaults" : project)."
            applying = false
        }
    }
}
