import Foundation

/// Inactive value-codec prerequisite. These values grant no process, storage,
/// permission, transport, or dispatch authority.
enum ChatRecoveryValueError: Error, Equatable {
    case invalid, oversized, retentionRefused, identityMismatch
    case unsupported(String)
}

/// Preserve finite binary64 values without routing counters through Double or
/// teaching the shared signed JSON scanner a floating-point grammar.
struct ChatRecoveryFiniteDouble: Encodable, Equatable, Sendable {
    let bitPattern: UInt64

    init(_ value: Double) throws {
        guard value.isFinite else { throw ChatRecoveryValueError.invalid }
        bitPattern = value.bitPattern
    }

    var value: Double { Double(bitPattern: bitPattern) }

    func encode(to encoder: Encoder) throws {
        var container = encoder.singleValueContainer()
        try container.encode(String(format: "%016llx", bitPattern))
    }

    static func decode(_ node: SavedDeliveryJSON.Node) throws -> Self {
        let text = try node.text()
        guard text.utf8.count == 16,
              text.utf8.allSatisfy({ (48...57).contains($0) || (97...102).contains($0) }),
              let bits = UInt64(text, radix: 16) else { throw ChatRecoveryValueError.invalid }
        let result = try Self(Double(bitPattern: bits))
        guard result.bitPattern == bits else { throw ChatRecoveryValueError.invalid }
        return result
    }
}

/// The fixed reference epoch is Foundation's 2001-01-01, not a wall-clock read.
struct ChatRecoveryDateValue: Encodable, Equatable, Sendable {
    let referenceInterval: ChatRecoveryFiniteDouble

    init(_ date: Date) throws {
        referenceInterval = try ChatRecoveryFiniteDouble(date.timeIntervalSinceReferenceDate)
        guard Date(timeIntervalSinceReferenceDate: referenceInterval.value)
            .timeIntervalSinceReferenceDate.bitPattern == referenceInterval.bitPattern else {
            throw ChatRecoveryValueError.invalid
        }
    }

    var date: Date { Date(timeIntervalSinceReferenceDate: referenceInterval.value) }

    func encode(to encoder: Encoder) throws { try referenceInterval.encode(to: encoder) }

    static func decode(_ node: SavedDeliveryJSON.Node) throws -> Self {
        let number = try ChatRecoveryFiniteDouble.decode(node)
        let result = try Self(Date(timeIntervalSinceReferenceDate: number.value))
        guard result.referenceInterval == number else { throw ChatRecoveryValueError.invalid }
        return result
    }
}

/// A bounded sum checked before encoding allocates output. It never truncates.
struct ChatRecoveryByteBudget {
    private(set) var remaining: Int
    init(_ maximum: Int) throws {
        guard maximum > 0 else { throw ChatRecoveryValueError.invalid }
        remaining = maximum
    }
    mutating func include(_ count: Int) throws {
        guard count >= 0, count <= remaining else { throw ChatRecoveryValueError.oversized }
        remaining -= count
    }
    mutating func include(_ text: String) throws { try include(text.utf8.count) }
}
