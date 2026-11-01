import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Diagnostic for the unchanged click-routing tests: the leading 14pt point
/// must select a tab, while the real close button must deliver the opposite
/// callback. The add button outside the scroll clip independently calibrates
/// native delivery; both chip projections are treatment outcomes. Logs contain
/// only synthetic IDs, geometry, view roles and counts.
@MainActor
final class ChatTabFitInteractionProbeTests: XCTestCase {
    private final class Driver: ObservableObject {
        @Published var selected = 2
        var selections: [Int] = []
        var closes: [Int] = []
        var adds = 0
        var moves = 0
        var addDeliveryCalibrated = false
    }

    private struct Host: View {
        @ObservedObject var driver: Driver

        var body: some View {
            ChatTabStrip(items: [
                .init(id: 0, title: "Claude", agent: "claude", busy: false),
                .init(id: 2, title: "Codex", agent: "codex", busy: false),
            ], selected: driver.selected, onSelect: { id in
                driver.selections.append(id)
                driver.selected = id
            }, onClose: { driver.closes.append($0) }, onAdd: { driver.adds += 1 },
            paneKey: "fit-interaction-fixture", onMove: { _, _, _ in driver.moves += 1 },
            onMoveToOtherPane: { _ in driver.moves += 1 })
        }
    }

