import Foundation
import GestureContract

enum MobileGestureShortcutPreferences {
    static let drawEnabledKey = "commandem.mobile.gestures.draw.enabled.v1"
    static let defaultDrawEnabled = false
}

enum MobileGestureShortcutInputKind: Equatable, Sendable {
    case directTouch, indirectPointer, pencil, unknown
}

/// Transient ownership only. Neither origin identity nor contact history is
/// serialized, logged or placed in the local opt-in preference.
struct MobileGestureShortcutCaptureToken: Equatable, Sendable {
    let lifetimeID: UUID
    let generation: UInt64
    let contactID: UInt64
}

struct MobileGestureShortcutEnvironment: Equatable, Sendable {
    let context: InvocationContext?
    let drawEnabled: Bool
    let accessibilityAllowsCapture: Bool
}

enum MobileGestureShortcutPhase: Equatable, Sendable {
    case idle
    case capturing(MobileGestureShortcutCaptureToken)
    case draining(MobileGestureShortcutCaptureToken, originalContactEnded: Bool)
}

enum MobileGestureShortcutTerminal: Equatable, Sendable {
    case candidate(ActionRef)
    case empty, unbound
    case unavailable(GestureUnavailableReason)
    case rejected(GestureRejectionReason)
    case cancelled(GestureCancellationReason)
}

enum MobileGestureShortcutRefusal: String, Equatable, Sendable {
    case captureDisabled, accessibilityCaptureDisabled, outsidePad
    case unsupportedInput, unsupportedPlatform, originUnavailable
    case sequenceBusy, staleToken, generationExhausted
}

struct MobileGestureShortcutEvent: Equatable, Sendable {
    let startedToken: MobileGestureShortcutCaptureToken?
    let terminal: MobileGestureShortcutTerminal?
    let refused: MobileGestureShortcutRefusal?

    init(startedToken: MobileGestureShortcutCaptureToken? = nil,
         terminal: MobileGestureShortcutTerminal? = nil,
         refused: MobileGestureShortcutRefusal? = nil) {
        self.startedToken = startedToken
        self.terminal = terminal
        self.refused = refused
    }
}

/// One mobile pad owns one unchanged shared Draw recognizer. This layer adds
/// native contact/lifetime policy, not geometry, timers or action execution.
/// A candidate can appear only on release; RootView still validates and acts.
@MainActor
final class MobileGestureShortcutSession {
    /// Explicit, uncalibrated mobile hypotheses; not inherited desktop values.
    static let mobileStandardConfiguration = try! GestureRecognitionConfiguration(
        segmentThreshold: 24, maximumDuration: 10
    )

    let platform: GesturePlatform
    let configuration: GestureRecognitionConfiguration
    let lifetimeID: UUID
    private(set) var phase: MobileGestureShortcutPhase = .idle
    private(set) var lastTerminal: MobileGestureShortcutTerminal?

    private var generation: UInt64 = 0
    private var capture: GestureDragSequenceRecognizer?
    private let resolver: GestureBindingResolver

    init(platform: GesturePlatform, configuration: GestureRecognitionConfiguration,
         lifetimeID: UUID = UUID()) throws {
        self.platform = platform
        self.configuration = configuration
        self.lifetimeID = lifetimeID
        let table: [(GestureDirection, String)] = [
            (.left, "status"), (.right, "chat"), (.up, "fleet"), (.down, "roadmap")
        ]
        let bindings = try table.map { direction, destination in
            GestureBinding(
                input: GestureInput(platform: platform, surface: .shortcutPad,
                                    pattern: .stroke(try GestureStroke(directions: [direction]))),
                action: ActionRef(family: .mobileRootDestination, id: destination)
            )
        }
        resolver = try GestureBindingResolver(defaults: bindings, overrides: [])
    }

    var visualPoints: [GesturePoint] { capture?.visualPoints ?? [] }
    var directions: [GestureDirection] { capture?.directions ?? [] }

