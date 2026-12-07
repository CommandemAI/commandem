import SwiftUI

// ReviewDoc: the Review screen's scrolled region as ONE attributed document
// (design-review 10 section 3, build order 18 slice B2). NO entry point yet.
//
// Affordance ledger (written before this code, see the Mission comment).
// Stays as link runs: Diff, Merge, Reject, Debrief, Retry, Retry on another
// account (Merge and Reject keep today's confirm: the document emits a link,
// the host shows MergeConfirmSheet / the discard dialog). Moves: the inline
// diff preview becomes the Diff sheet. Lost: seeing a diff without a click, and
// the per-card Summarize / AI Review buttons (they move behind the Diff sheet,
// not built here). Nothing in this file merges, rejects or runs git.
//
// Missing facts read "unknown": a receipt without `branch_state` is shown with
// "branch state unknown" (never "open"), and a source that was not read is one
// sentence, never an empty list.

struct ReviewInput: Equatable {
    var receipts: [ReceiptJSON] = []
    /// nil = `reviews --json` not read.
    var pullRequests: [CommandemReviews.PR]? = nil
    /// The pull-request read failed: its first line. Never shown as "not read yet".
    var pullRequestError: String? = nil
    /// Decided summary for the period, nil = not read.
    var decided: ReviewDecided? = nil
}

struct ReviewDecided: Equatable {
    var period: String
    var count: Int?
    var merged: Int?
    var rejected: Int?
    /// List-price estimate in dollars, nil = unknown. Never reported spend.
    var estimatedCostUSD: Double?
}

enum ReviewSectionID: String, CaseIterable, Equatable {
    case toDecide, branchUnknown, failedOrStopped, pullRequests, decided
    var title: String {
        switch self {
        case .toDecide: return "To decide"
        case .branchUnknown: return "Branch state unknown"
        case .failedOrStopped: return "Failed or stopped"
        case .pullRequests: return "Pull requests"
        case .decided: return "Decided"
        }
    }
}

struct ReviewRow: Equatable, Identifiable {
    enum Kind: String, Equatable { case branch, failed, pullRequest }
    let id: String
    let kind: Kind
    let project: String
    let headline: String
    var verdict: String = ""
    /// Go's "how it is known" for the verdict (which check, run, arm).
    /// Empty when the CLI sent none; then no secondary line is drawn.
    var knownBy: String = ""
    var branch: String? = nil
    /// "open", "merged", "rejected", "gone" or nil = unknown.
    var branchState: String? = nil
    var diffStat: String? = nil
    var finishedAt: String? = nil
    var forSignal: String? = nil
    var detail: String = ""
    var actions: [BridgeAction] = []
}

struct ReviewSectionPlan: Equatable, Identifiable {
    let section: ReviewSectionID
    var rows: [ReviewRow] = []
    var total: Int = 0
    var line: String? = nil
    var id: ReviewSectionID { section }
}

enum ReviewPlan {
    /// Failed and stopped runs stay in Review for this long (the same 48 hours the
    /// needs-you list states; stated on screen by the document).
    static let failedWindowSeconds: TimeInterval = 48 * 3600
    static let windowNote = "Failed or stopped runs from the last 48 hours."

    static func plan(input: ReviewInput, scope: BridgeScope, now: Date) -> [ReviewSectionPlan] {
        let project = scope.project
        func inScope(_ p: String) -> Bool { project == nil || p == project }
        var out: [ReviewSectionPlan] = []

        // To decide: a receipt with a branch not yet merged, rejected or gone.
        // An absent branch_state is shown as unknown rather than guessed open.
        var decide: [ReviewRow] = []
        var unknown: [ReviewRow] = []
        var failed: [ReviewRow] = []
        for r in input.receipts where inScope(r.project) {
            let hasBranch = !(r.branch ?? "").isEmpty
            let state = r.branch_state
            if hasBranch, state == "open" {
                decide.append(branchRow(r))
            } else if hasBranch, state == nil {
                // Go could not read the branch: no Merge until it can.
                var row = branchRow(r)
                row.actions.removeAll { $0.verb == .merge }
                unknown.append(row)
            } else if !hasBranch, isFailure(r.reason), let at = ISODateCache.parse(r.finished_at),
                      now.timeIntervalSince(at) <= failedWindowSeconds {
                failed.append(failedRow(r))
            }
        }
        decide.sort { ($0.finishedAt ?? "") > ($1.finishedAt ?? "") }
        failed.sort { ($0.finishedAt ?? "") > ($1.finishedAt ?? "") }
        unknown.sort { ($0.finishedAt ?? "") > ($1.finishedAt ?? "") }
        if !decide.isEmpty { out.append(ReviewSectionPlan(section: .toDecide, rows: decide, total: decide.count)) }
        if !unknown.isEmpty { out.append(ReviewSectionPlan(section: .branchUnknown, rows: unknown, total: unknown.count)) }
        if !failed.isEmpty { out.append(ReviewSectionPlan(section: .failedOrStopped, rows: failed, total: failed.count)) }

        switch input.pullRequests {
        case nil where input.pullRequestError?.contains(CommandemReviews.ghMissingPhrase) == true:
            out.append(ReviewSectionPlan(section: .pullRequests,
                                         line: "Pull requests: \(CommandemReviews.ghMissingPhrase). Install it with `brew install gh`."))
        case nil where input.pullRequestError != nil:
            out.append(ReviewSectionPlan(section: .pullRequests,
                                         line: "Pull requests: could not read (\(BridgeDoc.clip(input.pullRequestError ?? "", 160)))."))
        case nil:
            out.append(ReviewSectionPlan(section: .pullRequests, line: "Pull requests: not read yet."))
        case let prs?:
            let rows = prs.filter { inScope($0.project) }.map(prRow)
            if !rows.isEmpty { out.append(ReviewSectionPlan(section: .pullRequests, rows: rows, total: rows.count)) }
        }

        out.append(ReviewSectionPlan(section: .decided, line: decidedLine(input.decided)))
        return out
    }

