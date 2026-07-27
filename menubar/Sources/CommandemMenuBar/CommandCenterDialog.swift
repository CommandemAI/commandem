import SwiftUI

// CommandCenterView is the cross-project broadcast console: run a shell command
// across projects (shells `commandem exec`) and, plan-only, queue an agent task to
// a group (shells `commandem enqueue --group`). It owns no logic -- the Go core
// does the selection, parallel fan-out, redaction, and guardrails; this view is
// the clickable surface for the command-center aspect.
struct CommandCenterView: View {
    let model: CommandemModel
    @Environment(\.dismiss) private var dismiss

    enum Scope: String, CaseIterable, Identifiable {
        case all = "All", group = "Group", tag = "Tag", pattern = "Name"
        var id: String { rawValue }
    }

    @State private var scope: Scope = .all
    @State private var scopeValue = ""
    @State private var command = "git status -s"
    @State private var running = false
    @State private var targets: [String] = []
    @State private var results: [ExecResult] = []
    @State private var summary = ""
    @State private var lastError = ""

    // Plan-only task broadcast.
    @State private var task = ""
    @State private var taskGroup = ""
    @State private var queuing = false

    // Cross-project agent broadcast (orchestrate --goal).
    enum OrchScope: String, CaseIterable, Identifiable {
        case group = "Group", all = "All projects"
        var id: String { rawValue }
    }
    @State private var orchScope: OrchScope = .group
    @State private var orchGroup = ""
    @State private var goal = ""
    @State private var fanout = 3
    @State private var orchTargets: [String] = []
    @State private var orchResults: [OrchestrateResult] = []
    @State private var orchCost = 0.0
    @State private var orchRunning = false
    @State private var orchError = ""
    @State private var confirmRun = false

