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
            "Incognito retention plus a no-training or local Account. Unknown and training-eligible Accounts are blocked."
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
                          defaults: UserDefaults = TestPrefsOverride.defaults) -> PrivacyMode {
        let raw = paneKey.flatMap { defaults.string(forKey: self.paneKey($0)) }
            ?? project.flatMap { defaults.string(forKey: projectKey($0)) }
            ?? defaults.string(forKey: globalKey)
            ?? PrivacyMode.standard.rawValue
        return PrivacyMode(rawValue: raw) ?? .standard
    }

    static func set(_ mode: PrivacyMode, project: String? = nil, paneKey: String? = nil,
                    defaults: UserDefaults = TestPrefsOverride.defaults) {
        if let paneKey { defaults.set(mode.rawValue, forKey: self.paneKey(paneKey)) }
        else if let project { defaults.set(mode.rawValue, forKey: projectKey(project)) }
        else { defaults.set(mode.rawValue, forKey: globalKey) }
        // Pane overrides belong to chat. Terminal tabs use project or app
        // privacy and retain the private interval until their buffer closes.
        if paneKey == nil, mode.usesEphemeralRetention {
            TerminalPersistence.enteredPrivateMode(project: project, defaults: defaults)
        }
        NotificationCenter.default.post(name: .commandemPrivacyModeChanged, object: mode.rawValue)
    }
}

enum WorkModeApplicationPolicy: String, Codable {
    case full
    case routingOnly
}

/// A Loadout is a reusable execution setup, distinct from an account profile.
/// Account profiles own credentials; Loadouts only remember a provider
/// account's non-secret name. The WorkMode type and storage keys remain for
/// compatibility with already-saved configurations.
struct WorkMode: Codable, Equatable, Identifiable {
    static func effortDisplayLabel(_ value: String) -> String {
        if value == "max" { return ChatEffortPrefs.label(value) }
        return value.isEmpty ? "default" : value
    }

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
    // Optional request for Commandem worker pools, distinct from model effort.
    var workerCount: Int?
    var applicationPolicy: WorkModeApplicationPolicy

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

