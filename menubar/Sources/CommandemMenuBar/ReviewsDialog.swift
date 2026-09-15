import SwiftUI

// ReviewsDialog is the cross-project peer-review inbox: every GitHub PR
// awaiting your review, and everything you need to act on it without leaving
// Commandem -- the diff, an on-demand AI review, and approve / request-changes /
// comment / merge. It mirrors AgentsDialog's shape (a polling sheet over a
// commandem --json feed) and shells the `reviews`/`review --pr`/`pr` verbs.
struct ReviewsDialog: View {
    let model: CommandemModel
    var initialReviewID: String? = nil
    @Environment(\.dismiss) private var dismiss
    // Injected fixture PRs for the snapshot harness (skips the async load).
    var previewPRs: [CommandemReviews.PR]? = nil

    @State private var prs: [CommandemReviews.PR] = []
    @State private var loading = true
    @State private var expanded: String?          // PR.id currently open
    @State private var working = false

    var body: some View {
        VStack(alignment: .leading, spacing: Space.md) {
            HStack {
                Image(systemName: "checkmark.seal")
                Text("Peer review").font(.title2).bold()
                Spacer()
                Button {
                    Task { await refresh() }
                } label: { Image(systemName: "arrow.clockwise") }
                    .help("Refresh")
                Button("Done") { dismiss() }
                    .keyboardShortcut(.cancelAction)
            }

            if loading {
                Spacer()
                ProgressView("Loading PRs…").frame(maxWidth: .infinity)
                Spacer()
            } else if prs.isEmpty {
                ContentUnavailableCompat(
                    title: "No PRs awaiting you",
                    systemImage: "checkmark.seal",
                    description: "PRs review-requested from or assigned to you across all repos show up here.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: Space.sm) {
                        ForEach(prs) { pr in
                            PRRow(pr: pr, model: model,
                                  isExpanded: expanded == pr.id,
                                  preview: previewPRs != nil,
                                  working: $working,
                                  onToggle: { expanded = (expanded == pr.id) ? nil : pr.id },
                                  onActed: { Task { await refresh() } })
                        }
                    }
                }
            }
        }
        .padding(18)
        .frame(minWidth: 780, idealWidth: 780, minHeight: 600, idealHeight: 600)
        .task {
            if let previewPRs {
                prs = previewPRs
                expanded = Self.initialExpansion(initialReviewID, in: previewPRs)
                loading = false
                return
            }
            await refresh()
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 20_000_000_000) // 20s
                if Task.isCancelled { break }
                await refresh()
            }
        }
    }

    private func refresh() async {
        let list = await CommandemReviews.list(commandemPath: model.commandemPath)
        // Change-detected (the render-storm lesson): this runs on a 20s
        // poll, and an unconditional assign re-rendered every PRRow --
        // collapsing any in-progress diff scroll position churn -- even
        // when nothing changed upstream.
        if list != prs { prs = list }
        if expanded == nil {
            expanded = Self.initialExpansion(initialReviewID, in: list)
        }
        if loading { loading = false }
    }

    static func initialExpansion(_ preferred: String?, in prs: [CommandemReviews.PR]) -> String? {
        guard let preferred, prs.contains(where: { $0.id == preferred }) else { return nil }
        return preferred
    }
}

// PRRow is one PR: a header with meta + quick actions, and (when expanded) the
// diff, an on-demand AI review, and a comment box.
private struct PRRow: View {
    let pr: CommandemReviews.PR
    let model: CommandemModel
    let isExpanded: Bool
    let preview: Bool
    @Binding var working: Bool
    let onToggle: () -> Void
    let onActed: () -> Void

