import AppKit
import Combine
import SwiftUI

/// A second event source, not a second recognizer or gesture vocabulary.
/// Separate zero-size pad instances preserve the right strip's button latch.
struct DesktopMiddleGestureRegion: NSViewRepresentable {
    @ObservedObject var profile: DesktopGestureProfile = .shared
    let paneKey: String
    let project: String
    var secondary = false
    var identity = ""
    var routesPrimaryActions = false
    var available: (DesktopGestureAction) -> Bool = { _ in false }
    var perform: (DesktopGestureAction) -> Void = { _ in }
    var originIdentity: () -> String = { "" }

    func makeNSView(context: Context) -> DesktopMiddleGestureRegionNSView {
        DesktopMiddleGestureRegionNSView()
    }
    func updateNSView(_ view: DesktopMiddleGestureRegionNSView, context: Context) {
        view.marker.paneID = "middle|" + paneKey
        view.engine.profile = profile
        view.engine.paneKey = paneKey; view.engine.project = project
        view.engine.secondary = secondary; view.engine.identity = identity
        if routesPrimaryActions {
            view.engine.available = { [weak view] action in
                DesktopMiddleGestureRegionNSView.primary(in: view?.window, project: project)?.engine.available(action) ?? false
            }
            view.engine.perform = { [weak view] action in
                DesktopMiddleGestureRegionNSView.primary(in: view?.window, project: project)?.engine.perform(action)
            }
            view.engine.originIdentity = { [weak view] in
                guard let target = DesktopMiddleGestureRegionNSView.primary(in: view?.window, project: project) else { return "unavailable" }
                return target.captureIdentity + "|" + target.engine.identity + "|" + target.engine.originIdentity()
            }
        } else {
            view.engine.available = available; view.engine.perform = perform
            view.engine.originIdentity = originIdentity
        }
        view.engine.validateOrigin()
    }
    static func dismantleNSView(_ view: DesktopMiddleGestureRegionNSView, coordinator: ()) {
        view.engine.cancel(.viewRemoved)
    }
}

@MainActor
final class DesktopMiddleGestureRegionNSView: NSView {
    let captureIdentity = UUID().uuidString
    let marker = PaneMarkerNSView()
    let engine = DesktopGesturePadNSView()
    override init(frame frameRect: NSRect) {
        super.init(frame: frameRect)
        marker.routesShortcuts = false
        marker.frame = bounds; marker.autoresizingMask = [.width, .height]
        addSubview(marker)
        // Not hidden: the existing context checks must still see its window.
        // Zero size prevents painting or intercepting ordinary native controls.
        engine.frame = .zero
        engine.nativeClick = { _ in } // An empty middle cycle is consumed, never replayed.
        addSubview(engine)
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }
    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    static func primary(in window: NSWindow?, project: String) -> DesktopMiddleGestureRegionNSView? {
        guard let content = window?.contentView else { return nil }
        let matches = PaneMarkerNSView.all(in: content, includingGestureOnly: true)
            .compactMap { $0.superview as? DesktopMiddleGestureRegionNSView }
            .filter { $0.marker.paneID == "middle|" + ChatRegistry.storageKey(for: project, secondary: false)
                && !$0.isHiddenOrHasHiddenAncestor }
        return matches.count == 1 ? matches[0] : nil
    }
}

/// Admission is window-owned: underlying pane markers remain mounted beneath
/// super-panes. Geometry alone cannot prove that the pane is exposed.
struct DesktopMiddleGestureWindowGate: NSViewRepresentable {
    let blocked: Bool
    func makeNSView(context: Context) -> DesktopMiddleGestureWindowGateNSView {
        DesktopMiddleGestureWindowGateNSView()
    }
    func updateNSView(_ view: DesktopMiddleGestureWindowGateNSView, context: Context) {
        view.blocked = blocked
    }
}
final class DesktopMiddleGestureWindowGateNSView: NSView {
    static let changed = Notification.Name("commandem.middleGestureGate.changed")
    var blocked = false {
        didSet {
            if oldValue != blocked { NotificationCenter.default.post(name: Self.changed, object: self) }
        }
    }
    var isBlocked: Bool { blocked || ProjectSwitcherState.shared.isActive }
    override func hitTest(_ point: NSPoint) -> NSView? { nil }
    static func unique(in root: NSView) -> DesktopMiddleGestureWindowGateNSView? {
        var stack = [root], gates: [DesktopMiddleGestureWindowGateNSView] = []
        while let view = stack.popLast() {
            if let gate = view as? DesktopMiddleGestureWindowGateNSView { gates.append(gate) }
            stack.append(contentsOf: view.subviews)
        }
        return gates.count == 1 ? gates[0] : nil
    }
}

