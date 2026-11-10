/// Display-wire capability only. This never grants tool, privacy or policy authority.
/// An older helper ignores this environment key; typed history metadata still
/// has to qualify before the app can enter saved-history browsing.
enum ChatHistoryClientCapability {
    static let environmentKey = "COMMANDEM_CHAT_HISTORY_DISPLAY"
    static let supportedValue = "pages-v1"

    static func applying(to environment: [String: String], agent: String,
                         usesEphemeralRetention: Bool) -> [String: String] {
        var result = environment
        if ["codex", "claude"].contains(agent), !usesEphemeralRetention {
            result[environmentKey] = supportedValue
        } else {
            // Never let an inherited display opt-in escape to another provider
            // or a launch that does not retain provider history.
            result.removeValue(forKey: environmentKey)
        }
        return result
    }
}