    func begin(contactID: UInt64, kind: MobileGestureShortcutInputKind,
               sample: GestureSample, beganInsidePad: Bool,
               environment: MobileGestureShortcutEnvironment) -> MobileGestureShortcutEvent {
        if case .draining = phase { return MobileGestureShortcutEvent(refused: .sequenceBusy) }
        if case .capturing(let token) = phase, let reason = policyCancellation(environment) {
            return cancelActive(token: token, reason: reason)
        }
        guard platform == .iOS || platform == .iPadOS else {
            return MobileGestureShortcutEvent(refused: .unsupportedPlatform)
        }
        guard environment.drawEnabled else { return MobileGestureShortcutEvent(refused: .captureDisabled) }
        guard environment.accessibilityAllowsCapture else {
            return MobileGestureShortcutEvent(refused: .accessibilityCaptureDisabled)
        }
        guard kind == .directTouch else { return MobileGestureShortcutEvent(refused: .unsupportedInput) }
        guard beganInsidePad else { return MobileGestureShortcutEvent(refused: .outsidePad) }
        guard let context = environment.context else { return MobileGestureShortcutEvent(refused: .originUnavailable) }
        if case .capturing(let token) = phase {
            guard contactID != token.contactID else { return MobileGestureShortcutEvent(refused: .sequenceBusy) }
            return cancelActive(token: token, reason: .additionalTouch)
        }
        guard generation < UInt64.max else { return MobileGestureShortcutEvent(refused: .generationExhausted) }
        generation += 1
        let token = MobileGestureShortcutCaptureToken(lifetimeID: lifetimeID, generation: generation,
                                                      contactID: contactID)
        lastTerminal = nil
        phase = .capturing(token)
        capture = GestureDragSequenceRecognizer(configuration: configuration, context: context,
                                                platform: platform, surface: .shortcutPad, origin: sample)
        // The shared initializer owns invalid-origin classification. Flush its
        // existing first result without replacing it with a cancellation cause.
        if let state = capture?.state, case .rejected = state,
           let release = capture?.cancel(.platformCancelled) {
            let event = finish(release, token: token)
            return MobileGestureShortcutEvent(startedToken: token, terminal: event.terminal)
        }
        return MobileGestureShortcutEvent(startedToken: token)
    }

    func move(token: MobileGestureShortcutCaptureToken, sample: GestureSample,
              environment: MobileGestureShortcutEnvironment) -> MobileGestureShortcutEvent {
        guard owns(token) else { return MobileGestureShortcutEvent(refused: .staleToken) }
        guard case .capturing = phase else { return MobileGestureShortcutEvent() }
        if let reason = policyCancellation(environment) { return cancelActive(token: token, reason: reason) }
        guard let release = capture?.move(sample, currentContext: environment.context) else {
            return MobileGestureShortcutEvent()
        }
        return finish(release, token: token)
    }

    func end(token: MobileGestureShortcutCaptureToken, sample: GestureSample,
             endedInsidePad: Bool, otherPadDirectContactsPresent: Bool,
             environment: MobileGestureShortcutEnvironment,
             eligibility: (GestureInput, ActionRef) -> GestureUnavailableReason?) -> MobileGestureShortcutEvent {
        guard owns(token) else { return MobileGestureShortcutEvent(refused: .staleToken) }
        if case .draining = phase {
            drain(token: token, originalContactEnded: true, otherContactsPresent: otherPadDirectContactsPresent)
            return MobileGestureShortcutEvent()
        }
        if let reason = policyCancellation(environment) {
            return cancelActive(token: token, reason: reason, originalContactEnded: true,
                                otherContactsPresent: otherPadDirectContactsPresent)
        }
        guard endedInsidePad else {
            return cancelActive(token: token, reason: .outsideSurface, originalContactEnded: true,
                                otherContactsPresent: otherPadDirectContactsPresent)
        }
        guard !otherPadDirectContactsPresent else {
            return cancelActive(token: token, reason: .additionalTouch, originalContactEnded: true,
                                otherContactsPresent: true)
        }
        guard let release = capture?.release(sample, currentContext: environment.context) else {
            return MobileGestureShortcutEvent()
        }
        return finish(release, token: token, originalContactEnded: true, eligibility: eligibility)
    }

    func advanceClock(token: MobileGestureShortcutCaptureToken, to timestamp: Double,
                      environment: MobileGestureShortcutEnvironment) -> MobileGestureShortcutEvent {
        guard owns(token) else { return MobileGestureShortcutEvent(refused: .staleToken) }
        guard case .capturing = phase else { return MobileGestureShortcutEvent() }
        if let reason = policyCancellation(environment) { return cancelActive(token: token, reason: reason) }
        guard let release = capture?.advanceClock(to: timestamp, currentContext: environment.context) else {
            return MobileGestureShortcutEvent()
        }
        return finish(release, token: token)
    }

