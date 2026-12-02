import SwiftUI
import UIKit

// FleetView is the agent-fleet monitor: the phone view of `commandem queue` over
// GET /api/queue -- in-flight runs (with their live activity line) polled every
// 3s while visible, recent receipts, and the two brakes (per-run Kill, Stop
// all) via /api/dispatch. Phases, kinds, live lines, and receipts are all
// computed Go-side; the app renders and dispatches, same as the status screen.
struct FleetView: View {
    @EnvironmentObject var api: CommandemAPI
    @EnvironmentObject var reach: ReachabilityModel
    @Environment(\.mobileTheme) private var mobileTheme
    @State private var data: QueueResponse?
    @State private var error: String?
    @State private var loading = true
    @State private var message: String?
    @State private var messageIsError = false
    @State private var killTarget: WebRun?
    @State private var confirmStopAll = false
    @State private var showCompose = false
    @State private var showConduct = false
    @State private var reviewTarget: RunReviewTarget?
    @State private var projects: StatusResponse?
    @State private var idleExpanded = false

    // In-flight = the not-yet-terminal phases the server reports.
    private var inFlight: [WebRun] {
        (data?.runs ?? []).filter { ["queued", "planning", "executing"].contains($0.phase) }
    }
    private var receipts: [Receipt] { data?.receipts ?? [] }

