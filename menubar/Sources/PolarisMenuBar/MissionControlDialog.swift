import SwiftUI

// MissionControlView is the command-center HOME: an immersive, actionable pane
// that composes a command inlet (broadcast a goal or a shell command across
// projects), a conductor stage (live worker rows while a fleet is in flight),
// and a news-feed of actionable cards (attention alerts with inline dispatch,
// pending tool approvals, agent branches awaiting review, cross-project git
// chips). Still pure transport: the Go core owns decomposition, fan-out,
// guardrails, and attention policy; this view shells `polaris
// conduct/exec/queue/approvals/repos/kill` and renders the results.
//
// Storm-safety (the RenderWatch lesson): polling assigns @State ONLY when the
// decoded payload actually differs, there is no shared hovered-row state, and
// no .animation(value:) is tied to cross-row state.
//
// Invalidation boundaries (the ChatMessageRow pattern, d278211): the stage
// and feed rows are Equatable child structs, NOT methods on this pane. The
// pane holds frequently-changing state (the inlet TextField, the 3s poll,
// dispatch progress), so a keystroke in the inlet -- or one run's `live`
// line moving -- used to re-run EVERY row's body. The `==` on each row
// compares its value data only; action closures are excluded BY DESIGN
// (closures defeat SwiftUI's automatic diffing) and read live state at tap
// time, so a skipped row can never fire a stale action.
struct MissionControlView: View {
    @ObservedObject var model: PolarisModel
    // Persistent-OVERLAY contract (not a sheet): `active` gates the 3s poll so a
    // hidden-but-mounted pane doesn't spawn subprocesses forever (it stays in the
    // tree so it shows instantly and keeps its last-known data; the poll resumes
    // the moment it's shown). `onClose` dismisses -- an overlay has no
    // Environment dismiss.
    let active: Bool
    let onClose: () -> Void

    // MARK: command inlet state

    enum InletMode: String, CaseIterable, Identifiable {
        case goal = "Goal", command = "Command"
        var id: String { rawValue }
    }
    enum InletScope: String, CaseIterable, Identifiable {
        case all = "All", group = "Group", project = "Project"
        var id: String { rawValue }
    }

    @State private var mode: InletMode = .goal
    @State private var scope: InletScope = .all
    @State private var scopeGroup = ""
    @State private var scopeProject = ""
    @State private var inletText = ""
    @State private var inletBusy = false
    @State private var inletError = ""

    // Goal mode: the conductor's dry-run plan, then the confirmed dispatch.
    @State private var plan: [ConductPlanItem] = []
    @State private var confirmDispatch = false
    @State private var dispatching = false

    // Command mode: aggregated per-project exec output.
    @State private var execResults: [ExecResult] = []
    @State private var execSummary = ""
    @State private var execExpanded = true

    // MARK: stage + feed state

    @State private var runs: [AgentRunJSON] = []
    @State private var receipts: [AgentReceipt] = []
    @State private var approvals: [ApprovalEntryJSON] = []
    @State private var git: ReposSummary? = nil
    @State private var briefing = ""
    @State private var loaded = false

    // Fixture mode (the snapshot harness): pre-seeded state, no polling.
    private let isFixture: Bool

    init(model: PolarisModel, active: Bool = true, onClose: @escaping () -> Void = {},
         fixture: MissionControlFixture? = nil) {
        _model = ObservedObject(wrappedValue: model)
        self.active = active
        self.onClose = onClose
        isFixture = fixture != nil
        if let f = fixture {
            _inletText = State(initialValue: f.goal)
            _plan = State(initialValue: f.plan)
            _runs = State(initialValue: f.runs)
            _receipts = State(initialValue: f.receipts)
            _approvals = State(initialValue: f.approvals)
            _git = State(initialValue: f.git)
            _loaded = State(initialValue: true)
        }
    }

    private var running: [AgentRunJSON] { runs.filter { $0.isInFlight } }
    private var queued: [AgentRunJSON] { runs.filter { $0.isPending } }
    private var stageVisible: Bool { dispatching || !running.isEmpty || !queued.isEmpty }

    // Latest receipt per (project, branch) -- the branches a broadcast left
    // behind, same dedup the Review & Merge cockpit applies.
    private var reviewRows: [AgentReceipt] {
        var seen = Set<String>()
        var out: [AgentReceipt] = []
        for r in receipts.reversed() {
            guard let b = r.branch, !b.isEmpty else { continue }
            let key = r.project + "\t" + b
            if seen.contains(key) { continue }
            seen.insert(key)
            out.append(r)
        }
        return out
    }

