#if DEBUG
import CryptoKit
import Foundation

/// Supported persistent synthetic namespace. This is not memory isolation or
/// evidence of Foundation's physical persistence location/search implementation.
@MainActor
final class AppTestDriverOwnedPreferences {
    enum Refusal: Error { case unavailableSuite, preexistingDomain, hookAlreadyInstalled }
    static func suiteName(root: URL) -> String {
        "commandem.debug.raw-driver." + SHA256.hash(data: Data(root.path.utf8))
            .map { String(format: "%02x", $0) }.joined()
    }

    let suiteName: String
    let defaults: UserDefaults
    let initialDomainAbsent: Bool
    private var priorHook: UserDefaults?
    private var hookInstalled = false
    private(set) var hookRestored = false
    private(set) var cleanupRequested = false
    private(set) var logicalDomainEmptyAfterCleanup = false

    init(root: URL) throws {
        let name = Self.suiteName(root: root)
        guard let store = UserDefaults(suiteName: name) else { throw Refusal.unavailableSuite }
        // Only this derived synthetic domain is inspected. Even an existing
        // empty domain refuses; refusal never removes it or seeds anything.
        guard store.persistentDomain(forName: name) == nil else { throw Refusal.preexistingDomain }
        suiteName = name; defaults = store; initialDomainAbsent = true
    }

    func installHook() throws {
        guard !hookInstalled, !hookRestored, !cleanupRequested else { throw Refusal.hookAlreadyInstalled }
        priorHook = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        hookInstalled = true
    }

    /// Call only after this fixture's views/controllers/writers have finished.
    @discardableResult
    func restoreHookAfterCleanup() -> Bool {
        guard hookInstalled else { return hookRestored }
        guard TestPrefsOverride.active === defaults else { return false }
        TestPrefsOverride.active = priorHook
        priorHook = nil; hookInstalled = false; hookRestored = true
        return true
    }

    /// This object's successful initial absence check is its ownership proof.
    /// API readback does not imply a daemon flush or physical file deletion.
    @discardableResult
    func removeOwnedDomainAfterCleanup(writersJoined: Bool, windowsClosed: Bool) -> Bool {
        guard writersJoined, windowsClosed, !hookInstalled, !cleanupRequested else { return false }
        cleanupRequested = true
        defaults.removePersistentDomain(forName: suiteName)
        // Foundation may retain an empty dictionary after removal; this proves
        // no configured values in the logical domain, not physical deletion.
        logicalDomainEmptyAfterCleanup = defaults.persistentDomain(forName: suiteName)?.isEmpty ?? true
        return logicalDomainEmptyAfterCleanup
    }
}
#endif
