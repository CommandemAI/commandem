import Foundation

extension Notification.Name {
    /// Posted once after a bulk model change; open chats of that agent reload
    /// their model and use it from their next turn. `object` is the agent.
    static let commandemChatModelBulkApplied = Notification.Name("CommandemChatModelBulkApplied")
}

/// "Use for all <Agent> chats": one action that sets the model of every open
/// and saved tab of an agent plus that agent's default for new chats. The
/// choice of model is the caller's; this never writes a model the account
/// does not list, and it writes only through the app's own prefs path.
enum ChatModelBulk {
    struct Tab: Equatable, Hashable {
        let project: String
        let namespace: String
    }

    struct Outcome: Equatable {
        var changed = 0
        var unlisted = 0
        var defaultSet = false
        var refused = false

        /// The one confirmation line.
        func line(agent: String, model: String) -> String {
            if refused { return "\(model) is not listed for this account; no chats were changed." }
            let chats = changed == 1 ? "1 \(agent) chat" : "\(changed) \(agent) chats"
            var text = "\(model) is now used by \(chats)"
            if defaultSet { text += " and by new \(agent) chats" }
            if unlisted > 0 { text += "; \(unlisted) skipped because their account does not list it" }
            return text + "."
        }
    }

    /// Every open and saved tab whose agent is `agent`: panes with tab state,
    /// tabs with an explicit saved agent, and projects whose manifest names it.
    @MainActor
    static func tabs(agent: String, states: [String: ChatTabState]) -> [Tab] {
        let defaults = TestPrefsOverride.defaults
        var found: [Tab] = []
        var seen = Set<String>()
        func add(project: String, namespace: String) {
            guard !project.isEmpty, seen.insert(namespace).inserted else { return }
            guard ChatAgentPrefs.agent(for: project, preferenceKey: namespace) == agent else { return }
            found.append(Tab(project: project, namespace: namespace))
        }
        func project(ofPane pane: String) -> String {
            pane.components(separatedBy: "\u{1}").first ?? pane
        }
        for (pane, state) in states.sorted(by: { $0.key < $1.key }) {
            let files = Set((state.fileTabs ?? []).map(\.id))
            for id in state.ids where !files.contains(id) {
                let home = state.home(of: id, pane: pane)
                add(project: project(ofPane: home.pane), namespace: ChatRegistry.chatTabKey(paneKey: home.pane, tab: home.id))
            }
        }
        let agentPrefix = "commandem.chatAgent."
        let manifestPrefix = "commandem.manifestAgent."
        for (key, value) in defaults.dictionaryRepresentation().sorted(by: { $0.key < $1.key }) {
            guard let value = value as? String, value == agent else { continue }
            if key.hasPrefix(agentPrefix) {
                let owner = String(key.dropFirst(agentPrefix.count))
                add(project: project(ofPane: ChatRegistry.splitChatTabKey(owner)?.pane ?? owner), namespace: owner)
            } else if key.hasPrefix(manifestPrefix) {
                let name = String(key.dropFirst(manifestPrefix.count))
                add(project: name, namespace: name)
            }
        }
        return found
    }

    /// Writes `model` for each listed tab and the agent's default, then posts
    /// one notification. `isListed` decides per tab (account-aware).
    @MainActor
    static func apply(model: String, agent: String, tabs: [Tab],
                      isListed: (Tab) -> Bool, defaultListed: Bool) -> Outcome {
        var outcome = Outcome()
        for tab in tabs {
            guard isListed(tab) else { outcome.unlisted += 1; continue }
            let current = ChatModelPrefs.model(for: tab.project, agent: agent, preferenceKey: tab.namespace)
            if current != model {
                ChatModelPrefs.setModel(model, for: tab.project, agent: agent, preferenceKey: tab.namespace)
                outcome.changed += 1
            }
        }
        if defaultListed, ChatModelPrefs.globalModel(for: agent) != model {
            ChatModelPrefs.setGlobalModel(model, for: agent)
            outcome.defaultSet = true
        }
        outcome.refused = !defaultListed && outcome.changed == 0 && (outcome.unlisted > 0 || tabs.isEmpty)
        if outcome.changed > 0 || outcome.defaultSet {
            NotificationCenter.default.post(name: .commandemChatModelBulkApplied, object: agent)
        }
        return outcome
    }
}

/// Notices a model the catalog gained since it was last seen, once per model.
enum NewModelWatch {
    static func knownKey(_ agent: String) -> String { "commandem.knownModels.\(agent)" }

    /// The first catalog model not yet known, or nil. The first sighting of an
    /// agent's catalog becomes the baseline and notices nothing; an empty
    /// catalog (not loaded yet) is never a baseline.
    static func pending(agent: String, catalog: [String],
                        defaults: UserDefaults = TestPrefsOverride.defaults) -> String? {
        let models = catalog.filter { $0 != "default" && !$0.isEmpty }
        guard !models.isEmpty else { return nil }
        guard let raw = defaults.string(forKey: knownKey(agent)),
              let known = try? JSONDecoder().decode([String].self, from: Data(raw.utf8)) else {
            write(models, agent: agent, defaults: defaults)
            return nil
        }
        let have = Set(known)
        return models.first { !have.contains($0) }
    }

    /// Used or dismissed: never offered again.
    static func markHandled(agent: String, model: String,
                            defaults: UserDefaults = TestPrefsOverride.defaults) {
        var known = (defaults.string(forKey: knownKey(agent))
            .flatMap { try? JSONDecoder().decode([String].self, from: Data($0.utf8)) }) ?? []
        guard !known.contains(model) else { return }
        known.append(model)
        write(known, agent: agent, defaults: defaults)
    }

    private static func write(_ models: [String], agent: String, defaults: UserDefaults) {
        guard let data = try? JSONEncoder().encode(models),
              let raw = String(data: data, encoding: .utf8) else { return }
        defaults.set(raw, forKey: knownKey(agent))
    }
}
