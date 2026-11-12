import SwiftUI
import UIKit
import GestureContract

// The root supplies a pre-write binding. This view never writes UserDefaults
// directly, and a missing root leaves capture off.
struct MobileGestureShortcutControls {
    let drawEnabled: Binding<Bool>
    let openPanel: () -> Void

    init(drawEnabled: Binding<Bool>, openPanel: @escaping () -> Void) {
        self.drawEnabled = drawEnabled
        self.openPanel = openPanel
    }
}

private struct MobileGestureShortcutControlsKey: EnvironmentKey {
    static let defaultValue = MobileGestureShortcutControls(
        drawEnabled: .constant(false), openPanel: {}
    )
}

extension EnvironmentValues {
    var mobileGestureShortcuts: MobileGestureShortcutControls {
        get { self[MobileGestureShortcutControlsKey.self] }
        set { self[MobileGestureShortcutControlsKey.self] = newValue }
    }
}

@MainActor
private final class MobileGestureShortcutPadFeedback: ObservableObject {
    @Published var text = "Draw is off. Ordinary shortcuts remain available."
    #if DEBUG
    @Published var witness = MobileGestureShortcutPadDebugWitness.json
    #endif
}

// Counts contain no points, contact tokens, context or profile identifiers.
// They exist only in the explicit debug UI fixture and are not persisted.
#if DEBUG
@MainActor
private enum MobileGestureShortcutPadDebugWitness {
    static let enabled = ProcessInfo.processInfo.environment["COMMANDEM_IOS_SHORTCUTS_UI_TEST"] == "1"
    static var directDown: UInt64 = 0
    static var directUp: UInt64 = 0
    static var clock: UInt64 = 0
    static var expired: UInt64 = 0
    static var candidate: UInt64 = 0
    static var actionAttempt: UInt64 = 0
    static var actionSuccess: UInt64 = 0
    static var outsideEnd: UInt64 = 0
    static var lastReason = "idle"

    static func increment(_ value: inout UInt64) {
        if value < UInt64.max { value += 1 }
    }

    static var json: String {
        let object: [String: Any] = [
            "direct_down": directDown, "direct_up": directUp, "clock": clock,
            "expired": expired, "candidate": candidate,
            "action_attempt": actionAttempt, "action_success": actionSuccess,
            "outside_end": outsideEnd, "last_reason": lastReason,
        ]
        guard let data = try? JSONSerialization.data(withJSONObject: object, options: [.sortedKeys]),
              let text = String(data: data, encoding: .utf8) else { return "{}" }
        return text
    }

    static func terminal(_ value: MobileGestureShortcutTerminal) {
        guard enabled else { return }
        switch value {
        case .candidate:
            increment(&candidate)
            lastReason = "candidate"
        case .empty: lastReason = "empty"
        case .unbound: lastReason = "unbound"
        case .unavailable(let reason): lastReason = reason.rawValue
        case .rejected(let reason): lastReason = reason.rawValue
        case .cancelled(let reason):
            lastReason = reason.rawValue
            if reason == .timeout { increment(&expired) }
        }
    }
}
#endif

// UIKit and hosted bounds controls share this exact release entry. It performs
// no recognition itself; current end bounds precede the shared session release.
@MainActor
final class MobileGestureShortcutPadInputAdapter {
    let session: MobileGestureShortcutSession
    private var environment: () -> MobileGestureShortcutEnvironment
    private var eligibility: (GestureInput, ActionRef) -> GestureUnavailableReason?
    private var onAction: (ActionRef) -> Bool
    private var currentBounds: () -> CGRect
    private(set) var lastDispatchSucceeded: Bool?

    init(
        session: MobileGestureShortcutSession,
        environment: @escaping () -> MobileGestureShortcutEnvironment,
        eligibility: @escaping (GestureInput, ActionRef) -> GestureUnavailableReason?,
        onAction: @escaping (ActionRef) -> Bool,
        currentBounds: @escaping () -> CGRect
    ) {
        self.session = session
        self.environment = environment
        self.eligibility = eligibility
        self.onAction = onAction
        self.currentBounds = currentBounds
    }

