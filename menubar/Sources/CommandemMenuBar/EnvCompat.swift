import Foundation

extension ProcessInfo {
    /// Reads a diagnostic environment variable, preferring the canonical
    /// COMMANDEM_<name> and falling back to the legacy POLARIS_<name>, so dev
    /// muscle-memory and old scripts keep working after the brand rename. These
    /// are read Swift-side (snapshot harness, render-storm watchdog, chat
    /// timing), so they don't go through the Go core's env alias.
    func commandemEnv(_ name: String) -> String? {
        environment["COMMANDEM_\(name)"] ?? environment["POLARIS_\(name)"]
    }
}

/// The ONE support-directory resolver every app-side consumer must share.
/// Before this, three independent copies existed (ThemeStore.supportDir,
/// KillSentinel.path, InstanceGuard.supportDir) that each checked a
/// DIFFERENT subset of the override env vars, so a launch isolated via one
/// var (e.g. COMMANDEM_HOME, the Go-core-compatible contract CLAUDE.md
/// documents) still shared real state through whichever resolver didn't
/// check it -- an audited "isolated instance" fix that still wrote into the
/// real support dir and corrupted the real app's lifecycle marker.
///
/// Precedence, narrowest-wins:
/// 1. COMMANDEM_SUPPORT_DIR (or legacy POLARIS_SUPPORT_DIR) -- a Swift-only,
///    non-user-facing knob that redirects ALL app-side state. Exists for the
///    soak/live-snapshot harnesses, which run BESIDE a live app on purpose
///    and need the narrowest possible override; tilde-expanded.
/// 2. COMMANDEM_HOME (or legacy POLARIS_HOME) -- the Go core's own
///    documented override (internal/support.Dir/homeOverride), used
///    VERBATIM with no tilde expansion, matching the Go side exactly so a
///    Swift and Go process sharing this var land in the same directory.
/// 3. The real ~/Library/Application Support/commandem.
///
/// Known remaining gap, not fixed by this resolver alone (recorded honestly
/// rather than overclaimed): UserDefaults are keyed by bundle identifier, not
/// by this directory, so two processes sharing a bundle ID (the common case)
/// still share one defaults domain regardless of any env var here.
enum CommandemSupportDir {
    static var resolved: URL { resolve() }

    static func resolve(environment: [String: String] = ProcessInfo.processInfo.environment,
                        fileManager: FileManager = .default) -> URL {
        let base = fileManager.urls(for: .applicationSupportDirectory, in: .userDomainMask).first
            ?? URL(fileURLWithPath: NSHomeDirectory() + "/Library/Application Support")
        return resolve(environment: environment, applicationSupport: base)
    }

    /// Go's homeOverride selects the first NONEMPTY canonical/legacy value.
    /// A present-but-blank canonical value must not mask a usable legacy one.
    static func resolve(environment: [String: String], applicationSupport: URL) -> URL {
        func firstNonempty(_ keys: [String]) -> String? {
            for key in keys {
                if let value = environment[key]?.trimmingCharacters(in: .whitespacesAndNewlines), !value.isEmpty {
                    return value
                }
            }
            return nil
        }
        if let o = firstNonempty(["COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"]) {
            return URL(fileURLWithPath: (o as NSString).expandingTildeInPath, isDirectory: true)
        }
        if let h = firstNonempty(["COMMANDEM_HOME", "POLARIS_HOME"]) {
            // Match Go's trailing-slash cleanup, including its root-only
            // override falling back to the default (not to the legacy alias).
            var path = h
            while path.hasSuffix("/") { path.removeLast() }
            if !path.isEmpty { return URL(fileURLWithPath: path, isDirectory: true) }
        }
        return applicationSupport.appendingPathComponent("commandem", isDirectory: true)
    }
}
