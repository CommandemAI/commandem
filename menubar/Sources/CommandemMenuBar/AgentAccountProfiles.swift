import Foundation

/// Non-secret named identities. Each native CLI owns every credential inside
/// its documented profile root; Commandem transports only provider + name.
enum AgentAccountProfiles {
    struct Evidence: Decodable, Hashable {
        let sourceURL: String
        let sourceRevision: String
        let observedFact: String

        enum CodingKeys: String, CodingKey {
            case sourceURL = "source_url"
            case sourceRevision = "source_revision"
            case observedFact = "observed_fact"
        }
    }

    struct DataUse: Decodable, Hashable {
        let status: String
        let reason: String
        let registryRevision: String
        let expiresAt: String
        let settingsURL: String
        let evidence: [Evidence]
        let retentionCaveats: [String]
        let attestedAt: String
        let validUntil: String

        enum CodingKeys: String, CodingKey {
            case status, reason, evidence
            case registryRevision = "registry_revision"
            case expiresAt = "expires_at"
            case settingsURL = "settings_url"
            case retentionCaveats = "retention_caveats"
            case attestedAt = "attested_at"
            case validUntil = "valid_until"
        }

        init(from decoder: Decoder) throws {
            let box = try decoder.container(keyedBy: CodingKeys.self)
            status = try box.decodeIfPresent(String.self, forKey: .status) ?? "unknown"
            reason = try box.decodeIfPresent(String.self, forKey: .reason) ?? "unavailable"
            registryRevision = try box.decodeIfPresent(String.self, forKey: .registryRevision) ?? ""
            expiresAt = try box.decodeIfPresent(String.self, forKey: .expiresAt) ?? ""
            settingsURL = try box.decodeIfPresent(String.self, forKey: .settingsURL) ?? ""
            evidence = try box.decodeIfPresent([Evidence].self, forKey: .evidence) ?? []
            retentionCaveats = try box.decodeIfPresent([String].self, forKey: .retentionCaveats) ?? []
            attestedAt = try box.decodeIfPresent(String.self, forKey: .attestedAt) ?? ""
            validUntil = try box.decodeIfPresent(String.self, forKey: .validUntil) ?? ""
        }

        init(status: String = "unknown", reason: String = "unavailable",
             registryRevision: String = "", expiresAt: String = "", settingsURL: String = "",
             evidence: [Evidence] = [], retentionCaveats: [String] = [],
             attestedAt: String = "", validUntil: String = "") {
            self.status = status
            self.reason = reason
            self.registryRevision = registryRevision
            self.expiresAt = expiresAt
            self.settingsURL = settingsURL
            self.evidence = evidence
            self.retentionCaveats = retentionCaveats
            self.attestedAt = attestedAt
            self.validUntil = validUntil
        }
    }

    struct Account: Decodable, Identifiable, Hashable {
        let name: String
        let managed: Bool
        let productFamily: String
        let attestation: String
        let dataUse: DataUse
        var id: String { name }

        enum CodingKeys: String, CodingKey {
            case name, managed, attestation
            case productFamily = "product_family"
            case dataUse = "data_use"
        }

        init(name: String, managed: Bool, productFamily: String = "",
             attestation: String = "", dataUse: DataUse = .init()) {
            self.name = name
            self.managed = managed
            self.productFamily = productFamily
            self.attestation = attestation
            self.dataUse = dataUse
        }

#if DEBUG
        init(fixtureName: String) {
            name = fixtureName; managed = fixtureName != "default"
            productFamily = ""; attestation = ""; dataUse = .init()
        }
#endif

        init(from decoder: Decoder) throws {
            let box = try decoder.container(keyedBy: CodingKeys.self)
            name = try box.decode(String.self, forKey: .name)
            managed = try box.decode(Bool.self, forKey: .managed)
            productFamily = try box.decodeIfPresent(String.self, forKey: .productFamily) ?? ""
            attestation = try box.decodeIfPresent(String.self, forKey: .attestation) ?? ""
            dataUse = try box.decodeIfPresent(DataUse.self, forKey: .dataUse) ?? .init()
        }
    }
    private struct Envelope: Decodable { let accounts: [Account] }
    /// Stable display order shared by Profile pickers and quick-access menus.
    static let supportedProviders = ["claude", "codex", "antigravity", "gemini", "grok", "acp:copilot"]
    private static let supported = Set(supportedProviders)

