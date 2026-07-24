import AppKit
import Foundation

/// AppUpdateWatch notices when the INSTALLED app bundle on disk is newer than
/// this running process -- i.e. a rebuild landed and you are now looking at
/// stale code.
///
/// Why this exists (incident 2026-07-22): the app binary was rebuilt at 13:11
/// while the running process had started at 03:47. For over nine hours the
/// window on screen was executing code from before that day's fixes, and the
/// only symptom was "commandem is not responding" -- diagnosed by hand,
/// comparing process start time against the bundle's mtime.
///
/// The post-commit hook DELIBERATELY does not kill the running app to force a
/// relaunch: with parallel agent sessions committing to this repo, that shot
/// the user's app down mid-session on every menubar commit (see the NO-KILL
/// staged install in build.sh). It posts a notification instead -- but a
/// transient banner is missable, which is exactly how nine hours of staleness
/// went unnoticed.
///
/// So the detection belongs IN the app, where it can be persistent rather than
/// transient: the process compares its own launch time against the installed
/// executable's mtime and offers a relaunch when it falls behind. The user
/// stays in control of WHEN (never killed mid-thought), but can no longer be
/// silently stale.
enum AppUpdateWatch {

    /// When this process started. Captured at `start()`, which runs during app
    /// launch -- a few seconds of slack against the real exec time is
    /// irrelevant at the granularity that matters (hours of staleness).
    private static var launchedAt = Date()

    private static let lock = NSLock()
    private static var started = false
    private static var reported = false

    /// How often to stat the bundle. A rebuild is a minutes-long event and the
    /// check is one `stat`, so this is deliberately lazy -- it must never
    /// register as background cost.
    private static let interval: TimeInterval = 30

    /// installedBuildDate is the mtime of the bundle executable ON DISK.
    ///
    /// This reads a PATH, not our open file handle, which is what makes it work
    /// against build.sh's atomic swap: the install moves the old bundle aside
    /// and copies the new one into place, so the running process keeps its
    /// (unlinked) inode while this path resolves to the NEW executable.
    static func installedBuildDate() -> Date? {
        guard let exe = Bundle.main.executableURL else { return nil }
        let attrs = try? FileManager.default.attributesOfItem(atPath: exe.path)
        return attrs?[.modificationDate] as? Date
    }

    /// isStale reports whether a newer build is installed than the one running.
    /// Pure given its inputs so the policy is unit-testable.
    static func isStale(installed: Date?, launched: Date) -> Bool {
        guard let installed else { return false }
        // Strictly newer, with a small grace margin: the bundle we launched
        // FROM is written moments before launch, so an exact-or-near match is
        // our own build, not a newer one.
        return installed.timeIntervalSince(launched) > 5
    }

    /// start begins the background poll (idempotent). `onStale` fires at most
    /// ONCE per process, on the main actor.
    static func start(onStale: @escaping @MainActor () -> Void) {
        // Never nag under the snapshot harnesses -- they launch, render, exit.
        guard ProcessInfo.processInfo.commandemEnv("SNAPSHOT") == nil,
              ProcessInfo.processInfo.commandemEnv("LIVE_SNAPSHOT") == nil else { return }
        lock.lock()
        if started { lock.unlock(); return }
        started = true
        launchedAt = Date()
        lock.unlock()
        schedule(on: DispatchQueue(label: "commandem.updatewatch", qos: .utility), onStale: onStale)
    }

    private static func schedule(on q: DispatchQueue, onStale: @escaping @MainActor () -> Void) {
        q.asyncAfter(deadline: .now() + interval) {
            lock.lock()
            let launched = launchedAt
            let already = reported
            lock.unlock()

            if !already, isStale(installed: installedBuildDate(), launched: launched) {
                lock.lock(); reported = true; lock.unlock()
                // Log to stderr (Console) as well as the in-app surfaces: the
                // whole failure mode here is a signal nobody saw.
                let built = installedBuildDate().map { ISO8601DateFormatter().string(from: $0) } ?? "?"
                FileHandle.standardError.write(Data(
                    "commandem-updatewatch: STALE running build (installed \(built), this process launched \(ISO8601DateFormatter().string(from: launched)))\n".utf8))
                Task { @MainActor in onStale() }
                return  // stop polling; the state cannot un-stale
            }
            schedule(on: q, onStale: onStale)
        }
    }

    /// relaunch quits this process and reopens the installed bundle.
    ///
    /// The reopen is handed to a detached `sh` so it outlives our termination;
    /// `open` then starts the NEW bundle at that path.
    static func relaunch() {
        // Detached "quit, then relaunch": the child sleeps a beat so THIS
        // instance has fully exited before `open` fires (else `open` just
        // re-activates the dying process or the singleton lock rejects the new
        // one). The bundle path is passed as an ARGV element ($1), never
        // interpolated into the script text, so a path containing shell
        // metacharacters ($(), backticks, ...) can't be executed.
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/sh")
        p.arguments = ["-c", "sleep 1; open \"$1\"", "sh", Bundle.main.bundleURL.path]
        do {
            try p.run()
            NSApp.terminate(nil)
        } catch {
            // Couldn't spawn the relauncher -- stay alive rather than quit into
            // nothing. The persistent "Relaunch to update" item lets the user retry.
        }
    }
}
