import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Reachability only, through the actual production header and menu builder.
/// No menu action is invoked: the computed pane subtree does not install the
/// pane's sheet State, and this fixture makes no sheet-delivery claim.
@MainActor
final class AgentSetupEntryBaselineTests: XCTestCase {
    private enum Invalid: Error { case admission(String) }

    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    private struct Header: View {
        let model: CommandemModel
        let chat: CommandemChat
        let provider: String
        let width: CGFloat

        var body: some View {
            let pane = ChatPaneView(project: "Synthetic setup entry", model: model, chat: chat,
                mode: .constant("default"), chatModel: .constant("default"),
                chatEffort: .constant("default"), chatAgent: .constant(provider),
                chatWorkbench: .constant(false), pick: .constant(.fresh),
                reloadNonce: .constant(0), findRequest: .constant(0))
            pane.chatContextHeader.frame(width: width, height: ComposerStripMetrics.stripHeight)
        }
    }

    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }

    private func withMenu(provider: String, width: CGFloat,
                          check: (NSMenu) throws -> Void) throws {
        _ = NSApplication.shared
        let suiteName = "commandem-setup-entry-baseline-\(UUID().uuidString)"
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
        let window = OwnedWindow(contentRect: NSRect(x: -10000, y: -10000,
                                                      width: width, height: 120),
                                 styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.animationBehavior = .none
        window.contentView = host
        defer {
            window.contentView = nil
            window.orderOut(nil)
            window.close()
        }
        // Deliberately synchronous and finite: no pane body, RunLoop pumping,
        // orderFront, menu tracking, HID, provider or terminal invocation.
        host.layoutSubtreeIfNeeded()
        let buttons = descendants(host).compactMap { $0 as? NSButton }.filter {
            ($0.accessibilityLabel()?.hasPrefix("Agent, ") ?? false)
                && $0.target is DeferredMenu.Coordinator
        }
        guard buttons.count == 1, let button = buttons.first,
              let coordinator = button.target as? DeferredMenu.Coordinator else {
            throw Invalid.admission("INSTRUMENT_INVALID_SETUP_ENTRY: expected one production merged picker")
        }
        let menu = coordinator.makePrimaryMenu()
        guard menu.items.contains(where: { $0.isSectionHeader && $0.title == "Agent" }),
              menu.items.contains(where: { $0.isSectionHeader && $0.title == "Model" }),
              menu.items.contains(where: { $0.title == ChatAgentPrefs.label(provider) }),
              model.commandemPath == nil, model.projects.isEmpty, !chat.connected,
              !window.isKeyWindow, !window.isMainWindow else {
            throw Invalid.admission("INSTRUMENT_INVALID_SETUP_ENTRY: production menu or isolated owner admission failed")
        }
        print("SETUP_ENTRY_ADMITTED provider=\(provider) width=\(Int(width)) native_picker_count=1 target=DeferredMenu.Coordinator")
        try check(menu)
        XCTAssertNil(model.commandemPath)
        XCTAssertTrue(model.projects.isEmpty)
        XCTAssertFalse(chat.connected)
    }

    private func profileRows(_ menu: NSMenu) throws -> [NSMenuItem] {
        let headers = menu.items.indices.filter {
            menu.items[$0].isSectionHeader && menu.items[$0].title == "Profile"
        }
        guard headers.count == 1, let start = headers.first else {
            throw Invalid.admission("INSTRUMENT_INVALID_SETUP_ENTRY: expected exactly one Profile group")
        }
        // Internal separators belong to Profile; the next section ends it.
        return Array(menu.items.dropFirst(start + 1).prefix { !$0.isSectionHeader })
    }

    private func assertDirectSignIn(provider: String, width: CGFloat) throws {
        try withMenu(provider: provider, width: width) { menu in
            let rows = try profileRows(menu)
            let matching = rows.filter { $0.title == "Account & sign-in…" }
            // One intended semantic failure if absent; no secondary unwrap.
            guard matching.count == 1, let row = matching.first else {
                XCTFail("SEMANTIC_RED_SETUP_ENTRY: expected one direct Account & sign-in… action in Profile; provider=\(provider) width=\(Int(width))")
                return
            }
            XCTAssertFalse(row.isSectionHeader)
            XCTAssertFalse(row.isSeparatorItem)
            XCTAssertTrue(row.isEnabled)
            XCTAssertNil(row.submenu, "Sign-in must be directly reachable, without another submenu")
            XCTAssertNil(row.view, "The entry must be an ordinary native menu action")
            XCTAssertNotNil(row.target)
            XCTAssertNotNil(row.action)
        }
    }

    func testClaudeDirectAccountSignInInWideHeader() throws {
        try assertDirectSignIn(provider: "claude", width: 980)
    }
    func testCodexDirectAccountSignInInWideHeader() throws {
        try assertDirectSignIn(provider: "codex", width: 980)
    }
    func testGeminiDirectAccountSignInInWideHeader() throws {
        try assertDirectSignIn(provider: "gemini", width: 980)
    }
    func testClaudeDirectAccountSignInInCompactHeader() throws {
        try assertDirectSignIn(provider: "claude", width: 420)
    }
    func testCodexDirectAccountSignInInCompactHeader() throws {
        try assertDirectSignIn(provider: "codex", width: 420)
    }
    func testGeminiDirectAccountSignInInCompactHeader() throws {
        try assertDirectSignIn(provider: "gemini", width: 420)
    }

    func testHealthyDefaultProfileRowRemainsAnEnabledCheckedNativeAction() throws {
        for provider in ["claude", "codex", "gemini"] {
            for width in [CGFloat(980), CGFloat(420)] {
                try withMenu(provider: provider, width: width) { menu in
                    let matches = try profileRows(menu).filter { $0.title == "default" }
                    XCTAssertEqual(matches.count, 1)
                    let row = try XCTUnwrap(matches.first)
                    XCTAssertEqual(row.state, .on)
                    XCTAssertTrue(row.isEnabled)
                    XCTAssertNil(row.submenu)
                    XCTAssertNotNil(row.target)
                    XCTAssertNotNil(row.action)
                }
            }
        }
    }

    func testUnsupportedLocalHasNoProfileGroupOrSubscriptionSignInEntry() throws {
        for width in [CGFloat(980), CGFloat(420)] {
            try withMenu(provider: "local", width: width) { menu in
                XCTAssertFalse(menu.items.contains { $0.isSectionHeader && $0.title == "Profile" })
                XCTAssertFalse(menu.items.contains { $0.title == "Account & sign-in…" })
            }
        }
    }
}