    func update(
        environment: @escaping () -> MobileGestureShortcutEnvironment,
        eligibility: @escaping (GestureInput, ActionRef) -> GestureUnavailableReason?,
        onAction: @escaping (ActionRef) -> Bool,
        currentBounds: @escaping () -> CGRect
    ) {
        self.environment = environment
        self.eligibility = eligibility
        self.onAction = onAction
        self.currentBounds = currentBounds
    }

    func clearDispatchStatus() { lastDispatchSucceeded = nil }

    @discardableResult
    func processEnd(
        token: MobileGestureShortcutCaptureToken,
        nativePoint: CGPoint,
        timestamp: Double,
        otherPadDirectContactsPresent: Bool
    ) -> MobileGestureShortcutEvent {
        let inside = currentBounds().contains(nativePoint)
        let event = session.end(
            token: token,
            sample: GestureSample(
                x: Double(nativePoint.x), y: Double(nativePoint.y),
                timestamp: timestamp, convention: .yDown
            ),
            endedInsidePad: inside,
            otherPadDirectContactsPresent: otherPadDirectContactsPresent,
            environment: environment(),
            eligibility: eligibility
        )
        if let terminal = event.terminal {
            #if DEBUG
            MobileGestureShortcutPadDebugWitness.terminal(terminal)
            #endif
            if case .candidate(let action) = terminal {
                #if DEBUG
                if MobileGestureShortcutPadDebugWitness.enabled {
                    MobileGestureShortcutPadDebugWitness.increment(&MobileGestureShortcutPadDebugWitness.actionAttempt)
                }
                #endif
                let performed = onAction(action)
                lastDispatchSucceeded = performed
                #if DEBUG
                if MobileGestureShortcutPadDebugWitness.enabled {
                    if performed {
                        MobileGestureShortcutPadDebugWitness.increment(&MobileGestureShortcutPadDebugWitness.actionSuccess)
                    }
                    MobileGestureShortcutPadDebugWitness.lastReason = performed ? "performed" : "actionUnavailable"
                }
                #endif
            }
        }
        return event
    }
}

@MainActor
struct MobileGestureShortcutPad: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.mobileGestureShortcuts) private var controls
    @StateObject private var feedback = MobileGestureShortcutPadFeedback()
    private let session: MobileGestureShortcutSession
    private let currentEnvironment: () -> MobileGestureShortcutEnvironment
    private let eligibility: (GestureInput, ActionRef) -> GestureUnavailableReason?
    private let onAction: (ActionRef) -> Bool

    init(
        session: MobileGestureShortcutSession,
        environment: @escaping () -> MobileGestureShortcutEnvironment,
        eligibility: @escaping (GestureInput, ActionRef) -> GestureUnavailableReason?,
        onAction: @escaping (ActionRef) -> Bool
    ) {
        self.session = session
        currentEnvironment = environment
        self.eligibility = eligibility
        self.onAction = onAction
    }

    var body: some View {
        NavigationStack {
            VStack(alignment: .leading, spacing: 12) {
                Text("Ordinary shortcuts")
                    .font(.headline)
                HStack {
                    shortcut("Status", id: "status", symbol: "list.bullet.rectangle")
                    shortcut("Chat", id: "chat", symbol: "bubble.left.and.bubble.right")
                }
                HStack {
                    shortcut("Fleet", id: "fleet", symbol: "point.3.connected.trianglepath.dotted")
                    shortcut("Roadmap", id: "roadmap", symbol: "map")
                }
                shortcut("Inbox", id: "approvals", symbol: "tray.full")
                Toggle("Enable Standard Draw", isOn: controls.drawEnabled)
                    .accessibilityIdentifier("shortcuts.draw.enabled")
                Text("Direct touch only inside this area. Left: Status. Right: Chat. Up: Fleet. Down: Roadmap. Custom taps and pointer input are unavailable.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .accessibilityIdentifier("shortcuts.draw.support")
                MobileGestureShortcutTouchSurface(
                    session: session, environment: currentEnvironment,
                    eligibility: eligibility, onAction: perform,
                    onFeedback: { if feedback.text != $0 { feedback.text = $0 } },
                    onWitness: updateWitness
                )
                .frame(minHeight: 100, maxHeight: 240)
                .frame(maxWidth: .infinity)
                Text(feedback.text)
                    .font(.callout)
                    .accessibilityIdentifier("shortcuts.feedback")
                #if DEBUG
                if MobileGestureShortcutPadDebugWitness.enabled {
                    Text("Input witness")
                        .font(.caption2)
                        .accessibilityLabel(feedback.witness)
                        .accessibilityIdentifier("shortcuts.native-events")
                }
                #endif
                Spacer(minLength: 0)
            }
            .padding()
            .navigationTitle("Shortcuts")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Close") {
                        session.retire(reason: .viewRemoved)
                        dismiss()
                    }
                    .frame(minWidth: 44, minHeight: 44)
                    .accessibilityIdentifier("shortcuts.close")
                }
            }
        }
        .presentationDetents([.large])
        // A vertical drag on the pad (Up = Fleet, Down = Roadmap) is otherwise
        // claimed by the sheet's own pan recognizer, which cancels the pad's
        // touch (platformCancelled) before release. Close stays reachable.
                .accessibilityIdentifier("shortcuts.panel")
        .onDisappear { session.retire(reason: .viewRemoved) }
        #if DEBUG
        .overlay(alignment: .bottomLeading) {
            if MobileGestureShortcutPadDebugWitness.enabled {
                MobileNativeSwitchGeometryWitness(accessibilityIdentifier: "shortcuts.native-switches")
                    .frame(width: 2, height: 2).allowsHitTesting(false)
            }
        }
        #endif
    }

    private func shortcut(_ title: String, id: String, symbol: String) -> some View {
        Button {
            if !perform(ActionRef(family: .mobileRootDestination, id: id)) {
                feedback.text = "Unavailable. Use the existing root navigation."
            }
        } label: {
            Label(title, systemImage: symbol)
                .frame(maxWidth: .infinity, minHeight: 44)
        }
        .buttonStyle(.bordered)
        .accessibilityIdentifier("shortcuts.action.\(id)")
    }

    private func perform(_ action: ActionRef) -> Bool {
        let performed = onAction(action)
        if performed { dismiss() }
        return performed
    }

    private func updateWitness(_ value: String) {
        #if DEBUG
        if feedback.witness != value { feedback.witness = value }
        #endif
    }
}

