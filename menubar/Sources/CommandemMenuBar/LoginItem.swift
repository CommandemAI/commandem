import Foundation
import ServiceManagement

// LoginItem wraps the modern, sanctioned login-item API
// (SMAppService, macOS 13+ — no LaunchAgent plist to litter, no
// dependency). An app-lifecycle preference, not project logic, so it
// correctly lives in the Swift shell (the Go CLI has no bundle
// identity to register).
//
// SMAppService registers by bundle *identifier* but records the
// launched bundle's *path*. If the .app moves (e.g. dev build dir ->
// /Applications) the recorded path goes stale and login launch
// silently breaks. So we track which path we last registered and
// re-point on a move — self-healing — alongside the user's intent.
enum LoginItem {
    private static let wantedKey = "loginItem.wanted"        // user intent
    private static let pathKey = "loginItem.registeredPath"  // last registered bundle
    private static let initKey = "loginItem.didInit"

    /// True when the app is currently registered to launch at login.
    ///
    /// CACHED, and the cache is load-bearing: SMAppService.status is a
    /// synchronous XPC round-trip to launchd (mach_msg). The tray menu's
    /// Toggle reads this in its Binding get, and a Menu builds content
    /// EAGERLY -- so every menu content re-eval blocked the main thread on
    /// IPC (127 of MenuContent's 128 main-thread samples in the 2026-07-26
    /// hang capture sat under -[SMAppService status]). Render paths must
    /// only ever hit this cache; it is seeded on first read and kept fresh
    /// by setEnabled (which reconcileAtLaunch also routes through). An
    /// external flip in System Settings shows after relaunch -- the price
    /// of never doing IPC in a render path.
    private static var cachedEnabled: Bool?
    static var isEnabled: Bool {
        if let c = cachedEnabled { return c }
        let v = SMAppService.mainApp.status == .enabled
        cachedEnabled = v
        return v
    }

    /// Register / unregister, recording intent + the bundle path the
    /// registration points at. Throws the underlying SMAppService
    /// error so the UI can surface it honestly (an unsigned app run
    /// from a build dir can be refused; /Applications + signed is the
    /// reliable path).
    static func setEnabled(_ enabled: Bool) throws {
        let d = UserDefaults.standard
        d.set(enabled, forKey: wantedKey)
        let svc = SMAppService.mainApp
        if enabled {
            if svc.status != .enabled { try svc.register() }
            d.set(Bundle.main.bundlePath, forKey: pathKey)
        } else {
            if svc.status == .enabled { try svc.unregister() }
            d.removeObject(forKey: pathKey)
        }
        cachedEnabled = enabled
    }

    /// True when the running bundle is in /Applications (the durable
    /// install location). Registration from a build directory creates
    /// stale BTM entries on every rebuild — skip it entirely.
    private static var isInstalled: Bool {
        Bundle.main.bundlePath.hasPrefix("/Applications/")
    }

    /// Called once at launch. First run from /Applications: auto-enable.
    /// Subsequent launches: respect the user's choice, but re-point if
    /// the bundle path changed (e.g. version upgrade rebuilt the .app).
    /// Never registers from a build directory.
    static func reconcileAtLaunch() {
        let d = UserDefaults.standard
        guard isInstalled else {
            NSLog("commandem: LoginItem: skipping (not in /Applications)")
            return
        }
        if !d.bool(forKey: initKey) {
            d.set(true, forKey: initKey)
            do {
                try setEnabled(true)
            } catch {
                NSLog("commandem: LoginItem: initial register failed: %@", error.localizedDescription)
            }
            return
        }
        guard d.bool(forKey: wantedKey) else { return }
        let here = Bundle.main.bundlePath
        let svc = SMAppService.mainApp
        let pathChanged = d.string(forKey: pathKey) != here
        // Re-register ONLY on a genuine path move or a lost registration. Do
        // NOT re-register on .requiresApproval (re-registering can't self-
        // approve -- only the user can, in System Settings > Login Items) or
        // .enabled (already correct). Re-registering on EVERY launch (when the
        // status sat perpetually not-.enabled) is what kept re-firing
        // SMAppService and spawning duplicate app instances that flashed their
        // window to the front. Idempotent now: a no-op unless something real
        // changed.
        guard pathChanged || svc.status == .notRegistered else { return }
        do {
            try svc.unregister()
        } catch {
            // Best-effort: old entry may already be gone.
        }
        do {
            try setEnabled(true)
        } catch {
            NSLog("commandem: LoginItem: re-register failed: %@", error.localizedDescription)
        }
    }
}
