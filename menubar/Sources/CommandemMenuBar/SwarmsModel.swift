import Foundation

// SwarmsModel decodes `commandem swarm ls|show|report --json` -- pure
// transport, like CommandemMonitor/ContextDoc: the Go core
// (internal/swarm, docs/design-swarms-workspace.md) owns the record, the
// derivation (status/verdict) and the report join. This only reads it.
//
// Decoded LOSSILY (the contract-resilience doctrine every wire struct in
// this app follows): a field Go added after this shipped, or dropped,
// degrades that one value to a default rather than blanking the whole
// list/detail. Only `id`/`origin`/`status`/`verdict` style IDENTITY fields
// stay non-optional -- those are structural (internal/swarm's vocab consts),
// never individually omitted by the Go side, mirroring ContextDoc.Entry's
// id/kind/identity precedent.
enum SwarmsModel {
    // ReportTotals/WorkerCounts (internal/swarm/report.go) -- same Go type
    // for `swarm ls`'s per-row worker_counts and `swarm report`'s totals.
    // None of its fields carry `omitempty` Go-side (BuildReport always sets
    // them, even to zero), but every count still decodes tolerantly here:
    // an older/newer core dropping one count field must not blank the row.
    struct WorkerCounts: Decodable, Equatable {
        var by_state: [String: Int]? = nil
        var by_phase: [String: Int]? = nil
        var passed: Int? = nil
        var failed: Int? = nil
        var killed: Int? = nil
        var pending: Int? = nil
        var removed: Int? = nil
        var ungraded: Int? = nil
        var unverified: Int? = nil
        var cost_usd: Double? = nil
        var cost_label: String? = nil
        var turns: Int? = nil
        var in_tokens: Int64? = nil
        var out_tokens: Int64? = nil
        var duration_s: Int? = nil

        static let empty = WorkerCounts()
    }

    // One row of `swarm ls --json`'s {"swarms":[...]} (swarmListRow,
    // cmd/commandem/swarm.go). id/origin/status/verdict/created_at are
    // always emitted (no omitempty Go-side); everything else degrades.
    struct ListRow: Decodable, Identifiable, Equatable {
        let id: String
        var name: String? = nil
        let origin: String
        let status: String
        let verdict: String
        var worker_counts: WorkerCounts? = nil
        let created_at: String
        var ended_at: String? = nil
        var goal: String? = nil

        /// The displayed name: the swarm's own, else its id (ContextDoc's
        /// `name ?? id` convention, carried into SwarmListDoc).
        var displayName: String { let n = name ?? ""; return n.isEmpty ? id : n }

        var isTerminal: Bool {
            SwarmStatusVocab(rawValue: status).map { SwarmStatusVocab.terminal.contains($0) } ?? true
        }
    }

    private struct ListEnvelope: Decodable { let swarms: [ListRow] }

    /// Decodes `swarm ls --json`'s `{"swarms":[...]}` envelope. Returns nil
    /// only on a wholesale decode failure (a malformed envelope); an
    /// individual bad row inside is dropped via decodeLossyArray's twin in
    /// a future pass -- today Go never emits a malformed row, so a plain
    /// array decode is the honest floor.
    static func decodeList(_ data: Data) -> [ListRow]? {
        decodeJSON(ListEnvelope.self, from: data, context: "swarm ls")?.swarms
    }

    struct TemplateRef: Decodable, Equatable {
        var name: String? = nil
        var version: Int? = nil
        var revision: String? = nil
    }

    struct Caps: Decodable, Equatable {
        var max_turns: Int? = nil
        var max_budget_usd: Double? = nil
        var fanout: Int? = nil
    }

    struct SwarmEvent: Decodable, Equatable, Identifiable {
        var at: String? = nil
        let kind: String
        var worker: String? = nil
        var detail: String? = nil
        var actor: String? = nil
        var id: String { (at ?? "") + kind + (worker ?? "") }
    }

    // The worker's snapshotted result (internal/swarm's Outcome), present
    // only on the RAW roster (`.swarm.workers[].outcome`) -- `swarm show`/
    // `report` flatten these fields directly onto ReportWorker instead (see
    // below), which is why this nested shape and that flat one are two
    // separate Swift types mirroring the two separate Go ones.
    struct Outcome: Decodable, Equatable {
        var phase: String? = nil
        var reason: String? = nil
        var err: String? = nil
        var cost_usd: Double? = nil
        var turns: Int? = nil
        var duration_s: Int? = nil
        var in_tokens: Int64? = nil
        var out_tokens: Int64? = nil
        var graded: String? = nil
        var grade_detail: String? = nil
        var diff_stat: String? = nil
        var verify_fails: Int? = nil
        var vacuous_verify: Bool? = nil
        var finished_at: String? = nil
    }

