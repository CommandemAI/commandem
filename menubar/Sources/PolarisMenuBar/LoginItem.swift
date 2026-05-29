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
    static var isEnabled: Bool {
        SMAppService.mainApp.status == .enabled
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
    }

    /// Called once at launch. First run: honor the explicit opt-in
    /// ("sure"). Thereafter: respect the user's choice, but if they
    /// want it on and the bundle has moved since we registered (or it
    /// isn't actually enabled), re-register from the current location.
    /// We never re-enable something the user turned off.
    static func reconcileAtLaunch() {
        let d = UserDefaults.standard
        if !d.bool(forKey: initKey) {
            d.set(true, forKey: initKey)
            do {
                try setEnabled(true)
            } catch {
                NSLog("polaris: LoginItem: initial register failed: %@", error.localizedDescription)
            }
            return
        }
        guard d.bool(forKey: wantedKey) else { return }
        let here = Bundle.main.bundlePath
        if d.string(forKey: pathKey) != here {
            // Bundle moved (e.g. into /Applications) — re-point.
            do {
                try SMAppService.mainApp.unregister()
            } catch {
                NSLog("polaris: LoginItem: unregister (re-point) failed: %@", error.localizedDescription)
            }
            do {
                try setEnabled(true)
            } catch {
                NSLog("polaris: LoginItem: re-register (re-point) failed: %@", error.localizedDescription)
            }
        } else if !isEnabled {
            do {
                try setEnabled(true)
            } catch {
                NSLog("polaris: LoginItem: re-register failed: %@", error.localizedDescription)
            }
        }
    }
}