    var body: some View {
        Group {
            if loading && data == nil {
                ProgressView("Loading…")
            } else if data != nil {
                runList
            } else if let error {
                ContentUnavailableView("Couldn't reach Commandem", systemImage: "wifi.exclamationmark",
                                       description: Text(error))
            }
        }
        .navigationTitle("Fleet")
        .navigationBarTitleDisplayMode(.inline)
        .safeAreaInset(edge: .top) {
            VStack(spacing: 8) {
                ReachabilityBanner(state: reach.state, lastReachable: reach.lastReachable,
                                   onRetry: { Task { await retry() } })
                // Shown right where the action was taken (Kill / Stop all /
                // Queue a task), not buried in a Section after every run and
                // receipt row -- a "Kill sent" line at the bottom of a long
                // list could scroll off-screen before anyone saw it.
                if let message {
                    Label(message, systemImage: messageIsError ? "exclamationmark.triangle.fill" : "checkmark.circle")
                        .font(.caption)
                        .foregroundStyle(messageIsError ? .red : .secondary)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 8)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(.ultraThinMaterial)
                        .accessibilityIdentifier("fleet.message")
                }
            }
        }
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button("Conduct a fleet", systemImage: "wand.and.stars") { showConduct = true }
            }
            ToolbarItem(placement: .topBarTrailing) {
                Button("Queue a task", systemImage: "plus") { showCompose = true }
            }
            ToolbarItem(placement: .topBarTrailing) {
                Button("Stop all", systemImage: "stop.circle", role: .destructive) {
                    confirmStopAll = true
                }
                .disabled(inFlight.isEmpty)
            }
        }
        .sheet(isPresented: $showCompose) {
            ComposeTaskView { queuedFor in
                message = "Task queued for \(queuedFor). The runner (or you, at the Mac) executes it."
                Task { await load() }
            }
        }
        .sheet(isPresented: $showConduct) {
            ConductView { count in
                message = "Fleet dispatched (\(count) worker(s)). Watch them above; Kill stops one."
                Task { await load() }
            }
        }
        .sheet(item: $reviewTarget) { target in
            NavigationStack { RunDiffView(target: target) }
        }
        .confirmationDialog("Stop every run?", isPresented: $confirmStopAll, titleVisibility: .visible) {
            Button("Stop all", role: .destructive) { Task { await kill(flags: ["all": "true"]) } }
        } message: {
            Text("Emergency brake: stops every run + the runner.")
        }
        .confirmationDialog("Kill this run?", isPresented: killDialogShown, titleVisibility: .visible,
                            presenting: killTarget) { run in
            Button("Kill \(run.project)", role: .destructive) { Task { await kill(flags: ["run": run.id]) } }
        } message: { _ in
            Text("Stops this worker at its next turn boundary.")
        }
        .navigationDestination(for: Project.self) { ProjectDetailView(project: $0) }
        .refreshable { await load(); projects = try? await api.status() }
        .task { projects = try? await api.status() }
        // .task is cancelled when the view disappears, so the 3s poll loop dies
        // with the screen -- no timer outlives the view.
        .task { await pollLoop() }
    }

    // The fleet's projects, Go-ranked (attention, then active); a project
    // page carries its plan, queue, review and diffs.
    @ViewBuilder
    private var projectSections: some View {
        if let projects {
            let top = projects.visibleAttention + projects.visibleActive
            if !top.isEmpty {
                Section("Projects (\(top.count))") {
                    ForEach(top) { project in projectRow(project) }
                }
            }
            if !projects.visibleIdle.isEmpty {
                Section {
                    if idleExpanded { ForEach(projects.visibleIdle) { projectRow($0) } }
                } header: {
                    Button { withAnimation { idleExpanded.toggle() } } label: {
                        HStack {
                            Text("Idle (\(projects.visibleIdle.count))")
                            Spacer()
                            Image(systemName: idleExpanded ? "chevron.down" : "chevron.right")
                        }
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }

    private func projectRow(_ project: Project) -> some View {
        NavigationLink(value: project) {
            VStack(alignment: .leading, spacing: 2) {
                Text(project.name).font(.body.weight(.medium))
                Text(project.summary).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            }
        }
        .accessibilityIdentifier("fleet.project.\(project.name)")
    }

    private var runList: some View {
        List {
            Section {
                NavigationLink {
                    MobileBotsView()
                } label: {
                    Label(MobileBotsScreen.title, systemImage: "square.stack.3d.up")
                }
                .accessibilityIdentifier("fleet.bots")
            }
            projectSections
            if !inFlight.isEmpty {
                Section(header: Text("In flight (\(inFlight.count))").foregroundStyle(StatusPalette.info(theme: mobileTheme))) {
                    ForEach(inFlight) { run in
                        RunRow(run: run) { killTarget = run }
                    }
                }
            }
            if !receipts.isEmpty {
                Section("Recent") {
                    ForEach(receipts.indices, id: \.self) { i in
                        ReceiptRow(receipt: receipts[i]) { target in
                            reviewTarget = target
                        }
                    }
                }
            }
        }
        .listStyle(.insetGrouped)
        .mobileThemedScrollableBackground()
        .accessibilityIdentifier("fleet.list")
        .overlay { if inFlight.isEmpty && receipts.isEmpty && projects == nil { emptyState } }
    }

    private var emptyState: some View {
        ContentUnavailableView("No agents running", systemImage: "point.3.connected.trianglepath.dotted",
                               description: Text("Launch a fleet from the Mac."))
    }

    // killDialogShown presents the per-run dialog whenever a target is set.
    private var killDialogShown: Binding<Bool> {
        Binding(get: { killTarget != nil }, set: { if !$0 { killTarget = nil } })
    }

    private func pollLoop() async {
        await load()
        while !Task.isCancelled {
            try? await Task.sleep(for: .seconds(3))
            if Task.isCancelled { return }
            await load()
        }
    }

    private func retry() async {
        await reach.refresh(api)
        await load()
    }

    private func load() async {
        do {
            let fresh = try await api.queue()
            // Change-detected: only reassign (and re-render) when the payload
            // actually differs from what's on screen.
            if fresh != data { data = fresh }
            error = nil
        } catch {
            // Keep showing stale data on a failed poll; only surface the error
            // when there's nothing on screen yet.
            if data == nil { self.error = error.localizedDescription }
        }
        loading = false
    }

    private func kill(flags: [String: String]) async {
        message = nil
        messageIsError = false
        do {
            try await api.dispatch(action: "kill", flags: flags)
            message = flags["all"] != nil ? "Stop all sent." : "Kill sent."
            messageIsError = false
            MobileHaptics.notify(.warning)
            await load()
        } catch {
            message = error.localizedDescription
            messageIsError = true
        }
    }
}

struct RunRow: View {
    let run: WebRun
    let onKill: () -> Void
    @Environment(\.mobileTheme) private var mobileTheme

    private var dotColor: Color {
        run.phase == "executing" ? StatusPalette.info(theme: mobileTheme) : StatusPalette.warn(theme: mobileTheme)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 8) {
                Circle().fill(dotColor).frame(width: 8, height: 8)
                Text(run.project).font(.body).fontWeight(.semibold)
                if let kind = run.kind, !kind.isEmpty {
                    Text(kind)
                        .font(.caption2)
                        .padding(.horizontal, 6).padding(.vertical, 1)
                        .background(Capsule().fill(Color.secondary.opacity(0.2)))
                }
                Spacer()
                Button("Kill", systemImage: "xmark.octagon", role: .destructive, action: onKill)
                    .labelStyle(.iconOnly)
                    .buttonStyle(.borderless)
            }
            Text(run.task).font(.caption).foregroundStyle(.secondary).lineLimit(2)
            if let live = run.live, !live.isEmpty {
                Text(live).font(.caption2).foregroundStyle(.secondary).italic().lineLimit(1)
            }
            if let tok = run.outTokens, tok > 0 {
                Text(tokenLabel(tok)).font(.caption2).foregroundStyle(.tertiary)
            }
        }
        .padding(.vertical, 2)
    }
}

struct ReceiptRow: View {
    let receipt: Receipt
    let onReview: (RunReviewTarget) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 8) {
                Text(receipt.project ?? "?").font(.body).fontWeight(.medium)
                if let reason = receipt.reason, !reason.isEmpty {
                    Text(reason).font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                if let d = receipt.finishedDate {
                    Text(d, style: .relative).font(.caption2).foregroundStyle(.secondary)
                }
            }
            if let branch = receipt.branch, !branch.isEmpty {
                Text(branch + (receipt.diffStat.map { "  " + $0 } ?? ""))
                    .font(.caption).foregroundStyle(.secondary).lineLimit(1)
                if let project = receipt.project, !project.isEmpty {
                    Button("Review changes", systemImage: "doc.text.magnifyingglass") {
                        onReview(RunReviewTarget(project: project, branch: branch))
                    }
                    .font(.caption.weight(.semibold))
                    .buttonStyle(.borderless)
                }
            }
            if let cost = receipt.costUSD, cost > 0 {
                Text(String(format: "$%.2f", cost)).font(.caption2).foregroundStyle(.tertiary)
            }
        }
        .padding(.vertical, 2)
    }
}

