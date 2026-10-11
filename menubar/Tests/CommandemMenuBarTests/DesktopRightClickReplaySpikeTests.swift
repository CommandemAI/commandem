import AppKit
import SwiftUI
import XCTest
import GestureContract
@testable import CommandemMenuBar

/// Test-only evidence core. Synthetic controls and the disabled native snapshot
/// share this code. Exhaustion names these local traversal channels, not OS AX.
private enum RightClickLocatorDiagnostic {
    struct WalkStats {
        var unique = 0, pops = 0, duplicates = 0, invalid = 0, frontier = 0
        var exhausted: Bool { frontier == 0 }
        var limited: Bool { !exhausted }
    }

    static func walk<Node>(roots: [Node], limit: Int = 1000,
                           identity: (Node) -> AnyHashable?,
                           children: (Node) -> [Node]) -> (nodes: [Node], stats: WalkStats) {
        precondition(limit > 0 && limit <= 1000)
        var queue = roots, seen = Set<AnyHashable>(), result: [Node] = []
        var stats = WalkStats()
        // Preserve the original FIFO order and unique-node stop. This does NOT
        // hard-bound duplicate pops, returned child arrays, or AX query time.
        while !queue.isEmpty, seen.count < limit {
            let node = queue.removeFirst()
            stats.pops += 1
            guard let key = identity(node) else { stats.invalid += 1; continue }
            guard seen.insert(key).inserted else { stats.duplicates += 1; continue }
            result.append(node)
            queue += children(node)
        }
        stats.unique = seen.count; stats.frontier = queue.count
        return (result, stats)
    }

    struct Observation {
        var button = false, label = false, title = false, value = false
        var positiveFrame = false, newChatButton = false
        var text: Bool { label || title }
        var candidate: Bool { button && text && positiveFrame }
    }

    struct Summary {
        let observations: [Observation]
        let stats: WalkStats
        var candidates: Int { observations.filter(\.candidate).count }
        var record: [String: Any] {
            ["schema": 1,
             "unique_visits": stats.unique, "dequeues": stats.pops,
             "duplicate_pops": stats.duplicates, "invalid_pops": stats.invalid,
             "remaining_frontier": stats.frontier,
             "local_channels_exhausted": stats.exhausted, "cap_stop": stats.limited,
             "text_matches": observations.filter(\.text).count,
             "button_text_matches": observations.filter { $0.button && $0.text }.count,
             "observed_original_candidates": candidates,
             "unique_among_visited": candidates == 1,
             "ambiguous_among_visited": candidates > 1,
             "value_only_matches": observations.filter { $0.value && !$0.text }.count,
             "button_value_only_positive_frame": observations.filter {
                 $0.button && $0.value && !$0.text && $0.positiveFrame
             }.count,
             "new_chat_button_present": observations.contains(where: \.newChatButton),
             "os_tree_completeness": "unknown", "native_cause": "unknown"]
        }

        func encoded() throws -> Data {
            try JSONSerialization.data(withJSONObject: record, options: [.sortedKeys])
        }
    }
}

/// Mission 745's preregistered first sample only. The first direct sample was
/// INCONCLUSIVE before event delivery; see the design document's actual results.
/// Preregister and run each filtered case in a separately bounded test child.
/// COMMANDEM_RIGHTCLICK_SPIKE=1 opts into native execution; ordinary suite runs
/// skip this sample so a normal hook cannot launch an unbounded popup attempt.
/// An offscreen NSWindow does NOT guarantee an invisible native menu: AppKit
/// may relocate its popup onscreen. No owner-app, global input, or TCC APIs are
/// used. Native menu actions below are inert counters.
///
/// PASS means the captured NSMenu began and ended tracking, not that a human
/// saw it. A blind direct positive makes a dependent claim INCONCLUSIVE.
@MainActor
final class DesktopRightClickReplaySpikeTests: XCTestCase {
    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    @MainActor
    private final class Calls {
        var selections = 0, closes = 0, adds = 0, moves = 0
        var total: Int { selections + closes + adds + moves }
    }

    private struct Fixture {
        let window: NSWindow
        let host: NSView
        let point: NSPoint
        let targetRect: NSRect
        let calls: Calls
    }

    /// Mouse queue round trips may change timestamp precision. Identity is the
    /// full native routing tuple; recognizer timing uses the received event.
    private struct EventIdentity: Hashable {
        let type: UInt
        let window: Int
        let number: Int
        let button: Int
        let x: Double
        let y: Double
        let flags: UInt
        let clicks: Int

