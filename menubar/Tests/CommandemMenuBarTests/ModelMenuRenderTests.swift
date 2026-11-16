import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Component images include the actual production composer and a read-only
/// ledger of its NSMenu Profile/Model rows. The ledger is not a popup-window capture.
@MainActor final class ModelMenuRenderTests: XCTestCase {
    private struct Composer: View {
        let model: CommandemModel
        let chat: CommandemChat
        let provider, profile, selected: String
        let scheme: ColorScheme
        var body: some View {
            ChatPaneView(project: "Owned model-menu render", model: model, chat: chat,
                mode: .constant("default"), chatModel: .constant(selected), chatEffort: .constant("default"),
                chatAgent: .constant(provider), chatWorkbench: .constant(false), pick: .constant(.fresh),
                reloadNonce: .constant(0), findRequest: .constant(0), agentAccount: profile,
                agentAccounts: profile == "default" ? [.init(name: "default", managed: false)] :
                    [.init(name: "default", managed: false), .init(name: profile, managed: false)])
                .composerBox.environment(\.colorScheme, scheme)
        }
    }
    private final class Canvas: NSView { override var isFlipped: Bool { true } }
    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect { frameRect }
    }
    private func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }
    private func script(root: URL) throws -> URL {
        let path = root.appendingPathComponent("owned-model-cli")
        let declaration = #"{"schema_version":1,"catalog":[{"id":"claude","label":"Claude","models":{"static":[],"discover_cmd":["model","--agent","claude","--json"],"effort_levels":[]}}]}"#
        let quote: (String) -> String = { "'" + $0.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        let body = """
        #!/bin/sh
        printf '%s\\n' "$*" >> \(quote(root.appendingPathComponent("argv.log").path))
        case "$1" in
          clis) printf '%s\\n' \(quote(declaration)) ;;
          model) case "$3" in
            claude) printf '%s\\n' '{"agent":"claude","catalog":[{"id":"owned-claude-exact-model"}],"alias_targets":{"fable":{"id":"owned-fable-current","name":"Owned Fable current"}}}' ;;
            codex) printf '%s\\n' '{"agent":"codex","models":["owned-codex-full"],"efforts":{"owned-codex-full":["low","high"]}}' ;;
            *) exit 72 ;;
          esac ;;
          provider) printf '%s\\n' '{"profiles":[]}' ;;
          *) exit 73 ;;
        esac
        """
        try body.write(to: path, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: path.path)
        return path
    }
    func testColdAndLoadedProductionProfileModelComponentsRenderEightImages() async throws {
        _ = NSApplication.shared
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("model-render-owned-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        let requested = ProcessInfo.processInfo.environment["COMMANDEM_MODEL_MENU_RENDER_DIR"]
        let output = requested.map { URL(fileURLWithPath: $0, isDirectory: true) } ?? root.appendingPathComponent("images")
        try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        let cli = try script(root: root)
        let suite = "model-render-owned-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite)), previousDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previousDefaults; defaults.removePersistentDomain(forName: suite) }
        let state = ClaudeModelCatalog.shared, original = ClaudeModelCatalog.shared.snapshotForTesting()
        let originalCodex = ChatProviderModels.snapshotCodexForTesting()
        ChatProviderModels.resetCodexForTesting()
        defer {
            state.restoreForTesting(original)
            ChatProviderModels.restoreCodexForTesting(originalCodex)
            XCTAssertEqual(ChatProviderModels.snapshotCodexForTesting(), originalCodex)
        }
        var manifest: [[String: Any]] = []
        for provider in ["claude", "codex"] {
            for loaded in [false, true] {
                for dark in [false, true] {
                    state.resetForTesting(directory: root.appendingPathComponent("private-cache"))
                    let profile = loaded ? "owned-seeded" : "default"
                    if loaded {
                        await ChatProviderModels.refreshCatalogue(agent: provider, account: profile, commandemPath: cli.path, force: true)
                    }
                    // The scoped exact Codex snapshot makes cold default independent
                    // of any catalogue populated by earlier methods in this process.
                    if provider == "codex", !loaded {
                        XCTAssertEqual(ChatProviderModels.baseModels(for: provider), ["default"], "MODEL_RENDER_INVALID: Codex cold process was preloaded")
                    }
                    let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
                        synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
                    model.commandemPath = nil
                    let chat = CommandemChat()
                    let selected = loaded ? (provider == "claude" ? "fable" : "owned-codex-full") : "default"
                    let host = NSHostingView(rootView: AnyView(Composer(model: model, chat: chat, provider: provider,
                        profile: profile, selected: selected, scheme: dark ? .dark : .light).defaultAppStorage(defaults)))
                    host.frame = NSRect(x: 10, y: 10, width: 700, height: 230)
                    let canvas = Canvas(frame: NSRect(x: 0, y: 0, width: 720, height: 700))
                    canvas.wantsLayer = true; canvas.layer?.backgroundColor = (dark ? NSColor.black : NSColor.white).cgColor
                    canvas.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
                    canvas.addSubview(host)
                    let window = Window(contentRect: NSRect(x: -10000, y: -10000, width: 720, height: 700),
                        styleMask: .borderless, backing: .buffered, defer: false)
                    window.isReleasedWhenClosed = false; window.contentView = canvas; window.orderFront(nil)
                    defer { window.orderOut(nil); window.contentView = nil; window.close() }
                    host.layoutSubtreeIfNeeded()
                    let button = try XCTUnwrap(descendants(host).compactMap { $0 as? NSButton }.first {
                        $0.accessibilityLabel()?.hasPrefix("Agent, ") == true && $0.target is DeferredMenu.Coordinator
                    })
                    let coordinator = try XCTUnwrap(button.target as? DeferredMenu.Coordinator)
                    let menu = coordinator.makePrimaryMenu()
                    let profileStart = try XCTUnwrap(menu.items.firstIndex { $0.isSectionHeader && $0.title == "Profile" })
                    let modelStart = try XCTUnwrap(menu.items.firstIndex { $0.isSectionHeader && $0.title == "Model" })
                    let profiles = Array(menu.items.dropFirst(profileStart + 1).prefix { !$0.isSectionHeader && !$0.isSeparatorItem })
                    let models = Array(menu.items.dropFirst(modelStart + 1).prefix { !$0.isSectionHeader && !$0.isSeparatorItem })
                    XCTAssertTrue(profiles.contains { $0.title == profile && $0.state == .on })
                    if provider == "claude" {
                        for title in ["Claude's default", "Opus (latest)", "Sonnet (latest)", "Haiku (latest)"] { XCTAssertTrue(models.contains { $0.title == title }) }
                        XCTAssertTrue(models.contains { $0.title == (loaded ? "Owned Fable current" : "Fable (latest)") })
                    } else if loaded { XCTAssertTrue(models.contains { $0.title == "owned-codex-full" }) }
                    XCTAssertTrue(menu.items.contains { $0.title == "Other model…" })
                    let ledger = NSStackView(); ledger.orientation = .vertical; ledger.alignment = .leading; ledger.spacing = 5
                    ledger.frame = NSRect(x: 20, y: 260, width: 680, height: 425)
                    let ledgerRows = ["Profile"] + profiles.map { ($0.state == .on ? "✓ " : "  ") + $0.title } +
                        ["Model"] + models.map { ($0.state == .on ? "✓ " : "  ") + $0.title } + ["Other model…"]
                    for title in ledgerRows {
                        let row = NSTextField(labelWithString: title)
                        row.font = title == "Model" || title == "Profile" ? NSFont.boldSystemFont(ofSize: 14) : NSFont.menuFont(ofSize: 14)
                        row.textColor = dark ? .white : .black; ledger.addArrangedSubview(row)
                    }
                    canvas.addSubview(ledger); canvas.layoutSubtreeIfNeeded(); window.displayIfNeeded()
                    let bitmap = try XCTUnwrap(canvas.bitmapImageRepForCachingDisplay(in: canvas.bounds))
                    canvas.cacheDisplay(in: canvas.bounds, to: bitmap)
                    let name = provider + "-" + (loaded ? "loaded" : "cold") + "-" + (dark ? "dark" : "light") + ".png"
                    try XCTUnwrap(bitmap.representation(using: .png, properties: [:])).write(to: output.appendingPathComponent(name))
                    manifest.append(["file": name, "provider": provider, "profile": profile, "loaded": loaded,
                        "profile_rows": profiles.map(\.title), "model_rows": models.map(\.title),
                        "profile_source": "ChatPaneView.profileMenuItems through its production composer", "native_popup_pixels_claimed": false])
                    coordinator.menuDidClose(menu)
                    XCTAssertFalse(chat.connected)
                }
            }
        }
        XCTAssertEqual(manifest.count, 8)
        try JSONSerialization.data(withJSONObject: manifest, options: [.prettyPrinted, .sortedKeys])
            .write(to: output.appendingPathComponent("MODEL-MENU-RENDERS.json"))
        print("MODEL_MENU_RENDERS count=\(manifest.count) path=\(output.path) actual_native_rows=true native_popup_pixels=false")
    }
}
