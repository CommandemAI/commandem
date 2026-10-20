import AppKit
import SwiftUI

/// Ordering, rather than key-window status, lets two visible windows read.
/// Ordinary occlusion is deliberately not a gate: covering a window does not
/// relinquish its reader. Tray hiding, app hiding and minimization do.
enum ProjectNewsVisibilityPolicy {
    case orderedWindow
    /// Explicit fixture escape hatch for an attached, unordered snapshot host.
    /// Still honors hidden ancestors and detachment. Never production evidence.
    case attachedForTesting

    func permits(attached: Bool, windowVisible: Bool, miniaturized: Bool,
                 applicationHidden: Bool, hiddenAncestor: Bool) -> Bool {
        guard attached, !hiddenAncestor else { return false }
        switch self {
        case .orderedWindow:
            return windowVisible && !miniaturized && !applicationHidden
        case .attachedForTesting:
            return true
        }
    }
}

/// Observation only. The leaf's controller owns project generations and leases.
/// Visibility is deferred so native mount/update never publishes SwiftUI state.
/// Dismantle is separate and synchronous so cancellation can release resources
/// even when the main queue has not delivered a pending visibility transition.
struct ProjectNewsVisibilityProbe: NSViewRepresentable {
    var policy: ProjectNewsVisibilityPolicy = .orderedWindow
    let onVisibility: @MainActor (Bool) -> Void
    let onDismantle: @MainActor () -> Void

    func makeNSView(context: Context) -> ProjectNewsVisibilityNSView {
        let view = ProjectNewsVisibilityNSView(policy: policy, onVisibility: onVisibility,
                                              onDismantle: onDismantle)
        ProjectNewsLifecycleTrace.record("probe.make", owner: view)
        return view
    }

    func updateNSView(_ view: ProjectNewsVisibilityNSView, context: Context) {
        ProjectNewsLifecycleTrace.record("probe.update", owner: view)
        view.configure(policy: policy, onVisibility: onVisibility,
                       onDismantle: onDismantle)
    }

    static func dismantleNSView(_ view: ProjectNewsVisibilityNSView, coordinator: ()) {
        view.dismantle()
    }
}

@MainActor
final class ProjectNewsVisibilityNSView: NSView {
    private var policy: ProjectNewsVisibilityPolicy
    private var onVisibility: (@MainActor (Bool) -> Void)?
    private var onDismantle: (@MainActor () -> Void)?
    private let center: NotificationCenter
    private let applicationHidden: @MainActor () -> Bool
    private var appObservers: [NSObjectProtocol] = []
    private var windowObservers: [NSObjectProtocol] = []
    private var windowObservations: [NSKeyValueObservation] = []
    private var ancestorObservations: [NSKeyValueObservation] = []
    private weak var observedWindow: NSWindow?
    private weak var closingWindow: NSWindow?
    private var windowGeneration: UInt64 = 0
    private var incarnation: UInt64 = 0
    private var pending: DispatchWorkItem?
    private var lastDelivered: Bool?
    private var dismantled = false

    init(policy: ProjectNewsVisibilityPolicy = .orderedWindow,
         center: NotificationCenter = .default,
         applicationHidden: @escaping @MainActor () -> Bool = { NSApp?.isHidden ?? false },
         onVisibility: @escaping @MainActor (Bool) -> Void,
         onDismantle: @escaping @MainActor () -> Void) {
        self.policy = policy
        self.center = center
        self.applicationHidden = applicationHidden
        self.onVisibility = onVisibility
        self.onDismantle = onDismantle
        super.init(frame: .zero)
        for name in [NSApplication.didHideNotification, NSApplication.didUnhideNotification] {
            appObservers.append(center.addObserver(forName: name, object: nil, queue: .main) {
                [weak self] _ in
                MainActor.assumeIsolated { self?.scheduleDelivery() }
            })
        }
        scheduleDelivery()
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) is unsupported") }

    deinit {
        pending?.cancel()
        for observer in appObservers + windowObservers { center.removeObserver(observer) }
        // NSKeyValueObservation also invalidates on release. No lease lives
        // here; SwiftUI's synchronous dismantle callback owns its release.
    }

    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    func configure(policy: ProjectNewsVisibilityPolicy,
                   onVisibility: @escaping @MainActor (Bool) -> Void,
                   onDismantle: @escaping @MainActor () -> Void) {
        guard !dismantled else { return }
        self.policy = policy
        self.onVisibility = onVisibility
        self.onDismantle = onDismantle
        scheduleDelivery()
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        ProjectNewsLifecycleTrace.record("probe.window", owner: self, detail: "attached=\(window != nil)")
        guard !dismantled else { return }
        bindWindow()
        bindAncestors()
        scheduleDelivery()
    }