        init(_ event: NSEvent) {
            type = event.type.rawValue; window = event.windowNumber
            number = event.eventNumber; button = event.buttonNumber
            x = Double(event.locationInWindow.x); y = Double(event.locationInWindow.y)
            flags = event.modifierFlags.rawValue; clicks = event.clickCount
        }
    }

    private enum InstrumentError: Error {
        case windowOwnership, eventIdentity, expectedDownUnavailable, replayUnavailable
    }
    private var nextEventNumber = 745000
    private var lastTraversal = RightClickLocatorDiagnostic.WalkStats()

    /// NSMenu notifications are process-local. During an attempt this isolated
    /// fixture is the sole source of menu input; all newly tracking menu objects
    /// are retained for owned cleanup. Only the exact production signature is a
    /// positive. Unknown signatures invalidate calibration and never count as a
    /// menu-open pass. Do not replace SwiftUI's menu delegate.
    @MainActor
    private final class MenuOracle {
        private var observers: [NSObjectProtocol] = []
        private var timers: [Timer] = []
        private var ownedMenus: [NSMenu] = []
        private(set) var allBegins = 0
        private(set) var matchingBegins: [ObjectIdentifier] = []
        private(set) var matchingEnds: [ObjectIdentifier] = []
        private(set) var unknownBegins = 0
        private let windowNumber: Int

        init(window: NSWindow) {
            windowNumber = window.windowNumber
            observers.append(NotificationCenter.default.addObserver(
                forName: NSMenu.didBeginTrackingNotification, object: nil, queue: .main
            ) { [weak self] notification in
                MainActor.assumeIsolated {
                    guard let self, let menu = notification.object as? NSMenu else { return }
                    self.allBegins += 1; self.ownedMenus.append(menu)
                    let signature = menu.items.filter { !$0.isSeparatorItem }.map(\.title)
                    let matches = signature == ["Move to Other Pane"]
                    if matches { self.matchingBegins.append(ObjectIdentifier(menu)) }
                    else { self.unknownBegins += 1 }
                    print("rightclick_spike menu_begin window=\(self.windowNumber) signature_matches=\(matches) item_count=\(signature.count)")
                    // Schedule after tracking begins; a synchronous cancellation
                    // in this observer could prevent the tracking loop entering.
                    let timer = Timer(timeInterval: 0.04, repeats: false) { [weak menu] _ in
                        MainActor.assumeIsolated { menu?.cancelTrackingWithoutAnimation() }
                    }
                    self.timers.append(timer)
                    RunLoop.main.add(timer, forMode: .eventTracking)
                    RunLoop.main.add(timer, forMode: .default)
                }
            })
            observers.append(NotificationCenter.default.addObserver(
                forName: NSMenu.didEndTrackingNotification, object: nil, queue: .main
            ) { [weak self] notification in
                MainActor.assumeIsolated {
                    guard let self, let menu = notification.object as? NSMenu else { return }
                    let identity = ObjectIdentifier(menu)
                    if self.matchingBegins.contains(identity) {
                        self.matchingEnds.append(identity)
                        print("rightclick_spike menu_end window=\(self.windowNumber) same_owned_object=true")
                    }
                }
            })
        }

        var oneCompleteMenu: Bool {
            allBegins == 1 && unknownBegins == 0
                && matchingBegins.count == 1 && matchingEnds == matchingBegins
        }

        func awaitCompletion() {
            let deadline = Date().addingTimeInterval(1)
            while Date() < deadline && !oneCompleteMenu {
                RunLoop.main.run(until: min(deadline, Date().addingTimeInterval(0.01)))
            }
        }

        func observeSilence() {
            RunLoop.main.run(until: Date().addingTimeInterval(1))
        }

        func stop() {
            timers.forEach { $0.invalidate() }; timers = []
            // Only menu objects obtained from this test process's current
            // attempt are canceled. There is no application-wide cancellation.
            ownedMenus.forEach { $0.cancelTrackingWithoutAnimation() }
            observers.forEach { NotificationCenter.default.removeObserver($0) }
            observers = []; ownedMenus = []
        }
    }

    /// Test-only capture/replay hypothesis. Installed local-monitor delivery is
    /// the only entry point. It shares the production directional recognizer,
    /// but is not the old strip's nativeClick seam or a production feature.
    /// Returning a stored pair is not success; MenuOracle judges native replay.
    @MainActor
    private final class CaptureMonitor {
        private weak var window: NSWindow?
        private weak var host: NSView?
        private let targetRect: NSRect
        private let originalIDs: Set<EventIdentity>
        private let viewID = UUID().uuidString
        private var token: Any?
        private var down: NSEvent?
        private var recognizer: GestureDragSequenceRecognizer?
        private var pendingReplay: (NSEvent, NSEvent)?
        private var bypass: Set<EventIdentity> = []
        private(set) var originals: [EventIdentity] = []
        private(set) var replayed: [EventIdentity] = []
        private(set) var releaseResult: GestureReleaseResult?
        private(set) var targetRefusals = 0
        private(set) var replayRequests = 0

