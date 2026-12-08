import SwiftUI

// BranchReviewView is the review & merge cockpit: the other half of a
// cross-project orchestrate broadcast. Each isolated agent run lands its work on
// a branch in its own repo; this lists those branches (from the run receipts),
// shows the diff on demand, and merges or discards each with one click -- so you
// don't hand-run `git -C <dir> merge <branch>` across N repos. Pure shell: reads
// `commandem queue --receipts --json`, drives git via the same side-channel the
// Diff pane uses.
struct BranchReviewView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    /// Set when hosted as a main-window WorkPane (a stable reference, NOT a
    /// closure: see WorkPaneHost). The chrome owns title and close.
    var paneHost: WorkPaneHost? = nil
    private var inPane: Bool { paneHost != nil }
    @Environment(\.dismiss) private var dismiss
    @StateObject private var mergeFlow = BranchMergeConfirmation()

    struct BranchRow: Identifiable, Equatable {
        let project: String
        let dir: String
        let branch: String
        let diffStat: String
        let reason: String
        var id: String { project + "\t" + branch }
    }

    // Snapshot-harness seam (the ReviewsDialog previewPRs pattern): fixture
    // rows + diffs render without shelling `commandem queue` or git.
    var previewRows: [BranchRow]? = nil
    var previewDiffs: [String: String]? = nil

    @State private var rows: [BranchRow] = []
    @State private var loading = true
    @State private var conflictRow: BranchRow?
    @State private var busy: Set<String> = []
    @State private var expanded: String? = nil
    @State private var diffText: [String: String] = [:]
    @State private var summaries: [String: String] = [:]
    // Per-branch Change Stack (review --structured --range HEAD...<branch>).
    // The recorded phase-167 gap: this surface had a one-line on-device gloss
    // but not the intent/contracts/risk framing the change card gives a
    // project. Keyed by row.id; free-only + cached server-side, so opening the
    // review costs nothing after the first run.
    @State private var reviews: [String: StructuredReviewData] = [:]
    @State private var reviewing: Set<String> = []
    @State private var notice = ""
    @State private var discardTarget: BranchRow? = nil

    var body: some View {
        let _ = RenderWatch.tick("BranchReviewView", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                if !inPane {
                    Label("Review & Merge", systemImage: "arrow.triangle.merge")
                        .font(.title2).bold()
                }
                Spacer()
                Button { Task { await load() } } label: { Image(systemName: "arrow.clockwise") }
                    .help("Refresh")
                if !inPane { Button("Close") { dismiss() }.keyboardShortcut(.cancelAction) }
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
                // ONE scroller. The expanded diff used to live inside a
                // nested `ScrollView {...}.frame(maxHeight: 220)` here, and
                // that was the captured 5.6s field wedge (hang_2026-08-10
                // T15-53-26Z, 922 StackLayout frames): the outer pass probes
                // the nested ScrollView for its IDEAL content size, the probe
                // defeats DiffText's LazyVStack, and all 400 rows re-run
                // measureEstimates on every proposal of the fan-out. Rows are
                // now flat + budgeted (DiffText.embeddedLineCap) inside this
                // single LazyVStack, so only visible rows materialize and no
                // scroller is ever content-probed by another scroller.
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 10) {
                        ForEach(rows) { row in
                            BranchRowCard(
                                row: row,
                                busy: busy.contains(row.id),
                                gloss: summaries[row.id],
                                diff: expanded == row.id ? diffText[row.id] : nil,
                                onDiff: { Task { await toggleDiff(row) } },
                                onMerge: { Task { await requestMerge(row) } },
                                onDiscard: { discardTarget = row },
                                onSummarize: { await summarize(row) },
                                review: reviews[row.id],
                                reviewing: reviewing.contains(row.id),
                                onReview: { Task { await reviewBranch(row) } })
                                .equatable()
                        }
                    }
                    .padding()
                }
            }
        }
        .frame(minWidth: inPane ? nil : 640, idealWidth: inPane ? nil : 760,
               maxWidth: inPane ? .infinity : nil,
               minHeight: inPane ? nil : 460, idealHeight: inPane ? nil : 560,
               maxHeight: inPane ? .infinity : nil)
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
        .sheet(item: $mergeFlow.pending) { pending in
            MergeConfirmSheet(pending: pending,
                              onCancel: { mergeFlow.cancel() },
                              onMerge: { remember in
                                  if let p = mergeFlow.confirm(remember: remember),
                                     let row = rows.first(where: { $0.project == p.project && $0.branch == p.branch }) {
                                      Task { await merge(row) }
                                  }
                              })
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

    // The row is an EQUATABLE CHILD STRUCT (the ChatMessageRow doctrine): this
    // pane holds live state (per-row summarize tasks landing, busy set,
    // notices), and a method-built row inherits the pane's every
    // invalidation. == is over value data; closures are excluded by design.
    struct BranchRowCard: View, Equatable {
        @Environment(\.renderContext) private var renderContext
        let row: BranchRow
        let busy: Bool
        let gloss: String?
        let diff: String?          // non-nil = expanded
        var onDiff: () -> Void = {}
        var onMerge: () -> Void = {}
        var onDiscard: () -> Void = {}
        var onSummarize: () async -> Void = {}
        var review: StructuredReviewData? = nil
        var reviewing: Bool = false
        var onReview: () -> Void = {}

        static func == (a: Self, b: Self) -> Bool {
            a.row == b.row && a.busy == b.busy && a.gloss == b.gloss && a.diff == b.diff
                && a.review == b.review && a.reviewing == b.reviewing
        }

        var body: some View {
            let _ = RenderWatch.tick("BranchRowCard", context: renderContext)
            VStack(alignment: .leading, spacing: 6) {
                HStack(spacing: Space.sm) {
                    Image(systemName: "point.3.filled.connected.trianglepath.dotted")
                        .foregroundStyle(StatusPalette.info)
                    VStack(alignment: .leading, spacing: 1) {
                        Text(row.project).font(.callout.weight(.semibold))
                        // Two lines: in the ~650pt pane one line truncated the
                        // branch name into the diffstat ("fix-retry-ra...s(+)").
                        Text(row.branch)
                            .font(.system(.caption, design: .monospaced)).foregroundStyle(.secondary)
                            .lineLimit(1).truncationMode(.middle)
                        Text(row.diffStat)
                            .font(.system(.caption, design: .monospaced)).foregroundStyle(.secondary)
                            .lineLimit(1).truncationMode(.tail)
                    }
                    Spacer()
                    if busy {
                        ProgressView().controlSize(.small)
                    } else {
                        if reviewing {
                            ProgressView().controlSize(.small)
                        } else if review == nil {
                            Button("Review") { onReview() }
                        }
                        Button("Diff") { onDiff() }
                        Button("Merge") { onMerge() }
                        Button("Discard", role: .destructive) { onDiscard() }
                    }
                }
                if let gloss, !gloss.isEmpty {
                    HStack(alignment: .top, spacing: Space.xs) {
                        Image(systemName: "sparkles").font(.caption2).foregroundStyle(StatusPalette.info)
                        Text(gloss).font(.caption).foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                // The branch Change Stack: intent + risks, the framing the
                // project change card gives, now scoped to this branch. One
                // Text per section (document, never rows).
                if let rv = review, rv.loaded {
                    if rv.available {
                        if !rv.risksText.isEmpty {
                            changeStackSection("Risk", rv.risksText, StatusPalette.warn)
                        }
                        if !rv.groupsText.isEmpty {
                            changeStackSection("Intent", rv.groupsText, StatusPalette.info)
                        }
                        if !rv.contractsText.isEmpty {
                            changeStackSection("Contracts", rv.contractsText, .secondary)
                        }
                    } else if !rv.reason.isEmpty {
                        Text(rv.reason).font(.caption2).foregroundStyle(.tertiary)
                    }
                }
                if let d = diff {
                    // FLAT, budgeted diff -- deliberately NOT a nested
                    // ScrollView (see the wedge note at the list above). The
                    // outer scroller owns scrolling; DiffText's banner names
                    // the truncation honestly.
                    if d.isEmpty {
                        Text("(no diff)").font(.system(.caption2, design: .monospaced)).padding(6)
                    } else {
                        DiffText(raw: d, lineCap: DiffText.embeddedLineCap)
                            .padding(6)
                            .themedSurface(.inset, fallback: Color.secondary.opacity(0.08),
                                           in: RoundedRectangle(cornerRadius: Radius.sm))
                    }
                }
            }
            .padding(10)
            .themedSurface(.elevated, fallback: Color.secondary.opacity(0.05),
                           in: RoundedRectangle(cornerRadius: Radius.md))
            .task(id: row.id) { await onSummarize() }
        }

        @ViewBuilder private func changeStackSection(_ title: String, _ body: String, _ tint: Color) -> some View {
            VStack(alignment: .leading, spacing: 1) {
                Text(title.uppercased())
                    .font(.system(size: 9, weight: .semibold)).foregroundStyle(tint)
                Text(body).font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    // summarize glosses a branch's change in one line via the on-device model
    // (free, private, display-only). Lazy + cached per row; no-op when Apple
    // Intelligence isn't available (the row just shows no gloss). The diff is
    // clipped to fit the small on-device context window.
    // reviewBranch runs the structured Change Stack for a branch: HEAD...<branch>
    // (three-dot = the branch's changes since it diverged, base-agnostic).
    // Free-only + cached server-side, exactly like the change card's auto-run.
    private func reviewBranch(_ row: BranchRow) async {
        guard previewRows == nil else { return }        // fixtures never shell
        guard reviews[row.id] == nil, !reviewing.contains(row.id) else { return }
        reviewing.insert(row.id)
        defer { reviewing.remove(row.id) }
        let r = await CommandemExec.capture(commandemPath: model.commandemPath,
            ["review", row.project, "--structured", "--json",
             "--range", "HEAD..\(row.branch)"])
        var parsed = StructuredReviewData.from(
            json: try? JSONSerialization.jsonObject(with: Data(r.output.utf8)))
        parsed.loaded = true
        reviews[row.id] = parsed
    }

    private func summarize(_ row: BranchRow) async {
        guard previewRows == nil else { return }   // snapshot fixtures never shell git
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
        if let previewRows {
            rows = previewRows
            if let previewDiffs {
                diffText = previewDiffs
                expanded = previewDiffs.keys.sorted().first
            }
            return
        }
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
            } else {
                let branch = want.split(separator: "\t").last.map(String.init) ?? want
                notice = "Branch \(branch) is not in this list. It may already be merged or deleted."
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
            // The whole branch (merge base through the tip, redacted, capped), not just the tip
            // commit: the Go verb reads it; the await keeps the render path free of subprocesses.
            let r = await CommandemExec.capture(commandemPath: model.commandemPath,
                ReviewDiffPaneFeed.fetchArguments(project: row.project, branch: row.branch))
            diffText[row.id] = ReviewDiffPaneFeed.plainText(
                ReviewDiffPaneFeed.content(ok: r.ok, output: r.output, detail: r.combined))
        }
        expanded = row.id
    }

    /// The exact argv the merge has always run (a test pins it).
    static func mergeArguments(branch: String) -> [String] { ["merge", "--no-edit", branch] }

    /// Click on Merge: run now only when the owner chose "Don't ask again"
    /// (read at click time); otherwise raise the confirmation.
    private func requestMerge(_ row: BranchRow) async {
        if mergeFlow.runsWithoutAsking { await merge(row); return }
        let head = await CommandemExec.captureRaw(binary: "/usr/bin/git",
            args: ["rev-parse", "--abbrev-ref", "HEAD"], cwd: row.dir)
        let name = head.output.trimmingCharacters(in: .whitespacesAndNewlines)
        let target = (head.ok && !name.isEmpty && name != "HEAD") ? name : "the current checkout"
        mergeFlow.ask(project: row.project, branch: row.branch, target: target, dir: row.dir)
    }

    private func merge(_ row: BranchRow) async {
        busy.insert(row.id); defer { busy.remove(row.id) }
        let r = await CommandemExec.captureRaw(binary: "/usr/bin/git",
            args: Self.mergeArguments(branch: row.branch), cwd: row.dir)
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

/// Names exactly what Merge will do. A small sheet rather than an alert because
/// `.dialogSuppressionToggle` needs macOS 15 and the deployment target is 14.
struct MergeConfirmSheet: View {
    let pending: BranchMergeConfirmation.Pending
    let onCancel: () -> Void
    let onMerge: (_ remember: Bool) -> Void
    @State private var dontAskAgain = false

    var body: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            Text(pending.question).font(.headline)
            Text("This is a local merge in the project's repository (git merge). It does not push anything.")
                .font(.callout).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            Toggle("Don't ask again", isOn: $dontAskAgain)
                .accessibilityIdentifier("merge.dontAskAgain")
            Text("You can turn the confirmation back on in Settings, Safety & permissions.")
                .font(.caption).foregroundStyle(.secondary)
            HStack {
                Spacer()
                Button("Cancel", action: onCancel)
                    .keyboardShortcut(.cancelAction)
                    .accessibilityIdentifier("merge.cancel")
                Button("Merge") { onMerge(dontAskAgain) }
                    .keyboardShortcut(.defaultAction)
                    .accessibilityIdentifier("merge.confirm")
            }
        }
        .padding(Space.lg)
        .frame(width: 440)
    }
}
