import Foundation

// CommandemAgentRuns reads `commandem queue --json` for the Agents
// window: the aggregated cross-project view of every queued / in-
// flight / awaiting-approval / terminal agent run. Pure transport;
// the Go side owns lifecycle (enqueue/runner/approve/kill) and the
// AgentRun shape this file decodes.
enum CommandemAgentRuns {
    struct Run: Decodable, Identifiable, Hashable {
        let runID: String
        let project: String
        let task: String
        let account: String?
        let mode: String?
        let phase: String
        let plan: String?
        let err: String?
        let unattended: Bool?
        let pid: Int?
        let enqueuedAt: String?
        let startedAt: String?
        let endedAt: String?
        // live is the last transcript turn for an in-flight run ("what the
        // agent is doing now"), populated by `queue --json` only while
        // planning/executing and the session is fresh.
        let live: String?

        var id: String { runID }

        enum CodingKeys: String, CodingKey {
            case runID = "run_id"
            case project, task, account, mode, phase, plan, err, unattended, pid, live
            case enqueuedAt = "enqueued_at"
            case startedAt = "started_at"
            case endedAt = "ended_at"
        }

        // isAwaitingApproval gates the per-row Approve button.
        var isAwaitingApproval: Bool {
            AgentPhase.matches(phase, AgentPhase.needsApproval)
        }
        var isAwaitingContextReview: Bool {
            AgentPhase.matches(phase, AgentPhase.needsContextReview)
        }
        // isInFlight gates the per-row Kill button: only runs that
        // are actively doing work can be killed (queued ones get
        // cancelled implicitly when the runner stops).
        var isInFlight: Bool {
            AgentPhase.matches(phase, AgentPhase.inFlight)
        }
        // isTerminal sorts terminal runs below live ones in the UI.
        var isTerminal: Bool {
            AgentPhase.matches(phase, AgentPhase.terminal)
        }

        // startedDate / endedDate are the Date-typed views of startedAt/
        // endedAt, guarded against Go's zero time.Time ("0001-01-01T00:
        // 00:00Z", which `time.Time`'s `omitempty` tag does NOT suppress --
        // see GoTime's doc comment in ISODateCache.swift). A queued run
        // (never started) or an in-flight one (never ended) carries exactly
        // that placeholder on the wire; nil here means "not a real instant,"
        // never "739897d ago".
        var startedDate: Date? { ISODateCache.parseGoTime(startedAt) }
        var endedDate: Date? { ISODateCache.parseGoTime(endedAt) }
    }

    // Wrapped is the object envelope `queue --json` emits ({"runs":[...]}),
    // matching the --json "object with a named key" convention (and the web
    // /api/queue shape). Decoded tolerantly alongside the legacy bare array so
    // an older CLI (bare array) and a newer one (object) both parse -- no
    // lockstep release needed, the same migration sessions --json used.
    private struct Wrapped: Decodable { let runs: [Run] }
    private struct Single: Decodable { let run: Run }

    static func list(commandemPath: String?) async -> [Run] {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                          ["queue", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8) else { return [] }
        if let w = try? JSONDecoder().decode(Wrapped.self, from: data) { return w.runs }
        return decodeJSON([Run].self, from: data, context: "queue") ?? []
    }

    /// Narrow state read used only to reconcile an approval that lost a race
    /// to another window or CLI. It avoids turning the full fleet queue (and
    /// its remote-node fan-out) into part of an error path.
    static func one(commandemPath: String?, runID: String) async -> Run? {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                            ["queue", "--run", runID, "--json"])
        guard r.ok, let data = r.output.data(using: .utf8) else { return nil }
        return try? JSONDecoder().decode(Single.self, from: data).run
    }
}