        init(fixture: Fixture, events: [NSEvent]) {
            window = fixture.window; host = fixture.host; targetRect = fixture.targetRect
            originalIDs = Set(events.map(EventIdentity.init))
        }

        private func context() -> InvocationContext? {
            guard let window, let host, host.window === window,
                  window.contentView === host, !host.isHiddenOrHasHiddenAncestor else { return nil }
            return InvocationContext(windowID: String(window.windowNumber), viewID: viewID,
                paneID: "rightclick-spike", contextRevision: 0, bindingRevision: 0)
        }

        private func sample(_ event: NSEvent) -> GestureSample {
            GestureSample(x: Double(event.locationInWindow.x), y: Double(event.locationInWindow.y),
                          timestamp: event.timestamp)
        }

        func install() throws {
            token = try XCTUnwrap(NSEvent.addLocalMonitorForEvents(
                matching: [.rightMouseDown, .rightMouseDragged, .rightMouseUp]
            ) { [weak self] event in
                var result: NSEvent? = event
                MainActor.assumeIsolated {
                    guard let self else { return }
                    result = self.receive(event) // Preserve owned nil consumption.
                }
                return result
            })
        }

        private func receive(_ event: NSEvent) -> NSEvent? {
            let identity = EventIdentity(event)
            if bypass.remove(identity) != nil {
                replayed.append(identity)
                print("rightclick_spike replay_delivered type=\(event.type.rawValue) number=\(event.eventNumber) window=\(event.windowNumber)")
                return event
            }
            guard originalIDs.contains(identity), event.windowNumber == window?.windowNumber,
                  event.buttonNumber == 1 else { return event }
            switch event.type {
            case .rightMouseDown:
                guard down == nil, targetRect.contains(event.locationInWindow), let context = context() else { return event }
                down = event
                recognizer = GestureDragSequenceRecognizer(configuration: .desktopHypothesis,
                    context: context, platform: .macOS, surface: .paneChrome, origin: sample(event))
            case .rightMouseDragged:
                guard down != nil, var recognizer else { return event }
                _ = recognizer.move(sample(event), currentContext: context())
                self.recognizer = recognizer
            case .rightMouseUp:
                guard let down, var recognizer else { return event }
                if context() == nil {
                    targetRefusals += 1
                    releaseResult = recognizer.cancel(.originUnavailable)?.result
                    print("rightclick_spike release=target_unavailable replay_refused=true")
                } else {
                    releaseResult = recognizer.release(sample(event), currentContext: context())?.result
                    if releaseResult == .empty { pendingReplay = (down, event) }
                    print("rightclick_spike release=\(String(describing: releaseResult))")
                }
                self.down = nil; self.recognizer = nil
            default: return event
            }
            originals.append(identity)
            print("rightclick_spike original_consumed type=\(event.type.rawValue) number=\(event.eventNumber) window=\(event.windowNumber)")
            return nil
        }

        func takeReplayPair() throws -> (NSEvent, NSEvent) {
            guard context() != nil, let pair = pendingReplay, releaseResult == .empty else {
                throw InstrumentError.replayUnavailable
            }
            pendingReplay = nil; replayRequests += 1
            bypass = Set([EventIdentity(pair.0), EventIdentity(pair.1)])
            return pair
        }

        func stop() {
            if let token { NSEvent.removeMonitor(token) }
            token = nil; down = nil; recognizer = nil; pendingReplay = nil; bypass = []
        }
    }

    private func objects(in root: NSView) -> [NSObject] {
        let walk = RightClickLocatorDiagnostic.walk(roots: [root as Any], identity: { node in
            (node as? NSObject).map { AnyHashable(ObjectIdentifier($0)) }
        }, children: { node in
            guard let object = node as? NSObject else { return [] }
            var children: [Any] = []
            if let ax = object as? any NSAccessibilityProtocol {
                children += ax.accessibilityChildren() ?? []
                children += ax.accessibilityContents() ?? []
                children += ax.accessibilityChildrenInNavigationOrder() ?? []
            } else if (object as AnyObject).accessibilityRole != nil {
                children += (object as AnyObject).accessibilityChildren?() ?? []
            }
            children += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            if let view = object as? NSView { children += view.subviews }
            return children
        })
        lastTraversal = walk.stats
        return walk.nodes.compactMap { $0 as? NSObject }
    }

