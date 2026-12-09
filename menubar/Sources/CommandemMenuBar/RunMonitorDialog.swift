import SwiftUI

// RunMonitorView is the live agent-run monitor: the companion to launching a
// cross-project broadcast. It polls `commandem queue --json` and shows in-flight
// orchestrate/autopilot/runner runs (project, phase, what they're doing now,
// tokens), with a per-run kill and a stop-all. Pure transport: the Go core owns
// the run state; this renders it and reports a kill.
struct RunMonitorView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    @Environment(\.dismiss) private var dismiss

    @State private var runs: [AgentRunJSON] = []
    @State private var loadedOnce = false
    // Phase 382: the run-observability timeline (receipt-joined lanes),
    // rendered as ONE document per the render doctrine. Reloaded only when
    // the runs list CHANGES (finished runs churn slowly; no per-tick spawn).
    @State private var timelineDoc: AttributedString = AttributedString()
    @State private var timelineHidden = 0
    @State private var replayRunID: String?

    private var inFlight: [AgentRunJSON] { runs.filter { $0.isInFlight } }
    private var pending: [AgentRunJSON] { runs.filter { $0.isPending } }
    private var finishedCount: Int { runs.filter { $0.isTerminal }.count }

    var body: some View {
        let _ = RenderWatch.tick("RunMonitorView", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Label("Agent Work", systemImage: "gauge.with.dots.needle.67percent")
                    .font(.title2).bold()
                if !inFlight.isEmpty {
                    Text("\(inFlight.count) running")
                        .font(.caption).padding(.horizontal, Space.sm).padding(.vertical, 2)
                        .background(Capsule().fill(StatusPalette.info.opacity(0.18)))
                }
                Spacer()
                if !inFlight.isEmpty {
                    Button(RunBrake.stopAllTitle, role: .destructive) { Task { await killAll() } }
                }
                Button { Task { await load() } } label: { Image(systemName: "arrow.clockwise") }
                Button("Close") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            Text("Live view of unattended agent runs (auto-refreshes). Kill halts a run between turns.")
                .font(.caption).foregroundStyle(.secondary).padding(.horizontal)
            Divider().padding(.top, Space.sm)

            if !loadedOnce {
                HStack { Spacer(); ProgressView().controlSize(.small); Spacer() }.padding()
            } else if inFlight.isEmpty && pending.isEmpty {
                ScrollView {
                    VStack(alignment: .leading, spacing: 10) {
                        HStack {
                            Spacer()
                            VStack(spacing: 6) {
                                Image(systemName: "moon.zzz").font(.title).foregroundStyle(.secondary)
                                Text("No agents running.").foregroundStyle(.secondary)
                            }
                            Spacer()
                        }
                        .padding(.top, Space.lg)
                        timelineSection
                    }
                    .padding()
                }
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 10) {
                        if !inFlight.isEmpty {
                            sectionHeader("In flight")
                            ForEach(inFlight) { r in
                                AgentRunRow(run: r, live: true,
                                            onKill: { Task { await kill(r) } },
                                            onReplay: { replayRunID = r.run_id })
                                    .equatable()
                            }
                        }
                        if !pending.isEmpty {
                            sectionHeader("Queued / awaiting approval")
                            ForEach(pending) { r in
                                AgentRunRow(run: r, live: false,
                                            onKill: { Task { await kill(r) } },
                                            onReplay: { replayRunID = r.run_id })
                                    .equatable()
                            }
                        }
                        timelineSection
                    }
                    .padding()
                }
            }
        }
        .frame(minWidth: 600, idealWidth: 720, minHeight: 420, idealHeight: 520)
        .sheet(isPresented: Binding(get: { replayRunID != nil }, set: { if !$0 { replayRunID = nil } })) {
            if let replayRunID { ReplayView(model: model, runID: replayRunID) }
        }
        .task {
            // Poll every 2s; assign only on change so an unchanged tick is a
            // no-op (the render-storm lesson: don't invalidate on every poll).
            while !Task.isCancelled {
                await load()
                try? await Task.sleep(nanoseconds: 2_000_000_000)
            }
        }
    }

    private func sectionHeader(_ s: String) -> some View {
        Text(s).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
    }

    // The phase-382 timeline: receipt-joined lanes as ONE document. Empty
    // when the queue has no runs at all (nothing to time-line).
    @ViewBuilder private var timelineSection: some View {
        if timelineDoc.characters.count > 0 {
            sectionHeader("Timeline (turns · cost · verify · branch grade)")
            Text(timelineDoc)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(10)
                .themedSurface(.inset, fallback: Color.secondary.opacity(0.05),
                               in: RoundedRectangle(cornerRadius: Radius.md))
        }
    }

    private func loadTimeline() async {
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                            ["queue", "--timeline", "--json"])
        let data = Data(r.output.utf8)
        guard let rows = RunTimelineDoc.decode(data) else { return }
        let built = RunTimelineDoc.docText(rows, bus: RunTimelineDoc.decodeBus(data))
        if built.text != timelineDoc {
            timelineDoc = built.text
            timelineHidden = built.hidden
        }
    }

    // MARK: data

    private func load() async {
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, ["queue", "--json"])
        // `queue --json` is an OBJECT envelope ({"runs":[...]}) since 18b8049a;
        // decodeRuns tolerates the envelope AND a bare array. Decoding the array
        // directly (as this did) went silently empty after the refactor.
        guard let decoded = ProgressWatch.decodeRuns(r.output) else {
            loadedOnce = true
            return
        }
        let changed = decoded != runs
        if changed { runs = decoded }
        if changed || !loadedOnce { await loadTimeline() }
        loadedOnce = true
    }

    private func kill(_ r: AgentRunJSON) async {
        _ = await CommandemExec.capture(commandemPath: model.commandemPath, ["kill", "--run", r.run_id])
        model.flash("Killed \(r.project) run")
        await load()
    }

    private func killAll() async {
        _ = await RunBrake.stopAll(model: model)
        model.flash("Stopped all work (halt between turns)")
        await load()
    }
}

