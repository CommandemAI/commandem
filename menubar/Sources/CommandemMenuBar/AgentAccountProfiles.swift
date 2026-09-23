import Foundation

/// Non-secret named identities. Each native CLI owns every credential inside
/// its documented profile root; Commandem transports only provider + name.
enum AgentAccountProfiles {
    struct Account: Decodable, Identifiable, Hashable {
        let name: String
        let managed: Bool
        var id: String { name }
    }
    private struct Envelope: Decodable { let accounts: [Account] }
    /// Stable display order shared by Profile pickers and quick-access menus.
    static let supportedProviders = ["claude", "codex", "gemini"]
    private static let supported = Set(supportedProviders)

    @MainActor private static var cache: [String: [Account]] = [:]

    static func supports(_ provider: String) -> Bool { supported.contains(provider) }

    @MainActor static func accounts(for provider: String) -> [Account] {
        cache[provider] ?? [.init(name: "default", managed: false)]
    }

    @MainActor static func refresh(_ provider: String, commandemPath: String?) async {
        guard supports(provider) else { return }
        let result = await CommandemExec.capture(
            commandemPath: commandemPath,
            ["account", "--agent", provider, "--json", "list"])
        guard result.ok,
              let data = result.output.data(using: .utf8),
              let decoded = try? JSONDecoder().decode(Envelope.self, from: data),
              !decoded.accounts.isEmpty else { return }
        cache[provider] = decoded.accounts
    }

    @MainActor static func add(_ name: String, provider: String,
                               commandemPath: String?) async -> String? {
        let value = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard supports(provider) else { return "Account profiles are unavailable for this agent." }
        guard !value.isEmpty else { return "Enter an account name." }
        let result = await CommandemExec.capture(
            commandemPath: commandemPath,
            ["account", "--agent", provider, "--json", "add", value])
        guard result.ok else { return result.combined.trimmingCharacters(in: .whitespacesAndNewlines) }
        await refresh(provider, commandemPath: commandemPath)
        return nil
    }

    @MainActor static func remove(_ name: String, provider: String,
                                  commandemPath: String?) async -> String? {
        guard name != "default" else { return "The inherited default account cannot be removed." }
        let result = await CommandemExec.capture(
            commandemPath: commandemPath,
            ["account", "--agent", provider, "remove", name])
        guard result.ok else { return result.combined.trimmingCharacters(in: .whitespacesAndNewlines) }
        await refresh(provider, commandemPath: commandemPath)
        AgentAccountPrefs.removeReferences(to: name, agent: provider)
        WorkModeStore.replaceAccountReferences(provider: provider, account: name)
        return nil
    }
}

enum AgentAccountPrefs {
    private static func globalKey(_ agent: String) -> String {
        "commandem.agentAccount.\(agent).default"
    }
    private static func key(agent: String, project: String, preferenceKey: String?) -> String {
        let owner = (preferenceKey?.isEmpty == false) ? preferenceKey! : project
        return "commandem.agentAccount.\(agent).project.\(owner)"
    }
    private static let legacyCodexGlobal = "commandem.codexAccount.default"
    private static func legacyCodexKey(project: String, preferenceKey: String?) -> String {
        let owner = (preferenceKey?.isEmpty == false) ? preferenceKey! : project
        return "commandem.codexAccount.project.\(owner)"
    }

    static func supports(_ agent: String) -> Bool { AgentAccountProfiles.supports(agent) }

    static func global(agent: String) -> String {
        let defaults = UserDefaults.standard
        let value = defaults.string(forKey: globalKey(agent))
            ?? (agent == "codex" ? defaults.string(forKey: legacyCodexGlobal) : nil)
            ?? "default"
        return value.isEmpty ? "default" : value
    }
    static func setGlobal(_ name: String, agent: String) {
        let defaults = UserDefaults.standard
        // A shipped Codex-only key may still carry the old selection. Once the
        // generic control is touched, retire it so selecting default cannot
        // fall through and resurrect the legacy account.
        if agent == "codex" { defaults.removeObject(forKey: legacyCodexGlobal) }
        if name == "default" { defaults.removeObject(forKey: globalKey(agent)) }
        else { defaults.set(name, forKey: globalKey(agent)) }
        NotificationCenter.default.post(name: .commandemAgentAccountChanged, object: agent)
    }
    static func account(agent: String, for project: String, preferenceKey: String? = nil) -> String {
        let defaults = UserDefaults.standard
        if let value = defaults.string(forKey: key(agent: agent, project: project, preferenceKey: preferenceKey))
            ?? (agent == "codex" ? defaults.string(forKey: legacyCodexKey(project: project, preferenceKey: preferenceKey)) : nil) {
            return value
        }
        if let preferenceKey, !preferenceKey.isEmpty, preferenceKey != project,
           let value = defaults.string(forKey: key(agent: agent, project: project, preferenceKey: project))
            ?? (agent == "codex" ? defaults.string(forKey: legacyCodexKey(project: project, preferenceKey: project)) : nil) {
            return value
        }
        return global(agent: agent)
    }
    static func hasOverride(agent: String, for project: String, preferenceKey: String? = nil) -> Bool {
        let defaults = UserDefaults.standard
        return defaults.object(forKey: key(agent: agent, project: project, preferenceKey: preferenceKey)) != nil
            || (agent == "codex" && defaults.object(forKey: legacyCodexKey(project: project, preferenceKey: preferenceKey)) != nil)
    }
    static func set(_ name: String, agent: String, for project: String, preferenceKey: String? = nil) {
        UserDefaults.standard.set(name, forKey: key(agent: agent, project: project, preferenceKey: preferenceKey))
        NotificationCenter.default.post(name: .commandemAgentAccountChanged, object: agent)
    }
    static func clear(agent: String, for project: String, preferenceKey: String? = nil) {
        let defaults = UserDefaults.standard
        defaults.removeObject(forKey: key(agent: agent, project: project, preferenceKey: preferenceKey))
        if agent == "codex" { defaults.removeObject(forKey: legacyCodexKey(project: project, preferenceKey: preferenceKey)) }
        NotificationCenter.default.post(name: .commandemAgentAccountChanged, object: agent)
    }
    static func removeReferences(to name: String, agent: String) {
        let defaults = UserDefaults.standard
        let prefix = "commandem.agentAccount.\(agent).project."
        for (key, value) in defaults.dictionaryRepresentation()
            where (key == globalKey(agent) || key.hasPrefix(prefix)
                   || (agent == "codex" && (key == legacyCodexGlobal || key.hasPrefix("commandem.codexAccount.project."))))
                && (value as? String) == name {
            defaults.removeObject(forKey: key)
        }
        NotificationCenter.default.post(name: .commandemAgentAccountChanged, object: agent)
    }
    static func sessionPreferenceKey(_ base: String, agent: String, account: String) -> String {
        guard supports(agent), !account.isEmpty, account != "default" else { return base }
        return base + "#\(agent)-account:" + account
    }
}

extension Notification.Name {
    static let commandemAgentAccountChanged = Notification.Name("CommandemAgentAccountChanged")
}
