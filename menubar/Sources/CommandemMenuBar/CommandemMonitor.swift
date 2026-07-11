import Foundation

// CommandemMonitor reads `commandem monitor --json` -- HTTP health
// check results for projects with a health_url configured. Pure
// transport; the Go side owns the checking, state persistence,
// and attention-policy integration.
enum CommandemMonitor {
    // SubResult is one synthetic check within a project's rollup (the
    // [[check]] breakdown: status / body / SSL per endpoint).
    struct SubResult: Decodable, Identifiable {
        let url: String
        let name: String?
        let status: String
        let statusCode: Int?
        let error: String?
        var id: String { (name ?? "") + url }
        enum CodingKeys: String, CodingKey {
            case url, name, status, error
            case statusCode = "status_code"
        }
    }

    struct CheckResult: Decodable, Identifiable {
        let project: String
        let url: String
        let status: String  // "up", "down", "unknown" (aggregate)
        let statusCode: Int?
        let latencyMS: Int64
        let error: String?
        let checkedAt: String  // RFC3339
        let checks: [SubResult]?  // per-check breakdown (multi-endpoint)

        var id: String { project }

        enum CodingKeys: String, CodingKey {
            case project, url, status, error, checks
            case statusCode = "status_code"
            case latencyMS = "latency_ms"
            case checkedAt = "checked_at"
        }
    }

    struct Report: Decodable {
        let results: [CheckResult]
    }

    static func fetch(commandemPath: String?) async -> Report? {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                          ["monitor", "--json"])
        // `commandem monitor --json` exits 0 on success. Accept any
        // exit code as long as stdout is valid JSON (a single down
        // endpoint is still a valid check, not an error).
        guard let data = r.output.data(using: .utf8) else { return nil }
        return decodeJSON(Report.self, from: data, context: "monitor")
    }
}

/// Format an RFC3339 timestamp as a short local time string.
/// Delegates to the shared formatShortTime (CommandemPanes.swift) which
/// uses pre-allocated static formatters.
func monitorShortTime(_ ts: String) -> String {
    formatShortTime(ts)
}

/// Map a monitor status string to its display color.
func monitorStatusColor(_ status: String) -> MonitorColor {
    switch MonitorStatus(rawValue: status) {
    case .up:   return .up
    case .down: return .down
    default:    return .unknown  // .unknown / nil (unrecognized wire string)
    }
}

/// Status color semantic tokens (testable without SwiftUI).
enum MonitorColor: String {
    case up, down, unknown
}
