import Foundation

/// Snapshot chat origin before a sheet/fanout boundary. Origin-free actions
/// supply Standard directly; this helper never reads a global selection.
enum CommandemDispatchPrivacy {
    @MainActor
    static func capture(project: String, registryPreferenceKey: String) -> PrivacyMode {
        PrivacyModePrefs.effective(project: project, paneKey: registryPreferenceKey)
    }

    static func environment(privacyMode: PrivacyMode,
                            inherited: [String: String] = ProcessInfo.processInfo.environment) -> [String: String] {
        var environment = inherited
        environment.removeValue(forKey: "COMMANDEM_PRIVACY_MODE")
        environment.removeValue(forKey: "COMMANDEM_CHAT_INCOGNITO")
        if privacyMode.usesEphemeralRetention {
            environment["COMMANDEM_PRIVACY_MODE"] = privacyMode.rawValue
            environment["COMMANDEM_CHAT_INCOGNITO"] = "1"
        }
        return environment
    }
}
