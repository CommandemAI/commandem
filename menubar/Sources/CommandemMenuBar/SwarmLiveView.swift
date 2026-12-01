import AppKit
import SwiftUI
import UniformTypeIdentifiers

// SwarmLiveView is the Swarms tab's detail pane (S14, docs/
// design-swarms-workspace.md sections 5 + 9): the selected swarm rendered
// as ONE document (SwarmLiveDoc, which decorates SwarmListDoc's own
// detail builder with per-worker link runs) under a small, fixed SwiftUI
// control bar. Per the design's affordance ledger, the control bar is the
// ONLY SwiftUI chrome here -- everything per-worker (open a run, steer,
// kill, budget, remove a pending worker) is a link run inside the document,
// routed through `.environment(\.openURL, ...)` the way SwarmListDocView's
// own name-link already is.
//
// POLLING STAYS WITH THE CALLER (FleetAreaView): this view takes an
// ALREADY-FETCHED record/report rather than running its own `.task` loop,
// so there is exactly one `swarm show`/`swarm report` poll per selected
// swarm, not two competing ones. `onMutated` is called right after a
// mutating control succeeds so the caller can refresh immediately instead
// of waiting for its next poll tick.
//
// EVERY MUTATING CONTROL DEFERS TO THE CLI: no control here re-derives a
// refusal reason (e.g. "swarm is terminal", "above the authorized caps") --
// it issues the call and, on failure, flashes the CLI's own first stderr/
// stdout line verbatim (CommandemModel.runCaptured / SwarmsModel.
// controlErrorSummary). The one gating this view DOES do -- showing [Remove]
// only for a pending worker, [Steer]/[Kill]/[Budget] only for a launched
// worker whose run is still in flight -- is SwarmLiveDoc's documented
// RENDER decision (which link labels make sense to offer), not a second
// copy of the CLI's authority checks.
struct SwarmLiveView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    let swarmID: String?
    let record: SwarmsModel.Record?
    let report: SwarmsModel.Report?
    var onMutated: () -> Void = {}

    /// Injected for snapshot/tests: supplying a fixed `now` keeps age/
    /// duration text deterministic (SwarmListDoc's own `now:` convention).
    var now: Date = Date()

    private var displayName: String {
        let n = record?.displayName ?? report?.displayName
        return (n?.isEmpty == false ? n! : nil) ?? swarmID ?? "squadron"
    }

    private var currentCaps: SwarmsModel.Caps? { record?.caps }
    private var currentSpend: SwarmsModel.WorkerCounts? { report?.totals }

    /// Pre-fills a budget field with a Double's LOCALE-INDEPENDENT text
    /// (never `String(format:)`, which formats through the current locale
    /// and can emit a comma decimal separator -- this string round-trips
    /// straight into `budgetArgs` and on to Go's float64 parser, which
    /// only ever accepts a period). Drops a trailing ".0" for a whole
    /// number so a pre-filled "8" doesn't read as an odd "8.0" default.
    private static func prefill(_ value: Double) -> String {
        var s = String(value)
        if s.hasSuffix(".0") { s.removeLast(2) }
        return s
    }

    // One Identifiable state per sheet kind so `.sheet(item:)` naturally
    // covers both the control bar's "all" form and a per-worker link's
    // "one worker" form without a second pair of bool/data @State.
    private struct SteerSheetState: Identifiable {
        let id = UUID()
        let worker: String? // nil = every live worker ("Steer all")
        var text: String = ""
    }
    private struct BudgetSheetState: Identifiable {
        let id = UUID()
        let worker: String? // nil = every live worker + pending defaults
        var maxTurns: String
        var maxBudgetUSD: String
    }

    @State private var steerSheet: SteerSheetState?
    @State private var budgetSheet: BudgetSheetState?
    @State private var addSheetOpen = false
    @State private var addProject = ""
    @State private var addTask = ""
    @State private var addVerify = ""
    @State private var openRunID: String?

    var body: some View {
        let _ = RenderWatch.tick("SwarmLiveView", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            if swarmID != nil {
                controlBar
                Divider()
            }
            ScrollView {
                Text(SwarmLiveDoc.docText(record: record, report: report, now: now))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(Space.md)
            }
            .environment(\.openURL, OpenURLAction { url in handleLink(url) })
        }
        .sheet(item: $steerSheet) { state in steerSheetView(state) }
        .sheet(item: $budgetSheet) { state in budgetSheetView(state) }
        .sheet(isPresented: $addSheetOpen) { addSheetView }
        .sheet(isPresented: Binding(get: { openRunID != nil }, set: { if !$0 { openRunID = nil } })) {
            if let openRunID { ReplayView(model: model, runID: openRunID) }
        }
    }

    // MARK: control bar

    private var controlBar: some View {
        HStack(spacing: Space.sm) {
            Button(role: .destructive) { stopAll() } label: {
                Label("Stop this squadron", systemImage: "stop.fill")
            }
            .help("Marks the squadron stopping:\nno further pending worker starts,\n"
                + "and every live worker halts at its next turn boundary.\n\nNo confirmation -- this is the brake.")

            Button { steerSheet = SteerSheetState(worker: nil) } label: {
                Label("Steer all…", systemImage: "megaphone")
            }
            .help("Send an operator note to every live worker.")

            Button {
                budgetSheet = BudgetSheetState(worker: nil,
                    maxTurns: currentCaps?.max_turns.map(String.init) ?? "",
                    maxBudgetUSD: currentCaps?.max_budget_usd.map { Self.prefill($0) } ?? "")
            } label: {
                Label("Budget…", systemImage: "gauge")
            }
            .help("Change the per-worker turn/budget cap for every live worker, and the default for any pending one.")

            Button { addSheetOpen = true } label: {
                Label("Add worker…", systemImage: "plus")
            }
            .help("Add a new pending worker to this squadron.\n\nOnly takes effect while the squadron's launcher is alive\nand the squadron isn't stopping or finished.")

            Spacer()

            Button { exportReport() } label: {
                Label("Export", systemImage: "square.and.arrow.up")
            }
            .help("Save this squadron's report as a Markdown file.")
        }
        .buttonStyle(.bordered)
        .controlSize(.small)
        .padding(Space.sm)
    }

    // MARK: per-worker link routing

    private func handleLink(_ url: URL) -> OpenURLAction.Result {
        guard let hit = SwarmLiveDoc.parseWorkerAction(url) else { return LinkOpen.openURLResult(url) }
        switch hit.action {
        case .openRun:
            if let rid = runID(for: hit.worker) { openRunID = rid }
        case .steer:
            steerSheet = SteerSheetState(worker: hit.worker)
        case .budget:
            budgetSheet = BudgetSheetState(worker: hit.worker,
                maxTurns: currentCaps?.max_turns.map(String.init) ?? "",
                maxBudgetUSD: currentCaps?.max_budget_usd.map { Self.prefill($0) } ?? "")
        case .kill:
            killWorker(hit.worker)
        case .remove:
            removeWorker(hit.worker)
        }
        return .handled
    }

    private func runID(for workerID: String) -> String? {
        if let w = report?.workers?.first(where: { $0.id == workerID }), let r = w.run_id, !r.isEmpty { return r }
        if let w = record?.workers?.first(where: { $0.id == workerID }), let r = w.run_id, !r.isEmpty { return r }
        return nil
    }

    // MARK: actions

    private func stopAll() {
        guard let swarmID else { return }
        model.runCaptured(SwarmsModel.stopArgs(swarmID), path: model.commandemPath,
            success: "Squadron stop requested", failure: "Stop failed", onSuccess: onMutated)
    }

    private func killWorker(_ worker: String) {
        guard let swarmID else { return }
        model.runCaptured(SwarmsModel.killArgs(swarmID, worker: worker), path: model.commandemPath,
            success: "Worker \(worker) killed", failure: "Kill failed", onSuccess: onMutated)
    }

    private func removeWorker(_ worker: String) {
        guard let swarmID else { return }
        model.runCaptured(SwarmsModel.removeArgs(swarmID, worker: worker), path: model.commandemPath,
            success: "Removed pending worker \(worker)", failure: "Remove failed", onSuccess: onMutated)
    }

    private func sendSteer(_ state: SteerSheetState) {
        guard let swarmID else { return }
        let message = state.text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !message.isEmpty else { return }
        model.runCaptured(SwarmsModel.steerArgs(swarmID, worker: state.worker, message: message), path: model.commandemPath,
            success: state.worker == nil ? "Note staged for every live worker" : "Note staged for \(state.worker!)",
            failure: "Steer failed", onSuccess: onMutated)
        steerSheet = nil
    }

    private func applyBudget(_ state: BudgetSheetState) {
        guard let swarmID else { return }
        let turns = state.maxTurns.trimmingCharacters(in: .whitespacesAndNewlines)
        let usd = state.maxBudgetUSD.trimmingCharacters(in: .whitespacesAndNewlines)
        let turnsArg = (Int(turns) != nil) ? turns : nil
        let usdArg = (Double(usd) != nil) ? usd : nil
        guard turnsArg != nil || usdArg != nil else { return }
        model.runCaptured(SwarmsModel.budgetArgs(swarmID, worker: state.worker, maxBudgetUSD: usdArg, maxTurns: turnsArg),
            path: model.commandemPath,
            success: "Caps updated", failure: "Budget failed", onSuccess: onMutated)
        budgetSheet = nil
    }

    private func submitAdd() {
        guard let swarmID else { return }
        let project = addProject.trimmingCharacters(in: .whitespacesAndNewlines)
        let task = addTask.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !project.isEmpty, !task.isEmpty else { return }
        let verify = addVerify.trimmingCharacters(in: .whitespacesAndNewlines)
        model.runCaptured(SwarmsModel.addArgs(swarmID, project: project, task: task, verify: verify.isEmpty ? nil : verify),
            path: model.commandemPath,
            success: "Added pending worker for \(project)", failure: "Add failed", onSuccess: onMutated)
        addSheetOpen = false
        addProject = ""; addTask = ""; addVerify = ""
    }

    private func exportReport() {
        guard let swarmID else { return }
        let panel = NSSavePanel()
        panel.nameFieldStringValue = "\(displayName)-report.md"
        if let mdType = UTType(filenameExtension: "md") { panel.allowedContentTypes = [mdType] }
        guard panel.runModal() == .OK, let url = panel.url else { return }
        Task {
            let r = await CommandemExec.capture(commandemPath: model.commandemPath, SwarmsModel.reportMarkdownArgs(swarmID))
            guard r.ok else {
                model.flash("Export failed: \(SwarmsModel.controlErrorSummary(r).prefix(90))")
                return
            }
            do {
                try r.output.write(to: url, atomically: true, encoding: .utf8)
                model.flash("Exported report")
            } catch {
                model.flash("Export failed: \(error.localizedDescription)")
            }
        }
    }

    // MARK: sheets

    @ViewBuilder private func steerSheetView(_ state: SteerSheetState) -> some View {
        SwarmSteerSheet(
            title: state.worker == nil ? "Steer all live workers" : "Steer worker \(state.worker!)",
            text: Binding(get: { steerSheet?.text ?? state.text },
                          set: { steerSheet?.text = $0 }),
            onCancel: { steerSheet = nil },
            onSend: { sendSteer(steerSheet ?? state) })
    }

    @ViewBuilder private func budgetSheetView(_ state: BudgetSheetState) -> some View {
        SwarmBudgetSheet(
            title: state.worker == nil ? "Budget: every live worker" : "Budget: worker \(state.worker!)",
            maxTurns: Binding(get: { budgetSheet?.maxTurns ?? state.maxTurns },
                              set: { budgetSheet?.maxTurns = $0 }),
            maxBudgetUSD: Binding(get: { budgetSheet?.maxBudgetUSD ?? state.maxBudgetUSD },
                                  set: { budgetSheet?.maxBudgetUSD = $0 }),
            currentSpend: currentSpend,
            onCancel: { budgetSheet = nil },
            onApply: { applyBudget(budgetSheet ?? state) })
    }

    private var addSheetView: some View {
        SwarmAddWorkerSheet(project: $addProject, task: $addTask, verify: $addVerify,
            onCancel: { addSheetOpen = false; addProject = ""; addTask = ""; addVerify = "" },
            onAdd: submitAdd)
    }
}

