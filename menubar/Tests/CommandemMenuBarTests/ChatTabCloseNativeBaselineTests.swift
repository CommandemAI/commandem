import AppKit
import XCTest
@testable import CommandemMenuBar

/// Existing-API bootstrap. One expected semantic RED plus two healthy
/// opposites; no new factory cases/arguments are required to compile baseline.
@MainActor
final class ChatTabCloseNativeBaselineTests: XCTestCase {
    private enum Invalid: Error { case fixture }
    private func need(_ value: Bool, _ reason: String) throws {
        guard value else { XCTFail("INSTRUMENT_INVALID: " + reason); throw Invalid.fixture }
    }
    private func event() throws -> NSEvent {
        try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown, location: .zero,
            modifierFlags: [], timestamp: 0, windowNumber: 0, context: nil,
            eventNumber: 0, clickCount: 1, pressure: 1))
    }
    private func apply(_ bar: ChatTabBarView, closable: Bool,
                       close: @escaping (Int) -> Void,
                       left: (() -> Void)? = nil) {
        _ = NSApplication.shared
        let items = [0, 17].map { ChatTabStrip.Item(id: $0, title: "Same fixture label", agent: "claude", busy: false) }
        bar.apply(items: items, selected: 0, paneKey: "fixture-pane", accent: .systemPurple,
            style: .glass, dark: true, canStartDrag: false, onSelect: { _ in }, onClose: close,
            closable: { _ in closable }, onMove: nil, onMoveToOtherPane: nil,
            moveAction: { _, offset in offset == -1 ? left : nil })
    }

    func testCanonicalCloseButtonControlPrecedesMissingNativeCloseRow() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let bar = ChatTabBarView()
        var closed: [Int] = []
        apply(bar, closable: true, close: { closed.append($0) })
        let chip = try XCTUnwrap(bar.chipView(for: 17))
        let buttons = chip.subviews.compactMap { $0 as? NSButton }
        try need(buttons.count == 1, "actual chip close button must exist uniquely")
        let button = try XCTUnwrap(buttons.first)
        try need((button.target as? ChatTabChipView) === chip
                 && button.action.map(NSStringFromSelector) == "closeTapped", "canonical close target/action")
        button.performClick(nil)
        try need(closed == [17], "healthy existing button must dispatch exact tab17 before missing-row lookup")
        try need(bar.selectedID == 0 && bar.items.map(\.id) == [0, 17], "fixture callback must not mutate/select tab data")
        closed = []
        let menu = chip.menu(for: try event())
        // Expected baseline semantic RED occurs only AFTER all healthy guards.
        let close = try XCTUnwrap(menu?.items.first { $0.title == "Close" },
                                 "approved conditional Close missing from real tab menu")
        try need(closed.isEmpty, "menu construction must not close")
        let target = try XCTUnwrap(close.target as? NSObject)
        let selector = try XCTUnwrap(close.action)
        _ = target.perform(selector, with: close)
        XCTAssertEqual(closed, [17])
        if let menu { chip.menuDidClose(menu) }
    }

    func testUnclosableOppositeHasNoCloseButtonMenuOrAXAndNoDispatch() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let bar = ChatTabBarView()
        var closed: [Int] = []
        apply(bar, closable: false, close: { closed.append($0) })
        let chip = try XCTUnwrap(bar.chipView(for: 17))
        try need(chip.subviews.compactMap { $0 as? NSButton }.isEmpty, "owner restriction must remove close button")
        XCTAssertNil(chip.menu(for: try event()))
        XCTAssertNil(chip.accessibilityCustomActions())
        XCTAssertTrue(closed.isEmpty)
    }

    func testExistingMoveSelectorTargetAndDispatchRemainHealthy() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let bar = ChatTabBarView()
        var moved = 0, closed: [Int] = []
        apply(bar, closable: true, close: { closed.append($0) }, left: { moved += 1 })
        let chip = try XCTUnwrap(bar.chipView(for: 17))
        let menu = try XCTUnwrap(chip.menu(for: event()))
        let move = try XCTUnwrap(menu.items.first { $0.title == "Move Left" })
        try need((move.target as? ChatTabChipView) === chip
                 && move.action.map(NSStringFromSelector) == "moveLeftTapped", "legacy move selector/target")
        try need(menu.autoenablesItems && menu.delegate === chip, "legacy native validation/delegate")
        try need(moved == 0 && closed.isEmpty, "construction must be inert")
        let selector = try XCTUnwrap(move.action)
        _ = chip.perform(selector, with: move)
        XCTAssertEqual(moved, 1)
        XCTAssertTrue(closed.isEmpty)
        chip.menuDidClose(menu)
    }
}
