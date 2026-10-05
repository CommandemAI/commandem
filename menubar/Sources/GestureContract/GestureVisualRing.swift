import Foundation

/// Logical points in the canonical y-up convention, never display pixels.
public struct GesturePoint: Equatable, Sendable {
    public let x: Double
    public let y: Double

    public init(x: Double, y: Double) {
        self.x = x
        self.y = y
    }

    public var isFinite: Bool { x.isFinite && y.isFinite }
}

public enum GestureCoordinateConvention: Equatable, Sendable {
    case yUp, yDown
}

/// Timestamps are supplied monotonic logical seconds, not wall-clock dates.
/// Normalization happens at the platform boundary, before recognition.
public struct GestureSample: Equatable, Sendable {
    public let point: GesturePoint
    public let timestamp: Double

    public init(x: Double, y: Double, timestamp: Double,
                convention: GestureCoordinateConvention = .yUp) {
        point = GesturePoint(x: x, y: convention == .yUp ? y : -y)
        self.timestamp = timestamp
    }
}

/// Append is O(1). A visual read copies at most 256 points in chronological
/// order. This ring is never read by semantic recognition.
struct GestureVisualRing: Sendable {
    static let capacity = 256
    private var storage: [GesturePoint] = []
    private var nextIndex = 0

    init() {
        storage.reserveCapacity(Self.capacity)
    }

    var count: Int { storage.count }

    var points: [GesturePoint] {
        guard storage.count == Self.capacity, nextIndex != 0 else { return storage }
        return Array(storage[nextIndex...]) + Array(storage[..<nextIndex])
    }

    mutating func append(_ point: GesturePoint) {
        if storage.count < Self.capacity {
            storage.append(point)
        } else {
            storage[nextIndex] = point
        }
        nextIndex = (nextIndex + 1) % Self.capacity
    }

    mutating func clear() {
        storage.removeAll(keepingCapacity: true)
        nextIndex = 0
    }
}
