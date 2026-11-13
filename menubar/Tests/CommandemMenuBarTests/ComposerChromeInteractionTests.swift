import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ComposerFocusPublicationTests: XCTestCase {
    private final class Events { var values: [Bool] = [] }
    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }
    private struct Fixture {
        let window: NSWindow
        let host: NSHostingView<ComposerField>
        let editor: ComposerTextView
        func close() {
            editor.invalidateFocusPublication()
            window.contentView = nil
            window.orderOut(nil)
            window.close()
        }
    }
    private func pump() {
        // An ordinary fixed, bounded main-loop service; no global event-queue
        // drain, posted input, pointer movement, wait-for-idle, or timing claim.
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))
    }
    private func mount(_ events: Events) throws -> Fixture {
        _ = NSApplication.shared
        let field = ComposerField(text: .constant("Draft remains here"),
            placeholder: "Write a message", isEnabled: true, onSend: {},
            onFocusChange: { events.values.append($0) })
        let host = NSHostingView(rootView: field)
        host.frame = NSRect(x: 0, y: 0, width: 500, height: 80)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        let editor = try XCTUnwrap(descendants(host).compactMap { $0 as? ComposerTextView }.first)
        XCTAssertTrue(window.makeFirstResponder(nil))
        pump()
        XCTAssertFalse(window.firstResponder === editor)
        XCTAssertEqual(editor.accessibilityLabel(), "Message")
        events.values.removeAll()
        return Fixture(window: window, host: host, editor: editor)
    }
    func testFocusAndBlurPublishActualResponderWithoutChangingDraft() throws {
        let events = Events(), f = try mount(events)
        defer { f.close() }
        let selection = f.editor.selectedRange()
        XCTAssertTrue(f.window.makeFirstResponder(f.editor))
        XCTAssertTrue(f.window.firstResponder === f.editor)
        pump()
        XCTAssertEqual(events.values, [true])
        XCTAssertTrue(f.window.makeFirstResponder(nil))
        XCTAssertFalse(f.window.firstResponder === f.editor)
        pump()
        XCTAssertEqual(events.values, [true, false])
        XCTAssertEqual(f.editor.string, "Draft remains here")
        XCTAssertEqual(f.editor.selectedRange(), selection)
    }
    func testRapidBlurUsesLatestCallbackAndCurrentResponder() throws {
        let events = Events(), f = try mount(events)
        defer { f.close() }
        let latest = Events()
        // Both native operations precede servicing the queued publications.
        XCTAssertTrue(f.window.makeFirstResponder(f.editor))
        XCTAssertTrue(f.window.makeFirstResponder(nil))
        f.editor.onFocusChange = { latest.values.append($0) }
        pump()
        XCTAssertEqual(events.values, [])
        // Initial mount already delivered false, so a fully coalesced return
        // to false can legitimately deliver nothing. It must not deliver true.
        XCTAssertFalse(latest.values.contains(true))
        XCTAssertFalse(f.window.firstResponder === f.editor)
        XCTAssertTrue(f.window.makeFirstResponder(f.editor))
        pump()
        XCTAssertEqual(events.values, [])
        XCTAssertEqual(latest.values.last, true,
                       "the latest callback must actually receive a transition")
    }
    func testDismantleInvalidatesPendingFocusPublication() throws {
        let events = Events(), f = try mount(events)
        defer { f.close() }
        XCTAssertTrue(f.window.makeFirstResponder(f.editor))
        let scroll = try XCTUnwrap(f.editor.enclosingScrollView)
        let coordinator = try XCTUnwrap(f.editor.delegate as? ComposerField.Coordinator)
        // Exercise the real representable dismantle hook, not only a helper.
        ComposerField.dismantleNSView(scroll, coordinator: coordinator)
        f.window.contentView = nil
        pump()
        XCTAssertEqual(events.values, [])
        XCTAssertNil(f.editor.onFocusChange)
        XCTAssertEqual(f.editor.string, "Draft remains here")
    }
}

