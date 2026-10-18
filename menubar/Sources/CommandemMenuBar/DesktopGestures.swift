import AppKit
import Combine
import SwiftUI
import GestureContract

/// Six local UI actions only. No command strings, provider dispatch or approvals.
enum DesktopGestureAction: String, CaseIterable, Codable, Identifiable {
    case previousTab = "previousChatTab", nextTab = "nextChatTab"
    case previousProject = "previousVisibleProject", nextProject = "nextVisibleProject"
    case closeTab = "closeCurrentTab", undoCloseTab = "undoClosedTab"
    var id: String { rawValue }
    var title: String { KBCommandAction.all.first(where: { $0.id == rawValue })?.title ?? "Unavailable" }
    /// "⌘]" when the matching command also has a keyboard shortcut, else
    /// the "no shortcut" sentinel -- most of these six have none by default,
    /// which is itself useful: it tells the user this gesture doesn't
    /// duplicate an existing key chord.
    var shortcutHint: String { KBShortcutHint.display(forCommandID: rawValue) ?? KBShortcutHint.unassigned }
    var defaultDirections: [GestureDirection] {
        switch self {
        case .previousTab: return [.left]
        case .nextTab: return [.right]
        case .previousProject: return [.up]
        case .nextProject: return [.down]
        case .closeTab: return [.down, .right]
        case .undoCloseTab: return [.up, .left]
        }
    }
}

/// The live desktop profile is explicit and separate from inert file inspection.
/// Only canonical strokes and these six actions can be activated.
@MainActor
final class DesktopGestureProfile: ObservableObject {
    static let shared = DesktopGestureProfile(defaults: .standard)
    static let changed = Notification.Name("commandem.desktopGestures.changed")
    struct Binding: Codable, Equatable {
        var action: DesktopGestureAction
        var stroke: GestureStroke
        var enabled: Bool
    }
    private static let key = "commandem.desktopGestures.v1"
    private struct Saved: Codable { var enabled: Bool; var bindings: [Binding] }
    private let defaults: UserDefaults?
    @Published private(set) var enabled = false
    @Published private(set) var bindings: [Binding]
    @Published private(set) var notice = ""
    private(set) var revision: UInt64 = 0

