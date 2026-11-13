import AppKit
import QuartzCore
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor final class ComposerDefaultCopyTests: XCTestCase {
    private func labelInk(_ image: NSBitmapImageRep, button: NSButton, host: NSView, dark: Bool) -> Int {
        let rect = button.convert(button.bounds, to: host)
        let scale = CGFloat(image.pixelsWide) / host.bounds.width
        let top = host.isFlipped ? rect.minY : host.bounds.height - rect.maxY
        let left = max(0, Int(rect.minX * scale)), right = min(image.pixelsWide, Int(rect.maxX * scale))
        let start = max(0, Int(top * scale)), end = min(image.pixelsHigh, Int((top + rect.height) * scale))
        guard left < right, start < end else { return 0 }
        var ink = 0
        for y in stride(from: start, to: end, by: 2) { for x in stride(from: left, to: right, by: 2) {
            guard let c = image.colorAt(x: x, y: y)?.usingColorSpace(.sRGB), c.alphaComponent > 0.7 else { continue }
            let value = (c.redComponent + c.greenComponent + c.blueComponent) / 3
            if dark ? value > 0.7 : value < 0.3 { ink += 1 }
        } }
        return ink
    }

    private func buttons(_ view: NSView) -> [NSButton] {
        (view as? NSButton).map { [$0] } ?? view.subviews.flatMap(buttons)
    }
    func testDefaultModelAndDefaultReasoningNameDifferentSettings() {
        for agent in ["claude", "codex"] {
            XCTAssertEqual(ComposerProviderPill.visibleLabel(agent: agent, model: "Default", effort: "default", compact: false),
                           ChatAgentPrefs.label(agent) + " Default model · Default reasoning")
        }
        XCTAssertEqual(ComposerProviderPill.visibleLabel(agent: "gemini", model: "Default", effort: "default", compact: false),
                       "Gemini Default model", "A provider without an effort choice must not imply one")
        XCTAssertEqual(ComposerProviderPill.visibleLabel(agent: "codex", model: "Default", effort: "default", compact: false, showReasoning: false),
                       "Codex Default model")
    }

    func testDefaultComposerPillSnapshotsInBothThemes() async throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        let fixtureTheme = try XCTUnwrap(ThemeStore.verificationOverride)
        let previousAppearance = NSApplication.shared.appearance
        defer { NSApplication.shared.appearance = previousAppearance }
        for dark in [false, true] {
            let background = dark ? "#111111" : "#ffffff"
            let foreground = dark ? "#eeeeee" : "#222222"
            ThemeStore.verificationOverride = LoadedTheme(name: "composer fixture", appearance: dark ? "dark" : "light",
                background: background, foreground: foreground, accent: fixtureTheme.accent,
                editorBackground: background, editorForeground: foreground,
                terminalBackground: background, terminalForeground: foreground,
                ansi: fixtureTheme.ansi, status: fixtureTheme.status, syntax: fixtureTheme.syntax, surfaces: nil, chrome: nil)
            // Match the real app's fixed startup appearance before creating
            // native controls. A window-only override arrives too late.
            NSApplication.shared.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
            let content = VStack(alignment: .leading, spacing: 14) {
                ForEach(["claude", "codex", "gemini"], id: \.self) { agent in
                    ComposerProviderPill(agent: .constant(agent), model: .constant("default"), effort: .constant("default"))
                }
            }.padding(16).frame(width: 520, height: 180, alignment: .topLeading)
                .background(Color(nsColor: .windowBackgroundColor))
                .environment(\.colorScheme, dark ? .dark : .light)
                .defaultAppStorage(TestPrefsOverride.defaults)
            let host = NSHostingView(rootView: content)
            host.frame = NSRect(x: 0, y: 0, width: 520, height: 180)
            let window = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
            window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
            window.contentView = host
            defer { window.contentView = nil }
            var painted: NSBitmapImageRep?
            for attempt in 0..<10 {
                host.layoutSubtreeIfNeeded()
                host.displayIfNeeded()
                CATransaction.flush()
                let probe = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
                window.effectiveAppearance.performAsCurrentDrawingAppearance { host.cacheDisplay(in: host.bounds, to: probe) }
                let labels = buttons(host).filter { $0.target is DeferredMenu.Coordinator && $0.title.contains("Default model") }
                if labels.count == 3 && labels.allSatisfy({ labelInk(probe, button: $0, host: host, dark: dark) > 10 }) {
                    print("composer_default_paint_ready theme=\(dark ? "dark" : "light") attempt=\(attempt)")
                    painted = probe
                    break
                }
                try await Task.sleep(nanoseconds: 20_000_000)
            }
            let image = try XCTUnwrap(painted, "All three native labels must actually paint within the finite fixture bound")
            XCTAssertGreaterThanOrEqual(WindowSelfCapture.opaqueSampleFraction(image), 0.95)
            let labels = buttons(host).filter { $0.target is DeferredMenu.Coordinator && $0.title.contains("Default model") }
            XCTAssertEqual(labels.count, 3)
            for button in labels {
                XCTAssertGreaterThan(labelInk(image, button: button, host: host, dark: dark), 10,
                                     "The actual native caption must paint, not just its capsule background: \(button.title)")
            }
            if let output = ProcessInfo.processInfo.environment["COMMANDEM_POST_TALK_RENDER_DIR"] {
                let file = URL(fileURLWithPath: output).appendingPathComponent("composer-defaults-" + (dark ? "dark.png" : "light.png"))
                try XCTUnwrap(image.representation(using: .png, properties: [:])).write(to: file)
            }
        }
    }
}
