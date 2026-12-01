import SwiftUI

// AgentsView is the cross-project agent runtime surface (#3 of the
// "main goal" punch-list): one place to see every queued / in-flight
// / awaiting-approval / terminal AgentRun across all projects and
// act on them without dropping to `commandem queue` / `commandem approve
// --all` / `commandem kill --all` in the terminal. The Go CLI owns
// state; this is a pure renderer + action dispatcher.
//
// Polls `commandem queue --json` every 3s while the sheet is open
// (cheap; reads agents.json), so completed runs appear and approved
// ones transition without manual refresh.
struct AgentsView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    @Environment(\.dismiss) private var dismiss
    /// Non-nil when mounted as a main-window super-pane (WorkPane.agents): the
    /// chrome owns the title and the close button.
    var paneHost: WorkPaneHost? = nil
    private var inPane: Bool { paneHost != nil }
    @State private var queue = CommandemAgentRuns.ListState()
    private var runs: [CommandemAgentRuns.Run] { queue.runs }
    @State private var loading = true
    @State private var working = false   // a bulk action (approve --all / kill) is in flight
    @State private var lastError: String?

    private var awaiting: [CommandemAgentRuns.Run] {
        runs.filter { $0.isAwaitingApproval }
    }
    private var contextReview: [CommandemAgentRuns.Run] {
        runs.filter { $0.isAwaitingContextReview }
    }
    private var live: [CommandemAgentRuns.Run] {
        runs.filter { $0.isInFlight }
    }
    private var queued: [CommandemAgentRuns.Run] {
        runs.filter { AgentPhase(rawValue: $0.phase) == .queued }
    }
    private var terminal: [CommandemAgentRuns.Run] {
        runs.filter { $0.isTerminal }
    }

    var body: some View {
        let _ = RenderWatch.tick("AgentsView", context: renderContext)
        VStack(alignment: .leading, spacing: Space.md) {
            HStack {
                if !inPane {
                    Image(systemName: "brain").font(.title2)
                    Text("Agent runs").font(.title2).bold()
                }
                Spacer()
                if loading || working {
                    ProgressView().controlSize(.small)
                }
                Button {
                    Task { await refresh() }
                } label: { Image(systemName: "arrow.clockwise") }
                .buttonStyle(.borderless).help("Refresh")
                .accessibilityLabel("Refresh agent runs")
                .keyboardShortcut("r", modifiers: .command)
                if !inPane {
                    Button("Close") { dismiss() }
                        .keyboardShortcut(.cancelAction)
                }
            }

            // Summary row: counts per phase so the user has a one-line read.
            HStack(spacing: 14) {
                summaryChip("Awaiting", awaiting.count, .orange)
                summaryChip("Context review", contextReview.count, .orange)
                summaryChip("Live", live.count, .blue)
                summaryChip("Queued", queued.count, .secondary)
                summaryChip("Terminal", terminal.count, .secondary)
            }
            .font(.caption)

            // Pipeline visualization: at-a-glance flow from queued to done.
            pipelineView

            // Bulk action bar.
            HStack {
                Button {
                    Task { await approveAll() }
                } label: {
                    Label("Approve all awaiting", systemImage: "checkmark.circle")
                }
                .disabled(awaiting.isEmpty || working)
                Button(role: .destructive) {
                    Task { await runVerb(RunBrake.stopAllArguments, "Stopping all runs") }
                } label: {
                    Label(RunBrake.stopAllTitle, systemImage: "stop.fill")
                }
                .disabled(working)
                Button {
                    Task { await runVerb(RunBrake.allowAgainArguments, "Runs are allowed again") }
                } label: {
                    Label(RunBrake.allowAgainTitle, systemImage: "arrow.uturn.left")
                }
                .disabled(working)
                .help(RunBrake.allowAgainHelp)
                Spacer()
            }

            if let err = lastError {
                Text(err).font(.caption).foregroundStyle(.red)
            }
            if let err = queue.error {
                Text(err).font(.caption).foregroundStyle(.red)
            }

            // Live runs feed.
            if runs.isEmpty && !loading {
                ContentUnavailableCompat(
                    title: queue.error == nil ? "No agent runs" : "Agent runs unavailable",
                    systemImage: "tray",
                    description: queue.error ?? "Enqueue work with `commandem enqueue <project> \"<task>\"` to populate this view.")
                    .frame(maxHeight: .infinity)
            } else {
                List {
                    section("Awaiting your approval", awaiting)
                    section("Awaiting context decision", contextReview)
                    section("In flight", live)
                    section("Queued", queued)
                    section("Recent (terminal)", terminal)
                }
                .frame(minHeight: 320)
            }
        }
        .padding(18)
        .frame(minWidth: inPane ? nil : 760, idealWidth: inPane ? nil : 760,
               maxWidth: inPane ? .infinity : nil,
               minHeight: inPane ? nil : 560, idealHeight: inPane ? nil : 560,
               maxHeight: inPane ? .infinity : nil)
        .task {
            await refresh()
            // Poll every 10s while the sheet is open. refresh() shells
            // `commandem queue --json` (a subprocess, not just an
            // agents.json read), so 3s was ~200 spawns per 10 min the
            // sheet sat open; 10s is plenty for a run-status view.
            // Cancels when the .task is torn down on sheet dismiss.
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 10_000_000_000)
                if Task.isCancelled { break }
                await refresh()
            }
        }
    }

    @ViewBuilder
    private func summaryChip(_ title: String, _ n: Int, _ color: Color) -> some View {
        HStack(spacing: Space.xs) {
            Circle().fill(color).frame(width: 6, height: 6)
                .accessibilityHidden(true)
            Text("\(title): \(n)")
        }
        .accessibilityElement(children: .combine)
        .accessibilityLabel("\(title): \(n)")
    }

    @ViewBuilder
    private func section(_ title: String,
                         _ items: [CommandemAgentRuns.Run]) -> some View {
        if !items.isEmpty {
            Section(title) {
                ForEach(items) { r in
                    runRow(r)
                }
            }
        }
    }

    @ViewBuilder
    private func runRow(_ r: CommandemAgentRuns.Run) -> some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack(spacing: 6) {
                Text(r.project).font(.callout).bold()
                Text("·").foregroundStyle(.secondary)
                Text(r.phase).font(.caption.monospaced())
                    .padding(.horizontal, 6).padding(.vertical, 1)
                    .background(phaseColor(r.phase).opacity(0.18),
                                in: Capsule())
                    .foregroundStyle(phaseColor(r.phase))
                if let m = r.mode, !m.isEmpty {
                    Text("mode=\(m)").font(.caption2)
                        .foregroundStyle(.secondary)
                }
                if let account = r.account, !account.isEmpty {
                    Text("profile=\(account)").font(.caption2)
                        .foregroundStyle(.secondary)
                }
                if r.unattended == true {
                    Image(systemName: "bolt").font(.caption2)
                        .foregroundStyle(.secondary)
                        .help("Started by the runner (unattended).")
                        .accessibilityLabel("Unattended run")
                }
                Spacer()
                if r.isAwaitingApproval {
                    Button("Approve") {
                        Task { await approve(r) }
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)
                    .disabled(working || model.isApprovingAgentRun(
                        runID: r.runID, project: r.project))
                }
                if r.isAwaitingContextReview {
                    Button("Task only") {
                        Task { await runVerb(["approve", "--run", r.runID, "--context", "task_only"],
                                             "Continuing (r.project) without provider-session context") }
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .disabled(working)
                    Button("Transfer reviewed") {
                        Task { await runVerb(["approve", "--run", r.runID, "--context", "reviewed_matrix"],
                                             "Transferring reviewed context for (r.project)") }
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)
                    .disabled(working)
                    Button("Cancel", role: .destructive) {
                        Task { await runVerb(["approve", "--run", r.runID, "--context", "cancel"],
                                             "Cancelled (r.project) context continuation") }
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .disabled(working)
                }
                if r.isInFlight {
                    Button("Kill") {
                        Task { await runVerb(["kill", "--run", r.runID],
                            "Killed \(r.project) (\(r.runID.prefix(8)))") }
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .disabled(working)
                    .foregroundStyle(.red)
                }
            }
            Text(r.task).font(.callout).lineLimit(2).truncationMode(.tail)
                .foregroundStyle(.secondary)
            // Live output: for an in-flight run, the latest transcript turn so
            // you can see it working (refreshes on the 10s poll), not just its
            // phase. A pulsing dot marks that it's actively moving.
            if r.isInFlight, let live = r.live, !live.isEmpty {
                HStack(spacing: 5) {
                    Image(systemName: "waveform")
                        .font(.caption2).foregroundStyle(.green)
                        .accessibilityHidden(true)
                    Text(live)
                        .font(.system(.caption2, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .lineLimit(1).truncationMode(.middle)
                }
            }
            if let ts = r.enqueuedAt, !ts.isEmpty {
                Text(ts).font(.caption2).foregroundStyle(.tertiary)
            }
            if let err = r.err, !err.isEmpty {
                Text(err).font(.caption).foregroundStyle(.red)
                    .lineLimit(2).truncationMode(.tail)
            }
            if r.isAwaitingApproval, let plan = r.plan, !plan.isEmpty {
                DisclosureGroup("Plan preview") {
                    Text(String(DisplaySlice.head(plan, cap: DisplaySlice.rowCap).shown)
                         + (plan.count > DisplaySlice.rowCap ? "\n… (full plan in the run receipt)" : ""))  // audit #16
                        .font(.system(.caption2, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(6)
                }
                .font(.caption)
            }
        }
        .padding(.vertical, Space.xs)
    }

    private func phaseColor(_ phase: String) -> Color {
        agentPhaseColor(phase)
    }

    // Pipeline stages for the flow visualization.
    private var pipelineStages: [(label: String, count: Int, color: Color)] {
        Self.pipelineStages(for: runs)
    }

    static func pipelineStages(for runs: [CommandemAgentRuns.Run]) -> [(label: String, count: Int, color: Color)] {
        let queued = runs.filter { AgentPhase(rawValue: $0.phase) == .queued }
        let planning = runs.filter { AgentPhase(rawValue: $0.phase) == .planning }
        let awaitingApproval = runs.filter {
            AgentPhase.matches($0.phase, AgentPhase.needsApproval)
        }
        let awaitingContext = runs.filter {
            AgentPhase.matches($0.phase, AgentPhase.needsContextReview)
        }
        let executing = runs.filter {
            AgentPhase.matches($0.phase, [.executing, .waitingQuota, .running])
        }
        // This bucket includes failed and killed runs, not only success.
        let finished = runs.filter {
            AgentPhase.matches($0.phase, AgentPhase.terminal)
        }
        return [
            ("Queued", queued.count, agentPhaseColor("queued")),
            ("Planning", planning.count, agentPhaseColor("planning")),
            ("Awaiting", awaitingApproval.count + awaitingContext.count, agentPhaseColor("awaiting-approval")),
            ("Executing", executing.count, agentPhaseColor("executing")),
            ("Finished", finished.count, agentPhaseColor("done")),
        ]
    }

    @ViewBuilder
    private var pipelineView: some View {
        HStack(spacing: 0) {
            ForEach(Array(pipelineStages.enumerated()), id: \.offset) { idx, stage in
                if idx > 0 {
                    Image(systemName: "arrow.right")
                        .font(.caption2)
                        .foregroundStyle(.tertiary)
                        .padding(.horizontal, Space.xs)
                        .accessibilityHidden(true)
                }
                HStack(spacing: Space.xs) {
                    Circle()
                        .fill(stage.color)
                        .frame(width: 7, height: 7)
                        .accessibilityHidden(true)
                    Text(stage.label)
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                    Text("(\(stage.count))")
                        .font(.caption2.monospacedDigit())
                        .foregroundStyle(stage.count > 0 ? stage.color : .secondary)
                }
                .padding(.horizontal, 6).padding(.vertical, Space.xs)
                .background(stage.count > 0 ? stage.color.opacity(0.08) : Color.clear,
                            in: RoundedRectangle(cornerRadius: Radius.sm))
                .accessibilityElement(children: .combine)
                .accessibilityLabel("\(stage.label): \(stage.count)")
            }
        }
        .padding(.vertical, 2)
    }

    private func refresh() async {
        // Spinner only while the list is genuinely empty (first load): the
        // 10s poll used to flip loading true->false every tick, which alone
        // invalidated the sheet twice per poll even with unchanged data.
        if runs.isEmpty { loading = true }
        let fetched = await CommandemAgentRuns.list(commandemPath: model.commandemPath)
        // Change-detected assign: an unchanged tick is a render no-op.
        queue.apply(fetched)
        if loading { loading = false }
    }

    // runVerb shells a commandem verb (approve / kill ...) and toasts
    // the outcome. Refreshes the list immediately so the UI reflects
    // the new state without waiting for the next poll tick.
    private func runVerb(_ args: [String], _ successMsg: String) async {
        working = true
        lastError = nil
        defer { working = false }
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, args)
        if !r.ok {
            lastError = "commandem \(args.joined(separator: " ")) failed: \(r.combined)"
            return
        }
        model.flash(successMsg)
        await refresh()
    }

    private func approve(_ run: CommandemAgentRuns.Run) async {
        working = true
        lastError = nil
        defer { working = false }
        let result = await model.approveAgentRun(runID: run.runID, project: run.project)
        if !result.accepted { lastError = result.output }
        await refresh()
    }

    private func approveAll() async {
        working = true
        lastError = nil
        defer { working = false }
        for run in awaiting {
            let result = await model.approveAgentRun(runID: run.runID, project: run.project)
            if !result.accepted {
                lastError = result.output
                break
            }
        }
        await refresh()
    }
}