    @State private var diff: String = ""
    @State private var diffLoading = false
    @State private var aiFindings: [String] = []
    @State private var aiLoading = false
    @State private var comment = ""
    @State private var actionMsg: String?

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Button(action: onToggle) {
                HStack(spacing: Space.sm) {
                    Image(systemName: isExpanded ? "chevron.down" : "chevron.right")
                        .font(.caption).foregroundStyle(.secondary)
                    VStack(alignment: .leading, spacing: 2) {
                        Text("#\(pr.number)  \(pr.title)").font(.callout).bold()
                            .lineLimit(1)
                        Text("\(pr.project) · \(pr.author) · \(pr.age) · \(pr.baseRefName) ← \(pr.headRefName)")
                            .font(.caption2).foregroundStyle(.secondary).lineLimit(1)
                    }
                    Spacer()
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if isExpanded {
                actionBar
                if let actionMsg {
                    Text(actionMsg).font(.caption).foregroundStyle(.secondary)
                }
                aiSection
                diffSection
            }
        }
        .padding(10)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.06),
                       in: RoundedRectangle(cornerRadius: Radius.md))
        .task(id: isExpanded) { if isExpanded && !preview { await loadDiff() } }
    }

    private var actionBar: some View {
        HStack(spacing: Space.sm) {
            Button {
                run(.approve, "Approved")
            } label: { Label("Approve", systemImage: "checkmark.circle") }
                .tint(.green)
            Button {
                run(.requestChanges, "Requested changes", body: comment)
            } label: { Label("Request changes", systemImage: "exclamationmark.bubble") }
                .tint(.orange)
            Button {
                run(.merge, "Merged")
            } label: { Label("Merge", systemImage: "arrow.triangle.merge") }
            Spacer()
            Link(destination: URL(string: pr.url) ?? URL(string: "https://github.com")!) {
                Label("GitHub", systemImage: "arrow.up.forward.square")
            }
        }
        .buttonStyle(.bordered)
        .controlSize(.small)
        .disabled(working)
    }

    private var aiSection: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            HStack {
                Button {
                    Task {
                        aiLoading = true
                        aiFindings = await CommandemReviews.aiReview(
                            commandemPath: model.commandemPath, project: pr.project, number: pr.number)
                        aiLoading = false
                    }
                } label: { Label("AI review", systemImage: "sparkles") }
                    .buttonStyle(.borderedProminent).controlSize(.small)
                    .disabled(aiLoading)
                if aiLoading { ProgressView().controlSize(.small) }
                Spacer()
            }
            if !aiFindings.isEmpty {
                VStack(alignment: .leading, spacing: 2) {
                    ForEach(Array(aiFindings.enumerated()), id: \.offset) { _, f in
                        Text(f).font(.caption).textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                .padding(Space.sm)
                .background(Color.accentColor.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.sm))
                HStack {
                    TextField("Comment (used with Request changes)…", text: $comment)
                        .textFieldStyle(.roundedBorder)
                    Button("Post AI as comment") {
                        run(.comment, "Commented", body: aiFindings.joined(separator: "\n"))
                    }
                    .controlSize(.small).disabled(working)
                }
            }
        }
    }

    private var diffSection: some View {
        Group {
            if diffLoading {
                HStack { ProgressView().controlSize(.small); Text("Loading diff…").font(.caption) }
            } else if !diff.isEmpty {
                // FLAT + budgeted, deliberately NOT a nested ScrollView: this
                // row sits in the dialog's outer LazyVStack scroller, and a
                // nested `ScrollView {...}.frame(maxHeight:)` gets probed for
                // its IDEAL content size by the proposal fan-out, defeating
                // DiffText's laziness (the captured branch-review 5.6s wedge,
                // hang_2026-08-10T15-53-26Z -- same class, one commit early).
                DiffText(raw: diff, lineCap: DiffText.embeddedLineCap)
                    .padding(6)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .themedSurface(.inset, fallback: Color.black.opacity(0.15),
                                   in: RoundedRectangle(cornerRadius: Radius.sm))
            }
        }
    }

    private func loadDiff() async {
        guard diff.isEmpty else { return }
        diffLoading = true
        diff = await CommandemReviews.diff(commandemPath: model.commandemPath,
                                         project: pr.project, number: pr.number)
        diffLoading = false
    }

    private func run(_ action: CommandemReviews.Action, _ verb: String, body: String? = nil) {
        Task {
            working = true
            let r = await CommandemReviews.act(commandemPath: model.commandemPath,
                                             project: pr.project, number: pr.number,
                                             action: action, body: body)
            working = false
            actionMsg = r.ok ? "\(verb) #\(pr.number)." : "Failed: \(r.message)"
            if r.ok { onActed() }
        }
    }
}