    // One roster entry as the RAW record carries it (`.swarm.workers[]`,
    // swarm.Worker). Only id/project/surface/task/state/added_at are always
    // emitted Go-side; every routing/outcome field is `omitempty`.
    struct Worker: Decodable, Equatable, Identifiable {
        let id: String
        var project: String? = nil
        var surface: String? = nil
        var role: String? = nil
        var agent: String? = nil
        var model: String? = nil
        var effort: String? = nil
        var account: String? = nil
        var loadout: String? = nil
        var task: String? = nil
        var verify: String? = nil
        var state: String? = nil
        var run_id: String? = nil
        var branch: String? = nil
        var outcome: Outcome? = nil
        var added_at: String? = nil
    }

    // One roster entry as `swarm show`'s live_workers / `swarm report`'s
    // workers carry it (swarm.ReportWorker): Worker's own fields PLUS the
    // Outcome fields flattened onto the SAME object (Go embeds Outcome
    // anonymously), plus the three derived verdict flags.
    struct ReportWorker: Decodable, Equatable, Identifiable {
        let id: String
        var project: String? = nil
        var surface: String? = nil
        var role: String? = nil
        var agent: String? = nil
        var model: String? = nil
        var effort: String? = nil
        var account: String? = nil
        var loadout: String? = nil
        var task: String? = nil
        var verify: String? = nil
        var state: String? = nil
        var run_id: String? = nil
        var branch: String? = nil
        var added_at: String? = nil
        // Flattened Outcome.
        var phase: String? = nil
        var reason: String? = nil
        var err: String? = nil
        var cost_usd: Double? = nil
        var turns: Int? = nil
        var duration_s: Int? = nil
        var in_tokens: Int64? = nil
        var out_tokens: Int64? = nil
        var graded: String? = nil
        var grade_detail: String? = nil
        var diff_stat: String? = nil
        var verify_fails: Int? = nil
        var vacuous_verify: Bool? = nil
        var finished_at: String? = nil
        // Derived verdict flags (report.go's WorkerPassed / Ungraded / Unverified).
        var passed: Bool? = nil
        var ungraded: Bool? = nil
        var unverified: Bool? = nil
    }

    // `swarm show <ref> --json`'s {"swarm": {...Swarm, verdict, live_workers}}.
    struct Record: Decodable, Equatable {
        let id: String
        var name: String? = nil
        var origin: String? = nil
        var goal: String? = nil
        var template: TemplateRef? = nil
        var plan_revision: String? = nil
        var status: String? = nil
        var caps: Caps? = nil
        var verify: String? = nil
        var workers: [Worker]? = nil
        var stop_requested: String? = nil
        var synthesis: String? = nil
        var events: [SwarmEvent]? = nil
        var created_at: String? = nil
        var ended_at: String? = nil
        // Added by swarmShow alongside the embedded Swarm (cmd/commandem/swarm.go).
        var verdict: String? = nil
        var live_workers: [ReportWorker]? = nil

        var displayName: String { let n = name ?? ""; return n.isEmpty ? id : n }
    }

    private struct ShowEnvelope: Decodable { let swarm: Record }

    static func decodeShow(_ data: Data) -> Record? {
        decodeJSON(ShowEnvelope.self, from: data, context: "swarm show")?.swarm
    }

    // `swarm report <ref> --json`'s {"report": {...}} (swarm.Report).
    struct Report: Decodable, Equatable {
        let id: String
        var name: String? = nil
        var origin: String? = nil
        var template: TemplateRef? = nil
        var goal: String? = nil
        var status: String? = nil
        var verdict: String? = nil
        var created_at: String? = nil
        var ended_at: String? = nil
        var wall_time_s: Int? = nil
        var plan_revision: String? = nil
        var stop_requested: String? = nil
        var notes: [String]? = nil
        var totals: WorkerCounts? = nil
        var workers: [ReportWorker]? = nil
        var items: [String]? = nil
        var synthesis: String? = nil
        var events: [SwarmEvent]? = nil

        var displayName: String { let n = name ?? ""; return n.isEmpty ? id : n }
    }

    private struct ReportEnvelope: Decodable { let report: Report }

