import AppKit
import Foundation
import UserNotifications

/// Posts macOS notifications ATTRIBUTED TO Commandem.app, so clicking one
/// activates Commandem -- not Script Editor. The previous path shelled
/// `osascript display notification`, which macOS attributes to osascript (whose
/// owning app is Script Editor), so a click launched Script Editor asking to
/// open a file. UNUserNotificationCenter, posted from the app bundle, activates
/// the posting app on click instead.
///
/// Non-regressing by construction: if there's no real app bundle (a plain
/// SwiftPM binary, `swift test`, the snapshot harness) or authorization is
/// denied/undetermined, it FALLS BACK to the old osascript path -- so
/// notifications never silently stop, they just lose the nice click target in
/// that degraded case. `UNUserNotificationCenter.current()` traps in a
/// non-bundled process, so every touch of it is gated behind `usable`.
final class NotificationManager: NSObject, UNUserNotificationCenterDelegate {
    static let shared = NotificationManager()

    private var authorized = false

    /// True only in a real .app bundle and not under a test/snapshot run --
    /// the exact conditions where `UNUserNotificationCenter.current()` is safe.
    private static var usable: Bool {
        guard Bundle.main.bundleIdentifier != nil else { return false }
        if NSClassFromString("XCTestCase") != nil { return false }
        let env = ProcessInfo.processInfo.environment
        if env["XCTestConfigurationFilePath"] != nil { return false }
        if env["POLARIS_SNAPSHOT"] != nil || env["COMMANDEM_SNAPSHOT"] != nil { return false }
        return true
    }

    /// Called once at launch (from the real app only). Requests authorization
    /// and registers as the delegate so notifications also show while Commandem
    /// is the foreground app.
    func bootstrap() {
        guard Self.usable else {
            Self.log("skipped (not a usable app bundle)")
            return
        }
        let center = UNUserNotificationCenter.current()
        center.delegate = self
        center.getNotificationSettings { s in
            Self.log("current auth status=\(s.authorizationStatus.rawValue) (0=notDetermined 1=denied 2=authorized)")
        }
        center.requestAuthorization(options: [.alert, .sound]) { [weak self] granted, err in
            self?.authorized = granted
            Self.log("requestAuthorization granted=\(granted) err=\(err.map { String(describing: $0) } ?? "nil")")
        }
    }

    private static func log(_ s: String) {
        FileHandle.standardError.write(Data("commandem-notify: \(s)\n".utf8))
    }

    /// Post a notification. Uses UNUserNotificationCenter when available +
    /// authorized (click -> Commandem); otherwise falls back to osascript.
    func post(kind: NotifKind = .system,
              title: String, body: String, identifier: String? = nil,
              destination: String? = nil, reference: String? = nil,
              project: String? = nil) {
        guard let presentation = NotificationPreferences.nativePresentation(for: kind) else {
            Self.log("suppressed kind=\(kind.rawValue) by delivery preferences")
            return
        }
        guard Self.usable, authorized else {
            Self.osascriptFallback(title: title, body: body,
                                    playsSound: presentation.playsSound)
            return
        }
        let content = Self.content(title: title, body: body, destination: destination,
                                   reference: reference, project: project,
                                   playsSound: presentation.playsSound)
        let req = UNNotificationRequest(identifier: identifier ?? UUID().uuidString,
                                        content: content, trigger: nil)
        UNUserNotificationCenter.current().add(req) { err in
            if err != nil {
                Self.osascriptFallback(title: title, body: body,
                                        playsSound: presentation.playsSound)
            }
        }
    }

    // Show the banner even when Commandem is frontmost (default is to suppress
    // an app's own notifications while it's active).
    func userNotificationCenter(_ center: UNUserNotificationCenter,
                                willPresent notification: UNNotification,
                                withCompletionHandler handler:
                                    @escaping (UNNotificationPresentationOptions) -> Void) {
        var options: UNNotificationPresentationOptions = [.banner]
        if notification.request.content.sound != nil { options.insert(.sound) }
        handler(options)
    }

    // A click activates Commandem and opens the main window.
    func userNotificationCenter(_ center: UNUserNotificationCenter,
                                didReceive response: UNNotificationResponse,
                                withCompletionHandler handler: @escaping () -> Void) {
        let info = response.notification.request.content.userInfo
        if info["destination"] as? String == "approval" {
            NotificationCenter.default.post(
                name: .commandemOpenApproval, object: nil,
                userInfo: ["reference": info["reference"] as? String ?? "",
                           "project": info["project"] as? String ?? ""])
        }
        NSApp.activate(ignoringOtherApps: true)
        handler()
    }

    static func content(title: String, body: String, destination: String? = nil,
                        reference: String? = nil, project: String? = nil,
                        playsSound: Bool = true)
        -> UNMutableNotificationContent {
        let content = UNMutableNotificationContent()
        content.title = title
        content.body = body
        content.sound = playsSound ? .default : nil
        var info: [String: String] = [:]
        if let destination { info["destination"] = destination }
        if let reference { info["reference"] = reference }
        if let project { info["project"] = project }
        content.userInfo = info
        return content
    }

    /// The legacy path: `osascript display notification`. Attributed to Script
    /// Editor (a click opens it), but it works with no bundle and no
    /// authorization, so it's the safe fallback.
    static func osascriptFallback(title: String, body: String, playsSound: Bool = true) {
        func esc(_ s: String) -> String {
            s.replacingOccurrences(of: "\\", with: "\\\\")
                .replacingOccurrences(of: "\"", with: "\\\"")
        }
        let sound = playsSound ? " sound name \"default\"" : ""
        let script = "display notification \"\(esc(body))\" with title \"\(esc(title))\"\(sound)"
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/osascript")
        p.arguments = ["-e", script]
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        p.terminationHandler = { _ in }
        try? p.run()
    }
}

extension Notification.Name {
    static let commandemOpenApproval = Notification.Name("CommandemOpenApproval")
}
