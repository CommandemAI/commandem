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