    private var groups: [String] {
        Array(Set(model.projects.compactMap { model.effectiveGroup($0) })).sorted()
    }

    var body: some View {
        let _ = RenderWatch.tick("MissionControlView")
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Label("Mission Control", systemImage: "scope").font(.title2).bold()
                Spacer()
                Button { Task { await refreshSlow(); await pollFast() } } label: {
                    Image(systemName: "arrow.clockwise")
                }
                .help("Refresh")
                Button("Close") { onClose() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            Divider()

            if !briefing.isEmpty {
                HStack(alignment: .top, spacing: 6) {
                    Image(systemName: "sparkles").foregroundStyle(StatusPalette.info)
                    Text(briefing).font(.callout).fixedSize(horizontal: false, vertical: true)
                    Spacer()
                }
                .padding(.horizontal).padding(.vertical, Space.sm)
                .background(StatusPalette.info.opacity(0.08))
            }

            ScrollView {
                VStack(alignment: .leading, spacing: Space.md) {
                    commandInlet
                    if stageVisible { conductorStage }
                    attentionCard
                    approvalsCard
                    branchesCard
                    gitCard
                }
                .padding()
            }
        }
        .frame(minWidth: 640, idealWidth: 720, minHeight: 560, idealHeight: 720)
        // Poll ONLY while shown. The pane stays mounted when hidden (so it opens
        // instantly with its last data), but keying the task on `active` cancels
        // the loop when it closes and restarts it -- refresh + 3s poll -- the
        // instant it reopens. No subprocess churn behind a hidden overlay.
        .task(id: active) {
            guard active, !isFixture else { return }
            await refreshSlow()
            // Fast loop: queue/approvals/receipts every 3s, change-detected so
            // an unchanged tick is a render no-op (the render-storm lesson).
            while !Task.isCancelled {
                await pollFast()
                try? await Task.sleep(nanoseconds: 3_000_000_000)
            }
        }
        .confirmationDialog("Dispatch \(plan.count) fleet worker(s)?",
                            isPresented: $confirmDispatch, titleVisibility: .visible) {
            Button("Dispatch fleet (\(plan.count))", role: .destructive) {
                Task { await dispatchFleet() }
            }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("The plan above is executed exactly as previewed: each card becomes one UNATTENDED autopilot worker in its own isolated git worktree (no re-decomposition). Tools auto-approve (under the egress denylist) and Claude quota is spent. Changes land on a branch per repo for you to review before merge. Stop anytime with Stop all / polaris kill.")
        }
    }

    // MARK: command inlet