    @MainActor private static var cache: [String: [Account]] = [:]

    /// Posted on the main actor when a provider's account NAMES change, so an
    /// open pane re-reads `accounts(for:)` (the lists are copied into view
    /// state). Carries the provider as `object`.
    static let didChange = Notification.Name("commandem.agentAccountProfilesDidChange")

    /// Runs one `commandem account ...` call off the main thread. Tests inject
    /// a fake; production runs the CLI.
    @MainActor static var runner: (_ commandemPath: String?, _ args: [String]) async -> CommandemExec.Result = { path, args in
        await CommandemExec.capture(commandemPath: path, args)
    }

    @MainActor private static var refreshingAll = false
    @MainActor private static var lastRefreshAll: Date?

    /// Re-reads every provider's account list (one `account list` per provider,
    /// off the render path) and returns the providers whose account names
    /// changed. Called when the app becomes active, so an account added outside
    /// the app (or on another Mac's login) shows up without a relaunch. Skips
    /// when a pass is in flight or finished within `minimumInterval` seconds.
    @MainActor @discardableResult
    static func refreshAll(commandemPath: String?, now: Date = Date(), minimumInterval: TimeInterval = 2) async -> [String] {
        guard !refreshingAll else { return [] }
        if let last = lastRefreshAll, now.timeIntervalSince(last) < minimumInterval { return [] }
        refreshingAll = true
        defer { refreshingAll = false; lastRefreshAll = now }
        var changed: [String] = []
        for provider in supportedProviders {
            let before = cache[provider]?.map(\.name)
            await refresh(provider, commandemPath: commandemPath)
            if let after = cache[provider]?.map(\.name), after != before { changed.append(provider) }
        }
        return changed
    }

#if DEBUG
    @MainActor static func installForTesting(_ accounts: [String: [Account]]) {
        cache = accounts
        refreshingAll = false
        lastRefreshAll = nil
    }
#endif

    static func supports(_ provider: String) -> Bool { supported.contains(provider) }

    static func productFamilies(for provider: String) -> [String] {
        switch provider {
        case "claude": ["consumer", "commercial"]
        case "codex": ["consumer", "business", "api"]
        case "gemini": ["unpaid_api", "paid_api"]
        default: []
        }
    }

    static func productFamilyLabel(_ value: String) -> String {
        switch value {
        case "consumer": "Consumer subscription"
        case "commercial": "Commercial API"
        case "business": "Business / Enterprise"
        case "api": "API"
        case "unpaid_api": "Unpaid API / AI Studio"
        case "paid_api": "Paid API"
        default: value.replacingOccurrences(of: "_", with: " ").capitalized
        }
    }

    static func permitsAttestation(provider: String, productFamily: String) -> Bool {
        (provider == "claude" || provider == "codex") && productFamily == "consumer"
    }

    static func privacyArguments(provider: String, account: String, productFamily: String,
                                 attestation: String, validityDays: Int) -> [String] {
        ["account", "--agent", provider, "privacy", account,
         "--product-family", productFamily, "--attestation", attestation,
         "--valid-for", "\(max(1, validityDays) * 24)h", "--json"]
    }

    /// Whether a catalog refresh has actually succeeded for this provider.
    /// Before that, accounts(for:) returns only [default] as a placeholder,
    /// which must never be read as "the saved account no longer exists".
    @MainActor static func isLoaded(_ provider: String) -> Bool { cache[provider] != nil }

