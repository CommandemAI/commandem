import SwiftUI

// NotificationCenterView: ONE chronological panel for everything that wants
// you (the queued phase; replaces the scattered peer-review / approvals /
// update buttons). Rows are ACTIONABLE inline -- the Home-console pattern
// generalized -- and every denial lands here too, which is where the
// no-dead-ends story completes: a blocked action becomes a row with
// Allow once / Always allow / Deny instead of a dead end in a transcript.
//
// Sources are the ones commandem already computes; this invents no new
// event stream (the constrained-trigger doctrine applies here as well).
struct NotificationCenterView: View {
    let model: CommandemModel
    let onOpenProject: (String) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var denials: [DenialRow] = []
    @State private var loading = true

    struct DenialRow: Identifiable, Equatable {
        let id: String
        let project: String
        let tool: String
        let command: String
        let ts: String
        /// The always-allow pattern (same derivation the gate card uses).
        var pattern: String {
            let f = command.split(separator: " ").map(String.init)
            guard let first = f.first else { return tool }
            if (first == "git" || first == "gh"), f.count > 1 { return first + " " + f[1] }
            return first
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Label("Notifications", systemImage: "bell.badge").font(.title3.bold())
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            Divider()
            ScrollView {
                VStack(alignment: .leading, spacing: Space.md) {
                    // Update-ready folds in here too (#138): a newer build is
                    // installed but this process is still running the old code.
                    // Surfacing it as a top notification row is the fix for the
                    // "stale build silently ran for nine hours" incident -- one
                    // place, one relaunch, never killed mid-thought.
                    if model.updateAvailable {
                        HStack(spacing: 8) {
                            Image(systemName: "arrow.up.circle.fill").foregroundStyle(.tint)
                            VStack(alignment: .leading, spacing: 1) {
                                Text("Update ready").font(.headline)
                                Text("A newer build is installed. Relaunch to run it.")
                                    .font(.caption).foregroundStyle(.secondary)
                            }
                            Spacer()
                            Button("Relaunch") { AppUpdateWatch.relaunch() }
                                .buttonStyle(.borderedProminent)
                        }
                        .padding(10)
                        .background(Color.accentColor.opacity(0.10),
                                    in: RoundedRectangle(cornerRadius: Radius.md))
                    }
                    section("Needs you", model.attentionProjects.map(\.name)) { p in
                        Button("Open") { onOpenProject(p); dismiss() }
                        Button("Dismiss") {
                            CommandemDispatch.ack(commandemPath: model.commandemPath, project: p)
                        }
                    }
                    if !model.pendingApprovals.isEmpty {
                        Text("Tool approvals").font(.headline)
                        ForEach(model.pendingApprovals) { a in
                            HStack(spacing: 8) {
                                Text(a.project).font(.caption.weight(.semibold))
                                Text(a.tool).font(.caption.monospaced())
                                    .foregroundStyle(.secondary).lineLimit(1)
                                Spacer()
                                Button("Allow") {
                                    CommandemDispatch.approveTool(commandemPath: model.commandemPath,
                                                                  id: a.id, allow: true)
                                }
                                Button("Deny") {
                                    CommandemDispatch.approveTool(commandemPath: model.commandemPath,
                                                                  id: a.id, allow: false)
                                }
                            }
                            .controlSize(.small)
                        }
                    }
                    // THE no-dead-ends rows: recent policy denials, each one
                    // an offer rather than a wall.
                    Text("Recently blocked").font(.headline)
                    if loading {
                        ProgressView().controlSize(.small)
                    } else if denials.isEmpty {
                        Text("Nothing has been blocked recently.")
                            .font(.caption).foregroundStyle(.secondary)
                    } else {
                        ForEach(denials) { d in
                            VStack(alignment: .leading, spacing: 2) {
                                HStack(spacing: 6) {
                                    Image(systemName: "hand.raised.fill")
                                        .font(.caption2).foregroundStyle(StatusPalette.warn)
                                    Text(d.project).font(.caption.weight(.semibold))
                                    Text(d.command.isEmpty ? d.tool : d.command)
                                        .font(.caption.monospaced()).lineLimit(1)
                                    Spacer()
                                    Text(d.ts.prefix(16)).font(.caption2).foregroundStyle(.tertiary)
                                }
                                HStack(spacing: 6) {
                                    Spacer()
                                    Button("Always allow \"\(d.pattern)\" here") {
                                        allow(d.pattern, project: d.project)
                                    }
                                    Button("Allow everywhere") {
                                        allow(d.pattern, project: nil)
                                    }
                                }
                                .controlSize(.small)
                            }
                            .padding(.vertical, 2)
                        }
                        Text("These write policy rules (`commandem policy`), disclosed at every run start.")
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                }
                .padding()
            }
        }
        .frame(width: 620, height: 500)
        .task { await loadDenials() }
    }

    @ViewBuilder
    private func section(_ title: String, _ items: [String],
                         @ViewBuilder actions: @escaping (String) -> some View) -> some View {
        if !items.isEmpty {
            Text(title).font(.headline)
            ForEach(items, id: \.self) { p in
                HStack {
                    Text(p).font(.callout)
                    Spacer()
                    actions(p)
                }
                .controlSize(.small)
            }
        }
    }

    private func allow(_ pattern: String, project: String?) {
        var args = ["policy", "add", "allow", pattern]
        if let project { args.append(project) }
        model.runCaptured(args, path: model.commandemPath,
                          success: "Allowed \(pattern)" + (project.map { " in \($0)" } ?? " everywhere"),
                          failure: "Policy write failed")
        Task { await loadDenials() }
    }

    private func loadDenials() async {
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                                            ["policy", "audit", "-n", "20", "--json"])
        defer { loading = false }
        guard r.ok, let data = r.output.data(using: .utf8),
              let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let rows = obj["audit"] as? [[String: Any]] else { return }
        denials = rows.compactMap { e in
            guard (e["decision"] as? String) == "deny" else { return nil }
            return DenialRow(
                id: (e["ts"] as? String ?? "") + (e["preview"] as? String ?? ""),
                project: e["project"] as? String ?? "",
                tool: e["tool"] as? String ?? "",
                command: e["preview"] as? String ?? "",
                ts: e["ts"] as? String ?? "")
        }
    }
}
