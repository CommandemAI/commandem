import AppKit
import Combine
import GestureContract

/// Mission 661.6: opt-in bindings for the two side ("extra") mouse buttons
/// AppKit reports via `.otherMouseDown/.../.otherMouseUp` as buttonNumber 3
/// (back) and 4 (forward) -- independent of, and off by default alongside,
/// the stroke-drawing `DesktopGestureProfile` and Mission 744's middle-button
/// drag engine. This is a second INPUT PATH onto the SAME six existing
/// actions and the SAME shared `GestureBindingResolver`, not a new gesture
/// vocabulary -- mirrors `DesktopGestureProfile`'s opt-in/persist/resolve
/// shape, just keyed by `GestureButton` instead of `GestureStroke`.
///
/// Scope, deliberately narrow: middle (button 2) is NOT bindable here.
/// Its bare click is already a decided, shipped no-op (Mission 744's C3:
/// "A plain middle-click with no drag is simply absorbed"), so there is no
/// gap left for this Mission to fill -- adding a middle-TAP binding here
/// would reopen the exact click-vs-drag ambiguity 744 deliberately avoided.
/// `GestureButton.middle` therefore never appears in `bindings`, and
/// `resolution(.middle, ...)` always reports `.unbound`.
@MainActor
final class DesktopExtraButtonProfile: ObservableObject {
    static let shared = DesktopExtraButtonProfile(defaults: .standard)
    static let changed = Notification.Name("commandem.desktopExtraButtons.changed")
    /// The only two AppKit buttonNumbers this feature claims. A mouse's
    /// third side button (sometimes reported as 5 by some drivers) is NOT
    /// in this map and is therefore never consumed -- `GestureButton` has
    /// no case for it, and claiming a number with no hardware available to
    /// verify against would be exactly the unverified-capability claim this
    /// file's trackpad sibling (DesktopExtraButtonSettings) refuses to make.
    static let backButtonNumber = 3
    static let forwardButtonNumber = 4

    struct Binding: Codable, Equatable { var button: GestureButton; var action: DesktopGestureAction; var enabled: Bool }
    private static let key = "commandem.desktopExtraButtons.v1"
    private struct Saved: Codable { var enabled: Bool; var bindings: [Binding] }
    private let defaults: UserDefaults?
    @Published private(set) var enabled = false
    @Published private(set) var bindings: [Binding]
    @Published private(set) var notice = ""
    private(set) var revision: UInt64 = 0

    static func button(forButtonNumber number: Int) -> GestureButton? {
        switch number {
        case backButtonNumber: return .back
        case forwardButtonNumber: return .forward
        default: return nil
        }
    }

