import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ComposerSessionVisibilityTests: XCTestCase {
    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    func testDefaultAndExplicitPicksKeepSessionIconForEveryProvider() throws {
        _ = NSApplication.shared
        for agent in ["claude", "codex", "gemini", "local", "antigravity", "grok"] {
            for pick in [SessionPick.auto, .fresh] {
                let chat = CommandemChat(), model = CommandemModel()
                defer { chat.stop() }
                let view = ComposerControlsCluster(chat: chat, model: model, mode: .constant("default"),
                    pick: .constant(pick), sessions: [], sessionLabel: "Auto", chatAgent: agent, compact: false)
                let host = NSHostingView(rootView: view.background(Color(nsColor: .windowBackgroundColor)))
                host.frame = NSRect(x: 0, y: 0, width: 200, height: 44)
                let window = OwnedWindow(contentRect: .init(x: -10000, y: -10000, width: 200, height: 44),
                    styleMask: [.borderless], backing: .buffered, defer: false)
                window.isReleasedWhenClosed = false; window.contentView = host
                defer { window.contentView = nil; window.close() }
                host.layoutSubtreeIfNeeded()
                let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
                host.cacheDisplay(in: host.bounds, to: bitmap)
                var queue: [NSView] = [host], buttons: [NSButton] = []
                while let v = queue.popLast() {
                    if let b = v as? NSButton { buttons.append(b) }
                    queue += v.subviews
                    guard queue.count + buttons.count < 1024 else { return XCTFail("owned hierarchy exceeded cap") }
                }
                XCTAssertEqual(buttons.filter { $0.accessibilityLabel()?.hasPrefix("Session:") == true }.count, 1,
                    "Session icon missing for \(agent) at \(pick)")
                XCTAssertFalse(window.isVisible); XCTAssertFalse(window.isKeyWindow)
                if agent == "codex", pick == .auto,
                   let dir = ProcessInfo.processInfo.environment["SESSION_ICON_RENDER_DIR"] {
                    let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
                    try png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("codex-default-session.png"))
                }
            }
        }
    }
}
