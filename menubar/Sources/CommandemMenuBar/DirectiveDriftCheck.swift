import Foundation

// DirectiveDriftCheck is pure transport for the Go `directive_drift` health
// check (Mission m-b101887a): which registered projects are behind on the
// standing directives (stale, deferred, missing) and why. Go owns the
// classification (internal/brief.ClassifyDrift); this file decodes the
// additive `directive_drift` object of `commandem health --check
// directive_drift --json` and runs `commandem brief --apply <project>` for
// the "Sync when clean" action. Nothing here runs in a render path: the
// store polls `fetch` off the main actor on its own cadence.
enum DirectiveDriftCheck {
    struct Entry: Decodable, Equatable {
        let name: String
        let state: String
        let message: String
    }

    struct Report: Decodable, Equatable {
        let counts: [String: Int]
        let projects: [Entry]

        func count(_ state: DirectiveDriftState) -> Int { counts[state.rawValue] ?? 0 }
        /// Projects a sync could apply to. `brief --apply` itself refuses a
        /// project whose guidance is still dirty, so listing deferred ones is safe.
        var syncCandidates: [String] { projects.map(\.name) }
        var behind: Int { projects.count }
    }

    private struct Envelope: Decodable {
        let directive_drift: Report?
    }

    /// Decodes the `directive_drift` object; nil when the CLI predates it or
    /// the payload is unreadable, so a caller keeps its last known report.
    static func decode(_ data: Data) -> Report? {
        decodeJSON(Envelope.self, from: data, context: "health directive_drift")?.directive_drift
    }

    static func fetch(commandemPath: String?) async -> Report? {
        // Exits 1 when the check fails but still prints valid JSON.
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                            ["health", "--check", "directive_drift", "--json"])
        guard let data = r.output.data(using: .utf8) else { return nil }
        return decode(data)
    }

    struct SyncOutcome: Equatable {
        var synced = 0
        var refused: [String] = []
    }

    /// Runs `commandem brief --apply <project>` for each project in turn. A
    /// project whose guidance is still dirty is refused by the Go writer (and
    /// recorded as a finding there); the app never decides cleanliness.
    static func sync(commandemPath: String?, projects: [String]) async -> SyncOutcome {
        var out = SyncOutcome()
        for project in projects {
            let r = await CommandemExec.capture(commandemPath: commandemPath, ["brief", "--apply", project])
            if r.ok { out.synced += 1 } else { out.refused.append(project) }
        }
        return out
    }

    static func toast(_ outcome: SyncOutcome) -> String {
        if outcome.refused.isEmpty {
            return "Synced \(outcome.synced) project\(outcome.synced == 1 ? "" : "s")"
        }
        return "Synced \(outcome.synced), \(outcome.refused.count) still not clean"
    }
}