@MainActor
private struct MobileGestureShortcutTouchSurface: UIViewRepresentable {
    let session: MobileGestureShortcutSession
    let environment: () -> MobileGestureShortcutEnvironment
    let eligibility: (GestureInput, ActionRef) -> GestureUnavailableReason?
    let onAction: (ActionRef) -> Bool
    let onFeedback: (String) -> Void
    let onWitness: (String) -> Void

    func makeUIView(context: Context) -> MobileGestureShortcutTouchView {
        MobileGestureShortcutTouchView(
            session: session, environment: environment, eligibility: eligibility,
            onAction: onAction, onFeedback: onFeedback, onWitness: onWitness
        )
    }

    func updateUIView(_ view: MobileGestureShortcutTouchView, context: Context) {
        view.update(
            session: session, environment: environment, eligibility: eligibility,
            onAction: onAction, onFeedback: onFeedback, onWitness: onWitness
        )
    }
}

@MainActor
private final class MobileGestureShortcutTouchView: UIView {
    private var session: MobileGestureShortcutSession
    private var environment: () -> MobileGestureShortcutEnvironment
    private var onFeedback: (String) -> Void
    private var onWitness: (String) -> Void
    private var adapter: MobileGestureShortcutPadInputAdapter!
    private var originalTouch: UITouch?
    private var token: MobileGestureShortcutCaptureToken?
    private var nextContactID: UInt64 = 0
    private var deadlineTimer: Timer?
    private var lastRenderedUptime = -Double.infinity
    private let trace = CAShapeLayer()
    private var observers: [NSObjectProtocol] = []

