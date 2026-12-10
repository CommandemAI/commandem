import Foundation

// ReviewDashboard: the pure layout behind the Review dashboard (Mission
// m-fd46e6ce; Fable's spec /tmp/briefs/review-dashboard-spec.md, 2026-11-19).
// Review is the decision desk: what waits for a merge or reject, with the
// evidence for each.
//
// Rules held here:
// - Verified comes ONLY from Go's verdict.trust_state == "verified". Neither
//   the stop reason "verified" nor verdict.outcome "verified" counts: those
//   say a verify command passed, not that the check was seen to fail on the
//   unchanged base.
// - Only branch_state "open" is a card. A branch whose state Go could not
//   read is listed in the document as "Branch state unknown", with Diff and
//   Reject but no Merge.
// - Unknown is never zero: an unread or failed pull-request source reads
//   "Not read" or "Could not read".
// - At most cardCap cards; the rest continue in ONE document (ReviewDoc).

enum ReviewFilter: String, Equatable {
    case toDecide, failed, pullRequests
}

struct ReviewTileCounts: Equatable {
    var toDecide: Int
    var unreadable: Int
    /// Oldest open to-decide row, RFC3339; nil when none.
    var oldest: String?
    var verified: Int
    var passedUnproven: Int
    var notChecked: Int
    var failed: Int
    /// nil = not read; failure carries the first line.
    var pullRequests: Int?
    var pullRequestError: String?
    var merged: Int?
    var rejected: Int?
}

/// One to-decide card.
struct ReviewCard: Equatable, Identifiable {
    let row: ReviewRow
    let trust: String
    let trustState: String?
    let trustLabel: String
    let trustHelp: String
    let ended: String
    let knownBy: String
    let agentSays: String?
    let kind: String
    let agent: String?
    let missionRef: String?
    var id: String { row.id }
}

struct ReviewDerived: Equatable {
    var counts: ReviewTileCounts
    var cards: [ReviewCard]
    /// Open rows past the card cap, continued in the document.
    var hiddenCards: Int
    var sections: [ReviewSectionPlan]
    var document: ReviewDoc.Document
    var emptyLine: String?
    /// Says why a tile filter shows nothing; nil when the filter has content or is off.
    var filteredEmptyLine: String? = nil
}

/// What the Review pane shows when its list is empty, and why. Decided in
/// Go-free pure Swift so a test can see it fail (never computed in body).
struct ReviewEmptyState: Equatable {
    enum Kind: Equatable { case nothingToReview, filterHidesAll }
    var kind: Kind
    var line: String
    var icon: String
    var actionLabel: String
}

enum ReviewDashboard {
    static let cardCap = 6

    /// nil when the pane has items. A tile filter that hides everything says so
    /// and offers to clear it; otherwise the pane says why it is empty and
    /// offers the Run Reports pane, where finished work is recorded.
    static func emptyState(itemCount: Int, filter: ReviewFilter?) -> ReviewEmptyState? {
        guard itemCount == 0 else { return nil }
        if filter != nil {
            return ReviewEmptyState(kind: .filterHidesAll, line: "Nothing matches this filter.",
                                    icon: "line.3.horizontal.decrease.circle", actionLabel: "Clear filter")
        }
        return ReviewEmptyState(kind: .nothingToReview,
                                line: "Nothing to review. Finished agent work lands here with its checks.",
                                icon: "checkmark.seal", actionLabel: "Open Run Reports")
    }
    static let verifiedHelp = "Verified means the check failed on the unchanged base and passed on the work. "
        + "Operation results are not attached to receipts yet, so this can undercount."

    static func isOpen(_ r: ReceiptJSON) -> Bool { !(r.branch ?? "").isEmpty && r.branch_state == "open" }
    static func isUnreadable(_ r: ReceiptJSON) -> Bool { !(r.branch ?? "").isEmpty && r.branch_state == nil }

    /// Card order: verified, then check passed but unproven, then the rest,
    /// then failed, tampered or could not run. Newest first inside a tier.
    static func tier(_ r: ReceiptJSON) -> Int {
        switch MissionTrustStateVocab.from(r.verdict?.trust_state) {
        case .verified: return 0
        case .checkPassedUnproven: return 1
        case .failed, .tampered, .couldNotRun: return 3
        default: return 2
        }
    }

