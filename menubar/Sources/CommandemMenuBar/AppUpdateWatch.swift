import AppKit
import CommandemRelaunch
import Foundation

/// Commandem's binding to the repository-owned, independent relaunch helper.
///
/// This binding retains the behaviors pinned by Commandem's incident tests: read the
/// bundle by PATH so an atomic install swap is visible, never let an install
/// force-restart a running app, and surface the result PERSISTENTLY because a
/// transient notification is exactly what went unnoticed for nine hours.
///
/// This file keeps only what is commandem-specific: the app name in logs and
/// the snapshot-harness env vars that must suppress the nag.
enum AppUpdateWatch {
    private static var config: CommandemRelaunch.Config {
        .init(interval: 30,
              suppressWhenEnvSet: ["COMMANDEM_SNAPSHOT", "POLARIS_SNAPSHOT",
                                   "COMMANDEM_LIVE_SNAPSHOT", "POLARIS_LIVE_SNAPSHOT"])
    }

    /// Fires at most once per process, on the main actor.
    static func start(onStale: @escaping @MainActor () -> Void) {
        // Breadcrumb to a readable file. The user reported "there is no update
        // option" while running an 84-minute-stale build, and the detection
        // logic verifies CORRECT in isolation -- so the failure is somewhere
        // between the poll firing and the menu showing it, and reading the
        // code did not settle which. NSLog does not reach a launched app's
        // stderr, so this writes where it can actually be read.
        note("watch armed (launch=\(ISO8601DateFormatter().string(from: Date())))")
        CommandemRelaunch.watch(config) { info in
            note("STALE detected: installed=\(ISO8601DateFormatter().string(from: info.installedAt)) " +
                 "launched=\(ISO8601DateFormatter().string(from: info.launchedAt))")
            onStale()
            note("onStale delivered -- model.updateAvailable should now be true")
        }
    }

    /// Append one line to <support>/update_watch.log (size-capped by rewrite).
    static func note(_ msg: String) {
        let dir = (NSHomeDirectory() as NSString)
            .appendingPathComponent("Library/Application Support/Commandem")
        let path = (dir as NSString).appendingPathComponent("update_watch.log")
        let line = "\(ISO8601DateFormatter().string(from: Date()))  \(msg)\n"
        if let h = FileHandle(forWritingAtPath: path) {
            h.seekToEndOfFile(); h.write(Data(line.utf8)); try? h.close()
        } else {
            try? line.write(toFile: path, atomically: false, encoding: .utf8)
        }
    }

    /// Quits and reopens the installed bundle -- after the graceful chat pause.
    ///
    /// Keep the graceful pause FIRST. The independent helper additionally waits
    /// for this PID to exit (bounded, no forced kill), instead of guessing that
    /// a one-second sleep is enough for the termination delegate.
    @MainActor static func relaunch() {
        ChatRegistry.shared.stopAllForQuit {
            if !CommandemRelaunch.relaunch() { note("relaunch helper refused or failed; application remains open") }
        }
    }

    /// Re-checks staleness on demand, independent of the background poll.
    ///
    /// The poll fires at most once per process by design (staleness cannot
    /// un-happen), which makes it a single point of failure: if that one
    /// firing is missed for any reason, the app NEVER tells the user again
    /// and they keep running old code -- exactly the nine-hour incident this
    /// was built to prevent, and what happened again today across several
    /// installs. Calling this when the window activates makes the answer
    /// cheap and repeatable: one stat, and the user finds out the next time
    /// they look at the app rather than never.
    /// The durable failure record the post-commit hook copies to
    /// <support>/hook_build_failed when a background app build dies (and
    /// removes on the next success). The key=value header up to "---";
    /// the build-log tail below it is for humans.
    struct HookBuildFailure: Equatable {
        var sha = ""
        var at = ""
        var reason = ""
        var log = ""
        var shortSHA: String { String(sha.prefix(8)) }
    }

    static var hookBuildFailurePath: String {
        ThemeStore.supportDir.appendingPathComponent("hook_build_failed").path
    }

    /// Pure; unit-tested. nil for an empty/unparseable file (no sha).
    static func parseHookBuildFailure(_ text: String) -> HookBuildFailure? {
        var f = HookBuildFailure()
        for line in text.split(separator: "\n", omittingEmptySubsequences: false) {
            if line.trimmingCharacters(in: .whitespaces) == "---" { break }
            guard let eq = line.firstIndex(of: "=") else { continue }
            let k = line[..<eq].trimmingCharacters(in: .whitespaces)
            let v = line[line.index(after: eq)...].trimmingCharacters(in: .whitespaces)
            switch k {
            case "sha": f.sha = v
            case "at": f.at = v
            case "reason": f.reason = v
            case "log": f.log = v
            default: break
            }
        }
        return f.sha.isEmpty ? nil : f
    }

    /// One small read, off any render path (called on activate + at start).
    @MainActor
    static func recheckHookBuild(_ model: CommandemModel) {
        let current = (try? String(contentsOfFile: hookBuildFailurePath, encoding: .utf8))
            .flatMap(parseHookBuildFailure)
        guard current != model.hookBuildFailure else { return }
        if let current { note("hook build FAILED at \(current.shortSHA): \(current.reason)") }
        model.hookBuildFailure = current
    }

    @MainActor
    static func recheck(_ model: CommandemModel) {
        recheckHookBuild(model)
        let launched = ProcessInfo.processInfo.systemUptime
        _ = launched  // (uptime unused; kept for future logging)
        guard let installed = CommandemRelaunch.installedBuildDate(),
              installed > processStart else { return }
        let revision = observationRevision(installed)
        guard !model.updateAvailable || model.updateObservationRevision != revision else { return }
        note("recheck found a newer build: installed=" +
             ISO8601DateFormatter().string(from: installed))
        model.updateObservationRevision = revision
        model.updateAvailable = true
        model.flash("\u{2191} New build installed. Relaunch to update.")
    }

    /// This process's start time, for the on-demand recheck.
    static let processStart = Date()

    /// Exposed for the existing unit tests, which pin the policy here.
    static func isStale(installed: Date?, launched: Date) -> Bool {
        CommandemRelaunch.isStale(installed: installed, launched: launched)
    }

    static func installedBuildDate() -> Date? { CommandemRelaunch.installedBuildDate() }

    static func observationRevision() -> String {
        observationRevision(installedBuildDate())
    }

    static func observationRevision(_ installed: Date?) -> String {
        guard let installed else { return "installed-build" }
        return String(Int(installed.timeIntervalSince1970))
    }
}
