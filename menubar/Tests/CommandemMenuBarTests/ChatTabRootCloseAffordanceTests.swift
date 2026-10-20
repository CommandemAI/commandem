import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatTabRootCloseAffordanceTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    private final class Driver: ObservableObject {
        @Published var tabs = ChatTabState().adding().state
        var closed: [Int] = []
    }

    private struct Fixture: View {
        @ObservedObject var driver: Driver
        var body: some View {
            ChatTabStrip(items: driver.tabs.ids.map { id in
                .init(id: id, title: id == 0 ? "Root fixture" : "Sibling fixture",
                      agent: "claude", busy: false)
            }, selected: driver.tabs.selected, onSelect: { _ in }, onClose: { id in
                driver.closed.append(id)
                driver.tabs = driver.tabs.closing(id)
            }, onAdd: {})
        }
    }

    func testRootCloseButtonDeliversItsOwnIdentityAndKeepsTheSibling() throws {
        _ = NSApplication.shared
        let driver = Driver()
        let before = driver.tabs
        let window = OffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 600, height: 70),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.animationBehavior = .none
        let host = NSHostingView(rootView: Fixture(driver: driver))
        host.frame = NSRect(x: 0, y: 0, width: 600, height: 70)
        window.contentView = host
        // Remain ordered out: no key window, focus change or posted events.
        window.orderOut(nil)
        defer { window.contentView = nil; window.close() }
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.1))
        host.layoutSubtreeIfNeeded()
        XCTAssertFalse(window.isVisible)
        XCTAssertFalse(window.canBecomeKey)
        XCTAssertFalse(window.canBecomeMain)
        XCTAssertEqual(window.frame.origin, NSPoint(x: -10000, y: -10000))

        var stack: [NSView] = [host]
        var targets: [NSButton] = []
        while let view = stack.popLast() {
            if let button = view as? NSButton, button.toolTip == "Close Root fixture" {
                targets.append(button)
            }
            stack.append(contentsOf: view.subviews)
        }
        XCTAssertEqual(targets.count, 1, "the real root chip must expose its own close button")
        let button = try XCTUnwrap(targets.first)
        button.performClick(nil)
        host.layoutSubtreeIfNeeded()
        XCTAssertEqual(driver.closed, [0], "AppKit's production close target must deliver the root identity")
        XCTAssertEqual(driver.tabs.ids, [1])
        XCTAssertEqual(driver.tabs.selected, before.selected)
        XCTAssertEqual(driver.tabs.home(of: 1, pane: "fixture"), before.home(of: 1, pane: "fixture"))
        XCTAssertFalse(window.isVisible)
    }
}
