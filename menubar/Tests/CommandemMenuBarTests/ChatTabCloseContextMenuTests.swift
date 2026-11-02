import AppKit
import XCTest
@testable import CommandemMenuBar

/// Candidate-only controls after bootstrap semantic RED/source freeze.
/// Inert callbacks prove target/admission wiring, not actual window alerts,
/// dirty-file flushing or last-tab fallback UI.
@MainActor
final class ChatTabCloseContextMenuTests: XCTestCase {
    private func event() throws -> NSEvent {
        try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown, location: .zero,
            modifierFlags: [], timestamp: 0, windowNumber: 0, context: nil,
            eventNumber: 0, clickCount: 1, pressure: 1))
    }
    private func apply(_ bar: ChatTabBarView, ids: [Int] = [0, 17], pane: String = "fixture-pane",
                       busy: Bool = false, close: @escaping (Int) -> Void,
                       closable: @escaping (ChatTabStrip.Item) -> Bool = { _ in true }) {
        _ = NSApplication.shared
        bar.apply(items: ids.map { .init(id: $0, title: "Same fixture label", agent: "claude", busy: busy) },
            selected: ids.first ?? -1, paneKey: pane, accent: .systemPurple, style: .glass,
            dark: true, canStartDrag: false, onSelect: { _ in }, onClose: close,
            closable: closable, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
    }
    private func closeItem(_ chip: ChatTabChipView) throws -> (NSMenu, NSMenuItem) {
        let menu = try XCTUnwrap(chip.menu(for: event()))
        let item = try XCTUnwrap(menu.items.first { $0.identifier?.rawValue == "chat.tab.context.close" })
        XCTAssertEqual(item.title, "Close")
        XCTAssertTrue(menu.autoenablesItems)
        XCTAssertTrue(menu.delegate === chip)
        return (menu, item)
    }
    private func invoke(_ item: NSMenuItem) throws {
        let target = try XCTUnwrap(item.target as? NSObject)
        let selector = try XCTUnwrap(item.action)
        XCTAssertTrue(target.responds(to: selector))
        _ = target.perform(selector, with: item)
    }

    func testFactoryCloseIsConditionalInertAndHonorsSuppliedDisabledReason() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        var calls = 0
        XCTAssertTrue(ChatTabContextMenu.actions(moveLeft: nil, moveRight: nil,
            moveToOtherPane: nil).isEmpty)
        let enabled = try XCTUnwrap(ChatTabContextMenu.actions(moveLeft: nil, moveRight: nil,
            moveToOtherPane: nil, close: { calls += 1 }).first)
        XCTAssertEqual(enabled.id, .close)
        XCTAssertEqual(enabled.id.menuIdentifier, "chat.tab.context.close")
        XCTAssertEqual(calls, 0)
        let denied = try XCTUnwrap(ChatTabContextMenu.actions(moveLeft: nil, moveRight: nil,
            moveToOtherPane: nil, close: { calls += 1 }, disabledReasons: [.close: "Fixture owner refused close"]).first)
        denied.perform()
        XCTAssertEqual(calls, 0)
        enabled.perform()
        XCTAssertEqual(calls, 1)
    }

    func testNativeAndAXCloseUseClickedIDWhileAnotherTabIsSelectedAndBusy() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let bar = ChatTabBarView()
        var closed: [Int] = []
        apply(bar, busy: true, close: { closed.append($0) })
        let chip = try XCTUnwrap(bar.chipView(for: 17))
        let (menu, close) = try closeItem(chip)
        let ax = try XCTUnwrap(chip.accessibilityCustomActions()?.first { $0.name == "Close" })
        XCTAssertTrue(closed.isEmpty)
        try invoke(close)
        XCTAssertEqual(closed, [17])
        XCTAssertEqual(ax.handler?(), true)
        XCTAssertEqual(closed, [17, 17])
        XCTAssertEqual(bar.selectedID, 0)
        chip.menuDidClose(menu)
        // Busy is intentionally delegated to canonical onClose confirmation;
        // factory must not silently bypass it by deleting local item data.
    }

    func testRetainedNativeCloseCannotRetargetAfterPaneItemOrMountReplacement() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        for change in ["pane", "removed", "reordered", "busy-rebuild", "closability"] {
            let bar = ChatTabBarView()
            var calls: [String] = []
            apply(bar, close: { calls.append("old:\($0)") })
            let oldChip = try XCTUnwrap(bar.chipView(for: 17))
            let (oldMenu, oldClose) = try closeItem(oldChip)
            switch change {
            case "pane": apply(bar, pane: "replacement-pane", close: { calls.append("new:\($0)") })
            case "removed": apply(bar, ids: [0, 29], close: { calls.append("new:\($0)") })
            case "reordered": apply(bar, ids: [17, 0], close: { calls.append("new:\($0)") })
            case "busy-rebuild": apply(bar, busy: true, close: { calls.append("new:\($0)") })
            default: apply(bar, close: { calls.append("new:\($0)") }, closable: { _ in false })
            }
            try invoke(oldClose)
            XCTAssertTrue(calls.isEmpty, "retained old Close must refuse \(change)")
            oldChip.menuDidClose(oldMenu)
            // Fresh exact target is the healthy opposite, except where owner
            // closability deliberately removes the capability.
            if change != "closability" {
                let id = change == "removed" ? 29 : 17
                let freshChip = try XCTUnwrap(bar.chipView(for: id))
                let (menu, item) = try closeItem(freshChip)
                try invoke(item)
                XCTAssertEqual(calls, ["new:\(id)"])
                freshChip.menuDidClose(menu)
            }
        }
    }

    func testRetainedCloseKeepsOriginalCallbackAcrossSecondMenuAndAXRefresh() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let bar = ChatTabBarView()
        var calls: [String] = []
        apply(bar, close: { calls.append("original:\($0)") })
        let chip = try XCTUnwrap(bar.chipView(for: 17))
        let (oldMenu, oldClose) = try closeItem(chip)
        apply(bar, close: { calls.append("refreshed:\($0)") })
        XCTAssertTrue(bar.chipView(for: 17) === chip)
        let (newMenu, newClose) = try closeItem(chip)
        let ax = try XCTUnwrap(chip.accessibilityCustomActions()?.first { $0.name == "Close" })
        try invoke(oldClose)
        try invoke(newClose)
        XCTAssertEqual(ax.handler?(), true)
        XCTAssertEqual(calls, ["original:17", "refreshed:17", "refreshed:17"],
                       "a newer menu/AX refresh must never replace a retained item's callback")
        chip.menuDidClose(oldMenu); chip.menuDidClose(newMenu)
    }

    func testCurrentClosabilityCanRevokeAnOpenMenuAndSoleTabStillDelegates() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let bar = ChatTabBarView()
        var allowed = true, closed: [Int] = []
        apply(bar, ids: [0], close: { closed.append($0) }, closable: { _ in allowed })
        let chip = try XCTUnwrap(bar.chipView(for: 0))
        let (menu, close) = try closeItem(chip)
        allowed = false
        try invoke(close)
        XCTAssertTrue(closed.isEmpty)
        allowed = true
        try invoke(close)
        XCTAssertEqual(closed, [0], "sole/root identity still reaches canonical owner fallback, not a new menu deletion policy")
        XCTAssertEqual(bar.items.map(\.id), [0], "menu does not delete current index/item locally")
        chip.menuDidClose(menu)
    }
}
