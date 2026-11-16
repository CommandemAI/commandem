import Foundation

/// An absent additive report means not reported. Legacy project admission
/// remains compatible; absence never asserts a measured complete aggregate.
enum ProjectSourceAvailability: Equatable, Sendable {
    case notReported
    case incomplete(SourceAvailabilityReason)
    case invalid

    var blocksProjectEffects: Bool {
        switch self {
        case .notReported: return false
        case .incomplete, .invalid: return true
        }
    }

    var caption: String? {
        switch self {
        case .notReported: return nil
        case .incomplete(let reason): return "\(SourceAvailabilitySource.polaris.displayName) source incomplete (\(reason.caption))"
        case .invalid: return "\(SourceAvailabilitySource.polaris.displayName) availability unreadable"
        }
    }

    private struct Report: Decodable {
        let source: SourceAvailabilitySource
        let state: SourceAvailabilityState
        let reason: SourceAvailabilityReason
    }

    static func decode<Key: CodingKey>(from container: KeyedDecodingContainer<Key>,
                                       forKey key: Key) -> Self {
        guard container.contains(key) else { return .notReported }
        // Present null, malformed values and future unknown vocabularies must
        // not silently downgrade to an older producer's absent report.
        guard let report = try? container.decode(Report.self, forKey: key) else { return .invalid }
        switch (report.source, report.state) {
        case (.polaris, .incomplete): return .incomplete(report.reason)
        }
    }
}
