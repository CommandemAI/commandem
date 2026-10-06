import Foundation

public enum GestureTapConfigurationError: Error, Equatable, Sendable {
    case invalidMovementSlop, invalidDoubleTapInterval, invalidHoldThreshold, invalidMaximumDuration
}

public struct GestureTapRecognitionConfiguration: Equatable, Sendable {
    public let movementSlop: Double
    public let doubleTapInterval: Double
    public let holdThreshold: Double
    public let maximumDuration: Double

    public init(movementSlop: Double, doubleTapInterval: Double,
                holdThreshold: Double, maximumDuration: Double) throws {
        guard movementSlop.isFinite, movementSlop > 0 else {
            throw GestureTapConfigurationError.invalidMovementSlop
        }
        guard doubleTapInterval.isFinite, doubleTapInterval > 0 else {
            throw GestureTapConfigurationError.invalidDoubleTapInterval
        }
        guard holdThreshold.isFinite, holdThreshold > 0 else {
            throw GestureTapConfigurationError.invalidHoldThreshold
        }
        guard maximumDuration.isFinite, maximumDuration > 0,
              maximumDuration <= GestureRecognitionConfiguration.captureDurationCeiling else {
            throw GestureTapConfigurationError.invalidMaximumDuration
        }
        self.movementSlop = movementSlop
        self.doubleTapInterval = doubleTapInterval
        self.holdThreshold = holdThreshold
        self.maximumDuration = maximumDuration
    }
}

public enum GestureTapPhase: Equatable, Sendable {
    case firstContact, awaitingSecondDown, secondContact, terminal
}

/// One selected tap mode, with constant-size sequence state and caller-delivered
/// time. This core does not own native input, a timer, eligibility or dispatch.
/// Only release can recognize. Any terminal decision is emitted once, including
/// clock expiry without a later up; its cause survives subsequent callbacks.
public struct GestureTapRecognizer: Sendable {
    public let configuration: GestureTapRecognitionConfiguration
    public let tap: GestureTap
    public let context: InvocationContext
    public let platform: GesturePlatform
    public let surface: GestureSurface
    public private(set) var state: GestureRecognitionState = .capturing
    public private(set) var phase: GestureTapPhase = .firstContact

    private let origin: GesturePoint
    private let startedAt: Double
    private var lastTimestamp: Double
    private var firstReleaseAt: Double = 0
    private var terminalResult: GestureReleaseResult?
    private var delivered = false

    public init(configuration: GestureTapRecognitionConfiguration, tap: GestureTap,
                context: InvocationContext, platform: GesturePlatform,
                surface: GestureSurface, origin: GestureSample) {
        self.configuration = configuration
        self.tap = tap
        self.context = context
        self.platform = platform
        self.surface = surface
        self.origin = origin.point
        startedAt = origin.timestamp
        lastTimestamp = origin.timestamp
        if !origin.point.isFinite {
            reject(.invalidCoordinates)
        } else if !origin.timestamp.isFinite || origin.timestamp < 0 {
            reject(.invalidTimestamp)
        }
    }

    /// A valid long-press preview reflects the last delivered event or clock;
    /// it is never itself a recognized input, and all terminal states hide it.
    public var holdPreview: Bool {
        state == .capturing && tap == .longPress &&
            lastTimestamp - startedAt >= configuration.holdThreshold
    }

    @discardableResult
    public mutating func move(_ sample: GestureSample,
                              currentContext: InvocationContext?) -> GestureRelease? {
        if state == .capturing {
            validate(timestamp: sample.timestamp, point: sample.point, currentContext: currentContext)
        }
        return emitTerminal()
    }

    /// Only an awaiting double tap can accept another down. A down while either
    /// contact is held represents additional touch and cannot reset its origin.
    @discardableResult
    public mutating func secondDown(_ sample: GestureSample,
                                    currentContext: InvocationContext?) -> GestureRelease? {
        if state == .capturing,
           validate(timestamp: sample.timestamp, point: sample.point, currentContext: currentContext) {
            if phase == .awaitingSecondDown {
                phase = .secondContact
            } else {
                terminate(.additionalTouch)
            }
        }
        return emitTerminal()
    }

    @discardableResult
    public mutating func release(_ sample: GestureSample,
                                 currentContext: InvocationContext?) -> GestureRelease? {
        if state == .capturing,
           validate(timestamp: sample.timestamp, point: sample.point, currentContext: currentContext) {
            switch phase {
            case .firstContact:
                switch tap {
                case .double:
                    firstReleaseAt = sample.timestamp
                    phase = .awaitingSecondDown
                case .single:
                    recognize()
                case .longPress:
                    if holdPreview { recognize() } else { finish(.empty, state: .released) }
                }
            case .awaitingSecondDown:
                // A repeated first up is not a second tap or a new deadline.
                break
            case .secondContact:
                recognize()
            case .terminal:
                break
            }
        }
        return emitTerminal()
    }

    /// Native adapters deliver monotonic logical time explicitly. There is no
    /// internal timer, and a timeout can finish without receiving another up.
    @discardableResult
    public mutating func advanceClock(to timestamp: Double,
                                      currentContext: InvocationContext?) -> GestureRelease? {
        if state == .capturing {
            validate(timestamp: timestamp, point: nil, currentContext: currentContext)
        }
        return emitTerminal()
    }

    @discardableResult
    public mutating func cancel(_ reason: GestureCancellationReason) -> GestureRelease? {
        if state == .capturing { terminate(reason) }
        return emitTerminal()
    }

    @discardableResult
    private mutating func validate(timestamp: Double, point: GesturePoint?,
                                   currentContext: InvocationContext?) -> Bool {
        if let reason = context.cancellationReason(comparedTo: currentContext) {
            terminate(reason)
            return false
        }
        if let point, !point.isFinite {
            reject(.invalidCoordinates)
            return false
        }
        guard timestamp.isFinite, timestamp >= 0 else {
            reject(.invalidTimestamp)
            return false
        }
        guard timestamp >= lastTimestamp else {
            reject(.outOfOrderTimestamp)
            return false
        }
        let elapsed = timestamp - startedAt
        guard elapsed.isFinite else {
            reject(.invalidTimestamp)
            return false
        }
        lastTimestamp = timestamp
        guard elapsed < configuration.maximumDuration else {
            terminate(.timeout)
            return false
        }
        if phase == .awaitingSecondDown,
           timestamp - firstReleaseAt >= configuration.doubleTapInterval {
            terminate(.timeout)
            return false
        }
        if let point {
            let dx = point.x - origin.x
            let dy = point.y - origin.y
            guard dx.isFinite, dy.isFinite else {
                reject(.invalidCoordinates)
                return false
            }
            if hypot(dx, dy) > configuration.movementSlop {
                terminate(.tapSlopExceeded)
                return false
            }
        }
        return true
    }

    private mutating func recognize() {
        finish(.recognized(GestureInput(platform: platform, surface: surface, pattern: .tap(tap))),
               state: .released)
    }

    private mutating func reject(_ reason: GestureRejectionReason) {
        finish(.rejected(reason), state: .rejected(reason))
    }

    private mutating func terminate(_ reason: GestureCancellationReason) {
        finish(.cancelled(reason), state: .cancelled(reason))
    }

    private mutating func finish(_ result: GestureReleaseResult, state: GestureRecognitionState) {
        self.state = state
        phase = .terminal
        terminalResult = result
    }

    private mutating func emitTerminal() -> GestureRelease? {
        guard !delivered, let terminalResult else { return nil }
        delivered = true
        return GestureRelease(context: context, result: terminalResult)
    }
}
