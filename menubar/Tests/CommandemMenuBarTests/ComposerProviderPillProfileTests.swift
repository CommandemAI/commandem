import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Reaches the merged picker through the production chat header, including
/// its call-site wiring. The pane body is deliberately not mounted: no
/// conversation onAppear/task, provider process, owner window, or input event.
@MainActor
final class ComposerProviderPillProfileTests: XCTestCase {
    private struct Header: View {
        let model: CommandemModel
        let chat: CommandemChat
        let provider: String
        let width: CGFloat

        var body: some View {
            let pane = ChatPaneView(project: "Synthetic profile picker", model: model, chat: chat,
                mode: .constant("default"), chatModel: .constant("default"),
                chatEffort: .constant("default"), chatAgent: .constant(provider),
                chatWorkbench: .constant(false), pick: .constant(.fresh),
                reloadNonce: .constant(0), findRequest: .constant(0))
            // This computed production subtree has initial account=default.
            // It is the same composition as the real header, rather than a
            // manually reconstructed pill or a separately tested item helper.
            pane.chatContextHeader.frame(width: width, height: ComposerStripMetrics.stripHeight)
        }
    }

    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }

    private func withMenu(provider: String, width: CGFloat,
                          check: (NSMenu) throws -> Void) throws {
        _ = NSApplication.shared
        let suiteName = "commandem-profile-picker-test-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suiteName))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suiteName)
        }
        let model = CommandemModel(
            notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
            synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        let chat = CommandemChat()
        let host = NSHostingView(rootView:
            Header(model: model, chat: chat, provider: provider, width: width)
                .defaultAppStorage(defaults))
        host.frame = NSRect(x: 0, y: 0, width: width, height: ComposerStripMetrics.stripHeight)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000,
                                                   width: width, height: 120),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer {
            window.contentView = nil
            window.orderOut(nil)
            window.close()
        }
        host.layoutSubtreeIfNeeded()
        // Resolve only the real merged provider trigger, not the hidden
        // standalone Profile control or another header DeferredMenu.
        let buttons = descendants(host).compactMap { $0 as? NSButton }.filter {
            ($0.accessibilityLabel()?.hasPrefix("Agent, ") ?? false)
                && $0.target is DeferredMenu.Coordinator
        }
        XCTAssertEqual(buttons.count, 1, "the production header must mount exactly one merged picker")
        let button = try XCTUnwrap(buttons.first)
        let coordinator = try XCTUnwrap(button.target as? DeferredMenu.Coordinator)
        // pop(_:) calls this SAME production builder. Avoid modal menu
        // tracking, posted HID, moving the pointer, or activating any app.
        let menu = coordinator.makePrimaryMenu()
        XCTAssertTrue(menu.items.contains { $0.isSectionHeader && $0.title == "Agent" })
        XCTAssertTrue(menu.items.contains { $0.isSectionHeader && $0.title == "Model" })
        XCTAssertTrue(menu.items.contains { $0.title == ChatAgentPrefs.label(provider) })
        XCTAssertNil(model.commandemPath)
        XCTAssertFalse(chat.connected)
        try check(menu)
        XCTAssertNil(model.commandemPath)
        XCTAssertFalse(chat.connected)
    }

    private func assertDefaultProfile(provider: String, width: CGFloat) throws {
        try withMenu(provider: provider, width: width) { menu in
            let profileIndex = try XCTUnwrap(menu.items.firstIndex {
                $0.isSectionHeader && $0.title == "Profile"
            }, "default Profile must remain reachable from the production merged picker")
            let following = menu.items.dropFirst(profileIndex + 1)
                .prefix { !$0.isSectionHeader && !$0.isSeparatorItem }
            let row = try XCTUnwrap(following.first { $0.title == "default" },
                                   "the default account must be an actual native menu row")
            XCTAssertEqual(row.state, .on)
            XCTAssertTrue(row.isEnabled)
            XCTAssertNotNil(row.target)
            XCTAssertNotNil(row.action)
        }
    }

    func testClaudeDefaultProfileIsReachableInWideHeader() throws {
        try assertDefaultProfile(provider: "claude", width: 980)
    }
    func testCodexDefaultProfileIsReachableInWideHeader() throws {
        try assertDefaultProfile(provider: "codex", width: 980)
    }
    func testGeminiDefaultProfileIsReachableInWideHeader() throws {
        try assertDefaultProfile(provider: "gemini", width: 980)
    }
    func testClaudeDefaultProfileIsReachableInCompactHeader() throws {
        try assertDefaultProfile(provider: "claude", width: 420)
    }
    func testCodexDefaultProfileIsReachableInCompactHeader() throws {
        try assertDefaultProfile(provider: "codex", width: 420)
    }
    func testGeminiDefaultProfileIsReachableInCompactHeader() throws {
        try assertDefaultProfile(provider: "gemini", width: 420)
    }
    func testUnsupportedLocalProviderHasNoProfileSectionInWideHeader() throws {
        try withMenu(provider: "local", width: 980) { menu in
            XCTAssertFalse(menu.items.contains { $0.isSectionHeader && $0.title == "Profile" })
        }
    }
    func testUnsupportedLocalProviderHasNoProfileSectionInCompactHeader() throws {
        try withMenu(provider: "local", width: 420) { menu in
            XCTAssertFalse(menu.items.contains { $0.isSectionHeader && $0.title == "Profile" })
        }
    }
}