@MainActor
final class DesktopMiddleGestureController {
    static let shared = DesktopMiddleGestureController()
    /// The right button draws anywhere in a chat pane (owner, 2026-12-08: the
    /// 26pt start strip is gone). It shares the middle button's region lookup,
    /// gate and engine; the only differences are the button, the event types
    /// and replaying an unmoved click to the pane's context menu.
    static let right = DesktopMiddleGestureController(button: rightButtonNumber)
    static let middleButtonNumber = 2
    static let rightButtonNumber = 1
    let button: Int
    private var types: [NSEvent.EventType] {
        button == Self.rightButtonNumber ? [.rightMouseDown, .rightMouseDragged, .rightMouseUp]
                                         : [.otherMouseDown, .otherMouseDragged, .otherMouseUp]
    }
    private var downType: NSEvent.EventType { types[0] }
    private var draggedType: NSEvent.EventType { types[1] }
    private var syncObservers: [NSObjectProtocol] = []
    init(button: Int = DesktopMiddleGestureController.middleButtonNumber) { self.button = button }
    var isInstalled: Bool { monitor != nil }
    private var monitor: Any?
    private weak var originWindow: NSWindow?
    private weak var originRegion: DesktopMiddleGestureRegionNSView?
    private weak var originGate: DesktopMiddleGestureWindowGateNSView?
    private var engine: DesktopGesturePadNSView?
    private var down: NSEvent?
    private var markerID = ""
    private var gateObserver: NSObjectProtocol?
    private var switcherObserver: AnyCancellable?

    func start() {
        guard monitor == nil else { return }
        let mask = types.reduce(NSEvent.EventTypeMask()) { $0.union(NSEvent.EventTypeMask(rawValue: 1 << $1.rawValue)) }
        monitor = NSEvent.addLocalMonitorForEvents(matching: mask) { [weak self] event in
            var result: NSEvent? = event
            MainActor.assumeIsolated {
                guard let self else { return }
                result = self.handle(event) // nil means consumed, not a fallback event.
            }
            return result
        }
    }
    /// Gestures off means zero event hooks: install only while the profile is
    /// enabled and a main window is live; remove on disable or last close.
    func syncWithProfile(_ profile: DesktopGestureProfile = .shared) {
        if syncObservers.isEmpty {
            let center = NotificationCenter.default
            for name in [DesktopGestureProfile.changed, NSWindow.willCloseNotification] {
                syncObservers.append(center.addObserver(forName: name, object: nil, queue: .main) { [weak self] note in
                    MainActor.assumeIsolated {
                        guard let self else { return }
                        let closing = note.name == NSWindow.willCloseNotification ? note.object as? NSWindow : nil
                        self.apply(profile, excluding: closing)
                    }
                })
            }
        }
        apply(profile, excluding: nil)
    }
    private func apply(_ profile: DesktopGestureProfile, excluding closing: NSWindow?) {
        let live = MainWindowRegistry.shared.liveWindows().contains { $0 !== closing }
        if profile.enabled && live { start() } else { stop() }
    }

    func stop() {
        retireOrigin()
        if let monitor { NSEvent.removeMonitor(monitor) }
        monitor = nil
    }