// AgentRunRow renders ONE run behind an explicit Equatable boundary (the
// ChatMessageRow pattern, d278211): the 2s poll re-assigns `runs` whenever
// ANY run's live line / tokens move, which re-evaluates the list -- but a
// row whose (run, live) didn't change compares equal and its body is
// skipped. onKill is excluded from == (closures defeat SwiftUI's automatic
// diffing) and captures the run's stable run_id, so a skipped row can never
// fire a stale action.
struct AgentRunRow: View, Equatable {
    @Environment(\.renderContext) private var renderContext
    let run: AgentRunJSON
    let live: Bool
    let onKill: () -> Void
    var onReplay: (() -> Void)? = nil

    // Test-only body-eval probe (PaneRowBoundaryTests): nil in production,
    // one static nil-check per body eval (same cost class as RenderWatch).
    static var bodyEvalProbe: ((AgentRunJSON) -> Void)?

    static func == (l: AgentRunRow, r: AgentRunRow) -> Bool {
        l.run == r.run && l.live == r.live
    }

    var body: some View {
        let _ = RenderWatch.tick("AgentRunRow", context: renderContext)
        let _ = Self.bodyEvalProbe?(run)
        let r = run
        return VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: Space.sm) {
                Circle().fill(live ? StatusPalette.info : StatusPalette.warn)
                    .frame(width: 7, height: 7)
                Text(r.project).font(Typography.projectName)
                Text(r.phase).font(.caption).foregroundStyle(.secondary)
                Spacer()
                if let account = r.account, !account.isEmpty {
                    Text("account=\(account)").font(.caption2).foregroundStyle(.secondary)
                }
                if let m = r.model, !m.isEmpty { Text(m).font(.caption2).foregroundStyle(.secondary) }
                if let t = r.out_tokens, t > 0 { Text("\(t) tok").font(.caption2).foregroundStyle(.secondary) }
                Button("Kill", role: .destructive) { onKill() }
                    .controlSize(.small)
                if let onReplay {
                    Button(ProductWorkspace.replay.title) { onReplay() }.controlSize(.small)
                }
            }
            Text(r.task).font(.caption).foregroundStyle(.secondary)
                .lineLimit(1).truncationMode(.tail)
            if let from = r.failover_from, !from.isEmpty, let account = r.account {
                Label("Quota failover: \(from) → \(account)", systemImage: "arrow.triangle.2.circlepath")
                    .font(.caption2).foregroundStyle(StatusPalette.warn)
            } else if r.reason == "quota_exhausted" {
                Label(r.quotaResetLabel, systemImage: "gauge.with.dots.needle.67percent")
                    .font(.caption2).foregroundStyle(StatusPalette.bad)
            }
            if live, let l = r.live, !l.isEmpty {
                Text(l).font(.system(.caption2, design: .monospaced)).foregroundStyle(StatusPalette.info)
                    .lineLimit(1).truncationMode(.tail)
            }
        }
        .padding(10)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.05),
                       in: RoundedRectangle(cornerRadius: Radius.md))
    }
}