// MARK: - sheets (small, self-contained forms; the mutating call + its
// error handling lives on SwarmLiveView so every sheet below is pure UI)

private struct SwarmSteerSheet: View {
    let title: String
    @Binding var text: String
    let onCancel: () -> Void
    let onSend: () -> Void
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            Text(title).font(.title3).bold()
            Text("This note is delivered as an [operator] message at each targeted worker's next "
                + "turn boundary, and counts as a turn for that worker. It expires after 2 hours if "
                + "undelivered.")
                .font(.caption).foregroundStyle(.secondary)
            TextEditor(text: $text).frame(height: 100)
                .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator))
            HStack {
                Spacer()
                Button("Cancel") { onCancel(); dismiss() }.keyboardShortcut(.cancelAction)
                Button("Send") { onSend(); dismiss() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
        }
        .padding().frame(width: 420)
    }
}

private struct SwarmBudgetSheet: View {
    let title: String
    @Binding var maxTurns: String
    @Binding var maxBudgetUSD: String
    let currentSpend: SwarmsModel.WorkerCounts?
    let onCancel: () -> Void
    let onApply: () -> Void
    @Environment(\.dismiss) private var dismiss

    private var canApply: Bool {
        let t = maxTurns.trimmingCharacters(in: .whitespacesAndNewlines)
        let u = maxBudgetUSD.trimmingCharacters(in: .whitespacesAndNewlines)
        return (!t.isEmpty && Int(t) != nil) || (!u.isEmpty && Double(u) != nil)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            Text(title).font(.title3).bold()
            if let spend = currentSpend {
                Text(String(format: "Spent so far (%@): $%.4f  ·  %d turn(s)",
                            spend.cost_label ?? "estimate", spend.cost_usd ?? 0, spend.turns ?? 0))
                    .font(.caption).foregroundStyle(.secondary)
            }
            Text("Applies at the next turn boundary; an in-flight turn can still overshoot. A running "
                + "worker never exceeds the caps this squadron was launched with -- the CLI refuses a raise "
                + "above that ceiling, naming it.")
                .font(.caption2).foregroundStyle(.secondary)
            LabeledContent("Max turns") { TextField("unchanged", text: $maxTurns).textFieldStyle(.roundedBorder) }
            LabeledContent("Max budget (USD)") { TextField("unchanged", text: $maxBudgetUSD).textFieldStyle(.roundedBorder) }
            HStack {
                Spacer()
                Button("Cancel") { onCancel(); dismiss() }.keyboardShortcut(.cancelAction)
                Button("Apply") { onApply(); dismiss() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(!canApply)
            }
        }
        .padding().frame(width: 380)
    }
}

private struct SwarmAddWorkerSheet: View {
    @Binding var project: String
    @Binding var task: String
    @Binding var verify: String
    let onCancel: () -> Void
    let onAdd: () -> Void
    @Environment(\.dismiss) private var dismiss

    private var canAdd: Bool {
        !project.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            && !task.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            Text("Add worker").font(.title3).bold()
            Text("Only takes effect while this squadron's launcher is alive and the squadron isn't stopping "
                + "or finished -- the CLI refuses otherwise, naming the reason.")
                .font(.caption).foregroundStyle(.secondary)
            LabeledContent("Project") { TextField("exact name or unique pattern", text: $project).textFieldStyle(.roundedBorder) }
            Text("Task").font(.caption).foregroundStyle(.secondary)
            TextEditor(text: $task).frame(height: 90)
                .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(.separator))
            LabeledContent("Verify (optional)") { TextField("completion gate command", text: $verify).textFieldStyle(.roundedBorder) }
            HStack {
                Spacer()
                Button("Cancel") { onCancel(); dismiss() }.keyboardShortcut(.cancelAction)
                Button("Add") { onAdd(); dismiss() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(!canAdd)
            }
        }
        .padding().frame(width: 420)
    }
}
