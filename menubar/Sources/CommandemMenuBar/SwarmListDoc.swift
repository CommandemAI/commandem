import SwiftUI

// SwarmListDoc renders the swarm list -- and a selected swarm's read-only
// detail -- as ONE document each (the render doctrine's "a scrolled region
// renders as a document, never a stack of composed rows", CLAUDE.md). A
// swarm row carries no per-row action beyond "open it" (live/report controls
// are S14/S15), so the conversion costs no affordance -- the same shape as
// RunTimelineDoc's finished-run lanes. Each row's name is a LINK run
// (`commandem://swarm/<id>`), handled by the host view's `.environment(\.openURL,
// ...)` the way ContextDoc's entry rows already are; no NSTextView/AppKit
// coordinator is needed for a document this short-lived (a few hundred rows
// at most, per the write-side MaxWorkers/ls default-20 bounds), so this
// follows ContextDoc's plain `Text(AttributedString)` pattern rather than
// DecoratedDocView's.
enum SwarmListDoc {
    /// Row budget: what a single Text LAYS OUT, not what the CLI returned
    /// (`swarm ls` already caps at 20 without `--all`; `--all` can return
    /// more, so this is the render-side floor under that).
    static let maxRows = 200
    /// Goal/task slice: a pasted-novel goal must not become an unbounded line.
    static let textSlice = 140

    static func linkURL(_ id: String) -> URL? {
        URL(string: "commandem://swarm/" + (id.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? id))
    }

    /// Parses a `commandem://swarm/<id>` link back into the swarm id, the
    /// inverse of `linkURL`. Returns nil for any other scheme/host so a
    /// host view's openURL handler can fall through to `LinkOpen.openURLResult`.
    static func swarmID(from url: URL) -> String? {
        guard url.scheme == "commandem", url.host == "swarm" else { return nil }
        let encoded = url.pathComponents.dropFirst().joined(separator: "/")
        guard !encoded.isEmpty else { return nil }
        return encoded.removingPercentEncoding ?? encoded
    }

    // MARK: list

    /// Builds the whole swarm list as one attributed document: name (a link)
    /// + colored status/verdict + worker counts + age, newest first as the
    /// CLI already orders it. Pure, so the contract is testable without a
    /// view (SwarmListDocTests). `selectedID` underlines the current
    /// selection's name so identity is visible in the document itself.
    static func docText(_ rows: [SwarmsModel.ListRow], selectedID: String? = nil,
                        now: Date = Date()) -> (text: AttributedString, hidden: Int) {
        let shown = Array(rows.prefix(maxRows))
        let hidden = max(0, rows.count - shown.count)
        var out = AttributedString()
        if shown.isEmpty {
            var empty = AttributedString("No squadrons yet. A squadron is a bounded group of agent workers launched "
                + "together on one goal, so you can track their combined progress, verdict and cost as one "
                + "job -- give `conduct`, `orchestrate --goal`, or `recipe run --execute` a --name to start "
                + "one, or run a saved template with `swarm run <template> --execute`.")
            empty.font = .caption
            empty.foregroundColor = .secondary
            return (empty, 0)
        }
        for (i, row) in shown.enumerated() {
            if i > 0 { out += AttributedString("\n") }
            out += rowText(row, selected: row.id == selectedID, now: now)
        }
        if hidden > 0 {
            var note = AttributedString("\n\n… \(hidden) older squadron(s) not shown (row budget \(maxRows); pass --all to the CLI for the rest).")
            note.font = .caption
            note.foregroundColor = .secondary
            out += note
        }
        return (out, hidden)
    }

    private static func rowText(_ r: SwarmsModel.ListRow, selected: Bool, now: Date) -> AttributedString {
        var name = AttributedString(r.displayName)
        name.font = selected ? .system(.body, weight: .semibold) : .system(.body)
        name.foregroundColor = selected ? Color.accentColor : .primary
        name.link = linkURL(r.id)
        if selected { name.underlineStyle = .single }
        var out = name

        var statusRun = AttributedString("  " + r.status)
        statusRun.font = .system(.caption, design: .monospaced, weight: .semibold)
        statusRun.foregroundColor = statusColor(r.status)
        out += statusRun

        var verdictRun = AttributedString("  " + r.verdict)
        verdictRun.font = .system(.caption, design: .monospaced)
        verdictRun.foregroundColor = verdictColor(r.verdict)
        out += verdictRun

        let counts = r.worker_counts ?? .empty
        var countsRun = AttributedString(String(format: "  %d done, %d failed, %d waiting, %d stopped",
            counts.passed ?? 0, counts.failed ?? 0, counts.pending ?? 0, counts.killed ?? 0))
        countsRun.font = .system(.caption, design: .monospaced)
        countsRun.foregroundColor = .secondary
        out += countsRun

        var ageRun = AttributedString("  " + ageLabel(r.created_at, now: now))
        ageRun.font = .caption
        ageRun.foregroundColor = .secondary
        out += ageRun

        if let goal = r.goal, !goal.isEmpty {
            var goalRun = AttributedString("\n  " + slice(goal))
            goalRun.font = .caption
            goalRun.foregroundColor = .secondary
            out += goalRun
        }
        out += AttributedString("\n")
        return out
    }

