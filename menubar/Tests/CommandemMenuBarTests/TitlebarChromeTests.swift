import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Owner report 2026-11-13: hard seam between the title-bar strip and the sidebar/pane below it.
@MainActor
final class TitlebarChromeTests: XCTestCase {
    func testUnifyMakesTheTitleBarTransparentWithoutASeparatorAndIsRepeatable() {
        let w = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 400, height: 300),
                         styleMask: [.titled, .closable, .resizable, .fullSizeContentView],
                         backing: .buffered, defer: true)
        w.isReleasedWhenClosed = false
        w.titlebarAppearsTransparent = false
        w.titlebarSeparatorStyle = .line
        TitlebarChrome.unify(w)
        XCTAssertTrue(w.titlebarAppearsTransparent, "the system title-bar tone would be a third background")
        XCTAssertEqual(w.titlebarSeparatorStyle, .none, "no hard line between the strip and the panes")
        // A toolbar reset restores the system paint; the next update must undo it again.
        w.titlebarAppearsTransparent = false
        w.titlebarSeparatorStyle = .automatic
        TitlebarChrome.unify(w)
        XCTAssertTrue(w.titlebarAppearsTransparent)
        XCTAssertEqual(w.titlebarSeparatorStyle, .none)
    }

    // MARK: pixels of the real chrome modifiers in a real titled window

    private struct Rendered { var rep: NSBitmapImageRep; var band: Int; var real: Bool }

    private func render(_ view: ChromeSeamHost, dark: Bool) -> Rendered {
        let size = NSSize(width: 520, height: 160)
        let win = NSWindow(contentRect: NSRect(origin: .zero, size: size),
                           styleMask: [.titled, .closable, .fullSizeContentView], backing: .buffered, defer: false)
        win.isReleasedWhenClosed = false
        win.titlebarAppearsTransparent = true
        win.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        var v = view
        let host0 = NSHostingView(rootView: v)
        win.contentView = host0
        host0.layoutSubtreeIfNeeded()
        let real = host0.safeAreaInsets.top > 0
        // A window that never ordered front may report no title-bar inset; then the same rows get an
        // emulated band so the layers still meet the same way. Reported in the test output.
        v.emulatedBand = real ? nil : 28
        let host = NSHostingView(rootView: v.environment(\.colorScheme, dark ? .dark : .light))
        host.appearance = win.appearance
        win.contentView = host
        host.frame = NSRect(origin: .zero, size: size)
        host.layoutSubtreeIfNeeded()
        RunLoop.current.run(until: Date().addingTimeInterval(0.2))
        let band = Int(real ? host.safeAreaInsets.top : 28)
        let rep = host.bitmapImageRepForCachingDisplay(in: host.bounds)!
        host.cacheDisplay(in: host.bounds, to: rep)
        if let dir = ProcessInfo.processInfo.environment["COMMANDEM_CHROME_PNG_DIR"] {
            let name = "seam-\("x")-\(view.cover ? "cover" : "nocover")-\(dark ? "dark" : "light").png"
            try? rep.representation(using: .png, properties: [:])?.write(to: URL(fileURLWithPath: dir).appendingPathComponent(name))
        }
        win.contentView = nil
        return Rendered(rep: rep, band: band, real: real)
    }

    private func px(_ r: Rendered, _ x: Int, _ y: Int) -> [Int] {
        let c = r.rep.colorAt(x: x, y: y)?.usingColorSpace(.sRGB) ?? .clear
        return [Int(c.redComponent * 255), Int(c.greenComponent * 255), Int(c.blueComponent * 255)]
    }
    private func dist(_ a: [Int], _ b: [Int]) -> Int { zip(a, b).map { abs($0 - $1) }.max() ?? 0 }

    func testPaneCoversContentScrolledUnderTheStrip() {
        for dark in [true, false] {
            let covered = render(ChromeSeamHost(cover: true), dark: dark)
            let bare = render(ChromeSeamHost(cover: false), dark: dark)
            let c = px(covered, 400, 3), b = px(bare, 400, 3)
            func orange(_ p: [Int]) -> Bool { p[0] > 200 && p[2] < 120 }
            print("titlebar cover dark=\(dark) covered=\(c) bare=\(b) real=\(covered.real)")
            XCTAssertFalse(orange(c), "scrolled content shows through the strip (dark \(dark))")
            XCTAssertTrue(orange(b), "without the cover the content must show, or this test proves nothing (dark \(dark))")
        }
    }
}
