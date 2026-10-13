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
        try mousePress(at: document.convert(.init(x: 25, y: document.bounds.midY), to: nil),
                       in: window, host: host)
        XCTAssertEqual(driver.selections.map { $0.0 }, [switchPane ? "fixture-b" : "fixture-a"])
        XCTAssertEqual(driver.selections.map { $0.1 }, [0])
        XCTAssertEqual(driver.selected, 0)
        XCTAssertTrue(driver.closes.isEmpty)
        XCTAssertEqual(driver.moves, 0)
        try snapshot(host, name: "root", switchPane: switchPane, dropEnabled: dropEnabled)
        driver.selections.removeAll()
        try mousePress(at: document.convert(.init(x: 90, y: document.bounds.midY), to: nil),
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

    // MARK: Tab drag-reorder Mission (2026-10-12): the pinned-tab-0 boundary

    /// On the REAL `ChatTabStrip` this fixture already mounts (items id 0
    /// "Claude", id 2 "Codex" -- Codex is exactly the tab immediately after
    /// the pinned root), "Move Left" on Codex used to be OFFERED even though
    /// invoking it resolved `beforeID == id` and (pre-fix) flung the tab to
    /// the end. It is now hidden: there is nothing left for Codex to move
    /// past while tab 0 stays pinned first. Exercises the strip's own
    /// `moveAvailableForTesting` -- the real `moveAction` method, not a
    /// reimplementation -- against the identical items this fixture mounts.
    func testMoveLeftIsHiddenForTheTabImmediatelyAfterPinnedTabZero() {
        let strip = ChatTabStrip(items: [
            .init(id: 0, title: "Claude", agent: "claude", busy: false),
            .init(id: 2, title: "Codex", agent: "codex", busy: false),
        ], selected: 2, onSelect: { _ in }, onClose: { _ in }, onAdd: {}, paneKey: "fixture-a",
        onMove: { _, _, _ in })
        XCTAssertFalse(strip.moveAvailableForTesting(2, offset: -1),
                       "blocked by the pinned tab 0 -- nothing to move past")
        XCTAssertFalse(strip.moveAvailableForTesting(2, offset: 1),
                       "Codex is also the last tab -- nothing to move past the other way")
        XCTAssertFalse(strip.moveAvailableForTesting(0, offset: -1), "tab 0 never reorders")
        XCTAssertFalse(strip.moveAvailableForTesting(0, offset: 1), "tab 0 never reorders")
    }

    /// The same boundary with a THIRD tab present: Codex (idx 1) still can't
    /// move left past the pinned root, but CAN move right past the new tab,
    /// and the new tab can move left past Codex -- the fix narrows exactly
    /// the one blocked direction, not reordering in general.
    func testMoveLeftReopensOnceThereIsRoomBehindTheBoundaryTab() {
        let strip = ChatTabStrip(items: [
            .init(id: 0, title: "Claude", agent: "claude", busy: false),
            .init(id: 2, title: "Codex", agent: "codex", busy: false),
            .init(id: 3, title: "Gemini", agent: "gemini", busy: false),
        ], selected: 2, onSelect: { _ in }, onClose: { _ in }, onAdd: {}, paneKey: "fixture-a",
        onMove: { _, _, _ in })
        XCTAssertFalse(strip.moveAvailableForTesting(2, offset: -1), "still blocked by tab 0")
        XCTAssertTrue(strip.moveAvailableForTesting(2, offset: 1), "room to swap with Gemini")
        XCTAssertTrue(strip.moveAvailableForTesting(3, offset: -1), "Gemini can move left past Codex")
    }

    // MARK: Pill drag-vs-drop MODIFIER ORDER (owner bug report 2026-10-12,
    // filed against a Mission 760 that had already shipped "done")

    /// Mission 760's data-layer fix (`reordering`'s self-reference guard,
    /// tested above and in ChatTabTransferTests) was real, but it shipped
    /// with `.draggable(...)` applied BEFORE `.dropDestination(...)` on the
    /// same pill -- and in that order, a real pointer drag in the ASSEMBLED,
    /// RUNNING app never starts: not a misplaced drop, not even a fallback
    /// tap, nothing. Live verification (a `CGEventPost(tap: .cghidEventTap)`
    /// mouseDown/mouseDragged/mouseUp sequence against the real, code-signed
    /// debug app, isolated via a distinct CFBundleIdentifier + COMMANDEM_HOME
    /// so it could never touch real registry/UserDefaults state) reproduced
    /// the owner's (owner request) complaint with ground truth: with
    /// `.draggable` first, `ChatTabStore`'s persisted tab order never
    /// changed across a dozen drag attempts. Swapping the order -- exactly
    /// what `pillView` does now -- was the ONE change that made the
    /// identical synthetic drag land at the exact dropped position,
    /// repeatedly, matching the pure `reordering` function's prediction.
    /// `.onTapGesture` vs `.draggable` was the first (plausible, and WRONG)
    /// hypothesis: swapping `onTapGesture` for `.simultaneousGesture`
    /// changed nothing live, so it is deliberately NOT what this guards.
    ///
    /// A synthetic HID-level drag cannot run as a hermetic, permission-
    /// independent `swift test` gate (CGEventPost needs no Accessibility
    /// grant on the machine this was verified on, but that is not a
    /// portable guarantee across every dev machine or CI runner, and a
    /// drag's full completion additionally needs AppKit's real hardware-
    /// state polling that NO in-process `sendEvent` can drive -- the
    /// documented limit every prior tab-transfer Mission already disclosed).
    /// So this pins the REGRESSION the way the codebase already pins other
    /// structural source facts (CommandCenterRoleCaptionTests,
    /// DiffRenderCapTests, ...): reading the real source and asserting the
    /// ORDER directly, rather than reimplementing or guessing at it. A
    /// revert of the fix (putting `.draggable` back first) fails this test
    /// immediately, with a message naming exactly why.
    func testDragSourceModifierAppliesOutsideDropDestinationOnEachPill() throws {
        let path = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/ChatTabStrip.swift")
        let source = try String(contentsOf: path, encoding: .utf8)
        guard let funcRange = source.range(of: "private func pillView(_ item: Item) -> some View {"),
              let branchRange = source.range(of: "if !paneKey.isEmpty {", range: funcRange.upperBound..<source.endIndex),
              let closeRange = source.range(of: "} else {", range: branchRange.upperBound..<source.endIndex) else {
            XCTFail("pillView's drag-enabled branch moved or was renamed; update this test's anchors")
            return
        }
        let branch = String(source[branchRange.upperBound..<closeRange.lowerBound])
        guard let dropIdx = branch.range(of: ".dropDestination(for: ChatTabDragPayload.self)"),
              let dragIdx = branch.range(of: ".draggable(ChatTabDragPayload(") else {
            XCTFail("expected both .dropDestination and .draggable on the pane-key pill branch")
            return
        }
        XCTAssertLessThan(dropIdx.lowerBound, dragIdx.lowerBound,
            ".draggable must be the OUTERMOST modifier (applied AFTER .dropDestination) on a chat tab "
            + "pill -- the opposite order swallows a real pointer drag entirely in the assembled app "
            + "(verified live via CGEventPost; see pillView's doc comment and "
            + "docs/design-pane-tab-transfer.md's Mission 760 follow-up). If this fails, someone put "
            + ".draggable back before .dropDestination -- do not 'fix' this test, fix the order.")
    }
}