    private func mountedStrip() -> (window: NSWindow, host: NSView, calls: Calls) {
        _ = NSApplication.shared
        let calls = Calls()
        // This is the actual production strip/pill contextMenu, not a recreated
        // SwiftUI menu. A nonnil move callback ensures the menu is nonempty.
        let strip = ChatTabStrip(items: [.init(id: 0, title: "Codex", agent: "codex", busy: false)],
            selected: 0, onSelect: { _ in calls.selections += 1 },
            onClose: { _ in calls.closes += 1 }, onAdd: { calls.adds += 1 },
            onMoveToOtherPane: { _ in calls.moves += 1 })
        let host = NSHostingView(rootView: strip.environment(\.accessibilityEnabled, true)
            .frame(width: 420, height: 90).background(Color(nsColor: .windowBackgroundColor)))
        host.frame = NSRect(x: 0, y: 0, width: 420, height: 90)
        let window = OffscreenWindow(contentRect: NSRect(x: -10000, y: -10000, width: 420, height: 90),
            styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.animationBehavior = .none
        window.contentView = host; window.orderFront(nil)
        return (window, host, calls)
    }

    private func fixture() throws -> Fixture {
        guard ProcessInfo.processInfo.environment["COMMANDEM_RIGHTCLICK_SPIKE"] == "1" else {
            throw XCTSkip("INCONCLUSIVE: native spike is not armed. Use COMMANDEM_RIGHTCLICK_SPIKE=1 in an isolated filtered test child with an outer deadline.")
        }
        let (window, host, calls) = mountedStrip()
        do {
            let deadline = Date().addingTimeInterval(2)
            var candidates: [(NSObject, NSRect)] = []
            repeat {
                host.layoutSubtreeIfNeeded()
                if let bitmap = host.bitmapImageRepForCachingDisplay(in: host.bounds) {
                    host.cacheDisplay(in: host.bounds, to: bitmap)
                }
                RunLoop.main.run(until: Date().addingTimeInterval(0.02))
                candidates = objects(in: host).compactMap { object in
                    let label: String?, title: String?, frame: NSRect?, role: NSAccessibility.Role?
                    if let ax = object as? any NSAccessibilityProtocol {
                        role = ax.accessibilityRole()
                        label = ax.accessibilityLabel(); title = ax.accessibilityTitle(); frame = ax.accessibilityFrame()
                    } else {
                        let ax: AnyObject = object
                        role = ax.accessibilityRole?()
                        label = ax.accessibilityLabel?(); title = ax.accessibilityTitle?(); frame = ax.accessibilityFrame?()
                    }
                    guard role == .button, label == "Codex" || title == "Codex", let frame,
                          frame.width > 0, frame.height > 0 else { return nil }
                    return (object, frame)
                }
            } while candidates.count != 1 && Date() < deadline
            guard candidates.count == 1 else {
                throw XCTSkip("INCONCLUSIVE: production pill could not be located uniquely; candidates=\(candidates.count)")
            }
            let screenRect = candidates[0].1
            let rect = window.convertFromScreen(screenRect)
            let point = NSPoint(x: rect.midX, y: rect.midY)
            guard host.hitTest(host.convert(point, from: nil)) != nil else {
                throw XCTSkip("INCONCLUSIVE: the production pill's native point does not hit the mounted host")
            }
            return Fixture(window: window, host: host, point: point, targetRect: rect, calls: calls)
        } catch {
            dispose(window); throw error
        }
    }

    private func dispose(_ window: NSWindow) {
        window.orderOut(nil); window.contentView = nil; window.close()
    }

    private func observation(_ object: NSObject) -> RightClickLocatorDiagnostic.Observation {
        let role: NSAccessibility.Role?, label: String?, title: String?, value: String?, frame: NSRect?
        if let ax = object as? any NSAccessibilityProtocol {
            role = ax.accessibilityRole(); label = ax.accessibilityLabel()
            title = ax.accessibilityTitle(); value = ax.accessibilityValue() as? String
            frame = ax.accessibilityFrame()
        } else {
            let ax: AnyObject = object
            role = ax.accessibilityRole?(); label = ax.accessibilityLabel?()
            title = ax.accessibilityTitle?()
            value = object.accessibilityAttributeValue(.value) as? String
            frame = ax.accessibilityFrame?()
        }
        return .init(button: role == .button, label: label == "Codex", title: title == "Codex",
                     value: value == "Codex",
                     positiveFrame: frame.map { $0.width > 0 && $0.height > 0 } ?? false,
                     newChatButton: role == .button && [label, title, value].contains("New chat tab"))
    }

    func testPassiveProductionPillLocatorSnapshotOnly() throws {
        guard ProcessInfo.processInfo.environment["COMMANDEM_RIGHTCLICK_LOCATOR_SNAPSHOT"] == "1" else {
            throw XCTSkip("NOT RUN: passive locator snapshot is separately unarmed.")
        }
        let (window, host, calls) = mountedStrip(); defer { dispose(window) }
        let deadline = Date().addingTimeInterval(2)
        repeat {
            host.layoutSubtreeIfNeeded()
            if let bitmap = host.bitmapImageRepForCachingDisplay(in: host.bounds) {
                host.cacheDisplay(in: host.bounds, to: bitmap)
            }
            RunLoop.main.run(until: Date().addingTimeInterval(0.02))
        } while Date() < deadline
        let rows = objects(in: host).map(observation)
        let summary = RightClickLocatorDiagnostic.Summary(observations: rows, stats: lastTraversal)
        let bytes = try summary.encoded()
        XCTAssertLessThanOrEqual(bytes.count, 2048, "fixed content-free output is bounded")
        XCTAssertEqual(calls.total, 0, "passive observation must never invoke an action")
        guard bytes.count <= 2048 else { return }
        print("rightclick_locator_snapshot \(String(decoding: bytes, as: UTF8.self))")
        // No event construction/dispatch, menu oracle, monitor, or dependent case.
        // This records an observation, never a menu-calibration/replay verdict.
    }

    private func event(_ type: NSEvent.EventType, point: NSPoint, window: NSWindow) throws -> NSEvent {
        guard window.frame.origin == NSPoint(x: -10000, y: -10000),
              !window.canBecomeKey, !window.canBecomeMain else { throw InstrumentError.windowOwnership }
        nextEventNumber += 1
        let result = try XCTUnwrap(NSEvent.mouseEvent(with: type, location: point, modifierFlags: [],
            timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: window.windowNumber,
            context: nil, eventNumber: nextEventNumber, clickCount: 1, pressure: type == .rightMouseUp ? 0 : 1))
        guard result.type == type, result.buttonNumber == 1, result.windowNumber == window.windowNumber,
              result.locationInWindow == point else { throw InstrumentError.eventIdentity }
        return result
    }

    private func checkIdentity(_ received: NSEvent, _ expected: NSEvent) throws {
        guard EventIdentity(received) == EventIdentity(expected) else { throw InstrumentError.eventIdentity }
    }

    private func sendOriginal(_ event: NSEvent) throws {
        NSApp.postEvent(event, atStart: true)
        let mask = NSEvent.EventTypeMask(rawValue: 1 << event.type.rawValue)
        if let received = NSApp.nextEvent(matching: mask, until: Date().addingTimeInterval(0.2),
                                         inMode: .default, dequeue: true) {
            try checkIdentity(received, event); NSApp.sendEvent(received)
        }
        // A nil result is accepted only when the test subsequently proves the
        // installed monitor consumed this exact original event identity.
    }

    private func sendNativePair(_ pair: (NSEvent, NSEvent)) throws {
        // Native down may enter synchronous tracking and consume the queued up.
        NSApp.postEvent(pair.1, atStart: true); NSApp.postEvent(pair.0, atStart: true)
        guard let down = NSApp.nextEvent(matching: .rightMouseDown, until: Date().addingTimeInterval(0.2),
                                         inMode: .default, dequeue: true) else {
            throw InstrumentError.expectedDownUnavailable
        }
        try checkIdentity(down, pair.0)
        // windowNumber identity alone does not prove NSApp found the native
        // window. Some synthetic NSEvents have a nil event.window. The direct
        // NSMenu positive, not a receipt from the monitor, decides calibration.
        print("rightclick_spike native_dispatch type=\(down.type.rawValue) number=\(down.eventNumber) window_number=\(down.windowNumber) event_window_matches_number=\(down.window?.windowNumber == down.windowNumber)")
        NSApp.sendEvent(down)
        // If native tracking did not consume up, deliver the exact remainder.
        if let up = NSApp.nextEvent(matching: .rightMouseUp, until: Date(),
                                   inMode: .eventTracking, dequeue: true) {
            try checkIdentity(up, pair.1); NSApp.sendEvent(up)
        }
    }

    private func directPositive(_ fixture: Fixture) throws {
        // Capture is absent. This pass-through witness records delivery without
        // changing an event or replacing the production native responder path.
        let pair = try (event(.rightMouseDown, point: fixture.point, window: fixture.window),
                        event(.rightMouseUp, point: fixture.point, window: fixture.window))
        let expected = [EventIdentity(pair.0), EventIdentity(pair.1)]
        var delivered: [EventIdentity] = []
        let witness = try XCTUnwrap(NSEvent.addLocalMonitorForEvents(matching: [.rightMouseDown, .rightMouseUp]) { event in
            MainActor.assumeIsolated {
                let identity = EventIdentity(event)
                if expected.contains(identity) { delivered.append(identity) }
            }
            return event
        })
        defer { NSEvent.removeMonitor(witness) }
        let oracle = MenuOracle(window: fixture.window); defer { oracle.stop() }
        do { try sendNativePair(pair) }
        catch {
            throw XCTSkip("INCONCLUSIVE: direct native event dispatch did not calibrate: \(error)")
        }
        oracle.awaitCompletion()
        print("rightclick_spike direct_control delivered=\(delivered.count) begin=\(oracle.matchingBegins.count) end=\(oracle.matchingEnds.count) unknown=\(oracle.unknownBegins)")
        guard oracle.oneCompleteMenu, delivered == expected, fixture.calls.total == 0 else {
            throw XCTSkip("INCONCLUSIVE: direct native positive did not calibrate; delivered=\(delivered.count), begin=\(oracle.matchingBegins.count), end=\(oracle.matchingEnds.count), unknown=\(oracle.unknownBegins), actions=\(fixture.calls.total). Dependent replay/removal/drag claims are not graded.")
        }
    }

    func testDirectUnmonitoredProductionPillBeginsAndEndsNativeMenuTracking() throws {
        let fixture = try fixture(); defer { dispose(fixture.window) }
        try directPositive(fixture)
        print("rightclick_spike verdict=PASS claim=direct_native_menu_control")
    }

    func testSwallowedPlainClickReplaysIntoProductionPillNativeMenu() throws {
        let fixture = try fixture(); defer { dispose(fixture.window) }
        try directPositive(fixture)
        let events = try [event(.rightMouseDown, point: fixture.point, window: fixture.window),
                          event(.rightMouseUp, point: fixture.point, window: fixture.window)]
        let capture = CaptureMonitor(fixture: fixture, events: events)
        try capture.install(); defer { capture.stop() }
        let oracle = MenuOracle(window: fixture.window); defer { oracle.stop() }
        for event in events { try sendOriginal(event) }
        XCTAssertEqual(capture.originals, events.map(EventIdentity.init), "actual installed capture must receive and swallow both original identities")
        XCTAssertEqual(capture.releaseResult, .empty)
        XCTAssertEqual(oracle.allBegins, 0, "swallowed originals must not open the menu before replay")
        let pair = try capture.takeReplayPair()
        try sendNativePair(pair); oracle.awaitCompletion()
        XCTAssertEqual(capture.replayRequests, 1)
        XCTAssertEqual(capture.replayed, events.map(EventIdentity.init), "one-use replay bypass must deliver both native identities")
        XCTAssertTrue(oracle.oneCompleteMenu, "calibrated native replay must begin/end the expected NSMenu object exactly once")
        XCTAssertEqual(fixture.calls.total, 0, "popup cleanup must never select an action")
        print("rightclick_spike replay_evidence delivered=\(capture.replayed.count) begin=\(oracle.matchingBegins.count) end=\(oracle.matchingEnds.count) unknown=\(oracle.unknownBegins)")
    }

    func testUnmountedCapturedTargetRefusesReplayAndStartsNoNativeMenu() throws {
        let fixture = try fixture(); defer { dispose(fixture.window) }
        try directPositive(fixture)
        let events = try [event(.rightMouseDown, point: fixture.point, window: fixture.window),
                          event(.rightMouseUp, point: fixture.point, window: fixture.window)]
        let capture = CaptureMonitor(fixture: fixture, events: events)
        try capture.install(); defer { capture.stop() }
        let oracle = MenuOracle(window: fixture.window); defer { oracle.stop() }
        try sendOriginal(events[0])
        fixture.window.contentView = NSView(frame: fixture.host.frame)
        XCTAssertNil(fixture.host.window, "negative must actually remove the captured native host")
        try sendOriginal(events[1]); oracle.observeSilence()
        XCTAssertEqual(capture.originals, events.map(EventIdentity.init))
        XCTAssertEqual(capture.targetRefusals, 1)
        XCTAssertEqual(capture.releaseResult, .cancelled(.originUnavailable))
        XCTAssertThrowsError(try capture.takeReplayPair())
        XCTAssertEqual(capture.replayRequests, 0); XCTAssertEqual(capture.replayed, [])
        XCTAssertEqual(oracle.allBegins, 0, "known-unavailable target must be a discriminating no-menu result")
        XCTAssertEqual(fixture.calls.total, 0)
        print("rightclick_spike removed_target_evidence refusals=\(capture.targetRefusals) replay_requests=\(capture.replayRequests) menu_begin=\(oracle.allBegins)")
    }

    func testRecognizedRightDragSwallowsReleaseWithoutReplayOrNativeMenu() throws {
        let fixture = try fixture(); defer { dispose(fixture.window) }
        try directPositive(fixture)
        let end = NSPoint(x: fixture.point.x + 40, y: fixture.point.y)
        let events = try [event(.rightMouseDown, point: fixture.point, window: fixture.window),
                          event(.rightMouseDragged, point: end, window: fixture.window),
                          event(.rightMouseUp, point: end, window: fixture.window)]
        let capture = CaptureMonitor(fixture: fixture, events: events)
        try capture.install(); defer { capture.stop() }
        let oracle = MenuOracle(window: fixture.window); defer { oracle.stop() }
        for event in events { try sendOriginal(event) }
        oracle.observeSilence()
        XCTAssertEqual(capture.originals, events.map(EventIdentity.init))
        guard case .recognized(let input)? = capture.releaseResult,
              case .stroke(let stroke) = input.pattern else {
            XCTFail("drag treatment must actually reach recognized release: \(String(describing: capture.releaseResult))")
            return
        }
        XCTAssertEqual(stroke.directions, [.right])
        XCTAssertThrowsError(try capture.takeReplayPair())
        XCTAssertEqual(capture.replayRequests, 0); XCTAssertEqual(capture.replayed, [])
        XCTAssertEqual(oracle.allBegins, 0, "recognized drag must exclude the production row's menu")
        XCTAssertEqual(fixture.calls.total, 0)
        print("rightclick_spike drag_evidence recognized_right=true replay_requests=\(capture.replayRequests) menu_begin=\(oracle.allBegins)")
    }
}

/// No window or native AX API is used by these synthetic dataflow controls.
final class DesktopRightClickLocatorDiagnosticTests: XCTestCase {
    private typealias Core = RightClickLocatorDiagnostic