    private final class ProbeWindow: NSWindow {
        var observeDispatch: ((String, NSEvent) -> Void)?
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: .init(x: -10000, y: -10000), size: frameRect.size)
        }
        override func sendEvent(_ event: NSEvent) {
            let observed = event.type == .leftMouseDown || event.type == .leftMouseUp
            if observed { observeDispatch?("beforeDispatch", event) }
            super.sendEvent(event)
            if observed { observeDispatch?("afterDispatch", event) }
        }
    }

    private struct Mounted {
        let driver: Driver
        let host: NSHostingView<AnyView>
        let window: ProbeWindow
        let chip: ChatTabChipView
        let close: NSButton
    }

    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }

    private func settle(_ host: NSView) {
        host.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.1))
        host.layoutSubtreeIfNeeded()
    }

    private func mount() throws -> Mounted {
        _ = NSApplication.shared
        let driver = Driver()
        let host = NSHostingView(rootView: AnyView(Host(driver: driver)
            .environment(\.accessibilityEnabled, true)
            .frame(width: 500, height: 80)
            .background(Color(nsColor: .windowBackgroundColor))))
        host.frame = .init(x: 0, y: 0, width: 500, height: 80)
        let window = ProbeWindow(contentRect: .init(x: -10000, y: -10000, width: 500, height: 80),
                                 styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        var fixtureReady = false
        defer {
            if !fixtureReady {
                window.orderOut(nil)
                window.contentView = nil
                window.close()
            }
        }
        window.contentView = host
        window.setIsVisible(true)
        XCTAssertEqual(window.frame.origin, .init(x: -10000, y: -10000))
        settle(host)
        let chips = descendants(host).compactMap { $0 as? ChatTabChipView }
        XCTAssertEqual(Set(chips.map { $0.item.id }), Set([0, 2]), "Both synthetic tabs must be delivered")
        let chip = try XCTUnwrap(chips.first { $0.item.id == 0 })
        let buttons = chip.subviews.compactMap { $0 as? NSButton }
        XCTAssertEqual(buttons.count, 1, "The root chip must expose its real close control")
        let close = try XCTUnwrap(buttons.first)
        let mounted = Mounted(driver: driver, host: host, window: window, chip: chip, close: close)
        try calibrateAddDelivery(mounted)
        fixtureReady = true
        return mounted
    }

    private func dispose(_ mounted: Mounted) {
        mounted.window.observeDispatch = nil
        mounted.window.orderOut(nil)
        mounted.window.contentView = nil
        mounted.window.close()
    }

    /// NSView.hitTest takes a point in its superview's coordinate system.
    private func hit(_ view: NSView, atWindow point: NSPoint) -> NSView? {
        let parentPoint = view.superview?.convert(point, from: nil) ?? view.convert(point, from: nil)
        return view.hitTest(parentPoint)
    }

    private func role(_ view: NSView?, mounted: Mounted) -> String {
        guard let view else { return "nil" }
        if view === mounted.chip { return "root-chip" }
        if view === mounted.close { return "root-close" }
        if view === mounted.host { return "host" }
        return NSStringFromClass(type(of: view))
    }

    private func rect(_ value: NSRect) -> [Double] {
        [Double(value.minX), Double(value.minY), Double(value.width), Double(value.height)]
    }

    private func point(_ value: NSPoint) -> [Double] {
        [Double(value.x), Double(value.y)]
    }

    private func chipScrollView(_ mounted: Mounted) -> NSScrollView? {
        descendants(mounted.host).compactMap { $0 as? NSScrollView }
            .first { $0.documentView is ChatTabBarView }
    }

    private func assertVisibleChipProjection(_ mounted: Mounted) throws {
        XCTAssertTrue(mounted.driver.addDeliveryCalibrated,
                      "Independent add-button calibration must complete before treatment assertions")
        let scroll = try XCTUnwrap(chipScrollView(mounted), "The real chip scroll viewport must be mounted")
        XCTAssertGreaterThan(scroll.frame.width, 0, "A mounted chip viewport must have positive frame width")
        XCTAssertGreaterThan(scroll.frame.height, 0, "A mounted chip viewport must have positive frame height")
        XCTAssertGreaterThan(scroll.documentVisibleRect.width, 0, "The real chip document must expose visible width")
        XCTAssertGreaterThan(scroll.documentVisibleRect.height, 0, "The real chip document must expose visible height")
        XCTAssertGreaterThan(mounted.chip.visibleRect.width, 0, "The root chip must have a visible projected area")
    }

    private func emit(_ stage: String, windowPoint: NSPoint, mounted: Mounted) {
        let chip = mounted.chip
        let close = mounted.close
        let local = chip.convert(windowPoint, from: nil)
        let root = mounted.window.contentView?.superview ?? mounted.host
        let scroll = chipScrollView(mounted)
        var payload: [String: Any] = [
            "stage": stage,
            "chipID": chip.item.id,
            "chipFrame": rect(chip.frame),
            "chipBounds": rect(chip.bounds),
            "chipVisibleRect": rect(chip.visibleRect),
            "closeFrame": rect(close.frame),
            "closeBounds": rect(close.bounds),
            "closeHidden": close.isHidden,
            "closeAlpha": Double(close.alphaValue),
            "windowPoint": point(windowPoint),
            "chipLocalPoint": point(local),
            "hostPoint": point(mounted.host.convert(windowPoint, from: nil)),
            "chipContainsPoint": chip.bounds.contains(local),
            "closeContainsPoint": close.frame.contains(local),
            "directChipHit": role(hit(chip, atWindow: windowPoint), mounted: mounted),
            "hostHit": role(hit(mounted.host, atWindow: windowPoint), mounted: mounted),
            "windowRootHit": role(hit(root, atWindow: windowPoint), mounted: mounted),
            "chipScrollViewPresent": scroll != nil,
            "chipScrollFrame": rect(scroll?.frame ?? .zero),
            "chipClipBounds": rect(scroll?.contentView.bounds ?? .zero),
            "chipDocumentVisibleRect": rect(scroll?.documentVisibleRect ?? .zero),
            "addDeliveryCalibrated": mounted.driver.addDeliveryCalibrated,
            "selectedID": mounted.driver.selected,
            "selectionCount": mounted.driver.selections.count,
            "closeCount": mounted.driver.closes.count,
            "addCount": mounted.driver.adds,
            "moveCount": mounted.driver.moves,
        ]
        payload["chipExactWidths"] = chip.constraints.filter {
            $0.isActive && $0.firstAttribute == .width && $0.relation == .equal
        }.map { Double($0.constant) }
        if let scroll = descendants(mounted.host).compactMap({ $0 as? NSScrollView }).first {
            payload["clipBounds"] = rect(scroll.contentView.bounds)
            payload["documentVisibleRect"] = rect(scroll.documentVisibleRect)
            if let document = scroll.documentView {
                payload["documentFrame"] = rect(document.frame)
                payload["documentBounds"] = rect(document.bounds)
            }
        }
        payload["mountedChips"] = descendants(mounted.host).compactMap { view -> [String: Any]? in
            guard let child = view as? ChatTabChipView else { return nil }
            return ["id": child.item.id, "frame": rect(child.frame), "bounds": rect(child.bounds),
                    "windowRect": rect(child.convert(child.bounds, to: nil))]
        }
        if let data = try? JSONSerialization.data(withJSONObject: payload, options: [.sortedKeys]),
           let line = String(data: data, encoding: .utf8) {
            print("TABFIT_INTERACTION_PROBE " + line)
        } else {
            XCTFail("Content-free probe geometry must serialize")
        }
    }

    private func calibrateAddDelivery(_ mounted: Mounted) throws {
        let matches = descendants(mounted.host).compactMap { $0 as? NSButton }
            .filter { $0.toolTip == "New chat tab" }
        XCTAssertEqual(matches.count, 1, "Independent native add control must be unique")
        let add = try XCTUnwrap(matches.first)
        XCTAssertTrue(add.isEnabled)
        _ = add.accessibilityPerformPress()
        settle(mounted.host)
        XCTAssertEqual(mounted.driver.adds, 1, "AX add control calibrates the delivered action callback")
        guard mounted.driver.adds == 1 else {
            throw NSError(domain: "TabFitAddCalibration", code: 1,
                          userInfo: [NSLocalizedDescriptionKey: "Independent AX add calibration failed"])
        }
        let location = add.convert(.init(x: add.bounds.midX, y: add.bounds.midY), to: nil)
        emit("add-calibration-before", windowPoint: location, mounted: mounted)
        let contained = mounted.host.bounds.contains(mounted.host.convert(add.bounds, from: add))
        let hitIsAdd = hit(mounted.host, atWindow: location) === add
        var clippedAncestor = false
        var ancestor = add.superview
        while let view = ancestor, view !== mounted.host {
            if view is NSClipView { clippedAncestor = true }
            ancestor = view.superview
        }
        XCTAssertFalse(clippedAncestor, "Independent add control must be outside the chip scroll clip")
        XCTAssertTrue(contained,
                      "Independent add calibration control must be inside the host")
        XCTAssertTrue(hitIsAdd,
                      "Independent add center must route to the actual add button")
        try mousePress(at: location, mounted: mounted)
        mounted.driver.addDeliveryCalibrated = mounted.driver.adds == 2
            && mounted.driver.selections.isEmpty && mounted.driver.closes.isEmpty && mounted.driver.moves == 0
            && contained && hitIsAdd && !clippedAncestor && matches.count == 1 && add.isEnabled
        emit("add-calibration-after", windowPoint: location, mounted: mounted)
        XCTAssertEqual(mounted.driver.adds, 2, "Actual local mouse delivery must produce the second add callback")
        XCTAssertTrue(mounted.driver.addDeliveryCalibrated)
        guard mounted.driver.addDeliveryCalibrated else {
            throw NSError(domain: "TabFitAddCalibration", code: 2,
                          userInfo: [NSLocalizedDescriptionKey: "Independent local mouse add calibration failed"])
        }
    }

    private func mousePress(at location: NSPoint, mounted: Mounted) throws {
        let timestamp = ProcessInfo.processInfo.systemUptime
        func event(_ type: NSEvent.EventType) throws -> NSEvent {
            try XCTUnwrap(NSEvent.mouseEvent(with: type, location: location, modifierFlags: [],
                timestamp: timestamp + (type == .leftMouseUp ? 0.01 : 0),
                windowNumber: mounted.window.windowNumber, context: nil, eventNumber: 1,
                clickCount: 1, pressure: type == .leftMouseDown ? 1 : 0))
        }
        mounted.window.observeDispatch = { [weak self] stage, event in
            self?.emit(stage + (event.type == .leftMouseDown ? "-down" : "-up"),
                       windowPoint: event.locationInWindow, mounted: mounted)
        }
        defer { mounted.window.observeDispatch = nil }
        // Same test-process-only native delivery as ChatTabClickRoutingTests;
        // no desktop CGEvent, accessibility automation or owner activation.
        NSApplication.shared.postEvent(try event(.leftMouseUp), atStart: true)
        mounted.window.sendEvent(try event(.leftMouseDown))
        if let pending = NSApplication.shared.nextEvent(matching: .leftMouseUp,
                until: Date(), inMode: .eventTracking, dequeue: true) {
            XCTAssertEqual(pending.windowNumber, mounted.window.windowNumber)
            if pending.windowNumber == mounted.window.windowNumber { mounted.window.sendEvent(pending) }
        }
        settle(mounted.host)
    }

    func testLeadingFourteenPointHitsAndSelectsTheRootChip() throws {
        let mounted = try mount()
        defer { dispose(mounted) }
        let location = mounted.chip.convert(.init(x: 14, y: mounted.chip.bounds.midY), to: nil)
        emit("leading-before", windowPoint: location, mounted: mounted)
        try assertVisibleChipProjection(mounted)
        XCTAssertFalse(mounted.close.frame.contains(mounted.chip.convert(location, from: nil)),
                       "The original leading 14pt selection point must not lie in the close target")
        XCTAssertTrue(hit(mounted.chip, atWindow: location) === mounted.chip,
                      "Direct chip hit-testing must identify the tab at the leading selection point")
        XCTAssertTrue(hit(mounted.host, atWindow: location) === mounted.chip,
                      "The mounted host must deliver the same leading point to the chip")
        try mousePress(at: location, mounted: mounted)
        emit("leading-after", windowPoint: location, mounted: mounted)
        XCTAssertEqual(mounted.driver.selections, [0])
        XCTAssertEqual(mounted.driver.selected, 0)
        XCTAssertTrue(mounted.driver.closes.isEmpty)
        XCTAssertEqual(mounted.driver.moves, 0)
    }

    func testActualCloseCenterHitsTheCloseControlAndDoesNotSelect() throws {
        let mounted = try mount()
        defer { dispose(mounted) }
        let location = mounted.close.convert(.init(x: mounted.close.bounds.midX,
                                                  y: mounted.close.bounds.midY), to: nil)
        emit("close-control-before", windowPoint: location, mounted: mounted)
        try assertVisibleChipProjection(mounted)
        XCTAssertTrue(hit(mounted.chip, atWindow: location) === mounted.close)
        XCTAssertTrue(hit(mounted.host, atWindow: location) === mounted.close)
        try mousePress(at: location, mounted: mounted)
        emit("close-control-after", windowPoint: location, mounted: mounted)
        XCTAssertEqual(mounted.driver.closes, [0], "Treatment close projection must deliver the real close callback")
        XCTAssertTrue(mounted.driver.selections.isEmpty)
        XCTAssertEqual(mounted.driver.selected, 2)
        XCTAssertEqual(mounted.driver.moves, 0)
    }
}
