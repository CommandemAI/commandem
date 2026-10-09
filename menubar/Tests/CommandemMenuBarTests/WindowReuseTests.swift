import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class WindowReuseTests: XCTestCase {
    func testNativeProbeCanonicalDirectoryGuardRejectsAliasAndPublicMode() throws {
        let root = URL(fileURLWithPath: "/private/tmp", isDirectory: true)
            .appendingPathComponent("commandem-window-reuse-guard-" + UUID().uuidString,
                                    isDirectory: true)
        let support = root.appendingPathComponent("support", isDirectory: true)
        let manager = FileManager.default
        try manager.createDirectory(at: root, withIntermediateDirectories: false,
                                    attributes: [.posixPermissions: 0o700])
        defer { try? manager.removeItem(at: root) }
        try manager.createDirectory(at: support, withIntermediateDirectories: false,
                                    attributes: [.posixPermissions: 0o700])

        XCTAssertTrue(WindowReuseNativeProbe.privateDirectoryIsCanonical(root.path))
        XCTAssertTrue(WindowReuseNativeProbe.privateDirectoryIsCanonical(support.path))
        let alias = "/tmp/" + root.lastPathComponent
        XCTAssertFalse(WindowReuseNativeProbe.privateDirectoryIsCanonical(alias))
        XCTAssertFalse(WindowReuseNativeProbe.privateDirectoryIsCanonical(alias + "/support"))
        try manager.setAttributes([.posixPermissions: 0o755], ofItemAtPath: support.path)
        XCTAssertFalse(WindowReuseNativeProbe.privateDirectoryIsCanonical(support.path))
    }

    // Model ordering/key flags without ever displaying a native window.
    private final class FixtureWindow: NSWindow {
        var fixtureVisible = false
        var keyed = false
        override var isVisible: Bool { fixtureVisible }
        override var isKeyWindow: Bool { keyed }

        init(visible: Bool = false) {
            _ = NSApplication.shared
            super.init(contentRect: NSRect(x: 0, y: 0, width: 100, height: 100),
                       styleMask: [.titled], backing: .buffered, defer: false)
            fixtureVisible = visible
            isReleasedWhenClosed = false
        }
    }

    @MainActor
    private final class ActivationRecorder {
        var raised: [NSWindow] = []
        var opened = 0
        var prepared = 0
        var activated = 0

        func summon(_ registry: MainWindowRegistry) {
            CommandemApp.raiseOrOpen(registry: registry,
                prepare: { self.prepared += 1 },
                raise: { self.raised.append($0) },
                open: { self.opened += 1 },
                activate: { self.activated += 1 })
        }
    }

    func testTrayHiddenWindowIsReusedAcrossRepeatedSummons() {
        let registry = MainWindowRegistry()
        let window = FixtureWindow()
        registry.add(window)
        registry.trayMinimized = true
        XCTAssertFalse(window.isVisible)
        XCTAssertTrue(registry.liveWindows().isEmpty,
                      "hidden windows stay out of the visible lifecycle census")
        let effects = ActivationRecorder()

        effects.summon(registry)
        effects.summon(registry)

        XCTAssertEqual(effects.opened, 0, "an ordered-out window must not create a duplicate")
        XCTAssertEqual(effects.raised.count, 2)
        XCTAssertTrue(effects.raised.allSatisfy { $0 === window })
        XCTAssertEqual(effects.prepared, 2)
        XCTAssertEqual(effects.activated, 2)
        XCTAssertFalse(registry.trayMinimized)
    }

    func testNoWindowCreatesExactlyOneWindow() {
        let registry = MainWindowRegistry()
        let effects = ActivationRecorder()
        effects.summon(registry)
        XCTAssertEqual(effects.opened, 1)
        XCTAssertTrue(effects.raised.isEmpty)
        XCTAssertEqual(effects.prepared, 1)
        XCTAssertEqual(effects.activated, 1)
    }

    func testVisibleRegisteredWindowIsReused() {
        let registry = MainWindowRegistry()
        let window = FixtureWindow()
        window.fixtureVisible = true
        registry.add(window)
        let effects = ActivationRecorder()
        effects.summon(registry)
        XCTAssertEqual(effects.opened, 0)
        XCTAssertEqual(effects.raised.count, 1)
        XCTAssertTrue(effects.raised.first === window)
    }

    func testLastKeyWindowIsReusedWhileDistinctWindowsRemainRegistered() {
        let registry = MainWindowRegistry()
        let first = FixtureWindow()
        let second = FixtureWindow()
        first.fixtureVisible = true
        second.fixtureVisible = true
        registry.add(first)
        registry.add(second)
        NotificationCenter.default.post(name: NSWindow.didBecomeKeyNotification, object: first)
        NotificationCenter.default.post(name: NSWindow.didBecomeKeyNotification, object: second)
        // Minimize-to-tray orders both windows out. Their selections and
        // per-window state must survive; summon should return to the last one.
        first.fixtureVisible = false
        second.fixtureVisible = false
        registry.trayMinimized = true
        let effects = ActivationRecorder()
        effects.summon(registry)
        XCTAssertEqual(effects.opened, 0)
        XCTAssertEqual(effects.raised.count, 1)
        XCTAssertTrue(effects.raised.first === second)

        first.fixtureVisible = true
        second.fixtureVisible = true
        XCTAssertEqual(registry.liveWindows().count, 2,
                       "reusing a window must retain intentionally opened siblings")
        first.keyed = true
        effects.summon(registry)
        XCTAssertTrue(effects.raised.last === first, "the current key main window wins")
    }

    func testClosedWindowIsNotReusedEvenWhenTheOwnerRetainsIt() {
        let registry = MainWindowRegistry()
        let window = FixtureWindow()
        window.fixtureVisible = true
        registry.add(window)
        NotificationCenter.default.post(name: NSWindow.willCloseNotification, object: window)
        window.fixtureVisible = false
        let effects = ActivationRecorder()
        effects.summon(registry)
        XCTAssertEqual(effects.opened, 1)
        XCTAssertTrue(effects.raised.isEmpty)
        XCTAssertTrue(registry.liveWindows().isEmpty)
        XCTAssertFalse(window.isVisible, "the closed fixture remains retained through the summon")
    }

    func testClosingOneWindowLeavesItsSiblingReusable() {
        let registry = MainWindowRegistry()
        let first = FixtureWindow()
        let second = FixtureWindow()
        first.fixtureVisible = true
        second.fixtureVisible = true
        registry.add(first)
        registry.add(second)
        NotificationCenter.default.post(name: NSWindow.didBecomeKeyNotification, object: second)
        NotificationCenter.default.post(name: NSWindow.willCloseNotification, object: second)
        second.fixtureVisible = false
        let effects = ActivationRecorder()
        effects.summon(registry)
        XCTAssertEqual(effects.opened, 0)
        XCTAssertTrue(effects.raised.first === first)
        XCTAssertEqual(registry.liveWindows().count, 1)
    }

    func testNativeOrderedOutWindowRetainsFrameAndContentAcrossSummons() {
        let registry = MainWindowRegistry()
        let window = nativeWindow()
        defer { window.close() }
        let content = NSView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        window.contentView = content
        registry.add(window)
        window.orderOut(nil)
        registry.trayMinimized = true
        let frame = window.frame
        XCTAssertFalse(window.isVisible, "the native fixture must stay off screen")
        XCTAssertTrue(registry.liveWindows().isEmpty)
        let effects = ActivationRecorder()

        effects.summon(registry)
        effects.summon(registry)

        XCTAssertEqual(effects.opened, 0)
        XCTAssertEqual(effects.raised.count, 2)
        XCTAssertTrue(effects.raised.allSatisfy { $0 === window })
        XCTAssertEqual(window.frame, frame)
        XCTAssertTrue(window.contentView === content)
        XCTAssertFalse(window.isVisible, "selection checks must not display or activate the window")
        XCTAssertFalse(registry.trayMinimized)
    }

    func testNativeCloseNotificationRetiresRetainedHiddenWindow() {
        let registry = MainWindowRegistry()
        let window = nativeWindow()
        registry.add(window)
        XCTAssertFalse(window.isVisible)
        var closeNotifications = 0
        let center = NotificationCenter.default
        let observer = center.addObserver(forName: NSWindow.willCloseNotification,
                                          object: window, queue: .main) { _ in
            MainActor.assumeIsolated { closeNotifications += 1 }
        }
        defer { center.removeObserver(observer) }

        window.close()

        XCTAssertEqual(closeNotifications, 1, "the real AppKit close path must deliver the notification")
        XCTAssertNil(registry.activationWindow())
        let effects = ActivationRecorder()
        effects.summon(registry)
        XCTAssertEqual(effects.opened, 1)
        XCTAssertTrue(effects.raised.isEmpty)
        XCTAssertFalse(window.isVisible)
    }

    func testUnregisteredKeyNotificationCannotReplaceRegisteredChoice() {
        let registry = MainWindowRegistry()
        let registered = nativeWindow()
        let other = nativeWindow()
        defer {
            registered.close()
            other.close()
        }
        registry.add(registered)
        NotificationCenter.default.post(name: NSWindow.didBecomeKeyNotification, object: registered)
        NotificationCenter.default.post(name: NSWindow.didBecomeKeyNotification, object: other)
        let effects = ActivationRecorder()

        effects.summon(registry)

        XCTAssertEqual(effects.opened, 0)
        XCTAssertEqual(effects.raised.count, 1)
        XCTAssertTrue(effects.raised.first === registered)
        XCTAssertFalse(registered.isVisible)
        XCTAssertFalse(other.isVisible)
    }

    // These guards prove the entry points are connected, not that SwiftUI's
    // native external-event dispatch has been exercised by a unit test.
    func testExternalURLWiringAndExplicitNewWindowRemainDistinct() throws {
        let app = try code(named: "CommandemApp.swift")
        XCTAssertTrue(claimsExternalEvents(app))
        XCTAssertTrue(app.contains(".onOpenURL { url in"))
        XCTAssertTrue(app.contains("Button(\"New Window\") { openWindow(id: CommandemApp.windowID) }"))
        let dock = try code(named: "DockMenu.swift")
        XCTAssertTrue(dock.contains("NSWorkspace.shared.open(url)"))
        XCTAssertTrue(dock.contains("URL(string: \"commandem://open/\" + enc)"))
        let intents = try code(named: "CommandemIntents.swift")
        XCTAssertTrue(intents.contains("NSWorkspace.shared.open(url)"))
        XCTAssertTrue(intents.contains("URL(string: \"commandem://open/\\(encoded)\")"))
    }

    func testWiringGuardRejectsRemovedExternalEventClaim() throws {
        let app = try code(named: "CommandemApp.swift")
        let removed = app.replacingOccurrences(
            of: ".handlesExternalEvents(preferring: [\"*\"], allowing: [\"*\"])", with: "")
        XCTAssertNotEqual(app, removed, "negative control must remove the real routing modifier")
        XCTAssertFalse(claimsExternalEvents(removed))
    }

    private func claimsExternalEvents(_ source: String) -> Bool {
        guard let start = source.range(of: "WindowGroup(\"Commandem\", id: CommandemApp.windowID) {"),
              let end = source.range(of: "        Settings {", range: start.upperBound..<source.endIndex)
        else { return false }
        return source[start.upperBound..<end.lowerBound].contains(
            ".handlesExternalEvents(preferring: [\"*\"], allowing: [\"*\"])")
    }

    private func nativeWindow() -> NSWindow {
        _ = NSApplication.shared
        let window = NSWindow(contentRect: NSRect(x: 100, y: 100, width: 400, height: 300),
                              styleMask: [.titled, .closable], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        return window
    }

    private func code(named name: String) throws -> String {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        let source = try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/\(name)"))
        return source.components(separatedBy: "\n")
            .filter { !$0.trimmingCharacters(in: .whitespaces).hasPrefix("//") }
            .joined(separator: "\n")
    }
}
