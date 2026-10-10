import Foundation
import GestureSupport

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

/// Adapter keeps Commandem origin/platform contracts; shared capture owns
/// geometry, bounded storage, time validation and exactly-once release.
public struct DirectionalGestureRecognizer: Sendable {
    public static let maximumVisualPoints = StrokeCapture<GestureCancellationReason>.maximumVisualPoints
    public let configuration: GestureRecognitionConfiguration
    public let context: InvocationContext
    public let platform: GesturePlatform
    public let surface: GestureSurface
    private var capture: StrokeCapture<GestureCancellationReason>

    public init(configuration: GestureRecognitionConfiguration, context: InvocationContext,
                platform: GesturePlatform, surface: GestureSurface, origin: GestureSample) {
        self.configuration = configuration; self.context = context
        self.platform = platform; self.surface = surface
        // Configuration construction already validates these exact values.
        capture = try! StrokeCapture(origin: origin, threshold: configuration.segmentThreshold,
            maximumDuration: configuration.maximumDuration, overflow: .reject, timeoutReason: .timeout)
    }

    public var state: GestureRecognitionState {
        switch capture.state {
        case .capturing: return .capturing
        case .rejected(let reason): return .rejected(reason)
        case .cancelled(let reason): return .cancelled(reason)
        case .released: return .released
        }
    }
    public var directions: [GestureDirection] { capture.directions }
    public var visualPoints: [GesturePoint] { capture.visualPoints }
    public var visualPointCount: Int { capture.visualPointCount }

    @discardableResult
    public mutating func append(_ sample: GestureSample) -> GestureRecognitionState {
        capture.move(sample); return state
    }
    public mutating func cancel(_ reason: GestureCancellationReason) { capture.cancel(reason) }

    public mutating func release(_ sample: GestureSample, currentContext: InvocationContext?) -> GestureRelease? {
        guard let result = capture.release(sample, cancellation: context.cancellationReason(comparedTo: currentContext)) else { return nil }
        let translated: GestureReleaseResult
        switch result {
        case .recognized(let directions):
            guard let stroke = try? GestureStroke(directions: directions) else {
                return GestureRelease(context: context, result: .rejected(.segmentLimit))
            }
            translated = .recognized(GestureInput(platform: platform, surface: surface, pattern: .stroke(stroke)))
        case .empty: translated = .empty
        case .rejected(let reason): translated = .rejected(reason)
        case .cancelled(let reason): translated = .cancelled(reason)
        }
        return GestureRelease(context: context, result: translated)
    }
}
