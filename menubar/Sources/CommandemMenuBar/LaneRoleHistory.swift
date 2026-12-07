import Foundation

/// Remembers which lane role each chat session last ran under, so a chat
/// process that resumes a session under a DIFFERENT role can be told what the
/// session was before (`COMMANDEM_CHAT_PRIOR_LANE_ROLE`). The Go proxy compares
/// it with `COMMANDEM_CHAT_LANE_ROLE` and restarts with a brief at the next turn
/// end when the context is large. A session with no record, or a fresh session,
/// exports nothing: an unknown prior role is never read as a change.
enum LaneRoleHistory {
    static let priorEnvKey = "COMMANDEM_CHAT_PRIOR_LANE_ROLE"
    private static let defaultsKey = "laneRoleHistory.v1"
    /// The recorded value for a lane that ran with no operational role.
    private static let ordinary = "-"
    private static let cap = 400

    /// The role the chat in `namespace` exports now ("" for an ordinary lane).
    @MainActor
    static func currentRole(namespace: String) -> String {
        var env: [String: String] = [:]
        AdmiralTab.exportLaneRole(into: &env, namespace: namespace)
        return env[AdmiralTab.laneRoleEnvKey] ?? ""
    }

    /// Records the role `sessionID` is running under. Called when a session id
    /// is reported (once per session start), never per message.
    static func record(sessionID: String, role: String, defaults: UserDefaults = .standard) {
        let sid = sessionID.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !sid.isEmpty else { return }
        var map = defaults.dictionary(forKey: defaultsKey) as? [String: String] ?? [:]
        let value = role.isEmpty ? ordinary : role
        guard map[sid] != value else { return }
        if map.count >= cap, map[sid] == nil {
            map.keys.sorted().prefix(map.count - cap + 1).forEach { map.removeValue(forKey: $0) }
        }
        map[sid] = value
        defaults.set(map, forKey: defaultsKey)
    }

    /// Exports (or removes, so a stale inherited value never leaks) the role the
    /// resumed session last ran under. A fresh or unrecorded session exports
    /// none; an ordinary lane that is now given a role was a `worker`.
    static func exportPrior(into env: inout [String: String], resume: String?, currentRole: String,
                            defaults: UserDefaults = .standard) {
        env.removeValue(forKey: priorEnvKey)
        guard let sid = resume?.trimmingCharacters(in: .whitespacesAndNewlines), !sid.isEmpty,
              let map = defaults.dictionary(forKey: defaultsKey) as? [String: String],
              let recorded = map[sid] else { return }
        if recorded == ordinary {
            if !currentRole.isEmpty { env[priorEnvKey] = OperationalLaneRole.worker.rawValue }
            return
        }
        env[priorEnvKey] = recorded
    }
}
