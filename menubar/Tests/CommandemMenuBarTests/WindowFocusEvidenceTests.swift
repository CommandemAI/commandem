import AppKit
import XCTest
@testable import CommandemMenuBar

final class WindowFocusEvidenceTests: XCTestCase {
    func testRouteIDsFollowOnlyTheRequestThatActuallyRanInsideTheRoute() {
        var rows: [WindowFocusEvidence.Entry] = []
        let append: (WindowFocusEvidence.Entry) -> Void = { rows.append($0) }
        WindowFocusEvidence.withRoute(.named("hotkey"), file: "HotKey.swift", line: 12, record: append) {
            WindowFocusEvidence.withRoute(.named("summon"), file: "Window.swift", line: 18, record: append) {
                WindowFocusEvidence.request("activate", because: "raise", file: "Raise.swift", line: 77, record: append)
                WindowFocusEvidence.observed("window-key", window: 42, record: append)
            }
        }
        WindowFocusEvidence.request("activate", because: "separate", record: append)
        XCTAssertEqual(rows.map(\.phase), ["route", "route", "request", "observed", "request"])
        XCTAssertEqual(rows[0].caller, "HotKey.swift:12")
        XCTAssertEqual(rows[1].parentRouteID, rows[0].routeID)
        XCTAssertNotEqual(rows[0].routeID, rows[1].routeID)
        XCTAssertEqual(rows[2].routeID, rows[1].routeID)
        XCTAssertEqual(rows[2].caller, "Raise.swift:77")
        XCTAssertEqual(rows[3].window, 42)
        XCTAssertEqual(rows[3].caller, "AppKit")
        XCTAssertEqual(rows[3].routeID, "-")
        XCTAssertEqual(rows[4].routeID, "-")
    }

    func testRoutesCannotLogURLPayloadsWindowCommandsOrNotificationReferences() throws {
        let cases = [
            ("commandem://open/PRIVATE?value=PRIVATE#PRIVATE", "url.open"),
            ("commandem://chat/open?lane=PRIVATE", "url.chat.open"),
            ("commandem://PRIVATE/PRIVATE?kind=PRIVATE", "url.commandem.other"),
            ("commandem-chat://copyblock/PRIVATE", "url.chat.copyblock"),
            ("commandem://diagnostics/capture-window?secret=PRIVATE", "url.diagnostics.capture-window"),
            ("COMMANDem://INSTALL?slug=PRIVATE", "url.install"),
            ("https://PRIVATE/PRIVATE", "url.other")
        ]
        for (raw, label) in cases {
            let url = try XCTUnwrap(URL(string: raw))
            var entry: WindowFocusEvidence.Entry?
            WindowFocusEvidence.withRoute(.url(url), senderPID: 551, record: { entry = $0 }) {}
            let row = try XCTUnwrap(entry)
            XCTAssertEqual(row.route, label)
            XCTAssertEqual(row.appleEventSenderPID, 551)
            XCTAssertFalse(String(describing: row).contains("PRIVATE"))
        }
        XCTAssertEqual(WindowFocusEvidence.Route.notification(.approval(reference: "secret", project: "private")), .named("notification.approval"))
        XCTAssertEqual(WindowFocusEvidence.Route.notification(.windowCommand("secret")), .named("notification.window-command"))
    }

    @MainActor func testDeferredWindowDeliveryUsesOnlyTheMatchingCurrentWriter() throws {
        let suite = "focus-evidence-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        var delivered: [String] = []
        let receive = model.receivingWindowCommand { _ in
            WindowFocusEvidence.request("test-delivery", because: "fixture") { delivered.append($0.route) }
        }

        // Simulate the later SwiftUI delivery outside the caller's task-local scope.
        model.queueWindowCommand("agents", because: "legacy-shortcut")
        receive("agents")
        model.queueWindowCommand("home", because: "later-menu-choice")
        receive("agents")
        receive("home")
        model.pendingWindowCommand = "home"
        receive("home")
        model.pendingWindowCommand = nil
        receive(nil)
        XCTAssertEqual(delivered, ["legacy-shortcut", "-", "later-menu-choice", "-", "-"])
    }

    @MainActor func testActualNotificationRegistrationHandlesActivationAndBothKeyTransitions() {
        let center = NotificationCenter()
        var entries: [WindowFocusEvidence.Entry] = []
        let observers = WindowFocusEvidence.observe(center: center) { entries.append($0) }
        defer { observers.forEach { center.removeObserver($0) } }
        // Notification names exercise the registration wiring; no app or window is raised.
        for name in [NSApplication.didBecomeActiveNotification, NSWindow.didBecomeKeyNotification,
                     NSWindow.didResignKeyNotification, NSApplication.didResignActiveNotification] {
            center.post(name: name, object: nil)
        }
        XCTAssertEqual(entries.map(\.operation), ["app-active", "window-key", "window-resigned-key", "app-inactive"])
        XCTAssertTrue(entries.allSatisfy { $0.phase == "observed" && $0.routeID == "-" })
    }
}
