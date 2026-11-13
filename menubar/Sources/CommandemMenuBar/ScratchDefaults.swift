import Darwin
import Foundation

/// ScratchDefaults: the ONE way tests and harnesses create a throwaway
/// `UserDefaults(suiteName:)`.
///
/// Trigger (2026-11-12): ~/Library/Preferences held ~148k files (2.7 GB), at
/// least 67k of them Commandem test/harness suites nobody removed
/// (commandem-chat-pane-test*, commandem.tests.deferredChatFollow.*, ...).
/// Every commit hook's Swift run added more, and enumerating defaults domains
/// took minutes. Mechanism: each suite creates `<name>.plist` in
/// ~/Library/Preferences and nothing in 260 call sites deleted it.
/// Change: suites made through this function are registered and removed
/// (`removePersistentDomain` plus the plist file) when the process exits, or
/// earlier via `ScratchDefaultsRegistry.cleanupAll()`. It is a drop-in for
/// `UserDefaults(suiteName:)`; HarnessPrefsGuardTests forbids the raw call
/// elsewhere in Tests/ and the harness files.
func ScratchDefaults(suiteName: String) -> UserDefaults? {
    guard let d = UserDefaults(suiteName: suiteName) else { return nil }
    ScratchDefaultsRegistry.register(suiteName)
    return d
}

enum ScratchDefaultsRegistry {
    private static let lock = NSLock()
    nonisolated(unsafe) private static var names = Set<String>()
    nonisolated(unsafe) private static var hooked = false

    /// Real domains that must never be removed, whatever a caller passes.
    static func isProtected(_ name: String) -> Bool {
        name == "CommandemMenuBar" || name.hasPrefix("com.scarcrux.")
            || name == Bundle.main.bundleIdentifier || name == "NSGlobalDomain"
            || name == "com.apple.dt.xctest.tool" || name == "xctest"
    }

    static func register(_ name: String) {
        lock.lock(); defer { lock.unlock() }
        guard !isProtected(name) else { return }
        names.insert(name)
        if !hooked { hooked = true; atexit { ScratchDefaultsRegistry.cleanupAll() } }
    }

    /// Registered suite names not yet cleaned (for tests).
    static var pending: Set<String> { lock.lock(); defer { lock.unlock() }; return names }

    static func plistURL(for name: String) -> URL {
        URL(fileURLWithPath: NSHomeDirectory())
            .appendingPathComponent("Library/Preferences/\(name).plist")
    }

    static func cleanupAll() {
        lock.lock()
        let batch = names
        names.removeAll()
        lock.unlock()
        for name in batch where !isProtected(name) {
            UserDefaults().removePersistentDomain(forName: name)
            try? FileManager.default.removeItem(at: plistURL(for: name))
        }
    }
}