    static func isFailure(_ reason: String) -> Bool {
        // The gate outcomes mirror DebriefDoc.reasonText: a rejected, vacuous,
        // inconclusive or tampered check ended the run as failed.
        ["error", "quota_exhausted", "verify-failed", "max-turns", "budget", "stopped", "killed", "failed",
         "gate-rejected", "gate-vacuous", "gate-inconclusive", "gate-tampered"].contains(reason)
    }

    static func branchRow(_ r: ReceiptJSON) -> ReviewRow {
        let id = r.run_id ?? r.id
        let stateWord = r.branch_state == "open" ? "branch open" : "branch state unknown"
        var actions = [
            BridgeAction(verb: .diff, targetID: id, label: "Diff"),
            BridgeAction(verb: .merge, targetID: id, label: "Merge", confirm: true),
            BridgeAction(verb: .reject, targetID: id, label: "Reject", confirm: true),
        ]
        if r.run_id != nil {
            actions.append(BridgeAction(verb: .debrief, targetID: id, label: "Debrief"))
            actions.append(BridgeAction(verb: .retry, targetID: id, label: "Retry"))
        }
        return ReviewRow(id: id, kind: .branch, project: r.project, headline: r.task,
                         verdict: receiptDisplayLabel(r), knownBy: receiptKnownBy(r),
                         branch: r.branch, branchState: r.branch_state,
                         diffStat: r.diff_stat, finishedAt: r.finished_at, forSignal: r.origin_signal,
                         detail: stateWord, actions: actions)
    }

    private static func failedRow(_ r: ReceiptJSON) -> ReviewRow {
        let id = r.run_id ?? r.id
        var actions: [BridgeAction] = []
        if r.run_id != nil {
            actions = [BridgeAction(verb: .debrief, targetID: id, label: "Debrief"),
                       BridgeAction(verb: .retry, targetID: id, label: "Retry"),
                       BridgeAction(verb: .retryOtherAccount, targetID: id, label: "Retry on another account")]
        }
        return ReviewRow(id: id, kind: .failed, project: r.project, headline: r.task,
                         verdict: receiptDisplayLabel(r), knownBy: receiptKnownBy(r),
                         finishedAt: r.finished_at, forSignal: r.origin_signal,
                         detail: r.reasonLabel == receiptDisplayLabel(r) ? "" : r.reasonLabel, actions: actions)
    }

    private static func prRow(_ p: CommandemReviews.PR) -> ReviewRow {
        ReviewRow(id: p.id, kind: .pullRequest, project: p.project, headline: "#\(p.number) \(p.title)",
                  detail: "by \(p.author), \(p.age)",
                  actions: [BridgeAction(verb: .diff, targetID: p.id, label: "Diff")])
    }

    /// One line: counts the source gave, `unknown` for the ones it did not.
    static func decidedLine(_ d: ReviewDecided?) -> String {
        // Receipts carry no decision time, so the window is the run's finish
        // time and the line says so.
        guard let d else { return "Runs from 7 days: not read yet." }
        guard d.count != nil else { return "Runs from \(d.period): merged and rejected unknown." }
        var parts: [String] = []
        parts.append(d.merged.map { "\($0) merged" } ?? "merged unknown")
        parts.append(d.rejected.map { "\($0) rejected" } ?? "rejected unknown")
        if let cost = d.estimatedCostUSD { parts.append(String(format: "$%.2f at list price", cost)) }
        parts.append("by run finish time")
        return "Runs from \(d.period): " + parts.joined(separator: ", ")
    }

