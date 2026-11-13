import AppKit
import XCTest
@testable import CommandemMenuBar

/// Owner report 2026-11-13: hard seam between the title-bar strip and the sidebar/pane below it.
@MainActor
final class TitlebarChromeTests: XCTestCase {
    func testUnifyMakesTheTitleBarTransparentWithoutASeparator() {
        let w = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 400, height: 300),
                         styleMask: [.titled, .closable, .resizable, .fullSizeContentView],
                         backing: .buffered, defer: true)
        w.titlebarAppearsTransparent = false
        w.titlebarSeparatorStyle = .line
        TitlebarChrome.unify(w)
        XCTAssertTrue(w.titlebarAppearsTransparent, "the system title-bar tone would be a third background")
        XCTAssertEqual(w.titlebarSeparatorStyle, .none, "no hard line between the strip and the panes")
        TitlebarChrome.unify(w)   // idempotent
        XCTAssertTrue(w.titlebarAppearsTransparent)
    }
}