    /// Grok's account list names only the profiles Commandem created; its own
    /// native state (GROK_HOME or ~/.grok) is the "default" account every other
    /// provider lists first, so the picker always offers it.
    static func withInheritedDefault(_ provider: String, _ accounts: [Account]) -> [Account] {
        guard provider == "grok", !accounts.contains(where: { $0.name == "default" }) else { return accounts }
        return [.init(name: "default", managed: false)] + accounts
    }

    @MainActor static func accounts(for provider: String) -> [Account] {
        cache[provider] ?? [.init(name: "default", managed: false)]
    }

    @MainActor static func refresh(_ provider: String, commandemPath: String?) async {
        _ = await refreshVerified(provider, commandemPath: commandemPath)
    }

    /// A configuration restore needs proof of THIS read succeeding, not just
    /// a cache populated by some earlier picker. Keep ordinary refresh callers
    /// source-compatible while exposing that freshness verdict explicitly.
    @MainActor static func refreshVerified(_ provider: String, commandemPath: String?) async -> Bool {
        guard supports(provider) else { return false }
        let result = await runner(commandemPath, ["account", "--agent", provider, "--json", "list"])
        guard result.ok,
              let data = result.output.data(using: .utf8),
              let decoded = try? JSONDecoder().decode(Envelope.self, from: data) else { return false }
        let accounts = withInheritedDefault(provider, decoded.accounts)
        guard !accounts.isEmpty else { return false }
        let namesBefore = cache[provider]?.map(\.name)
        cache[provider] = accounts
        if namesBefore != accounts.map(\.name) {
            NotificationCenter.default.post(name: didChange, object: provider)
        }
        return true
    }

    @MainActor static func add(_ name: String, provider: String,
                               commandemPath: String?) async -> String? {
        let value = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard supports(provider) else { return "Account profiles are unavailable for this agent." }
        guard !value.isEmpty else { return "Enter an account name." }
        let result = await runner(commandemPath, ["account", "--agent", provider, "--json", "add", value])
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
        ChatProviderModels.discoveredCatalog(for: provider)?.forget(account: name)
        AgentAccountPrefs.removeReferences(to: name, agent: provider)
        WorkModeStore.replaceAccountReferences(provider: provider, account: name)
        return nil
    }

    @MainActor static func updatePrivacy(account: String, provider: String,
                                         productFamily: String, attestation: String,
                                         validityDays: Int,
                                         commandemPath: String?) async -> String? {
        let result = await CommandemExec.capture(
            commandemPath: commandemPath,
            privacyArguments(provider: provider, account: account,
                             productFamily: productFamily, attestation: attestation,
                             validityDays: validityDays))
        guard result.ok else { return result.combined.trimmingCharacters(in: .whitespacesAndNewlines) }
        await refresh(provider, commandemPath: commandemPath)
        return nil
    }
}

enum AgentAccountPrefs {
    private static func globalKey(_ agent: String) -> String {
        "commandem.agentAccount.\(agent).default"
    }
    private static func key(agent: String, project: String, preferenceKey: String?) -> NumberedChatPreferenceKey {
        let owner = (preferenceKey?.isEmpty == false) ? preferenceKey! : project
        return .init("commandem.agentAccount.\(agent).project.", owner: owner)
    }
    private static let legacyCodexGlobal = "commandem.codexAccount.default"
    private static func legacyCodexKey(project: String, preferenceKey: String?) -> NumberedChatPreferenceKey {
        let owner = (preferenceKey?.isEmpty == false) ? preferenceKey! : project
        return .init("commandem.codexAccount.project.", owner: owner)
    }

    static func supports(_ agent: String) -> Bool { AgentAccountProfiles.supports(agent) }

    /// True when the owner has saved a default account for new chats. That is
    /// an explicit choice, so lane balancing leaves it alone.
    static func hasExplicitGlobal(agent: String) -> Bool {
        let defaults = TestPrefsOverride.defaults
        let value = defaults.string(forKey: globalKey(agent))
            ?? (agent == "codex" ? defaults.string(forKey: legacyCodexGlobal) : nil)
        return !(value ?? "").isEmpty
    }

