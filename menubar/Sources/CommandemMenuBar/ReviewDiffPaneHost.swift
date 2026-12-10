import SwiftUI

// Review redesign lane D (spec: orchestration/evidence/review-redesign-spec.md section 5D). Feeds the
// Review pane from the existing derivation: the pure ReviewDiffPaneFeed maps ReviewDerived to pane
// items and a `commandem diff <project> --branch <ref> --json` run to pane content; the host owns the
// selection, fetches off the main actor and hands the pane its closures. No git runs here.

enum ReviewDiffPaneFeed {
    static let itemCap = 200

    /// Open branches first (the card order), then branches whose state could not be read (no Merge), then
    /// failed or stopped runs (no Merge; a run with no branch has no diff).
    static func items(_ derived: ReviewDerived, now: Date) -> [ReviewDiffPaneItem] {
        var out: [ReviewDiffPaneItem] = []
        for card in derived.cards {
            out.append(ReviewDiffPaneItem(
                id: card.row.id, project: card.row.project, headline: card.row.headline,
                age: dashAge(card.row.finishedAt, now: now) ?? "age unknown", stat: card.row.diffStat ?? "",
                trustState: card.trustState, trustLabel: card.trustLabel, knownBy: card.knownBy,
                agentSays: card.agentSays, mission: card.missionRef, canMerge: true,
                missingHalf: missingHalf(card.trustState)))
        }
        for section in derived.sections where section.section == .branchUnknown || section.section == .failedOrStopped {
            for row in section.rows where row.kind != .pullRequest {
                out.append(ReviewDiffPaneItem(
                    id: row.id, project: row.project, headline: row.headline,
                    age: dashAge(row.finishedAt, now: now) ?? "age unknown", stat: row.diffStat ?? "",
                    trustState: nil, trustLabel: row.verdict.isEmpty ? "Not verified" : row.verdict,
                    knownBy: row.knownBy.isEmpty ? "Not reported." : row.knownBy, canMerge: false,
                    missingHalf: section.section == .branchUnknown ? "Branch state could not be read, so Merge is off." : nil))
            }
        }
        if out.count > itemCap { out = Array(out.prefix(itemCap)) }
        return out
    }

    /// Says which half of "verified" is missing; nil when the trust state is verified.
    static func missingHalf(_ trustState: String?) -> String? {
        switch MissionTrustStateVocab.from(trustState) {
        case .verified: return nil
        case .checkPassedUnproven:
            return "The check passed on the work, but nobody saw it fail on the unchanged base."
        default: return "No check has verified this work."
        }
    }

    static func fetchArguments(project: String, branch: String) -> [String] {
        ["diff", project, "--branch", branch, "--json"]
    }

    /// One `diff --branch --json` run as pane content. A failed run is never an empty diff.
    static func content(ok: Bool, output: String, detail: String) -> ReviewDiffContent {
        let why = detail.trimmingCharacters(in: .whitespacesAndNewlines)
        guard ok else {
            if why.contains("was not found") { return .branchGone }
            return .error(why.isEmpty ? "The diff command failed." : String(why.prefix(300)))
        }
        guard let data = output.data(using: .utf8), let diff = BranchDiff.decode(data) else {
            return .error("The diff was not valid JSON (the app and CLI may disagree on its shape).")
        }
        return .ready(diff)
    }

    /// The whole branch as one text, for the per-project dialog's flat diff view: the stat line, then each
    /// file's patch (a binary file is named). A failed read says why, never "(no diff)".
    static func plainText(_ content: ReviewDiffContent) -> String {
        switch content {
        case .loading: return ""
        case .branchGone: return "Branch no longer exists."
        case .error(let why): return "Diff could not be read: " + (why.split(separator: "\n").first.map(String.init) ?? why)
        case .ready(let d):
            var parts: [String] = []
            if let stat = d.stat, !stat.isEmpty { parts.append(stat) }
            if !d.merge_base_found { parts.append("(no merge base with HEAD; showing the branch against HEAD)") }
            for f in d.files { parts.append(f.binary ? "\(f.path): binary file, no text diff" : f.patch) }
            if d.truncated { parts.append("Showing \(d.files.count) of \(d.total_files) files. Open in editor for the rest.") }
            return parts.joined(separator: "\n\n")
        }
    }

