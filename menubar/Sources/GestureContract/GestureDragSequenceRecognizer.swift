import Foundation

/// Guards one selected Draw sequence around the unchanged directional geometry.
/// Native ownership, clock delivery, eligibility and dispatch belong to callers.
/// Every active event revalidates context; only release can recognize. The first
/// terminal result is emitted once and clears all captured visual/semantic data.
public struct GestureDragSequenceRecognizer: Sendable {
    public static let maximumVisualPoints = DirectionalGestureRecognizer.maximumVisualPoints
    public let configuration: GestureRecognitionConfiguration
    public let context: InvocationContext
    public let platform: GesturePlatform
    public let surface: GestureSurface
    public private(set) var state: GestureRecognitionState = .capturing

    private let startedAt: Double
    private var lastTimestamp: Double
    private var inner: DirectionalGestureRecognizer?
    private var terminalResult: GestureReleaseResult?
    private var delivered = false

    public init(configuration: GestureRecognitionConfiguration, context: InvocationContext,
                platform: GesturePlatform, surface: GestureSurface, origin: GestureSample) {
        self.configuration = configuration
        self.context = context
        self.platform = platform
        self.surface = surface
        startedAt = origin.timestamp
        lastTimestamp = origin.timestamp
        inner = DirectionalGestureRecognizer(configuration: configuration, context: context,
                                             platform: platform, surface: surface, origin: origin)
        if let initialState = inner?.state, case .rejected(let reason) = initialState {
            finish(.rejected(reason), state: .rejected(reason))
        }
    }

    public var directions: [GestureDirection] { inner?.directions ?? [] }
    public var visualPoints: [GesturePoint] { inner?.visualPoints ?? [] }
    public var visualPointCount: Int { inner?.visualPointCount ?? 0 }

    @discardableResult
    public mutating func move(_ sample: GestureSample,
                              currentContext: InvocationContext?) -> GestureRelease? {
        if state == .capturing,
           validate(timestamp: sample.timestamp, point: sample.point, currentContext: currentContext) {
            if let innerState = inner?.append(sample) {
                switch innerState {
                case .rejected(let reason): finish(.rejected(reason), state: .rejected(reason))
                case .cancelled(let reason): finish(.cancelled(reason), state: .cancelled(reason))
                case .capturing, .released: break
                }
            }
        }
        return emitTerminal()
    }

    @discardableResult
    public mutating func release(_ sample: GestureSample,
                                 currentContext: InvocationContext?) -> GestureRelease? {
        if state == .capturing,
           validate(timestamp: sample.timestamp, point: sample.point, currentContext: currentContext),
           let release = inner?.release(sample, currentContext: currentContext) {
            switch release.result {
            case .cancelled(let reason): finish(release.result, state: .cancelled(reason))
            case .rejected(let reason): finish(release.result, state: .rejected(reason))
            case .recognized, .empty: finish(release.result, state: .released)
            }
        }
        return emitTerminal()
    }

    /// Time affects sequence validity only. No synthetic coordinate is sent to
    /// the inner recognizer, so clocks leave anchors and visual points intact.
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
        if state == .capturing { finish(.cancelled(reason), state: .cancelled(reason)) }
        return emitTerminal()
    }

    @discardableResult
    private mutating func validate(timestamp: Double, point: GesturePoint?,
                                   currentContext: InvocationContext?) -> Bool {
        if let reason = context.cancellationReason(comparedTo: currentContext) {
            finish(.cancelled(reason), state: .cancelled(reason))
            return false
        }
        if let point, !point.isFinite {
            finish(.rejected(.invalidCoordinates), state: .rejected(.invalidCoordinates))
            return false
        }
        guard timestamp.isFinite, timestamp >= 0 else {
            finish(.rejected(.invalidTimestamp), state: .rejected(.invalidTimestamp))
            return false
        }
        guard timestamp >= lastTimestamp else {
            finish(.rejected(.outOfOrderTimestamp), state: .rejected(.outOfOrderTimestamp))
            return false
        }
        let elapsed = timestamp - startedAt
        guard elapsed.isFinite else {
            finish(.rejected(.invalidTimestamp), state: .rejected(.invalidTimestamp))
            return false
        }
        lastTimestamp = timestamp
        guard elapsed < configuration.maximumDuration else {
            finish(.cancelled(.timeout), state: .cancelled(.timeout))
            return false
        }
        return true
    }

    private mutating func finish(_ result: GestureReleaseResult, state: GestureRecognitionState) {
        self.state = state
        terminalResult = result
        inner = nil
    }

    private mutating func emitTerminal() -> GestureRelease? {
        guard !delivered, let terminalResult else { return nil }
        delivered = true
        return GestureRelease(context: context, result: terminalResult)
    }
}
