import XCTest
@testable import CommandemMenuBar

/// The tab strip's search button left the Tab order, so keyboard users reach search through a menu command
/// and its chord. Both must exist, and the chord must be unique among the default key bindings.
final class ChatTabMenuItemsTests: XCTestCase {
    func testSearchTabsHasAMenuCommandAndAUniqueChord() throws {
        let item = try XCTUnwrap(ChatTabMenuItems.all.first { $0.command == "chatTab:search" },
                                 "a File-menu command dispatches chatTab:search")
        XCTAssertEqual(item.title, "Search Chat Tabs\u{2026}")
        let action = try XCTUnwrap(KBCommandAction.all.first { $0.command == "chatTab:search" })
        let chord = try XCTUnwrap(action.defaultBinding, "search tabs has a default chord")
        XCTAssertEqual(chord, KeyBinding(key: "a", cmd: true, opt: true))
        let owners = KBCommandAction.all.filter { $0.defaultBinding == chord }
        XCTAssertEqual(owners.count, 1, "no other command action shares the default chord")
    }
}