    init(defaults: UserDefaults? = nil) {
        self.defaults = defaults
        bindings = Self.standard
        if let data = defaults?.data(forKey: Self.key), data.count <= 16384,
           let saved = try? JSONDecoder().decode(Saved.self, from: data),
           saved.bindings.count == DesktopGestureAction.allCases.count,
           Set(saved.bindings.map(\.action)).count == DesktopGestureAction.allCases.count,
           Set(saved.bindings.map(\.stroke)).count == saved.bindings.count {
            enabled = saved.enabled
            bindings = saved.bindings
        }
    }
    private static var standard: [Binding] {
        DesktopGestureAction.allCases.map {
            Binding(action: $0, stroke: try! GestureStroke(directions: $0.defaultDirections), enabled: true)
        }
    }
    static func arrows(_ stroke: GestureStroke) -> String {
        stroke.directions.map { switch $0 {
        case .left: return "←"; case .right: return "→"; case .up: return "↑"; case .down: return "↓"
        } }.joined(separator: " ")
    }
    static func letters(_ stroke: GestureStroke) -> String {
        stroke.directions.map { String($0.rawValue.prefix(1)).uppercased() }.joined()
    }
    func setEnabled(_ value: Bool) { guard enabled != value else { return }; enabled = value; save() }
    func setActionEnabled(_ action: DesktopGestureAction, _ value: Bool) {
        guard let index = bindings.firstIndex(where: { $0.action == action }) else { return }
        bindings[index].enabled = value; save()
    }
    func reset() { bindings = Self.standard; notice = "Default strokes restored."; save() }
    @discardableResult
    func assign(_ directions: [GestureDirection], to action: DesktopGestureAction, swap: Bool = false) -> Bool {
        guard let stroke = try? GestureStroke(directions: directions),
              let index = bindings.firstIndex(where: { $0.action == action }) else {
            notice = "Use 1–4 directions (L, R, U, D), without consecutive repeats."; return false
        }
        if let conflict = bindings.firstIndex(where: { $0.stroke == stroke && $0.action != action }) {
            guard swap else { notice = "Already bound to \(bindings[conflict].action.title). Use Swap to exchange strokes."; return false }
            bindings[conflict].stroke = bindings[index].stroke
        }
        bindings[index].stroke = stroke
        notice = "Active: \(action.title) · \(Self.arrows(stroke))"
        save(); return true
    }
    func resolution(_ directions: [GestureDirection], available: (DesktopGestureAction) -> Bool) -> GestureBindingResolution {
        guard let stroke = try? GestureStroke(directions: directions) else { return .unbound }
        let entries = bindings.map { binding in
            GestureBinding(input: GestureInput(platform: .macOS, surface: .paneChrome, pattern: .stroke(binding.stroke)),
                           action: ActionRef(family: .keyboardCommand, id: binding.action.rawValue), disabled: !binding.enabled)
        }
        guard let resolver = try? GestureBindingResolver(defaults: entries, overrides: []) else { return .unbound }
        return resolver.resolve(GestureInput(platform: .macOS, surface: .paneChrome, pattern: .stroke(stroke))) { _, ref in
            guard ref.family == .keyboardCommand, let action = DesktopGestureAction(rawValue: ref.id),
                  KBCommandAction.all.contains(where: { $0.id == ref.id }) else { return .unknownAction }
            return available(action) ? nil : .actionUnavailable
        }
    }
    private func save() {
        revision &+= 1
        if let data = try? JSONEncoder().encode(Saved(enabled: enabled, bindings: bindings)) { defaults?.set(data, forKey: Self.key) }
        NotificationCenter.default.post(name: Self.changed, object: self)
    }
}

/// The window owns project order and selection, including the pinned second pane.
/// An origin-specific callback avoids broadcasting actions to other windows.
struct DesktopGestureProjectTarget: NSViewRepresentable {
    let identity: String
    var primaryProject: String = ""
    let available: (String, Bool, Int) -> Bool
    let step: (String, Bool, Int) -> Void
    func makeNSView(context: Context) -> DesktopGestureProjectTargetNSView { DesktopGestureProjectTargetNSView() }
    func updateNSView(_ view: DesktopGestureProjectTargetNSView, context: Context) {
        view.identity = identity; view.primaryProject = primaryProject; view.available = available; view.step = step
    }
}
final class DesktopGestureProjectTargetNSView: NSView {
    var identity = ""
    /// The window's currently selected (primary-pane) project NAME, kept
    /// fresh by SwiftUI on every `selection` change -- independent of
    /// `identity`, which is a packed cancellation key, not a readable
    /// project name. Added for Mission 661.6: a plain AppKit controller with
    /// no SwiftUI state access (extra mouse buttons are pressed anywhere,
    /// not drawn on one pane) resolves "which project is primary right now"
    /// the same way the sidebar's routesPrimaryActions middle-gesture region
    /// already does, via this one additive field.
    var primaryProject = ""
    var available: (String, Bool, Int) -> Bool = { _, _, _ in false }
    var step: (String, Bool, Int) -> Void = { _, _, _ in }
    override func hitTest(_ point: NSPoint) -> NSView? { nil }
    static func unique(in window: NSWindow?) -> DesktopGestureProjectTargetNSView? {
        guard let root = window?.contentView else { return nil }
        var stack = [root], targets: [DesktopGestureProjectTargetNSView] = []
        while let view = stack.popLast() {
            if let target = view as? DesktopGestureProjectTargetNSView, !target.isHiddenOrHasHiddenAncestor { targets.append(target) }
            stack.append(contentsOf: view.subviews)
        }
        return targets.count == 1 ? targets[0] : nil
    }
}