    /// Empty-state sentence for the whole screen (spec section 3).
    static func emptyLine(lastDecided: String?) -> String {
        guard let last = lastDecided, !last.isEmpty else { return "Nothing to review." }
        return "Nothing to review. Last decided: \(last)."
    }
}

enum ReviewDoc {
    static let taskCap = 120
    static let detailCap = 200
    static let rowCap = 8
    static let expandedRowCap = 80
    static let maxBytes = 96 * 1024

    struct Document: Equatable {
        var text = AttributedString()
        var rowsShown = 0
        var bytes = 0
        var truncated = false
    }

    static func rowText(_ row: ReviewRow, now: Date) -> AttributedString {
        var out = AttributedString()
        var head = AttributedString(row.project + "  " + BridgeDoc.clip(row.headline, taskCap) + "\n")
        head.font = .subheadline
        out += head
        var facts: [String] = []
        if !row.verdict.isEmpty { facts.append(row.verdict) }
        if let stat = row.diffStat, !stat.isEmpty { facts.append(BridgeDoc.clip(stat, 60)) }
        if let at = row.finishedAt, !at.isEmpty {
            let age = monitorAgo(at, now: now)
            facts.append(age == "?" ? "age unknown" : age)
        }
        if let id = row.forSignal, !id.isEmpty { facts.append("for: signal \(BridgeDoc.clip(id, 60))") }
        if !facts.isEmpty {
            var meta = AttributedString("  " + facts.joined(separator: " · ") + "\n")
            meta.font = .caption
            meta.foregroundColor = .secondary
            out += meta
        }
        if !row.knownBy.isEmpty {
            // The verdict word alone does not say why; Go's known_by does.
            // Clipped: a document line is never unbounded.
            var k = AttributedString("  How it is known: " + BridgeDoc.clip(row.knownBy, detailCap) + "\n")
            k.font = .caption
            k.foregroundColor = .secondary
            out += k
        }
        if !row.detail.isEmpty {
            var d = AttributedString("  " + BridgeDoc.clip(row.detail, detailCap) + "\n")
            d.font = .caption
            d.foregroundColor = row.branchState == nil && row.kind == .branch ? StatusPalette.warn : .secondary
            out += d
        }
        if !row.actions.isEmpty {
            var line = AttributedString("  ")
            for (i, action) in row.actions.enumerated() {
                if i > 0 { line += AttributedString("  ") }
                var run = AttributedString(action.label)
                run.link = BridgeDoc.url(for: action)
                run.font = .caption
                run.foregroundColor = action.verb == .reject ? StatusPalette.bad : .accentColor
                line += run
            }
            line += AttributedString("\n")
            out += line
        }
        out += AttributedString("\n")
        return out
    }

    static func build(sections: [ReviewSectionPlan], now: Date,
                      expanded: Set<ReviewSectionID> = [], lastDecided: String? = nil,
                      quietWhenEmpty: Bool = false) -> Document {
        var doc = Document()
        func append(_ piece: AttributedString) -> Bool {
            let bytes = String(piece.characters).utf8.count
            guard doc.bytes + bytes <= maxBytes else { doc.truncated = true; return false }
            doc.bytes += bytes
            doc.text += piece
            return true
        }
        let hasRows = sections.contains { !$0.rows.isEmpty }
        if !hasRows && !quietWhenEmpty {
            var p = AttributedString(ReviewPlan.emptyLine(lastDecided: lastDecided) + "\n\n")
            p.font = .callout
            _ = append(p)
        }
        for section in sections {
            if !section.rows.isEmpty {
                var head = AttributedString("\(section.section.title) (\(section.total))\n")
                head.font = Font.subheadline.weight(.semibold)
                guard append(head) else { break }
                if section.section == .failedOrStopped {
                    var n = AttributedString(ReviewPlan.windowNote + "\n")
                    n.font = .caption2
                    n.foregroundColor = .secondary
                    _ = append(n)
                }
                let cap = expanded.contains(section.section) ? expandedRowCap : rowCap
                let shown = section.rows.prefix(cap)
                for row in shown {
                    guard append(rowText(row, now: now)) else { break }
                    doc.rowsShown += 1
                }
                let hidden = section.total - shown.count
                if hidden > 0, !doc.truncated {
                    var more = AttributedString("\(hidden) more\n\n")
                    more.font = .caption
                    more.foregroundColor = .secondary
                    _ = append(more)
                }
                if doc.truncated { break }
            } else if let line = section.line {
                var p = AttributedString(line + "\n")
                p.font = .caption
                p.foregroundColor = .secondary
                guard append(p) else { break }
            }
        }
        if doc.truncated {
            var p = AttributedString("\nOutput capped. Narrow the project or period.\n")
            p.font = .caption
            p.foregroundColor = .secondary
            doc.text += p
        }
        return doc
    }
}
