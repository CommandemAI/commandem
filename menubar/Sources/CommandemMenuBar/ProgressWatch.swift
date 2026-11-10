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

#if DEBUG
    enum ResearchRefusal: Error { case activeWatcherOrSink, periodicPingsOutsideSample }

    // Serial research only: restore the process watcher state after one real
    // tick, without starting its loop or consulting periodic-ping preferences.
    @MainActor
    static func researchCompletionTick(commandemPath: String, known: Set<String>,
                                       cadenceMinutes: Int) async throws -> Set<String> {
        guard task == nil, sink == nil else { throw ResearchRefusal.activeWatcherOrSink }
        guard cadenceMinutes == 0 else { throw ResearchRefusal.periodicPingsOutsideSample }
        let previousSeen = seenInFlight
        let previousPing = lastPing
        seenInFlight = known
        defer { seenInFlight = previousSeen; lastPing = previousPing }
        await tick(commandemPath: commandemPath, model: nil, cadenceMinutes: cadenceMinutes)
        return seenInFlight
    }
#endif

    private static func tick(commandemPath: String?, model: CommandemModel?,
                             cadenceMinutes: Int? = nil) async {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["queue", "--json"])
        guard let runs = decodeRuns(r.output) else { return }
        let inFlight = runs.filter { $0.isInFlight }
        let inFlightIDs = Set(inFlight.map { $0.run_id })

        // Completions: a run previously in flight is no longer in flight (either
        // moved terminal in the queue, or pruned out of it entirely).
        //
        // Gated (docs/design-notification-center.md, deferred Phase 4 item 4):
        // this used to fire for EVERY run leaving in-flight, success/fail/kill
        // undistinguished in the title -- the owner's reported "~500
        // notifications for something being killed" included this path.
        // NotificationClassification mirrors the Go inbox classification
        // (internal/notifications): a killed run never notifies, a failed
        // conduct/orchestrate fan-out SUBTASK doesn't either (reviewed via its
        // batch's own receipt), everything else (done, or a failed single
        // command) does. A run pruned from the queue before we could read its
        // terminal phase is left UNCLASSIFIED and silently skipped rather than
        // guessed -- the same "don't fabricate" posture item 4 asks for.
        for id in seenInFlight.subtracting(inFlightIDs) {
            guard let run = runs.first(where: { $0.run_id == id }) else { continue }
            guard NotificationClassification.shouldNotifyRunCompletion(
                phase: run.phase, kind: run.kind) else { continue }
            let note = finishedNotification(for: run)
            await emit(note.body, title: note.title, project: run.project, model: model,
                       destination: note.destination, reference: note.reference)
        }
        seenInFlight = inFlightIDs

        // Periodic status ping (cadence in minutes; 0 = off).
        let cadenceMin = cadenceMinutes
            ?? (UserDefaults.standard.object(forKey: AutoContinuePrefs.progressCadenceKey) as? Int ?? 30)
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

    /// The run-finished notification, including WHERE a click goes. The run id
    /// rides in `reference` so the click can open Run Reports filtered to this
    /// run (NotificationDestination.finishedRunRoute is the single seam unit 7
    /// repoints at the Debrief page). Pure, so the payload is unit-tested.
    static func finishedNotification(for run: AgentRunJSON)
        -> (title: String, body: String, destination: String, reference: String) {
        ("Agent run finished",
         "\(run.project) agent run finished (\(run.phase))",
         NotificationDestination.run,
         run.run_id)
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
                             model: CommandemModel?, destination: String? = nil,
                             reference: String? = nil) async {
        if let sink { sink(msg); return }
        await MainActor.run { model?.flash(msg) }
        NotificationManager.shared.post(kind: .run, title: title, body: msg,
                                        destination: destination, reference: reference,
                                        project: project)
    }
}

// QueueEnvelope matches `commandem queue --json` ({"runs":[...],"schema_version":N}).
struct QueueEnvelope: Decodable {
    let runs: [AgentRunJSON]
}
