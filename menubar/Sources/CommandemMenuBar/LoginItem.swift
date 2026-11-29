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
    // Guarded by a lock: the launch reconcile now writes it off main.
    private static let cacheLock = NSLock()
    private static var cache: Bool?
    private static var cachedEnabled: Bool? {
        get { cacheLock.lock(); defer { cacheLock.unlock() }; return cache }
        set { cacheLock.lock(); defer { cacheLock.unlock() }; cache = newValue }
    }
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

    /// Repair an existing opt-in after an install move or lost registration.
    /// Only the Settings toggle records new consent.
    static func reconcileAtLaunch() {
        reconcileAtLaunchOffMain(defaults: .standard, bundlePath: Bundle.main.bundlePath,
                                 repair: repairRegistration)
    }

    /// SMAppService.status is a synchronous XPC round-trip, and the repair
    /// reads it (and may re-register). Run the whole reconcile on `queue`
    /// and publish completion on main, so app launch never blocks on launchd.
    static func reconcileAtLaunchOffMain(defaults d: UserDefaults, bundlePath here: String,
                                         queue: DispatchQueue = .global(qos: .utility),
                                         repair: @escaping (Bool) -> Void,
                                         completion: @escaping () -> Void = {}) {
        queue.async {
            reconcileAtLaunch(defaults: d, bundlePath: here, repair: repair)
            DispatchQueue.main.async(execute: completion)
        }
    }

    static func reconcileAtLaunch(defaults d: UserDefaults, bundlePath here: String,
                                  repair: (Bool) -> Void) {
        guard here.hasPrefix("/Applications/"), d.bool(forKey: wantedKey) else { return }
        repair(d.string(forKey: pathKey) != here)
    }

    private static func repairRegistration(pathChanged: Bool) {
        let svc = SMAppService.mainApp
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
