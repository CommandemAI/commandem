import Foundation
#if canImport(FoundationModels)
import FoundationModels
#endif

// FoundationModelSupport is the runtime capability gate for Apple's on-device
// Foundation Models (macOS 26+). The framework is Swift-only and macOS-26-only,
// so detection -- like LoginItem -- correctly lives in the Swift shell (the Go
// core has no way to call it). Every FM-powered feature MUST consult this first;
// it degrades cleanly to the cloud/heuristic path when the model isn't there.
//
// Detection is layered so it is safe to call on ANY macOS, including SDKs that
// predate the framework:
//   1. canImport(FoundationModels) -- was this binary built against an SDK that
//      HAS the framework? (false on older Xcode -> .frameworkUnavailable)
//   2. #available(macOS 26, *)     -- is the RUNNING OS new enough? (the app's
//      deployment target is macOS 13, so this is a real runtime check)
//   3. SystemLanguageModel.availability -- the framework's own verdict: device
//      eligible, Apple Intelligence enabled, model downloaded.
// No path throws and no FM symbol is touched unless all guards pass, so this
// never crashes or fails to link on an unsupported system.

/// Why the on-device model is or isn't usable -- granular enough for the UI to
/// tell the user how to fix it (enable Apple Intelligence, wait for download).
enum FoundationModelStatus: Equatable {
    case available
    case unsupportedOS         // built with the SDK, running < macOS 26
    case frameworkUnavailable  // built against an SDK without FoundationModels
    case deviceNotEligible     // hardware can't run Apple Intelligence
    case notEnabled            // Apple Intelligence turned off in System Settings
    case modelNotReady         // eligible + enabled, model still downloading
    case unknown(String)       // a future/unrecognized availability reason

    /// The single gate every FM feature checks.
    var isAvailable: Bool { self == .available }

    /// Short, user-facing reason for why FM features are on or off.
    var reason: String {
        switch self {
        case .available: return "On-device model ready"
        case .unsupportedOS: return "Requires macOS 26 or later"
        case .frameworkUnavailable: return "Built without the Foundation Models SDK"
        case .deviceNotEligible: return "This Mac can't run Apple Intelligence"
        case .notEnabled: return "Apple Intelligence is off (System Settings)"
        case .modelNotReady: return "On-device model is still downloading"
        case .unknown(let s): return s
        }
    }
}

enum FoundationModelSupport {
    /// Detects on-device model support without throwing. Cheap and safe to call
    /// repeatedly -- the framework caches its own availability, and the
    /// non-26 paths are pure branches.
    // CACHED: this queries a system framework and is called from render
    // paths (22 samples in the 2026-07-31 stall capture) -- the same
    // no-blocking-calls-in-a-render-path rule that caught SMAppService.
    // Availability cannot change mid-session in any way that matters.
    private static var cached: FoundationModelStatus?

    static func status() -> FoundationModelStatus {
        if let c = cached { return c }
        let s = computeStatus()
        cached = s
        return s
    }

    private static func computeStatus() -> FoundationModelStatus {
        #if canImport(FoundationModels)
        if #available(macOS 26, *) {
            switch SystemLanguageModel.default.availability {
            case .available:
                return .available
            case .unavailable(let reason):
                switch reason {
                case .deviceNotEligible: return .deviceNotEligible
                case .appleIntelligenceNotEnabled: return .notEnabled
                case .modelNotReady: return .modelNotReady
                @unknown default: return .unknown("Unavailable (unrecognized reason)")
                }
            @unknown default:
                return .unknown("Unrecognized availability")
            }
        } else {
            return .unsupportedOS
        }
        #else
        return .frameworkUnavailable
        #endif
    }

    /// Convenience gate for feature code: `if FoundationModelSupport.isAvailable { ... }`.
    static var isAvailable: Bool { status().isAvailable }
}