    var body: some View {
        let _ = RenderWatch.tick("CommandCenterView")
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Label("Broadcast", systemImage: "square.stack.3d.up")
                    .font(.title2).bold()
                Spacer()
                Button("Close") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            Divider()

            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    runCommandSection
                    Divider()
                    broadcastTaskSection
                    Divider()
                    orchestrateSection
                }
                .padding()
            }
        }
        .frame(minWidth: 640, idealWidth: 720, minHeight: 560, idealHeight: 640)
    }

    // The distinct group names across the registry, derived from the live
    // snapshot (each project carries its group). Powers the group PICKERS below
    // so you choose a real group instead of typing its exact name.
    private var availableGroups: [String] {
        Set(model.projects.compactMap { model.effectiveGroup($0) }
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .filter { !$0.isEmpty }).sorted()
    }

    // A group chooser: a Picker of the real groups, or a plain text field when
    // no groups exist yet (so the surface still works before any are created).
    @ViewBuilder private func groupPicker(_ selection: Binding<String>,
                                          width: CGFloat = 180) -> some View {
        if availableGroups.isEmpty {
            TextField("group", text: selection)
                .textFieldStyle(.roundedBorder).frame(maxWidth: width)
        } else {
            Picker("", selection: selection) {
                Text("Select group…").tag("")
                ForEach(availableGroups, id: \.self) { Text($0).tag($0) }
            }
            .labelsHidden().frame(maxWidth: width)
        }
    }

    // MARK: run a command across projects

    private var runCommandSection: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Run a command across projects")
                .font(.headline)
            Text("Runs in each selected project in parallel; output is secret-redacted. `commandem exec`.")
                .font(.caption).foregroundStyle(.secondary)

            HStack(spacing: Space.sm) {
                Picker("", selection: $scope) {
                    ForEach(Scope.allCases) { Text($0.rawValue).tag($0) }
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .frame(width: 260)
                if scope == .group {
                    groupPicker($scopeValue, width: 200)
                } else if scope != .all {
                    TextField(scopePlaceholder, text: $scopeValue)
                        .textFieldStyle(.roundedBorder)
                        .frame(maxWidth: 200)
                }
                Spacer()
            }

            HStack(spacing: Space.sm) {
                Text("$").font(.system(.body, design: .monospaced)).foregroundStyle(.secondary)
                TextField("command, e.g. git status -s", text: $command)
                    .textFieldStyle(.roundedBorder)
                    .font(.system(.body, design: .monospaced))
                    .onSubmit { Task { await run(dryRun: false) } }
            }

            HStack(spacing: Space.md) {
                Button("Preview targets") { Task { await run(dryRun: true) } }
                    .disabled(running || !scopeReady)
                Button("Run") { Task { await run(dryRun: false) } }
                    .keyboardShortcut(.defaultAction)
                    .disabled(running || command.trimmingCharacters(in: .whitespaces).isEmpty || !scopeReady)
                if running { ProgressView().controlSize(.small) }
                if !summary.isEmpty { Text(summary).font(.caption).foregroundStyle(.secondary) }
                Spacer()
            }

            if !lastError.isEmpty {
                Text(lastError).font(.caption).foregroundStyle(.red)
            }
            if !targets.isEmpty {
                Text("Would run in: " + targets.joined(separator: ", "))
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            ForEach(results) { r in resultRow(r) }
        }
    }

    private func resultRow(_ r: ExecResult) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 6) {
                Circle().fill(r.ok ? StatusPalette.good : StatusPalette.bad)
                    .frame(width: 7, height: 7)
                Text(r.project).font(.callout.weight(.semibold))
                Text(r.statusLabel).font(.caption).foregroundStyle(.secondary)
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

    // MARK: queue a plan-only task to a group

    private var broadcastTaskSection: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Queue a task to a group")
                .font(.headline)
            Text("Queues the SAME task (plan-only) for every project in the group. Nothing runs until the runner is started. `commandem enqueue --group`.")
                .font(.caption).foregroundStyle(.secondary)
            HStack(spacing: Space.sm) {
                groupPicker($taskGroup, width: 160)
                TextField("task, e.g. bump deps and run tests", text: $task)
                    .textFieldStyle(.roundedBorder)
                Button("Queue (plan-only)") { Task { await queueTask() } }
                    .disabled(queuing
                              || task.trimmingCharacters(in: .whitespaces).isEmpty
                              || taskGroup.trimmingCharacters(in: .whitespaces).isEmpty)
                if queuing { ProgressView().controlSize(.small) }
            }
        }
    }

    // MARK: run a goal across projects (agents)

    private var orchestrateSection: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 6) {
                Image(systemName: "wave.3.forward")
                Text("Broadcast a goal").font(.headline)
                Text("unattended fleet, one worktree each").font(.headline).foregroundStyle(.secondary)
            }
            Text("Broadcasts ONE goal to each selected project as an UNATTENDED autopilot run in its own git worktree. Preview the targets first; each run lands on a branch you review before merge. `commandem orchestrate --goal`.")
                .font(.caption).foregroundStyle(.secondary)

            HStack(spacing: Space.sm) {
                Picker("", selection: $orchScope) {
                    ForEach(OrchScope.allCases) { Text($0.rawValue).tag($0) }
                }
                .pickerStyle(.segmented).labelsHidden().frame(width: 240)
                if orchScope == .group {
                    groupPicker($orchGroup, width: 160)
                }
                Spacer()
                Stepper("fan-out \(fanout)", value: $fanout, in: 1...6).frame(width: 140)
            }

            TextField("goal, e.g. add a CI badge and fix lint", text: $goal)
                .textFieldStyle(.roundedBorder)

            HStack(spacing: Space.md) {
                Button("Preview targets") { Task { await previewOrch() } }
                    .disabled(orchRunning || !orchScopeReady || goal.trimmingCharacters(in: .whitespaces).isEmpty)
                if !orchTargets.isEmpty {
                    Button("Broadcast (\(orchTargets.count))") { confirmRun = true }
                        .disabled(orchRunning)
                }
                if orchRunning {
                    ProgressView().controlSize(.small)
                    Button("Stop (kill)", role: .destructive) { Task { await stopOrch() } }
                }
                Spacer()
                if orchCost > 0 {
                    Text(String(format: "~$%.2f", orchCost)).font(.caption).foregroundStyle(.secondary)
                }
            }

            if !orchError.isEmpty {
                Text(orchError).font(.caption).foregroundStyle(.red)
            }
            if !orchTargets.isEmpty && orchResults.isEmpty {
                Text("Targets (\(orchTargets.count)): " + orchTargets.joined(separator: ", "))
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            ForEach(orchResults) { r in orchResultRow(r) }
        }
        .confirmationDialog("Broadcast to \(orchTargets.count) projects?",
                            isPresented: $confirmRun, titleVisibility: .visible) {
            Button("Broadcast (\(orchTargets.count))", role: .destructive) { Task { await runOrch() } }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Each project gets an autopilot run that auto-approves tools (under the egress denylist) and spends Claude quota. Changes land on a branch per repo for you to review before merge. Stop anytime with the kill button.")
        }
    }

    private func orchResultRow(_ r: OrchestrateResult) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 6) {
                Circle().fill(r.ok ? StatusPalette.good : StatusPalette.warn)
                    .frame(width: 7, height: 7)
                Text(r.project).font(.callout.weight(.semibold))
                Text(r.statusLabel).font(.caption).foregroundStyle(.secondary)
            }
            if let b = r.branch, !b.isEmpty {
                Text("branch \(b) \(r.diffstat ?? "")")
                    .font(.system(.caption, design: .monospaced)).foregroundStyle(.secondary)
            }
            if let n = r.note, !n.isEmpty {
                Text(n).font(.caption).foregroundStyle(.orange)
            }
        }
    }

    // MARK: actions

    private var scopeReady: Bool {
        scope == .all || !scopeValue.trimmingCharacters(in: .whitespaces).isEmpty
    }
    private var scopePlaceholder: String {
        switch scope {
        case .group: return "group name"
        case .tag: return "tag"
        case .pattern: return "name contains..."
        case .all: return ""
        }
    }

    private func execArgs(dryRun: Bool) -> [String] {
        var a = ["exec"]
        switch scope {
        case .all: a.append("--all")
        case .group: a += ["--group", scopeValue.trimmingCharacters(in: .whitespaces)]
        case .tag: a += ["--tag", scopeValue.trimmingCharacters(in: .whitespaces)]
        case .pattern: a.append(scopeValue.trimmingCharacters(in: .whitespaces))
        }
        a.append(command)
        a.append(dryRun ? "--dry-run" : "--yes")
        a.append("--json")
        return a
    }

    private func run(dryRun: Bool) async {
        running = true
        lastError = ""; targets = []; results = []; summary = ""
        defer { running = false }
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, execArgs(dryRun: dryRun))
        guard let data = r.output.data(using: .utf8) else {
            lastError = "no output"; return
        }
        if dryRun {
            if let env = try? JSONDecoder().decode(DryRunEnvelope.self, from: data) {
                targets = env.projects
                if targets.isEmpty { lastError = "no matching projects" }
            } else { lastError = r.ok ? "couldn't parse targets" : "exec exited \(r.exitCode)" }
            return
        }
        guard let env = try? JSONDecoder().decode(ExecEnvelope.self, from: data) else {
            lastError = r.combined.isEmpty ? "exec exited \(r.exitCode)" : firstLine(r.combined)
            return
        }
        results = env.results
        summary = "\(env.count - env.failed)/\(env.count) ok"
        model.flash("Ran in \(env.count) project(s): \(summary)")
    }

    private func queueTask() async {
        queuing = true
        defer { queuing = false }
        let g = taskGroup.trimmingCharacters(in: .whitespaces)
        let t = task.trimmingCharacters(in: .whitespaces)
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, ["enqueue", "--group", g, t])
        if r.ok {
            model.flash("Queued plan-only task for group \(g) (review with queue)")
            task = ""
        } else {
            model.flash("enqueue failed: \(firstLine(r.combined))")
        }
    }

    private func firstLine(_ s: String) -> String {
        s.split(separator: "\n").first.map(String.init) ?? s
    }

    // MARK: orchestrate actions

    private var orchScopeReady: Bool {
        orchScope == .all || !orchGroup.trimmingCharacters(in: .whitespaces).isEmpty
    }

    private func orchArgs(execute: Bool) -> [String] {
        var a = ["orchestrate", "--goal", goal.trimmingCharacters(in: .whitespaces)]
        switch orchScope {
        case .all: a.append("--all")
        case .group: a += ["--group", orchGroup.trimmingCharacters(in: .whitespaces)]
        }
        a += ["--fanout", String(fanout)]
        // --detach backgrounds the fleet in its own session, so it survives this
        // app quitting/relaunching (e.g. after a rebuild). Runs are watched via
        // the run monitor + `commandem queue`, not by blocking this window.
        if execute { a += ["--execute", "--yes", "--detach"] }
        a.append("--json")
        return a
    }

    private func previewOrch() async {
        orchError = ""; orchResults = []; orchCost = 0; orchTargets = []
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, orchArgs(execute: false))
        guard let data = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(OrchestratePreview.self, from: data) else {
            orchError = r.combined.isEmpty ? "orchestrate exited \(r.exitCode)" : firstLine(r.combined)
            return
        }
        orchTargets = env.projects
        if orchTargets.isEmpty { orchError = "no matching projects" }
    }

    private func runOrch() async {
        orchRunning = true; orchError = ""; orchResults = []
        defer { orchRunning = false }
        model.flash("Engaging across \(orchTargets.count) project(s) in the background...")
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, orchArgs(execute: true))
        let data = r.output.data(using: .utf8) ?? Data()
        // Detached: the fleet backgrounded itself and outlives this app. Watch
        // it in the run monitor; it survives an app relaunch.
        if let det = try? JSONDecoder().decode(DetachedResponse.self, from: data), det.detached {
            model.flash("Broadcast running in the background (pid \(det.pid)). Survives an app relaunch -- watch it in the run monitor.")
            return
        }
        guard let env = try? JSONDecoder().decode(OrchestrateEnvelope.self, from: data) else {
            orchError = r.combined.isEmpty ? "orchestrate exited \(r.exitCode)" : firstLine(r.combined)
            return
        }
        orchResults = env.results
        orchCost = env.total_cost_usd
        model.flash(String(format: "Broadcast complete: %d project(s), ~$%.2f", env.results.count, env.total_cost_usd))
    }

    private func stopOrch() async {
        _ = await CommandemExec.capture(commandemPath: model.commandemPath, ["kill", "--all"])
        model.flash("Sent commandem kill (agents halt between turns)")
    }
}

