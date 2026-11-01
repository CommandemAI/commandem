import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Exercises the same SwiftUI-to-AppKit boundary on the original and fitted
/// implementations. The owner observed the add button clipped by five tabs.
@MainActor
final class ChatTabBarFitRegressionTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect { frameRect }
    }
    func testFiveTabsKeepTheAddButtonInsideTheHostedViewport() throws {
        _ = NSApplication.shared
        let items: [ChatTabStrip.Item] = [
            .init(id: 0, title: "Claude Opus 5.5", agent: "claude", busy: false),
            .init(id: 1, title: "Codex Sol", agent: "codex", busy: false),
            .init(id: 2, title: "Codex Sol", agent: "codex", busy: false),
            .init(id: 3, title: "Local qwen3-coder:30b", agent: "local", busy: false),
            .init(id: 4, title: "Antigravity Default", agent: "antigravity", busy: false)
        ]
        let root = ChatTabBarHost(items: items, selected: 0, paneKey: "fit-regression",
                                  onSelect: { _ in }, onClose: { _ in }, onAdd: {},
                                  closable: { _ in true }, onMove: nil,
                                  onMoveToOtherPane: nil, moveAction: { _, _ in nil })
            .frame(width: 320, height: 48)
        let host = NSHostingView(rootView: root)
        host.frame = NSRect(x: 0, y: 0, width: 320, height: 48)
        let window = OffscreenWindow(contentRect: host.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        XCTAssertLessThan(window.frame.maxX, 0)
        window.contentView = host
        window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        host.layoutSubtreeIfNeeded()
        RunLoop.current.run(until: Date().addingTimeInterval(0.05))
        host.layoutSubtreeIfNeeded()

        func descendants(_ view: NSView) -> [NSView] {
            [view] + view.subviews.flatMap(descendants)
        }
        XCTAssertEqual(Set(descendants(host).compactMap { ($0 as? ChatTabChipView)?.item.id }), Set(items.map(\.id)))
        let add = try XCTUnwrap(descendants(host).compactMap { $0 as? NSButton }
            .first { $0.toolTip == "New chat tab" })
        let rect = host.convert(add.bounds, from: add)
        XCTAssertGreaterThan(rect.width, 0, "The real add button must be mounted")
        XCTAssertTrue(host.bounds.contains(rect),
                      "The full add button \(rect) must fit the hosted viewport \(host.bounds)")
        var ancestor = add.superview
        while let view = ancestor, view !== host {
            if view is NSClipView {
                let clip = host.convert(view.bounds, from: view)
                XCTAssertTrue(clip.contains(rect), "An ancestor viewport \(clip) must not clip the add button \(rect)")
            }
            ancestor = view.superview
        }
    }
}