    private func summary(_ rows: [Core.Observation], frontier: Int = 0) -> Core.Summary {
        let walk = Core.walk(roots: Array(rows.indices), identity: { AnyHashable($0) },
                             children: { _ in [] })
        var stats = walk.stats
        stats.frontier += frontier // Explicit synthetic frontier for reporter controls.
        return Core.Summary(observations: walk.nodes.map { rows[$0] }, stats: stats)
    }

    func testUniqueLabelAndTitlePositives() throws {
        for row in [Core.Observation(button: true, label: true, positiveFrame: true),
                    Core.Observation(button: true, title: true, positiveFrame: true)] {
            let result = summary([row])
            XCTAssertEqual(result.candidates, 1)
            XCTAssertEqual(result.record["unique_among_visited"] as? Bool, true)
            let bytes = try result.encoded()
            XCTAssertLessThanOrEqual(bytes.count, 2048)
            print("rightclick_locator_control healthy \(String(decoding: bytes, as: UTF8.self))")
        }
    }

    func testDisjointTextAndButtonCannotComposeCandidate() {
        let result = summary([.init(label: true, positiveFrame: true),
                              .init(button: true, positiveFrame: true)])
        XCTAssertEqual(result.candidates, 0)
        XCTAssertEqual(result.record["button_text_matches"] as? Int, 0)
    }