    func handle(_ event: NSEvent) -> NSEvent? {
        guard event.buttonNumber == button, types.contains(event.type) else { return event }
        if event.type == downType {
            // A new down is the only event allowed to choose a new origin.
            // A lost release must never dispatch or leave the old key monitor.
            retireOrigin()
            guard let window = eventWindow(event), isEligible(window), let content = window.contentView,
                  let gate = DesktopMiddleGestureWindowGateNSView.unique(in: content), !gate.isBlocked,
                  let region = region(at: event.locationInWindow, in: window), region.engine.profile.enabled else { return event }
            originWindow = window; originRegion = region; originGate = gate
            engine = region.engine; down = event; markerID = region.marker.paneID
            gateObserver = NotificationCenter.default.addObserver(
                forName: DesktopMiddleGestureWindowGateNSView.changed, object: gate, queue: .main
            ) { [weak self] _ in
                MainActor.assumeIsolated { self?.engine?.cancel(.contextChanged) }
            }
            // React to the published transition itself. Rereading isActive
            // here sees the old value, and mouse samples can miss a whole HUD.
            switcherObserver = ProjectSwitcherState.shared.$isActive.dropFirst().removeDuplicates().sink { [weak self] _ in
                MainActor.assumeIsolated { self?.engine?.cancel(.contextChanged) }
            }
            if button == Self.rightButtonNumber {
                region.engine.nativeClick = { [weak self] down in self?.replayClick(down) }
            }
            region.engine.rightMouseDown(with: event)
            return nil
        }
        guard down != nil, let engine else { return event }
        if eventWindow(event) !== originWindow { engine.cancel(.windowChanged) }
        else if !originIsCurrent() { engine.cancel(.originUnavailable) }
        engine.validateOrigin()
        if event.type == draggedType { engine.rightMouseDragged(with: event) }
        else {
            // The unchanged engine's release always runs its private cleanup,
            // including a terminal/cancelled cycle or a foreign-window up.
            engine.rightMouseUp(with: event)
            clearOrigin()
        }
        // Once admitted, the entire button cycle stays ours, even if cancelled.
        return nil
    }

    /// An unmoved right click was consumed at mouse-down; hand it to the view
    /// under the pointer so its normal context menu opens.
    private func replayClick(_ down: NSEvent) {
        guard let content = originWindow?.contentView else { return }
        let point = content.superview?.convert(down.locationInWindow, from: nil) ?? down.locationInWindow
        let target = content.hitTest(point)
        target?.rightMouseDown(with: down)
    }

    private func eventWindow(_ event: NSEvent) -> NSWindow? {
        // A constructed NSEvent can have only a windowNumber. Resolve that
        // exact registered identity, never the current key or hovered window.
        let matches = MainWindowRegistry.shared.liveWindows().filter { $0.windowNumber == event.windowNumber }
        guard matches.count == 1, let match = matches.first,
              event.window == nil || event.window === match else { return nil }
        return match
    }

    private func isEligible(_ window: NSWindow) -> Bool {
        window.isVisible && window.attachedSheet == nil && window.sheetParent == nil
            && MainWindowRegistry.shared.liveWindows().contains(where: { $0 === window })
    }
    private func region(at point: NSPoint, in window: NSWindow) -> DesktopMiddleGestureRegionNSView? {
        guard let content = window.contentView else { return nil }
        let matches = PaneMarkerNSView.all(in: content, includingGestureOnly: true)
            .compactMap { $0.superview as? DesktopMiddleGestureRegionNSView }
            .filter { region in
                let marker = region.marker
                return region.window === window && !region.isHiddenOrHasHiddenAncestor
                    && marker.paneID.hasPrefix("middle|") && marker.bounds.width > 0 && marker.bounds.height > 0
                    && marker.convert(marker.bounds, to: nil).contains(point)
            }.sorted { $0.marker.bounds.width * $0.marker.bounds.height < $1.marker.bounds.width * $1.marker.bounds.height }
        guard let first = matches.first else { return nil }
        if matches.count > 1,
           first.marker.bounds.width * first.marker.bounds.height == matches[1].marker.bounds.width * matches[1].marker.bounds.height {
            return nil // Ambiguous geometry must not choose an arbitrary pane.
        }
        return first
    }
    private func originIsCurrent() -> Bool {
        guard let window = originWindow, isEligible(window), let content = window.contentView,
              let region = originRegion, region.window === window, !region.isHiddenOrHasHiddenAncestor,
              region.marker.paneID == markerID, region.engine === engine, region.engine.profile.enabled,
              let gate = originGate, gate.window === window,
              DesktopMiddleGestureWindowGateNSView.unique(in: content) === gate, !gate.isBlocked else { return false }
        return true
    }
    private func retireOrigin() {
        if let engine, let down {
            engine.cancel(.lostRelease)
            engine.rightMouseUp(with: down)
        }
        clearOrigin()
    }
    private func clearOrigin() {
        if button == Self.rightButtonNumber { engine?.nativeClick = { _ in } }
        if let gateObserver { NotificationCenter.default.removeObserver(gateObserver) }
        gateObserver = nil; switcherObserver = nil
        originWindow = nil; originRegion = nil; originGate = nil
        engine = nil; down = nil; markerID = ""
    }
}
