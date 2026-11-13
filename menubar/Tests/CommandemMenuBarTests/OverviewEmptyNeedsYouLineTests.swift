import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor final class OverviewEmptyNeedsYouLineTests: XCTestCase {
    private final class Background: NSView {
        override var isOpaque: Bool { true }
        override func draw(_ rect: NSRect) { NSColor.windowBackgroundColor.setFill(); rect.fill() }
    }
    func testEmptyLineFitsMinimumPaneWidthAndRendersInBothThemes() throws {
        _ = NSApplication.shared
        for width: CGFloat in [200, 600] { for dark in [false, true] {
            // The ordinary split detail allows 200 points; Overview owns
            // 16-point page padding on each edge.
            let host = NSHostingView(rootView: OverviewEmptyNeedsYouLine().frame(width: width - 32, alignment: .leading))
            let height = host.fittingSize.height
            XCTAssertLessThanOrEqual(height, 20, "The all-clear line must not wrap at the actual minimum pane width")
            let background = Background(frame: NSRect(x: 0, y: 0, width: width, height: max(height + 24, 48)))
            let window = NSWindow(contentRect: background.frame, styleMask: [.borderless], backing: .buffered, defer: false)
            window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
            window.contentView = background
            defer { window.contentView = nil }
            func draw() throws -> NSBitmapImageRep {
                let bitmap = try XCTUnwrap(background.bitmapImageRepForCachingDisplay(in: background.bounds))
                window.effectiveAppearance.performAsCurrentDrawingAppearance { background.cacheDisplay(in: background.bounds, to: bitmap) }
                return bitmap
            }
            let flat = try draw()
            let flatBytes = Data(bytes: try XCTUnwrap(flat.bitmapData), count: flat.bytesPerRow * flat.pixelsHigh)
            host.frame = NSRect(x: 16, y: 12, width: width - 32, height: height)
            background.addSubview(host)
            background.layoutSubtreeIfNeeded()
            let bitmap = try draw()
            let bytes = Data(bytes: try XCTUnwrap(bitmap.bitmapData), count: bitmap.bytesPerRow * bitmap.pixelsHigh)
            XCTAssertNotEqual(bytes, flatBytes, "The real label must paint, not only report a small fitting height")
            XCTAssertGreaterThanOrEqual(WindowSelfCapture.opaqueSampleFraction(bitmap), 0.95)
            if let path = ProcessInfo.processInfo.environment["COMMANDEM_POST_TALK_RENDER_DIR"] {
                let file = URL(fileURLWithPath: path).appendingPathComponent("overview-empty-" + String(Int(width)) + (dark ? "-dark.png" : "-light.png"))
                try XCTUnwrap(bitmap.representation(using: .png, properties: [:])).write(to: file)
            }
        } }
    }
}
