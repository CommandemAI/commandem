import Foundation

public struct GestureRecognitionConfiguration: Equatable, Sendable {
    public static let captureDurationCeiling: Double = 10
    public let segmentThreshold: Double
    public let maximumDuration: Double

    public init(segmentThreshold: Double, maximumDuration: Double) throws {
        guard segmentThreshold.isFinite, segmentThreshold > 0 else {
            throw GestureContractError.invalidSegmentThreshold
        }
        guard maximumDuration.isFinite, maximumDuration > 0,
              maximumDuration <= Self.captureDurationCeiling else {
            throw GestureContractError.invalidCaptureDuration
        }
        self.segmentThreshold = segmentThreshold
        self.maximumDuration = maximumDuration
    }

    /// Design hypotheses, not calibrated defaults. Mobile callers must supply
    /// an explicitly chosen configuration rather than inherit desktop values.
    public static let desktopHypothesis = try! GestureRecognitionConfiguration(
        segmentThreshold: 18, maximumDuration: 10
    )
}

public enum GestureRecognitionState: Equatable, Sendable {
    case capturing
    case rejected(GestureRejectionReason)
    case cancelled(GestureCancellationReason)
    case released
}

public enum GestureReleaseResult: Equatable, Sendable {
    case recognized(GestureInput)
    case empty
    case rejected(GestureRejectionReason)
    case cancelled(GestureCancellationReason)
}

public struct GestureRelease: Equatable, Sendable {
    public let context: InvocationContext
    public let result: GestureReleaseResult
}

/// One instance owns one pointer/touch sequence. No actions or native menus
/// execute here. A terminal result persists until release, and release yields
/// exactly one decision even when a platform repeats its callback.
///
/// Recognition compares each sample to the last accepted anchor. The dead
/// zone is an axis-aligned square: neither axis reaching the threshold adds a
/// segment. The dominant axis wins; an exact diagonal tie chooses horizontal.
/// Accepted samples advance the anchor even when repeats collapse. These
/// deterministic choices are hypotheses to calibrate in the practice adapter.
/// Semantic storage is O(1): one anchor and at most four collapsed directions.
public struct DirectionalGestureRecognizer: Sendable {
    public static let maximumVisualPoints = GestureVisualRing.capacity
    public let configuration: GestureRecognitionConfiguration
    public let context: InvocationContext
    public let platform: GesturePlatform
    public let surface: GestureSurface
    public private(set) var state: GestureRecognitionState = .capturing
    public private(set) var directions: [GestureDirection] = []

    private let startedAt: Double
    private var lastTimestamp: Double
    private var anchor: GesturePoint
    private var visualRing = GestureVisualRing()

    public init(configuration: GestureRecognitionConfiguration, context: InvocationContext,
                platform: GesturePlatform, surface: GestureSurface, origin: GestureSample) {
        self.configuration = configuration
        self.context = context
        self.platform = platform
        self.surface = surface
        startedAt = origin.timestamp
        lastTimestamp = origin.timestamp
        anchor = origin.point
        directions.reserveCapacity(GestureStroke.maximumSegments)
        if !origin.point.isFinite {
            state = .rejected(.invalidCoordinates)
        } else if !origin.timestamp.isFinite || origin.timestamp < 0 {
            state = .rejected(.invalidTimestamp)
        } else {
            visualRing.append(origin.point)
        }
    }

    public var visualPoints: [GesturePoint] { visualRing.points }
    public var visualPointCount: Int { visualRing.count }

    @discardableResult
    public mutating func append(_ sample: GestureSample) -> GestureRecognitionState {
        guard state == .capturing else { return state }
        guard sample.point.isFinite else { return reject(.invalidCoordinates) }
        guard sample.timestamp.isFinite, sample.timestamp >= 0 else { return reject(.invalidTimestamp) }
        guard sample.timestamp >= lastTimestamp else { return reject(.outOfOrderTimestamp) }
        let elapsed = sample.timestamp - startedAt
        guard elapsed.isFinite else { return reject(.invalidTimestamp) }
        guard elapsed < configuration.maximumDuration else {
            cancel(.timeout)
            return state
        }
        let dx = sample.point.x - anchor.x
        let dy = sample.point.y - anchor.y
        guard dx.isFinite, dy.isFinite else { return reject(.invalidCoordinates) }
        lastTimestamp = sample.timestamp
        visualRing.append(sample.point)
        let xDistance = abs(dx)
        let yDistance = abs(dy)
        guard max(xDistance, yDistance) >= configuration.segmentThreshold else { return state }
        let direction: GestureDirection = xDistance >= yDistance
            ? (dx >= 0 ? .right : .left)
            : (dy >= 0 ? .up : .down)
        anchor = sample.point
        if directions.last != direction {
            guard directions.count < GestureStroke.maximumSegments else { return reject(.segmentLimit) }
            directions.append(direction)
        }
        return state
    }

    /// Adapters call on lost release, lifecycle loss, or native arbitration.
    /// The first terminal cause wins and late samples cannot resurrect capture.
    public mutating func cancel(_ reason: GestureCancellationReason) {
        guard state == .capturing else { return }
        state = .cancelled(reason)
        directions.removeAll(keepingCapacity: true)
        visualRing.clear()
    }

    /// Revalidate the frozen origin before emitting even an empty result. A
    /// missing origin fails closed; adapters separately revalidate the binding
    /// and action against the returned input before performing anything.
    public mutating func release(_ sample: GestureSample, currentContext: InvocationContext?) -> GestureRelease? {
        guard state != .released else { return nil }
        if state == .capturing {
            if let reason = context.cancellationReason(comparedTo: currentContext) {
                cancel(reason)
            } else {
                append(sample)
            }
        }
        let result: GestureReleaseResult
        switch state {
        case .capturing:
            if directions.isEmpty {
                result = .empty
            } else if let stroke = try? GestureStroke(directions: directions) {
                result = .recognized(GestureInput(platform: platform, surface: surface, pattern: .stroke(stroke)))
            } else {
                // Defensive invariant guard: malformed semantic state never
                // becomes a valid prefix or a native fallback.
                result = .rejected(.segmentLimit)
            }
        case .rejected(let reason): result = .rejected(reason)
        case .cancelled(let reason): result = .cancelled(reason)
        case .released: return nil
        }
        state = .released
        directions.removeAll(keepingCapacity: true)
        visualRing.clear()
        return GestureRelease(context: context, result: result)
    }

    private mutating func reject(_ reason: GestureRejectionReason) -> GestureRecognitionState {
        state = .rejected(reason)
        directions.removeAll(keepingCapacity: true)
        visualRing.clear()
        return state
    }
}
