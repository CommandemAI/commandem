import Foundation

extension ProcessInfo {
    /// Reads a diagnostic environment variable, preferring the canonical
    /// COMMANDEM_<name> and falling back to the legacy POLARIS_<name>, so dev
    /// muscle-memory and old scripts keep working after the brand rename. These
    /// are read Swift-side (snapshot harness, render-storm watchdog, chat
    /// timing), so they don't go through the Go core's env alias. When neither is
    /// set, a stored debug switch (DebugSwitches, Settings > System > Diagnostics)
    /// answers, so a trace survives a normal relaunch. The environment wins.
    func commandemEnv(_ name: String) -> String? {
        environment["COMMANDEM_\(name)"] ?? environment["POLARIS_\(name)"] ?? commandemStoredSwitch(name)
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
/// 1. COMMANDEM_SUPPORT_DIR (or legacy POLARIS_SUPPORT_DIR) -- a shared,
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
        let home = environment["HOME"].flatMap { $0.isEmpty ? nil : $0 } ?? NSHomeDirectory()
        let fallback = applicationSupport.appendingPathComponent("commandem", isDirectory: true).path
        return URL(fileURLWithPath: selectedPath(environment: environment, home: home,
            defaultPath: fallback, authority: false) ?? fallback, isDirectory: true)
    }

    /// Recovery may only transmit an absolute, NUL-free authority. Its home
    /// comes from the supplied environment or fixture, never an owner lookup.
    static func recoveryRoot(environment: [String: String], home: String?) -> String? {
        let base = environment["HOME"].flatMap { $0.isEmpty ? nil : $0 } ?? home
        return selectedPath(environment: environment, home: base, defaultPath: nil, authority: true)
    }

    /// Selection, tilde expansion and cleanup stay together so recovery cannot
    /// silently select a different root from the app or the Go producer.
    private static func selectedPath(environment: [String: String], home: String?,
                                     defaultPath: String?, authority: Bool) -> String? {
        func firstNonempty(_ keys: [String]) -> String? {
            for key in keys {
                if let value = environment[key]?.trimmingCharacters(in: .whitespacesAndNewlines), !value.isEmpty {
                    return value
                }
            }
            return nil
        }
        func admitted(_ path: String) -> Bool {
            !authority || (path.hasPrefix("/") && !path.contains("\0"))
        }
        if var path = firstNonempty(["COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"]) {
            if path == "~" || path.hasPrefix("~/") {
                guard let home, admitted(home) else { return nil }
                path = home + String(path.dropFirst())
            } else if path.hasPrefix("~"), !authority {
                // Preserve the app's native named-user tilde behavior. Recovery
                // cannot consult account records to expand another user's home.
                path = (path as NSString).expandingTildeInPath
            }
            // Validate before URL conversion can turn a relative value into an
            // absolute path or hide an embedded NUL. Never try a broader alias.
            guard admitted(path) else { return nil }
            return cleanPath(path)
        }
        if var path = firstNonempty(["COMMANDEM_HOME", "POLARIS_HOME"]) {
            // Match Go's trailing-slash cleanup, including its root-only
            // override falling back to the default (not to the legacy alias).
            while path.hasSuffix("/") { path.removeLast() }
            if !path.isEmpty { return admitted(path) ? path : nil }
        }
        if let defaultPath { return admitted(defaultPath) ? defaultPath : nil }
        guard let home, admitted(home) else { return nil }
        return cleanPath(home + "/Library/Application Support/commandem")
    }

    /// Match Go's filepath.Clean without consulting the filesystem. Foundation
    /// standardization can rewrite /private/tmp or /private/var through aliases,
    /// changing the exact authority that the Go producer bound to its receipt.
    private static func cleanPath(_ path: String) -> String {
        let absolute = path.hasPrefix("/")
        var components: [Substring] = []
        for component in path.split(separator: "/") {
            if component == "." { continue }
            if component == ".." {
                if let last = components.last, last != ".." {
                    components.removeLast()
                } else if !absolute {
                    components.append(component)
                }
            } else {
                components.append(component)
            }
        }
        let result = (absolute ? "/" : "") + components.joined(separator: "/")
        return result.isEmpty ? "." : result
    }
}