    // MARK: detail (read-only: workers, phases, verdict, receipts totals)

    /// Builds a selected swarm's read-only detail as one document: header
    /// (name/origin/goal/status/verdict), totals (the same WorkerCounts
    /// shape as a list row, spelled out), then one block per worker
    /// (project/surface/role/routing/task/state/phase/outcome). Prefers a
    /// `Report` (from `swarm report --json`, which carries totals/cost) when
    /// given; falls back to a bare `Record` (from `swarm show --json`) when
    /// the report hasn't loaded yet, so the detail pane never blanks between
    /// the two fetches.
    /// workerLinks (S14, the live page): an optional per-worker decorator
    /// -- called with (id, state, phase, run_id) after a worker's own
    /// content is built, returning extra trailing content (SwarmLiveDoc's
    /// per-worker [Open run]/[Steer]/[Kill]/[Budget]/[Remove] link run) to
    /// append, or nil for none. `phase` is the worker's RUN phase (done/
    /// failed/killed/executing/...), nil when unknown (a bare roster
    /// worker with no matching live_workers entry) -- distinct from
    /// `state`, the roster membership (pending/launched/removed), which
    /// never reverts once a worker launches even after its run finishes.
    /// Defaulted to nil so every existing call site (the plain read-only
    /// detail pane, SwarmListDocTests) renders byte-for-byte as before --
    /// only the live page supplies it.
    static func detailText(record: SwarmsModel.Record?, report: SwarmsModel.Report?,
                           now: Date = Date(),
                           workerLinks: ((_ id: String, _ state: String?, _ phase: String?, _ runID: String?) -> AttributedString?)? = nil) -> AttributedString {
        guard let record = record ?? Self.recordFrom(report) else {
            var empty = AttributedString("Select a squadron.")
            empty.foregroundColor = .secondary
            return empty
        }
        var out = AttributedString()

        var title = AttributedString(record.displayName + "\n")
        title.font = .title3.weight(.semibold)
        out += title

        var meta = AttributedString("\(record.id)  ·  \(record.origin ?? "?")")
        if let t = record.template {
            meta += AttributedString("  ·  template \(t.name ?? "?") v\(t.version ?? 0)")
        }
        meta += AttributedString("\n")
        meta.font = .caption
        meta.foregroundColor = .secondary
        out += meta

        if let goal = record.goal, !goal.isEmpty {
            var goalRun = AttributedString(goal + "\n")
            goalRun.font = .callout
            out += goalRun
        }

        let status = report?.status ?? record.status ?? "?"
        let verdict = report?.verdict ?? record.verdict ?? "incomplete"
        var statusLine = AttributedString("\n")
        var statusRun = AttributedString(status)
        statusRun.font = .system(.body, design: .monospaced, weight: .semibold)
        statusRun.foregroundColor = statusColor(status)
        statusLine += statusRun
        var verdictRun = AttributedString("  " + verdict)
        verdictRun.font = .system(.body, design: .monospaced)
        verdictRun.foregroundColor = verdictColor(verdict)
        statusLine += verdictRun
        if let wall = report?.wall_time_s, wall > 0 {
            var wallRun = AttributedString("  ·  \(formatDuration(wall))")
            wallRun.font = .caption
            wallRun.foregroundColor = .secondary
            statusLine += wallRun
        }
        statusLine += AttributedString("\n")
        out += statusLine

        for note in report?.notes ?? [] {
            var n = AttributedString(note + "\n")
            n.font = .caption
            n.foregroundColor = StatusPalette.warn
            out += n
        }

        // Totals (prefer the report's, which carries cost/turns/tokens; the
        // bare record has no totals of its own to fall back to).
        if let totals = report?.totals {
            var heading = AttributedString("\nTotals\n")
            heading.font = .caption.bold()
            out += heading
            out += totalsLine(totals)
        }

        var workersHeading = AttributedString("\nWorkers\n")
        workersHeading.font = .caption.bold()
        out += workersHeading

        if let reportWorkers = report?.workers, !reportWorkers.isEmpty {
            for w in reportWorkers { out += reportWorkerBlock(w, links: workerLinks) }
        } else if let recordWorkers = record.workers, !recordWorkers.isEmpty {
            for w in recordWorkers { out += workerBlock(w, live: record.liveWorker(for: w.id), links: workerLinks) }
        } else {
            var none = AttributedString("No workers yet.\n")
            none.font = .caption
            none.foregroundColor = .secondary
            out += none
        }

        if let items = report?.items, !items.isEmpty {
            var heading = AttributedString("\nNeeds owner\n")
            heading.font = .caption.bold()
            out += heading
            for item in items {
                var line = AttributedString("- " + item + "\n")
                line.font = .caption
                line.foregroundColor = StatusPalette.warn
                out += line
            }
        }
        return out
    }

