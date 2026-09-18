import Foundation

/// Non-secret named identities. Codex owns every credential inside the
/// profile's CODEX_HOME; Commandem transports only the profile name.
enum CodexAccountProfiles {
    struct Account: Decodable, Identifiable, Hashable {
        let name: String
        let managed: Bool
        var id: String { name }
    }
    private struct Envelope: Decodable { let accounts: [Account] }

    @MainActor private(set) static var accounts: [Account] = [.init(name: "default", managed: false)]

    @MainActor static func refresh(commandemPath: String?) async {
        let result = await CommandemExec.capture(
            commandemPath: commandemPath,
            ["account", "--agent", "codex", "--json", "list"])
        guard result.ok,
              let data = result.output.data(using: .utf8),
              let decoded = try? JSONDecoder().decode(Envelope.self, from: data),
              !decoded.accounts.isEmpty else { return }
        accounts = decoded.accounts
    }

    @MainActor static func add(_ name: String, commandemPath: String?) async -> String? {
        let value = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !value.isEmpty else { return "Enter an account name." }
        let result = await CommandemExec.capture(
            commandemPath: commandemPath,
            ["account", "--agent", "codex", "--json", "add", value])
        guard result.ok else { return result.combined.trimmingCharacters(in: .whitespacesAndNewlines) }
        await refresh(commandemPath: commandemPath)
        return nil
    }

    @MainActor static func remove(_ name: String, commandemPath: String?) async -> String? {
        guard name != "default" else { return "The inherited default account cannot be removed." }
        let result = await CommandemExec.capture(
            commandemPath: commandemPath,
            ["account", "--agent", "codex", "remove", name])
        guard result.ok else { return result.combined.trimmingCharacters(in: .whitespacesAndNewlines) }
        await refresh(commandemPath: commandemPath)
        CodexAccountPrefs.removeReferences(to: name)
        return nil
    }
}

enum CodexAccountPrefs {
    static let globalKey = "commandem.codexAccount.default"
    private static func key(project: String, preferenceKey: String?) -> String {
        let owner = (preferenceKey?.isEmpty == false) ? preferenceKey! : project
        return "commandem.codexAccount.project.\(owner)"
    }
    static var global: String {
        let value = UserDefaults.standard.string(forKey: globalKey) ?? "default"
        return value.isEmpty ? "default" : value
    }
    static func setGlobal(_ name: String) {
        if name == "default" { UserDefaults.standard.removeObject(forKey: globalKey) }
        else { UserDefaults.standard.set(name, forKey: globalKey) }
        NotificationCenter.default.post(name: .commandemCodexAccountChanged, object: nil)
    }
    static func account(for project: String, preferenceKey: String? = nil) -> String {
        if let value = UserDefaults.standard.string(
            forKey: key(project: project, preferenceKey: preferenceKey)) {
            return value
        }
        // A secondary pane may deliberately override its account, but otherwise
        // it inherits the project's choice before falling back to the global one.
        if let preferenceKey, !preferenceKey.isEmpty, preferenceKey != project,
           let value = UserDefaults.standard.string(
               forKey: key(project: project, preferenceKey: project)) {
            return value
        }
        return global
    }
    static func hasOverride(for project: String, preferenceKey: String? = nil) -> Bool {
        UserDefaults.standard.object(forKey: key(project: project, preferenceKey: preferenceKey)) != nil
    }
    static func set(_ name: String, for project: String, preferenceKey: String? = nil) {
        UserDefaults.standard.set(name, forKey: key(project: project, preferenceKey: preferenceKey))
        NotificationCenter.default.post(name: .commandemCodexAccountChanged, object: nil)
    }
    static func clear(for project: String, preferenceKey: String? = nil) {
        UserDefaults.standard.removeObject(forKey: key(project: project, preferenceKey: preferenceKey))
        NotificationCenter.default.post(name: .commandemCodexAccountChanged, object: nil)
    }
    static func removeReferences(to name: String) {
        let defaults = UserDefaults.standard
        for (key, value) in defaults.dictionaryRepresentation()
            where (key == globalKey || key.hasPrefix("commandem.codexAccount.project."))
                && (value as? String) == name {
            defaults.removeObject(forKey: key)
        }
        NotificationCenter.default.post(name: .commandemCodexAccountChanged, object: nil)
    }
    static func sessionPreferenceKey(_ base: String, agent: String, account: String) -> String {
        guard agent == "codex", !account.isEmpty, account != "default" else { return base }
        return base + "#codex-account:" + account
    }
}

extension Notification.Name {
    static let commandemCodexAccountChanged = Notification.Name("CommandemCodexAccountChanged")
}