    private var commandInlet: some View {
        card("Command inlet", "wave.3.forward", StatusPalette.info) {
            HStack(spacing: Space.sm) {
                Picker("", selection: $mode) {
                    ForEach(InletMode.allCases) { Text($0.rawValue).tag($0) }
                }
                .pickerStyle(.segmented).labelsHidden().frame(width: 170)

                Picker("", selection: $scope) {
                    ForEach(InletScope.allCases) { Text($0.rawValue).tag($0) }
                }
                .pickerStyle(.segmented).labelsHidden().frame(width: 200)

                scopeValuePicker
                Spacer()
            }

            HStack(spacing: Space.sm) {
                Image(systemName: mode == .goal ? "flag.checkered" : "terminal")
                    .foregroundStyle(.secondary)
                TextField(mode == .goal
                          ? "goal for the fleet, e.g. add a CI badge and fix lint"
                          : "shell command, e.g. git status -s",
                          text: $inletText)
                    .textFieldStyle(.roundedBorder)
                    .font(mode == .command ? .system(.body, design: .monospaced) : .body)
                    .onSubmit { submitInlet() }
                Button(mode == .goal ? "Plan fleet" : "Run") { submitInlet() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(inletBusy || !inletReady)
                if inletBusy { ProgressView().controlSize(.small) }
            }

            Text(mode == .goal
                 ? "Decomposes the goal into a tailored task per project (dry-run first), then dispatches isolated worktree agents. `polaris conduct`."
                 : "Runs in each selected project in parallel; output is secret-redacted. `polaris exec`.")
                .font(.caption).foregroundStyle(.secondary)
            if mode == .goal && scope == .project {
                Text("Fleet goals target All projects or a Group; pick one of those scopes (or use Command mode for a single project).")
                    .font(.caption).foregroundStyle(StatusPalette.warn)
            }
            if !inletError.isEmpty {
                Text(inletError).font(.caption).foregroundStyle(StatusPalette.bad)
            }

            if mode == .goal { planSection }
            if mode == .command && !execResults.isEmpty { execSection }
        }
    }

    @ViewBuilder
    private var scopeValuePicker: some View {
        switch scope {
        case .all:
            EmptyView()
        case .group:
            if groups.isEmpty {
                TextField("group name", text: $scopeGroup)
                    .textFieldStyle(.roundedBorder).frame(maxWidth: 160)
            } else {
                Picker("", selection: $scopeGroup) {
                    Text("group…").tag("")
                    ForEach(groups, id: \.self) { Text($0).tag($0) }
                }
                .labelsHidden().frame(maxWidth: 160)
            }
        case .project:
            Picker("", selection: $scopeProject) {
                Text("project…").tag("")
                ForEach(model.projects) { Text($0.name).tag($0.name) }
            }
            .labelsHidden().frame(maxWidth: 180)
        }
    }

    // The conductor's dry-run plan as per-project cards + the dispatch button.
    @ViewBuilder
    private var planSection: some View {
        if !plan.isEmpty {
            VStack(alignment: .leading, spacing: Space.sm) {
                HStack(spacing: Space.sm) {
                    Text("Plan: \(plan.count) worker(s)").font(.subheadline.weight(.semibold))
                    Spacer()
                    if dispatching {
                        ProgressView().controlSize(.small)
                        Text("fleet in flight").font(.caption).foregroundStyle(StatusPalette.info)
                    } else {
                        Button("Dispatch fleet (\(plan.count))") { confirmDispatch = true }
                            .buttonStyle(.borderedProminent)
                    }
                }
                ForEach(plan) { p in
                    VStack(alignment: .leading, spacing: 2) {
                        HStack(spacing: 6) {
                            Image(systemName: "person.crop.rectangle")
                                .font(.caption).foregroundStyle(StatusPalette.info)
                            Text(p.project).font(.caption.weight(.semibold))
                        }
                        Text(p.task).font(.caption).foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(Space.sm)
                    .background(Color.secondary.opacity(0.08),
                                in: RoundedRectangle(cornerRadius: Radius.sm))
                }
            }
            .padding(.top, 2)
        }
    }

    // Command-mode aggregated output, collapsible.
    private var execSection: some View {
        DisclosureGroup(isExpanded: $execExpanded) {
            VStack(alignment: .leading, spacing: Space.sm) {
                ForEach(execResults) { r in
                    VStack(alignment: .leading, spacing: 2) {
                        HStack(spacing: 6) {
                            Circle().fill(r.ok ? StatusPalette.good : StatusPalette.bad)
                                .frame(width: 7, height: 7)
                            Text(r.project).font(.caption.weight(.semibold))
                            Text(r.statusLabel).font(.caption2).foregroundStyle(.secondary)
                        }
                        let body = r.displayText
                        if !body.isEmpty {
                            Text(body)
                                .font(.system(.caption, design: .monospaced))
                                .textSelection(.enabled)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(6)
                                .background(Color.secondary.opacity(0.08),
                                            in: RoundedRectangle(cornerRadius: Radius.sm))
                        }
                    }
                }
            }
            .padding(.top, Space.xs)
        } label: {
            Text("Output · \(execSummary)").font(.subheadline.weight(.semibold))
        }
    }

    // MARK: conductor stage

    private var conductorStage: some View {
        card("Conductor stage", "gauge.with.dots.needle.67percent", StatusPalette.info) {
            HStack(spacing: Space.sm) {
                Text("\(running.count) running · \(queued.count) queued").font(.callout)
                if dispatching && running.isEmpty && queued.isEmpty {
                    ProgressView().controlSize(.small)
                    Text("launching workers…").font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                if !running.isEmpty || !queued.isEmpty {
                    Button("Stop all", role: .destructive) { Task { await killAll() } }
                        .controlSize(.small)
                }
            }
            ForEach(running) { r in
                MissionStageRow(run: r, live: true,
                                onKill: { Task { await kill(r) } })
                    .equatable()
            }
            ForEach(queued) { r in
                MissionStageRow(run: r, live: false,
                                onKill: { Task { await kill(r) } })
                    .equatable()
            }
        }
    }

    // MARK: feed cards

    private var attentionCard: some View {
        card("Attention", "exclamationmark.triangle", StatusPalette.warn) {
            let attn = model.attentionProjects
            if attn.isEmpty {
                Text("All clear.").font(.callout).foregroundStyle(.secondary)
            } else {
                // Inline dispatch mirrors the sidebar context menu (open in
                // claude / ack / snooze 24h) -- fire-and-forget; the stream
                // reflects the state change. Closures read model.polarisPath
                // live at tap time (excluded from the row's ==).
                ForEach(attn.prefix(6)) { p in
                    MissionAttentionRow(
                        project: p,
                        onOpen: {
                            PolarisDispatch.open(polarisPath: model.polarisPath, project: p.name)
                            model.flash("Opening \(p.name) in claude")
                        },
                        onAck: {
                            PolarisDispatch.ack(polarisPath: model.polarisPath, project: p.name)
                            model.flash("Acked \(p.name)")
                        },
                        onSnooze: {
                            PolarisDispatch.snooze(polarisPath: model.polarisPath, project: p.name, duration: "24h")
                            model.flash("Snoozed \(p.name) for 24h")
                        })
                        .equatable()
                }
                if attn.count > 6 {
                    Text("+ \(attn.count - 6) more in the sidebar")
                        .font(.caption2).foregroundStyle(.secondary)
                }
            }
        }
    }

    private var approvalsCard: some View {
        card("Pending approvals", "hand.raised", StatusPalette.warn) {
            if approvals.isEmpty {
                Text("No tool approvals waiting.").font(.caption).foregroundStyle(.secondary)
            } else {
                ForEach(approvals.prefix(4)) { a in
                    MissionApprovalRow(
                        approval: a,
                        onDecide: { allow in
                            PolarisDispatch.approveTool(polarisPath: model.polarisPath, id: a.id, allow: allow)
                            approvals.removeAll { $0.id == a.id }
                            model.flash("\(allow ? "Allowed" : "Denied") \(a.tool) in \(a.project)")
                        })
                        .equatable()
                }
                HStack {
                    if approvals.count > 4 {
                        Text("+ \(approvals.count - 4) more").font(.caption2).foregroundStyle(.secondary)
                    }
                    Spacer()
                    Button("Open approvals") { openWindowCommand("approvals") }
                        .controlSize(.small)
                }
            }
        }
    }

    private var branchesCard: some View {
        card("Branches to review", "arrow.triangle.merge", StatusPalette.good) {
            if !loaded {
                ProgressView().controlSize(.small)
            } else if reviewRows.isEmpty {
                Text("No agent branches waiting. Dispatch a fleet goal above to produce some.")
                    .font(.caption).foregroundStyle(.secondary)
            } else {
                Text("\(reviewRows.count) branch(es) left by agent runs").font(.callout)
                ForEach(Array(reviewRows.prefix(4).enumerated()), id: \.offset) { _, r in
                    HStack(spacing: Space.sm) {
                        Text(r.project).font(.caption.weight(.semibold))
                            .frame(width: 150, alignment: .leading)
                            .lineLimit(1).truncationMode(.tail)
                        Text("\(r.branch ?? "")  \(r.diff_stat ?? "")")
                            .font(.system(.caption2, design: .monospaced)).foregroundStyle(.secondary)
                            .lineLimit(1).truncationMode(.middle)
                        Spacer()
                        if let c = r.cost_usd, c > 0 {
                            Text(String(format: "~$%.2f", c)).font(.caption2).foregroundStyle(.secondary)
                        }
                    }
                }
                Button("Review & merge") { openWindowCommand("reviewMerge") }
                    .controlSize(.small)
            }
        }
    }

    private var gitCard: some View {
        card("Git across projects", "point.3.connected.trianglepath.dotted", StatusPalette.info) {
            if let s = git {
                HStack(spacing: Space.sm) {
                    miniStat("\(s.dirty)", "dirty", s.dirty > 0 ? StatusPalette.warn : StatusPalette.good)
                    miniStat("\(s.ahead)", "ahead", s.ahead > 0 ? StatusPalette.info : StatusPalette.good)
                    miniStat("\(s.behind)", "behind", s.behind > 0 ? StatusPalette.bad : StatusPalette.good)
                    miniStat("\(s.extra_branches)", "extra br", s.extra_branches > 0 ? StatusPalette.info : StatusPalette.good)
                    Spacer()
                    Text("\(s.git)/\(s.total) repos").font(.caption2).foregroundStyle(.secondary)
                }
            } else if loaded {
                Text("No git rollup yet -- refresh to scan the repos.")
                    .font(.caption).foregroundStyle(.secondary)
            } else {
                ProgressView().controlSize(.small)
            }
        }
    }

    // MARK: shared bits

    private func miniStat(_ value: String, _ label: String, _ color: Color) -> some View {
        VStack(spacing: 0) {
            Text(value).font(.title3.weight(.semibold)).foregroundStyle(color)
            Text(label).font(.caption2).foregroundStyle(.secondary)
        }
        .frame(minWidth: 54)
    }

    private func card<Content: View>(_ title: String, _ icon: String, _ accent: Color,
                                     @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Image(systemName: icon).foregroundStyle(accent)
                Text(title).font(.headline)
            }
            content()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(Space.md)
        .background(Color.secondary.opacity(0.05), in: RoundedRectangle(cornerRadius: Radius.md))
    }

    // openWindowCommand closes this overlay then routes through the window's
    // pendingWindowCommand one-shot (the same indirection the app menu uses),
    // delayed a beat so the sibling sheet can present after this one closes.
    private func openWindowCommand(_ cmd: String) {
        onClose()
        Task { @MainActor in
            try? await Task.sleep(nanoseconds: 350_000_000)
            model.pendingWindowCommand = cmd
        }
    }

    // MARK: inlet actions

    private var inletReady: Bool {
        let text = !inletText.trimmingCharacters(in: .whitespaces).isEmpty
        let scopeOK: Bool
        switch scope {
        case .all: scopeOK = true
        case .group: scopeOK = !scopeGroup.trimmingCharacters(in: .whitespaces).isEmpty
        case .project: scopeOK = !scopeProject.isEmpty
        }
        // conduct has no single-project scope (it broadcasts to all/group);
        // exec accepts a name pattern, so Project stays valid in Command mode.
        let modeOK = !(mode == .goal && scope == .project)
        return text && scopeOK && modeOK
    }

    private func submitInlet() {
        guard inletReady, !inletBusy else { return }
        switch mode {
        case .goal: Task { await planFleet() }
        case .command: Task { await runCommand() }
        }
    }

    // conductArgs builds the conduct argv. The execute path pins the PREVIEWED
    // plan with one --assign "<project>=<task>" per card, so the Go side skips
    // decomposition entirely and the confirmed plan is byte-for-byte the
    // executed plan. --yes is mandatory with --execute --json (the Go verb
    // refuses a JSON execute without it -- no interactive confirm in JSON mode);
    // the confirmation dialog here IS the confirm step.
    private func conductArgs(execute: Bool, assigns: [ConductPlanItem] = []) -> [String] {
        var a = ["conduct", inletText.trimmingCharacters(in: .whitespaces)]
        switch scope {
        case .all: a.append("--all")
        case .group: a += ["--group", scopeGroup.trimmingCharacters(in: .whitespaces)]
        case .project: break // guarded off by inletReady
        }
        if execute { a += ["--execute", "--yes"] }
        a.append("--json")
        for p in assigns { a += ["--assign", "\(p.project)=\(p.task)"] }
        return a
    }

    private func execArgs() -> [String] {
        var a = ["exec"]
        switch scope {
        case .all: a.append("--all")
        case .group: a += ["--group", scopeGroup.trimmingCharacters(in: .whitespaces)]
        case .project: a.append(scopeProject)
        }
        a.append(inletText.trimmingCharacters(in: .whitespaces))
        a += ["--yes", "--json"]
        return a
    }

    // planFleet runs the conductor DRY-RUN: decompose the goal into a tailored
    // per-project task list, no worker spawned, no quota spent on execution.
    private func planFleet() async {
        inletBusy = true; inletError = ""; plan = []
        defer { inletBusy = false }
        let r = await PolarisExec.capture(polarisPath: model.polarisPath, conductArgs(execute: false))
        // PolarisExec now separates the pipes, so r.output is the clean
        // stdout `--json` payload (a stderr diagnostic like a crash-
        // reconciler warning can no longer interleave with it) and decodes
        // verbatim -- the old decodeTrailingJSON salvage is gone.
        guard let data = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(ConductPlanEnvelope.self, from: data) else {
            inletError = r.combined.isEmpty ? "conduct exited \(r.exitCode)" : firstLine(r.combined)
            return
        }
        plan = env.plan
        if plan.isEmpty { inletError = "the conductor produced no per-project tasks" }
    }

    // dispatchFleet launches the confirmed fleet in the background, passing the
    // PREVIEWED plan verbatim via --assign (one per card) so exactly what was
    // approved is what runs; the conductor stage above shows the workers live
    // via `queue --json`.
    private func dispatchFleet() async {
        dispatching = true
        model.flash("Fleet dispatched: \(plan.count) worker(s). Watch the stage; stop with Stop all.")
        let r = await PolarisExec.capture(polarisPath: model.polarisPath,
                                          conductArgs(execute: true, assigns: plan))
        dispatching = false
        if r.ok {
            model.flash("Fleet finished. Review the branches below.")
            await pollFast()
        } else {
            inletError = r.combined.isEmpty ? "conduct exited \(r.exitCode)" : firstLine(r.combined)
        }
    }

    private func runCommand() async {
        inletBusy = true; inletError = ""; execResults = []; execSummary = ""
        defer { inletBusy = false }
        let r = await PolarisExec.capture(polarisPath: model.polarisPath, execArgs())
        guard let data = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(ExecEnvelope.self, from: data) else {
            inletError = r.combined.isEmpty ? "exec exited \(r.exitCode)" : firstLine(r.combined)
            return
        }
        execResults = env.results
        execSummary = "\(env.count - env.failed)/\(env.count) ok"
        execExpanded = true
    }

    // MARK: stage actions

    private func kill(_ r: AgentRunJSON) async {
        _ = await PolarisExec.capture(polarisPath: model.polarisPath, ["kill", "--run", r.run_id])
        model.flash("Killed \(r.project) run")
        await pollFast()
    }

    private func killAll() async {
        _ = await PolarisExec.capture(polarisPath: model.polarisPath, ["kill", "--all"])
        model.flash("Stopped all runs (halt between turns)")
        await pollFast()
    }

    // MARK: data

    // pollFast refreshes the cheap file-backed feeds (queue, approvals,
    // receipts) every tick. Each assign is change-detected.
    private func pollFast() async {
        async let r = fetchRuns()
        async let a = fetchApprovals()
        async let rec = fetchReceipts()
        let (newRuns, newApprovals, newReceipts) = await (r, a, rec)
        if let newRuns, newRuns != runs { runs = newRuns }
        if let newApprovals, newApprovals != approvals { approvals = newApprovals }
        if let newReceipts, newReceipts != receipts { receipts = newReceipts }
        if !loaded { loaded = true }
    }

    // refreshSlow does the expensive bits: the git rollup (spawns git across
    // every repo) and the on-device briefing. On open + manual refresh only.
    private func refreshSlow() async {
        if let g = await fetchGit(), g != git { git = g }
        await generateBriefing()
    }

    // generateBriefing writes a one-line "what matters now" gloss from the
    // aggregated state via the on-device model (free, private, display-only).
    // No-op when Apple Intelligence isn't available -- the cards stand alone.
    private func generateBriefing() async {
        guard FoundationModelSummarizer.isAvailable else { return }
        var parts: [String] = []
        let attn = model.attentionProjects
        if attn.isEmpty {
            parts.append("No projects need attention.")
        } else {
            let items = attn.prefix(5)
                .map { "\($0.name) (\($0.suggest ?? "needs attention"))" }
                .joined(separator: "; ")
            parts.append("Needs attention: \(items).")
        }
        if !running.isEmpty { parts.append("\(running.count) agent run(s) in flight.") }
        if !approvals.isEmpty { parts.append("\(approvals.count) tool approval(s) waiting.") }
        if !reviewRows.isEmpty { parts.append("\(reviewRows.count) agent branch(es) awaiting review.") }
        if let s = git { parts.append("Git: \(s.dirty) dirty, \(s.ahead) ahead of origin, \(s.behind) behind.") }
        if let gloss = await FoundationModelSummarizer.summarize(
            parts.joined(separator: " "),
            instruction: "Write a one-sentence status briefing for a developer's command center. Lead with what most needs action. No preamble") {
            briefing = gloss
        }
    }

    private func fetchRuns() async -> [AgentRunJSON]? {
        let r = await PolarisExec.capture(polarisPath: model.polarisPath, ["queue", "--json"])
        guard let d = r.output.data(using: .utf8),
              let v = try? JSONDecoder().decode([AgentRunJSON].self, from: d) else { return nil }
        return v
    }

    private func fetchApprovals() async -> [ApprovalEntryJSON]? {
        let r = await PolarisExec.capture(polarisPath: model.polarisPath, ["approvals", "--json"])
        guard let d = r.output.data(using: .utf8),
              let v = try? JSONDecoder().decode([ApprovalEntryJSON].self, from: d) else { return nil }
        return v
    }

    private func fetchReceipts() async -> [AgentReceipt]? {
        let r = await PolarisExec.capture(polarisPath: model.polarisPath, ["queue", "--receipts", "--json"])
        guard let d = r.output.data(using: .utf8),
              let v = try? JSONDecoder().decode(ReceiptEnvelope.self, from: d) else { return nil }
        return v.receipts
    }

    private func fetchGit() async -> ReposSummary? {
        let r = await PolarisExec.capture(polarisPath: model.polarisPath, ["repos", "--json"])
        guard let d = r.output.data(using: .utf8),
              let v = try? JSONDecoder().decode(ReposEnvelope.self, from: d) else { return nil }
        return v.summary
    }

    private func firstLine(_ s: String) -> String {
        s.split(separator: "\n").first.map(String.init) ?? s
    }
}

// MissionControlHomeOverlay hosts MissionControlView as a PERSISTENT overlay on
// top of the window's double panes -- the "home" pane. It is ALWAYS mounted (so
// it renders instantly and keeps its last-known data) and shown/hidden by
// `active` via opacity + a small slide, NEVER by conditional mounting -- that
// persistence is the whole point ("already rendering", not a lazy sheet). A
// dimmed scrim behind the pane closes it on click-away; the pane pauses its own
// poll when hidden (MissionControlView keys its task on `active`).
struct MissionControlHomeOverlay: View {
    @ObservedObject var model: PolarisModel
    let active: Bool
    let onClose: () -> Void
    // Snapshot-only, mirrored to MissionControlView so the harness can render
    // the real overlay chrome without shelling polaris. nil in production.
    var fixture: MissionControlFixture? = nil

    var body: some View {
        ZStack {
            // Scrim: dims the panes + catches a click-away. Conditional (cheap)
            // so it never intercepts input while the home is down.
            if active {
                Color.black.opacity(0.28)
                    .ignoresSafeArea()
                    .contentShape(Rectangle())
                    .onTapGesture { onClose() }
            }
            MissionControlView(model: model, active: active, onClose: onClose, fixture: fixture)
                .background(.regularMaterial, in: RoundedRectangle(cornerRadius: Radius.lg))
                .overlay(RoundedRectangle(cornerRadius: Radius.lg)
                    .strokeBorder(.secondary.opacity(0.2)))
                .shadow(color: .black.opacity(0.28), radius: 22, y: 8)
                .frame(maxWidth: 920, maxHeight: .infinity)
                .padding(Space.lg)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                .opacity(active ? 1 : 0)
                .offset(y: active ? 0 : -28)
                .allowsHitTesting(active)
        }
        .animation(Motion.animation(.easeInOut(duration: 0.22)), value: active)
    }
}

// MissionStageRow renders ONE conductor-stage worker row behind an explicit
// Equatable boundary (the ChatMessageRow pattern): the 3s poll re-evaluates
// the stage when ANY run changes, but a settled row whose run+live didn't
// change compares equal and its body is skipped -- so one worker's `live`
// line moving re-renders one row, not the fleet. onKill is excluded from ==
// (closures defeat SwiftUI's diffing) and captures the run's stable run_id.
struct MissionStageRow: View, Equatable {
    let run: AgentRunJSON
    let live: Bool
    let onKill: () -> Void

    // Test-only body-eval probe (PaneRowBoundaryTests): counts body
    // evaluations so the boundary is provable at runtime. nil in
    // production -- one static nil-check per body eval.
    static var bodyEvalProbe: ((AgentRunJSON) -> Void)?

    static func == (l: MissionStageRow, r: MissionStageRow) -> Bool {
        l.run == r.run && l.live == r.live
    }

    var body: some View {
        let _ = RenderWatch.tick("MissionStageRow")
        let _ = Self.bodyEvalProbe?(run)
        let r = run
        return VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: Space.sm) {
                Circle().fill(live ? StatusPalette.info : StatusPalette.warn)
                    .frame(width: 7, height: 7)
                Text(r.project).font(.callout.weight(.semibold))
                Text(r.phase).font(.caption).foregroundStyle(.secondary)
                Spacer()
                if let t = r.out_tokens, t > 0 {
                    Text("\(t) tok").font(.caption2).foregroundStyle(.secondary)
                }
                Button("Kill", role: .destructive) { onKill() }
                    .controlSize(.small)
            }
            Text(r.task).font(.caption).foregroundStyle(.secondary)
                .lineLimit(1).truncationMode(.tail)
            if live, let l = r.live, !l.isEmpty {
                Text(l).font(.system(.caption2, design: .monospaced))
                    .foregroundStyle(StatusPalette.info)
                    .lineLimit(1).truncationMode(.tail)
            }
        }
        .padding(Space.sm)
        .background(Color.secondary.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.sm))
    }
}

