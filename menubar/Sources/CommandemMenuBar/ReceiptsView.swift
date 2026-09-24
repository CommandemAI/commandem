import SwiftUI

// ReceiptsView is the P6 audit panel: a filterable list of finished unattended
// runs from receipts.jsonl. Each receipt shows when the run finished, which
// project, why it stopped, real cost (or "Max plan"), duration, and the branch
// to review when the run was isolated in a worktree. Calls
// `commandem queue --receipts --json` which emits {"receipts": [...]}.
struct ReceiptsView: View {
    let model: CommandemModel
    @Environment(\.dismiss) private var dismiss

    @State private var receipts: [ReceiptJSON] = []
    @State private var loadedOnce = false
    @State private var filter: String
    @State private var replayRunID: String?

    init(model: CommandemModel, initialFilter: String = "") {
        self.model = model
        _filter = State(initialValue: initialFilter)
    }

    private var filtered: [ReceiptJSON] {
        guard !filter.isEmpty else { return receipts }
        let q = filter.lowercased()
        return receipts.filter { $0.matches(q) }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            // Header
            HStack {
                Label("Run Receipts", systemImage: "receipt")
                    .font(.title2).bold()
                Spacer()
                Button { Task { await load() } } label: { Image(systemName: "arrow.clockwise") }
                Button("Close") { dismiss() }.keyboardShortcut(.cancelAction)
            }
            .padding()
            Text("Finished unattended runs -- cost, duration, and branch to review.")
                .font(.caption).foregroundStyle(.secondary).padding(.horizontal)
            Divider().padding(.top, Space.sm)

            // Filter bar
            HStack {
                Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                TextField("Filter by project, run, branch, reason, or task", text: $filter)
                    .textFieldStyle(.plain)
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
                        ForEach(filtered.reversed()) { r in
                            ReceiptRow(receipt: r).equatable()
                        }
                    }
                    .padding()
                }
            }
        }
        .frame(minWidth: 640, idealWidth: 760, minHeight: 440, idealHeight: 560)
        .task { await load() }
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
        let r = await CommandemExec.capture(
            commandemPath: model.commandemPath,
            ["queue", "--receipts", "--json"]
        )
        guard let data = r.output.data(using: .utf8),
              let top = try? JSONDecoder().decode(ReceiptsPayload.self, from: data)
        else {
            loadedOnce = true
            return
        }
        if top.receipts != receipts { receipts = top.receipts }
        loadedOnce = true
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
                if let account = r.account, !account.isEmpty {
                    Text("profile=\(account)").font(.caption2).foregroundStyle(.secondary)
                }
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

// Shared formatter instances: ISO8601DateFormatter/DateFormatter are ~100us
// to CREATE (the parse itself is cheap), and ReceiptJSON.timestamp used to
// allocate three per row per body eval -- hundreds of allocations per filter
// keystroke on a long receipt list. Formatters are value-in/value-out and
// body evaluation is main-thread-serial, so statics are safe (the same
// doctrine as CommandemPanes' shared formatters).
private let receiptISOFrac: ISO8601DateFormatter = {
    let f = ISO8601DateFormatter()
    f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
    return f
}()
private let receiptISOPlain = ISO8601DateFormatter()
private let receiptTimeFmt: DateFormatter = {
    let f = DateFormatter()
    f.dateFormat = "MM-dd HH:mm"
    return f
}()

// Top-level JSON envelope from `commandem queue --receipts --json`.
private struct ReceiptsPayload: Decodable {
    let receipts: [ReceiptJSON]
}

struct ReceiptJSON: Decodable, Identifiable, Equatable {
    let project: String
    let task: String
    let kind: String
    let model: String?
    var account: String? = nil
    var fallback_account: String? = nil
    var failover_from: String? = nil
    var quota_reset_at: String? = nil
    let reason: String
    let turns: Int?
    let cost_usd: Double?
    let duration_s: Int?
    let verify_fails: Int?
    let run_id: String?
    let branch: String?
    let diff_stat: String?
    let finished_at: String

    var id: String { finished_at + project + task }

    func matches(_ lowercasedQuery: String) -> Bool {
        let fields: [String?] = [project, reason, task, model, account, fallback_account,
                                 failover_from, quota_reset_at, run_id, branch]
        return fields
            .compactMap { $0?.lowercased() }
            .contains { $0.contains(lowercasedQuery) }
    }

    var timestamp: String {
        // finished_at is an RFC3339 string; parse and reformat as "MM-dd HH:mm".
        // Shared formatter statics (see above): creating formatters per call
        // was measurable when this ran per row per body eval.
        let date = receiptISOFrac.date(from: finished_at)
            ?? receiptISOPlain.date(from: finished_at)
        guard let d = date else { return finished_at.prefix(16).description }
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
        guard let c = cost_usd, c > 0 else { return "Max plan" }
        return String(format: "~$%.2f", c)
    }

    var durationLabel: String {
        guard let s = duration_s, s > 0 else { return "" }
        if s < 60 { return "\(s)s" }
        return "\(s / 60)m\(s % 60)s"
    }
}
