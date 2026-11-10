import Foundation

/// Routing hints only. Go Store.Route remains authoritative for scope identity.
/// Callers serialize access; UserDefaults is neither a transaction nor a durable receipt.
enum ChatCheckScopePrefs {
    static let prefix = "commandem.chatCheckScopes."
    static let ordinaryPrefix = "commandem.chatCheckOrdinary."
    static let refusedPrefix = "commandem.chatCheckScopesRefused."
    static let maximumBytes = 65_536
    static let maximumRecords = 256

    struct Context: Codable, Equatable {
        let project: String
        let namespace: String
        let agent: String
        let account: String
    }
    enum Resolution: Equatable {
        case ordinary
        case scope(String)
        case refused(String)
    }
    private struct OrdinaryRecovery: Codable {
        let version: Int
        let context: Context
        var sessions: [String]
    }
    private struct Binding: Codable {
        let context: Context
        let scopeID: String
    }
    private struct Archive: Codable {
        let version: Int
        var sessions: [String: Binding]
    }
    private enum Read {
        case absent
        case archive(Archive)
        case refused
    }

    // Reuse the existing SID storage namespace, including its legacy Claude
    // ownership and account qualification. Do not construct a second key grammar.
    static func storageKey(_ context: Context) -> String {
        prefix + liveKey(context)
    }
    static func refusedKey(_ context: Context) -> String {
        refusedPrefix + liveKey(context)
    }
    static func ordinaryKey(_ context: Context) -> String {
        ordinaryPrefix + liveKey(context)
    }
    private static func liveKey(_ context: Context) -> String {
        let preference = AgentAccountPrefs.sessionPreferenceKey(
            context.namespace, agent: context.agent, account: context.account)
        return ChatLiveSessionPrefs.key(context.project, agent: context.agent,
                                        preferenceKey: preference)
    }
    private static func validString(_ value: String) -> Bool {
        !value.isEmpty && value.utf8.count <= 4096 && !value.contains("\0")
    }
    private static func valid(_ context: Context) -> Bool {
        [context.project, context.namespace, context.agent, context.account].allSatisfy(validString)
    }
    private static func validSession(_ session: String) -> Bool {
        validString(session) && session != "@latest"
    }
    private static func validScope(_ scope: String) -> Bool {
        scope.utf8.count == 24 && scope.utf8.allSatisfy { (48...57).contains($0) || (97...102).contains($0) }
    }
    private static func read(_ context: Context) -> Read {
        let defaults = TestPrefsOverride.defaults
        guard defaults.object(forKey: refusedKey(context)) == nil else { return .refused }
        guard let object = defaults.object(forKey: storageKey(context)) else { return .absent }
        guard let archive = decodeArchive(object, context: context) else { return .refused }
        return .archive(archive)
    }
    private static func decodeArchive(_ object: Any?, context: Context) -> Archive? {
        guard let bytes = object as? Data, bytes.count <= maximumBytes,
              let archive = try? JSONDecoder().decode(Archive.self, from: bytes),
              archive.version == 1, !archive.sessions.isEmpty,
              archive.sessions.count <= maximumRecords,
              archive.sessions.allSatisfy({ session, binding in
                  validSession(session) && validScope(binding.scopeID) && binding.context == context
              }) else { return nil }
        return archive
    }
    private static func ordinaryRecovery(_ context: Context) -> OrdinaryRecovery? {
        guard let bytes = TestPrefsOverride.defaults.object(forKey: ordinaryKey(context)) as? Data,
              bytes.count <= maximumBytes,
              let value = try? JSONDecoder().decode(OrdinaryRecovery.self, from: bytes),
              value.version == 1, value.context == context, !value.sessions.isEmpty,
              value.sessions.count <= maximumRecords,
              Set(value.sessions).count == value.sessions.count,
              value.sessions.allSatisfy(validSession) else { return nil }
        return value
    }

