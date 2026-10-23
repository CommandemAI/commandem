import SwiftUI

// RunnerPanelView is the runner daemon control surface.
// Start/stop the runner, view its status, configure options.
struct RunnerPanelView: View {
    let model: CommandemModel
    /// Snapshot/tests isolate the one layout store without changing actions.
    var sectionsStore: ResizableSectionsStore? = nil
    @Environment(\.dismiss) private var dismiss
    @State private var status = ""
    @State private var loading = false
    @State private var autoExecute = false
    @State private var budgetRuns = "10"
    @State private var maxBudget = ""
    @State private var lastOutput = ""
    @State private var workersOverride: Int? = nil
    @AppStorage(WorkModeStore.activeGlobalKey) private var activeGlobalLoadoutID = ""
    @State private var workerLoadouts = WorkModeStore.all()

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
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Runner Control").font(.title2).bold()
                Spacer()
                Button("Close") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }
            .padding()

            Text("The runner drains the agent queue unattended. PLAN-ONLY by default; --auto-execute is opt-in.")
                .font(.caption).foregroundStyle(.secondary)
                .padding(.horizontal)

            Divider().padding(.top, Space.sm)

            ResizableSections(id: "runner", project: nil, sections: [
                .init(id: "status", title: "Status", minHeight: 80,
                      defaultFraction: 0.35, collapsible: true, content: { _ in AnyView(statusSection) }),
                .init(id: "controls-output", title: "Configuration and output", minHeight: 160,
                      defaultFraction: 0.65, collapsible: false, content: { _ in AnyView(controlsSection) })
            ], store: sectionsStore ?? .shared)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .frame(minWidth: 680, idealWidth: 680, minHeight: 520, idealHeight: 520)
        .task { await loadStatus() }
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
                        Button("Start Runner") {
                            Task { await startRunner() }
                        }
                        Button("Kill All") {
                            Task { await kill() }
                        }
                        Button("Approve All") {
                            Task { await approveAll() }
                        }
                        Button("Install launchd") {
                            Task { await install() }
                        }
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
        let r = await CommandemExec.capture(
            commandemPath: model.commandemPath, ["kill", "--all"])
        lastOutput = r.combined
        if r.ok { model.flash("Kill signal sent") }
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
        if r.ok { model.flash("Runner launchd agent installed") }
        loading = false
    }

    static func installArguments(workers: Int, autoExecute: Bool) -> [String] {
        var args = ["runner", "--install"]
        args += ["--workers", "\(LoadoutWorkerPolicy.resolvedCount(override: workers, globalCount: nil))"]
        if autoExecute { args.append("--auto-execute") }
        return args
    }
}
