import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The fixture never observes theme generation itself or reassigns rootView:
/// only the actual product hosts may deliver the preview to their native bars.
@MainActor
final class ThemePreviewNativeBarsTests: XCTestCase {
    private struct Bars: View {
        let chat: CommandemChat
        var body: some View {
            VStack(alignment: .leading, spacing: 12) {
                ProjectTabBar(chat: chat, tab: .constant(.chat))
                ChatTabStrip(items: [
                    .init(id: 0, title: "Review", agent: "claude", busy: false),
                    .init(id: 1, title: "Notes", agent: "codex", busy: false)
                ], selected: 0, onSelect: { _ in }, onClose: { _ in }, onAdd: {})
                Spacer(minLength: 0)
            }
            .padding(12)
            .frame(width: 980, height: 180, alignment: .topLeading)
            .background(Color(nsColor: .windowBackgroundColor))
            .preferredColorScheme(.dark)
        }
    }

    private func descendants(_ root: NSView) -> [NSView] {
        [root] + root.subviews.flatMap(descendants)
    }

    private func palette(_ surface: String) -> LoadedTheme {
        LoadedTheme(name: "Surface-only fixture", appearance: "dark", background: "#102030",
            foreground: "#eeeeee", accent: "#7c9cff", editorBackground: "#102030",
            editorForeground: "#eeeeee", terminalBackground: "#102030", terminalForeground: "#eeeeee",
            ansi: Array(repeating: "#000000", count: 16), status: nil,
            syntax: SyntaxColors(comment: "#eeeeee", string: "#eeeeee", keyword: "#eeeeee",
                number: "#eeeeee", function: "#eeeeee", type: "#eeeeee", variable: "#eeeeee", constant: "#eeeeee"),
            surfaces: ThemeSurfaces(base: "#102030", surface: surface, elevated: "#405060",
                sidebar: "#112233", inset: "#010203"), chrome: ThemeChrome(toolbarStyle: "glass"))
    }

    private func components(_ track: ToolbarGlassTrackView) -> [Double] {
        guard let cg = track.layer?.backgroundColor,
              let color = NSColor(cgColor: cg)?.usingColorSpace(.sRGB) else { return [] }
        return [color.redComponent, color.greenComponent, color.blueComponent, color.alphaComponent].map(Double.init)
    }

    private func matches(_ track: ToolbarGlassTrackView, hex: String) -> Bool {
        guard let color = NSColor(hex: hex)?.usingColorSpace(.sRGB) else { return false }
        let expected = [color.redComponent, color.greenComponent, color.blueComponent, CGFloat(1)].map(Double.init)
        let actual = components(track)
        return actual.count == 4 && zip(actual, expected).allSatisfy { abs($0.0 - $0.1) < 0.00001 }
    }

