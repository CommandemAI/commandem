import Foundation

// PolarisAgentRuns reads `polaris queue --json` for the Agents
// window: the aggregated cross-project view of every queued / in-
// flight / awaiting-approval / terminal agent run. Pure transport;
// the Go side owns lifecycle (enqueue/runner/approve/kill) and the
// AgentRun shape this file decodes.
enum PolarisAgentRuns {
    struct Run: Decodable, Identifiable, Hashable {
        let runID: String
        let project: String
        let task: String
        let mode: String?
        let phase: String
        let plan: String?
        let err: String?
        let unattended: Bool?
        let pid: Int?
        let enqueuedAt: String?
        let startedAt: String?
        let endedAt: String?

        var id: String { runID }

        enum CodingKeys: String, CodingKey {
            case runID = "run_id"
            case project, task, mode, phase, plan, err, unattended, pid
            case enqueuedAt = "enqueued_at"
            case startedAt = "started_at"
            case endedAt = "ended_at"
        }

        // isAwaitingApproval gates the per-row Approve button.
        var isAwaitingApproval: Bool {
            AgentPhase.matches(phase, AgentPhase.needsApproval)
        }
        // isInFlight gates the per-row Kill button: only runs that
        // are actively doing work can be killed (queued ones get
        // cancelled implicitly when the runner stops).
        var isInFlight: Bool {
            phase == "planning" || phase == "executing" || phase == "running"
        }
        // isTerminal sorts terminal runs below live ones in the UI.
        var isTerminal: Bool {
            phase == "done" || phase == "failed" || phase == "killed"
        }
    }

    static func list(polarisPath: String?) async -> [Run] {
        let r = await PolarisExec.capture(polarisPath: polarisPath,
                                          ["queue", "--json"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let runs = decodeJSON([Run].self, from: data, context: "queue")
        else { return [] }
        return runs
    }
}
