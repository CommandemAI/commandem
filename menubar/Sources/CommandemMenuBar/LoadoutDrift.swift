import Foundation

// Pure support for the Loadout chip and menu, and for staging pane picker
// changes made during a running turn. No view, subprocess or preference
// writes happen here except the explicit WorkModeStore helpers at the bottom.

/// The pane settings a Loadout governs, read from the live pane.
struct LoadoutPaneSettings: Equatable {
    var agent: String
    var model: String
    var effort: String
    var mode: String
    var account: String
    var privacy: PrivacyMode
}

enum LoadoutField: String, CaseIterable {
    case agent, model, effort, mode, account, privacy
}

/// One field where a Loadout differs from the pane.
struct LoadoutChange: Equatable {
    var field: LoadoutField
    var from: String
    var to: String

    /// "Sonnet to Opus"; the less obvious fields carry their name.
    var phrase: String {
        switch field {
        case .agent, .model, .mode: return "\(from) to \(to)"
        case .effort: return "Effort \(from) to \(to)"
        case .account: return "Account \(from) to \(to)"
        case .privacy: return "Privacy \(from) to \(to)"
        }
    }
}

extension WorkMode {
    /// Fields where applying this Loadout would change the pane.
    func changes(from pane: LoadoutPaneSettings) -> [LoadoutChange] {
        var out: [LoadoutChange] = []
        if agent != pane.agent {
            out.append(.init(field: .agent, from: ChatAgentPrefs.label(pane.agent),
                             to: ChatAgentPrefs.label(agent)))
        }
        let fromModel = ChatProviderModels.label(pane.model, agent: pane.agent)
        let toModel = ChatProviderModels.label(model, agent: agent)
        if model != pane.model || (agent != pane.agent && fromModel != toModel) {
            out.append(.init(field: .model, from: fromModel, to: toModel))
        }
        if effort != pane.effort {
            out.append(.init(field: .effort, from: ChatEffortPrefs.label(pane.effort),
                             to: ChatEffortPrefs.label(effort)))
        }
        let fromMode = ChatModePrefs.providerLabel(ChatModePrefs.effective(pane.mode, agent: pane.agent),
                                                   agent: pane.agent)
        let toMode = ChatModePrefs.providerLabel(ChatModePrefs.effective(permissionMode, agent: agent), agent: agent)
        if fromMode != toMode {
            out.append(.init(field: .mode, from: fromMode, to: toMode))
        }
        if AgentAccountPrefs.supports(agent), account != pane.account {
            out.append(.init(field: .account, from: pane.account, to: account))
        }
        if privacyMode != pane.privacy {
            out.append(.init(field: .privacy, from: pane.privacy.label, to: privacyMode.label))
        }
        return out
    }

    /// Menu detail that lists only what would change; "No changes" when none.
    func menuDetail(changesFrom pane: LoadoutPaneSettings) -> String {
        let phrases = changes(from: pane).map(\.phrase)
        return phrases.isEmpty ? "No changes" : phrases.joined(separator: " · ")
    }

    /// This Loadout with its pane-owned fields replaced by the pane's.
    func updated(from pane: LoadoutPaneSettings) -> WorkMode {
        var copy = self
        copy.agent = pane.agent
        copy.model = pane.model
        copy.effort = pane.effort
        copy.permissionMode = pane.mode
        if AgentAccountPrefs.supports(pane.agent) { copy.account = pane.account }
        copy.privacyMode = pane.privacy
        return copy
    }

    /// A new custom Loadout holding the pane's current settings.
    static func saved(name: String, from pane: LoadoutPaneSettings) -> WorkMode {
        var w = WorkMode(name: name.trimmingCharacters(in: .whitespacesAndNewlines),
                         summary: "Saved from a chat's current settings.", builtIn: false,
                         agent: pane.agent, model: pane.model, effort: pane.effort,
                         account: AgentAccountPrefs.supports(pane.agent) ? pane.account : "default",
                         permissionMode: pane.mode, privacyMode: pane.privacy)
        w.builtIn = false
        return w
    }
}

enum LoadoutDrift {
    /// The chip label; callers truncate the name first so the suffix survives.
    static func chipTitle(name: String, modified: Bool) -> String {
        modified ? "\(name) (modified)" : name
    }

    static func updatePrompt(name: String, changes: [LoadoutChange]) -> String {
        let list = changes.map(\.phrase).joined(separator: ", ")
        return "Save this chat's current settings into \"\(name)\"? Changed: \(list)."
    }
}