    func testValueOnlyRemainsRejected() {
        let result = summary([.init(button: true, value: true, positiveFrame: true)])
        XCTAssertEqual(result.candidates, 0)
        XCTAssertEqual(result.record["button_value_only_positive_frame"] as? Int, 1)
    }

    func testWrongRoleWrongTextAndNonpositiveFrame() {
        for row in [Core.Observation(label: true, positiveFrame: true),
                    Core.Observation(button: true, positiveFrame: true),
                    Core.Observation(button: true, title: true)] {
            XCTAssertEqual(summary([row]).candidates, 0)
        }
    }

    func testDuplicateCandidatesStayAmbiguous() {
        let row = Core.Observation(button: true, label: true, positiveFrame: true)
        let result = summary([row, row])
        XCTAssertEqual(result.candidates, 2)
        XCTAssertEqual(result.record["unique_among_visited"] as? Bool, false)
        XCTAssertEqual(result.record["ambiguous_among_visited"] as? Bool, true)
    }

    func testSentinelAndEmptyDoNotCertifyOSTreeCompleteness() {
        for rows in [[], [Core.Observation(button: true, newChatButton: true)]] {
            let result = summary(rows)
            XCTAssertEqual(result.candidates, 0)
            XCTAssertEqual(result.record["os_tree_completeness"] as? String, "unknown")
            XCTAssertEqual(result.record["native_cause"] as? String, "unknown")
            XCTAssertEqual(result.record["new_chat_button_present"] as? Bool, !rows.isEmpty)
        }
    }