struct RunDiffView: View {
    @Environment(\.mobileTheme) private var mobileTheme
    let target: RunReviewTarget
    @EnvironmentObject var api: CommandemAPI
    @Environment(\.dismiss) private var dismiss
    @State private var response: RunDiffResponse?
    @State private var error: String?

    var body: some View {
        Group {
            if let response {
                ScrollView([.vertical, .horizontal]) {
                    Text(response.diff.isEmpty ? "No branch changes." : response.diff)
                        .font(.system(.caption, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding()
                }
                .safeAreaInset(edge: .top) {
                    VStack(alignment: .leading, spacing: 3) {
                        Text(response.branch).font(.caption.monospaced()).lineLimit(1)
                        Text(response.stat.isEmpty ? "No changes" : response.stat)
                            .font(.caption2).foregroundStyle(.secondary)
                        if response.truncated {
                            Text("Diff capped at 512 KB. Review the remainder on the Mac.")
                                .font(.caption2).foregroundStyle(StatusPalette.warn(theme: mobileTheme))
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(10)
                    .background(mobileTheme.map { Color(hex: $0.surfaces.elevated) } ?? Color(.secondarySystemBackground))
                }
            } else if let error {
                ContentUnavailableView(
                    "Couldn't load changes", systemImage: "doc.text.magnifyingglass",
                    description: Text(error))
            } else {
                ProgressView("Loading changes…")
            }
        }
        .navigationTitle(target.project)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } }
            if error != nil {
                ToolbarItem(placement: .bottomBar) {
                    Button("Retry", systemImage: "arrow.clockwise") { Task { await load() } }
                }
            }
        }
        .task { await load() }
    }

    private func load() async {
        error = nil
        do { response = try await api.runDiff(project: target.project, branch: target.branch) }
        catch { self.error = error.localizedDescription }
    }
}

private func tokenLabel(_ n: Int64) -> String {
    n >= 1000 ? String(format: "%.1fk tokens", Double(n) / 1000) : "\(n) tokens"
}

// ComposeTaskView is the phone's "push new work" sheet: pick a project, write
// (or DICTATE, via the keyboard mic) a task, and STAGE it with `enqueue` --
// which creates a durable queued AgentRun and executes nothing. That is the
// deliberate safety rung: the runner still runs only when the user starts it,
// so a phone (or a stolen token) can stage work but never silently run it.
struct ComposeTaskView: View {
    @EnvironmentObject var api: CommandemAPI
    @Environment(\.dismiss) private var dismiss
    let onQueued: (String) -> Void