    func cancel(token: MobileGestureShortcutCaptureToken, reason: GestureCancellationReason,
                originalContactEnded: Bool, otherPadDirectContactsPresent: Bool) -> MobileGestureShortcutEvent {
        guard owns(token) else { return MobileGestureShortcutEvent(refused: .staleToken) }
        if case .draining(_, let alreadyEnded) = phase {
            drain(token: token, originalContactEnded: alreadyEnded || originalContactEnded,
                  otherContactsPresent: otherPadDirectContactsPresent)
            return MobileGestureShortcutEvent()
        }
        return cancelActive(token: token, reason: reason, originalContactEnded: originalContactEnded,
                            otherContactsPresent: otherPadDirectContactsPresent)
    }

    func retire(reason: GestureCancellationReason) -> MobileGestureShortcutEvent {
        guard case .capturing(let token) = phase else { return MobileGestureShortcutEvent() }
        return cancelActive(token: token, reason: reason)
    }

    /// Only the native caller's observed zero-contact delivery can make this
    /// assertion. Expiry and preference changes never synthesize quiescence.
    func contactsQuiesced(token: MobileGestureShortcutCaptureToken) -> MobileGestureShortcutEvent {
        guard owns(token) else { return MobileGestureShortcutEvent(refused: .staleToken) }
        if case .capturing = phase {
            return cancelActive(token: token, reason: .lostRelease, originalContactEnded: true)
        }
        phase = .idle
        return MobileGestureShortcutEvent()
    }

    /// The resolver actually calls this closed predicate before caller policy.
    /// Internal visibility lets tests supply independent unsupported identities.
    static func standardUnavailableReason(input: GestureInput, action: ActionRef,
                                          platform: GesturePlatform) -> GestureUnavailableReason? {
        guard (platform == .iOS || platform == .iPadOS), input.platform == platform else { return .unsupportedPlatform }
        guard input.surface == .shortcutPad else { return .unsupportedSurface }
        guard input.family == .directionalStroke, action.family == .mobileRootDestination,
              ["status", "chat", "fleet", "roadmap"].contains(action.id) else { return .unknownAction }
        return nil
    }

    private func owns(_ token: MobileGestureShortcutCaptureToken) -> Bool {
        switch phase {
        case .idle: return false
        case .capturing(let current), .draining(let current, _): return current == token
        }
    }

    private func policyCancellation(_ environment: MobileGestureShortcutEnvironment) -> GestureCancellationReason? {
        if let reason = capture?.context.cancellationReason(comparedTo: environment.context) { return reason }
        if !environment.drawEnabled { return .bindingsChanged }
        if !environment.accessibilityAllowsCapture { return .accessibilityArbitration }
        return nil
    }

    private func cancelActive(token: MobileGestureShortcutCaptureToken, reason: GestureCancellationReason,
                              originalContactEnded: Bool = false,
                              otherContactsPresent: Bool = false) -> MobileGestureShortcutEvent {
        guard let release = capture?.cancel(reason) else { return MobileGestureShortcutEvent() }
        return finish(release, token: token, originalContactEnded: originalContactEnded,
                      otherContactsPresent: otherContactsPresent)
    }

    private func finish(_ release: GestureRelease, token: MobileGestureShortcutCaptureToken,
                        originalContactEnded: Bool = false, otherContactsPresent: Bool = false,
                        eligibility: (GestureInput, ActionRef) -> GestureUnavailableReason? = { _, _ in .actionUnavailable })
        -> MobileGestureShortcutEvent {
        let terminal: MobileGestureShortcutTerminal
        switch release.result {
        case .empty: terminal = .empty
        case .rejected(let reason): terminal = .rejected(reason)
        case .cancelled(let reason): terminal = .cancelled(reason)
        case .recognized(let input):
            // Only end supplies caller eligibility. The default refuses any
            // candidate if a future shared move/clock unexpectedly recognizes.
            switch resolver.resolve(input, eligibility: { input, action in
                Self.standardUnavailableReason(input: input, action: action, platform: platform)
                    ?? eligibility(input, action)
            }) {
            case .candidate(let action): terminal = .candidate(action)
            case .unbound: terminal = .unbound
            case .unavailable(let reason): terminal = .unavailable(reason)
            }
        }
        capture = nil
        lastTerminal = terminal
        drain(token: token, originalContactEnded: originalContactEnded, otherContactsPresent: otherContactsPresent)
        return MobileGestureShortcutEvent(terminal: terminal)
    }

    private func drain(token: MobileGestureShortcutCaptureToken, originalContactEnded: Bool,
                       otherContactsPresent: Bool) {
        phase = originalContactEnded && !otherContactsPresent
            ? .idle : .draining(token, originalContactEnded: originalContactEnded)
    }
}