@MainActor
final class ComposerAndToolbarAppearanceTests: XCTestCase {
    private struct StaticProductionComposition: View {
        let model: CommandemModel
        let chat: CommandemChat
        let dark: Bool
        let width: CGFloat
        var body: some View {
            let pane = ChatPaneView(project: "Synthetic project", model: model, chat: chat,
                mode: .constant("default"), chatModel: .constant("default"),
                chatEffort: .constant("default"), chatAgent: .constant("claude"),
                chatWorkbench: .constant(false), pick: .constant(.fresh),
                reloadNonce: .constant(0), findRequest: .constant(0))
            VStack(alignment: .leading, spacing: 12) {
                ProjectTabBar(chat: chat, tab: .constant(.chat))
                ChatTabStrip(items: [
                    .init(id: 0, title: "Review", agent: "claude", busy: false),
                    .init(id: 1, title: "Notes", agent: "codex", busy: false)
                ], selected: 0, onSelect: { _ in }, onClose: { _ in }, onAdd: {})
                Spacer(minLength: 12)
                // Actual production computed content; ChatPaneView itself is
                // NOT mounted, so its normal body/onAppear/tasks never run.
                // Its initial empty @State is sufficient for this static
                // appearance-only sample. No focus/draft interaction claim.
                pane.composerBox
            }
            .padding(12)
            .frame(width: width, height: 360, alignment: .topLeading)
            .background(Color(nsColor: .windowBackgroundColor))
            .themedForeground()
            .preferredColorScheme(dark ? .dark : .light)
        }
    }
    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }
    func testDefaultAndExpandedThemeAppearanceSamples() throws {
        guard let path = ProcessInfo.processInfo.environment["COMMANDEM_COMPOSER_SAMPLE_DIR"] else {
            throw XCTSkip("explicit private synthetic-composer capture directory required")
        }
        guard path.hasPrefix("/"), !path.utf8.contains(0),
              !path.split(separator: "/").contains(where: { $0 == "." || $0 == ".." }) else {
            return XCTFail("private capture path must be absolute and unambiguous")
        }
        // Launcher must isolate HOME, COMMANDEM_HOME, CFFIXED_USER_HOME, TMP.
        // Do not spoof an authored theme as the no-theme/default case.
        let priorTheme = ThemeStore.verificationOverride
        ThemeStore.verificationOverride = nil
        defer { ThemeStore.verificationOverride = priorTheme }
        XCTAssertNil(ThemeStore.current, "default-theme sample requires isolated support with no active theme")
        guard ThemeStore.current == nil else { return }
        // ISOLATION: these theme/layout keys have no injectable `defaults`
        // parameter -- routed through TestPrefsOverride into an isolated
        // suite instead of racing other `swift test` processes on the
        // real, shared UserDefaults.standard domain.
        let suiteName = "commandem-composer-chrome-interaction-test-\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suiteName)
        }
        let keys = [ThemePrefs.toolbarStyleKey, ThemePrefs.modeKey, ThemePrefs.accentKey,
                    TabLayoutPrefs.hiddenKey, TabLayoutPrefs.orderKey,
                    "commandem.tabBarIconsOnly", "commandem.tabIconSize"]
        for key in keys { defaults.removeObject(forKey: key) }
        defaults.set("glass", forKey: ThemePrefs.toolbarStyleKey)
        let output = URL(fileURLWithPath: path, isDirectory: true)
        try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true,
            attributes: [.posixPermissions: 0o700])
        _ = NSApplication.shared
        let authored = LoadedTheme(name: "Synthetic navy", appearance: "dark", background: "#101923",
            foreground: "#eeeeee", accent: "#dda859", editorBackground: "#101923",
            editorForeground: "#eeeeee", terminalBackground: "#101923", terminalForeground: "#eeeeee",
            ansi: Array(repeating: "#000000", count: 16), status: nil,
            syntax: SyntaxColors(comment: "#eeeeee", string: "#eeeeee", keyword: "#eeeeee",
                number: "#eeeeee", function: "#eeeeee", type: "#eeeeee", variable: "#eeeeee", constant: "#eeeeee"),
            surfaces: ThemeSurfaces(base: "#101923", surface: "#203040", elevated: "#304050",
                                   sidebar: "#101923", inset: "#0a121a"), chrome: nil)
        let cases: [(String, Bool, CGFloat, String, LoadedTheme?)] = [
            ("default-light", false, 1080, "glass", nil),
            ("default-dark", true, 1080, "glass", nil),
            ("authored-narrow", true, 680, "glass", authored),
            ("compact-narrow", true, 680, "underline", nil)
        ]
        for (name, dark, width, style, theme) in cases {
            ThemeStore.verificationOverride = theme
            defaults.set(style, forKey: ThemePrefs.toolbarStyleKey)
            defaults.set(dark ? "dark" : "light", forKey: ThemePrefs.modeKey)
            let model = CommandemModel(
                notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
                synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
            model.commandemPath = nil
            let chat = CommandemChat()
            // ISOLATION: ChatPaneView's composer chrome reads several
            // ChatAppearancePrefs/ThemePrefs keys via @AppStorage, which
            // resolves its store from `.defaultAppStorage`, not
            // TestPrefsOverride -- applied here so the mounted production
            // view also honors the isolated suite above.
            let host = NSHostingView(rootView: StaticProductionComposition(model: model, chat: chat, dark: dark, width: width)
                .defaultAppStorage(defaults))
            host.frame = NSRect(x: 0, y: 0, width: width, height: 360)
            let window = NSWindow(contentRect: NSRect(x: 100, y: 120, width: width, height: 360),
                styleMask: [.titled], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.title = "Synthetic composer and toolbar"
            window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
            window.backgroundColor = dark ? .black : .white
            window.isOpaque = true
            window.contentView = host
            window.initialFirstResponder = nil
            window.orderFrontRegardless()
            defer { window.contentView = nil; window.orderOut(nil); window.close() }
            RunLoop.main.run(until: Date().addingTimeInterval(0.3))
            host.layoutSubtreeIfNeeded(); host.displayIfNeeded()
            let all = descendants(host)
            XCTAssertEqual(all.compactMap { $0 as? ComposerTextView }.count, 1)
            XCTAssertEqual(all.compactMap { $0 as? ProjectGroupChipBarView }.count, 1)
            XCTAssertEqual(all.compactMap { $0 as? ChatTabBarView }.count, 1)
            let tracks = all.compactMap { $0 as? ToolbarGlassTrackView }
            XCTAssertEqual(tracks.count, 3, "project toolbar, chat toolbar, AND the composer's own glass "
                + "card now share ToolbarGlassTrackView (composer redesign, Mission: composer glass-dock "
                + "+ two-tier strip -- the composer no longer draws a separate flat raised card)")
            let editor = try XCTUnwrap(all.compactMap { $0 as? ComposerTextView }.first)
            XCTAssertEqual(editor.accessibilityLabel(), "Message")
            XCTAssertTrue(editor.string.isEmpty)
            XCTAssertNil(model.commandemPath)
            XCTAssertFalse(chat.connected)
            let graph: [[String: Any]] = (tracks as [NSView] + [editor]).map { view in
                ["class": String(describing: type(of: view)),
                 "frame_in_host": NSStringFromRect(host.convert(view.bounds, from: view)),
                 "appearance": view.effectiveAppearance.name.rawValue,
                 "corner_radius": view.layer?.cornerRadius ?? 0,
                 "root_background": view.layer?.backgroundColor?.components ?? [],
                 "hidden": view.isHiddenOrHasHiddenAncestor]
            }
            let capture = try WindowSelfCapture.captureLatest(window: window,
                supportDirectory: output.appendingPathComponent(name))
            let destination = output.appendingPathComponent(name + ".png")
            try FileManager.default.copyItem(at: capture.url, to: destination)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: destination.path)
            let data = try JSONSerialization.data(withJSONObject: [
                "case": name, "theme": theme?.name ?? "nil/default", "dark": dark,
                "requested_width": width, "style": style,
                "window_frame_at_capture": NSStringFromRect(window.frame),
                "content_bounds_at_capture": NSStringFromRect(window.contentView?.bounds ?? .zero),
                "host_bounds_at_capture": NSStringFromRect(host.bounds),
                "png_pixels": NSBitmapImageRep(data: try Data(contentsOf: destination)).map { [$0.pixelsWide, $0.pixelsHigh] } ?? [],
                "capture_source": capture.source.description, "opaque_fraction": capture.opaqueFraction,
                "window_number": window.windowNumber, "view_graph": graph,
                "scope": "static production toolbar and composerBox appearance only",
                "limits": "ChatPaneView state owner not mounted; no interactive pane/isolation claim. Child metadata tasks may schedule but nil command path refuses subprocess execution. No provider/OS consent/input actions."
            ], options: [.prettyPrinted, .sortedKeys])
            let receipt = output.appendingPathComponent(name + ".json")
            try data.write(to: receipt, options: .atomic)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: receipt.path)
        }
    }
}