    // How to ask this agent (guidance for the owner and delegating agents).
    // Optional and additive: an old saved Loadout decodes with none.
    var askNote: AskNote?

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
         shortcuts: [String: String] = [:], workerCount: Int? = nil,
         applicationPolicy: WorkModeApplicationPolicy = .full,
         askNote: AskNote? = nil) {
        self.askNote = askNote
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
        self.workerCount = workerCount
        self.applicationPolicy = applicationPolicy
    }

    enum CodingKeys: String, CodingKey {
        case id, name, symbol, summary, builtIn, agent, model, effort, account
        case providerAccounts, providerFallbackAccounts, permissionMode
        case roleBindings, taskRoles, persona, autonomy, allowElevated, allowOverride, privacyMode
        case workerCount, applicationPolicy, askNote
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
        workerCount = try c.decodeIfPresent(Int.self, forKey: .workerCount)
        if let workerCount, !(1...16).contains(workerCount) {
            throw DecodingError.dataCorruptedError(forKey: .workerCount, in: c,
                debugDescription: "Loadout worker count must be an integer from 1 to 16.")
        }
        applicationPolicy = try c.decodeIfPresent(WorkModeApplicationPolicy.self,
            forKey: .applicationPolicy) ?? .full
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
        askNote = try c.decodeIfPresent(AskNote.self, forKey: .askNote)
    }

    var supportsPaneApplication: Bool { applicationPolicy == .full }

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
                 integrations: ["release recipes", "GitHub tools"]),
        // Squadron template roles. Each maps one role of a built-in squadron
        // template (swarm template ls) to a stable Loadout. No integrations:
        // template workers get no extra tool shelf, and none is network-capable.
        WorkMode(id: "squad-leader", name: "Squad Leader", symbol: "person.3.fill",
                 summary: "Plans the split, watches workers and reports one summary. Read-only; may message workers.", builtIn: true,
                 agent: "claude", model: "opus", effort: "high", permissionMode: "plan",
                 persona: "balanced", autonomy: "standard", allowElevated: false, integrations: [],
                 askNote: AskNote(when: "splitting a job across workers and reporting one summary",
                                  askFor: ["plan a split into parts", "watch workers and report one summary", "message a worker to redirect it"],
                                  neverAsk: ["write or edit code", "run the verify command for a worker"])),
        WorkMode(id: "builder-sonnet", name: "Builder (Sonnet)", symbol: "hammer",
                 summary: "Sonnet builder that accepts edits; a verify command is still required for peers on other engines.", builtIn: true,
                 agent: "claude", model: "sonnet", effort: "medium", permissionMode: "acceptEdits",
                 persona: "solo", autonomy: "guarded", allowElevated: false, integrations: [],
                 askNote: AskNote(when: "implementing a well-specified change with tests, in a repo you name",
                                  askFor: ["a scoped feature or fix with a spec", "tests written red first", "a small commit with the evidence"],
                                  neverAsk: ["change files outside the named scope", "merge, push or land", "run paid experiments"])),
        WorkMode(id: "builder-codex", name: "Builder (Codex)", symbol: "hammer.fill",
                 summary: "Codex builder that accepts edits. Always needs a verify command.", builtIn: true,
                 agent: "codex", model: "default", effort: "medium", permissionMode: "acceptEdits",
                 persona: "solo", autonomy: "guarded", allowElevated: false, integrations: [],
                 askNote: AskNote(when: "implementing a well-specified change on a second engine",
                                  askFor: ["a scoped feature or fix with a spec", "a change that needs a separate verify command"],
                                  neverAsk: ["design or architecture decisions", "merge, push or land"])),
        WorkMode(id: "reviewer-codex", name: "Reviewer (Codex)", symbol: "eye",
                 summary: "Read-only Codex reviewer on a second agent.", builtIn: true,
                 agent: "codex", model: "default", effort: "high", permissionMode: "plan",
                 persona: "oss", autonomy: "standard", allowElevated: false, integrations: [],
                 askNote: AskNote(when: "an independent read-only review of a diff or design",
                                  askFor: ["review a diff for bugs", "check a done claim against evidence", "a second opinion on a design"],
                                  neverAsk: ["write or edit files", "run paid experiments"])),
        WorkMode(id: "reviewer-gemini", name: "Reviewer (Gemini)", symbol: "eye.fill",
                 summary: "Read-only Gemini reviewer on a third agent.", builtIn: true,
                 agent: "gemini", model: "default", effort: "default", permissionMode: "plan",
                 persona: "oss", autonomy: "standard", allowElevated: false, integrations: [],
                 askNote: AskNote(when: "a third-opinion read-only review when two reviewers disagree or one is busy",
                                  askFor: ["review a diff for bugs", "a fresh read of a long document"],
                                  neverAsk: ["write or edit files", "run paid experiments"])),
        WorkMode(id: "checker-haiku", name: "Checker (Haiku)", symbol: "checklist",
                 summary: "Small, fast, read-only checker for mechanical audits such as links and stale pages.", builtIn: true,
                 agent: "claude", model: "haiku", effort: "low", permissionMode: "plan",
                 persona: "oss", autonomy: "standard", allowElevated: false, integrations: [],
                 askNote: AskNote(when: "fast mechanical checks that need no judgment",
                                  askFor: ["check links and stale pages", "list files that match a rule", "confirm a command output"],
                                  neverAsk: ["judge design quality", "write or edit files", "make a decision for the owner"])),
        WorkMode(id: "business-analyst", name: "Business Analyst", symbol: "chart.bar.doc.horizontal",
                 summary: "Writes repo-scoped analysis documents. No web, no external actions.", builtIn: true,
                 agent: "claude", model: "opus", effort: "high", permissionMode: "acceptEdits",
                 persona: "balanced", autonomy: "guarded", allowElevated: false, integrations: [],
                 askNote: AskNote(when: "analysis documents written inside the repo from material already there",
                                  askFor: ["a market or competitor memo from repo notes", "a comparison table with sources", "a short recommendation"],
                                  neverAsk: ["browse the web", "post or send anything", "edit code"])),
        WorkMode(id: "business-writer", name: "Business Writer", symbol: "doc.text",
                 summary: "Writes positioning, messaging and launch documents in the repo. No web, no posting.", builtIn: true,
                 agent: "claude", model: "sonnet", effort: "medium", permissionMode: "acceptEdits",
                 persona: "balanced", autonomy: "guarded", allowElevated: false, integrations: [],
                 askNote: AskNote(when: "positioning, messaging and launch documents written inside the repo",
                                  askFor: ["a launch post draft", "a positioning statement", "release notes in plain language"],
                                  neverAsk: ["browse the web", "post or send anything", "edit code"]))
    ]

    static func custom(defaults: UserDefaults = TestPrefsOverride.defaults) -> [WorkMode] {
        guard let data = defaults.data(forKey: customKey),
              let modes = try? JSONDecoder().decode([WorkMode].self, from: data) else { return [] }
        return modes.map { mode in var m = mode; m.builtIn = false; return m }
    }

    static func all(defaults: UserDefaults = TestPrefsOverride.defaults) -> [WorkMode] { builtIns + custom(defaults: defaults) }

    static func loadouts(provider: String, account: String,
                         defaults: UserDefaults = TestPrefsOverride.defaults) -> [WorkMode] {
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
                                         defaults: UserDefaults = TestPrefsOverride.defaults) -> Int {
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

    static func saveCustom(_ modes: [WorkMode], defaults: UserDefaults = TestPrefsOverride.defaults) {
        let clean = modes.map { mode -> WorkMode in var m = mode; m.builtIn = false; return m }
        if let data = try? JSONEncoder().encode(clean) { defaults.set(data, forKey: customKey) }
        LoadoutExport.syncToSupportDir(defaults: defaults)  // Go-side resolver reads this file
    }

    static func projectActiveKey(_ project: String) -> String { "commandem.workModes.active.project." + project }
    static func paneActiveKey(_ key: String) -> String { "commandem.workModes.active.pane." + key }
    static func integrationProjectKey(_ project: String) -> String { "commandem.workModes.integrations.project." + project }
    static func integrationPaneKey(_ key: String) -> String { "commandem.workModes.integrations.pane." + key }

    static func activeID(project: String? = nil, paneKey: String? = nil,
                         defaults: UserDefaults = TestPrefsOverride.defaults) -> String? {
        if let paneKey, let value = defaults.string(forKey: paneActiveKey(paneKey)) { return value }
        if let project, let value = defaults.string(forKey: projectActiveKey(project)) { return value }
        return defaults.string(forKey: activeGlobalKey)
    }

    static func shortcutSnapshot(defaults: UserDefaults = TestPrefsOverride.defaults) -> [String: String] {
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
    var refusal: String? = nil
}

/// All effects are required so isolated application never falls through to
/// owner preferences, subprocesses or the default notification center.
@MainActor struct WorkModeApplyEffects {
    var execute: ([String]) async -> CommandemExec.Result
    var setAgent: (String, String?) -> Void
    var setModel: (String, String, String?) -> Void
    var setEffort: (String, String, String?) -> Void
    var setMode: (String, String, String?) -> Void
    var setAccount: (String, String, String?) -> Void
    var setPrivacy: (PrivacyMode, String?) -> Void
    var applyTheme: (ThemePreset) -> Void
    var setPreference: (Any, String) -> Void
    var postChanged: (String) -> Void

    static func live(commandemPath: String?) -> Self {
        Self(
            execute: { await CommandemExec.capture(commandemPath: commandemPath, $0) },
            setAgent: { value, project in
                if let project { ChatAgentPrefs.setAgent(value, for: project) }
                else { ChatAgentPrefs.setGlobalAgent(value) }
            },
            setModel: { value, agent, project in
                if let project { ChatModelPrefs.setModel(value, for: project, agent: agent) }
                else { ChatModelPrefs.setGlobalModel(value, for: agent) }
            },
            setEffort: { value, agent, project in
                if let project { ChatEffortPrefs.setEffort(value, for: project, agent: agent) }
                else { ChatEffortPrefs.setGlobalEffort(value, for: agent) }
            },
            setMode: { value, agent, project in
                if let project { ChatModePrefs.setMode(value, for: project, agent: agent) }
                else { ChatModePrefs.setGlobalMode(value, for: agent) }
            },
            setAccount: { value, agent, project in
                if let project { AgentAccountPrefs.set(value, agent: agent, for: project) }
                else { AgentAccountPrefs.setGlobal(value, agent: agent) }
            },
            setPrivacy: { mode, project in
                PrivacyModePrefs.set(mode, project: project, defaults: TestPrefsOverride.defaults)
            },
            applyTheme: { ThemePrefs.apply($0) },
            setPreference: { TestPrefsOverride.defaults.set($0, forKey: $1) },
            postChanged: {
                NotificationCenter.default.post(name: .commandemWorkModeChanged, object: $0)
            })
    }
}

enum WorkModeApplier {
    static func plan(_ mode: WorkMode, scope: WorkModeScope, project: String) -> WorkModeApplyPlan {
        if let refusal = LoadoutWorkerPolicy.validationError(workerCount: mode.workerCount) {
            return WorkModeApplyPlan(commands: [], appliesAppPresentation: false,
                                     warning: nil, refusal: refusal)
        }
        if mode.applicationPolicy == .routingOnly && scope != .app {
            return WorkModeApplyPlan(commands: [], appliesAppPresentation: false,
                                     warning: nil,
                                     refusal: "Routing-only Loadouts must be applied to Global defaults.")
        }
        var commands: [[String]] = []
        if scope == .app, let count = mode.workerCount {
            // Persist capacity before routing commands; a failed capacity
            // command leaves the local routing and active selection untouched.
            commands.append(["prefs", "--set", "max_fanout", String(count)])
        }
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
        if scope == .app && mode.applicationPolicy == .full {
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
            appliesAppPresentation: scope == .app && mode.applicationPolicy == .full,
            warning: scope == .project && !mode.persona.isEmpty
                ? "The Guardrails level and app appearance remain global; this project received routing and chat defaults only."
                : nil)
    }

    private static func roleProvider(_ binding: String) -> String {
        let core = binding.split(separator: ";", maxSplits: 1).first.map(String.init) ?? binding
        let beforeModel = core.split(separator: "/", maxSplits: 1).first.map(String.init) ?? core
        return beforeModel.split(separator: "@", maxSplits: 1).first.map(String.init) ?? beforeModel
    }

    @MainActor static func apply(_ mode: WorkMode, scope: WorkModeScope, project: String,
                                 commandemPath: String?) async -> String? {
        await apply(mode, scope: scope, project: project,
                    effects: .live(commandemPath: commandemPath))
    }

    @MainActor static func apply(_ mode: WorkMode, scope: WorkModeScope, project: String,
                                 effects: WorkModeApplyEffects) async -> String? {
        let applyPlan = plan(mode, scope: scope, project: project)
        if let refusal = applyPlan.refusal { return refusal }
        guard scope == .app || !project.isEmpty else { return "Choose a project." }
        for args in applyPlan.commands {
            let result = await effects.execute(args)
            guard result.ok else { return result.combined.isEmpty ? "Could not apply (mode.name)." : result.combined }
        }

        let appliesFull = mode.applicationPolicy == .full
        if scope == .app {
            effects.setAgent(mode.agent, nil)
            effects.setModel(mode.model, mode.agent, nil)
            effects.setEffort(mode.effort, mode.agent, nil)
            // Keep full application's original fourth setter before account
            // cleanup/notification, rather than moving it into the later block.
            if appliesFull { effects.setMode(mode.permissionMode, mode.agent, nil) }
            if AgentAccountPrefs.supports(mode.agent) { effects.setAccount(mode.account, mode.agent, nil) }
            if appliesFull {
                effects.setPreference(mode.autonomy, "commandem.chatAutonomy")
                effects.setPreference(mode.allowElevated, "commandem.chatAllowElevated")
                effects.setPreference(mode.allowOverride, "commandem.chatAllowOverride")
                effects.setPrivacy(mode.privacyMode, nil)
                effects.setPreference(mode.showThinking, ChatAppearancePrefs.showThinkingKey)
                effects.setPreference(mode.suggestions, "commandem.chatSuggestions")
                effects.setPreference(mode.smartReplies, "commandem.chatSmartReplies")
                if let theme = ThemeCatalog.byID(mode.themePreset) { effects.applyTheme(theme) }
                effects.setPreference(mode.statusPalette, StatusPalette.styleKey)
                effects.setPreference(mode.controlDensity, ControlDensityPrefs.key)
                effects.setPreference(mode.voiceID, SpeechPlaybackPrefs.voiceKey)
                effects.setPreference(mode.speechRate, SpeechPlaybackPrefs.rateKey)
                effects.setPreference(mode.speechVolume, SpeechPlaybackPrefs.volumeKey)
                effects.setPreference(mode.autoReadResponses, SpeechPlaybackPrefs.autoReadKey)
                effects.setPreference(mode.microphoneUID, micDeviceUIDKey)
                for (key, value) in mode.shortcuts { effects.setPreference(value, key) }
                effects.setPreference(mode.integrations, WorkModeStore.integrationGlobalKey)
            }
            effects.setPreference(mode.id, WorkModeStore.activeGlobalKey)
        } else {
            // Routing-only project application has already refused. Retain the
            // legacy full project's setter and notification sequence exactly.
            effects.setAgent(mode.agent, project)
            effects.setModel(mode.model, mode.agent, project)
            effects.setEffort(mode.effort, mode.agent, project)
            effects.setMode(mode.permissionMode, mode.agent, project)
            if AgentAccountPrefs.supports(mode.agent) {
                effects.setAccount(mode.account, mode.agent, project)
            }
            effects.setPrivacy(mode.privacyMode, project)
            effects.setPreference(mode.integrations, WorkModeStore.integrationProjectKey(project))
            effects.setPreference(mode.id, WorkModeStore.projectActiveKey(project))
        }
        effects.postChanged(mode.id)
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
    let previewLoadout: WorkMode?
    @State private var customModes: [WorkMode]
    @State private var selectedID: String
    @State private var draft: WorkMode
    @State private var scope: WorkModeScope = .app
    @State private var project = ""
    @State private var status = ""
    @State private var askWhen = ""
    @State private var askForText = ""
    @State private var askNeverText = ""
    @State private var applying = false
    @State private var newlyCreatedID: String? = nil
    @AppStorage(AgentModelPreferences.key) private var catalogRaw = ""

    // The visual harness selects an in-memory saved-but-not-applied clone;
    // ordinary callers retain the existing stored list and built-in selection.
    init(projects: [String], commandemPath: String?, previewLoadout: WorkMode? = nil) {
        self.projects = projects
        self.commandemPath = commandemPath
        self.previewLoadout = previewLoadout
        let initial = previewLoadout ?? WorkModeStore.builtIns.first!
        _customModes = State(initialValue: previewLoadout.map { [$0] } ?? WorkModeStore.custom())
        _selectedID = State(initialValue: initial.id)
        _draft = State(initialValue: initial)
        _newlyCreatedID = State(initialValue: previewLoadout?.id)
    }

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
                    askNoteEditor
                    if draft.applicationPolicy == .routingOnly {
                        Text("Routing-only: security, privacy, interface, audio, shortcuts and integrations are retained in this Loadout but are not applied. Use Global defaults.")
                            .font(.caption).foregroundStyle(.secondary)
                    }
                    securityEditor.disabled(draft.applicationPolicy == .routingOnly)
                    appEditor.disabled(draft.applicationPolicy == .routingOnly)
                    integrationsEditor.disabled(draft.applicationPolicy == .routingOnly)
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
            guard previewLoadout == nil, AgentAccountProfiles.supports(draft.agent) else { return }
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
                Text(row.applicationPolicy == .routingOnly
                    ? "\(ChatAgentPrefs.label(row.agent)) · Routing only"
                    : "\(ChatAgentPrefs.label(row.agent)) · \(ChatModePrefs.providerLabel(row.permissionMode, agent: row.agent))")
                    .font(.caption2).foregroundStyle(.secondary)
            }
        } icon: { Image(systemName: row.symbol) }
    }

    private var editorHeader: some View {
        GroupBox("Loadout") {
            VStack(alignment: .leading, spacing: 8) {
                TextField("Name", text: $draft.name).disabled(draft.builtIn)
                TextField("What this mode is for", text: $draft.summary).disabled(draft.builtIn)
                Picker("Application policy", selection: $draft.applicationPolicy) {
                    Text("Full setup (legacy)").tag(WorkModeApplicationPolicy.full)
                    Text("Routing and workers only (Global)").tag(WorkModeApplicationPolicy.routingOnly)
                }.disabled(draft.builtIn)
                Toggle("Inherit worker request", isOn: Binding(
                    get: { draft.workerCount == nil },
                    set: { draft.workerCount = $0 ? nil : LoadoutWorkerPolicy.defaultCount }))
                    .disabled(draft.builtIn)
                if draft.workerCount != nil {
                    Stepper("Requested workers: \(draft.workerCount ?? 3)", value: Binding(
                        get: { draft.workerCount ?? 3 }, set: { draft.workerCount = $0 }), in: 1...16)
                        .disabled(draft.builtIn)
                }
                Text("Commandem workers, not model effort or provider-native children. CLI ceiling, tasks and account limits may reduce concurrency.")
                    .font(.caption).foregroundStyle(.secondary)
                Button("Create High Throughput") { createHighThroughputDraft() }
                    .disabled(applying)
                    .help("Save a routing-only clone with 16 requested workers. Copies selected routing, effort and Account references; does not apply or start work.")
                if newlyCreatedID == draft.id {
                    Text("Created without applying. Review routing before applying to Global defaults.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                HStack {
                    if draft.builtIn { Text("Built-in Loadouts are stable templates. Duplicate one to customize it.").font(.caption).foregroundStyle(.secondary) }
                    Spacer()
                    if draft.builtIn { Button("Duplicate…") { duplicateDraft() } }
                    else { Button("Save changes") { saveDraft() }.disabled(draft.askNote?.validationError != nil) }
                }
            }.padding(8)
        }
    }

    private var askNoteEditor: some View {
        GroupBox("How to ask this agent") {
            VStack(alignment: .leading, spacing: 8) {
                TextField("When to use it (one line)", text: $askWhen).disabled(draft.builtIn)
                TextField("Ask for (one per line)", text: $askForText, axis: .vertical)
                    .lineLimit(1...5).disabled(draft.builtIn)
                TextField("Never ask (one per line)", text: $askNeverText, axis: .vertical)
                    .lineLimit(1...5).disabled(draft.builtIn)
                if let problem = draft.askNote?.validationError {
                    Text(problem).font(.caption).foregroundStyle(.red)
                } else {
                    Text("Guidance for you and for agents that delegate. It does not limit what the agent can do; permission mode and the tool floor do. Up to \(AskNote.maxWhenChars) characters for when, and \(AskNote.maxItems) lines of \(AskNote.maxItemChars) each.")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }.padding(8)
        }
        .onChange(of: askWhen) { _, _ in syncAsk() }
        .onChange(of: askForText) { _, _ in syncAsk() }
        .onChange(of: askNeverText) { _, _ in syncAsk() }
    }

    private func syncAsk() {
        let note = AskNoteDraft.note(when: askWhen, askFor: askForText, neverAsk: askNeverText)
        if note != draft.askNote { draft.askNote = note }
    }

    private func loadAskFields() {
        askWhen = draft.askNote?.when ?? ""
        askForText = AskNoteDraft.lines(draft.askNote?.askFor ?? [])
        askNeverText = AskNoteDraft.lines(draft.askNote?.neverAsk ?? [])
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
                        Text(WorkMode.effortDisplayLabel($0)).tag($0)
                    }
                }
                if AgentAccountProfiles.supports(draft.agent) {
                    Picker("Account", selection: $draft.account) {
                        ForEach(accounts) { Text($0.name).tag($0.name) }
                    }
                    Text("Stores the account name only. Authentication remains in the provider-owned account.")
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
                Text("Unattended Accounts").font(.subheadline.weight(.semibold))
                Grid(alignment: .leading, horizontalSpacing: 12, verticalSpacing: 8) {
                    ForEach(["claude", "codex", "gemini"], id: \.self) { provider in
                        GridRow {
                            Text(ChatAgentPrefs.label(provider))
                            Picker("Primary", selection: dictionaryBinding($draft.providerAccounts, provider)) {
                                Text(LoadoutWorkerPolicyLabels.tierDefault).tag("")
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
                Text("Role values use agent/model@effort. Account names select provider-owned credentials; a fallback only authorizes a receipted retry after quota exhaustion.")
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
                Picker("Guardrails", selection: $draft.persona) {
                    Text("Regulated").tag("regulated"); Text("Balanced").tag("balanced")
                    Text("Open-source maintainer").tag("oss"); Text("Solo / trusted").tag("solo")
                }
                Picker("Custom auto behavior", selection: $draft.autonomy) {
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
                if draft.applicationPolicy == .full && !draft.privacyMode.isSupported(agent: draft.agent) {
                    Text("This provider has no verified Incognito adapter. Applying this Loadout will block rather than silently use standard retention.")
                        .font(.caption).foregroundStyle(.orange)
                }
                Toggle("Show thinking updates", isOn: $draft.showThinking)
                Toggle("Show suggestion chips", isOn: $draft.suggestions)
                Toggle("Generate smart replies", isOn: $draft.smartReplies)
                Text(draft.applicationPolicy == .routingOnly
                    ? "These security and chat values are retained, not applied by routing-only policy."
                    : "Guardrails, elevated arms, and autonomy are fleet-wide and apply only to Global defaults. Tool permissions can apply per project or pane.")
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
                Text(draft.applicationPolicy == .routingOnly
                    ? "These values are retained, not applied by routing-only policy."
                    : "These app-wide values are applied only to Global defaults.")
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
                Text(draft.applicationPolicy == .routingOnly
                    ? "This tool shelf is retained, not applied by routing-only policy."
                    : "A Loadout records the tool shelf you want for this context. It never installs code, copies tokens, or removes a project's .mcp.json entries when you switch Loadouts.")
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
                if scope == .project, !project.isEmpty, draft.supportsPaneApplication {
                    Toggle("Default Loadout for new chats in \(project)", isOn: Binding(
                        get: { WorkModeStore.newChatDefault(project: project) == draft.id },
                        set: { WorkModeStore.setNewChatDefault($0 ? draft.id : nil, project: project) }))
                    Text("New chat tabs in this project start with this Loadout. Existing tabs are not changed.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                if draft.applicationPolicy == .routingOnly {
                    Text("Routing-only Loadouts apply only to Global defaults; project and pane application are not supported.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                HStack {
                    Button(applying ? "Applying…" : "Apply \(draft.name)") { applyDraft() }
                        .buttonStyle(.borderedProminent).disabled(applying || (scope == .project && project.isEmpty)
                            || (draft.applicationPolicy == .routingOnly && scope != .app)
                            || !LoadoutWorkerPolicy.isValidCount(draft.workerCount))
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
        draft = row
        loadAskFields()
        status = id == newlyCreatedID ? "Created without applying. Routing, efforts and Account references copied." : ""
    }

    enum HighThroughputCreationError: Error, LocalizedError {
        case invalidExistingData, invalidIdentity
        var errorDescription: String? {
            switch self {
            case .invalidExistingData: "Could not create Loadout: existing custom Loadout data is invalid; no settings changed."
            case .invalidIdentity: "Could not create Loadout: its identity is empty or already saved; no settings changed."
            }
        }
    }

    // Validate known records, but retain their actual JSON bytes (including
    // unknown future fields) rather than decode/re-encoding the whole array.
    // This save-only seam never applies routing, changes active IDs or launches.
    static func createHighThroughput(from selected: WorkMode, defaults: UserDefaults,
                                    id: String = UUID().uuidString) throws -> WorkMode {
        let key = WorkModeStore.customKey
        let existing: Data
        if defaults.object(forKey: key) != nil {
            guard let data = defaults.data(forKey: key) else { throw HighThroughputCreationError.invalidExistingData }
            existing = data
        } else { existing = Data("[]".utf8) }
        let previous: [WorkMode]
        do {
            previous = try JSONDecoder().decode([WorkMode].self, from: existing)
            guard (try JSONSerialization.jsonObject(with: existing)) is [[String: Any]] else {
                throw HighThroughputCreationError.invalidExistingData
            }
        } catch { throw HighThroughputCreationError.invalidExistingData }
        guard !id.isEmpty, !previous.contains(where: { Data($0.id.utf8) == Data(id.utf8) }) else {
            throw HighThroughputCreationError.invalidIdentity
        }
        guard let closing = existing.lastIndex(where: { ![UInt8(0x20), 0x09, 0x0A, 0x0D].contains($0) }),
              existing[closing] == 0x5D else { throw HighThroughputCreationError.invalidExistingData }
        let clone = LoadoutWorkerPolicy.cloneHighThroughput(selected, id: id)
        let encoded = try JSONEncoder().encode(clone)
        var candidate = Data(existing[..<closing])
        if !previous.isEmpty { candidate.append(contentsOf: [0x2C, 0x0A]) }
        candidate.append(encoded)
        candidate.append(existing[closing...])
        _ = try JSONDecoder().decode([WorkMode].self, from: candidate)
        defaults.set(candidate, forKey: key)
        return clone
    }

    private func createHighThroughputDraft() {
        do {
            let clone = try Self.createHighThroughput(from: draft, defaults: TestPrefsOverride.defaults)
            customModes = WorkModeStore.custom()
            newlyCreatedID = clone.id
            selectedID = clone.id; draft = clone
            status = "Created without applying. Routing, efforts and Account references copied."
            NotificationCenter.default.post(name: .commandemWorkModeChanged, object: nil)
        } catch {
            status = (error as? HighThroughputCreationError)?.localizedDescription
                ?? "Could not create High Throughput. Existing Loadout data was not changed."
        }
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
        guard draft.applicationPolicy != .routingOnly || scope == .app else {
            status = "Routing-only Loadouts require Global defaults."
            return
        }
        newlyCreatedID = nil
        applying = true; status = ""
        let selected = draft, targetScope = scope, targetProject = project
        Task { @MainActor in
            let warning = await WorkModeApplier.apply(selected, scope: targetScope, project: targetProject,
                                                      commandemPath: commandemPath)
            status = warning ?? "Applied to \(targetScope == .app ? "global defaults" : targetProject)."
            applying = false
        }
    }
}


/// Staging for a Loadout picked while a turn is running. Applying a Loadout
/// can change the agent, permission mode, account and privacy mode, all of
/// which move the chat's identity and restart it; doing that mid-turn would
/// abandon the running reply. So a busy pick is only recorded here, and the
/// pane applies it the moment the turn ends (before the next message).
struct LoadoutStaging: Equatable {
    enum Outcome: Equatable {
        case applyNow
        case staged
        case unchanged
        case refused
    }

    private(set) var pendingID: String?
    private(set) var pendingKey: String?

    mutating func pick(_ workMode: WorkMode, currentID: String, busy: Bool, key: String) -> Outcome {
        guard workMode.supportsPaneApplication else { return .refused }
        guard busy else {
            clear()
            return .applyNow
        }
        if workMode.id == currentID && pendingID == nil { return .unchanged }
        if workMode.id == currentID {
            // Picking the active Loadout again cancels the staged one.
            clear()
            return .unchanged
        }
        pendingID = workMode.id
        pendingKey = key
        return .staged
    }

    /// The staged Loadout id to apply now, or nil while the turn is still
    /// running or when the pane has moved to another conversation.
    mutating func settle(busy: Bool, key: String) -> String? {
        guard !busy, let id = pendingID else { return nil }
        let owner = pendingKey
        clear()
        return owner == key ? id : nil
    }

    mutating func clear() {
        pendingID = nil
        pendingKey = nil
    }

    /// Records a Loadout to apply after the turn even when it is the active
    /// one (Revert to the Loadout the pane drifted from).
    mutating func stage(_ workMode: WorkMode, key: String) {
        pendingID = workMode.id
        pendingKey = key
    }
}

/// Window side of the Loadout shortcuts: names the selected chat tab of the
/// primary pane and posts; only the pane hosting that tab reacts.
enum LoadoutShortcut {
    @MainActor static func post(command: String, project: String?) {
        guard let project else { return }
        let pane = ChatRegistry.storageKey(for: project, secondary: false)
        let ns = ChatTabStore.resolvedNamespace(forLocalID: ChatTabStore.state(for: pane).selected, inPane: pane)
        NotificationCenter.default.post(name: .commandemWorkModeChanged, object: command,
                                        userInfo: ["command": command, "namespace": ns])
    }
}

extension WorkMode {
    /// One-line description for the Loadout menu: what it actually sets.
    func menuDetail() -> String {
        let agentLabel = ChatAgentPrefs.label(agent)
        let modelLabel = ChatProviderModels.label(model, agent: agent)
        let modeLabel = ChatModePrefs.providerLabel(
            ChatModePrefs.effective(permissionMode, agent: agent), agent: agent)
        return "\(agentLabel) · \(modelLabel) · \(modeLabel)"
    }
}

/// The Loadout worker policy's "no explicit Profile" choice follows the Tier
/// (model strength) the Loadout sets (owner decision 2026-12-03: Tier, not
/// Role). Pinned to contract/vocab.json concept_labels by Stage6MemberLabelsTests.
enum LoadoutWorkerPolicyLabels {
    static let tierDefault = "Tier default"
}