/// Agent and privacy picks made during a running turn. Either one moves the
/// chat's identity, and the old path waited up to 30 seconds and then stopped
/// the chat and abandoned the reply. A busy pick is only recorded here; the
/// pane applies it when the turn ends. Stop remains the only way to cut a reply.
struct PaneChangeStaging: Equatable {
    enum Outcome: Equatable { case applyNow, staged, unchanged }
    struct Settled: Equatable { var agent: String?; var privacy: PrivacyMode? }

    private(set) var agent: String?
    private(set) var privacy: PrivacyMode?
    private(set) var key: String?

    var isEmpty: Bool { agent == nil && privacy == nil }

    mutating func requestAgent(_ new: String, current: String, busy: Bool, key: String) -> Outcome {
        guard busy else { agent = nil; dropKeyIfEmpty(); return .applyNow }
        if new == current { agent = nil; dropKeyIfEmpty(); return .unchanged }
        agent = new
        self.key = key
        return .staged
    }

    mutating func requestPrivacy(_ new: PrivacyMode, current: PrivacyMode, busy: Bool, key: String) -> Outcome {
        guard busy else { privacy = nil; dropKeyIfEmpty(); return .applyNow }
        if new == current { privacy = nil; dropKeyIfEmpty(); return .unchanged }
        privacy = new
        self.key = key
        return .staged
    }

    /// What to apply now: nil while the turn runs or when nothing is staged;
    /// dropped when the pane moved to another conversation.
    mutating func settle(busy: Bool, key: String) -> Settled? {
        guard !busy, !isEmpty else { return nil }
        let owner = self.key
        let result = Settled(agent: agent, privacy: privacy)
        clear()
        return owner == key ? result : nil
    }

    mutating func clear() { agent = nil; privacy = nil; key = nil }

    private mutating func dropKeyIfEmpty() { if isEmpty { key = nil } }
}

enum IdentityRestartPolicy {
    /// An identity change may restart the chat only once the turn has ended.
    /// Elapsed wait never forces it: the old 30 second cap stopped a running
    /// reply. `waitedTicks` is accepted only to document that it is ignored.
    static func mayRestartNow(chatBusy: Bool, waitedTicks: Int) -> Bool { !chatBusy }
}

enum LoadoutCycle {
    /// The Loadout a "loadout:next", "loadout:prev" or "loadout:N" command
    /// selects among those that apply to a pane. Wraps at both ends.
    static func target(command: String, modes: [WorkMode], currentID: String) -> WorkMode? {
        let usable = modes.filter(\.supportsPaneApplication)
        guard !usable.isEmpty, command.hasPrefix("loadout:") else { return nil }
        let arg = String(command.dropFirst("loadout:".count))
        let current = usable.firstIndex { $0.id == currentID }
        switch arg {
        case "next": return usable[current.map { ($0 + 1) % usable.count } ?? 0]
        case "prev": return usable[current.map { ($0 - 1 + usable.count) % usable.count } ?? usable.count - 1]
        default:
            guard let n = Int(arg), n >= 1, n <= usable.count else { return nil }
            return usable[n - 1]
        }
    }
}

extension WorkModeStore {
    static func newChatDefaultKey(_ project: String) -> String { "commandem.workModes.newChat.project." + project }

    /// The Loadout id a project's new chat tabs start with, if any.
    static func newChatDefault(project: String, defaults: UserDefaults = TestPrefsOverride.defaults) -> String? {
        guard let id = defaults.string(forKey: newChatDefaultKey(project)), !id.isEmpty else { return nil }
        return id
    }

    static func setNewChatDefault(_ id: String?, project: String,
                                  defaults: UserDefaults = TestPrefsOverride.defaults) {
        if let id, !id.isEmpty { defaults.set(id, forKey: newChatDefaultKey(project)) }
        else { defaults.removeObject(forKey: newChatDefaultKey(project)) }
    }

    /// Called when a chat tab is created: queues the project's default Loadout
    /// for that one tab (the pane consumes it on mount). Existing tabs are
    /// never touched. Returns whether anything was queued.
    @discardableResult
    static func seedNewChatTab(namespace: String, project: String,
                               defaults: UserDefaults = TestPrefsOverride.defaults,
                               modes: [WorkMode]? = nil) -> Bool {
        guard let id = newChatDefault(project: project, defaults: defaults) else { return false }
        let pool = modes ?? all(defaults: defaults)
        guard let mode = pool.first(where: { $0.id == id }), mode.supportsPaneApplication else { return false }
        defaults.set(mode.id, forKey: ChatTabPersonaLoadout.pendingPrefix + namespace)
        return true
    }
}
