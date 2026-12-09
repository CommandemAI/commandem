import AppKit
import XCTest
@testable import CommandemMenuBar

final class ChatHeaderMenuTests: XCTestCase {
    // MARK: header overflow menu (item 5)
    func testHeaderMenuKeepsEveryActionReachable() {
        let items = ChatHeaderMenu.items(browseAvailable: true, browsing: false,
                                         hasCheckScope: false, checksDisabled: false)
        XCTAssertEqual(items.map(\.id), ["browse", "checks", "raw"])
        XCTAssertEqual(items.last?.title, "Show raw stream")
        XCTAssertEqual(ChatHeaderMenu.items(browseAvailable: true, browsing: false, hasCheckScope: false,
                                            checksDisabled: false, rawShown: true).last?.title,
                       "Show formatted chat")
        XCTAssertTrue(items.allSatisfy(\.enabled))
        let scoped = ChatHeaderMenu.items(browseAvailable: false, browsing: false,
                                          hasCheckScope: true, checksDisabled: true)
        XCTAssertEqual(scoped.first { $0.id == "browse" }?.enabled, false)
        XCTAssertEqual(scoped.first { $0.id == "checks" }?.enabled, false)
        XCTAssertEqual(scoped.first { $0.id == "checks" }?.title, "Mission checks and Debrief…")
    }

    func testIdleSavedHistoryHeaderRendersNoInlineLinks() {
        let idle = ChatSavedHistoryHeaderState(browsing: false, available: true)
        XCTAssertFalse(idle.hasVisibleContent, "browse moved into the overflow menu")
        XCTAssertTrue(ChatSavedHistoryHeaderState(browsing: true).hasVisibleContent)
        var failing = ChatSavedHistoryHeaderState(browsing: false); failing.detail = "x"
        XCTAssertTrue(failing.hasVisibleContent)
    }
}
