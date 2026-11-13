import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Actual native menu construction and inert callback dispatch only. No
/// popup, posted input, owner clipboard, Settings window or owner focus.
@MainActor
final class NativeAppearanceFollowupTests: XCTestCase {
    private enum Renderer: String, CaseIterable { case document, appKit }

    private final class FixtureWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ rect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: rect.size)
        }
    }

    private struct Root: View {
        let renderer: Renderer
        let message: CommandemChat.ChatMessage
        let defaults: UserDefaults
        let callback: (() -> Void)?
        var body: some View {
            Group {
                if renderer == .document {
                    TranscriptDocView(messages: [message], fontSizeName: "100", fontDesignName: "System", newMarker: nil)
                } else {
                    AppKitTranscriptView(messages: [message], fontSizeName: "100", fontDesignName: "System",
                                         newMarker: nil, followBottom: false, windowBase: 1)
                }
            }
            .environment(\.openChatAppearanceSettings, callback)
            .defaultAppStorage(defaults)
            .frame(width: 640, height: 300)
        }
    }

    @MainActor private final class Fixture {
        let renderer: Renderer
        let message = CommandemChat.ChatMessage(role: "assistant", text: "synthetic selected body")
        let defaults: UserDefaults
        let host: NSHostingView<Root>
        let window: FixtureWindow
        private(set) var retired = false

        init(renderer: Renderer, defaults: UserDefaults, callback: (() -> Void)?) {
            _ = NSApplication.shared
            self.renderer = renderer
            self.defaults = defaults
            host = NSHostingView(rootView: Root(renderer: renderer, message: message, defaults: defaults, callback: callback))
            host.frame = NSRect(x: 0, y: 0, width: 640, height: 300)
            window = FixtureWindow(contentRect: host.frame, styleMask: .borderless, backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
            window.contentView = host
            window.setIsVisible(true)
            pump()
        }

        private func find(in view: NSView) -> TranscriptTextView? {
            if let text = view as? TranscriptTextView { return text }
            return view.subviews.lazy.compactMap { self.find(in: $0) }.first
        }

        func textView() throws -> TranscriptTextView {
            try XCTUnwrap(find(in: host), "INSTRUMENT_INVALID: actual native renderer did not mount")
        }

        func pump() {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.1))
            host.layoutSubtreeIfNeeded()
        }

        func replaceCallback(_ callback: (() -> Void)?) {
            host.rootView = Root(renderer: renderer, message: message, defaults: defaults, callback: callback)
            pump()
        }

        func coordinatorKey() throws -> Int {
            let text = try textView()
            if renderer == .document {
                return try XCTUnwrap(text.delegate as? TranscriptDocView.Coordinator).key
            }
            return try XCTUnwrap(text.delegate as? AppKitTranscriptView.Coordinator).key
        }

        func dismantle() throws {
            guard !retired else { return }
            let text = try textView()
            if renderer == .document {
                TranscriptDocView.dismantleNSView(text, coordinator: try XCTUnwrap(text.delegate as? TranscriptDocView.Coordinator))
            } else {
                AppKitTranscriptView.dismantleNSView(try XCTUnwrap(text.enclosingScrollView),
                    coordinator: try XCTUnwrap(text.delegate as? AppKitTranscriptView.Coordinator))
            }
            retired = true
        }

        func close() {
            // Normal SwiftUI teardown owns its actual dismantle hook. Tests
            // explicitly calling dismantle retain the view until assertions end.
            window.orderOut(nil); window.contentView = nil; window.close()
        }
    }

    private func withDefaults(_ body: (UserDefaults, String) throws -> Void) throws {
        let suite = "native-appearance-followup-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = prior; defaults.removePersistentDomain(forName: suite) }
        try body(defaults, suite)
    }

    private func selectedPoint(_ view: NSTextView) throws -> NSPoint {
        let layout = try XCTUnwrap(view.layoutManager)
        let container = try XCTUnwrap(view.textContainer)
        layout.ensureLayout(for: container)
        let glyphs = layout.glyphRange(forCharacterRange: view.selectedRange(), actualCharacterRange: nil)
        let rect = layout.boundingRect(forGlyphRange: glyphs, in: container)
        return NSPoint(x: view.textContainerOrigin.x + rect.midX, y: view.textContainerOrigin.y + rect.midY)
    }

    private func menu(_ view: NSTextView, at point: NSPoint? = nil) throws -> NSMenu {
        let local = try point ?? selectedPoint(view)
        let event = try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown,
            location: view.convert(local, to: nil), modifierFlags: [], timestamp: 0,
            windowNumber: try XCTUnwrap(view.window).windowNumber, context: nil,
            eventNumber: 1, clickCount: 1, pressure: 1))
        return try XCTUnwrap(view.menu(for: event), "INSTRUMENT_INVALID: actual native menu was nil")
    }

    private func settingsItem(in menu: NSMenu) throws -> NSMenuItem {
        try XCTUnwrap(menu.items.first { $0.identifier?.rawValue == ChatAppearanceMenu.Action.openSettings.menuIdentifier })
    }

    private func invoke(_ item: NSMenuItem) throws {
        let target = try XCTUnwrap(item.target as? NSObject)
        let selector = try XCTUnwrap(item.action)
        XCTAssertTrue(target.responds(to: selector))
        _ = target.perform(selector, with: item)
    }

    private func allItems(_ menu: NSMenu) -> [NSMenuItem] {
        menu.items.flatMap { item in [item] + (item.submenu.map(allItems) ?? []) }
    }

    private func selectSyntheticText(_ view: NSTextView) throws -> NSRange {
        let range = (view.string as NSString).range(of: "selected")
        XCTAssertNotEqual(range.location, NSNotFound, "actual native body must contain the synthetic selection")
        guard range.location != NSNotFound else { throw NSError(domain: "NativeAppearanceFixture", code: 1) }
        view.setSelectedRange(range)
        return range
    }

    func testRepeatedActualMenusHaveOneAppearanceGroupAndPreserveNativeCopySelectionAndPreferences() throws {
        try withDefaults { defaults, suite in
            for renderer in Renderer.allCases {
                var settingsCalls = 0
                let fixture = Fixture(renderer: renderer, defaults: defaults, callback: { settingsCalls += 1 })
                defer { fixture.close() }
                let view = try fixture.textView()
                let selection = try selectSyntheticText(view)
                let before = Array(view.string.utf8)
                let prefs = (defaults.persistentDomain(forName: suite) ?? [:]) as NSDictionary
                var identities = Set<ObjectIdentifier>()
                var retainedMenus: [NSMenu] = []
                var reused = 0
                for _ in 0..<3 {
                    let current = try menu(view)
                    // Retain each object so allocator address reuse cannot
                    // masquerade as AppKit returning the same native menu.
                    retainedMenus.append(current)
                    if !identities.insert(ObjectIdentifier(current)).inserted { reused += 1 }
                    XCTAssertEqual(current.items.filter { $0.title == "Appearance (All Chats)" && $0.submenu != nil }.count, 1)
                    XCTAssertEqual(current.items.filter { $0.identifier?.rawValue == ChatAppearanceMenu.Action.openSettings.menuIdentifier }.count, 1)
                    let ids = allItems(current).compactMap { $0.identifier?.rawValue }.filter { $0.hasPrefix("chat.appearance.") }
                    XCTAssertFalse(ids.isEmpty)
                    XCTAssertEqual(Set(ids).count, ids.count, "repeated construction cannot duplicate semantic operations")
                    XCTAssertTrue(current.items.contains { $0.action == #selector(NSText.copy(_:)) })
                    XCTAssertEqual(view.selectedRange(), selection)
                    XCTAssertEqual(Array(view.string.utf8), before)
                }
                withExtendedLifetime(retainedMenus) {}
                XCTAssertEqual(settingsCalls, 0)
                XCTAssertEqual((defaults.persistentDomain(forName: suite) ?? [:]) as NSDictionary, prefs)
                XCTAssertFalse(fixture.window.isKeyWindow || fixture.window.isMainWindow)
                print("native_appearance_repeat renderer=\(renderer.rawValue) requests=3 reused_menu_instances=\(reused) reuse_cleanup_claim=\(reused > 0 ? "observed" : "unverified")")
            }
        }
    }

    func testMissingSettingsCallbackDisablesNativeActionAndEnabledOppositeDispatchesOnce() throws {
        try withDefaults { defaults, suite in
            for renderer in Renderer.allCases {
                let fixture = Fixture(renderer: renderer, defaults: defaults, callback: nil)
                defer { fixture.close() }
                let view = try fixture.textView()
                _ = try selectSyntheticText(view)
                let missing = try settingsItem(in: menu(view))
                XCTAssertFalse(missing.isEnabled)
                XCTAssertFalse(missing.toolTip?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ?? true,
                               "disabled native settings route must explain why")
                XCTAssertNil(missing.action)
                let prefs = (defaults.persistentDomain(forName: suite) ?? [:]) as NSDictionary
                XCTAssertFalse(ChatAppearanceMenu.perform(.openSettings, in: defaults))
                XCTAssertEqual((defaults.persistentDomain(forName: suite) ?? [:]) as NSDictionary, prefs)
                var calls = 0
                fixture.replaceCallback { calls += 1 }
                XCTAssertTrue(try fixture.textView() === view)
                let enabled = try settingsItem(in: menu(view))
                XCTAssertTrue(enabled.isEnabled)
                try invoke(enabled)
                XCTAssertEqual(calls, 1, "supplied route is the discriminating enabled opposite")
            }
        }
    }

    func testRealEnvironmentReplacementWithUnchangedRenderKeyRoutesRetainedMenuToLatestCallback() throws {
        try withDefaults { defaults, _ in
            for renderer in Renderer.allCases {
                var first = 0, second = 0
                let fixture = Fixture(renderer: renderer, defaults: defaults, callback: { first += 1 })
                defer { fixture.close() }
                let view = try fixture.textView()
                _ = try selectSyntheticText(view)
                let before = Array(view.string.utf8)
                let key = try fixture.coordinatorKey()
                let retained = try settingsItem(in: menu(view))
                try invoke(retained)
                XCTAssertEqual(first, 1)
                fixture.replaceCallback { second += 1 }
                XCTAssertTrue(try fixture.textView() === view)
                XCTAssertEqual(try fixture.coordinatorKey(), key)
                XCTAssertEqual(Array(view.string.utf8), before)
                #if DEBUG
                if renderer == .document {
                    let coordinator = try XCTUnwrap(view.delegate as? TranscriptDocView.Coordinator)
                    XCTAssertTrue(coordinator.historyNativeWriteForTesting.contains("phase=equalKeyReturn "),
                                  "existing production witness must prove the equal-key branch was delivered")
                }
                #endif
                try invoke(retained)
                XCTAssertEqual(first, 1)
                XCTAssertEqual(second, 1, "already-built item reads the current native route")
                try invoke(settingsItem(in: menu(view)))
                XCTAssertEqual(second, 2)
            }
        }
    }

    func testClearingEnvironmentCallbackDisablesReopenedMenuAndRetainedEnabledItemCannotDispatch() throws {
        try withDefaults { defaults, _ in
            for renderer in Renderer.allCases {
                var calls = 0
                let fixture = Fixture(renderer: renderer, defaults: defaults, callback: { calls += 1 })
                defer { fixture.close() }
                let view = try fixture.textView()
                _ = try selectSyntheticText(view)
                let retained = try settingsItem(in: menu(view))
                XCTAssertTrue(retained.isEnabled)
                fixture.replaceCallback(nil)
                XCTAssertTrue(try fixture.textView() === view)
                XCTAssertNil(view.onOpenChatAppearanceSettings)
                let reopened = try settingsItem(in: menu(view))
                XCTAssertFalse(reopened.isEnabled)
                XCTAssertNil(reopened.action)
                try invoke(retained)
                XCTAssertEqual(calls, 0, "retained menu must not call a route removed by the real owner update")
            }
        }
    }

    func testActualDismantleClearsSettingsRouteWhileOldNativeMenuAndViewRemainAlive() throws {
        try withDefaults { defaults, _ in
            for renderer in Renderer.allCases {
                var calls = 0
                let fixture = Fixture(renderer: renderer, defaults: defaults, callback: { calls += 1 })
                defer { fixture.close() }
                let view = try fixture.textView()
                _ = try selectSyntheticText(view)
                let retained = try settingsItem(in: menu(view))
                try fixture.dismantle()
                XCTAssertNotNil(view.window, "the callback clear must guard a retained mounted native view")
                XCTAssertNil(view.onOpenChatAppearanceSettings)
                try invoke(retained)
                XCTAssertEqual(calls, 0)
                XCTAssertFalse(try settingsItem(in: menu(view)).isEnabled)
            }
        }
    }

    func testAppKitNativeWhitespaceHitTargetConstructsAppearanceWithoutPostingInput() throws {
        try withDefaults { defaults, _ in
            var calls = 0
            let fixture = Fixture(renderer: .appKit, defaults: defaults, callback: { calls += 1 })
            defer { fixture.close() }
            let view = try fixture.textView()
            view.setSelectedRange(NSRange(location: 0, length: 0))
            let selection = view.selectedRange(), before = Array(view.string.utf8)
            let layout = try XCTUnwrap(view.layoutManager), container = try XCTUnwrap(view.textContainer)
            layout.ensureLayout(for: container)
            let visible = view.visibleRect
            XCTAssertGreaterThan(visible.width, 4)
            XCTAssertGreaterThan(visible.height, 4)
            XCTAssertGreaterThan(view.textContainerOrigin.x, visible.minX + 2,
                                 "INSTRUMENT_INVALID: fixture has no visible native left padding")
            let used = layout.usedRect(for: container)
            let point = NSPoint(x: (visible.minX + view.textContainerOrigin.x) / 2,
                y: min(visible.maxY - 1, max(visible.minY + 1, view.textContainerOrigin.y + used.midY)))
            XCTAssertTrue(visible.contains(point), "candidate must be inside actual visible native bounds")
            let textPoint = NSPoint(x: point.x - view.textContainerOrigin.x, y: point.y - view.textContainerOrigin.y)
            XCTAssertLessThan(layout.numberOfGlyphs, 1024, "glyph witness is bounded to the small synthetic document")
            var intersectsGlyph = false
            for index in 0..<min(layout.numberOfGlyphs, 1024) {
                if layout.boundingRect(forGlyphRange: NSRange(location: index, length: 1), in: container)
                    .insetBy(dx: -0.5, dy: -0.5).contains(textPoint) { intersectsGlyph = true }
            }
            XCTAssertFalse(intersectsGlyph, "candidate must be native whitespace, not text/code/link glyphs")
            let root = try XCTUnwrap(fixture.window.contentView)
            let windowPoint = view.convert(point, to: nil)
            let parentPoint = root.superview?.convert(windowPoint, from: nil) ?? root.convert(windowPoint, from: nil)
            XCTAssertTrue(root.hitTest(parentPoint) === view,
                          "INSTRUMENT_INVALID: actual assembled root must hit this native text view at the blank point")
            let current = try menu(view, at: point)
            XCTAssertEqual(current.items.filter { $0.title == "Appearance (All Chats)" && $0.submenu != nil }.count, 1)
            // The geometry-matched vanilla control selects this nearby word
            // from the same empty initial selection at the native padding point.
            // Preserve AppKit behavior rather than requiring menu construction
            // to keep a selection AppKit itself changes.
            XCTAssertEqual(selection, NSRange(location: 0, length: 0))
            let nativeExpected = (view.string as NSString).range(of: "synthetic")
            XCTAssertNotEqual(nativeExpected.location, NSNotFound)
            XCTAssertEqual(view.selectedRange(), nativeExpected)
            XCTAssertTrue(current.items.contains { $0.action == #selector(NSText.copy(_:)) },
                          "native Copy must remain available on the whitespace target")
            XCTAssertEqual(Array(view.string.utf8), before)
            XCTAssertEqual(calls, 0)
            XCTAssertFalse(fixture.window.isKeyWindow || fixture.window.isMainWindow)
        }
    }
}