    override func viewDidMoveToSuperview() {
        super.viewDidMoveToSuperview()
        guard !dismantled else { return }
        bindAncestors()
        scheduleDelivery()
    }

    override func viewDidHide() {
        super.viewDidHide()
        guard !dismantled else { return }
        bindAncestors()
        scheduleDelivery()
    }

    override func viewDidUnhide() {
        super.viewDidUnhide()
        guard !dismantled else { return }
        bindAncestors()
        scheduleDelivery()
    }

    private func bindWindow() {
        guard observedWindow !== window else { return }
        windowGeneration &+= 1
        for observer in windowObservers { center.removeObserver(observer) }
        windowObservers.removeAll()
        windowObservations.removeAll()
        observedWindow = window
        closingWindow = nil
        guard let window else { return }
        let generation = windowGeneration
        // The SDK has no public ordered-on/off notification. KVO observes the
        // ordering predicate; documented occlusion/update events also reconcile
        // it. Real orderOut/restore controls qualify delivery on the test host.
        windowObservations = [
            window.observe(\.isVisible, options: [.new]) { [weak self] _, change in
                MainActor.assumeIsolated {
                    guard let self, self.windowGeneration == generation else { return }
                    // A closed NSWindow may be retained and ordered in again.
                    // Only a witnessed visible transition clears the close
                    // fence; a queued update during willClose cannot do so.
                    if change.newValue == true { self.closingWindow = nil }
                    self.scheduleDelivery()
                }
            },
            window.observe(\.isMiniaturized, options: [.new]) { [weak self] _, _ in
                MainActor.assumeIsolated {
                    guard let self, self.windowGeneration == generation else { return }
                    self.scheduleDelivery()
                }
            },
        ]
        let names = [NSWindow.didChangeOcclusionStateNotification,
                     NSWindow.didUpdateNotification, NSWindow.didMiniaturizeNotification,
                     NSWindow.didDeminiaturizeNotification, NSWindow.willCloseNotification]
        for name in names {
            windowObservers.append(center.addObserver(forName: name, object: window, queue: .main) {
                [weak self] note in
                MainActor.assumeIsolated {
                    guard let self, self.windowGeneration == generation else { return }
                    if note.name == NSWindow.willCloseNotification {
                        self.closingWindow = self.observedWindow
                    }
                    self.scheduleDelivery()
                }
            })
        }
    }

    private func bindAncestors() {
        ancestorObservations.removeAll()
        var ancestor: NSView? = self
        while let view = ancestor {
            ancestorObservations.append(view.observe(\.isHidden, options: [.new]) {
                [weak self] _, _ in
                MainActor.assumeIsolated { self?.scheduleDelivery() }
            })
            ancestor = view.superview
        }
    }

    private var currentlyVisible: Bool {
        guard let window, closingWindow !== window else { return false }
        return policy.permits(attached: true, windowVisible: window.isVisible,
                              miniaturized: window.isMiniaturized,
                              applicationHidden: applicationHidden(),
                              hiddenAncestor: isHiddenOrHasHiddenAncestor)
    }

    private func scheduleDelivery() {
        guard !dismantled, pending == nil else { return }
        let generation = incarnation
        let work = DispatchWorkItem { [weak self] in
            MainActor.assumeIsolated {
                guard let self, !self.dismantled, self.incarnation == generation else { return }
                self.pending = nil
                let visible = self.currentlyVisible
                guard self.lastDelivered != visible else { return }
                self.lastDelivered = visible
                ProjectNewsLifecycleTrace.record("probe.deliver", owner: self, detail: "visible=\(visible)")
                self.onVisibility?(visible)
            }
        }
        pending = work
        DispatchQueue.main.async(execute: work)
    }

    /// Idempotent, synchronous resource boundary; never emits a queued false.
    func dismantle() {
        ProjectNewsLifecycleTrace.record("probe.dismantle", owner: self, detail: "already=\(dismantled)")
        guard !dismantled else { return }
        dismantled = true
        incarnation &+= 1
        windowGeneration &+= 1
        pending?.cancel()
        pending = nil
        for observer in appObservers + windowObservers { center.removeObserver(observer) }
        appObservers.removeAll()
        windowObservers.removeAll()
        windowObservations.removeAll()
        ancestorObservations.removeAll()
        observedWindow = nil
        closingWindow = nil
        onVisibility = nil
        let release = onDismantle
        onDismantle = nil
        release?()
    }
}