// Matches an element of `commandem queue --json` (a bare array of enriched runs).
struct AgentRunJSON: Decodable, Identifiable, Equatable {
    let run_id: String
    let project: String
    let task: String
    let phase: String
    let model: String?
    /// Engine id (`queue --json` `agent`: claude, codex, gemini...); nil on an older CLI.
    var agent: String? = nil
    var account: String? = nil
    var fallback_account: String? = nil
    var failover_from: String? = nil
    var quota_reset_at: String? = nil
    var reason: String? = nil
    let out_tokens: Int?
    let started_at: String?
    let live: String?
    // `kind` tags where the run came from ("conduct"/"orchestrate" for a
    // cross-project fleet worker; "" or absent for enqueue/ask/autopilot --
    // internal/agents.AgentRun's additive `kind` field, already on the wire
    // since it's embedded verbatim into `queue --json`). ProgressWatch reads
    // this to gate its "run finished" follow-up the same way
    // `commandem inbox --json`'s notify field does for failed runs
    // (NotificationClassification.classifyFailedRun mirrors
    // internal/notifications.ClassifyFailedRun).
    var kind: String? = nil
    /// Execution surface the run lives on (`queue --json` `node`): nil = this Mac or not reported.
    var node: String? = nil
    /// Id of the signal this run was staged to fix (`origin_signal`), when Go linked one.
    var origin_signal: String? = nil
    /// Worktree branch of an isolated run (`worktree_branch`); a squadron member is matched by it.
    var worktree_branch: String? = nil

    var id: String { run_id }
    var quotaResetLabel: String {
        guard let reset = quota_reset_at, !reset.isEmpty else { return "Account quota exhausted; reset time unavailable" }
        return "Account quota exhausted; resets \(reset)"
    }
    var isInFlight: Bool { phase == "planning" || phase == "executing" || phase == "waiting_quota" }
    var isPending: Bool {
        phase == "queued" || phase == "awaiting_approval" || phase == "awaiting-approval" ||
            phase == AgentPhase.awaitingContextReview.rawValue
    }
    var isTerminal: Bool { phase == "done" || phase == "failed" || phase == "killed" }

    // startedDate guards started_at against Go's zero time.Time (a queued
    // run that hasn't started yet carries the literal placeholder, not an
    // absent field -- `omitempty` does not suppress a zero struct). See
    // GoTime's doc comment in ISODateCache.swift and
    // CommandemAgentRuns.Run.startedDate (the same guard, applied to the
    // other decode of the same `queue --json` field).
    var startedDate: Date? { ISODateCache.parseGoTime(started_at) }
}
