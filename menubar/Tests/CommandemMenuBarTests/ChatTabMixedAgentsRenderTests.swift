import AppKit
import XCTest
@testable import CommandemMenuBar

/// A tab bar with mixed agents rendered fully offscreen: the view is hosted in a
/// borderless NSWindow that is never ordered front, so nothing can appear on the
/// desktop or take focus. Set COMMANDEM_TAB_FAMILY_RENDER_DIR to keep the PNG.
@MainActor
final class ChatTabMixedAgentsRenderTests: XCTestCase {
    private final class Background: NSView {
        override var isOpaque: Bool { true }
        override func draw(_ rect: NSRect) { NSColor.windowBackgroundColor.setFill(); rect.fill() }
    }

    func testMixedAgentTabBarShowsEveryAgentsFamily() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        let rows: [(String, String)] = [("claude", "claude-opus-5-5"), ("codex", "gpt-5.6-sol"),
                                        ("gemini", "gemini-3-pro"), ("antigravity", "claude-sonnet-4-6"),
                                        ("grok", "grok-code-fast-1"), ("acp:opencode", "anthropic/claude-sonnet-4-5"),
                                        ("local", "qwen3-coder:30b")]
        let items = ChatTabStrip.items(ids: Array(rows.indices), agent: { rows[$0].0 }, busy: { _ in false },
                                       modelLabel: { rows[$0].1 }, name: { _ in .automatic })
        XCTAssertEqual(items.map(\.displayTitle), ["Claude Opus", "Codex Sol", "Gemini Pro", "Antigravity Sonnet",
                                                  "Grok Code", "OpenCode Sonnet", "Qwen Coder"])
        for dark in [true, false] {
            let background = Background(frame: NSRect(x: 0, y: 0, width: 1500, height: 56))
            let window = NSWindow(contentRect: background.frame, styleMask: [.borderless], backing: .buffered, defer: false)
            window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
            window.contentView = background
            defer { window.contentView = nil }
            let bar = ChatTabBarView(frame: NSRect(x: 8, y: 12, width: 1484, height: 32))
            background.addSubview(bar)
            bar.apply(items: items, selected: 1, paneKey: "Mixed agents", accent: .systemBlue,
                style: .underline, dark: dark, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
                closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
            background.layoutSubtreeIfNeeded()
            let image = try XCTUnwrap(background.bitmapImageRepForCachingDisplay(in: background.bounds))
            window.effectiveAppearance.performAsCurrentDrawingAppearance { background.cacheDisplay(in: background.bounds, to: image) }
            XCTAssertGreaterThanOrEqual(WindowSelfCapture.opaqueSampleFraction(image), 0.95)
            XCTAssertFalse(window.isVisible, "the render window must never be shown")
            for item in items {
                XCTAssertEqual(try XCTUnwrap(bar.chipView(for: item.id)).item.displayTitle, item.displayTitle)
            }
            if let path = ProcessInfo.processInfo.environment["COMMANDEM_TAB_FAMILY_RENDER_DIR"] {
                let file = URL(fileURLWithPath: path).appendingPathComponent("tabs-mixed-agents" + (dark ? "-dark.png" : "-light.png"))
                try XCTUnwrap(image.representation(using: .png, properties: [:])).write(to: file)
            }
        }
    }
}
