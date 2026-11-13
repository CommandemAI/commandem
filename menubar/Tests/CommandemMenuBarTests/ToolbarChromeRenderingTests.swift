import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Explicit manual instrument: synthetic views/private state only. Parent full
// inventory skips this unless a private output directory was requested.
@MainActor
final class ToolbarChromeRenderingTests: XCTestCase {
    private struct FixtureView: View {
        let chat: CommandemChat
        let dark: Bool
        private let items: [ChatTabStrip.Item] = [
            .init(id: 0, title: "Claude · main", agent: "claude", busy: false),
            .init(id: 1, title: "Codex · review", agent: "codex", busy: true),
            .init(id: 2, title: "Notes.md", agent: "", busy: false, filePath: "Notes.md"),
        ]
        var body: some View {
            VStack(alignment: .leading, spacing: Space.sm) {
                ProjectTabBar(chat: chat, tab: .constant(.chat))
                ChatTabStrip(items: items, selected: 0, onSelect: { _ in }, onClose: { _ in }, onAdd: {})
                Text("Synthetic toolbar fixture — no provider session")
                    .font(.caption).foregroundStyle(.secondary).padding(.horizontal, Space.sm)
                Spacer(minLength: 0)
            }
            .padding(Space.sm)
            .frame(width: 1000, height: 190, alignment: .topLeading)
            .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
            .themedForeground()
            .preferredColorScheme(dark ? .dark : .light)
        }
    }
    private func fixtureTheme(dark: Bool) throws -> LoadedTheme {
        let bg = dark ? "#0b1020" : "#f7f5ef", fg = dark ? "#dbe7ff" : "#272822"
        let accent = dark ? "#7c9cff" : "#356ae6"
        let object: [String: Any] = [
            "name": dark ? "Commandem Midnight" : "Commandem Paper",
            "appearance": dark ? "dark" : "light", "background": bg, "foreground": fg, "accent": accent,
            "editor_background": bg, "editor_foreground": fg, "terminal_background": bg, "terminal_foreground": fg,
            "ansi": Array(repeating: fg, count: 16),
            "syntax": ["comment": fg, "string": fg, "keyword": fg, "number": fg,
                       "function": fg, "type": fg, "variable": fg, "constant": fg],
            "surfaces": ["base": bg, "surface": dark ? "#171d2d" : "#ebe9e3",
                         "elevated": dark ? "#242a3b" : "#dedcd6", "sidebar": bg, "inset": bg],
        ]
        return try JSONDecoder().decode(LoadedTheme.self, from: JSONSerialization.data(withJSONObject: object))
    }
    private func views(_ root: NSView) -> [NSView] { [root] + root.subviews.flatMap { views($0) } }
    private func writeJSON(_ object: [String: Any], to destination: URL) throws {
        let data = try JSONSerialization.data(withJSONObject: object, options: [.prettyPrinted, .sortedKeys])
        try data.write(to: destination, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: destination.path)
    }
    func testTwoCaseNativeRenderingSample() throws {
        guard let path = ProcessInfo.processInfo.environment["COMMANDEM_TOOLBAR_CAPTURE_DIR"], !path.isEmpty else {
            throw XCTSkip("owned toolbar rendering sample; requires explicit private capture directory")
        }
        let output = URL(fileURLWithPath: path, isDirectory: true)
        guard path.hasPrefix("/"), !path.utf8.contains(0), !path.split(separator: "/").contains(where: { $0 == "." || $0 == ".." }) else {
            return XCTFail("absolute unambiguous private capture path required")
        }
        try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true,
            attributes: [.posixPermissions: 0o700])
        // ISOLATION: these theme/layout keys have no injectable `defaults`
        // parameter -- routed through TestPrefsOverride into an isolated
        // suite instead of racing other `swift test` processes on the
        // real, shared UserDefaults.standard domain.
        let suiteName = "commandem-toolbar-chrome-rendering-test-\(UUID().uuidString)"
        let d = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = d
        let keys = [ThemePrefs.toolbarStyleKey, ThemePrefs.modeKey, ThemePrefs.accentKey,
                    TabLayoutPrefs.hiddenKey, TabLayoutPrefs.orderKey, "commandem.tabBarIconsOnly", "commandem.tabIconSize"]
        let priorTheme = ThemeStore.verificationOverride
        let application = NSApplication.shared
        let priorPolicy = application.activationPolicy()
        _ = application.setActivationPolicy(.accessory)
        defer {
            TestPrefsOverride.active = nil
            d.removePersistentDomain(forName: suiteName)
            ThemeStore.verificationOverride = priorTheme
            _ = application.setActivationPolicy(priorPolicy)
        }
        for key in keys { d.removeObject(forKey: key) }
        let fullGallery = ProcessInfo.processInfo.environment["COMMANDEM_TOOLBAR_CAPTURE_GALLERY"] == "1"
        let cases: [(String, Bool, String)] = fullGallery
            ? [("glass-dark", true, ""), ("glass-light", false, ""), ("underline-dark", true, "underline"), ("underline-light", false, "underline")]
            : [("glass-dark", true, ""), ("underline-light", false, "underline")]
        for (name, dark, preference) in cases {
            d.set(preference, forKey: ThemePrefs.toolbarStyleKey)
            ThemeStore.verificationOverride = try fixtureTheme(dark: dark)
            let resolved = ToolbarChromeStyle.current(prefRaw: preference)
            let host = NSHostingView(rootView: FixtureView(chat: CommandemChat(), dark: dark))
            host.frame = NSRect(x: 0, y: 0, width: 1000, height: 190)
            let window = NSWindow(contentRect: NSRect(x: 80, y: 120, width: 1000, height: 190),
                styleMask: [.titled, .closable], backing: .buffered, defer: false)
            window.title = "Toolbar style fixture"
            window.isReleasedWhenClosed = false
            window.isOpaque = true
            window.backgroundColor = dark ? .black : .white
            window.contentView = host
            window.initialFirstResponder = nil
            window.orderFrontRegardless()
            defer { window.orderOut(nil); window.close() }
            RunLoop.current.run(until: Date().addingTimeInterval(0.8))
            host.layoutSubtreeIfNeeded(); host.displayIfNeeded()
            let all = views(host)
            let chatBars = all.compactMap { $0 as? ChatTabBarView }
            let projectBars = all.compactMap { $0 as? ProjectGroupChipBarView }
            XCTAssertEqual(chatBars.count, 1, "actual chat-bar host treatment missing")
            XCTAssertEqual(projectBars.count, 1, "actual project-bar host treatment missing")
            let glass = all.compactMap { $0 as? ToolbarGlassTrackView }.filter { !$0.isHiddenOrHasHiddenAncestor }
            let hairlines = all.compactMap { $0 as? ToolbarHairlineView }.filter { !$0.isHiddenOrHasHiddenAncestor }
            XCTAssertEqual(glass.count, resolved == .glass ? 2 : 0)
            XCTAssertEqual(hairlines.count, resolved == .underline ? 2 : 0)
            let capture = try WindowSelfCapture.captureLatest(window: window, supportDirectory: output.appendingPathComponent(name))
            let destination = output.appendingPathComponent(name + ".png")
            try FileManager.default.copyItem(at: capture.url, to: destination)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: destination.path)
            let interesting = all.filter { $0 is ChatTabBarView || $0 is ProjectGroupChipBarView || $0 is ToolbarGlassTrackView || $0 is ToolbarHairlineView || $0 is ToolbarUnderlineAccentBar }
            let graph: [[String: Any]] = interesting.map { view in
                ["class": String(describing: type(of: view)), "frame_in_host": NSStringFromRect(host.convert(view.bounds, from: view)),
                 "bounds": NSStringFromRect(view.bounds), "hidden": view.isHiddenOrHasHiddenAncestor,
                 "appearance": view.effectiveAppearance.name.rawValue,
                 "background_components": view.layer?.backgroundColor?.components ?? []]
            }
            try writeJSON(["case": name, "theme": ThemeStore.current?.name ?? "missing", "dark_requested": dark,
                "pref_raw": preference, "resolved_style": resolved.rawValue,
                "capture_source": capture.source.description, "opaque_fraction": capture.opaqueFraction,
                "window_number": window.windowNumber, "window_visible": window.isVisible,
                "host_flipped": host.isFlipped, "host_bounds": NSStringFromRect(host.bounds),
                "actual_chat_bars": chatBars.count, "actual_project_bars": projectBars.count,
                "visible_glass_tracks": glass.count, "visible_hairlines": hairlines.count, "view_graph": graph,
                "fixture_kind": "synthetic product-bar hosts"], to: output.appendingPathComponent(name + ".json"))
            print("toolbar_render_case name=\(name) actual_chat_bars=\(chatBars.count) actual_project_bars=\(projectBars.count) resolved=\(resolved.rawValue) capture=\(capture.source.description) opaque=\(capture.opaqueFraction)")
        }
    }
}