    /// The URL a pane button opens: the row's own bridge action, so Merge keeps its confirmation.
    static func actionURL(_ derived: ReviewDerived, id: String, verb: BridgeAction.Verb) -> URL? {
        let rows = derived.cards.map(\.row) + derived.sections.flatMap(\.rows)
        guard let action = rows.first(where: { $0.id == id })?.actions.first(where: { $0.verb == verb }) else { return nil }
        return BridgeDoc.url(for: action)
    }

    /// (project, branch) for an item id; nil for a run with no branch.
    static func target(_ derived: ReviewDerived, id: String) -> (project: String, branch: String)? {
        let rows = derived.cards.map(\.row) + derived.sections.flatMap(\.rows)
        guard let row = rows.first(where: { $0.id == id }), let branch = row.branch, !branch.isEmpty else { return nil }
        return (row.project, branch)
    }
}

struct ReviewDiffPaneHost: View {
    let derived: ReviewDerived
    let now: Date
    let commandemPath: String?
    /// Snapshot seam: a preview never shells; it shows this content.
    var previewContent: ReviewDiffContent? = nil
    var forcedWidth: CGFloat? = nil
    /// The tile filter in force, so an empty list can say it is the filter.
    var filter: ReviewFilter? = nil
    var onEmptyAction: (ReviewEmptyState.Kind) -> Void = { _ in }

    @Environment(\.openURL) private var openURL
    @State private var selection = ReviewSelection()
    @State private var cache: [String: ReviewDiffContent] = [:]

    private var items: [ReviewDiffPaneItem] { ReviewDiffPaneFeed.items(derived, now: now) }
    private var selectedID: String? { items.first { $0.id == selection.item }?.id ?? items.first?.id }

    /// Keyed by the row identity and its stat, so a branch that grew refetches.
    private var fetchKey: String {
        guard let id = selectedID, let item = items.first(where: { $0.id == id }) else { return "" }
        return id + "\t" + item.stat
    }

    private var emptyState: ReviewEmptyState? { ReviewDashboard.emptyState(itemCount: items.count, filter: filter) }

    private var content: ReviewDiffContent {
        if let previewContent { return previewContent }
        guard let id = selectedID else { return .loading }
        if ReviewDiffPaneFeed.target(derived, id: id) == nil { return .error("This run has no branch to show.") }
        return cache[fetchKey] ?? .loading
    }

    var body: some View {
        let list = items
        ReviewDiffPane(items: list, content: content, selection: $selection,
                       countLine: ReviewCountStrip.line(derived.counts),
                       emptyLine: list.isEmpty ? (derived.emptyLine ?? "Nothing to decide.") : nil,
                       emptyState: emptyState, emptyAction: { if let k = emptyState?.kind { onEmptyAction(k) } },
                       actions: actions, forcedWidth: forcedWidth)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .clipped()
            .task(id: fetchKey) { await fetch() }
    }

    private var actions: ReviewDiffActions {
        func open(_ id: String, _ verb: BridgeAction.Verb) {
            if let url = ReviewDiffPaneFeed.actionURL(derived, id: id, verb: verb) { openURL(url) }
        }
        return ReviewDiffActions(merge: { open($0, .merge) }, reject: { open($0, .reject) },
                                 retry: { open($0, .retry) }, debrief: { open($0, .debrief) })
    }

    private func fetch() async {
        guard previewContent == nil, let id = selectedID, let target = ReviewDiffPaneFeed.target(derived, id: id) else { return }
        let key = fetchKey
        if cache[key] != nil { return }
        let r = await CommandemExec.capture(commandemPath: commandemPath,
            ReviewDiffPaneFeed.fetchArguments(project: target.project, branch: target.branch))
        if Task.isCancelled { return }
        cache[key] = ReviewDiffPaneFeed.content(ok: r.ok, output: r.output, detail: r.combined)
    }
}