    /// Only an actually accepted fresh ordinary session may recover its exact
    /// SID. Unknown/latest continuations and prior quarantine are preserved.
    @discardableResult
    static func recordFreshOrdinary(sessionID: String, context: Context) -> Bool {
        guard valid(context), validSession(sessionID) else { return false }
        let defaults = TestPrefsOverride.defaults
        if decodeArchive(defaults.object(forKey: storageKey(context)), context: context)?.sessions[sessionID] != nil {
            return false // A provider event cannot reclassify a known checked SID.
        }
        guard case .refused = read(context) else { return true }
        var value: OrdinaryRecovery
        if defaults.object(forKey: ordinaryKey(context)) == nil {
            value = OrdinaryRecovery(version: 1, context: context, sessions: [])
        } else {
            guard let previous = ordinaryRecovery(context) else { return false }
            value = previous
        }
        if !value.sessions.contains(sessionID) { value.sessions.append(sessionID) }
        guard value.sessions.count <= maximumRecords else { return false }
        let encoder = JSONEncoder(); encoder.outputFormatting = [.sortedKeys]
        guard let bytes = try? encoder.encode(value), bytes.count <= maximumBytes else { return false }
        defaults.set(bytes, forKey: ordinaryKey(context))
        return defaults.object(forKey: ordinaryKey(context)) as? Data == bytes
    }

    static func resolve(context: Context, sessionID: String?) -> Resolution {
        // A deliberate fresh start neither reads nor inherits old routing hints.
        guard let sessionID else { return .ordinary }
        guard valid(context), validString(sessionID) else {
            return .refused("Checked-chat routing identity is invalid.")
        }
        switch read(context) {
        case .absent: return .ordinary
        case .refused:
            if sessionID != "@latest", ordinaryRecovery(context)?.sessions.contains(sessionID) == true,
               decodeArchive(TestPrefsOverride.defaults.object(forKey: storageKey(context)), context: context)?.sessions[sessionID] == nil {
                return .ordinary
            }
            return .refused("Checked-chat routing record is unavailable; choose New conversation to start fresh. Existing checked records are retained.")
        case .archive(let archive):
            guard sessionID != "@latest" else {
                return .refused("Checked-chat routing requires the exact recorded session, not latest.")
            }
            guard let binding = archive.sessions[sessionID] else { return .ordinary }
            return .scope(binding.scopeID)
        }
    }

    @discardableResult
    static func record(scopeID: String, sessionID: String, context: Context) -> Bool {
        guard valid(context) else { return false }
        let previous = read(context)
        var archive: Archive
        let hadArchive: Bool
        switch previous {
        case .absent: archive = Archive(version: 1, sessions: [:]); hadArchive = false
        case .refused: return false // Preserve malformed/future/poisoned state.
        case .archive(let value): archive = value; hadArchive = true
        }
        guard validScope(scopeID), validSession(sessionID) else {
            if hadArchive { poison(context) }
            return false
        }
        if let existing = archive.sessions[sessionID], existing.scopeID != scopeID {
            poison(context) // Never silently rebind an exact session to another scope.
            return false
        }
        archive.sessions[sessionID] = Binding(context: context, scopeID: scopeID)
        guard archive.sessions.count <= maximumRecords else { poison(context); return false }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        guard let bytes = try? encoder.encode(archive), bytes.count <= maximumBytes else {
            poison(context); return false
        }
        let defaults = TestPrefsOverride.defaults
        defaults.set(bytes, forKey: storageKey(context))
        guard defaults.object(forKey: storageKey(context)) as? Data == bytes else {
            poison(context); return false
        }
        return true
    }

    private static func poison(_ context: Context) {
        // Preserve the old archive. This separate exact-slot marker also makes
        // a dropped/partial map write fail closed on the next nonfresh lookup.
        // Best effort only: the caller must suppress SID advancement on false.
        TestPrefsOverride.defaults.set(Data("{\"version\":1,\"reason\":\"scope_record_refused\"}".utf8),
                                       forKey: refusedKey(context))
    }
}