    static func decodeReport(_ data: Data) -> Report? {
        decodeJSON(ReportEnvelope.self, from: data, context: "swarm report")?.report
    }

    // MARK: fetch (thin CommandemExec wrappers; the views own the poll loop)

    static func fetchList(commandemPath: String?, all: Bool = true) async -> [ListRow]? {
        var args = ["swarm", "ls", "--json"]
        if all { args.append("--all") }
        let r = await CommandemExec.capture(commandemPath: commandemPath, args)
        guard r.ok else { return nil }
        return decodeList(Data(r.output.utf8))
    }

    static func fetchShow(commandemPath: String?, ref: String) async -> Record? {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["swarm", "show", ref, "--json"])
        guard r.ok else { return nil }
        return decodeShow(Data(r.output.utf8))
    }

    static func fetchReport(commandemPath: String?, ref: String) async -> Report? {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["swarm", "report", ref, "--json"])
        guard r.ok else { return nil }
        return decodeReport(Data(r.output.utf8))
    }

    // MARK: control argv (S14 -- the live page's control bar + per-worker
    // link runs). Pure, so a typo'd verb or a misordered flag is caught by
    // an argv-exact test instead of only discovered live (CommandemDispatch's
    // *Args precedent, CommandemDispatchArgsTests). Every mutating call
    // passes `--json` (the caller parses the result for a flash message or
    // a refresh) and, for the three that support it, `--yes` -- the SwiftUI
    // sheet or the single-worker-target case IS the confirmation, and a
    // subprocess spawned by the app has no stdin for the CLI's own
    // interactive y/N prompt to read. `stop`/`kill`/`remove` are promptless
    // CLI-side already (the kill-doctrine brake), so they carry no `--yes`.
    static func stopArgs(_ ref: String) -> [String] { ["swarm", "stop", ref, "--json"] }

    static func killArgs(_ ref: String, worker: String) -> [String] {
        ["swarm", "kill", ref, "--worker", worker, "--json"]
    }

    static func removeArgs(_ ref: String, worker: String) -> [String] {
        ["swarm", "remove", ref, "--worker", worker, "--json"]
    }

    /// worker nil/empty targets every live worker ("Steer all"); a worker id
    /// targets exactly one.
    static func steerArgs(_ ref: String, worker: String?, message: String) -> [String] {
        var a = ["swarm", "steer", ref]
        if let worker, !worker.isEmpty { a += ["--worker", worker] }
        a.append(message)
        a += ["--yes", "--json"]
        return a
    }

    /// worker nil/empty applies to every live worker PLUS the swarm's pending
    /// defaults (the control bar's "Budget…"); a worker id scopes to one.
    /// maxBudgetUSD/maxTurns are passed through as the TEXT FIELD'S OWN
    /// string (never re-serialized from a parsed Double/Int) so there is no
    /// locale/formatting round-trip to get wrong; omit a flag the caller
    /// left blank. At least one must be non-nil or the CLI prints its own
    /// usage error.
    static func budgetArgs(_ ref: String, worker: String?, maxBudgetUSD: String?, maxTurns: String?) -> [String] {
        var a = ["swarm", "budget", ref]
        if let worker, !worker.isEmpty { a += ["--worker", worker] }
        if let maxBudgetUSD, !maxBudgetUSD.isEmpty { a += ["--max-budget-usd", maxBudgetUSD] }
        if let maxTurns, !maxTurns.isEmpty { a += ["--max-turns", maxTurns] }
        a += ["--yes", "--json"]
        return a
    }

    static func addArgs(_ ref: String, project: String, task: String, verify: String?) -> [String] {
        var a = ["swarm", "add", ref, project, task]
        if let verify, !verify.isEmpty { a += ["--verify", verify] }
        a += ["--yes", "--json"]
        return a
    }

    /// Export: `swarm report --md` (never `--json` -- the Export control
    /// saves the paste-ready Markdown the CLI itself renders).
    static func reportMarkdownArgs(_ ref: String) -> [String] { ["swarm", "report", ref, "--md"] }

    /// The first line of a failed control's stderr/stdout, truncated for a
    /// toast -- the CLI's own refusal text, verbatim, never a Swift-authored
    /// restatement of why it refused (e.g. "above the caps this swarm was
    /// authorized with..."). Mirrors CommandemModel.runCaptured's own
    /// failure-line convention so a flash from either path reads the same.
    static func controlErrorSummary(_ result: CommandemExec.Result) -> String {
        String((result.combined.split(separator: "\n").first).map(String.init) ?? "failed")
    }
}
