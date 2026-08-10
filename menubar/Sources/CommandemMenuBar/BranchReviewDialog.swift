import SwiftUI

// BranchReviewView is the review & merge cockpit: the other half of a
// cross-project orchestrate broadcast. Each isolated agent run lands its work on
// a branch in its own repo; this lists those branches (from the run receipts),
// shows the diff on demand, and merges or discards each with one click -- so you
// don't hand-run `git -C <dir> merge <branch>` across N repos. Pure shell: reads
// `commandem queue --receipts --json`, drives git via the same side-channel the
// Diff pane uses.
struct BranchReviewView: View {
    let model: CommandemModel
    @Environment(\.dismiss) private var dismiss

    struct BranchRow: Identifiable {
        let project: String
        let dir: String
        let branch: String
        let diffStat: String
        let reason: String
        var id: String { project + "\t" + branch }
    }

    @State private var rows: [BranchRow] = []
    @State private var loading = true
    @State private var conflictRow: BranchRow?
    @State private var busy: Set<String> = []
    @State private var expanded: String? = nil
    @State private var diffText: [String: String] = [:]
    @State private var summaries: [String: String] = [:]
    @State private var notice = ""
    @State private var discardTarget: BranchRow? = nil

    var body: some View {
        let _ = RenderWatch.tick("BranchReviewView")
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Label("Review & Merge", systemImage: "arrow.triangle.merge")
                    .font(.title2).bold()
                Spacer()
                Button { Task { await load() } } label: { Image(systemName: "arrow.clockwise") }
                    .help("Refresh")
                Button("Close") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            Text("Branches left by agent runs (orchestrate/autopilot). Review the diff, then merge or discard -- each in its own repo.")
                .font(.caption).foregroundStyle(.secondary)
                .padding(.horizontal)
            if !notice.isEmpty {
                Text(notice).font(.caption).foregroundStyle(StatusPalette.info).padding(.horizontal).padding(.top, Space.xs)
            }
            Divider().padding(.top, Space.sm)

            if loading {
                HStack { Spacer(); ProgressView().controlSize(.small); Spacer() }.padding()
            } else if rows.isEmpty {
                VStack(spacing: 6) {
                    Image(systemName: "checkmark.circle").font(.title).foregroundStyle(.secondary)
                    Text("No agent branches to review.").foregroundStyle(.secondary)
                    Text("Broadcast a goal across projects (Broadcast console) to produce some.")
                        .font(.caption).foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 10) {
                        ForEach(rows) { row in branchRow(row) }
                    }
                    .padding()
                }
            }
        }
        .frame(minWidth: 640, idealWidth: 760, minHeight: 460, idealHeight: 560)
        .task { await load() }
        .sheet(item: $conflictRow) { row in
            ConflictResolveSheet(project: row.project, branch: row.branch,
                                 dir: row.dir, commandemPath: model.commandemPath) { merged in
                if merged {
                    notice = "Merged \(row.branch) into \(row.project)."
                    rows.removeAll { $0.id == row.id }
                } else {
                    notice = "Merge of \(row.branch) pending -- resolve or abort from the row."
                }
                conflictRow = nil
            }
        }
        .confirmationDialog("Discard branch \(discardTarget?.branch ?? "")?",
                            isPresented: Binding(get: { discardTarget != nil }, set: { if !$0 { discardTarget = nil } }),
                            titleVisibility: .visible) {
            Button("Discard (git branch -D)", role: .destructive) {
                if let t = discardTarget { Task { await discard(t) } }
            }
            Button("Cancel", role: .cancel) { discardTarget = nil }
        } message: {
            Text("Deletes the branch and the agent's work on it. This can't be undone.")
        }
    }

    private func branchRow(_ row: BranchRow) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: Space.sm) {
                Image(systemName: "point.3.filled.connected.trianglepath.dotted")
                    .foregroundStyle(StatusPalette.info)
                VStack(alignment: .leading, spacing: 1) {
                    Text(row.project).font(.callout.weight(.semibold))
                    Text("\(row.branch)  \(row.diffStat)")
                        .font(.system(.caption, design: .monospaced)).foregroundStyle(.secondary)
                        .lineLimit(1).truncationMode(.middle)
                }
                Spacer()
                if busy.contains(row.id) {
                    ProgressView().controlSize(.small)
                } else {
                    Button("Diff") { Task { await toggleDiff(row) } }
                    Button("Merge") { Task { await merge(row) } }
                    Button("Discard", role: .destructive) { discardTarget = row }
                }
            }
            if let gloss = summaries[row.id], !gloss.isEmpty {
                HStack(alignment: .top, spacing: Space.xs) {
                    Image(systemName: "sparkles").font(.caption2).foregroundStyle(StatusPalette.info)
                    Text(gloss).font(.caption).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            if expanded == row.id, let d = diffText[row.id] {
                ScrollView {
                    // Audit #6: a full autopilot-branch patch as one Text.
                    // DiffText brings the 600-line display cap + coloring.
                    if d.isEmpty {
                        Text("(no diff)").font(.system(.caption2, design: .monospaced)).padding(6)
                    } else {
                        DiffText(raw: d).padding(6)
                    }
                }
                .frame(maxHeight: 220)
                .background(Color.secondary.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.sm))
            }
        }
        .padding(10)
        .background(Color.secondary.opacity(0.05), in: RoundedRectangle(cornerRadius: Radius.md))
        .task(id: row.id) { await summarize(row) }
    }

    // summarize glosses a branch's change in one line via the on-device model
    // (free, private, display-only). Lazy + cached per row; no-op when Apple
    // Intelligence isn't available (the row just shows no gloss). The diff is
    // clipped to fit the small on-device context window.
    private func summarize(_ row: BranchRow) async {
        guard FoundationModelSummarizer.isAvailable, summaries[row.id] == nil else { return }
        let r = await CommandemExec.captureRaw(binary: "/usr/bin/git",
            args: ["show", "--stat", "--patch", row.branch], cwd: row.dir)
        let diff = String(r.output.prefix(4000))
        if let gloss = await FoundationModelSummarizer.summarize(
            diff, instruction: "In one short sentence, say what this code change does. No preamble") {
            summaries[row.id] = gloss
        }
    }

    // MARK: data

    private func dirFor(_ project: String) -> String? {
        model.projects.first(where: { $0.name == project })?.workingDir
    }

    private func load() async {
        loading = true
        defer { loading = false }
        let r = await CommandemExec.capture(commandemPath: model.commandemPath, ["queue", "--receipts", "--json"])
        guard let data = r.output.data(using: .utf8),
              let env = try? JSONDecoder().decode(ReceiptEnvelope.self, from: data) else {
            rows = []; return
        }
        // Newest-last from the CLI; reverse so recent branches sort first, dedup
        // by (project, branch), keep only branches that still exist on disk.
        var seen = Set<String>()
        var out: [BranchRow] = []
        for rec in env.receipts.reversed() {
            guard let b = rec.branch, !b.isEmpty,
                  let dir = dirFor(rec.project) else { continue }
            let key = rec.project + "\t" + b
            if seen.contains(key) { continue }
            seen.insert(key)
            if await !branchExists(dir: dir, branch: b) { continue }
            out.append(BranchRow(project: rec.project, dir: dir, branch: b,
                                 diffStat: rec.diff_stat ?? "", reason: rec.reason ?? ""))
        }
        rows = out
        // A home branch-row tap opens the cockpit ON that branch (no dead
        // ends): consume the request and expand its diff directly.
        if let want = model.pendingReviewBranch {
            model.pendingReviewBranch = nil
            if let row = rows.first(where: { $0.id == want }) {
                await toggleDiff(row)
            }
        }
    }

    private func branchExists(dir: String, branch: String) async -> Bool {
        let r = await CommandemExec.captureRaw(binary: "/usr/bin/git",
            args: ["rev-parse", "--verify", "--quiet", "refs/heads/\(branch)"], cwd: dir)
        return r.ok
    }

    private func toggleDiff(_ row: BranchRow) async {
        if expanded == row.id { expanded = nil; return }
        if diffText[row.id] == nil {
            // The orchestrate worktree lands one commit on the branch; show it.
            let r = await CommandemExec.captureRaw(binary: "/usr/bin/git",
                args: ["show", "--stat", "--patch", row.branch], cwd: row.dir)
            diffText[row.id] = r.output
        }
        expanded = row.id
    }

    private func merge(_ row: BranchRow) async {
        busy.insert(row.id); defer { busy.remove(row.id) }
        let r = await CommandemExec.captureRaw(binary: "/usr/bin/git",
            args: ["merge", "--no-edit", row.branch], cwd: row.dir)
        if r.ok {
            notice = "Merged \(row.branch) into \(row.project)."
            model.flash("Merged \(row.branch)")
            rows.removeAll { $0.id == row.id }
        } else {
            // Conflict? Open the resolver instead of dead-ending (the
            // no-dead-ends doctrine applied to merges). Other failures
            // keep the plain notice.
            let conf = await CommandemExec.captureRaw(binary: "/usr/bin/git",
                args: ["diff", "--name-only", "--diff-filter=U"], cwd: row.dir)
            if !conf.output.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                conflictRow = row
            } else {
                notice = "Merge failed for \(row.project): \(firstLine(r.combined)) (resolve in the repo)."
            }
        }
    }

    private func discard(_ row: BranchRow) async {
        discardTarget = nil
        busy.insert(row.id); defer { busy.remove(row.id) }
        let r = await CommandemExec.captureRaw(binary: "/usr/bin/git",
            args: ["branch", "-D", row.branch], cwd: row.dir)
        if r.ok {
            notice = "Discarded \(row.branch)."
            rows.removeAll { $0.id == row.id }
        } else {
            notice = "Discard failed: \(firstLine(r.combined))"
        }
    }

    private func firstLine(_ s: String) -> String {
        s.split(separator: "\n").first.map(String.init) ?? s
    }
}

// Matches `commandem queue --receipts --json`. Equatable so Mission Control's
// change-detected polling can skip a no-op assign.
struct ReceiptEnvelope: Decodable { let receipts: [AgentReceipt] }
struct AgentReceipt: Decodable, Equatable {
    let project: String
    let task: String?
    let kind: String?
    let reason: String?
    let turns: Int?
    let cost_usd: Double?
    let duration_s: Int?
    let branch: String?
    let diff_stat: String?
    let finished_at: String?
}