// Matches `commandem orchestrate --goal ... --json` (dry-run: the target list).
struct OrchestratePreview: Decodable {
    let goal: String
    let projects: [String]
    let fanout: Int
    let dry_run: Bool
}

// Matches the `--detach --json` confirmation from orchestrate/conduct: the run
// backgrounded itself (survives an app relaunch) instead of returning a final
// envelope. Shared by the Broadcast (orchestrate) + Conduct execute paths.
struct DetachedResponse: Decodable {
    let detached: Bool
    let verb: String
    let pid: Int
    let log: String
}

// Matches `commandem orchestrate --goal ... --execute --json`.
struct OrchestrateEnvelope: Decodable {
    let goal: String
    let fanout: Int
    let total_cost_usd: Double
    let results: [OrchestrateResult]
}

struct OrchestrateResult: Decodable, Identifiable {
    let project: String
    let reason: String
    let turns: Int?
    let cost_usd: Double?
    let branch: String?
    let diffstat: String?
    let note: String?
    let error: String?

    var id: String { project }
    var ok: Bool { (error ?? "").isEmpty }
    var statusLabel: String {
        if let e = error, !e.isEmpty { return "error: \(e)" }
        let hasChanges = !(branch ?? "").isEmpty
        return hasChanges ? reason : "\(reason), no changes"
    }
}