struct DesktopGesturePad: NSViewRepresentable {
    @ObservedObject var profile: DesktopGestureProfile = .shared
    let paneKey: String
    let project: String
    let secondary: Bool
    let identity: String
    var practice = false
    var available: (DesktopGestureAction) -> Bool = { _ in true }
    var perform: (DesktopGestureAction) -> Void = { _ in }
    var recorded: ([GestureDirection]) -> Void = { _ in }
    var originIdentity: () -> String = { "" }
    func makeNSView(context: Context) -> DesktopGesturePadNSView { DesktopGesturePadNSView() }
    func updateNSView(_ view: DesktopGesturePadNSView, context: Context) {
        view.profile = profile; view.paneKey = paneKey; view.project = project; view.secondary = secondary
        view.identity = identity; view.practice = practice; view.available = available
        view.perform = perform; view.recorded = recorded; view.originIdentity = originIdentity
        view.validateOrigin(); view.needsDisplay = true
    }
    static func dismantleNSView(_ view: DesktopGesturePadNSView, coordinator: ()) { view.cancel(.viewRemoved) }
}

/// Optional observation of the actual engine cycle; observers never dispatch.
/// Cycle identity belongs to accepted DOWN, not the current pane after a rebind.
struct DesktopGestureCycleObservation {
    enum Event {
        case started(InvocationContext)
        case terminal(GestureRelease)
    }
    let cycle: UInt64
    let event: Event
}

/// Only this visible pane-chrome strip owns secondary-button capture. Ordinary
/// controls/editors/transcripts never participate in this view's hit region.
@MainActor
final class DesktopGesturePadNSView: NSView {
    var profile = DesktopGestureProfile.shared
    var paneKey = "", project = "", identity = ""
    var secondary = false, practice = false
    var available: (DesktopGestureAction) -> Bool = { _ in true }
    var perform: (DesktopGestureAction) -> Void = { _ in }
    var recorded: ([GestureDirection]) -> Void = { _ in }
    var originIdentity: () -> String = { "" }
    // Native menu callback is a fixture seam; production forwards the untouched click.
    var nativeClick: ((NSEvent) -> Void)?
    private(set) var previewText = ""
    private let viewID = UUID().uuidString
    private var recognizer: GestureDragSequenceRecognizer?
    private var down: NSEvent?
    private weak var projectTarget: DesktopGestureProjectTargetNSView?
    private var overlay: DesktopGestureOverlay?
    private var keyMonitor: Any?
    private var observers: [NSObjectProtocol] = []
    private var timer: Timer?
    private var terminal = false
    private var didDraw = false
    /// Historical stroke observation; active/current ownership is checked separately.
    var hasDrawnStroke: Bool { didDraw }
    private var lastDirections: [GestureDirection] = []
    private var previewAction: DesktopGestureAction?
    // Nil preserves the existing middle/strip callback behavior. The adapter
    // receives actual results, never a classification inferred from UI text.
    var cycleObserver: ((DesktopGestureCycleObservation) -> Void)?
    private var nextObservationCycle: UInt64 = 0
    private var observedCycle: ObservedCycle?

    @MainActor
    private final class ObservedCycle {
        let id: UInt64
        let observer: (DesktopGestureCycleObservation) -> Void
        private var firstTerminal: GestureRelease?
        private var terminalDelivered = false
        var releaseDeferrals = 0
        init(id: UInt64, observer: @escaping (DesktopGestureCycleObservation) -> Void) {
            self.id = id; self.observer = observer
        }
        func latch(_ result: GestureRelease) {
            // Release can dispatch a callback that synchronously calls cancel;
            // the local recognizer copy may not yet be stored. First wins.
            if firstTerminal == nil { firstTerminal = result }
        }
        func notifyIfReady() {
            guard releaseDeferrals == 0, !terminalDelivered, let firstTerminal else { return }
            terminalDelivered = true // Before observer reentrancy.
            observer(DesktopGestureCycleObservation(cycle: id, event: .terminal(firstTerminal)))
        }
    }
    private func beginObservation(context: InvocationContext) {
        guard let cycleObserver else { observedCycle = nil; return }
        nextObservationCycle &+= 1
        let cycle = ObservedCycle(id: nextObservationCycle, observer: cycleObserver)
        observedCycle = cycle
        cycle.observer(DesktopGestureCycleObservation(cycle: cycle.id, event: .started(context)))
    }