// MissionAttentionRow is one attention alert with inline dispatch. Equatable
// on the project value; a poll/keystroke that didn't change THIS project
// skips the row (ProjectAvatar + suggest text included).
struct MissionAttentionRow: View, Equatable {
    let project: PolarisProject
    let onOpen: () -> Void
    let onAck: () -> Void
    let onSnooze: () -> Void

    static var bodyEvalProbe: ((PolarisProject) -> Void)?

    static func == (l: MissionAttentionRow, r: MissionAttentionRow) -> Bool {
        l.project == r.project
    }

    var body: some View {
        let _ = RenderWatch.tick("MissionAttentionRow")
        let _ = Self.bodyEvalProbe?(project)
        let p = project
        return HStack(alignment: .center, spacing: Space.sm) {
            ProjectAvatar(p, size: 20)
            VStack(alignment: .leading, spacing: 1) {
                Text(p.name).font(.caption.weight(.semibold))
                    .lineLimit(1).truncationMode(.tail)
                Text(p.suggest ?? "needs attention").font(.caption).foregroundStyle(.secondary)
                    .lineLimit(2).truncationMode(.tail)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer()
            Button("Open") { onOpen() }
                .controlSize(.small)
            Button("Ack") { onAck() }
                .controlSize(.small)
            Button("Snooze") { onSnooze() }
                .controlSize(.small)
        }
        .padding(Space.sm)
        .background(Color.secondary.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.sm))
    }
}

