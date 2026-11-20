import SwiftUI

/// Whether terminal shells outlive the app (owner 2026-11-19: unchecked by
/// default). Presentation and trigger only: which holders belong to Commandem,
/// and how they close, is decided by the Go `open --shell-session close-all`
/// action, which addresses only Commandem's own holder references.
///
/// Off (default): quit and the next launch close every holder Commandem
/// started, so no shell and no restore control survives the app. On: the
/// holders keep running until the owner closes them, as before.
enum TerminalPersistence {
    static let key = "commandem.terminalsKeepRunning"
    static let closeAllArguments = ["open", "--shell-session", "close-all", "--json"]

    /// Unset reads as false, so every existing install starts unchecked.
    static func keepsRunning(_ defaults: UserDefaults = TestPrefsOverride.defaults) -> Bool {
        defaults.bool(forKey: key)
    }

    /// Runs `runner` with the close-all arguments unless the owner opted in.
    /// Returns whether the sweep ran. The runner is injected so tests never
    /// touch a real holder.
    @discardableResult
    static func sweepUnlessKept(defaults: UserDefaults = TestPrefsOverride.defaults,
                                runner: ([String]) -> Bool) -> Bool {
        guard !keepsRunning(defaults) else { return false }
        _ = runner(closeAllArguments)
        return true
    }

    /// Bounded synchronous run for the quit and launch paths, which have no
    /// render loop to block. A hung holder tool is abandoned after `timeout`.
    static func processRunner(commandemPath: String?, timeout: TimeInterval = 4) -> ([String]) -> Bool {
        { args in
            guard let commandemPath else { return false }
            let p = Process()
            p.executableURL = URL(fileURLWithPath: commandemPath)
            p.arguments = args
            p.standardOutput = FileHandle.nullDevice
            p.standardError = FileHandle.nullDevice
            let done = DispatchSemaphore(value: 0)
            p.terminationHandler = { _ in done.signal() }
            guard (try? p.run()) != nil else { return false }
            if done.wait(timeout: .now() + timeout) == .timedOut { p.terminate(); return false }
            return p.terminationStatus == 0
        }
    }
}

/// The Settings row. Kept a small view so the snapshot renders the real row.
struct TerminalPersistenceSettingsRow: View {
    @AppStorage(TerminalPersistence.key, store: TestPrefsOverride.active) private var keepRunning = false
    var body: some View {
        Toggle("Keep terminal sessions running after Commandem quits", isOn: $keepRunning)
        Text("Off (default): quitting Commandem closes its terminal shells, and none are restored on the next launch. On: shells keep running in the background with their history until you close them.")
            .font(.caption).foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
    }
}
