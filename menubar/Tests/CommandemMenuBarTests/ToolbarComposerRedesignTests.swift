import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ToolbarComposerRedesignTests: XCTestCase {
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

    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }

    func testMountedProjectControlsHaveSymmetricVerticalRoom() throws {
        // ISOLATION: these theme/layout keys have no injectable `defaults`
        // parameter -- routed through TestPrefsOverride into an isolated
        // suite instead of racing other `swift test` processes on the
        // real, shared UserDefaults.standard domain.
        let suiteName = "commandem-toolbar-composer-redesign-test-\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suiteName)
        }
        defaults.set("dark", forKey: ThemePrefs.modeKey)
        for style in ["glass", "underline"] {
            defaults.set(style, forKey: ThemePrefs.toolbarStyleKey)
            let host = NSHostingView(rootView: Bars(chat: CommandemChat()).defaultAppStorage(defaults))
            let window = NSWindow(contentRect: NSRect(x: 80, y: 80, width: 980, height: 180),
                                  styleMask: [.titled], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.appearance = NSAppearance(named: .darkAqua)
            window.contentView = host
            window.orderFrontRegardless()
            defer { window.orderOut(nil); window.close() }
            RunLoop.current.run(until: Date().addingTimeInterval(0.3))
            host.layoutSubtreeIfNeeded(); host.displayIfNeeded()
            let project = try XCTUnwrap(descendants(host).compactMap { $0 as? ProjectGroupChipBarView }.first)
            let chat = try XCTUnwrap(descendants(host).compactMap { $0 as? ChatTabBarView }.first)
            let chips = project.arrangedSubviews.compactMap { $0 as? ProjectGroupChipView }
            XCTAssertFalse(chips.isEmpty, "actual project controls must be mounted")
            let inset: CGFloat = style == "glass" ? 3 : 0
            for chip in chips {
                let rect = project.convert(chip.bounds, from: chip)
                print("chrome_geometry style=\(style) bar=\(project.bounds) fitting=\(project.fittingSize) chip=\(rect)")
                XCTAssertEqual(rect.height, 28, accuracy: 0.5)
                XCTAssertGreaterThanOrEqual(project.bounds.height + 0.5, rect.height + 2 * inset,
                    "strip allocation must include both insets around its actual controls")
                XCTAssertEqual(rect.midY, project.bounds.midY, accuracy: 0.5)
                XCTAssertGreaterThanOrEqual(rect.minY, inset - 0.5)
                XCTAssertGreaterThanOrEqual(project.bounds.maxY - rect.maxY, inset - 0.5)
                // CHANGED 2026-11-05: icon and label now sit in the chip's inner stack.
                for child in descendants(chip) where child is NSImageView || child is NSTextField {
                    let childRect = chip.convert(child.bounds, from: child)
                    let aligned = child.alignmentRect(forFrame: child.frame)
                    print("chrome_child style=\(style) type=\(type(of: child)) frame=\(childRect) alignment=\(aligned) insets=\(child.alignmentRectInsets)")
                    XCTAssertEqual(aligned.midY, chip.bounds.midY, accuracy: 0.5)
                }
            }
            XCTAssertEqual(chat.bounds.height, style == "glass" ? 34 : 28, accuracy: 0.5)
            let chatChip = try XCTUnwrap(chat.chipView(for: 0))
            let chatRect = chat.convert(chatChip.bounds, from: chatChip)
            print("chrome_chat_control style=\(style) bar=\(chat.bounds) chip=\(chatRect)")
            XCTAssertEqual(chatRect.height, 28, accuracy: 0.5,
                           "both toolbars use the same control height")
            XCTAssertEqual(chatRect.midY, chat.bounds.midY, accuracy: 0.5)
            if let path = ProcessInfo.processInfo.environment["COMMANDEM_CHROME_REDESIGN_CAPTURE_DIR"] {
                let directory = URL(fileURLWithPath: path, isDirectory: true)
                try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
                let capture = try WindowSelfCapture.captureLatest(window: window,
                    supportDirectory: directory.appendingPathComponent(style))
                try FileManager.default.copyItem(at: capture.url,
                    to: directory.appendingPathComponent("default-dark-\(style).png"))
            }
        }
    }

    func testNeutralGlassBackingDoesNotFollowTheAccent() throws {
        let first = ToolbarGlassTrackView(), second = ToolbarGlassTrackView()
        first.update(accent: .systemRed, dark: true)
        second.update(accent: .systemBlue, dark: true)
        func backing(_ track: ToolbarGlassTrackView) throws -> CGColor {
            if #available(macOS 26, *) {
                let glass = try XCTUnwrap(track.subviews.compactMap { $0 as? NSGlassEffectView }.first)
                return try XCTUnwrap(glass.contentView?.layer?.backgroundColor)
            }
            let effect = try XCTUnwrap(track.subviews.compactMap { $0 as? NSVisualEffectView }.first)
            return try XCTUnwrap(effect.layer?.backgroundColor)
        }
        XCTAssertEqual(try backing(first), try backing(second),
                       "the track ground follows the theme; accent belongs to selected controls")
    }

    func testComposerHasAStableAccessibleName() throws {
        let host = NSHostingView(rootView: ComposerField(text: .constant(""),
            placeholder: "Write a message", isEnabled: true, onSend: {}))
        host.frame = NSRect(x: 0, y: 0, width: 500, height: 60)
        host.layoutSubtreeIfNeeded()
        let editor = try XCTUnwrap(descendants(host).compactMap { $0 as? ComposerTextView }.first)
        XCTAssertEqual(editor.accessibilityLabel(), "Message")
    }
}
