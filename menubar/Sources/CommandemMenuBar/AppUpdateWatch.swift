import AppKit
import CommandemRelaunch
import Foundation
import Observation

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
        let path = CommandemSupportDir.resolved.appendingPathComponent("update_watch.log").path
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
    ///
    /// The wait used to be silent: with a chat mid-turn the first press sat
    /// out the full 8s quit bound showing nothing, and a second press
    /// "worked" only because the first had already emptied the chat registry
    /// (owner, 2026-10-08: "sometimes i need to press relaunch twice").
    /// Now the wait is capped at `relaunchWaitSeconds`, `RelaunchProgress`
    /// names it in the banner and menu, and a second press means "now".
    ///
    /// MECHANISM (2026-10-15, owner force-quit after three Relaunch presses
    /// did nothing for ~16 minutes): when a chat was still BUSY, this
    /// completion fires from `pauseForQuit`'s bounded-wait `DispatchWorkItem`
    /// -- i.e. from INSIDE a currently-executing GCD main-queue callback
    /// (`_dispatch_main_queue_drain` on the stack of the resulting hang
    /// sample). Calling `CommandemRelaunch.relaunch()` (which calls
    /// `NSApplication.terminate(nil)`) synchronously from there is a
    /// deadlock: `terminate(nil)` blocks in a nested run loop once the
    /// delegate replies `.terminateLater`, and libdispatch's main-queue
    /// drain is NOT re-entrant, so `applicationShouldTerminate`'s own later
    /// `DispatchQueue.main.async` reply can never run while nested inside
    /// this same GCD frame -- the app parks in `mach_msg` forever (further
    /// presses are accepted as events but can't make progress either).
    /// Hopping through a `RunLoop.main.perform` block first breaks out of
    /// the GCD frame before `terminate()` is ever called, so the nested
    /// loop AppKit spins afterward is never itself nested inside a GCD
    /// drain. See MainQueueReentrancyTests (menubar/RelaunchSupport) for the
    /// isolated proof.
    @MainActor static func relaunch() {
        let progress = RelaunchProgress.shared
        if progress.inProgress {
            note("relaunch pressed again; not waiting for \(progress.waitingChats) running chat(s)")
            ChatRegistry.shared.forceFinishQuit()
            return
        }
        progress.inProgress = true
        // Mission m-60289f3a, task 768.9: forRelaunch: true is what makes
        // this teardown DETACH a transport-capable chat instead of fully
        // stopping it (ChatTransportAdoption.reserveAdoptableEntries then
        // reattaches it at the relaunched instance's next launch) -- see
        // CommandemChat.detachForRelaunchIfTransportCapable's doc comment for
        // why this is the one caller that opts in, and docs/design-chat-
        // survive-app-recovery.md's "Swift follow-up" item 7 for the trigger.
        ChatRegistry.shared.stopAllForQuit(boundSeconds: relaunchWaitSeconds,
                                           forRelaunch: true,
                                           onWaiting: { progress.waitingChats = $0 }) {
            progress.waitingChats = 0
            RunLoop.main.perform(inModes: [.common]) {
                if !CommandemRelaunch.relaunch(notify: note) {
                    progress.inProgress = false
                    note("relaunch helper refused or failed; application remains open")
                }
            }
        }
    }

    /// A relaunch is a deliberate click, so it waits less than Quit's 8s for a
    /// running turn to reach a clean stop. The turn's unsent/held text is
    /// persisted either way.
    static let relaunchWaitSeconds: TimeInterval = 3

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

/// Observable relaunch state for the banner and menu: whether a relaunch is
/// under way and how many mid-turn chats it is waiting on.
@MainActor @Observable final class RelaunchProgress {
    static let shared = RelaunchProgress()
    var inProgress = false
    var waitingChats = 0

    /// The footer menu's update row. It states how many chats are mid-turn and
    /// nothing about their fate: a relaunch waits up to relaunchWaitSeconds for
    /// each, detaches the ones that can reattach and stops the rest.
    nonisolated static func menuTitle(midTurn: Int) -> String {
        guard midTurn > 0 else { return "Update installed. Relaunch" }
        return "Update installed. Relaunch (\(midTurn) chat\(midTurn == 1 ? "" : "s") mid-turn)"
    }
    nonisolated static func menuSpoken(midTurn: Int) -> String {
        guard midTurn > 0 else { return "Update installed. Relaunch." }
        return "Update installed. Relaunch. \(midTurn) chat\(midTurn == 1 ? " is" : "s are") mid-turn."
    }

    /// Pure label, so the copy is testable without rendering.
    static func buttonTitle(inProgress: Bool, waiting: Int) -> String {
        guard inProgress else { return "Relaunch to Update" }
        guard waiting > 0 else { return "Relaunching…" }
        return "Waiting for \(waiting) running chat\(waiting == 1 ? "" : "s")… Relaunch Now"
    }
}