    func testSurfaceOnlyPreviewRepaintsBothRealRepresentablesWithoutReplacingNativeViews() throws {
        guard let path = ProcessInfo.processInfo.environment["COMMANDEM_THEME_BARS_CAPTURE_DIR"], !path.isEmpty else {
            throw XCTSkip("owned native-bars preview instrument requires a private output directory")
        }
        let output = URL(fileURLWithPath: path, isDirectory: true)
        guard path.hasPrefix("/"), !path.split(separator: "/").contains(where: { $0 == "." || $0 == ".." }) else {
            return XCTFail("absolute unambiguous private output directory required")
        }
        try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true,
            attributes: [.posixPermissions: 0o700])
        let defaults = UserDefaults.standard
        let keys = [ThemePrefs.toolbarStyleKey, ThemePrefs.modeKey, ThemePrefs.accentKey,
                    ThemeStore.generationKey, TabLayoutPrefs.hiddenKey, TabLayoutPrefs.orderKey,
                    "commandem.tabBarIconsOnly", "commandem.tabIconSize"]
        let prior = keys.map { ($0, defaults.object(forKey: $0)) }
        let priorOverride = ThemeStore.verificationOverride
        ThemeStore.verificationOverride = nil
        for key in keys where key != ThemeStore.generationKey { defaults.removeObject(forKey: key) }
        defaults.set("dark", forKey: ThemePrefs.modeKey)
        defaults.set("glass", forKey: ThemePrefs.toolbarStyleKey)
        let durableGeneration = defaults.integer(forKey: ThemeStore.generationKey)
        let dependencies = ThemeStore.previewDependencies(commandemPath: nil)
        let owner = dependencies.acquire()
        defer {
            dependencies.release(owner)
            ThemeStore.verificationOverride = priorOverride
            for (key, value) in prior {
                if let value { defaults.set(value, forKey: key) } else { defaults.removeObject(forKey: key) }
            }
        }
        XCTAssertTrue(dependencies.preview(owner, palette("#203040")))
        let chat = CommandemChat()
        let host = NSHostingView(rootView: Bars(chat: chat))
        let window = NSWindow(contentRect: NSRect(x: 80, y: 80, width: 980, height: 180),
                              styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.appearance = NSAppearance(named: .darkAqua)
        window.contentView = host
        window.orderFrontRegardless()
        defer { window.orderOut(nil); window.close() }
        var identities: [ObjectIdentifier]?

        func observe(_ name: String, expected: String) throws {
            // The compositor is asynchronous. Fixed paint service precedes
            // observation; never wait until an expected screenshot color wins.
            let paintUntil = Date().addingTimeInterval(0.35)
            repeat {
                host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
                RunLoop.main.run(until: min(paintUntil, Date().addingTimeInterval(0.02)))
            } while Date() < paintUntil
            let deadline = ProcessInfo.processInfo.systemUptime + 4
            var tracks: [ToolbarGlassTrackView] = []
            repeat {
                host.layoutSubtreeIfNeeded(); host.displayIfNeeded()
                tracks = descendants(host).compactMap { $0 as? ToolbarGlassTrackView }
                    .filter { !$0.isHiddenOrHasHiddenAncestor }
                if tracks.count == 2 && tracks.allSatisfy({ matches($0, hex: expected) }) { break }
                RunLoop.current.run(until: Date().addingTimeInterval(0.01))
            } while ProcessInfo.processInfo.systemUptime < deadline
            let all = descendants(host)
            let projectBars = all.compactMap { $0 as? ProjectGroupChipBarView }
            let chatBars = all.compactMap { $0 as? ChatTabBarView }
            let project = try XCTUnwrap(projectBars.first)
            let chatBar = try XCTUnwrap(chatBars.first)
            XCTAssertEqual(projectBars.count, 1)
            XCTAssertEqual(chatBars.count, 1)
            XCTAssertEqual(tracks.count, 2)
            let projectChips = project.arrangedSubviews.compactMap { $0 as? ProjectGroupChipView }
            let chatChips = [try XCTUnwrap(chatBar.chipView(for: 0)), try XCTUnwrap(chatBar.chipView(for: 1))]
            XCTAssertFalse(projectChips.isEmpty)
            let actualIDs = ([window, host, chat, project, chatBar] as [AnyObject]).map(ObjectIdentifier.init)
                + tracks.map(ObjectIdentifier.init) + projectChips.map(ObjectIdentifier.init) + chatChips.map(ObjectIdentifier.init)
            if let identities { XCTAssertEqual(actualIDs, identities, "Preview must not replace either bar, track, or chip.") }
            else { identities = actualIDs }
            XCTAssertEqual(chatBar.selectedID, 0)
            XCTAssertEqual(defaults.integer(forKey: ThemeStore.generationKey), durableGeneration,
                           "Preview redraw delivery must not write the persisted generation counter.")
            let rows = tracks.map { ["identity": String(describing: ObjectIdentifier($0)), "rgba": components($0),
                                    "matches_expected": matches($0, hex: expected)] as [String: Any] }
            let receipt: [String: Any] = ["phase": name, "expected_surface": expected,
                "current_surface": ThemeStore.current?.surfaces?.surface ?? "missing",
                "actual_tracks": rows, "identities": actualIDs.map { String(describing: $0) },
                "durable_generation": defaults.integer(forKey: ThemeStore.generationKey)]
            try JSONSerialization.data(withJSONObject: receipt, options: [.prettyPrinted, .sortedKeys])
                .write(to: output.appendingPathComponent(name + ".json"))
            for track in tracks {
                XCTAssertTrue(matches(track, hex: expected), "\(name): actual native track did not receive the surface-only preview; see receipt")
            }
            let capture = try WindowSelfCapture.captureLatest(window: window,
                supportDirectory: output.appendingPathComponent(name))
            XCTAssertEqual(capture.source, .windowServer, "offscreen fallback cannot qualify a real visible preview")
            try FileManager.default.copyItem(at: capture.url, to: output.appendingPathComponent(name + ".png"))
        }

        try observe("a-original", expected: "#203040")
        XCTAssertTrue(dependencies.preview(owner, palette("#902030")))
        try observe("b-surface-only", expected: "#902030")
        XCTAssertTrue(dependencies.preview(owner, palette("#203040")))
        try observe("a-restored", expected: "#203040")
    }
}
