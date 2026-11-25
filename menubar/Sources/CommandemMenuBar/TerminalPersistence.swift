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

    // A terminal holds one continuous buffer. Returning to Standard cannot
    // make the output from an earlier private interval safe to archive.
    private final class PrivateIntervals: @unchecked Sendable {
        private final class Scope: NSObject {
            var all = false
            var projects: Set<String> = []
        }
        private let lock = NSLock()
        private let scopes = NSMapTable<UserDefaults, Scope>.weakToStrongObjects()

        func record(project: String?, defaults: UserDefaults) {
            lock.withLock {
                let scope = scopes.object(forKey: defaults) ?? Scope()
                if let project { scope.projects.insert(project) }
                else { scope.all = true }
                scopes.setObject(scope, forKey: defaults)
            }
        }

        func read(defaults: UserDefaults) -> (all: Bool, projects: Set<String>) {
            lock.withLock {
                let scope = scopes.object(forKey: defaults)
                return (scope?.all ?? false, scope?.projects ?? [])
            }
        }
    }

    private static let privateIntervals = PrivateIntervals()

    static func enteredPrivateMode(project: String?, defaults: UserDefaults) {
        privateIntervals.record(project: project, defaults: defaults)
        if defaults === UserDefaults.standard {
            purgeHistory(project: project, excludeLive: true)
        }
    }

    static func purgeHistory(project: String? = nil, excludeLive: Bool = false) {
        guard !SeededDemoWorkspace.active else { return }
        Task {
            let result = await CommandemExec.capture(
                commandemPath: ChatTransportAdoption.resolveCommandemPathForLaunch(),
                purgeArguments(project: project, excludeLive: excludeLive), timeout: 10)
            if !result.ok {
                NSLog("Commandem: terminal scrollback cleanup could not complete")
            }
        }
    }

    static func purgeArguments(project: String? = nil, excludeLive: Bool = false) -> [String] {
        ["open", "--shell-session", "purge-scrollback", "--json"]
            + (excludeLive ? ["--exclude-scrollback"] : [])
            + (project.map { [$0] } ?? [])
    }

    static func applyHistoryPrivacyAtLaunch(defaults: UserDefaults = TestPrefsOverride.defaults) {
        guard defaults === UserDefaults.standard else { return }
        if !TerminalHistoryPreference.isOn(defaults) {
            purgeHistory()
        }
        if PrivacyModePrefs.effective(defaults: defaults) != .standard {
            enteredPrivateMode(project: nil, defaults: defaults)
        } else {
            for project in storedPrivacyProjects(defaults) where
                PrivacyModePrefs.effective(project: project, defaults: defaults) != .standard {
                enteredPrivateMode(project: project, defaults: defaults)
            }
        }
    }

    private static func storedPrivacyProjects(_ defaults: UserDefaults) -> [String] {
        let prefix = PrivacyModePrefs.projectKey("")
        return defaults.dictionaryRepresentation().keys
            .filter { $0.hasPrefix(prefix) }.map { String($0.dropFirst(prefix.count)) }
    }

    static func quitArguments(projects: [String], defaults: UserDefaults) -> [String] {
        let intervals = privateIntervals.read(defaults: defaults)
        guard TerminalHistoryPreference.isOn(defaults), !intervals.all,
              PrivacyModePrefs.effective(defaults: defaults) == .standard else {
            return closeAllArguments
        }
        let skipped = Set((projects + storedPrivacyProjects(defaults)).filter {
            PrivacyModePrefs.effective(project: $0, defaults: defaults) != .standard
        }).union(intervals.projects)
        return closeAllArguments + ["--save-scrollback"] + skipped.sorted().flatMap { ["--skip-project", $0] }
    }

    /// Runs `runner` with the close-all arguments unless the owner opted in.
    /// Returns whether the sweep ran. The runner is injected so tests never
    /// touch a real holder.
    @discardableResult
    static func sweepUnlessKept(defaults: UserDefaults = TestPrefsOverride.defaults,
                                projects: [String]? = nil, runner: ([String]) -> Bool) -> Bool {
        guard !keepsRunning(defaults) else { return false }
        _ = runner(projects.map { quitArguments(projects: $0, defaults: defaults) } ?? closeAllArguments)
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

/// Whether opening a project's Terminal view with no live shell starts one
/// (owner 2026-11-25: on by default). A kept session is resumed first by the
/// view's own restore; this only decides what an empty pane does. Unset reads
/// as ON.
enum TerminalAutoStart {
    static let key = "commandem.terminalStartOnOpen"

    static func isOn(_ defaults: UserDefaults = TestPrefsOverride.defaults) -> Bool {
        defaults.object(forKey: key) == nil ? true : defaults.bool(forKey: key)
    }

    /// Calls `start` once when the preference is on and nothing is live.
    /// Returns whether it ran. The starter is injected so tests never spawn
    /// a shell.
    @discardableResult @MainActor
    static func startIfNeeded(defaults: UserDefaults = TestPrefsOverride.defaults,
                              liveCount: Int, start: () async -> Void) async -> Bool {
        guard isOn(defaults), liveCount == 0 else { return false }
        await start()
        return true
    }
}

/// The Settings rows. Kept a small view so the snapshot renders the real rows.
struct TerminalPersistenceSettingsRow: View {
    @AppStorage(TerminalPersistence.key, store: TestPrefsOverride.active) private var keepRunning = false
    @AppStorage(TerminalAutoStart.key, store: TestPrefsOverride.active) private var startOnOpen = true
    var body: some View {
        Toggle("Start a terminal when I open the Terminal view", isOn: $startOnOpen)
        Text("On (default): opening Terminal resumes a kept shell, or starts a new one when none is running. Off: the pane shows a Start terminal button instead.")
            .font(.caption).foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
        Toggle("Keep terminal sessions running after Commandem quits", isOn: $keepRunning)
        Text("Off (default): quitting Commandem closes its terminal shells, and eligible scrollback can be restored. On: shells keep running in the background with their history until you close them.")
            .font(.caption).foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
        TerminalHistorySettingsRow()
    }
}