    init(defaults: UserDefaults? = nil) {
        self.defaults = defaults
        bindings = Self.standard
        if let data = defaults?.data(forKey: Self.key), data.count <= 4096,
           let saved = try? JSONDecoder().decode(Saved.self, from: data),
           Set(saved.bindings.map(\.button)) == Set(Self.standard.map(\.button)),
           saved.bindings.count == Self.standard.count {
            enabled = saved.enabled
            bindings = saved.bindings
        }
    }
    /// Mirrors the left/right stroke defaults (DesktopGestureAction.
    /// defaultDirections): back feels like "previous", forward like "next"
    /// -- the same semantic the arrow strokes already chose for these two
    /// actions, so the two input paths agree by default.
    private static var standard: [Binding] {
        [Binding(button: .back, action: .previousTab, enabled: true),
         Binding(button: .forward, action: .nextTab, enabled: true)]
    }
    func setEnabled(_ value: Bool) { guard enabled != value else { return }; enabled = value; save() }
    func setButtonEnabled(_ button: GestureButton, _ value: Bool) {
        guard let index = bindings.firstIndex(where: { $0.button == button }) else { return }
        bindings[index].enabled = value; save()
    }
    func reset() { bindings = Self.standard; notice = "Default button actions restored."; save() }
    /// Unlike stroke-to-action assignment, two different buttons binding the
    /// SAME action is harmless (there is no shared draw surface to collide
    /// on), so this never refuses -- only an unknown button (not back/
    /// forward) fails.
    @discardableResult
    func assign(_ action: DesktopGestureAction, to button: GestureButton) -> Bool {
        guard let index = bindings.firstIndex(where: { $0.button == button }) else { return false }
        bindings[index].action = action
        notice = "\(button.rawValue.capitalized) button \u{2192} \(action.title)"
        save(); return true
    }
    func resolution(_ button: GestureButton, available: (DesktopGestureAction) -> Bool) -> GestureBindingResolution {
        let entries = bindings.map { binding in
            GestureBinding(input: GestureInput(platform: .macOS, surface: .paneChrome, pattern: .button(binding.button)),
                           action: ActionRef(family: .keyboardCommand, id: binding.action.rawValue), disabled: !binding.enabled)
        }
        guard let resolver = try? GestureBindingResolver(defaults: entries, overrides: []) else { return .unbound }
        return resolver.resolve(GestureInput(platform: .macOS, surface: .paneChrome, pattern: .button(button))) { _, ref in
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

/// Back/forward are pressed anywhere in the window, not drawn on one pane,
/// so dispatch always targets the PRIMARY pane/project -- never the pinned
/// second pane -- resolved the exact way Mission 744's sidebar
/// `routesPrimaryActions` case already does: through the one window-mounted
/// `DesktopGestureProjectTargetNSView` (now also carrying `primaryProject`)
/// and the matching `DesktopMiddleGestureRegionNSView.primary(in:project:)`
/// lookup. This adds no new dispatch mechanism -- it calls the exact
/// closures the stroke/drag gestures already call.
@MainActor
enum DesktopExtraButtonDispatch {
    static func available(_ action: DesktopGestureAction, in window: NSWindow) -> Bool {
        guard let target = DesktopGestureProjectTargetNSView.unique(in: window), !target.primaryProject.isEmpty else { return false }
        switch action {
        case .previousProject, .nextProject:
            return target.available(target.primaryProject, false, action == .nextProject ? 1 : -1)
        default:
            return DesktopMiddleGestureRegionNSView.primary(in: window, project: target.primaryProject)?.engine.available(action) ?? false
        }
    }
    static func perform(_ action: DesktopGestureAction, in window: NSWindow) {
        guard let target = DesktopGestureProjectTargetNSView.unique(in: window), !target.primaryProject.isEmpty else { return }
        switch action {
        case .previousProject, .nextProject:
            target.step(target.primaryProject, false, action == .nextProject ? 1 : -1)
        default:
            DesktopMiddleGestureRegionNSView.primary(in: window, project: target.primaryProject)?.engine.perform(action)
        }
    }
}

/// A fourth local-monitor event source (alongside `FindShortcutController`,
/// `ProjectSwitcherController` and Mission 744's `DesktopMiddleGestureController`),
/// scoped to AppKit buttonNumber 3/4 -- the two side buttons nothing else in
/// this codebase reads (grepped clean, mirroring 744's own middle-button
/// finding). Same consequence as 744: no click-vs-drag replay is needed,
/// because there is no competing native behavior for these buttons to
/// preserve -- an admitted press is unconditionally consumed and dispatches
/// once, on release.
///
/// `NSEvent.addLocalMonitorForEvents` only observes events already routed to
/// THIS app's own windows (never a global tap, never another app's clicks),
/// and an unbound/disabled/unavailable/unrecognized button is returned
/// UNCHANGED on `.otherMouseDown` -- never consumed -- so it keeps reaching
/// whatever native handler (a web view's own back/forward, say) would
/// otherwise see it. `profile` is injectable (defaults to the shared,
/// persisted instance) so a test can supply an isolated one, the same seam
/// `DesktopMiddleGestureRegionNSView.engine.profile` already uses.
@MainActor
final class DesktopExtraButtonController {
    static let shared = DesktopExtraButtonController()
    var profile = DesktopExtraButtonProfile.shared
    private var monitor: Any?
    private var originWindow: NSWindow?
    private var originButton: Int?

    func start() {
        guard monitor == nil else { return }
        monitor = NSEvent.addLocalMonitorForEvents(matching: [.otherMouseDown, .otherMouseDragged, .otherMouseUp]) { [weak self] event in
            var result: NSEvent? = event
            MainActor.assumeIsolated {
                guard let self else { return }
                result = self.handle(event) // nil means consumed, not a fallback event.
            }
            return result
        }
    }
    func stop() {
        originWindow = nil; originButton = nil
        if let monitor { NSEvent.removeMonitor(monitor) }
        monitor = nil
    }

    func handle(_ event: NSEvent) -> NSEvent? {
        guard let button = DesktopExtraButtonProfile.button(forButtonNumber: event.buttonNumber),
              [.otherMouseDown, .otherMouseDragged, .otherMouseUp].contains(event.type) else { return event }
        if event.type == .otherMouseDown {
            // A new down is the only event allowed to pick a new origin. A
            // lost release (no up delivered, e.g. the window closed mid-hold)
            // must never leave a stale admitted cycle for the next window.
            originWindow = nil; originButton = nil
            guard let window = eventWindow(event), eligibleAction(button, in: window) != nil else { return event }
            originWindow = window; originButton = event.buttonNumber
            return nil
        }
        guard let heldButton = originButton, heldButton == event.buttonNumber, let window = originWindow else { return event }
        // Once admitted, the whole cycle stays ours even if a later check
        // fails -- dragging/releasing in a foreign window cannot leak an
        // action there, and it cannot un-consume the already-swallowed down.
        if event.type == .otherMouseUp {
            defer { originWindow = nil; originButton = nil }
            // Eligibility (profile/gate/window/availability) is re-checked
            // fresh here, not cached from press time: a context change
            // mid-hold (the user disables the feature, the action becomes
            // unavailable, an overlay opens) fails closed into "no action"
            // rather than an action decided before the change.
            if eventWindow(event) === window, let action = eligibleAction(button, in: window) {
                DesktopExtraButtonDispatch.perform(action, in: window)
            }
        }
        return nil
    }

    private func eligibleAction(_ button: GestureButton, in window: NSWindow) -> DesktopGestureAction? {
        guard isEligible(window), let content = window.contentView,
              let gate = DesktopMiddleGestureWindowGateNSView.unique(in: content), !gate.isBlocked,
              profile.enabled else { return nil }
        let resolution = profile.resolution(button) { DesktopExtraButtonDispatch.available($0, in: window) }
        guard case .candidate(let ref) = resolution, let action = DesktopGestureAction(rawValue: ref.id) else { return nil }
        return action
    }
    private func eventWindow(_ event: NSEvent) -> NSWindow? {
        // A constructed NSEvent can have only a windowNumber. Resolve that
        // exact registered identity, never the current key or hovered window.
        let matches = MainWindowRegistry.shared.liveWindows().filter { $0.windowNumber == event.windowNumber }
        guard matches.count == 1, let match = matches.first, event.window == nil || event.window === match else { return nil }
        return match
    }
    private func isEligible(_ window: NSWindow) -> Bool {
        window.isVisible && window.attachedSheet == nil && window.sheetParent == nil
            && MainWindowRegistry.shared.liveWindows().contains(where: { $0 === window })
    }
}
