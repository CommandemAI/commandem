import SwiftUI

// RunnerPanelView is the runner daemon control surface.
// Start/stop the runner, view its status, configure options.
struct RunnerPanelView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    /// Snapshot/tests isolate the one layout store without changing actions.
    var sectionsStore: ResizableSectionsStore? = nil
    @Environment(\.dismiss) private var dismiss
    /// Non-nil when mounted as a main-window super-pane (WorkPane); the chrome owns title and close.
    var paneHost: WorkPaneHost? = nil
    private var inPane: Bool { paneHost != nil }
    @State private var status = ""
    @State private var loading = false
    @State private var autoExecute = false
    @State private var budgetRuns = "10"
    @State private var maxBudget = ""
    @State private var lastOutput = ""
    @State private var workersOverride: Int? = nil
    @State private var observation: Observation?
    @State private var pendingAction: Action?
    @AppStorage(WorkModeStore.activeGlobalKey) private var activeGlobalLoadoutID = ""
    @State private var workerLoadouts = WorkModeStore.all()

    // MARK: Confirmation + honest status

    enum Action: Equatable { case start, install }

    struct Confirmation: Equatable {
        let title: String
        let message: String
        let confirmLabel: String
    }

    /// Auto-execute runs agents with WRITE permission unattended, so starting it
    /// or installing a persistent login job for it asks first. Without
    /// auto-execute the runner is plan-only and acts on a click, as before. The
    /// argv is unchanged either way.
    static func confirmation(for action: Action, autoExecute: Bool) -> Confirmation? {
        guard autoExecute else { return nil }
        switch action {
        case .start:
            return Confirmation(
                title: "Start the runner with auto-execute?",
                message: "It will execute awaiting-approval agent runs with write permission, unattended, until it stops. Stop it with Stop all runs.",
                confirmLabel: "Start with auto-execute")
        case .install:
            return Confirmation(
                title: "Install an unattended auto-executor?",
                message: "The runner will start when you log in (a launchd login agent) and keep executing queued agent runs with write permission while you are away. Undo it with `commandem runner --uninstall`.",
                confirmLabel: "Install")
        }
    }

    /// What `queue --json` can and cannot say about the runner. It lists RUNS;
    /// nothing in it records the runner process itself, so an idle runner and no
    /// runner look the same. What it does show honestly: workers whose process is
    /// alive, in-flight runs whose process is gone, and the waiting counts.
    struct Observation: Equatable {
        var unreadable: String?
        var liveWorkers = 0
        var staleInFlight = 0
        var queued = 0
        var awaiting = 0

        var lines: [String] {
            if let unreadable { return ["Queue unreadable: \(unreadable)"] }
            var out = ["Runner loop: not recorded by queue or status (they list runs, not the runner process), so an idle runner and no runner look the same."]
            out.append("Workers running: \(liveWorkers) with a live process"
                + (staleInFlight > 0 ? "; \(staleInFlight) marked in flight with no live process" : "") + ".")
            out.append("Queued: \(queued). Awaiting approval: \(awaiting).")
            return out
        }
    }

    private struct QueueEnvelope: Decodable {
        struct Row: Decodable { let phase: String; let pid: Int? }
        let runs: [Row]
    }

    static func observe(ok: Bool, output: String, detail: String,
                        pidAlive: (Int) -> Bool = { pid in Darwin.kill(pid_t(pid), 0) == 0 || errno == EPERM }) -> Observation {
        guard ok else {
            let d = detail.trimmingCharacters(in: .whitespacesAndNewlines)
            return Observation(unreadable: d.isEmpty ? "the queue command failed." : String(d.prefix(200)))
        }
        guard let data = output.data(using: .utf8), let env = try? JSONDecoder().decode(QueueEnvelope.self, from: data) else {
            return Observation(unreadable: "its JSON could not be read.")
        }
        var o = Observation()
        for r in env.runs {
            if AgentPhase.matches(r.phase, AgentPhase.inFlight) {
                if let pid = r.pid, pid > 0, pidAlive(pid) { o.liveWorkers += 1 } else { o.staleInFlight += 1 }
            } else if AgentPhase(rawValue: r.phase) == .queued {
                o.queued += 1
            } else if AgentPhase.matches(r.phase, AgentPhase.needsApproval) {
                o.awaiting += 1
            }
        }
        return o
    }

    private func request(_ action: Action) {
        if Self.confirmation(for: action, autoExecute: autoExecute) != nil {
            pendingAction = action
        } else {
            perform(action)
        }
    }

    private func perform(_ action: Action) {
        switch action {
        case .start: Task { await startRunner() }
        case .install: Task { await install() }
        }
    }

    static func requestedWorkerCount(override: Int?, loadouts: [WorkMode], activeGlobalID: String?) -> Int {
        LoadoutWorkerPolicy.resolvedCount(override: override,
            globalCount: LoadoutWorkerPolicy.globalCount(loadouts: loadouts, activeGlobalID: activeGlobalID))
    }

    private var requestedWorkers: Int {
        Self.requestedWorkerCount(override: workersOverride, loadouts: workerLoadouts,
                                  activeGlobalID: activeGlobalLoadoutID)
    }

    private func refreshWorkerLoadouts() {
        let next = WorkModeStore.all()
        if next != workerLoadouts { workerLoadouts = next }
    }

    var body: some View {
        let _ = RenderWatch.tick("RunnerPanelView", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            if !inPane {
                HStack {
                    Text("Runner Control").font(.title2).bold()
                    Spacer()
                    Button("Close") { dismiss() }
                        .keyboardShortcut(.cancelAction)
                }
                .padding()
            }

            Text("The runner drains the agent queue unattended. PLAN-ONLY by default; --auto-execute is opt-in.")
                .font(.caption).foregroundStyle(.secondary)
                .padding(.horizontal)
                .padding(.top, inPane ? Space.sm : 0)

            Divider().padding(.top, Space.sm)

            ResizableSections(id: "runner", project: nil, sections: [
                .init(id: "status", title: "Status", minHeight: 80,
                      defaultFraction: 0.35, collapsible: true, content: { _ in AnyView(statusSection) }),
                .init(id: "controls-output", title: "Configuration and output", minHeight: 160,
                      defaultFraction: 0.65, collapsible: false, content: { _ in AnyView(controlsSection) })
            ], store: sectionsStore ?? .shared)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .frame(minWidth: inPane ? nil : 680, idealWidth: inPane ? nil : 680,
               maxWidth: inPane ? .infinity : nil,
               minHeight: inPane ? nil : 520, idealHeight: inPane ? nil : 520,
               maxHeight: inPane ? .infinity : nil)
        .task { await loadStatus() }
        .confirmationDialog(
            pendingAction.flatMap { Self.confirmation(for: $0, autoExecute: autoExecute)?.title } ?? "",
            isPresented: Binding(get: { pendingAction != nil }, set: { if !$0 { pendingAction = nil } }),
            titleVisibility: .visible) {
            if let action = pendingAction, let c = Self.confirmation(for: action, autoExecute: autoExecute) {
                Button(c.confirmLabel, role: .destructive) { perform(action); pendingAction = nil }
            }
            Button("Cancel", role: .cancel) { pendingAction = nil }
        } message: {
            Text(pendingAction.flatMap { Self.confirmation(for: $0, autoExecute: autoExecute)?.message } ?? "")
        }
        .onReceive(NotificationCenter.default.publisher(for: .commandemWorkModeChanged)) { _ in refreshWorkerLoadouts() }
        .onReceive(NotificationCenter.default.publisher(for: UserDefaults.didChangeNotification, object: UserDefaults.standard)) { _ in refreshWorkerLoadouts() }
    }

    // Stable, separately scrollable sections. The parent keeps all state and
    // actions; native divider tracking never republishes its SwiftUI state.
    private var statusSection: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Space.lg) {
                Group {
                    SectionHeader("Status", topPadding: 0)
                    if loading {
                        ProgressView().controlSize(.small)
                    } else if status.isEmpty {
                        Text("No status loaded yet.")
                            .font(.callout).foregroundStyle(.secondary)
                    } else {
                        if let observation {
                            VStack(alignment: .leading, spacing: 2) {
                                ForEach(Array(observation.lines.enumerated()), id: \.offset) { _, line in
                                    Text(line).font(.callout)
                                        .foregroundStyle(observation.unreadable == nil ? Color.primary : Color.red)
                                }
                            }
                        }
                        // Audit #8: queue --json is routinely 100s of KB.
                        Text(String(DisplaySlice.head(status, cap: 16 * 1024).shown))
                            .font(.system(.callout, design: .monospaced))
                            .textSelection(.enabled)
                    }
                }
            }.padding()
        }
    }

    private var controlsSection: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Space.lg) {
                Group {
                    SectionHeader("Configuration")
                    Toggle("Auto-execute (write permission)", isOn: $autoExecute)
                        .toggleStyle(.checkbox)
                    HStack {
                        Stepper("Workers: \(requestedWorkers)", value: Binding(
                            get: { requestedWorkers }, set: { workersOverride = $0 }), in: 1...16)
                        if workersOverride != nil {
                            Button("Use Loadout") { workersOverride = nil }
                        }
                    }
                    Text("\(workersOverride == nil ? "Global Loadout or default" : "Invocation override"): requested Commandem workers. CLI ceiling and account limits may reduce concurrency.")
                        .font(.caption).foregroundStyle(.secondary)
                    HStack {
                        Text("Budget runs:")
                        TextField("runs", text: $budgetRuns)
                            .textFieldStyle(.roundedBorder)
                            .frame(width: 80)
                        Text("Max budget USD:")
                        TextField("e.g. 5.00", text: $maxBudget)
                            .textFieldStyle(.roundedBorder)
                            .frame(width: 80)
                    }
                }

                Divider()

                Group {
                    SectionHeader("Actions")
                    HStack(spacing: Space.md) {
                        Button("Start Runner") { request(.start) }
                        Button(RunBrake.stopAllTitle) {
                            Task { await kill() }
                        }
                        Button("Approve All") {
                            Task { await approveAll() }
                        }
                        Button("Start at login") { request(.install) }
                    }
                }

                if !lastOutput.isEmpty {
                    Divider()
                    SectionHeader("Output")
                    Text(String(DisplaySlice.tail(lastOutput, cap: 8 * 1024).shown))
                        .font(.system(.caption, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(Space.sm)
                        .themedSurface(.inset, fallback: Color.secondary.opacity(0.08),
                                       in: RoundedRectangle(cornerRadius: Radius.sm))
                }
            }.padding()
        }
    }

    private func loadStatus() async {
        loading = true
        let r = await CommandemExec.capture(
            commandemPath: model.commandemPath, ["queue", "--json"])
        status = r.combined
        observation = Self.observe(ok: r.ok, output: r.output, detail: r.combined)
        loading = false
    }

    private func startRunner() async {
        loading = true
        let detached = ChatLifecyclePrefs.detachUnattended
        let args = Self.startArguments(workers: requestedWorkers, autoExecute: autoExecute,
            budgetRuns: budgetRuns, maxBudget: maxBudget, detached: detached)
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, args)
        lastOutput = r.combined
        if r.ok { model.flash(detached ? "Runner started (survives app quit)" : "Runner started") }
        loading = false
    }

    static func startArguments(workers: Int, autoExecute: Bool, budgetRuns: String,
                               maxBudget: String, detached: Bool) -> [String] {
        var args = ["runner"]
        args += ["--workers", "\(LoadoutWorkerPolicy.resolvedCount(override: workers, globalCount: nil))"]
        if autoExecute { args.append("--auto-execute") }
        if let n = Int(budgetRuns), n > 0 { args += ["--budget-runs", "\(n)"] }
        if !maxBudget.isEmpty { args += ["--max-budget-usd", maxBudget] }
        // This spawns the loop as a plain child of the app -- without
        // --detach, CommandemExec.capture (which waits for exit) would not
        // return until the runner itself stops, and quitting the app would
        // take the loop down with it (mission m-1066c30f's third
        // preference: an app-started unattended run should survive a
        // quit/relaunch by default). --detach requires --yes (a
        // backgrounded run can't show a confirmation prompt); this dialog's
        // own Start button already IS that confirmation.
        if detached { args += ["--detach", "--yes"] }
        return args
    }

    private func kill() async {
        loading = true
        let r = await RunBrake.stopAll(model: model)
        lastOutput = r.combined
        if r.ok { model.flash("Stop signal sent") }
        loading = false
        await loadStatus()
    }

    private func approveAll() async {
        loading = true
        let r = await CommandemExec.capture(
            commandemPath: model.commandemPath, ["approve", "--all"])
        lastOutput = r.combined
        if r.ok { model.flash("All plans approved") }
        loading = false
        await loadStatus()
    }

    private func install() async {
        loading = true
        let args = Self.installArguments(workers: requestedWorkers, autoExecute: autoExecute)
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, args)
        lastOutput = r.combined
        if r.ok { model.flash("The runner will start when you log in.") }
        loading = false
    }

    static func installArguments(workers: Int, autoExecute: Bool) -> [String] {
        var args = ["runner", "--install"]
        args += ["--workers", "\(LoadoutWorkerPolicy.resolvedCount(override: workers, globalCount: nil))"]
        if autoExecute { args.append("--auto-execute") }
        return args
    }
}
