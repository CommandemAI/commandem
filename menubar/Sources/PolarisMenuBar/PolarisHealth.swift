import Foundation

// PolarisHealth reads `polaris health --json` -- the cross-project
// engineering hygiene audit. Pure transport; the Go side owns the
// checks (pre-commit hooks, test files, linter config, trunk-based,
// git clean, CLAUDE.md brief, gitignore) and this file decodes them.
enum PolarisHealth {
    struct Check: Decodable, Identifiable {
        let name: String
        let status: String  // "pass", "fail", "skip"
        let message: String
        var fixable: Bool?
        var fixHint: String?

        var id: String { name }

        enum CodingKeys: String, CodingKey {
            case name, status, message, fixable
            case fixHint = "fix_hint"
        }
    }

    struct ProjectHealth: Decodable, Identifiable {
        let name: String
        let workingDir: String
        let passed: Int
        let total: Int
        let checks: [Check]

        var id: String { name }

        enum CodingKeys: String, CodingKey {
            case name, passed, total, checks
            case workingDir = "working_dir"
        }
    }

    struct Report: Decodable {
        let projects: [ProjectHealth]
    }

    static func fetch(polarisPath: String?) async -> Report? {
        let r = await PolarisExec.capture(polarisPath: polarisPath,
                                          ["health", "--json"])
        // `polaris health --json` exits 1 when any check fails but
        // still writes valid JSON to stdout. Accept both exit codes.
        guard let data = r.output.data(using: .utf8) else { return nil }
        return decodeJSON(Report.self, from: data, context: "health")
    }
}
