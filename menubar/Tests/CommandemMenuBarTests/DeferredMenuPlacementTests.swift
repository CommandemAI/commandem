import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class DeferredMenuPlacementTests: XCTestCase {
    private let screen = NSRect(x: 0, y: 30, width: 1280, height: 750)

    private func effortMenu(checkedIndex: Int = 6) -> NSMenu {
        let labels = ["Provider default", "Low", "Medium", "High", "Xhigh", "Max", "Ultra"]
        let coordinator = DeferredMenu.Coordinator(items: {
            labels.enumerated().map { index, label in
                .init(title: label, checked: index == checkedIndex, action: {})
            }
        }, contextItems: nil)
        return coordinator.makePrimaryMenu()
    }

    private func placedFrame(button: NSRect, menu: NSMenu, screen: NSRect,
                             rightToLeft: Bool = false) -> NSRect {
        let size = menu.size
        XCTAssertGreaterThan(size.width, 0, "measure real AppKit content, not a row-height estimate")
        XCTAssertGreaterThan(size.height, 100)
        let top = DeferredMenu.Coordinator.popupLocation(
            buttonFrame: button, menuSize: size, visibleFrame: screen, rightToLeft: rightToLeft)
        let frame = NSRect(x: rightToLeft ? top.x - size.width : top.x,
                           y: top.y - size.height, width: size.width, height: size.height)
        print("DeferredMenu native placement button=\(button) size=\(size) frame=\(frame) screen=\(screen) rtl=\(rightToLeft)")
        return frame
    }

    func testBottomEdgeEffortMenuOpensFullyAboveComposer() {
        let button = NSRect(x: 540, y: 55, width: 70, height: 20)
        let menu = effortMenu()
        let frame = placedFrame(button: button, menu: menu, screen: screen)
        XCTAssertTrue(screen.contains(frame), "all seven native effort rows must fit, not a three-row viewport")
        XCTAssertGreaterThanOrEqual(frame.minY, button.maxY)
        XCTAssertEqual(menu.items.map(\.title), ["Provider default", "Low", "Medium", "High", "Xhigh", "Max", "Ultra"])
    }

    func testFirstCheckedChoiceDoesNotReintroduceBottomClipping() {
        let menu = effortMenu(checkedIndex: 0)
        XCTAssertEqual(menu.items[0].state, .on)
        XCTAssertTrue(screen.contains(placedFrame(button: .init(x: 540, y: 55, width: 70, height: 20),
                                                  menu: menu, screen: screen)))
    }

    func testTopEdgeOpensFullyBelowButton() {
        let button = NSRect(x: 540, y: 740, width: 70, height: 20)
        let frame = placedFrame(button: button, menu: effortMenu(), screen: screen)
        XCTAssertTrue(screen.contains(frame))
        XCTAssertLessThanOrEqual(frame.maxY, button.minY)
    }

    func testBothHorizontalEdgesAndRTLStayInsideScreen() {
        for x: CGFloat in [-10, 1260] {
            for rtl in [false, true] {
                XCTAssertTrue(screen.contains(placedFrame(button: .init(x: x, y: 55, width: 70, height: 20),
                                                          menu: effortMenu(), screen: screen, rightToLeft: rtl)))
            }
        }
    }

    func testNegativeDisplayOriginUsesThatDisplay() {
        let leftDisplay = NSRect(x: -1600, y: -300, width: 1600, height: 900)
        let button = NSRect(x: -180, y: -280, width: 70, height: 20)
        XCTAssertTrue(leftDisplay.contains(placedFrame(button: button, menu: effortMenu(), screen: leftDisplay)))
    }

    func testTallMenuCanUseWholeScreenWhenNeitherSideFits() {
        let menu = DeferredMenu.Coordinator(items: {
            (0..<25).map { .init(title: "Command \($0)", action: {}) }
        }, contextItems: nil).makePrimaryMenu()
        XCTAssertLessThan(menu.size.height, screen.height)
        let frame = placedFrame(button: .init(x: 540, y: 395, width: 70, height: 20), menu: menu, screen: screen)
        XCTAssertTrue(screen.contains(frame))
    }

    func testMenuNearlyScreenSizedDoesNotLoseRowsToSafetyMargin() {
        let menu = effortMenu()
        let tightScreen = NSRect(x: 0, y: 0, width: menu.size.width + 4, height: menu.size.height + 4)
        XCTAssertTrue(tightScreen.contains(placedFrame(button: .init(x: 40, y: 55, width: 70, height: 20),
                                                       menu: menu, screen: tightScreen)))
    }

    func testOversizedMenuUsesScreenTopWithoutDroppingItems() {
        let menu = DeferredMenu.Coordinator(items: {
            (0..<100).map { .init(title: "Command \($0)", action: {}) }
        }, contextItems: nil).makePrimaryMenu()
        XCTAssertGreaterThan(menu.size.height, screen.height)
        let frame = placedFrame(button: .init(x: 540, y: 55, width: 70, height: 20), menu: menu, screen: screen)
        XCTAssertLessThanOrEqual(frame.maxY, screen.maxY)
        XCTAssertGreaterThanOrEqual(frame.maxY, screen.maxY - 12)
        XCTAssertEqual(menu.numberOfItems, 100, "only genuinely oversized native menus may need scrolling")
    }

    func testNativeButtonCoordinateConversionIncludingFlippedViews() {
        final class FixtureWindow: NSWindow {
            override func constrainFrameRect(_ rect: NSRect, to screen: NSScreen?) -> NSRect {
                NSRect(origin: .init(x: -10000, y: -10000), size: rect.size)
            }
        }
        final class FlippedButton: NSButton {
            override var isFlipped: Bool { true }
        }
        let window = FixtureWindow(contentRect: .init(x: -10000, y: -10000, width: 640, height: 240),
                                   styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        defer { window.close() }
        let host = NSView(frame: .init(x: 0, y: 0, width: 640, height: 240))
        window.contentView = host
        let fixtureScreen = NSRect(x: window.frame.minX - 20, y: window.frame.minY - 20,
                                   width: 1024, height: 768)
        for button in [NSButton(), FlippedButton()] {
            button.frame = .init(x: 200, y: 10, width: 80, height: 24)
            host.addSubview(button)
            let menu = effortMenu()
            let local = DeferredMenu.Coordinator.popupLocation(for: button, menu: menu, visibleFrame: fixtureScreen)
            let top = window.convertToScreen(NSRect(origin: button.convert(local, to: nil), size: .zero)).origin
            let frame = NSRect(x: top.x, y: top.y - menu.size.height, width: menu.size.width, height: menu.size.height)
            XCTAssertTrue(fixtureScreen.contains(frame), "real AppKit view/window conversion must preserve the fitting frame")
            XCTAssertEqual(window.frame.origin, NSPoint(x: -10000, y: -10000))
            button.removeFromSuperview()
        }
    }

    func testBuildersStayLazyAndKeepNativeStatesSubmenusAndActions() throws {
        var primaryBuilds = 0, secondaryBuilds = 0, fired = 0
        let coordinator = DeferredMenu.Coordinator(items: {
            primaryBuilds += 1
            return [
                .init(title: "Options", isHeader: true),
                .init(title: "Selected", checked: true, action: { fired += 1 }),
                .separator,
                .init(title: "Disabled", disabled: true, action: { fired += 100 }),
                .init(title: "More", submenu: [.init(title: "Nested", action: { fired += 10 })]),
            ]
        }, contextItems: {
            secondaryBuilds += 1
            return [.init(title: "Settings", action: { fired += 1000 })]
        })
        XCTAssertEqual(primaryBuilds, 0)
        XCTAssertEqual(secondaryBuilds, 0)
        let menu = coordinator.makePrimaryMenu()
        XCTAssertEqual(primaryBuilds, 1)
        XCTAssertEqual(secondaryBuilds, 0)
        XCTAssertEqual(menu.numberOfItems, 5)
        XCTAssertFalse(menu.autoenablesItems)
        XCTAssertTrue(menu.items[0].isSectionHeader)
        XCTAssertEqual(menu.items[1].state, .on)
        XCTAssertTrue(menu.items[2].isSeparatorItem)
        XCTAssertFalse(menu.items[3].isEnabled)
        XCTAssertEqual(menu.items[4].submenu?.items.map(\.title), ["Nested"])
        let selected = menu.items[1]
        _ = (selected.target as? NSObject)?.perform(try XCTUnwrap(selected.action), with: selected)
        XCTAssertEqual(fired, 1)
        XCTAssertEqual(coordinator.makeContextMenu()?.items.map(\.title), ["Settings"])
        XCTAssertEqual(primaryBuilds, 1)
        XCTAssertEqual(secondaryBuilds, 1)
    }
}