    init(
        session: MobileGestureShortcutSession,
        environment: @escaping () -> MobileGestureShortcutEnvironment,
        eligibility: @escaping (GestureInput, ActionRef) -> GestureUnavailableReason?,
        onAction: @escaping (ActionRef) -> Bool,
        onFeedback: @escaping (String) -> Void,
        onWitness: @escaping (String) -> Void
    ) {
        self.session = session
        self.environment = environment
        self.onFeedback = onFeedback
        self.onWitness = onWitness
        super.init(frame: .zero)
        isMultipleTouchEnabled = true
        clipsToBounds = true
        layer.cornerRadius = 12
        backgroundColor = .secondarySystemGroupedBackground
        trace.fillColor = UIColor.clear.cgColor
        trace.lineWidth = 2.5
        layer.addSublayer(trace)
        isAccessibilityElement = true
        accessibilityLabel = "Draw area"
        accessibilityIdentifier = "shortcuts.draw.pad"
        adapter = makeAdapter(eligibility: eligibility, onAction: onAction)
        observe(UIApplication.didEnterBackgroundNotification, reason: .appBackgrounded)
        observe(UIAccessibility.voiceOverStatusDidChangeNotification, reason: .accessibilityArbitration)
        observe(UIAccessibility.switchControlStatusDidChangeNotification, reason: .accessibilityArbitration)
    }

    required init?(coder: NSCoder) { return nil }

    deinit {
        deadlineTimer?.invalidate()
        for observer in observers { NotificationCenter.default.removeObserver(observer) }
    }

    private func makeAdapter(
        eligibility: @escaping (GestureInput, ActionRef) -> GestureUnavailableReason?,
        onAction: @escaping (ActionRef) -> Bool
    ) -> MobileGestureShortcutPadInputAdapter {
        MobileGestureShortcutPadInputAdapter(
            session: session, environment: { [weak self] in
                self?.captureEnvironment() ?? MobileGestureShortcutEnvironment(
                    context: nil, drawEnabled: false, accessibilityAllowsCapture: false
                )
            },
            eligibility: eligibility, onAction: onAction,
            currentBounds: { [weak self] in self?.bounds ?? .zero }
        )
    }

    func update(
        session: MobileGestureShortcutSession,
        environment: @escaping () -> MobileGestureShortcutEnvironment,
        eligibility: @escaping (GestureInput, ActionRef) -> GestureUnavailableReason?,
        onAction: @escaping (ActionRef) -> Bool,
        onFeedback: @escaping (String) -> Void,
        onWitness: @escaping (String) -> Void
    ) {
        if self.session !== session {
            consume(self.session.retire(reason: .viewRemoved))
            stopTimer()
            originalTouch = nil
            token = nil
            self.session = session
            adapter = makeAdapter(eligibility: eligibility, onAction: onAction)
        }
        self.environment = environment
        self.onFeedback = onFeedback
        self.onWitness = onWitness
        adapter.update(
            environment: { [weak self] in
                self?.captureEnvironment() ?? MobileGestureShortcutEnvironment(
                    context: nil, drawEnabled: false, accessibilityAllowsCapture: false
                )
            },
            eligibility: eligibility, onAction: onAction,
            currentBounds: { [weak self] in self?.bounds ?? .zero }
        )
        let current = captureEnvironment()
        isUserInteractionEnabled = current.drawEnabled && current.accessibilityAllowsCapture
        accessibilityValue = isUserInteractionEnabled ? "Standard Draw enabled. Direct touch only." : "Draw is off."
        if case .capturing = session.phase {} else { stopTimer() }
        render(force: true)
    }

    // Inside a sheet, the presentation's own pan recognizer (attached to an
    // ancestor) claims a drag that starts on the pad and cancels its touches
    // (platformCancelled) before release, so Up/Down strokes never reached the
    // session. UIKit consults the touched view for ancestor recognizers; while
    // direct-touch capture is armed, decline pans that are not ours. Close and
    // the ordinary buttons remain available for dismissing the sheet.
    override func gestureRecognizerShouldBegin(_ gestureRecognizer: UIGestureRecognizer) -> Bool {
        if isUserInteractionEnabled, gestureRecognizer is UIPanGestureRecognizer,
           gestureRecognizer.view !== self {
            return false
        }
        return super.gestureRecognizerShouldBegin(gestureRecognizer)
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        trace.frame = bounds
        render(force: true)
    }

    override func willMove(toWindow newWindow: UIWindow?) {
        if window != nil && newWindow == nil {
            consume(session.retire(reason: .viewRemoved))
            stopTimer()
        }
        super.willMove(toWindow: newWindow)
    }

