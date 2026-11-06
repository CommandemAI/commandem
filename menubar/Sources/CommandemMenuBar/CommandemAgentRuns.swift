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
    private struct Wrapped: Decodable {
        let runs: [Run]
        let dropped: Int
        enum CodingKeys: CodingKey { case runs }
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            if try c.decodeNil(forKey: .runs) { runs = []; dropped = 0; return }
            var arr = try c.nestedUnkeyedContainer(forKey: .runs)
            (runs, dropped) = try decodeLossyArray(Run.self, from: &arr)
        }
    }
    private struct Legacy: Decodable {
        let runs: [Run]
        let dropped: Int
        init(from decoder: Decoder) throws {
            var arr = try decoder.unkeyedContainer()
            (runs, dropped) = try decodeLossyArray(Run.self, from: &arr)
        }
    }
    private struct Single: Decodable { let run: Run }

    struct ListOutcome {
        // nil means unavailable; [] means a successfully read empty queue.
        let runs: [Run]?
        let error: String?
    }

    struct ListState {
        private(set) var runs: [Run] = []
        private(set) var error: String?
        mutating func apply(_ result: ListOutcome) {
            if let fresh = result.runs, fresh != runs { runs = fresh }
            let detail = result.error.map { result.runs == nil && !runs.isEmpty
                ? "Showing last successful queue. " + $0 : $0 }
            if error != detail { error = detail }
        }
    }

    static func list(commandemPath: String?) async -> ListOutcome {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
                                          ["queue", "--json"], timeout: 30)
        return outcome(ok: r.ok, output: r.output, detail: r.combined)
    }

    static func outcome(ok: Bool, output: String, detail: String) -> ListOutcome {
        guard ok else {
            let d = detail.trimmingCharacters(in: .whitespacesAndNewlines)
            return ListOutcome(runs: nil, error: "Agent queue unavailable: " + (d.isEmpty ? "command failed." : String(d.prefix(300))))
        }
        let data = Data(output.utf8)
        let decoded: ([Run], Int)?
        if let w = try? JSONDecoder().decode(Wrapped.self, from: data) { decoded = (w.runs, w.dropped) }
        else if let w = try? JSONDecoder().decode(Legacy.self, from: data) { decoded = (w.runs, w.dropped) }
        else { decoded = nil }
        guard let (runs, dropped) = decoded else {
            return ListOutcome(runs: nil, error: "Agent queue unavailable: invalid JSON or queue shape.")
        }
        return ListOutcome(runs: runs, error: dropped > 0 ? "Agent queue: dropped \(dropped) malformed run(s); list is incomplete." : nil)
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
