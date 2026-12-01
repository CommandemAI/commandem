import SwiftUI

// ReviewsDialog is the cross-project peer-review inbox: every GitHub PR
// awaiting your review, and everything you need to act on it without leaving
// Commandem -- the diff, an on-demand AI review, and approve / request-changes /
// comment / merge. It mirrors AgentsDialog's shape (a polling sheet over a
// commandem --json feed) and shells the `reviews`/`review --pr`/`pr` verbs.
struct ReviewsDialog: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    var initialReviewID: String? = nil
    @Environment(\.dismiss) private var dismiss
    /// Non-nil when mounted as a main-window super-pane (WorkPane); the chrome owns title and close.
    var paneHost: WorkPaneHost? = nil
    private var inPane: Bool { paneHost != nil }
    // Injected fixture PRs for the snapshot harness (skips the async load).
    var previewPRs: [CommandemReviews.PR]? = nil

    @State private var prs: [CommandemReviews.PR] = []
    @State private var loading = true
    @State private var expanded: String?          // PR.id currently open
    @State private var working = false
    /// A load that FAILED says so; it is never shown as "no PRs".
    @State private var loadError: String?
    @State private var loadCounter = LoadCounter()
    /// A PR the caller asked to land on; applied as soon as the list has it, then
    /// cleared so the 20s poll cannot re-expand a row the user collapsed.
    @State private var wantedFocus: String?

    var body: some View {
        let _ = RenderWatch.tick("ReviewsDialog", context: renderContext)
        VStack(alignment: .leading, spacing: Space.md) {
            HStack {
                if !inPane {
                    Image(systemName: "checkmark.seal")
                    Text("Peer review").font(.title2).bold()
                }
                Spacer()
                Button {
                    Task { await refresh() }
                } label: { Image(systemName: "arrow.clockwise") }
                    .help("Refresh")
                if !inPane {
                    Button("Done") { dismiss() }
                        .keyboardShortcut(.cancelAction)
                }
            }

            if loading {
                Spacer()
                ProgressView("Loading PRs…").frame(maxWidth: .infinity)
                Spacer()
            } else if prs.isEmpty, let loadError {
                VStack(spacing: Space.sm) {
                    ContentUnavailableCompat(
                        title: "Couldn't load PRs",
                        systemImage: "exclamationmark.triangle",
                        description: loadError)
                    Button("Try again") { Task { await refresh() } }
                        .controlSize(.small)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if prs.isEmpty {
                ContentUnavailableCompat(
                    title: "No PRs awaiting you",
                    systemImage: "checkmark.seal",
                    description: "PRs review-requested from or assigned to you across all repos show up here.")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                if let loadError {
                    Text("Couldn't refresh (showing the last list): \(loadError)")
                        .font(.caption).foregroundStyle(.red).lineLimit(3)
                }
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
        .frame(minWidth: inPane ? nil : 780, idealWidth: inPane ? nil : 780,
               maxWidth: inPane ? .infinity : nil,
               minHeight: inPane ? nil : 600, idealHeight: inPane ? nil : 600,
               maxHeight: inPane ? .infinity : nil)
        // No unsaved-work prompt: a typed comment and a paid AI result survive a close
        // in ReviewsSession, so "Discard and close" would be false. A review still
        // running when the pane closes is flagged on its row when the pane reopens.
        // A new focus request on an already-open pane expands that row in place.
        // (It used to re-key the whole pane, which remounted it and restarted
        // the `gh` fan-out.)
        .onChange(of: initialReviewID) { _, new in
            wantedFocus = new
            applyFocus()
        }
        .task {
            wantedFocus = initialReviewID
            if let previewPRs {
                prs = previewPRs
                applyFocus()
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
        let generation = loadCounter.next()
        let outcome = await CommandemReviews.listOutcome(commandemPath: model.commandemPath)
        // Only the newest load may publish; a cancelled one (pane closed) never does.
        guard loadCounter.isCurrent(generation), !Task.isCancelled else { return }
        switch outcome {
        case .loaded(let list):
            // Change-detected (the render-storm lesson): this runs on a 20s
            // poll, and an unconditional assign re-rendered every PRRow even
            // when nothing changed upstream.
            if list != prs { prs = list }
            if loadError != nil { loadError = nil }
            ReviewsSession.shared.prune(keeping: list.map(\.id))
            applyFocus()
        case .failed(let message):
            // Keep the last good list; state plainly that this load failed.
            if loadError != message { loadError = message }
        }
        if loading { loading = false }
    }

    private func applyFocus() {
        guard let wanted = wantedFocus, let id = Self.initialExpansion(wanted, in: prs) else { return }
        expanded = id
        wantedFocus = nil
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

    init(pr: CommandemReviews.PR, model: CommandemModel, isExpanded: Bool, preview: Bool,
         working: Binding<Bool>, onToggle: @escaping () -> Void, onActed: @escaping () -> Void) {
        self.pr = pr; self.model = model; self.isExpanded = isExpanded; self.preview = preview
        self._working = working; self.onToggle = onToggle; self.onActed = onActed
        self._comment = State(initialValue: ReviewsSession.shared.comment(for: pr.id))
    }

    @State private var diff: String = ""
    @State private var diffLoading = false
    // Typed comment and the paid AI result live in ReviewsSession so closing
    // the pane (the sidebar does) does not lose them. The comment is a local
    // draft seeded from, and written through to, the session.
    @State private var comment: String
    private var session: ReviewsSession { ReviewsSession.shared }
    private var aiResult: ReviewsSession.AIResult? { session.results[pr.id] }
    private var aiFindings: [String] { aiResult?.findings ?? [] }
    private var aiLoading: Bool { session.loadingIDs.contains(pr.id) }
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
                    // Visible while the row is collapsed, including after the pane was
                    // closed and reopened: the paid review runs (and lands) in ReviewsSession.
                    if aiLoading {
                        HStack(spacing: 4) { ProgressView().controlSize(.mini); Text("AI review running").font(.caption2) }
                            .foregroundStyle(.secondary)
                    } else if aiResult != nil {
                        Label("AI review ready", systemImage: "sparkles").font(.caption2).foregroundStyle(.secondary)
                    }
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
        .onChange(of: comment) { _, text in session.setComment(text, for: pr.id) }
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
            LinkOpenWebLink(url: URL(string: pr.url) ?? URL(string: "https://github.com")!) {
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
                    let path = model.commandemPath, project = pr.project, number = pr.number
                    session.startAIReview(id: pr.id) {
                        await CommandemReviews.aiReview(commandemPath: path, project: project, number: number)
                    }
                } label: { Label(aiResult == nil ? "AI review" : "Run AI review again", systemImage: "sparkles") }
                    .buttonStyle(.borderedProminent).controlSize(.small)
                    .disabled(aiLoading)
                if aiLoading { ProgressView().controlSize(.small) }
                Spacer()
            }
            if let aiResult {
                Text("Ran \(aiResult.at.formatted(date: .omitted, time: .shortened)); kept until you run it again.")
                    .font(.caption2).foregroundStyle(.secondary)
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
