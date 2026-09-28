import Foundation

// ProgressWatch is the APP-WIDE progress watcher (roadmap phase 322). It is the
// durable fix for "updates die with the monitor process": it runs independent
// of any pane (started once from the @main App), so it reports on in-flight
// fleet runs even when no window/tab is open.
//
// Two jobs, both from a single `commandem queue --json` poll:
//   1. COMPLETION follow-up -- when a run we saw in flight leaves the in-flight
//      set, fire a notification + flash ("auto-followup when the thing
//      finishes", the owner's original ask). Always on.
//   2. PERIODIC status ping -- on the AutoContinuePrefs cadence (default 30 min;
//      0 = completion-only), a FREE status line (project/phase/tokens read
//      straight from the queue JSON, no model call). progressDetail=summary is
//      the cost-first future path (routes to the cheapest model, never the
//      run's own) -- not wired yet; status-only ships.
//
// Off-main by construction (a detached background Task; the freeze doctrine):
// the poll + parse never touch main, and only the flash/notify hop to MainActor.
// The cadence pref is read from UserDefaults (NOT @AppStorage) so this adds no
// defaults-wide render subscription.
enum ProgressWatch {
    private static var task: Task<Void, Never>?
    private static var lastPing = Date.distantPast
    private static var seenInFlight: Set<String> = []
    // Test seam: capture emitted messages instead of flashing/notifying.
    static var sink: ((String) -> Void)?

    static func start(model: CommandemModel) {
        guard task == nil else { return }
        task = Task.detached(priority: .background) {
            while !Task.isCancelled {
                await tick(commandemPath: model.commandemPath, model: model)
                let live = !seenInFlight.isEmpty
                try? await Task.sleep(nanoseconds: live ? 30_000_000_000 : 60_000_000_000)
            }
        }
    }

    static func stop() {
        task?.cancel()
        task = nil
    }

    private static func tick(commandemPath: String?, model: CommandemModel?) async {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["queue", "--json"])
        guard let runs = decodeRuns(r.output) else { return }
        let inFlight = runs.filter { $0.isInFlight }
        let inFlightIDs = Set(inFlight.map { $0.run_id })

        // Completions: a run previously in flight is no longer in flight (either
        // moved terminal in the queue, or pruned out of it entirely).
        for id in seenInFlight.subtracting(inFlightIDs) {
            let run = runs.first(where: { $0.run_id == id })
            let label = run.map { "\($0.project) agent run finished (\($0.phase))" }
                ?? "an agent run finished"
            await emit(label, title: "Agent run finished", project: run?.project, model: model)
        }
        seenInFlight = inFlightIDs

        // Periodic status ping (cadence in minutes; 0 = off).
        let cadenceMin = UserDefaults.standard.object(forKey: AutoContinuePrefs.progressCadenceKey) as? Int ?? 30
        if cadenceMin > 0, !inFlight.isEmpty,
           Date().timeIntervalSince(lastPing) >= Double(cadenceMin) * 60 {
            lastPing = Date()
            // Speak as the fleet agent (Em by default): the orchestration layer
            // reporting on its in-flight runs. The body carries the per-run
            // facts (project/phase/tokens); engine attribution is unchanged.
            await emit(statusLine(inFlight), title: AgentIdentityPrefs.name,
                       project: nil, model: model)
        }
    }

    // statusLine is the FREE ping: project/phase/tokens from the queue JSON.
    static func statusLine(_ inFlight: [AgentRunJSON]) -> String {
        let head = inFlight.prefix(3).map { r -> String in
            let tok = (r.out_tokens ?? 0) > 0 ? " \(r.out_tokens!)tok" : ""
            return "\(r.project) [\(r.phase)]\(tok)"
        }.joined(separator: ", ")
        let more = inFlight.count > 3 ? " +\(inFlight.count - 3) more" : ""
        return "\(inFlight.count) fleet run(s) in flight: \(head)\(more)"
    }

    // decodeRuns tolerates BOTH the current envelope ({"runs":[...]}) and a bare
    // array, so a queue --json shape drift can't blind the watcher.
    static func decodeRuns(_ s: String) -> [AgentRunJSON]? {
        guard let d = s.data(using: .utf8) else { return nil }
        if let env = try? JSONDecoder().decode(QueueEnvelope.self, from: d) {
            return env.runs
        }
        return try? JSONDecoder().decode([AgentRunJSON].self, from: d)
    }

    private static func emit(_ msg: String, title: String, project: String?,
                             model: CommandemModel?) async {
        if let sink { sink(msg); return }
        await MainActor.run { model?.flash(msg) }
        NotificationManager.shared.post(kind: .run, title: title, body: msg,
                                        project: project)
    }
}

// QueueEnvelope matches `commandem queue --json` ({"runs":[...],"schema_version":N}).
struct QueueEnvelope: Decodable {
    let runs: [AgentRunJSON]
}