    private func captureEnvironment() -> MobileGestureShortcutEnvironment {
        let current = environment()
        return MobileGestureShortcutEnvironment(
            context: current.context, drawEnabled: current.drawEnabled,
            accessibilityAllowsCapture: current.accessibilityAllowsCapture
                && !UIAccessibility.isVoiceOverRunning && !UIAccessibility.isSwitchControlRunning
        )
    }

    private func observe(_ name: Notification.Name, reason: GestureCancellationReason) {
        let observer = NotificationCenter.default.addObserver(
            forName: name, object: nil, queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self else { return }
                self.consume(self.session.retire(reason: reason))
                self.stopTimer()
                self.render(force: true)
            }
        }
        observers.append(observer)
    }

    private func sample(_ touch: UITouch, at uptime: Double) -> GestureSample {
        let point = touch.location(in: self)
        return GestureSample(x: Double(point.x), y: Double(point.y), timestamp: uptime, convention: .yDown)
    }

    private func inputKind(_ touch: UITouch) -> MobileGestureShortcutInputKind {
        switch touch.type {
        case .direct: return .directTouch
        case .indirect, .indirectPointer: return .indirectPointer
        case .pencil: return .pencil
        @unknown default: return .unknown
        }
    }

    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
        let uptime = ProcessInfo.processInfo.systemUptime
        for touch in touches {
            guard nextContactID < UInt64.max else { continue }
            nextContactID += 1
            let result = session.begin(
                contactID: nextContactID, kind: inputKind(touch),
                sample: sample(touch, at: uptime),
                beganInsidePad: bounds.contains(touch.location(in: self)),
                environment: captureEnvironment()
            )
            if let started = result.startedToken {
                originalTouch = touch
                token = started
                adapter.clearDispatchStatus()
                #if DEBUG
                if MobileGestureShortcutPadDebugWitness.enabled && touch.type == .direct {
                    MobileGestureShortcutPadDebugWitness.increment(&MobileGestureShortcutPadDebugWitness.directDown)
                    MobileGestureShortcutPadDebugWitness.lastReason = "capturing"
                }
                #endif
                startTimer(token: started, originUptime: uptime)
            }
            consume(result)
        }
        render(force: true)
    }

    override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent?) {
        guard let originalTouch, let token, touches.contains(originalTouch) else { return }
        consume(session.move(
            token: token, sample: sample(originalTouch, at: ProcessInfo.processInfo.systemUptime),
            environment: captureEnvironment()
        ))
        render(force: false)
    }

    override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent?) {
        if let originalTouch, let token, touches.contains(originalTouch) {
            let point = originalTouch.location(in: self)
            #if DEBUG
            if MobileGestureShortcutPadDebugWitness.enabled && originalTouch.type == .direct {
                MobileGestureShortcutPadDebugWitness.increment(&MobileGestureShortcutPadDebugWitness.directUp)
                if !bounds.contains(point) {
                    MobileGestureShortcutPadDebugWitness.increment(&MobileGestureShortcutPadDebugWitness.outsideEnd)
                }
            }
            #endif
            let result = adapter.processEnd(
                token: token, nativePoint: point,
                timestamp: ProcessInfo.processInfo.systemUptime,
                otherPadDirectContactsPresent: otherDirectContactsPresent(event)
            )
            // The adapter already records its terminal before calling RootView.
            consume(result, terminalAlreadyRecorded: true)
            self.originalTouch = nil
        }
        quiesceIfObserved(event)
        render(force: true)
    }

    override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent?) {
        if let originalTouch, let token, touches.contains(originalTouch) {
            consume(session.cancel(
                token: token, reason: .platformCancelled, originalContactEnded: true,
                otherPadDirectContactsPresent: otherDirectContactsPresent(event)
            ))
            self.originalTouch = nil
        }
        quiesceIfObserved(event)
        render(force: true)
    }

    private func otherDirectContactsPresent(_ event: UIEvent?) -> Bool {
        guard let touches = event?.allTouches else { return true }
        return touches.contains {
            $0.view === self && $0.type == .direct && $0 !== originalTouch
                && $0.phase != .ended && $0.phase != .cancelled
        }
    }

    private func quiesceIfObserved(_ event: UIEvent?) {
        guard let touches = event?.allTouches, let token else { return }
        let anyOwnedActive = touches.contains {
            $0.view === self && $0.type == .direct && $0.phase != .ended && $0.phase != .cancelled
        }
        guard !anyOwnedActive else { return }
        consume(session.contactsQuiesced(token: token))
        if case .idle = session.phase {
            self.token = nil
            originalTouch = nil
        }
    }

    private func startTimer(token: MobileGestureShortcutCaptureToken, originUptime: Double) {
        stopTimer()
        // The root installs only the explicit Standard24/10 hypothesis.
        let deadline = originUptime + MobileGestureShortcutSession.mobileStandardConfiguration.maximumDuration
        let timer = Timer(
            timeInterval: max(0, deadline - ProcessInfo.processInfo.systemUptime), repeats: false
        ) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self, self.token == token,
                      case .capturing(let active) = self.session.phase, active == token else { return }
                #if DEBUG
                if MobileGestureShortcutPadDebugWitness.enabled {
                    MobileGestureShortcutPadDebugWitness.increment(&MobileGestureShortcutPadDebugWitness.clock)
                }
                #endif
                self.consume(self.session.advanceClock(
                    token: token, to: ProcessInfo.processInfo.systemUptime,
                    environment: self.captureEnvironment()
                ))
                self.render(force: true)
            }
        }
        timer.tolerance = 0.01
        deadlineTimer = timer
        RunLoop.main.add(timer, forMode: .common)
    }

    private func stopTimer() {
        deadlineTimer?.invalidate()
        deadlineTimer = nil
    }

    private func consume(_ event: MobileGestureShortcutEvent, terminalAlreadyRecorded: Bool = false) {
        if let terminal = event.terminal {
            #if DEBUG
            if !terminalAlreadyRecorded { MobileGestureShortcutPadDebugWitness.terminal(terminal) }
            #endif
            stopTimer()
        }
        if case .capturing = session.phase {} else { stopTimer() }
    }

    private func render(force: Bool) {
        let uptime = ProcessInfo.processInfo.systemUptime
        guard force || uptime - lastRenderedUptime >= 1.0 / 30.0 else { return }
        lastRenderedUptime = uptime
        let path = UIBezierPath()
        if !UIAccessibility.isReduceMotionEnabled {
            for (index, point) in session.visualPoints.enumerated() {
                let native = CGPoint(x: point.x, y: -point.y)
                if index == 0 { path.move(to: native) } else { path.addLine(to: native) }
            }
        }
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        trace.strokeColor = tintColor.cgColor
        trace.path = path.cgPath
        CATransaction.commit()
        onFeedback(feedbackText())
        #if DEBUG
        if MobileGestureShortcutPadDebugWitness.enabled {
            onWitness(MobileGestureShortcutPadDebugWitness.json)
        }
        #endif
    }

    private func feedbackText() -> String {
        let current = captureEnvironment()
        if !current.drawEnabled { return "Draw is off. Ordinary shortcuts remain available." }
        if !current.accessibilityAllowsCapture { return "Use the ordinary shortcut buttons with assistive controls." }
        if adapter.lastDispatchSucceeded == false { return "Unavailable. Use an ordinary shortcut button." }
        if case .capturing = session.phase {
            switch session.directions {
            case [.left]: return "Status. Release inside the area to open."
            case [.right]: return "Chat. Release inside the area to open."
            case [.up]: return "Fleet. Release inside the area to open."
            case [.down]: return "Roadmap. Release inside the area to open."
            case []: return "Draw one direction, then release inside the area."
            default: return "No Standard shortcut for this stroke."
            }
        }
        guard let terminal = session.lastTerminal else { return "Draw one direction, then release inside the area." }
        switch terminal {
        case .candidate: return "Shortcut selected."
        case .empty: return "No stroke. Stationary touches do not act."
        case .unbound: return "No Standard shortcut for this stroke."
        case .unavailable: return "Unavailable. Use an ordinary shortcut button."
        case .rejected: return "Stroke rejected. Try a fresh touch."
        case .cancelled(.outsideSurface): return "Cancelled. End outside the draw area."
        case .cancelled(.timeout): return "Cancelled. Time limit reached."
        case .cancelled: return "Cancelled. End this touch before starting again."
        }
    }
}