    /// Sections a tile filter keeps in the document; nil keeps every one.
    static func documentSections(for filter: ReviewFilter?) -> Set<ReviewSectionID>? {
        switch filter {
        case nil: return nil
        case .toDecide?: return [.toDecide, .branchUnknown]
        case .failed?: return [.failedOrStopped]
        case .pullRequests?: return [.pullRequests]
        }
    }

    static func derive(input: ReviewInput, scope: BridgeScope, now: Date, filter: ReviewFilter? = nil,
                       expanded: Set<ReviewSectionID> = []) -> ReviewDerived {
        let project = scope.project
        let scoped = input.receipts.filter { project == nil || $0.project == project }
        let open = scoped.filter(isOpen).sorted {
            let (a, b) = (tier($0), tier($1))
            return a != b ? a < b : $0.finished_at > $1.finished_at
        }
        let sections = ReviewPlan.plan(input: input, scope: scope, now: now)
        let failed = sections.first { $0.section == .failedOrStopped }?.total ?? 0

        var c = ReviewTileCounts(toDecide: open.count, unreadable: scoped.filter(isUnreadable).count,
                                 oldest: open.map(\.finished_at).min(), verified: 0, passedUnproven: 0, notChecked: 0,
                                 failed: failed, pullRequests: nil, pullRequestError: input.pullRequestError,
                                 merged: input.decided?.merged, rejected: input.decided?.rejected)
        for r in open {
            switch MissionTrustStateVocab.from(r.verdict?.trust_state) {
            case .verified: c.verified += 1
            case .checkPassedUnproven: c.passedUnproven += 1
            default: c.notChecked += 1
            }
        }
        if input.pullRequestError == nil, let prs = input.pullRequests {
            c.pullRequests = prs.filter { project == nil || $0.project == project }.count
        }
        if input.decided?.count == nil { c.merged = nil; c.rejected = nil }

        let cards = open.prefix(cardCap).map(card)
        // The document carries everything that is not a card: the open rows
        // past the cap, branch-unknown rows, failed or stopped runs, pull
        // requests and the runs-from-7-days line.
        var docSections: [ReviewSectionPlan] = []
        let rest = open.dropFirst(cardCap).map(ReviewPlan.branchRow)
        if !rest.isEmpty {
            docSections.append(ReviewSectionPlan(section: .toDecide, rows: rest, total: rest.count))
        }
        for s in sections where s.section != .toDecide { docSections.append(s) }
        if let keep = documentSections(for: filter) { docSections.removeAll { !keep.contains($0.section) } }
        let doc = ReviewDoc.build(sections: docSections, now: now, expanded: expanded, quietWhenEmpty: true)
        var empty: String? = open.isEmpty ? emptyLine(scoped) : nil
        if let e = empty, c.unreadable > 0 {
            let n = c.unreadable
            empty = e + (n == 1 ? " 1 branch could not be read; it is listed below without Merge."
                                : " \(n) branches could not be read; they are listed below without Merge.")
        }
        return ReviewDerived(counts: c, cards: cards, hiddenCards: rest.count, sections: docSections,
                             document: doc, emptyLine: empty,
                             filteredEmptyLine: filteredEmpty(filter, document: doc))
    }

    /// A tile filter whose section has nothing to list says so, never a blank pane.
    /// The to-decide filter has its own line (`emptyLine`).
    static func filteredEmpty(_ filter: ReviewFilter?, document: ReviewDoc.Document) -> String? {
        guard document.text.characters.isEmpty else { return nil }
        switch filter {
        case .failed?: return "Nothing failed or stopped in the last 48 hours."
        case .pullRequests?: return "No open pull requests."
        default: return nil
        }
    }

    /// "Nothing to decide." plus the newest decided branch, claiming no time:
    /// a receipt carries no decision timestamp.
    static func emptyLine(_ receipts: [ReceiptJSON]) -> String {
        let decided = receipts.filter { $0.branch_state == "merged" || $0.branch_state == "rejected" }
            .max { $0.finished_at < $1.finished_at }
        guard let d = decided else { return "Nothing to decide." }
        return "Nothing to decide. Last decided: \(d.project) (\(d.branch_state ?? ""))."
    }