// Matches `commandem exec ... --json`.
struct ExecEnvelope: Decodable {
    let command: String
    let count: Int
    let failed: Int
    let results: [ExecResult]
}

struct ExecResult: Decodable, Identifiable {
    let project: String
    let working_dir: String
    let exit: Int
    let stdout: String?
    let stderr: String?
    let error: String?

    var id: String { project }
    var ok: Bool { error == nil && exit == 0 }
    var statusLabel: String {
        if let e = error, !e.isEmpty { return "error" }
        return exit == 0 ? "ok" : "exit \(exit)"
    }
    var displayText: String {
        var parts: [String] = []
        if let e = error, !e.isEmpty { parts.append(e) }
        if let o = stdout?.trimmingCharacters(in: .whitespacesAndNewlines), !o.isEmpty { parts.append(o) }
        if let s = stderr?.trimmingCharacters(in: .whitespacesAndNewlines), !s.isEmpty { parts.append(s) }
        let joined = parts.joined(separator: "\n")
        // Audit #7: exec --all over 40+ repos put MBs into one layout pass
        // (this feeds both the Command Center and Home). Tail slice: the
        // END of command output is what matters.
        let sl = DisplaySlice.tail(joined, cap: 16 * 1024)
        return sl.hidden > 0 ? "… (\(sl.hidden) earlier chars omitted)\n" + sl.shown : joined
    }
}

// Matches `commandem exec ... --dry-run --json`.
struct DryRunEnvelope: Decodable {
    let command: String
    let projects: [String]
    let dry_run: Bool
}