    func testSharedTraversalPreservesFIFOAndCycles() {
        let edges = [0: [1, 1], 1: [0, 2], 2: [1]]
        let result = Core.walk(roots: [0], identity: { AnyHashable($0) }, children: { edges[$0] ?? [] })
        XCTAssertEqual(result.nodes, [0, 1, 2])
        XCTAssertEqual(result.stats.unique, 3)
        XCTAssertEqual(result.stats.duplicates, 3)
        XCTAssertEqual(result.stats.pops, 6)
        XCTAssertTrue(result.stats.exhausted)
    }

    func testCapHidesLaterCandidateWithoutCertifyingAbsence() {
        let result = Core.walk(roots: [0], limit: 1, identity: { AnyHashable($0) },
                               children: { $0 == 0 ? [1] : [] })
        let rows = result.nodes.map { id in
            Core.Observation(button: true, label: id == 1, positiveFrame: true)
        }
        let report = Core.Summary(observations: rows, stats: result.stats)
        XCTAssertEqual(report.candidates, 0)
        XCTAssertEqual(result.stats.frontier, 1)
        XCTAssertTrue(result.stats.limited)
        XCTAssertEqual(report.record["local_channels_exhausted"] as? Bool, false)
        XCTAssertEqual(report.record["os_tree_completeness"] as? String, "unknown")
    }

