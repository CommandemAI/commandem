import Foundation

/// The autonomy tier preference. Chat core (launch, startup configuration) treats an unset value as
/// (owner request) (owner decision 2026-11-18: Full auto is the default); Settings must show that same posture.
/// A stored value, including an explicit "guarded", always wins over the default.
enum ChatAutonomyPrefs {
    static let key = "commandem.chatAutonomy"
    static let defaultTier = "full"
    static func effective(_ defaults: UserDefaults) -> String {
        defaults.string(forKey: key) ?? defaultTier
    }
    /// Additive per-agent override of the shared tier: `commandem.chatAutonomy.<agent>`.
    static func key(for agent: String) -> String { key + "." + agent }
    /// What a chat of `agent` launches with: its own tier, else the shared one, else full.
    static func effective(agent: String, defaults: UserDefaults) -> String {
        if !agent.isEmpty, let own = defaults.string(forKey: key(for: agent)) { return own }
        return effective(defaults)
    }
    /// Agents whose launch honors the autonomy tier (CommandemChat.launchAutonomy).
    static let tierAgents: Set<String> = ["claude", "codex", "gemini", "local", "grok", "muse"]
    /// Built-in tier agents plus every ACP agent (`acp:<name>`): their launch honors the tier.
    static func isTierAgent(_ agent: String) -> Bool { tierAgents.contains(agent) || agent.hasPrefix("acp:") }
}

/// How much agents may do on their own: the one first-setup question and its Settings twin.
/// Pure mapping onto the EXISTING preferences (`commandem.defaultChatMode[.agent]` and
/// `commandem.chatAutonomy`); no new storage key.
enum AgentAutonomyChoice: String, CaseIterable, Identifiable {
    case askRiskyOnly, fullAccess, askForEverything
    var id: String { rawValue }

    /// The preference values one choice writes. `autonomy` nil = leave the existing value alone
    /// (the tier is shared by every agent; a conservative pick must not rewrite another agent's tier).
    struct Mapping: Equatable {
        var mode: String
        var autonomy: String?
    }

    var title: String {
        switch self {
        case .askRiskyOnly: return "Ask only for risky actions"
        case .fullAccess: return ChatModeDisplayLabel.fullAuto.rawValue
        case .askForEverything: return "Ask for everything"
        }
    }

    /// Owner decision 2026-11-18: Full auto is the default and the preselected setup choice.
    static let recommended: AgentAutonomyChoice = .fullAccess
    var isRecommended: Bool { self == Self.recommended }

    /// Plain-words behavior. Worded so it stays true whatever the Default mode does for plain reads.
    var detail: String {
        switch self {
        case .askRiskyOnly:
            return "Agents read, build, test and edit inside your projects without asking. They ask before outward actions such as pushing code, and the most destructive ones (history rewrites, publishing, cloud tools) stay blocked."
        case .fullAccess:
            return "Agents run commands without approval cards, including pushing and publishing. Your Deny rules still hold, and a few hard-floor commands still ask first."
        case .askForEverything:
            return "Agents ask before they edit files or run commands, and before anything outward or destructive."
        }
    }

    /// Agents that run only through a live approval client: Full or ask-everything, never guarded.
    static let watchedOnly: Set<String> = ["grok", "muse"]

    /// nil = this agent has no exact equivalent, so nothing is written for it.
    func mapping(for agent: String) -> Mapping? {
        let tiered = ChatAutonomyPrefs.isTierAgent(agent)
        switch self {
        case .askRiskyOnly:
            // Grok and Muse have Full or ask-everything; guarded bypass is unsupported.
            return tiered && !Self.watchedOnly.contains(agent) ? Mapping(mode: "bypassPermissions", autonomy: "guarded") : nil
        case .fullAccess:
            if tiered { return Mapping(mode: "bypassPermissions", autonomy: "full") }
            // Antigravity's bypass mode is already its full-access posture; it has no tier to set.
            return agent == "antigravity" ? Mapping(mode: "bypassPermissions", autonomy: nil) : nil
        case .askForEverything:
            return ChatModePrefs.modes(for: agent).contains("default") ? Mapping(mode: "default", autonomy: nil) : nil
        }
    }

    /// One plain line for an agent that has no exact equivalent of this choice: what it will do instead.
    /// nil when the choice is available for the agent.
    func unavailableNote(for agent: String) -> String? {
        guard mapping(for: agent) == nil else { return nil }
        switch agent {
        case "antigravity":
            return "Antigravity has no guarded tier, so this choice does not change it. It keeps its current mode, the native bypass mode unless you chose another in its settings."
        case "grok":
            return "Grok Build has no guarded tier, so this choice does not change it. Pick Custom auto or Ask for everything."
        default:
            return "\(ChatAgentPrefs.label(agent)) cannot apply this choice, so it keeps its own permission settings."
        }
    }

    /// The choice the stored values amount to, or nil (shown as Custom) when they match none.
    static func current(mode: String, autonomy: String) -> AgentAutonomyChoice? {
        switch (mode, autonomy) {
        case ("bypassPermissions", "guarded"): return .askRiskyOnly
        case ("bypassPermissions", "full"): return .fullAccess
        case ("default", _): return .askForEverything
        default: return nil
        }
    }

    /// Effective values for `agent` read from `defaults`, so the unset fallbacks match what chats use.
    static func current(agent: String, defaults: UserDefaults) -> AgentAutonomyChoice? {
        current(mode: storedMode(agent: agent, defaults: defaults),
                autonomy: ChatAutonomyPrefs.effective(agent: agent, defaults: defaults))
    }

    /// The mode a new chat of `agent` starts in, from `defaults` (mirrors ChatModePrefs.globalMode).
    static func storedMode(agent: String, defaults: UserDefaults) -> String {
        let key = agent == "claude" ? ChatModePrefs.defaultKey : ChatModePrefs.defaultKey + "." + agent
        if let raw = defaults.string(forKey: key), ChatModePrefs.modes(for: agent).contains(raw) { return raw }
        if agent == "antigravity" { return "bypassPermissions" }
        let shared = defaults.string(forKey: ChatModePrefs.defaultKey).flatMap { ChatModePrefs.all.contains($0) ? $0 : nil }
        return ChatModePrefs.effective(shared ?? "bypassPermissions", agent: agent)
    }

    /// Writes the mapping once. False (nothing written) when the agent has no exact mapping.
    @discardableResult
    func apply(agent: String, to defaults: UserDefaults) -> Bool {
        guard let m = mapping(for: agent) else { return false }
        defaults.set(m.mode, forKey: agent == "claude" ? ChatModePrefs.defaultKey : ChatModePrefs.defaultKey + "." + agent)
        // This agent's own tier only: the shared tier (and every other agent) is untouched.
        if let autonomy = m.autonomy { defaults.set(autonomy, forKey: ChatAutonomyPrefs.key(for: agent)) }
        return true
    }
}
