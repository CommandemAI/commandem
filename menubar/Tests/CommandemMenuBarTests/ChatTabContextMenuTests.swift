import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatTabContextMenuTests: XCTestCase {
    private func event() throws -> NSEvent {
        try XCTUnwrap(NSEvent.mouseEvent(with: .rightMouseDown, location: .zero,
            modifierFlags: [], timestamp: 0, windowNumber: 0, context: nil,
            eventNumber: 0, clickCount: 1, pressure: 1))
    }

    private func invoke(_ item: NSMenuItem) throws {
        let selector = try XCTUnwrap(item.action)
        let target = try XCTUnwrap(item.target as? NSObject)
        XCTAssertTrue(target.responds(to: selector))
        target.perform(selector, with: item)
    }

    private func apply(_ bar: ChatTabBarView, id: Int, busy: Bool = false,
                       left: (() -> Void)?, right: (() -> Void)?, other: (() -> Void)?,
                       onSelect: @escaping (Int) -> Void = { _ in },
                       onClose: @escaping (Int) -> Void = { _ in }) {
        let item = ChatTabStrip.Item(id: id, title: "Same synthetic label", agent: "codex", busy: busy)
        bar.apply(items: [item], selected: id, paneKey: "synthetic-tab-menu",
                  accent: .systemPurple, style: .glass, dark: true, canStartDrag: false,
                  onSelect: onSelect, onClose: onClose, closable: { _ in false },
                  onMove: nil,
                  onMoveToOtherPane: other.map { callback in { _ in callback() } },
                  moveAction: { _, offset in offset == -1 ? left : right })
    }

    func testFactoryConstructionIsInertAndKeepsFiniteTabOperations() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        var calls: [String] = []
        let choices = ChatTabContextMenu.actions(moveLeft: { calls.append("left") },
            moveRight: { calls.append("right") }, moveToOtherPane: { calls.append("other") },
            close: { calls.append("close") }, copyName: { calls.append("copy") }, renameName: { calls.append("rename") }, renameCaption: { calls.append("caption") }, openInTerminal: { calls.append("terminal") })
        XCTAssertEqual(calls, [], "construction must not perform any canonical operation")
        XCTAssertEqual(choices.map(\.id), [.moveLeft, .moveRight, .moveToOtherPane, .close, .copyName, .renameName, .renameCaption, .openInTerminal])
        XCTAssertEqual(choices.map(\.title), ["Move Left", "Move Right", "Move to Other Pane", "Close", "Copy @name", "Rename @name…", "Rename Tab…", "Open in Terminal"])
        XCTAssertEqual(Set(ChatTabContextMenu.Action.allCases), Set(choices.map(\.id)))
        choices.forEach { $0.perform() }
        XCTAssertEqual(calls, ["left", "right", "other", "close", "copy", "rename", "caption", "terminal"], "positive control proves dispatch is observable")
    }

    func testAbsentAndDisabledCallbacksCannotActButTheEnabledOppositeCan() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        var count = 0
        let absent = ChatTabContextMenu.actions(moveLeft: nil, moveRight: nil, moveToOtherPane: nil,
            disabledReasons: [.moveLeft: "Synthetic unavailable owner"])
        XCTAssertTrue(absent.isEmpty, "a reason cannot create a missing capability")
        let denied = try XCTUnwrap(ChatTabContextMenu.actions(moveLeft: { count += 1 },
            moveRight: nil, moveToOtherPane: nil,
            disabledReasons: [.moveLeft: "Synthetic owner denied"]).first)
        XCTAssertFalse(denied.isEnabled)
        XCTAssertEqual(denied.disabledReason, "Synthetic owner denied")
        denied.perform()
        XCTAssertEqual(count, 0)
        let allowed = try XCTUnwrap(ChatTabContextMenu.actions(moveLeft: { count += 1 },
            moveRight: nil, moveToOtherPane: nil).first)
        allowed.perform()
        XCTAssertEqual(count, 1, "the enabled opposite must turn this same instrument positive")
    }

    func testEqualLabelDescriptorsRetainDistinctSuppliedTargets() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        var calls: [String] = []
        let first = try XCTUnwrap(ChatTabContextMenu.actions(moveLeft: { calls.append("owner-one:17") },
            moveRight: nil, moveToOtherPane: nil).first)
        let second = try XCTUnwrap(ChatTabContextMenu.actions(moveLeft: { calls.append("owner-two:29") },
            moveRight: nil, moveToOtherPane: nil).first)
        XCTAssertEqual(first.title, second.title)
        XCTAssertEqual(first.id.menuIdentifier, second.id.menuIdentifier,
                       "stable operation IDs must not embed target identity")
        second.perform(); first.perform()
        XCTAssertEqual(calls, ["owner-two:29", "owner-one:17"])
    }

    func testNativeMenuAndAXShareTitlesWithoutChangingNativeTargetsOrValidation() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let bar = ChatTabBarView()
        var calls: [String] = []
        apply(bar, id: 17, left: { calls.append("left") }, right: { calls.append("right") },
              other: { calls.append("other") }, onSelect: { _ in calls.append("select") },
              onClose: { _ in calls.append("close") })
        let chip = try XCTUnwrap(bar.chipView(for: 17))
        let menu = try XCTUnwrap(chip.menu(for: event()))
        let ax = try XCTUnwrap(chip.accessibilityCustomActions())
        XCTAssertTrue(menu.autoenablesItems, "keep AppKit's existing selector validation")
        XCTAssertTrue(menu.delegate === chip)
        XCTAssertEqual(menu.items.map(\.title), ax.map(\.name))
        XCTAssertEqual(menu.items.map { $0.action.map(NSStringFromSelector) },
                       ["moveLeftTapped", "moveRightTapped", "moveOtherTapped"])
        XCTAssertTrue(menu.items.allSatisfy { ($0.target as? ChatTabChipView) === chip })
        XCTAssertEqual(calls, [], "neither real native menu nor AX construction may select/close/move")
        try invoke(menu.items[1])
        XCTAssertEqual(calls, ["right"])
        XCTAssertEqual(ax[2].handler?(), true)
        XCTAssertEqual(calls, ["right", "other"])
        chip.menuDidClose(menu)
    }

    func testTwoRealNativeOwnersWithEqualLabelsKeepTheirExactTargets() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let first = ChatTabBarView(), second = ChatTabBarView()
        var calls: [String] = []
        apply(first, id: 17, left: { calls.append("one:17") }, right: nil, other: nil)
        apply(second, id: 29, left: { calls.append("two:29") }, right: nil, other: nil)
        let firstChip = try XCTUnwrap(first.chipView(for: 17))
        let secondChip = try XCTUnwrap(second.chipView(for: 29))
        let firstMenu = try XCTUnwrap(firstChip.menu(for: event()))
        let secondMenu = try XCTUnwrap(secondChip.menu(for: event()))
        XCTAssertEqual(firstMenu.items.map(\.title), secondMenu.items.map(\.title))
        XCTAssertEqual(calls, [])
        try invoke(secondMenu.items[0]); try invoke(firstMenu.items[0])
        XCTAssertEqual(calls, ["two:29", "one:17"])
        firstChip.menuDidClose(firstMenu); secondChip.menuDidClose(secondMenu)
    }

    func testNoCanonicalMoveMeansNoMenuOrAXEvenForBusyUnclosableTab() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let bar = ChatTabBarView()
        var calls = 0
        apply(bar, id: 17, busy: true, left: nil, right: nil, other: nil,
              onSelect: { _ in calls += 1 }, onClose: { _ in calls += 1 })
        let chip = try XCTUnwrap(bar.chipView(for: 17))
        XCTAssertNil(chip.menu(for: try event()))
        XCTAssertNil(chip.accessibilityCustomActions())
        XCTAssertEqual(calls, 0)
    }

    func testAXRefreshDoesNotReplacePendingCallbacksOfAnAlreadyOpenNativeMenu() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let bar = ChatTabBarView()
        var calls: [String] = []
        apply(bar, id: 17, left: { calls.append("native-open-owner") }, right: nil, other: nil)
        let chip = try XCTUnwrap(bar.chipView(for: 17))
        let menu = try XCTUnwrap(chip.menu(for: event()))
        apply(bar, id: 17, left: { calls.append("fresh-ax-owner") }, right: nil, other: nil)
        XCTAssertTrue(bar.chipView(for: 17) === chip, "callback-only refresh must use the same chip")
        let ax = try XCTUnwrap(chip.accessibilityCustomActions())
        XCTAssertEqual(calls, [])
        XCTAssertEqual(ax[0].handler?(), true)
        try invoke(menu.items[0])
        XCTAssertEqual(calls, ["fresh-ax-owner", "native-open-owner"],
                       "keep the existing distinct AX-refresh versus pending-native callback contract")
        chip.menuDidClose(menu)
    }

    func testTerminalFolderRequiresAnExistingDirectory() throws {
        XCTAssertNil(ChatTabContextMenu.terminalFolder(path: nil))
        XCTAssertNil(ChatTabContextMenu.terminalFolder(path: "/nonexistent-\(UUID().uuidString)"))
        let dir = FileManager.default.temporaryDirectory
        XCTAssertEqual(ChatTabContextMenu.terminalFolder(path: dir.path)?.path, dir.path)
    }
}