    func testInvalidRootsDoNotConsumeUniqueBudget() {
        let result = Core.walk(roots: [-1, 0], limit: 1,
                               identity: { $0 < 0 ? nil : AnyHashable($0) }, children: { _ in [] })
        XCTAssertEqual(result.nodes, [0])
        XCTAssertEqual(result.stats.invalid, 1)
        XCTAssertEqual(result.stats.pops, 2)
        XCTAssertTrue(result.stats.exhausted)
    }

    func testCappedUniquenessIsOnlyAmongVisitedNodes() {
        let walk = Core.walk(roots: [0], limit: 1, identity: { AnyHashable($0) },
                             children: { $0 == 0 ? [1] : [] })
        let rows = walk.nodes.map { _ in
            Core.Observation(button: true, label: true, positiveFrame: true)
        }
        let report = Core.Summary(observations: rows, stats: walk.stats)
        XCTAssertEqual(report.candidates, 1)
        XCTAssertEqual(report.record["unique_among_visited"] as? Bool, true)
        XCTAssertEqual(report.record["cap_stop"] as? Bool, true)
        XCTAssertEqual(report.record["local_channels_exhausted"] as? Bool, false)
        let complete = Core.walk(roots: [0], identity: { AnyHashable($0) },
                                 children: { $0 == 0 ? [1] : [] })
        XCTAssertEqual(complete.nodes.count, 2, "unvisited nodes can contain a second candidate")
    }

    func testReportUsesOnlyFixedKeysAndCategoricalValues() throws {
        let result = summary([.init(button: true, value: true, positiveFrame: true)], frontier: 1)
        let bytes = try result.encoded()
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: bytes) as? [String: Any])
        XCTAssertEqual(object.count, 18)
        let allowed: Set<String> = ["schema", "unique_visits", "dequeues", "duplicate_pops",
            "invalid_pops", "remaining_frontier", "local_channels_exhausted", "cap_stop",
            "text_matches", "button_text_matches", "observed_original_candidates",
            "unique_among_visited", "ambiguous_among_visited", "value_only_matches",
            "button_value_only_positive_frame", "new_chat_button_present",
            "os_tree_completeness", "native_cause"]
        XCTAssertEqual(Set(object.keys), allowed, "independent output allowlist")
        XCTAssertLessThanOrEqual(bytes.count, 2048)
        for (key, value) in object {
            if key == "os_tree_completeness" || key == "native_cause" {
                XCTAssertEqual(value as? String, "unknown")
            } else {
                XCTAssertTrue(value is NSNumber)
            }
        }
    }
}