    override func draw(_ dirtyRect: NSRect) {
        // A user who never turned gestures on, and isn't practicing, gets no
        // function from this strip (rightMouseDown below passes straight to
        // super): paint nothing rather than tint every pane's bottom edge
        // for a feature that is off. The 26pt layout reservation itself
        // (CommandemWindow.swift) is unchanged -- a separate, larger change.
        guard profile.enabled || practice else {
            setAccessibilityElement(false); setAccessibilityLabel(nil)
            return
        }
        NSColor.controlBackgroundColor.withAlphaComponent(0.5).setFill(); bounds.fill()
        guard practice else {
            // Keep the trackpad/right-button capture surface, without burning
            // stale gesture instructions into every pane's status chrome.
            setAccessibilityElement(false); setAccessibilityLabel(nil)
            return
        }
        let hint = "Right-drag to practice / record · no actions run"
        (hint as NSString).draw(in: bounds.insetBy(dx: 10, dy: 4), withAttributes: [
            .font: NSFont.systemFont(ofSize: 11), .foregroundColor: NSColor.secondaryLabelColor])
        setAccessibilityElement(true); setAccessibilityRole(.group); setAccessibilityLabel(hint)
    }
    private func context() -> InvocationContext? {
        guard let window, window.attachedSheet == nil, window.sheetParent == nil,
              !isHiddenOrHasHiddenAncestor,
              projectTarget == nil || projectTarget?.window === window else { return nil }
        return InvocationContext(windowID: String(window.windowNumber), viewID: viewID,
            paneID: paneKey, projectID: project,
            sessionID: identity + "|" + originIdentity() + "|" + (projectTarget?.identity ?? ""),
            contextRevision: 0, bindingRevision: profile.revision)
    }
    private func sample(_ event: NSEvent) -> GestureSample {
        GestureSample(x: Double(event.locationInWindow.x), y: Double(event.locationInWindow.y), timestamp: event.timestamp)
    }
    override func rightMouseDown(with event: NSEvent) {
        guard profile.enabled || practice else { super.rightMouseDown(with: event); return }
        // A fresh native down proves a new button cycle after a lost release.
        // Retire the prior owned sequence; it can never dispatch or open a menu.
        if down != nil { cancel(.lostRelease); finish() }
        projectTarget = DesktopGestureProjectTargetNSView.unique(in: window)
        guard let origin = context(), let content = window?.contentView, event.windowNumber == window?.windowNumber else { return }
        down = event; terminal = false; didDraw = false; lastDirections = []; previewAction = nil
        recognizer = GestureDragSequenceRecognizer(configuration: .desktopHypothesis, context: origin,
            platform: .macOS, surface: .paneChrome, origin: sample(event))
        let overlay = DesktopGestureOverlay(frame: content.bounds)
        overlay.autoresizingMask = [.width, .height]
        // Read once per gesture (a draw is a few seconds at most); the
        // accessibility appearance controls are in Settings → Input.
        overlay.feedbackAppearance = DesktopGestureFeedbackPrefs.appearance()
        content.addSubview(overlay); self.overlay = overlay
        previewText = "Draw a gesture · release to act · Esc cancels"; overlay.label = previewText
        keyMonitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak self] event in
            MainActor.assumeIsolated { guard let self else { return event }; return self.handleKey(event) }
        }
        for name in [NSWindow.didResignKeyNotification, NSApplication.didResignActiveNotification, DesktopGestureProfile.changed] {
            observers.append(NotificationCenter.default.addObserver(forName: name, object: nil, queue: .main) { [weak self] notification in
                MainActor.assumeIsolated {
                    guard let self else { return }
                    if name == DesktopGestureProfile.changed {
                        if let model = notification.object as? DesktopGestureProfile, model === self.profile { self.cancel(.bindingsChanged) }
                    } else if name == NSApplication.didResignActiveNotification || (notification.object as? NSWindow) === self.window {
                        self.cancel(.windowDeactivated)
                    }
                }
            })
        }
        timer = Timer.scheduledTimer(withTimeInterval: 0.1, repeats: true) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self, !self.terminal, var recognizer = self.recognizer else { return }
                let result = recognizer.advanceClock(to: ProcessInfo.processInfo.systemUptime, currentContext: self.context())
                self.recognizer = recognizer
                if let result {
                    // advanceClock already emitted this real terminal result;
                    // the cleanup cancel below may return nil. Keep its reason.
                    self.observedCycle?.latch(result)
                    self.cancel(.timeout)
                }
            }
        }
        beginObservation(context: origin)
    }
    override func rightMouseDragged(with event: NSEvent) {
        guard down != nil, !terminal, var recognizer else { return }
        guard event.windowNumber == window?.windowNumber else { cancel(.windowChanged); return }
        let result = recognizer.move(sample(event), currentContext: context())
        self.recognizer = recognizer
        if let result {
            observedCycle?.latch(result) // move already emitted the actual result.
            cancel(.platformCancelled); return
        }
        lastDirections = recognizer.directions
        didDraw = didDraw || !lastDirections.isEmpty
        updatePreview()
    }
    func handleKey(_ event: NSEvent) -> NSEvent? {
        guard down != nil, !terminal, event.type == .keyDown, event.keyCode == 53,
              event.windowNumber == window?.windowNumber else { return event }
        cancel(.escape); return nil
    }
    private func canPerform(_ action: DesktopGestureAction) -> Bool {
        if practice { return true }
        switch action {
        case .previousProject, .nextProject:
            return projectTarget?.available(project, secondary, action == .nextProject ? 1 : -1) ?? false
        default: return available(action)
        }
    }
    private func updatePreview() {
        guard let recognizer, !terminal else { return }
        previewAction = nil
        switch profile.resolution(recognizer.directions, available: canPerform) {
        case .candidate(let ref):
            previewAction = DesktopGestureAction(rawValue: ref.id)
            previewText = (DesktopGestureAction(rawValue: ref.id)?.title ?? "Unavailable")
                + (practice ? " · practice only" : (secondary ? " · right pane" : " · left pane"))
        case .unbound: previewText = recognizer.directions.isEmpty ? "Draw a gesture · Esc cancels" : "No matching gesture · release cancels"
        case .unavailable(let reason): previewText = reason == .disabledBinding ? "Gesture disabled · release cancels" : "Action unavailable · release cancels"
        }
        overlay?.label = previewText
        overlay?.points = recognizer.visualPoints
        overlay?.needsDisplay = true
    }
    override func rightMouseUp(with event: NSEvent) {
        guard let down else { return }
        let cycle = observedCycle
        cycle?.releaseDeferrals += 1
        defer {
            finish()
            cycle?.releaseDeferrals -= 1
            cycle?.notifyIfReady() // Native restoration only after cleanup.
        }
        guard !terminal, var recognizer, event.windowNumber == window?.windowNumber else { return }
        let result = recognizer.release(sample(event), currentContext: context())
        guard let result else { return }
        cycle?.latch(result) // BEFORE nativeClick/perform and possible reentry.
        switch result.result {
        case .empty:
            if !didDraw {
                if let nativeClick { nativeClick(down) } else { super.rightMouseDown(with: down) }
            }
        case .recognized(let input):
            guard case .stroke(let stroke) = input.pattern else { return }
            if practice { recorded(stroke.directions); return }
            guard profile.enabled, didDraw, stroke.directions == lastDirections,
                  case .candidate(let ref) = profile.resolution(stroke.directions, available: canPerform),
                  let action = DesktopGestureAction(rawValue: ref.id), action == previewAction else { return }
            switch action {
            case .previousProject, .nextProject:
                projectTarget?.step(project, secondary, action == .nextProject ? 1 : -1)
            default: perform(action)
            }
        case .cancelled, .rejected: break
        }
    }
    func validateOrigin() {
        guard let recognizer, down != nil, !terminal else { return }
        if let reason = recognizer.context.cancellationReason(comparedTo: context()) { cancel(reason) }
    }
    func cancel(_ reason: GestureCancellationReason) {
        guard down != nil else { return }
        let cycle = observedCycle
        terminal = true
        if let result = recognizer?.cancel(reason) { cycle?.latch(result) }
        previewText = ""; previewAction = nil; overlay?.removeFromSuperview(); overlay = nil
        timer?.invalidate(); timer = nil
        // Retained button/key latch is intentionally not called fully finished.
        // A reentrant release defers this observer until its cleanup returns.
        cycle?.notifyIfReady()
        // Keep the original-button latch until its release. Late drags cannot
        // resurrect the action or reinterpret this owned sequence as a click.
    }
    private func finish() {
        timer?.invalidate(); timer = nil
        if let keyMonitor { NSEvent.removeMonitor(keyMonitor) }; keyMonitor = nil
        observers.forEach { NotificationCenter.default.removeObserver($0) }; observers = []
        overlay?.removeFromSuperview(); overlay = nil
        projectTarget = nil; down = nil; recognizer = nil; previewText = ""; terminal = false; lastDirections = []
    }
    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        if window == nil { cancel(.viewRemoved); finish() }
    }
}

