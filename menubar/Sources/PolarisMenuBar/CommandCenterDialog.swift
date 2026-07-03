import SwiftUI

// CommandCenterView is the cross-project broadcast console: run a shell command
// across projects (shells `polaris exec`) and, plan-only, queue an agent task to
// a group (shells `polaris enqueue --group`). It owns no logic -- the Go core
// does the selection, parallel fan-out, redaction, and guardrails; this view is
// the clickable surface for the command-center aspect.
struct CommandCenterView: View {
    @ObservedObject var model: PolarisModel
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

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Label("Command Center", systemImage: "square.stack.3d.up")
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
                }
                .padding()
            }
        }
        .frame(minWidth: 640, idealWidth: 720, minHeight: 560, idealHeight: 640)
    }

    // MARK: run a command across projects

    private var runCommandSection: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Run a command across projects")
                .font(.headline)
            Text("Runs in each selected project in parallel; output is secret-redacted. `polaris exec`.")
                .font(.caption).foregroundStyle(.secondary)

            HStack(spacing: 8) {
                Picker("", selection: $scope) {
                    ForEach(Scope.allCases) { Text($0.rawValue).tag($0) }
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .frame(width: 260)
                if scope != .all {
                    TextField(scopePlaceholder, text: $scopeValue)
                        .textFieldStyle(.roundedBorder)
                        .frame(maxWidth: 200)
                }
                Spacer()
            }

            HStack(spacing: 8) {
                Text("$").font(.system(.body, design: .monospaced)).foregroundStyle(.secondary)
                TextField("command, e.g. git status -s", text: $command)
                    .textFieldStyle(.roundedBorder)
                    .font(.system(.body, design: .monospaced))
                    .onSubmit { Task { await run(dryRun: false) } }
            }

            HStack(spacing: 12) {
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

    // MARK: broadcast a plan-only task to a group

    private var broadcastTaskSection: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Broadcast a task to a group")
                .font(.headline)
            Text("Queues the SAME task (plan-only) for every project in the group. Nothing runs until the runner is started. `polaris enqueue --group`.")
                .font(.caption).foregroundStyle(.secondary)
            HStack(spacing: 8) {
                TextField("group", text: $taskGroup)
                    .textFieldStyle(.roundedBorder).frame(maxWidth: 160)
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
        let r = await PolarisExec.capture(polarisPath: model.polarisPath, execArgs(dryRun: dryRun))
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
            lastError = r.output.isEmpty ? "exec exited \(r.exitCode)" : firstLine(r.output)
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
        let r = await PolarisExec.capture(polarisPath: model.polarisPath, ["enqueue", "--group", g, t])
        if r.ok {
            model.flash("Queued plan-only task for group \(g) (review with queue)")
            task = ""
        } else {
            model.flash("enqueue failed: \(firstLine(r.output))")
        }
    }

    private func firstLine(_ s: String) -> String {
        s.split(separator: "\n").first.map(String.init) ?? s
    }
}

// Matches `polaris exec ... --json`.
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
        return parts.joined(separator: "\n")
    }
}

// Matches `polaris exec ... --dry-run --json`.
struct DryRunEnvelope: Decodable {
    let command: String
    let projects: [String]
    let dry_run: Bool
}
