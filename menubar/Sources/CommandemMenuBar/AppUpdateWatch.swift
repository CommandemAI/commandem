import AppKit
import AppRelaunch
import Foundation

/// Commandem's binding to the shared `AppRelaunch` package.
///
/// The detection + relaunch mechanics now live in the standalone AppRelaunch
/// package (example-org/private-repo) so sibling apps (pathem) get the same
/// behavior by depending on the same repo instead of re-deriving it --
/// including the non-obvious parts that took an incident to learn: read the
/// bundle by PATH so an atomic install swap is visible, never let an install
/// force-restart a running app, and surface the result PERSISTENTLY because a
/// transient notification is exactly what went unnoticed for nine hours.
///
/// This file keeps only what is commandem-specific: the app name in logs and
/// the snapshot-harness env vars that must suppress the nag.
enum AppUpdateWatch {
    private static var config: AppRelaunch.Config {
        .init(appName: "commandem",
              interval: 30,
              suppressWhenEnvSet: ["COMMANDEM_SNAPSHOT", "POLARIS_SNAPSHOT",
                                   "COMMANDEM_LIVE_SNAPSHOT", "POLARIS_LIVE_SNAPSHOT"])
    }

    /// Fires at most once per process, on the main actor.
    static func start(onStale: @escaping @MainActor () -> Void) {
        AppRelaunch.watch(config) { _ in onStale() }
    }

    /// Quits and reopens the installed bundle.
    static func relaunch() { AppRelaunch.relaunch() }

    /// Exposed for the existing unit tests, which pin the policy here.
    static func isStale(installed: Date?, launched: Date) -> Bool {
        AppRelaunch.isStale(installed: installed, launched: launched)
    }

    static func installedBuildDate() -> Date? { AppRelaunch.installedBuildDate() }
}
