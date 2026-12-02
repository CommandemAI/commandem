import Foundation

/// Attention buckets as the shared vocabulary names them (contract/vocab.json
/// `buckets` and `bucket_labels`). The wire also carries "idle" for the quiet
/// bucket; it has no vocab label yet, so it falls back to the capitalized id.
enum MobileBucket: String, CaseIterable {
    case attention, active, quiet

    /// Long label, mirroring `bucket_labels[<id>].long` in contract/vocab.json.
    var label: String {
        switch self {
        case .attention: return "Needs you"
        case .active: return "Active"
        case .quiet: return "Quiet"
        }
    }

    static func label(forWire wire: String) -> String {
        MobileBucket(rawValue: wire)?.label ?? wire.capitalized
    }
}