    private static func totalsLine(_ t: SwarmsModel.WorkerCounts) -> AttributedString {
        var line = AttributedString(String(
            format: "passed %d  ·  failed %d  ·  killed %d  ·  unverified %d  ·  pending %d  ·  removed %d  ·  ungraded %d\n",
            t.passed ?? 0, t.failed ?? 0, t.killed ?? 0, t.unverified ?? 0, t.pending ?? 0, t.removed ?? 0, t.ungraded ?? 0))
        line.font = .system(.caption, design: .monospaced)
        var cost = AttributedString(String(
            format: "cost (%@) $%.4f  ·  turns %d  ·  tokens %d in / %d out  ·  duration %ds\n",
            t.cost_label ?? "estimate", t.cost_usd ?? 0, t.turns ?? 0, t.in_tokens ?? 0, t.out_tokens ?? 0, t.duration_s ?? 0))
        cost.font = .system(.caption, design: .monospaced)
        cost.foregroundColor = .secondary
        return line + cost
    }

    private static func reportWorkerBlock(_ w: SwarmsModel.ReportWorker,
                                          links: ((_ id: String, _ state: String?, _ phase: String?, _ runID: String?) -> AttributedString?)? = nil) -> AttributedString {
        var out = AttributedString()
        var head = AttributedString("\n\(w.id)  \(w.project ?? "?")  (\(w.surface ?? "local"))\n")
        head.font = .system(.caption, design: .monospaced, weight: .semibold)
        out += head

        var state = AttributedString((w.state ?? "?") + "  ")
        state.font = .system(.caption2, design: .monospaced)
        state.foregroundColor = stateColor(w.state)
        var phase = AttributedString(w.phase ?? "")
        phase.font = .system(.caption2, design: .monospaced, weight: .semibold)
        phase.foregroundColor = phaseColor(w.phase)
        var passed = AttributedString(w.passed == true ? "  passed" : (w.unverified == true ? "  unverified" : ""))
        passed.font = .system(.caption2, design: .monospaced)
        passed.foregroundColor = w.passed == true ? StatusPalette.good : StatusPalette.warn
        out += state + phase + passed + AttributedString("\n")

        let route = [w.agent, w.model, w.effort].compactMap { $0 }.joined(separator: "/")
        if !route.isEmpty || w.account != nil {
            var r = AttributedString("role \(w.role ?? "worker")  ·  \(route)  ·  account \(w.account ?? "default")\n")
            r.font = .caption2
            r.foregroundColor = .secondary
            out += r
        }
        if let task = w.task, !task.isEmpty {
            var t = AttributedString(slice(task) + "\n")
            t.font = .caption
            out += t
        }
        var metrics: [String] = []
        if let c = w.cost_usd, c > 0 { metrics.append(String(format: "$%.2f", c)) }
        if let t = w.turns, t > 0 { metrics.append("\(t)t") }
        if let d = w.duration_s, d > 0 { metrics.append(formatDuration(d)) }
        if let b = w.branch, !b.isEmpty { metrics.append(b) }
        if !metrics.isEmpty {
            var m = AttributedString(metrics.joined(separator: "  ·  ") + "\n")
            m.font = .caption2
            m.foregroundColor = .secondary
            out += m
        }
        if let graded = w.graded, graded == "fail" {
            var g = AttributedString("grade: fail" + (w.grade_detail.map { " (\($0))" } ?? "") + "\n")
            g.font = .caption2
            g.foregroundColor = StatusPalette.bad
            out += g
        }
        if let links, let line = links(w.id, w.state, w.phase, w.run_id) { out += line }
        return out
    }

