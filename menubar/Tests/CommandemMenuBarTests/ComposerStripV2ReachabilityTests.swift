import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Owner's Oct22 refinement consolidates routing in the agent selector and
/// moves Loadout/slash into the footer. Mount the whole composer to preserve
/// reachability checks across that move. Original v2 assertions are retained
/// in the source evidence packet, never rewritten during its baseline run.
/// No provider, modal menu tracking or posted HID.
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
                pick: .constant(.fresh), reloadNonce: .constant(0), findRequest: .constant(0),
                agentAccounts: [.init(name: "default", managed: false)])
                .composerBox
        }
    }
    private func descendants(_ v: NSView) -> [NSView] { [v] + v.subviews.flatMap(descendants) }
    private func withComposer(width: CGFloat, _ check: ([NSButton], Value) throws -> Void) throws {
        _ = NSApplication.shared
        // ClaudeModelCatalog.shared (and its static label cache) is process-global:
        // a catalogue install from an earlier suite, or a refresh started when this
        // composer mounts, changes the "opus" label between the menu build and the
        // expected-label call (2026-11-18 full run: row title mismatch at the opus
        // assertion; passes alone). Same isolation the other model-menu suites use.
        let catalogue = ClaudeModelCatalog.shared, savedCatalogue = catalogue.snapshotForTesting()
        catalogue.resetForTesting(directory: nil)
        defer { catalogue.restoreForTesting(savedCatalogue) }
        let suite = "composer-v2-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        let privateRoot = FileManager.default.temporaryDirectory
            .appendingPathComponent("composer-reachability-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: privateRoot, withIntermediateDirectories: false,
            attributes: [.posixPermissions: 0o700])
        let previousSupport = ProcessInfo.processInfo.environment["COMMANDEM_HOME"]
        let previousJournal = InteractionEventJournal.pathOverride
        setenv("COMMANDEM_HOME", privateRoot.path, 1)
        InteractionEventJournal.pathOverride = privateRoot.appendingPathComponent("interaction_events.jsonl")
        InteractionEventJournal.resetForTesting()
        defer {
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = previousJournal
            InteractionEventJournal.resetForTesting()
            if let previousSupport { setenv("COMMANDEM_HOME", previousSupport, 1) }
            else { unsetenv("COMMANDEM_HOME") }
            try? FileManager.default.removeItem(at: privateRoot)
        }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
                                   synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        let chat = CommandemChat(), value = Value()
        let host = NSHostingView(rootView: Header(model: model, chat: chat, value: value).defaultAppStorage(defaults))
        host.frame = NSRect(x: 0, y: 0, width: width, height: 220)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: 260),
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
        try withComposer(width: 820) { buttons, _ in
            let button = try XCTUnwrap(buttons.first { $0.accessibilityLabel()?.hasPrefix("Loadout:") == true })
            XCTAssertEqual(button.title, "")
            XCTAssertNotNil(button.image)
        }
    }
    func testSlashRemainsDirectlyReachableAt360Points() throws {
        try withComposer(width: 360) { buttons, _ in
            XCTAssertEqual(buttons.filter { $0.title == "/" && $0.target is DeferredMenu.Coordinator }.count, 1)
        }
    }
    func testProviderMenuRetainsProfileModelAndModeWhileOwningEffort() throws {
        try withComposer(width: 820) { buttons, _ in
            let button = try XCTUnwrap(buttons.first { $0.accessibilityLabel()?.hasPrefix("Agent, ") == true })
            let menu = try self.menu(button)
            let rows = menu.items
            XCTAssertNotNil(menu.submenu("Account:"))
            XCTAssertTrue(rows.contains { $0.isSectionHeader && $0.title == "Model (this chat)" })
            XCTAssertNotNil(menu.submenu("Agent:"))
            XCTAssertNotNil(menu.submenu("Effort:"))
            XCTAssertNotNil(menu.submenu("Access: "), "Access stays a submenu row of this menu")
            XCTAssertTrue(menu.allItems.contains { $0.title == "default" && $0.state == .on })
            XCTAssertTrue(menu.modelGroup().contains { $0.title == ChatProviderModels.label("opus", agent: "claude") && $0.state == .on })
        }
    }
    func testUnifiedNativeEffortSliderChangesTheExistingPaneBinding() throws {
        try withComposer(width: 360) { buttons, value in
            let button = try XCTUnwrap(buttons.first { $0.accessibilityLabel()?.hasPrefix("Agent, ") == true })
            let menu = try self.menu(button)
            let editor = try XCTUnwrap(menu.allItems.compactMap { $0.view as? ComposerEffortSliderView }.first)
            XCTAssertEqual(editor.levels, ChatProviderModels.efforts(for: "claude", model: "opus", account: "default"))
            XCTAssertEqual(editor.valueLabel.stringValue, "High")
            XCTAssertEqual(value.effort, "high", "opening the menu must not mutate the binding")
            let index = try XCTUnwrap(editor.levels.firstIndex { $0 != value.effort })
            let expected = editor.levels[index]
            editor.slider.doubleValue = Double(index)
            XCTAssertTrue(editor.slider.sendAction(try XCTUnwrap(editor.slider.action), to: editor.slider.target))
            XCTAssertEqual(value.effort, expected, "the real native action must change the same pane binding")
            let rebuilt = try self.menu(button)
            let refreshed = try XCTUnwrap(rebuilt.allItems.compactMap { $0.view as? ComposerEffortSliderView }.first)
            XCTAssertEqual(refreshed.valueLabel.stringValue, ComposerEffortSliderView.label(expected, agent: "claude"))
            XCTAssertEqual(refreshed.slider.doubleValue, Double(index))
        }
    }

    func testEffortSliderCommitMovesTheOpenMenuCheckmark() throws {
        try withComposer(width: 360) { buttons, value in
            let button = try XCTUnwrap(buttons.first { $0.accessibilityLabel()?.hasPrefix("Agent, ") == true })
            let menu = try self.menu(button)
            let editor = try XCTUnwrap(menu.allItems.compactMap { $0.view as? ComposerEffortSliderView }.first)
            let prefix = ComposerEffortSliderView.rowIdentifierPrefix
            func checked() -> [String] {
                menu.allItems.filter { $0.identifier?.rawValue.hasPrefix(prefix) == true && $0.state == .on }
                    .compactMap { $0.identifier?.rawValue }
            }
            XCTAssertEqual(checked(), [prefix + value.effort])
            let target = try XCTUnwrap(editor.levels.first { $0 != value.effort && $0 != "default" })
            editor.slider.doubleValue = Double(try XCTUnwrap(editor.levels.firstIndex(of: target)))
            XCTAssertTrue(editor.slider.sendAction(try XCTUnwrap(editor.slider.action), to: editor.slider.target))
            XCTAssertEqual(value.effort, target)
            XCTAssertEqual(checked(), [prefix + target], "the open menu's radio rows must follow the slider commit")
        }
    }

    func testSlashKeepsSessionInfoWithoutDuplicatingTheEffortEditor() throws {
        try withComposer(width: 360) { buttons, _ in
            let button = try XCTUnwrap(buttons.first { $0.title == "/" && $0.target is DeferredMenu.Coordinator })
            let menu = try self.menu(button)
            XCTAssertTrue(menu.items.contains { $0.title == "Session info…" && $0.action != nil })
            XCTAssertFalse(menu.items.contains { $0.isSectionHeader && $0.title == "Effort" })
            XCTAssertFalse(menu.items.contains { $0.view is ComposerEffortSliderView })
        }
    }
}