    @State private var projects: [String] = []
    @State private var selected = ""
    @State private var task = ""
    @State private var sending = false
    @State private var error: String?
    @State private var projectsError: String?
    @State private var loadingProjects = false

    var body: some View {
        NavigationStack {
            Form {
                Section("Project") {
                    if let projectsError, projects.isEmpty {
                        VStack(alignment: .leading, spacing: 6) {
                            Label(projectsError, systemImage: "exclamationmark.triangle.fill")
                                .font(.callout).foregroundStyle(.red)
                            Button("Retry") { Task { await loadProjects() } }
                                .buttonStyle(.bordered)
                        }
                    } else if projects.isEmpty {
                        ProgressView()
                    } else {
                        Picker("Project", selection: $selected) {
                            ForEach(projects, id: \.self) { Text($0).tag($0) }
                        }
                        .pickerStyle(.navigationLink)
                    }
                }
                Section("Task") {
                    TextField("What should the agent do? Tap the mic to dictate.",
                              text: $task, axis: .vertical)
                        .lineLimit(3...8)
                }
                if let error {
                    Section { Text(error).font(.callout).foregroundStyle(.red) }
                }
                Section {
                    Button {
                        Task { await queue() }
                    } label: {
                        if sending { ProgressView() } else { Text("Queue task") }
                    }
                    .disabled(sending || selected.isEmpty
                        || task.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                } footer: {
                    Text("Staged only: nothing runs until the runner is started (or you approve it at the Mac).")
                }
            }
            .mobileThemedScrollableBackground()
            .navigationTitle("Queue a task")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
            }
            .task { await loadProjects() }
        }
    }

    private func loadProjects() async {
        guard projects.isEmpty, !loadingProjects else { return }
        loadingProjects = true
        defer { loadingProjects = false }
        do {
            let s = try await api.status()
            // Attention first (most likely targets), then the rest.
            let names = (s.attention + s.active + s.idle).map(\.name)
            projects = names
            if selected.isEmpty, let first = names.first { selected = first }
            projectsError = nil
        } catch {
            // A silently-swallowed error here left the ProgressView spinning
            // forever with no way out; surface it with a Retry instead.
            projectsError = error.localizedDescription
        }
    }

    private func queue() async {
        sending = true
        defer { sending = false }
        error = nil
        do {
            try await api.dispatch(action: "enqueue", project: selected,
                                   flags: ["task": task.trimmingCharacters(in: .whitespacesAndNewlines)])
            onQueued(selected)
            MobileHaptics.notify(.success)
            dismiss()
        } catch {
            self.error = error.localizedDescription
        }
    }
}

// ConductView is the phone's conductor: dictate/type ONE goal, preview the
// LLM-tailored per-project plan, and dispatch the fleet -- with the same
// plan-binding guarantee as the Mac (the server executes EXACTLY the
// previewed assigns; it refuses a bare goal). Workers then appear live in the
// fleet list; per-run Kill and Stop all apply to them like any other run.
struct ConductView: View {
    @EnvironmentObject var api: CommandemAPI
    @Environment(\.dismiss) private var dismiss
    let onDispatched: (Int) -> Void

