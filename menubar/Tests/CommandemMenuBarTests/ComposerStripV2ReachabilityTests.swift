import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Host baseline: this file uses only APIs present on d701511a.
/// Run it unchanged before and after the v2 treatment. No provider or HID.
@MainActor
final class ComposerStripV2ReachabilityTests: XCTestCase {
    private final class Value { var effort = "high" }
    private struct Header: View {
        let model: CommandemModel
        let chat: CommandemChat
        let value: Value
        var body: some View {
            ChatPaneView(project: "Synthetic composer v2", model: model, chat: chat,
                mode: .constant("default"), chatModel: .constant("opus"),
                chatEffort: Binding(get: { value.effort }, set: { value.effort = $0 }),
                chatAgent: .constant("claude"), chatWorkbench: .constant(false),
                pick: .constant(.fresh), reloadNonce: .constant(0), findRequest: .constant(0))
                .chatContextHeader
        }
    }
    private func descendants(_ v: NSView) -> [NSView] { [v] + v.subviews.flatMap(descendants) }
    private func withHeader(width: CGFloat, _ check: ([NSButton], Value) throws -> Void) throws {
        _ = NSApplication.shared
        let suite = "composer-v2-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
                                   synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        let chat = CommandemChat(), value = Value()
        let host = NSHostingView(rootView: Header(model: model, chat: chat, value: value).defaultAppStorage(defaults))
        host.frame = NSRect(x: 0, y: 0, width: width, height: 40)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: 100),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer { window.contentView = nil; window.orderOut(nil); window.close() }
        host.layoutSubtreeIfNeeded()
        try check(descendants(host).compactMap { $0 as? NSButton }, value)
        XCTAssertNil(model.commandemPath)
        XCTAssertFalse(chat.connected)
    }
    private func menu(_ button: NSButton) throws -> NSMenu {
        try XCTUnwrap(button.target as? DeferredMenu.Coordinator).makePrimaryMenu()
    }
    func testWideLoadoutIsOneIconWithoutText() throws {
        try withHeader(width: 820) { buttons, _ in
            let button = try XCTUnwrap(buttons.first { $0.accessibilityLabel()?.hasPrefix("Loadout:") == true })
            XCTAssertEqual(button.title, "")
            XCTAssertNotNil(button.image)
        }
    }
    func testSlashRemainsDirectlyReachableAt360Points() throws {
        try withHeader(width: 360) { buttons, _ in
            XCTAssertEqual(buttons.filter { $0.title == "/" && $0.target is DeferredMenu.Coordinator }.count, 1)
        }
    }
    func testProviderMenuRetainsProfileAndModelButHasNoEffort() throws {
        try withHeader(width: 820) { buttons, _ in
            let button = try XCTUnwrap(buttons.first { $0.accessibilityLabel()?.hasPrefix("Agent, ") == true })
            let rows = try self.menu(button).items
            XCTAssertTrue(rows.contains { $0.isSectionHeader && $0.title == "Profile" })
            XCTAssertTrue(rows.contains { $0.isSectionHeader && $0.title == "Model" })
            XCTAssertFalse(rows.contains { $0.isSectionHeader && $0.title == "Effort" })
        }
    }
    func testSlashOwnsEffortBindingAndSessionInfo() throws {
        try withHeader(width: 360) { buttons, value in
            let button = try XCTUnwrap(buttons.first { $0.title == "/" && $0.target is DeferredMenu.Coordinator })
            let menu = try self.menu(button)
            XCTAssertTrue(menu.items.contains { $0.isSectionHeader && $0.title == "Effort" })
            XCTAssertTrue(menu.items.contains { $0.title == "Session info…" && $0.action != nil })
            let section = try XCTUnwrap(menu.items.firstIndex { $0.isSectionHeader && $0.title == "Effort" })
            let rows = menu.items.dropFirst(section + 1).prefix { !$0.isSeparatorItem && !$0.isSectionHeader }
            let selected = try XCTUnwrap(rows.first { $0.state == .on })
            let other = try XCTUnwrap(rows.first { $0.state == .off && $0.isEnabled && $0.action != nil })
            XCTAssertEqual(selected.title, ChatEffortPrefs.label("high"))
            let before = value.effort
            let target = try XCTUnwrap(other.target as? NSObject)
            _ = target.perform(try XCTUnwrap(other.action), with: other)
            XCTAssertNotEqual(value.effort, before, "the actual menu action must update the pane binding")
            let rebuilt = try self.menu(button)
            XCTAssertEqual(rebuilt.items.first { $0.title == other.title }?.state, .on)
        }
    }
}