/// Native feedback does not invalidate the transcript or pane SwiftUI graph.
/// No animation of its own (it is drawn fresh each frame, not transitioned
/// in/out), so there is nothing here for Reduce Motion to gate; the
/// accessibility controls that DO apply -- visibility, size, contrast --
/// come from `feedbackAppearance`, set once per gesture by the caller.
/// (Named to avoid NSView's own `appearance: NSAppearance?` property --
/// shadowing it with an incompatible type is a compile error, not a warning.)
private final class DesktopGestureOverlay: NSView {
    var label = ""
    var points: [GesturePoint] = []
    var feedbackAppearance = DesktopGestureFeedbackAppearance.default
    override func hitTest(_ point: NSPoint) -> NSView? { nil }
    override func draw(_ dirtyRect: NSRect) {
        // Accessibility label stays even when the visual is turned off --
        // VoiceOver narration and "paint nothing" are independent channels.
        setAccessibilityElement(true); setAccessibilityRole(.staticText); setAccessibilityLabel(label)
        guard feedbackAppearance.visible else { return }
        let path = NSBezierPath(); path.lineWidth = feedbackAppearance.strokeWidth
        for (index, point) in points.enumerated() {
            let p = convert(NSPoint(x: point.x, y: point.y), from: nil)
            if index == 0 { path.move(to:p) } else { path.line(to:p) }
        }
        NSColor.controlAccentColor.setStroke(); path.stroke()
        let size = feedbackAppearance.boxSize
        let box = NSRect(x: max(8, (bounds.width - size.width)/2), y: max(8, bounds.height - size.height - 16),
                          width: min(size.width, bounds.width - 16), height: size.height)
        NSColor.windowBackgroundColor.withAlphaComponent(feedbackAppearance.backgroundAlpha).setFill()
        let roundedBox = NSBezierPath(roundedRect:box,xRadius:8,yRadius:8)
        roundedBox.fill()
        if feedbackAppearance.borderWidth > 0 {
            NSColor.labelColor.setStroke(); roundedBox.lineWidth = feedbackAppearance.borderWidth; roundedBox.stroke()
        }
        (label as NSString).draw(in: box.insetBy(dx:10,dy:10), withAttributes:[
            .font:NSFont.systemFont(ofSize:feedbackAppearance.labelFontSize,weight:.semibold), .foregroundColor:NSColor.labelColor])
    }
}