    @State private var goal = ""
    @State private var groups: [GroupInfo] = []
    @State private var scope = ""   // "" = All, else a group name
    @State private var plan: [ConductAssign] = []
    @State private var planning = false
    @State private var dispatching = false
    @State private var confirmDispatch = false
    @State private var error: String?

    var body: some View {
        NavigationStack {
            Form {
                Section("Goal") {
                    TextField("What should the fleet do? Tap the mic to dictate.",
                              text: $goal, axis: .vertical)
                        .lineLimit(2...6)
                        .disabled(planning || dispatching)
                    if !groups.isEmpty {
                        Picker("Scope", selection: $scope) {
                            Text("All projects").tag("")
                            ForEach(groups) { g in
                                Text("\((g.emoji.map { $0 + " " } ?? ""))\(g.name) (\(g.projects))").tag(g.name)
                            }
                        }
                        .disabled(planning || dispatching)
                        .onChange(of: scope) { _, _ in plan = [] } // a new scope invalidates the previewed plan
                    }
                }
                if plan.isEmpty {
                    Section {
                        Button {
                            Task { await preview() }
                        } label: {
                            if planning {
                                HStack(spacing: 8) { ProgressView(); Text("Planning (the conductor is thinking)…") }
                            } else {
                                Text("Preview plan")
                            }
                        }
                        .disabled(planning || goal.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    } footer: {
                        Text("Preview spends one small model call on the Mac to tailor a task per relevant project. Nothing executes.")
                    }
                } else {
                    Section("Plan (\(plan.count) project(s))") {
                        ForEach(plan) { a in
                            VStack(alignment: .leading, spacing: 2) {
                                Text(a.project).font(.body).fontWeight(.semibold)
                                Text(a.task).font(.caption).foregroundStyle(.secondary)
                            }
                        }
                    }
                    Section {
                        Button {
                            confirmDispatch = true
                        } label: {
                            if dispatching {
                                HStack(spacing: 8) { ProgressView(); Text("Dispatching…") }
                            } else {
                                Text("Dispatch fleet (\(plan.count))").fontWeight(.semibold)
                            }
                        }
                        .disabled(dispatching)
                        Button("Re-plan", role: .cancel) { plan = [] }
                            .disabled(dispatching)
                    } footer: {
                        Text("Executes EXACTLY this plan: isolated worktree agents, egress denylist, turn + budget caps, changes on branches you review at the Mac.")
                    }
                }
                if let error {
                    Section { Text(error).font(.callout).foregroundStyle(.red) }
                }
            }
            .mobileThemedScrollableBackground()
            .navigationTitle("Conduct a fleet")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
            }
            .task { groups = (try? await api.groups()) ?? [] }
            .confirmationDialog("Dispatch \(plan.count) autonomous worker(s)?",
                                isPresented: $confirmDispatch, titleVisibility: .visible) {
                Button("Dispatch fleet", role: .destructive) { Task { await dispatch() } }
            } message: {
                Text("The approved plan runs as-is on the Mac. You can Kill any worker from the fleet list.")
            }
        }
    }

    private func preview() async {
        planning = true
        defer { planning = false }
        error = nil
        do {
            plan = try await api.conductPlan(goal: goal.trimmingCharacters(in: .whitespacesAndNewlines),
                                             group: scope)
            if plan.isEmpty { error = "The conductor assigned no projects for this goal." }
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func dispatch() async {
        dispatching = true
        defer { dispatching = false }
        error = nil
        do {
            try await api.conductExecute(goal: goal.trimmingCharacters(in: .whitespacesAndNewlines),
                                         group: scope, assigns: plan)
            onDispatched(plan.count)
            dismiss()
        } catch {
            self.error = error.localizedDescription
        }
    }
}