    private static func workerBlock(_ w: SwarmsModel.Worker, live: SwarmsModel.ReportWorker?,
                                     links: ((_ id: String, _ state: String?, _ phase: String?, _ runID: String?) -> AttributedString?)? = nil) -> AttributedString {
        if let live { return reportWorkerBlock(live, links: links) }
        var out = AttributedString()
        var head = AttributedString("\n\(w.id)  \(w.project ?? "?")  (\(w.surface ?? "local"))\n")
        head.font = .system(.caption, design: .monospaced, weight: .semibold)
        out += head
        var state = AttributedString((w.state ?? "?") + "\n")
        state.font = .system(.caption2, design: .monospaced)
        state.foregroundColor = stateColor(w.state)
        out += state
        if let task = w.task, !task.isEmpty {
            var t = AttributedString(slice(task) + "\n")
            t.font = .caption
            out += t
        }
        if let links, let line = links(w.id, w.state, nil, w.run_id) { out += line }
        return out
    }

    // MARK: color + text helpers

    private static func statusColor(_ s: String) -> Color {
        switch s {
        case "running", "launching": return StatusPalette.info
        case "stopping": return StatusPalette.warn
        case "finished", "stopped": return StatusPalette.good
        case "abandoned": return StatusPalette.bad
        default: return .secondary
        }
    }

    private static func verdictColor(_ v: String) -> Color {
        switch v {
        case "pass": return StatusPalette.good
        case "partial": return StatusPalette.warn
        case "fail": return StatusPalette.bad
        default: return .secondary
        }
    }

    private static func stateColor(_ s: String?) -> Color {
        switch s {
        case "launched": return StatusPalette.info
        case "removed": return .secondary
        default: return .secondary
        }
    }

    private static func phaseColor(_ p: String?) -> Color {
        switch p {
        case "done": return StatusPalette.good
        case "failed", "killed": return StatusPalette.bad
        case "executing", "planning", "running": return StatusPalette.info
        default: return .secondary
        }
    }

    private static func slice(_ s: String) -> String {
        s.count > textSlice ? String(s.prefix(textSlice)) + "…" : s
    }

    /// "3m"/"2h"/"5d" -- coarse, like the chat transcript's timestamps; a
    /// swarm's age is a glance fact, not a precise one.
    private static func ageLabel(_ iso: String, now: Date) -> String {
        guard let d = ISODateCache.parse(iso) else { return "" }
        let secs = max(0, now.timeIntervalSince(d))
        if secs < 60 { return "just now" }
        if secs < 3600 { return "\(Int(secs / 60))m" }
        if secs < 86400 { return "\(Int(secs / 3600))h" }
        return "\(Int(secs / 86400))d"
    }

    private static func formatDuration(_ s: Int) -> String {
        if s < 60 { return "\(s)s" }
        if s < 3600 { return "\(s / 60)m\(s % 60)s" }
        return "\(s / 3600)h\((s % 3600) / 60)m"
    }

    /// Builds a minimal Record from a Report alone, for the brief window
    /// between a report load finishing and a (slower, rarely needed) show
    /// load -- detailText never has to special-case "report but no record".
    private static func recordFrom(_ report: SwarmsModel.Report?) -> SwarmsModel.Record? {
        guard let report else { return nil }
        var r = SwarmsModel.Record(id: report.id)
        r.name = report.name
        r.origin = report.origin
        r.goal = report.goal
        r.template = report.template
        r.status = report.status
        r.verdict = report.verdict
        r.created_at = report.created_at
        r.ended_at = report.ended_at
        return r
    }
}

private extension SwarmsModel.Record {
    /// The live_workers entry matching a raw roster worker, by id -- lets
    /// `workerBlock` prefer the richer flattened shape whenever `swarm
    /// show`'s own join already computed it.
    func liveWorker(for id: String) -> SwarmsModel.ReportWorker? {
        (live_workers ?? []).first { $0.id == id }
    }
}

/// The host view for the swarm list document: one scrolling `Text`, link
/// taps routed to `onSelect`. Mirrors ContextInspectorView's `Text(document)`
/// + `.environment(\.openURL, ...)` pattern -- no NSTextView/AppKit
/// coordinator, since this document is short and has no decorations.
struct SwarmListDocView: View {
    @Environment(\.renderContext) private var renderContext
    let rows: [SwarmsModel.ListRow]
    var selectedID: String? = nil
    var onSelect: (String) -> Void = { _ in }

    var body: some View {
        let _ = RenderWatch.tick("SwarmListDocView", context: renderContext)
        let (text, _) = SwarmListDoc.docText(rows, selectedID: selectedID)
        return ScrollView {
            Text(text)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(Space.md)
        }
        .environment(\.openURL, OpenURLAction { url in
            guard let id = SwarmListDoc.swarmID(from: url) else { return LinkOpen.openURLResult(url) }
            onSelect(id)
            return .handled
        })
    }
}
