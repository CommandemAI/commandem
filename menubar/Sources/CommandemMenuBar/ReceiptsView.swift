import SwiftUI

// ReceiptsView is the P6 audit panel: a filterable list of finished unattended
// runs from receipts.jsonl. Each receipt shows when the run finished, which
// project, why it stopped, reported cost (or an explicit unknown), duration,
// and the branch
// to review when the run was isolated in a worktree. Calls
// `commandem queue --receipts --json` which emits {"receipts": [...]}.
struct ReceiptsView: View {
    let model: CommandemModel
    @Environment(\.dismiss) private var dismiss

    @State private var receipts: [ReceiptJSON] = []
    @State private var groups: [ReceiptGroupJSON] = []
    @State private var economics: ReceiptEconomicsJSON?
    @State private var loadedOnce = false
    @State private var filter: String
    @State private var period: ReceiptReportPeriod = .sevenDays
    @State private var groupFilter: ReceiptGroupJSON?
    @State private var replayRunID: String?

    init(model: CommandemModel, initialFilter: String = "") {
        self.model = model
        _filter = State(initialValue: initialFilter)
    }

    private var filtered: [ReceiptJSON] {
        let scoped = groupFilter.map { selected in
            receipts.filter { $0.matches(group: selected) }
        } ?? receipts
        guard !filter.isEmpty else { return scoped }
        let q = filter.lowercased()
        return scoped.filter { $0.matches(q) }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            // Header
            HStack {
                Label("Run Reports", systemImage: "receipt")
                    .font(.title2).bold()
                Spacer()
                Button { Task { await load() } } label: { Image(systemName: "arrow.clockwise") }
                Button("Close") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            Text("Receipt-backed provider, Profile, model, effort, token, cost, and outcome reporting.")
                .font(.caption).foregroundStyle(.secondary).padding(.horizontal)
            Divider().padding(.top, Space.sm)

            // Filter bar
            HStack {
                Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                TextField("Filter by project, run, branch, reason, or task", text: $filter)
                    .textFieldStyle(.plain)
                Picker("Period", selection: $period) {
                    ForEach(ReceiptReportPeriod.allCases) { item in
                        Text(item.title).tag(item)
                    }
                }
                .labelsHidden()
                .frame(width: 90)
                if let groupFilter {
                    Button {
                        self.groupFilter = nil
                    } label: {
                        Label(groupFilter.shortLabel, systemImage: "line.3.horizontal.decrease.circle.fill")
                    }
                    .buttonStyle(.borderless)
                    .help("Clear Profile report drill-down")
                }
                if !filter.isEmpty {
                    Button { filter = "" } label: {
                        Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.horizontal).padding(.vertical, Space.sm)
            .themedSurface(.inset, fallback: Color.secondary.opacity(0.06))

            if !loadedOnce {
                HStack { Spacer(); ProgressView().controlSize(.small); Spacer() }.padding()
            } else if filtered.isEmpty {
                VStack(spacing: 6) {
                    Image(systemName: "tray").font(.title).foregroundStyle(.secondary)
                    if receipts.isEmpty {
                        Text("No receipts yet.").foregroundStyle(.secondary)
                        Text("Autopilot and the runner write one per finished run.")
                            .font(.caption).foregroundStyle(.secondary)
                    } else {
                        Text("No receipts match \"\(filter)\".").foregroundStyle(.secondary)
                    }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    // Non-lazy VStack: every filtered receipt materializes,
                    // so each row sits behind its own Equatable boundary --
                    // a filter keystroke that doesn't change the filtered
                    // set re-runs ZERO row bodies (the typing-lag class).
                    VStack(alignment: .leading, spacing: 6) {
                        if let economics {
                            ReceiptReportSummary(
                                period: period,
                                economics: economics,
                                groups: groups,
                                selected: groupFilter,
                                onSelect: { groupFilter = $0 }
                            )
                            Divider().padding(.vertical, Space.sm)
                        }
                        ForEach(filtered.reversed()) { r in
                            ReceiptRow(receipt: r).equatable()
                                .accessibilityIdentifier("commandcenter.receipts.row.\(r.accessibilitySuffix)")
                        }
                    }
                    .padding()
                }
            }
        }
        .accessibilityIdentifier("commandcenter.receipts")
        .frame(minWidth: 640, idealWidth: 760, minHeight: 440, idealHeight: 560)
        .task(id: period) {
            groupFilter = nil
            loadedOnce = false
            await load()
        }
        .environment(\.openURL, OpenURLAction { url in
            guard url.scheme == "commandem", url.host == "replay",
                  let runID = url.pathComponents.dropFirst().first else { return .systemAction }
            replayRunID = runID
            return .handled
        })
        .sheet(isPresented: Binding(get: { replayRunID != nil }, set: { if !$0 { replayRunID = nil } })) {
            if let replayRunID { ReplayView(model: model, runID: replayRunID) }
        }
    }

    private func load() async {
        var receiptArgs = ["queue", "--receipts", "--json"]
        var groupArgs = ["queue", "--receipts", "--group-by", "agent,account,model,effort", "--json"]
        if let value = period.cliValue {
            receiptArgs += ["--period", value]
            groupArgs += ["--period", value]
        }
        let frozenReceiptArgs = receiptArgs
        let frozenGroupArgs = groupArgs
        async let receiptResult = CommandemExec.capture(
            commandemPath: model.commandemPath,
            frozenReceiptArgs
        )
        async let groupResult = CommandemExec.capture(
            commandemPath: model.commandemPath,
            frozenGroupArgs
        )
        let (rawReceipts, rawGroups) = await (receiptResult, groupResult)
        if let data = rawReceipts.output.data(using: .utf8),
           let top = try? JSONDecoder().decode(ReceiptsPayload.self, from: data) {
            if top.receipts != receipts { receipts = top.receipts }
            economics = top.economics
        }
        if let data = rawGroups.output.data(using: .utf8),
           let top = try? JSONDecoder().decode(ReceiptGroupsPayload.self, from: data) {
            groups = top.groups
            economics = top.economics
        }
        loadedOnce = true
    }
}

enum ReceiptReportPeriod: String, CaseIterable, Identifiable {
    case day
    case sevenDays
    case thirtyDays
    case all

    var id: String { rawValue }
    var title: String {
        switch self {
        case .day: return "24h"
        case .sevenDays: return "7d"
        case .thirtyDays: return "30d"
        case .all: return "All"
        }
    }
    var cliValue: String? {
        switch self {
        case .day: return "24h"
        case .sevenDays: return "7d"
        case .thirtyDays: return "30d"
        case .all: return nil
        }
    }
}

struct ReceiptEconomicsJSON: Decodable, Equatable {
    let runs: Int
    let cost_usd: Double
    let cost_reported_runs: Int
    let cost_unknown_runs: Int
    let turns: Int
    let input_tokens: Int64
    let output_tokens: Int64
    let token_reported_runs: Int
    let token_unknown_runs: Int
    let duration_s: Int
    let completed: Int
    let verify_fails: Int
    let quota_exhausted: Int
}

struct ReceiptGroupJSON: Decodable, Equatable, Identifiable {
    var agent: String? = nil
    var account: String? = nil
    var model: String? = nil
    var effort: String? = nil
    let attribution: String
    let runs: Int
    let cost_usd: Double
    let cost_reported_runs: Int
    let cost_unknown_runs: Int
    let turns: Int
    let input_tokens: Int64
    let output_tokens: Int64
    let token_reported_runs: Int
    let token_unknown_runs: Int
    let duration_s: Int
    let completed: Int
    let verify_fails: Int
    let quota_exhausted: Int

    var id: String { [agent, account, model, effort].compactMap { $0 }.joined(separator: "|") }
    var shortLabel: String {
        let label = [agent, account, model, effort]
            .compactMap { value in
                guard let value, !value.isEmpty, value != "unknown" else { return nil }
                return value
            }
            .joined(separator: " · ")
        return label.isEmpty ? "Legacy / unknown" : label
    }
    var displayLabel: String {
        let label = [agent, account, model, effort]
            .map { value in
                guard let value, !value.isEmpty else { return "unknown" }
                return value
            }
            .joined(separator: " · ")
        return label
    }
}

struct ReceiptReportSummary: View {
    let period: ReceiptReportPeriod
    let economics: ReceiptEconomicsJSON
    let groups: [ReceiptGroupJSON]
    let selected: ReceiptGroupJSON?
    let onSelect: (ReceiptGroupJSON) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            HStack(alignment: .firstTextBaseline) {
                Text("\(period.title) execution report").font(.headline)
                Spacer()
                Text("\(economics.completed)/\(economics.runs) completed · \(economics.turns) turns")
                    .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
            }
            HStack(spacing: Space.md) {
                reportMetric("Reported cost", String(format: "$%.2f", economics.cost_usd),
                             caveat: economics.cost_unknown_runs > 0
                                ? "\(economics.cost_unknown_runs) run(s) unknown" : "all runs reported")
                reportMetric("Tokens", "\(compactCount(economics.input_tokens)) in · \(compactCount(economics.output_tokens)) out",
                             caveat: economics.token_unknown_runs > 0
                                ? "\(economics.token_unknown_runs) run(s) unknown" : "all runs reported")
                reportMetric("Quota events", "\(economics.quota_exhausted) exhausted",
                             caveat: "Live headroom stays in Usage")
            }
            if !groups.isEmpty {
                Text("Provider · Profile · model · effort").font(.caption).foregroundStyle(.secondary)
                ForEach(groups) { group in
                    Button { onSelect(group) } label: {
                        HStack(spacing: Space.sm) {
                            Image(systemName: selected?.id == group.id
                                  ? "line.3.horizontal.decrease.circle.fill"
                                  : "line.3.horizontal.decrease.circle")
                            Text(group.displayLabel).font(.caption.monospaced())
                            Spacer()
                            Text("\(group.runs) runs · \(group.completed) done")
                                .font(.caption.monospacedDigit())
                            Text(String(format: "$%.2f reported", group.cost_usd))
                                .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
                            if group.attribution == "unknown" || group.cost_unknown_runs > 0 || group.token_unknown_runs > 0 {
                                Text("partial").font(.caption2).bold()
                                    .foregroundStyle(StatusPalette.warn)
                            }
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityHint("Filter the receipt list to this attributed group")
                }
            }
            Text("Reported totals include only receipt-metered values. Legacy or provider-unreported cost and tokens remain explicitly unknown; they are never treated as zero usage.")
                .font(.caption2).foregroundStyle(.secondary)
        }
        .padding(10)
        .themedSurface(.inset, fallback: Color.secondary.opacity(0.04),
                       in: RoundedRectangle(cornerRadius: Radius.md))
    }

    @ViewBuilder private func reportMetric(_ title: String, _ value: String, caveat: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title).font(.caption2).foregroundStyle(.secondary)
            Text(value).font(.caption.monospacedDigit()).bold()
            Text(caveat).font(.caption2).foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func compactCount(_ n: Int64) -> String {
        if n >= 1_000_000 { return String(format: "%.1fM", Double(n) / 1_000_000) }
        if n >= 1_000 { return String(format: "%.1fK", Double(n) / 1_000) }
        return "\(n)"
    }
}

// ReceiptRow renders ONE receipt behind an explicit Equatable boundary (the
// ChatMessageRow pattern, d278211): the pane holds a filter TextField, so
// every keystroke re-evaluates the pane body -- without the boundary that
// re-ran EVERY row (including its date parse + reformat) per keystroke.
// Value data only, no closures; == is the memberwise receipt compare.
struct ReceiptRow: View, Equatable {
    let receipt: ReceiptJSON

    // Test-only body-eval probe (PaneRowBoundaryTests): nil in production,
    // one static nil-check per body eval (same cost class as RenderWatch).
    static var bodyEvalProbe: ((ReceiptJSON) -> Void)?

    static func == (l: ReceiptRow, r: ReceiptRow) -> Bool {
        l.receipt == r.receipt
    }

    var body: some View {
        let _ = RenderWatch.tick("ReceiptRow")
        let _ = Self.bodyEvalProbe?(receipt)
        let r = receipt
        return VStack(alignment: .leading, spacing: Space.xs) {
            HStack(spacing: Space.sm) {
                Circle()
                    .fill(receiptReasonColor(r.reason))
                    .frame(width: 7, height: 7)
                Text(r.project).font(Typography.projectName)
                Text(r.kind).font(.caption2)
                    .padding(.horizontal, 5).padding(.vertical, 1)
                    .background(Capsule().fill(Color.secondary.opacity(0.12)))
                Spacer()
                Text(r.reasonLabel)
                    .font(.caption).foregroundStyle(receiptReasonColor(r.reason))
                Text(r.costLabel).font(.caption).foregroundStyle(.secondary)
                Text(r.durationLabel).font(.caption).foregroundStyle(.secondary)
                Text(r.timestamp).font(.caption2).foregroundStyle(.secondary)
                if let runID = r.run_id, !runID.isEmpty,
                   let url = URL(string: "commandem://replay/" + runID) {
                    Link(ProductWorkspace.replay.title, destination: url).font(.caption)
                }
            }
            let route = [r.agent.map { "provider=\($0)" },
                         r.account.map { "profile=\($0)" },
                         r.model.map { "model=\($0)" },
                         r.effort.map { "effort=\($0)" }]
                .compactMap { $0 }
                .joined(separator: " · ")
            if !route.isEmpty {
                Text(route).font(.caption2.monospaced()).foregroundStyle(.secondary)
            } else {
                Text("provider/Profile/model/effort unknown (legacy receipt)")
                    .font(.caption2).foregroundStyle(StatusPalette.warn)
            }
            Text(r.task)
                .font(.caption).foregroundStyle(.secondary)
                .lineLimit(1).truncationMode(.middle)
            if let branch = r.branch, !branch.isEmpty {
                HStack(spacing: Space.xs) {
                    Image(systemName: "arrow.triangle.branch").font(.caption2)
                    Text(branch).font(.system(.caption2, design: .monospaced))
                    if let stat = r.diff_stat, !stat.isEmpty {
                        Text("·").foregroundStyle(.secondary)
                        Text(stat).font(.caption2).foregroundStyle(.secondary)
                    }
                }
                .foregroundStyle(StatusPalette.info)
            }
            if let vf = r.verify_fails, vf > 0 {
                Text("\(vf) verify rejection(s) before completion")
                    .font(.caption2).foregroundStyle(StatusPalette.warn)
            }
            if let from = r.failover_from, !from.isEmpty, let account = r.account {
                Label("Declared failover: \(from) → \(account)", systemImage: "arrow.triangle.2.circlepath")
                    .font(.caption2).foregroundStyle(StatusPalette.warn)
            }
            if r.reason == "quota_exhausted" {
                Text(r.quotaResetLabel).font(.caption2).foregroundStyle(StatusPalette.bad)
            }
        }
        .padding(10)
        .themedSurface(.elevated, fallback: Color.secondary.opacity(0.05),
                       in: RoundedRectangle(cornerRadius: Radius.md))
    }
}

// File-private so both the row and any future summary chip agree on the tone.
private func receiptReasonColor(_ reason: String) -> Color {
    switch reason {
    case "done": return StatusPalette.good
    case "verified": return StatusPalette.good
    case "error", "quota_exhausted": return StatusPalette.bad
    case "verify-failed": return StatusPalette.bad
    case "max-turns", "budget": return StatusPalette.warn
    default: return .secondary
    }
}

// Shared formatter instance: DateFormatter is ~100us to CREATE (the parse
// itself is cheap), and ReceiptJSON.timestamp used to allocate one of these
// per row per body eval -- hundreds of allocations per filter keystroke on a
// long receipt list. Statics are safe here (value-in/value-out, body
// evaluation is main-thread-serial) -- the same doctrine as CommandemPanes'
// shared formatters. The RFC3339 PARSE side now goes through
// ISODateCache.parseGoTime (its own memoized statics, plus the zero-time
// guard below), so this file no longer needs its own parsing formatters.
private let receiptTimeFmt: DateFormatter = {
    let f = DateFormatter()
    f.dateFormat = "MM-dd HH:mm"
    return f
}()

// Top-level JSON envelope from `commandem queue --receipts --json`.
private struct ReceiptsPayload: Decodable {
    let receipts: [ReceiptJSON]
    let economics: ReceiptEconomicsJSON
}

private struct ReceiptGroupsPayload: Decodable {
    let groups: [ReceiptGroupJSON]
    let economics: ReceiptEconomicsJSON
}

// GateClaimResultJSON mirrors one gatecontract.ClaimResult claim from a
// Receipt's `gate` field (internal/gatecontract/types.go). Decoded
// tolerantly (every field optional) per the contract-resilience doctrine --
// decoders degrade, never blank -- since the gate contract evolves
// independently of this view.
struct GateClaimResultJSON: Decodable, Equatable {
    var claim_id: String? = nil
    var statement: String? = nil
    var status: String? = nil
    var detail: String? = nil
}

// GateResultJSON mirrors gatecontract.GateResult, the evidence-backed
// completion verdict attached to a receipt (internal/gatecontract/types.go:
// GateResult). Only the fields this view might eventually render are
// decoded; the rest of the contract (preflight, evidence, protected inputs)
// is left for a future consumer to add the same tolerant way.
struct GateResultJSON: Decodable, Equatable {
    var status: String? = nil
    var aggregation: String? = nil
    var claims: [GateClaimResultJSON]? = nil
    var limitations: [String]? = nil
}

// EvaluationReceiptJSON mirrors agents.EvaluationReceipt (internal/agents/
// receipt.go): one independent judge's verdict attached to a receipt.
struct EvaluationReceiptJSON: Decodable, Equatable {
    var provider: String? = nil
    var account: String? = nil
    var model: String? = nil
    var effort: String? = nil
    var status: String? = nil
    var pass: Bool? = nil
    var reasoning: String? = nil
    var error: String? = nil
}

// BrowserVerificationReceiptJSON mirrors agents.BrowserVerificationReceipt
// (internal/agents/receipt.go): the last --verify-url attempt recorded on a
// receipt.
struct BrowserVerificationReceiptJSON: Decodable, Equatable {
    var url: String? = nil
    var status_code: Int? = nil
    var screenshot: String? = nil
    var errors: Int? = nil
    var passed: Bool? = nil
    var network_scope: String? = nil
}

struct ReceiptJSON: Decodable, Identifiable, Equatable {
    let project: String
    let task: String
    let kind: String
    var agent: String? = nil
    let model: String?
    var effort: String? = nil
    var account: String? = nil
    var fallback_account: String? = nil
    var failover_from: String? = nil
    var quota_reset_at: String? = nil
    let reason: String
    let turns: Int?
    let cost_usd: Double?
    var in_tokens: Int64? = nil
    var out_tokens: Int64? = nil
    let duration_s: Int?
    let verify_fails: Int?
    let run_id: String?
    let branch: String?
    let diff_stat: String?
    // Trust/verification fields (internal/agents/receipt.go), decoded as
    // optionals so an older/newer daemon's receipts.jsonl line -- missing
    // any of these -- degrades to "unknown" rather than failing the whole
    // array decode (contract-resilience doctrine). Unrendered today; a
    // parallel design lane wires the presentation.
    var gate: GateResultJSON? = nil
    var evaluations: [EvaluationReceiptJSON]? = nil
    var browser_verification: BrowserVerificationReceiptJSON? = nil
    var vacuous_verify: Bool? = nil
    var tests_restored: Int? = nil
    var graded: String? = nil
    // mission_ref: the Mission this run was anchored to (`Project@m-xxxxxxxx`),
    // written by a parallel Go lane (Receipt/AgentRun). Absent on any receipt
    // written before that lane lands, or on a run never anchored to a
    // Mission -- both read as nil, never a fabricated value.
    var mission_ref: String? = nil
    let finished_at: String

    var id: String { finished_at + project + task }
    // id sanitized for use as an AX identifier suffix: ids can embed slashes
    // and colons (timestamps, paths), which some automation parses as path
    // separators. Standard-library only, no Foundation dependency added to
    // this file. Commandem roadmap 695.
    var accessibilitySuffix: String {
        String(id.map { $0.isLetter || $0.isNumber ? $0 : "-" })
    }

    func matches(_ lowercasedQuery: String) -> Bool {
        let fields: [String?] = [project, reason, task, agent, model, effort, account, fallback_account,
                                 failover_from, quota_reset_at, run_id, branch]
        return fields
            .compactMap { $0?.lowercased() }
            .contains { $0.contains(lowercasedQuery) }
    }

    func matches(group: ReceiptGroupJSON) -> Bool {
        func dimensionMatches(_ actual: String?, _ selected: String?) -> Bool {
            guard let selected, !selected.isEmpty else { return true }
            if selected == "unknown" { return actual?.isEmpty != false }
            return actual == selected
        }
        return dimensionMatches(agent, group.agent)
            && dimensionMatches(account, group.account)
            && dimensionMatches(model, group.model)
            && dimensionMatches(effort, group.effort)
    }

    var timestamp: String {
        // finished_at is an RFC3339 string; parse and reformat as "MM-dd HH:mm".
        // Order matters: try the PLAIN parse first (ISODateCache.parse, not
        // parseGoTime) so a genuinely unparseable string (corruption, not a
        // placeholder -- e.g. "not-a-date", pinned by the pre-existing
        // PaneRowBoundaryTests.testReceiptTimestampFormat) still falls back
        // to its own prefix, same as always. ONLY a string that DID parse
        // but carries Go's zero-year placeholder gets the "--" treatment
        // (see GoTime's doc comment in ISODateCache.swift) -- AppendReceipt
        // always stamps a real FinishedAt before writing, so this guards a
        // hand-edited/corrupted receipts.jsonl line or a future caller that
        // forgets to stamp it, never a real receipt.
        guard let d = ISODateCache.parse(finished_at) else {
            return finished_at.prefix(16).description
        }
        guard GoTime.hasRealYear(finished_at) else { return "--" }
        return receiptTimeFmt.string(from: d)
    }

    var reasonLabel: String {
        switch reason {
        case "done": return "done"
        case "verified": return "verified"
        case "error": return "error"
        case "quota_exhausted": return "quota exhausted"
        case "verify-failed": return "verify failed"
        case "max-turns": return "turn cap"
        case "budget": return "budget cap"
        case "stopped": return "stopped"
        default: return reason
        }
    }

    var quotaResetLabel: String {
        guard let reset = quota_reset_at, !reset.isEmpty else { return "Provider did not report a reset time." }
        return "Quota reset: \(reset)"
    }

    var costLabel: String {
        guard let c = cost_usd, c > 0 else { return "Cost not reported" }
        return String(format: "~$%.2f", c)
    }

    var durationLabel: String {
        guard let s = duration_s, s > 0 else { return "" }
        if s < 60 { return "\(s)s" }
        return "\(s / 60)m\(s % 60)s"
    }
}
