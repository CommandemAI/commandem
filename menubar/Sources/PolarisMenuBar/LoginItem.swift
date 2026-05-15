import Foundation
import ServiceManagement

// LoginItem wraps the modern, sanctioned login-item API
// (SMAppService, macOS 13+ — no LaunchAgent plist to litter, no
// dependency). This is an app-lifecycle preference, not project
// coordination logic, so it correctly lives in the Swift shell (the
// Go CLI has no bundle identity to register). SMAppService itself is
// the source of truth — registration survives relaunch — so there is
// no parallel UserDefaults state to keep in sync, only a one-time
// "honor the user's initial yes" flag.
enum LoginItem {
    /// True when the app is currently registered to launch at login.
    static var isEnabled: Bool {
        SMAppService.mainApp.status == .enabled
    }

    /// Register / unregister the main app as a login item. Throws the
    /// underlying SMAppService error so the UI can surface it honestly
    /// (an unsigned app run from a build dir can be refused by the OS;
    /// /Applications + a signed build is the reliable path).
    static func setEnabled(_ enabled: Bool) throws {
        let svc = SMAppService.mainApp
        if enabled {
            if svc.status != .enabled { try svc.register() }
        } else {
            // .unregister() throws if it was never registered; only
            // call it when there is something to remove.
            if svc.status == .enabled { try svc.unregister() }
        }
    }

    private static let initialKey = "loginItem.didHonorInitialOptIn"

    /// Called once at launch: the user explicitly opted in ("sure"),
    /// so register on first run — but only once. After that the toggle
    /// is the sole control; we never fight a user who turned it off.
    static func honorInitialOptInOnce() {
        let d = UserDefaults.standard
        guard !d.bool(forKey: initialKey) else { return }
        d.set(true, forKey: initialKey)
        try? setEnabled(true)
    }
}
