import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatTabClickRoutingTests: XCTestCase {
    private final class Driver: ObservableObject {
        @Published var pane = "fixture-a"
        @Published var selected = 2
        var dropEnabled = true
        var selections: [(String, Int)] = []
        var closes: [Int] = []
        var adds = 0
        var moves = 0
    }

    private struct Host: View {
        @ObservedObject var driver: Driver
        var body: some View {
            let pane = driver.pane
            ChatTabStrip(items: [
                .init(id: 0, title: "Claude", agent: "claude", busy: false),
                .init(id: 2, title: "Codex", agent: "codex", busy: false),
            ], selected: driver.selected, onSelect: { id in
                driver.selections.append((pane, id))
                driver.selected = id
            }, onClose: { driver.closes.append($0) }, onAdd: { driver.adds += 1 }, paneKey: pane,
            onMove: driver.dropEnabled ? { _, _, _ in driver.moves += 1 } : nil,
            onMoveToOtherPane: { _ in driver.moves += 1 })
        }
    }

    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: .init(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    private func settle(_ host: NSView) {
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.1))
    }

    private func objects(_ host: NSView) -> [NSObject] {
        var queue: [Any] = [host], seen = Set<ObjectIdentifier>(), result: [NSObject] = []
        while !queue.isEmpty, seen.count < 1000 {
            guard let object = queue.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            result.append(object)
            if let accessible = object as? any NSAccessibilityProtocol {
                queue += accessible.accessibilityChildren() ?? []
                queue += accessible.accessibilityContents() ?? []
                queue += accessible.accessibilityChildrenInNavigationOrder() ?? []
            } else if (object as AnyObject).accessibilityRole != nil {
                queue += (object as AnyObject).accessibilityChildren?() ?? []
            } else {
                queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            }
            queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            if let view = object as? NSView { queue += view.subviews }
        }
        return result
    }

    private func press(_ label: String, in host: NSView) throws -> NSObject {
        let matches = objects(host).filter { object in
            if let accessible = object as? any NSAccessibilityProtocol {
                return accessible.accessibilityRole() == .button
                    && [accessible.accessibilityLabel(), accessible.accessibilityTitle(),
                        accessible.accessibilityValue() as? String].contains(label)
            }
            let dynamic: AnyObject = object
            return dynamic.accessibilityRole?() == .button
                && [dynamic.accessibilityLabel?(), dynamic.accessibilityTitle?()].contains(label)
        }
        if matches.isEmpty {
            for object in objects(host) {
                if let accessible = object as? any NSAccessibilityProtocol {
                    print("fixture AX", accessible.accessibilityRole()?.rawValue ?? "nil",
                          accessible.accessibilityTitle() ?? "nil", accessible.accessibilityLabel() ?? "nil")
                } else {
                    let dynamic: AnyObject = object
                    print("fixture AX", dynamic.accessibilityRole?()?.rawValue ?? "nil",
                          dynamic.accessibilityTitle?() ?? "nil", dynamic.accessibilityLabel?() ?? "nil")
                }
                if let view = object as? NSView {
                    print("fixture view", NSStringFromClass(type(of: view)), view.frame, view.visibleRect)
                }
            }
        }
        let object = try XCTUnwrap(matches.first, "mounted button \(label) must exist")
        XCTAssertEqual(matches.count, 1, "press target must be unique")
        if let accessible = object as? any NSAccessibilityProtocol {
            XCTAssertTrue(accessible.isAccessibilityEnabled())
            _ = accessible.accessibilityPerformPress()
        } else {
            _ = (object as AnyObject).accessibilityPerformPress?()
        }
        settle(host)
        return object
    }

    private func mousePress(at point: NSPoint, in window: NSWindow, host: NSView) throws {
        let timestamp = ProcessInfo.processInfo.systemUptime
        func event(_ type: NSEvent.EventType) throws -> NSEvent {
            try XCTUnwrap(NSEvent.mouseEvent(with: type, location: point, modifierFlags: [],
                timestamp: timestamp + (type == .leftMouseUp ? 0.01 : 0),
                windowNumber: window.windowNumber, context: nil, eventNumber: 1,
                clickCount: 1, pressure: type == .leftMouseDown ? 1 : 0))
        }
        let up = try event(.leftMouseUp)
        // Native Button/drag tracking may consume mouse-up synchronously.
        // Queue it in this TEST PROCESS only; no CGEvent or desktop input.
        NSApplication.shared.postEvent(up, atStart: true)
        window.sendEvent(try event(.leftMouseDown))
        if let pending = NSApplication.shared.nextEvent(matching: .leftMouseUp,
                until: Date(), inMode: .eventTracking, dequeue: true) {
            XCTAssertEqual(pending.windowNumber, window.windowNumber)
            window.sendEvent(pending)
        }
        settle(host)
    }

    private func exercise(switchPane: Bool, dropEnabled: Bool = true) throws {
        _ = NSApplication.shared
        let driver = Driver()
        driver.dropEnabled = dropEnabled
        let host = NSHostingView(rootView: Host(driver: driver)
            .environment(\.accessibilityEnabled, true)
            .frame(width: 500, height: 80)
            .background(Color(nsColor: .windowBackgroundColor)))
        host.frame = .init(x: 0, y: 0, width: 500, height: 80)
        let window = OffscreenWindow(contentRect: .init(x: -10000, y: -10000, width: 500, height: 80),
                                     styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        window.setIsVisible(true)
        XCTAssertEqual(window.frame.origin, .init(x: -10000, y: -10000))
        defer { window.contentView = nil; window.close() }
        settle(host)
        let add = try press("New chat tab", in: host)
        XCTAssertEqual(driver.adds, 1, "native Button calibrates the hosted press path")
        XCTAssertTrue(driver.selections.isEmpty)
        let addFrame: NSRect
        if let accessible = add as? any NSAccessibilityProtocol {
            addFrame = accessible.accessibilityFrame()
        } else {
            addFrame = try XCTUnwrap((add as AnyObject).accessibilityFrame?())
        }
        XCTAssertGreaterThan(addFrame.width, 0)
        try mousePress(at: window.convertPoint(fromScreen: .init(x: addFrame.midX, y: addFrame.midY)),
                       in: window, host: host)
        XCTAssertEqual(driver.adds, 2, "native Button calibrates local mouse delivery")
        guard driver.adds == 2 else {
            throw NSError(domain: "ChatTabMouseFixture", code: 1,
                userInfo: [NSLocalizedDescriptionKey: "local mouse instrument did not calibrate"])
        }
        let scroll = try XCTUnwrap(objects(host).compactMap { $0 as? NSScrollView }.first)
        let document = try XCTUnwrap(scroll.documentView)
        XCTAssertGreaterThan(document.bounds.width, 130)
        XCTAssertGreaterThan(document.bounds.height, 0)
        if switchPane { driver.pane = "fixture-b"; settle(host) }
        let rootChip = try XCTUnwrap(objects(host).compactMap { $0 as? ChatTabChipView }.first { $0.item.id == 0 })
        try mousePress(at: rootChip.convert(.init(x: 14, y: rootChip.bounds.midY), to: nil),
                       in: window, host: host)
        XCTAssertEqual(driver.selections.map { $0.0 }, [switchPane ? "fixture-b" : "fixture-a"])
        XCTAssertEqual(driver.selections.map { $0.1 }, [0])
        XCTAssertEqual(driver.selected, 0)
        XCTAssertTrue(driver.closes.isEmpty)
        XCTAssertEqual(driver.moves, 0)
        try snapshot(host, name: "root", switchPane: switchPane, dropEnabled: dropEnabled)
        driver.selections.removeAll()
        let nextChip = try XCTUnwrap(objects(host).compactMap { $0 as? ChatTabChipView }.first { $0.item.id == 2 })
        try mousePress(at: nextChip.convert(.init(x: 14, y: nextChip.bounds.midY), to: nil),
                       in: window, host: host)
        XCTAssertEqual(driver.selections.map { $0.0 }, [switchPane ? "fixture-b" : "fixture-a"])
        XCTAssertEqual(driver.selections.map { $0.1 }, [2])
        XCTAssertEqual(driver.selected, 2)
        XCTAssertTrue(driver.closes.isEmpty)
        XCTAssertEqual(driver.moves, 0)
        try snapshot(host, name: "codex", switchPane: switchPane, dropEnabled: dropEnabled)
    }

    private func snapshot(_ host: NSView, name: String, switchPane: Bool, dropEnabled: Bool) throws {
        guard let prefix = ProcessInfo.processInfo.environment["COMMANDEM_TAB_CLICK_SNAPSHOT"] else { return }
        let bitmap = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: bitmap)
        let png = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
        try png.write(to: URL(fileURLWithPath: "\(prefix)-\(switchPane)-\(dropEnabled)-\(name).png"))
    }

    func testRootPillPressDeliversSelection() throws { try exercise(switchPane: false) }
    func testIdenticalPillAfterPaneSwitchUsesCurrentCallback() throws { try exercise(switchPane: true) }
    func testRootPillPressWithoutDropWrapper() throws { try exercise(switchPane: false, dropEnabled: false) }

    // MARK: First-tab parity: boundaries depend on position, not identity.

    func testMoveActionsCrossTheRootBoundaryAndDeliverOriginalIdentity() {
        var delivered: [(String, Int, Int?)] = []
        let strip = ChatTabStrip(items: [
            .init(id: 0, title: "Claude", agent: "claude", busy: false),
            .init(id: 2, title: "Codex", agent: "codex", busy: false),
        ], selected: 2, onSelect: { _ in }, onClose: { _ in }, onAdd: {}, paneKey: "fixture-a",
        onMove: { delivered.append(($0, $1, $2)) })
        XCTAssertTrue(strip.moveAvailableForTesting(2, offset: -1))
        XCTAssertFalse(strip.moveAvailableForTesting(2, offset: 1), "last position cannot move right")
        XCTAssertFalse(strip.moveAvailableForTesting(0, offset: -1), "first position cannot move left")
        XCTAssertTrue(strip.moveAvailableForTesting(0, offset: 1))
        strip.moveAction(0, offset: 1)?()
        XCTAssertEqual(delivered.count, 1)
        XCTAssertEqual(delivered.first?.0, "fixture-a")
        XCTAssertEqual(delivered.first?.1, 0, "moving the first tab keeps the original conversation identity")
        XCTAssertNil(delivered.first?.2)
        strip.moveAction(2, offset: -1)?()
        XCTAssertEqual(delivered.count, 2)
        XCTAssertEqual(delivered.last?.1, 2)
        XCTAssertEqual(delivered.last?.2, 0, "the sibling inserts literally before the root")
    }

    func testInteriorMoveActionsRemainAvailableOnBothSides() {
        let strip = ChatTabStrip(items: [
            .init(id: 0, title: "Claude", agent: "claude", busy: false),
            .init(id: 2, title: "Codex", agent: "codex", busy: false),
            .init(id: 3, title: "Gemini", agent: "gemini", busy: false),
        ], selected: 2, onSelect: { _ in }, onClose: { _ in }, onAdd: {}, paneKey: "fixture-a",
        onMove: { _, _, _ in })
        XCTAssertTrue(strip.moveAvailableForTesting(2, offset: -1))
        XCTAssertTrue(strip.moveAvailableForTesting(2, offset: 1))
        XCTAssertTrue(strip.moveAvailableForTesting(3, offset: -1))
    }

    func testCloseAffordanceAndCallbackTreatRootLikeItsSibling() {
        let root = ChatTabStrip.Item(id: 0, title: "Claude", agent: "claude", busy: false)
        let sibling = ChatTabStrip.Item(id: 2, title: "Codex", agent: "codex", busy: false)
        var closed: [Int] = []
        let strip = ChatTabStrip(items: [root, sibling], selected: 0,
            onSelect: { _ in }, onClose: { closed.append($0) }, onAdd: {})
        XCTAssertTrue(strip.closable(root))
        XCTAssertTrue(strip.closable(sibling))
        strip.onClose(root.id)
        strip.onClose(sibling.id)
        XCTAssertEqual(closed, [0, 2])
    }

    // MARK: AppKit drag mechanism (docs/design-tab-strip-appkit-drag.md,
    // Mission m-22f667f4) -- supersedes the MODIFIER ORDER test this class
    // used to carry

    /// HISTORY, kept because it explains why the regression class below is
    /// gone rather than fixed: the strip used to drag through SwiftUI
    /// `.draggable`/`.dropDestination`, and shipping `.draggable` BEFORE
    /// `.dropDestination` on a pill silently swallowed every real pointer
    /// drag in the assembled app (a modifier-order footgun, verified live
    /// via `CGEventPost`, see docs/design-pane-tab-transfer.md's Mission 760
    /// follow-up). This test used to pin that ORDER by reading
    /// `ChatTabStrip.swift`'s source directly.
    ///
    /// The AppKit port removes the whole failure CLASS rather than guarding
    /// one more instance of it: `ChatTabChipView` drives its own
    /// `NSDraggingSession` in `mouseDragged` -- there is no SwiftUI modifier
    /// chain order to get wrong, because there is no SwiftUI drag modifier
    /// at all anymore. What replaces the old regression guard is a pin on
    /// the NEW mechanism's two load-bearing facts, read from source the same
    /// way the old test did (a synthetic HID-level drag still cannot run as
    /// a hermetic `swift test` gate -- the documented limit every prior
    /// tab-transfer Mission disclosed, unchanged by this port): the drag
    /// image comes from the chip's OWN rendered pixels (the direct fix for
    /// the owner's "opaque accent-blue capsule, not the tab" screenshot),
    /// and `ChatTabChipView` is a real `NSDraggingSource`, not a decorative
    /// substitute view.
    func testChipDragImageIsTheChipsOwnPixelsNotADecorativeSubstitute() throws {
        let path = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/ChatTabBarAppKit.swift")
        let source = try String(contentsOf: path, encoding: .utf8)
        XCTAssertTrue(source.contains("final class ChatTabChipView: NSView, NSDraggingSource"),
            "ChatTabChipView must drive a real NSDraggingSession -- if this fails, the chip stopped "
            + "being its own drag source (check ChatTabBarAppKit.swift).")
        guard let dragFuncRange = source.range(of: "override func mouseDragged(with event: NSEvent) {"),
              let dragFuncEnd = source.range(of: "\n    }", range: dragFuncRange.upperBound..<source.endIndex)
        else {
            XCTFail("ChatTabChipView.mouseDragged moved or was renamed; update this test's anchors")
            return
        }
        let body = String(source[dragFuncRange.upperBound..<dragFuncEnd.lowerBound])
        XCTAssertTrue(body.contains("beginDraggingSession"),
            "mouseDragged must start a real NSDraggingSession -- a reverted-to-SwiftUI drag source "
            + "would not call this at all.")
        XCTAssertTrue(body.contains("contents: snapshot()"),
            "the drag item's contents must be the chip's OWN snapshot() -- a hand-tuned decorative "
            + "preview view here is exactly the 'opaque accent-blue capsule, not the tab' regression "
            + "this Mission exists to fix. If this fails, someone swapped the drag image back to a "
            + "separate preview type -- do not 'fix' this test, fix the drag image.")
        XCTAssertTrue(source.contains("bitmapImageRepForCachingDisplay(in: bounds)")
            && source.contains("cacheDisplay(in: bounds, to: rep)"),
            "snapshot() must render the chip's actual bounds, not a fixed/placeholder size.")
    }

    /// The 6pt pickup threshold (Pathem's own, ported unchanged): a plain
    /// click must not accidentally start a drag session, which would make
    /// every ordinary tab click briefly invoke AppKit's drag machinery.
    func testChipDragThresholdMatchesPathemsSixPoints() throws {
        let path = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/ChatTabBarAppKit.swift")
        let source = try String(contentsOf: path, encoding: .utf8)
        XCTAssertTrue(source.contains("abs(point.x - start.x) > 6 || abs(point.y - start.y) > 6"),
            "the drag-start threshold moved away from Pathem's 6pt; update this test and the design "
            + "doc's affordance ledger together if that was deliberate.")
    }
}