    static func global(agent: String) -> String {
        let defaults = TestPrefsOverride.defaults
        let value = defaults.string(forKey: globalKey(agent))
            ?? (agent == "codex" ? defaults.string(forKey: legacyCodexGlobal) : nil)
            ?? "default"
        return value.isEmpty ? "default" : value
    }
    static func setGlobal(_ name: String, agent: String,
                          callerFile: String = #fileID, callerLine: Int = #line) {
        trace("SET-GLOBAL agent=\(agent) account=\(name)", callerFile, callerLine)
        let defaults = TestPrefsOverride.defaults
        // A shipped Codex-only key may still carry the old selection. Once the
        // generic control is touched, retire it so selecting default cannot
        // fall through and resurrect the legacy account.
        if agent == "codex" { defaults.removeObject(forKey: legacyCodexGlobal) }
        if name == "default" { defaults.removeObject(forKey: globalKey(agent)) }
        else { defaults.set(name, forKey: globalKey(agent)) }
        NotificationCenter.default.post(name: .commandemAgentAccountChanged, object: agent)
    }
    static func account(agent: String, for project: String, preferenceKey: String? = nil) -> String {
        let defaults = TestPrefsOverride.defaults
        if let value = key(agent: agent, project: project, preferenceKey: preferenceKey).read(defaults)
            ?? (agent == "codex" ? legacyCodexKey(project: project, preferenceKey: preferenceKey).read(defaults) : nil) {
            return value
        }
        if let preferenceKey, !preferenceKey.isEmpty, preferenceKey != project,
           let value = key(agent: agent, project: project, preferenceKey: project).read(defaults)
            ?? (agent == "codex" ? legacyCodexKey(project: project, preferenceKey: project).read(defaults) : nil) {
            return value
        }
        return global(agent: agent)
    }
    static func hasOverride(agent: String, for project: String, preferenceKey: String? = nil) -> Bool {
        let defaults = TestPrefsOverride.defaults
        return key(agent: agent, project: project, preferenceKey: preferenceKey).read(defaults) != nil
            || (agent == "codex" && legacyCodexKey(project: project, preferenceKey: preferenceKey).read(defaults) != nil)
    }
    static func set(_ name: String, agent: String, for project: String, preferenceKey: String? = nil,
                    callerFile: String = #fileID, callerLine: Int = #line) {
        let previous = TestPrefsOverride.defaults.string(forKey: key(agent: agent, project: project, preferenceKey: preferenceKey).canonical)
        trace("SET agent=\(agent) project=\(project) key=\(preferenceKey ?? project) \(previous ?? "(unset)")->\(name)",
              callerFile, callerLine)
        key(agent: agent, project: project, preferenceKey: preferenceKey).set(name, in: TestPrefsOverride.defaults)
        NotificationCenter.default.post(name: .commandemAgentAccountChanged, object: agent)
    }
    static func clear(agent: String, for project: String, preferenceKey: String? = nil,
                      callerFile: String = #fileID, callerLine: Int = #line) {
        trace("CLEAR agent=\(agent) project=\(project) key=\(preferenceKey ?? project)", callerFile, callerLine)
        let defaults = TestPrefsOverride.defaults
        key(agent: agent, project: project, preferenceKey: preferenceKey).clear(in: defaults)
        if agent == "codex" { legacyCodexKey(project: project, preferenceKey: preferenceKey).clear(in: defaults) }
        NotificationCenter.default.post(name: .commandemAgentAccountChanged, object: agent)
    }
    /// Every write names its call site in chat_events.log. Added 2026-09-26:
    /// several Codex projects held a persisted "default" after the cold-start
    /// writer was removed (45319f23), and a stored value carries no origin, so
    /// a bug-written default was indistinguishable from a deliberate one. The
    /// next unexpected flip now names its writer instead of needing a hunt.
    private static func trace(_ msg: String, _ file: String, _ line: Int) {
        ChatTrace.note("ACCOUNT-\(msg) via=\(file):\(line)")
    }

    static func removeReferences(to name: String, agent: String) {
        let defaults = TestPrefsOverride.defaults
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