    static func card(_ r: ReceiptJSON) -> ReviewCard {
        let t = receiptTrust(r)
        let note = (r.blocked_note ?? "").isEmpty ? nil : BridgeDoc.clip(r.blocked_note ?? "", 200)
        return ReviewCard(row: ReviewPlan.branchRow(r), trust: t.trust, trustState: t.state, trustLabel: t.label,
                          trustHelp: receiptTrustHover(t), ended: r.reasonLabel,
                          knownBy: BridgeDoc.clip((r.verdict?.known_by ?? "").isEmpty ? "Not reported." : (r.verdict?.known_by ?? ""), 200),
                          agentSays: note, kind: r.kind, agent: r.agent.map(ChatAgentPrefs.label),
                          missionRef: (r.mission_ref ?? "").isEmpty ? nil : r.mission_ref)
    }

    // MARK: tiles

    static func tiles(_ c: ReviewTileCounts, now: Date) -> [OverviewTile] {
        var out: [OverviewTile] = []
        var support: [String] = []
        if c.unreadable > 0 { support.append("\(c.unreadable) unreadable") }
        if let o = c.oldest, let age = dashAge(o, now: now) { support.append("oldest " + age.replacingOccurrences(of: " ago", with: "")) }
        out.append(OverviewTile(id: "toDecide", label: "To decide", value: "\(c.toDecide)",
                                detail: support.isEmpty ? (c.toDecide == 0 ? "Nothing open" : "Open branches") : support.joined(separator: " · "),
                                systemImage: "arrow.triangle.merge", tone: c.toDecide > 0 ? .needsYou : .neutral,
                                destinationLabel: "Show",
                                help: "Branches whose state Go read as open. A branch whose state could not be read is listed separately, without Merge."))
        let d = c.toDecide
        out.append(OverviewTile(id: "verified", label: "Verified by check", value: "\(c.verified) of \(d)",
                                detail: "\(c.passedUnproven) unproven · \(c.notChecked) unchecked",
                                systemImage: c.verified > 0 ? "checkmark.seal.fill" : "circle",
                                tone: d > 0 && c.verified == d ? .good : .neutral, unknown: d == 0,
                                help: verifiedHelp))
        out.append(OverviewTile(id: "failed", label: "Failed or stopped", value: "\(c.failed)",
                                detail: "Last 48 hours", systemImage: "xmark.octagon",
                                tone: c.failed > 0 ? .failed : .neutral, destinationLabel: "Show",
                                help: ReviewPlan.windowNote))
        if let err = c.pullRequestError, err.contains(CommandemReviews.ghMissingPhrase) {
            // No gh on this Mac is a setup fact, not a failed read.
            out.append(OverviewTile(id: "pullRequests", label: "Pull requests", value: "Not set up",
                                    detail: CommandemReviews.ghMissingPhrase, systemImage: "arrow.triangle.pull",
                                    unknown: true,
                                    help: "Install it with `brew install gh`, then run `gh auth login`."))
        } else if let err = c.pullRequestError {
            out.append(OverviewTile(id: "pullRequests", label: "Pull requests", value: "Could not read",
                                    detail: BridgeDoc.clip(err.components(separatedBy: "\n").first ?? err, 80),
                                    systemImage: "arrow.triangle.pull", unknown: true, help: err))
        } else if let n = c.pullRequests {
            out.append(OverviewTile(id: "pullRequests", label: "Pull requests", value: "\(n)",
                                    detail: n == 0 ? "None open" : "Open for review", systemImage: "arrow.triangle.pull",
                                    destinationLabel: "Show"))
        } else {
            out.append(OverviewTile(id: "pullRequests", label: "Pull requests", value: "Not read",
                                    detail: "Reading pull requests", systemImage: "arrow.triangle.pull", unknown: true))
        }
        if let m = c.merged, let r = c.rejected {
            out.append(OverviewTile(id: "decided", label: "Runs from 7 days", value: "\(m + r)",
                                    detail: "\(m) merged, \(r) rejected", systemImage: "clock.arrow.circlepath",
                                    destinationLabel: "Reports",
                                    help: "Merged and rejected branches among runs that finished in the last 7 days, by run finish time. Receipts carry no decision time."))
        } else {
            out.append(OverviewTile(id: "decided", label: "Runs from 7 days", value: "Unknown",
                                    detail: "Branch states not read", systemImage: "clock.arrow.circlepath", unknown: true,
                                    destinationLabel: "Reports"))
        }
        return out
    }

    static func toggled(_ current: ReviewFilter?, tile id: String) -> ReviewFilter? {
        guard let f = ReviewFilter(rawValue: id) else { return current }
        return current == f ? nil : f
    }
}
