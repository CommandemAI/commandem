import AppKit
import Combine
import Foundation
import Sparkle
import SwiftUI

/// What the Info.plist says about the update channel. Pure and injectable so
/// tests never read the real bundle or the real defaults.
///
/// Trigger (owner, 2026-11-16): "Yes, add Sparkle; host the feed and downloads
/// on my own site". Mechanism: a packaged build carries SUFeedURL and
/// SUPublicEDKey (written by scripts/package-app.sh from the environment);
/// menubar/build.sh never writes them. Change: the updater exists only when
/// BOTH are present, so a developer build has no updater, no network check
/// and no menu item. There is no default feed URL anywhere in source.
enum UpdaterConfiguration: Equatable {
    /// Neither key present: a developer build. Silent by design.
    case off
    /// Exactly one key, or an unusable value. Not configured; `diagnostic`
    /// names what is wrong so a bad package is not mistaken for a dev build.
    case incomplete(String)
    case ready(feedURL: URL, publicKey: String)

    static let feedURLKey = "SUFeedURL"
    static let publicKeyKey = "SUPublicEDKey"

    static func read(from info: [String: Any]) -> UpdaterConfiguration {
        func text(_ key: String) -> String? {
            guard let s = (info[key] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines),
                  !s.isEmpty else { return nil }
            return s
        }
        let feed = text(feedURLKey), key = text(publicKeyKey)
        switch (feed, key) {
        case (nil, nil):
            return .off
        case (nil, _):
            return .incomplete("\(publicKeyKey) is set but \(feedURLKey) is missing; updates are disabled.")
        case (_, nil):
            return .incomplete("\(feedURLKey) is set but \(publicKeyKey) is missing; updates are disabled.")
        case let (f?, k?):
            guard let url = URL(string: f), url.scheme?.lowercased() == "https", url.host != nil else {
                return .incomplete("\(feedURLKey) must be an https URL; updates are disabled.")
            }
            return .ready(feedURL: url, publicKey: k)
        }
    }

    var isReady: Bool { if case .ready = self { return true } else { return false } }

    var diagnostic: String? { if case .incomplete(let why) = self { return why } else { return nil } }

    /// The menu item model: nil means "show no item".
    var menuTitle: String? { isReady ? "Check for Updates\u{2026}" : nil }
}

/// The seam between Sparkle's relaunch and the app's own relaunch guard (the
/// admission check plus the chat pause/detach the "Relaunch to update" button
/// runs). The guard calls `proceed` exactly when it is safe to restart; if the
/// user declines or it refuses, it never calls it and the relaunch stays
/// postponed. Production adapter: `AppUpdateWatch.relaunchForUpdate`.
@MainActor protocol UpdateRelaunchGuard: AnyObject {
    func prepareForRelaunch(proceed: @escaping @MainActor () -> Void)
}

/// Owns Sparkle's standard updater when, and only when, the build is a package.
/// Created lazily and cheaply (it only reads configuration); Sparkle itself is
/// started once from `AppUpdateWatch.start` at app launch, never from a view.
/// Sparkle's own consent flow applies: no automatic check or download is
/// enabled here, so Sparkle asks the user on its second launch.
final class UpdaterController: NSObject, ObservableObject, SPUUpdaterDelegate {
    @MainActor static let shared = UpdaterController(info: Bundle.main.infoDictionary ?? [:])

    let configuration: UpdaterConfiguration
    /// True once Sparkle reports it will install an update and relaunch. While
    /// set, the developer-build "Relaunch to update" prompt stays quiet.
    @MainActor @Published private(set) var installInProgress = false
    @MainActor @Published private(set) var canCheckForUpdates = false
    @MainActor private(set) var standardController: SPUStandardUpdaterController?

    /// Set once at launch (AppUpdateWatch.start). Without a guard Sparkle's
    /// relaunch is not postponed, so production always installs one.
    @MainActor var relaunchGuard: UpdateRelaunchGuard?

    private let makeUpdater: (SPUUpdaterDelegate) -> SPUStandardUpdaterController?
    private var observation: NSKeyValueObservation?

    init(info: [String: Any],
         makeUpdater: @escaping (SPUUpdaterDelegate) -> SPUStandardUpdaterController? = {
             SPUStandardUpdaterController(startingUpdater: true, updaterDelegate: $0, userDriverDelegate: nil)
         }) {
        self.configuration = UpdaterConfiguration.read(from: info)
        self.makeUpdater = makeUpdater
        super.init()
    }

    /// Start Sparkle if configured. Idempotent. Returns whether an updater runs.
    @MainActor @discardableResult
    func start() -> Bool {
        guard configuration.isReady else { return false }
        if standardController != nil { return true }
        guard let controller = makeUpdater(self) else { return false }
        standardController = controller
        observation = controller.updater.observe(\.canCheckForUpdates, options: [.initial, .new]) { [weak self] updater, _ in
            let can = updater.canCheckForUpdates
            Task { @MainActor in self?.canCheckForUpdates = can }
        }
        return true
    }

    @MainActor func checkForUpdates() {
        standardController?.checkForUpdates(nil)
    }

    // MARK: SPUUpdaterDelegate

    func updater(_ updater: SPUUpdater, willInstallUpdate item: SUAppcastItem) {
        // Sparkle's delegate is main-thread-only. Keep transition order exact;
        // a deferred installing task must not run after a terminal callback.
        MainActor.assumeIsolated { self.markInstalling() }
    }

    func updater(_ updater: SPUUpdater, didAbortWithError error: Error) {
        MainActor.assumeIsolated { self.installInProgress = false }
    }

    func userDidCancelDownload(_ updater: SPUUpdater) {
        MainActor.assumeIsolated { self.installInProgress = false }
    }

    /// Core of `shouldPostponeRelaunchForUpdate`: returns true when Sparkle must
    /// wait; `installHandler` then runs once, only after the guard completes.
    @MainActor func requestRelaunch(installHandler: @escaping () -> Void) -> Bool {
        guard let guardian = relaunchGuard else { return false }
        var fired = false
        guardian.prepareForRelaunch {
            guard !fired else { return }
            fired = true
            installHandler()
        }
        return true
    }

    func updater(_ updater: SPUUpdater, shouldPostponeRelaunchForUpdate item: SUAppcastItem,
                 untilInvokingBlock installHandler: @escaping () -> Void) -> Bool {
        // Sparkle calls its delegate on the main thread and needs the answer
        // synchronously; the guard's own work is asynchronous.
        MainActor.assumeIsolated { requestRelaunch(installHandler: installHandler) }
    }

    @MainActor func markInstalling() { installInProgress = true }
}

/// The one "Check for Updates…" control, shared by the app menu and the
/// menubar menu. Renders nothing unless the build is configured, and reads
/// only cached state (no Sparkle call on the render path).
struct UpdaterMenuItem: View {
    @ObservedObject private var updater = UpdaterController.shared

    var body: some View {
        if let title = updater.configuration.menuTitle {
            Button(title) { updater.checkForUpdates() }
                .disabled(!updater.canCheckForUpdates)
        }
    }
}