// MissionApprovalRow is one pending tool approval. Equatable on the approval
// value; onDecide(allow:) is excluded from == and reads live state at tap.
struct MissionApprovalRow: View, Equatable {
    let approval: ApprovalEntryJSON
    let onDecide: (Bool) -> Void

    static var bodyEvalProbe: ((ApprovalEntryJSON) -> Void)?

    static func == (l: MissionApprovalRow, r: MissionApprovalRow) -> Bool {
        l.approval == r.approval
    }

    var body: some View {
        let _ = RenderWatch.tick("MissionApprovalRow")
        let _ = Self.bodyEvalProbe?(approval)
        let a = approval
        return HStack(alignment: .center, spacing: Space.sm) {
            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: Space.xs) {
                    Text(a.project).font(.caption.weight(.semibold))
                    Text(a.tool).font(.caption).foregroundStyle(.secondary)
                }
                Text(a.preview).font(.system(.caption2, design: .monospaced))
                    .foregroundStyle(.secondary)
                    .lineLimit(1).truncationMode(.middle)
            }
            Spacer()
            Button("Allow") { onDecide(true) }
                .controlSize(.small)
            Button("Deny", role: .destructive) { onDecide(false) }
                .controlSize(.small)
        }
        .padding(Space.sm)
        .background(Color.secondary.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.sm))
    }
}

// MissionControlFixture pre-seeds the view for the snapshot harness (inlet
// text + plan cards + stage rows + feed data) without shelling polaris.
struct MissionControlFixture {
    var goal = ""
    var plan: [ConductPlanItem] = []
    var runs: [AgentRunJSON] = []
    var receipts: [AgentReceipt] = []
    var approvals: [ApprovalEntryJSON] = []
    var git: ReposSummary? = nil
}

// Matches `polaris conduct "<goal>" ... --json` (dry-run: the decomposed plan).
struct ConductPlanEnvelope: Decodable {
    let plan: [ConductPlanItem]
    let dry_run: Bool?
}

struct ConductPlanItem: Decodable, Identifiable, Equatable {
    let project: String
    let task: String
    var id: String { project }
}

// Matches an element of `polaris approvals --json` (a bare array of pending
// entries; socket/pid fields are proxy plumbing the view ignores).
struct ApprovalEntryJSON: Decodable, Identifiable, Equatable {
    let id: String
    let project: String
    let tool: String
    let preview: String
}
