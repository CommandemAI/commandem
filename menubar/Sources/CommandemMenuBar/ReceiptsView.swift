import SwiftUI

// ReceiptsView is the P6 audit panel: a filterable list of finished unattended
// runs from receipts.jsonl. Each receipt shows when the run finished, which
// project, why it stopped, reported cost (or an explicit unknown), duration,
// and the branch
// to review when the run was isolated in a worktree. Calls
// `commandem queue --receipts --json` which emits {"receipts": [...]}.
struct ReceiptsView: View {
    @Environment(\.renderContext) private var renderContext
    let model: CommandemModel
    /// Set when the view is mounted as a main-window work pane (SuperPane.swift).
    var paneHost: WorkPaneHost? = nil
    private var inPane: Bool { paneHost != nil }
    @Environment(\.dismiss) private var dismiss
    @State private var gate = LoadGate()
    /// The window this view is hosted in, so the Debrief's readiness checks look
    /// at THIS window and not at an unrelated window's sheet.
    @State private var hostWindow = HostWindowBox()
    @State private var paneGeneration: Int? = nil
    /// Everything the pane shows from a read, in one value so a period change
    /// clears it as a unit (ReceiptsPaneData). A failed read keeps its reason
    /// here and never reads as "No receipts yet."
    @State private var data = ReceiptsPaneData()
    /// True from mount until the Debrief sheet is presented (or given up on);
    /// the pane's unsaved-work guard holds the pane open meanwhile.
    @State private var debriefPending = false
    /// Test/harness seam: a deterministic loader for the fixture runs (live
    /// harness only). nil in production.
    @MainActor static var loaderOverride: ((ReceiptReportPeriod) -> ReceiptsLoad.Parsed)?

    @State private var filter: String
    @State private var period: ReceiptReportPeriod = .sevenDays
    @State private var groupFilter: ReceiptGroupJSON?
    @State private var replayRunID: String?
    @State private var debriefRunID: String?
    private let initialDebriefRunID: String?

    /// `focusedRun`: opened for one run (finished-run notification). The
    /// receipt is written after the run ends, so it may legitimately not exist
    /// yet when the toast is clicked; the empty state then says so.
    private let focusedRun: Bool

    init(model: CommandemModel, initialFilter: String = "", focusedRun: Bool = false,
         initialDebriefRunID: String? = nil, initialPeriod: ReceiptReportPeriod = .sevenDays,
         paneHost: WorkPaneHost? = nil) {
        self.model = model
        _period = State(initialValue: initialPeriod)
        self.paneHost = paneHost
        self.focusedRun = focusedRun
        _filter = State(initialValue: initialFilter)
        self.initialDebriefRunID = initialDebriefRunID
    }

    /// Empty-state copy. Pure so the honest "not written yet" wording is tested.
    static func emptyState(filter: String, focusedRun: Bool, anyReceipts: Bool)
        -> (title: String, detail: String) {
        if focusedRun && !filter.isEmpty {
            return ("No receipt for run \(filter) yet.",
                    "A receipt is written after a run ends, so it may still be arriving. Refresh in a moment. A run that never wrote one (for example one that was stopped abruptly) will not appear here. Clear the filter to see all reports.")
        }
        if !filter.isEmpty { return ("No run reports match \"\(filter)\".", "") }
        return anyReceipts
            ? ("No run reports match these filters.", "")
            : ("No receipts yet.", "Autopilot and the runner write one per finished run.")
    }

    private var filtered: [ReceiptJSON] {
        let scoped = groupFilter.map { selected in
            data.receipts.filter { $0.matches(group: selected) }
        } ?? data.receipts
        guard !filter.isEmpty else { return scoped }
        let q = filter.lowercased()
        return scoped.filter { $0.matches(q) }
    }

    var body: some View {
        let _ = RenderWatch.tick("ReceiptsView", context: renderContext)
        VStack(alignment: .leading, spacing: 0) {
            // Header: the sheet keeps its own title and Close; in a pane the
            // chrome owns both.
            if !inPane {
                HStack {
                    Label("Run Reports", systemImage: "receipt")
                        .font(.title2).bold()
                    Spacer()
                    Button("Close") { dismiss() }.keyboardShortcut(.cancelAction)
                }
                .padding()
            }
            Text("Receipt-backed provider, Account, model, effort, token, cost, and outcome reporting.")
                .font(.caption).foregroundStyle(.secondary).padding(.horizontal)
                .padding(.top, inPane ? Space.sm : 0)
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
                    .help("Clear Account report drill-down")
                }
                if !filter.isEmpty {
                    Button { filter = "" } label: {
                        Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
                    }
                    .buttonStyle(.plain)
                }
                Button { Task { await load() } } label: { Image(systemName: "arrow.clockwise") }
                    .help("Reload run reports")
                    .accessibilityLabel("Reload run reports")
            }
            .padding(.horizontal).padding(.vertical, Space.sm)
            .paneHorizontallyScrollable(minWidth: 520, enabled: inPane, showsIndicators: false)
            .themedSurface(.inset, fallback: Color.secondary.opacity(0.06))

            if !data.loadedOnce {
                HStack { Spacer(); ProgressView().controlSize(.small); Spacer() }.padding()
            } else if let loadError = data.error, data.receipts.isEmpty {
                VStack(spacing: 6) {
                    Image(systemName: "exclamationmark.triangle").font(.title).foregroundStyle(StatusPalette.warn)
                    Text("Run reports could not be read.").foregroundStyle(.secondary)
                    Text(loadError).font(.caption).foregroundStyle(.secondary)
                        .multilineTextAlignment(.center).padding(.horizontal)
                        .textSelection(.enabled)
                    Button("Try again") { Task { await load() } }
                        .accessibilityIdentifier("commandcenter.receipts.retry")
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .accessibilityIdentifier("commandcenter.receipts.error")
            } else if filtered.isEmpty {
                VStack(spacing: 6) {
                    Image(systemName: "tray").font(.title).foregroundStyle(.secondary)
                    let empty = Self.emptyState(filter: filter, focusedRun: focusedRun,
                                                anyReceipts: !data.receipts.isEmpty)
                    Text(empty.title).foregroundStyle(.secondary)
                    if !empty.detail.isEmpty {
                        Text(empty.detail)
                            .font(.caption).foregroundStyle(.secondary)
                            .multilineTextAlignment(.center)
                            .padding(.horizontal)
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
                        if let loadError = data.error {
                            Label("Could not refresh: \(loadError) Showing the last result.",
                                  systemImage: "exclamationmark.triangle")
                                .font(.caption).foregroundStyle(StatusPalette.warn)
                                .accessibilityIdentifier("commandcenter.receipts.stale")
                        }
                        if let economics = data.economics {
                            ReceiptReportSummary(
                                period: period,
                                economics: economics,
                                groups: data.groups,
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
        .background(HostWindowReader(box: hostWindow))
        .frame(minWidth: inPane ? 0 : 640, idealWidth: inPane ? nil : 760,
               maxWidth: inPane ? .infinity : nil,
               minHeight: inPane ? 0 : 440, idealHeight: inPane ? nil : 560,
               maxHeight: inPane ? .infinity : nil)
        .onAppear {
            paneGeneration = paneHost?.claimMount()
            // The helper's own guard: a selection change (a scene-restored one at
            // launch) must not close the pane out from under a Debrief that is
            // about to present or is up. User-initiated closes then ask first.
            paneHost?.unsavedWorkSummary = "A Debrief is opening on this pane."
            paneHost?.hasUnsavedWork = { debriefPending || debriefRunID != nil }
            paneHost?.escapeConsumer = {
                if groupFilter != nil { groupFilter = nil; return true }
                if !filter.isEmpty { filter = ""; return true }
                return false
            }
        }
        .onDisappear {
            gate.invalidate()
            paneHost?.reset(generation: paneGeneration)
        }
        .task {
            // Present the Debrief once the pane is mounted and no other sheet is
            // up (never a fixed delay). Cancellation is checked after every wait.
            guard let id = initialDebriefRunID, DebriefDoc.isValidRunID(id), debriefRunID == nil else {
                debriefPending = false
                return
            }
            debriefPending = true
            var waited = 0.0
            var announced = false
            while !Task.isCancelled {
                // Any visible window / any attached sheet, not the key window: the key
                // window is nil whenever the app is not frontmost (a notification
                // click at launch, the live harness), which must not stall this.
                let windows = NSApp.windows
                let readiness = DebriefOpenPlan.readiness(
                    hosted: inPane,
                    hostVisible: hostWindow.window.map { $0.isVisible },
                    hostSheetUp: hostWindow.window.map { $0.attachedSheet != nil } ?? false,
                    anyVisible: windows.contains { $0.isVisible && !($0 is NSPanel) },
                    anySheetUp: windows.contains { $0.attachedSheet != nil })
                switch DebriefOpenPlan.step(
                    windowReady: readiness.ready, sheetUp: readiness.sheetUp, waited: waited) {
                case .present:
                    debriefRunID = id
                    debriefPending = false
                    return
                case .wait(let announce):
                    if announce, !announced {
                        announced = true
                        model.flash("The Debrief opens when the open sheet closes.")
                    }
                    try? await Task.sleep(nanoseconds: 50_000_000)
                    waited += 0.05
                case .giveUp:
                    debriefPending = false
                    model.flash("Could not open the Debrief for run \(id): another sheet stayed open.")
                    return
                }
            }
        }
        .task(id: period) {
            groupFilter = nil
            data.periodChanged()
            await load()
            // The toast can fire before the receipt lands: look once more shortly
            // after, bounded to one retry, cancelled with the view.
            if focusedRun, !filter.isEmpty, filtered.isEmpty {
                try? await Task.sleep(nanoseconds: 3_000_000_000)
                if !Task.isCancelled { await load() }
            }
        }
        .environment(\.openURL, OpenURLAction { url in
            guard url.scheme == "commandem",
                  let runID = url.pathComponents.dropFirst().first else { return LinkOpen.openURLResult(url) }
            if url.host == "debrief" { debriefRunID = runID; return .handled }
            guard url.host == "replay" else { return LinkOpen.openURLResult(url) }
            // In a pane, Replay replaces this pane; the sheet is the fallback
            // for a host-less (snapshot) mount.
            if let paneHost { paneHost.handoff(.replayFrom(runID: runID, back: .receipts(filter: filter, period: period))) } else { replayRunID = runID }
            return .handled
        })
        .sheet(isPresented: Binding(get: { debriefRunID != nil }, set: { if !$0 { debriefRunID = nil } })) {
            if let debriefRunID { DebriefView(model: model, runID: debriefRunID) }
        }
        .sheet(isPresented: Binding(get: { replayRunID != nil }, set: { if !$0 { replayRunID = nil } })) {
            if let replayRunID { ReplayView(model: model, runID: replayRunID) }
        }
    }

    private func load() async {
        let ticket = gate.begin()
        let parsed: ReceiptsLoad.Parsed
        if let override = Self.loaderOverride {
            parsed = override(period)
        } else {
            var receiptArgs = ["queue", "--receipts", "--json"]
            var groupArgs = ["queue", "--receipts", "--group-by", "agent,account,model,effort", "--json"]
            if let value = period.cliValue {
                receiptArgs += ["--period", value]
                groupArgs += ["--period", value]
            }
            let frozenReceiptArgs = receiptArgs
            let frozenGroupArgs = groupArgs
            async let receiptResult = CommandemExec.capture(
                commandemPath: model.commandemPath, frozenReceiptArgs, timeout: 30)
            async let groupResult = CommandemExec.capture(
                commandemPath: model.commandemPath, frozenGroupArgs, timeout: 30)
            let (rawReceipts, rawGroups) = await (receiptResult, groupResult)
            parsed = ReceiptsLoad.parse(receipts: rawReceipts, groups: rawGroups)
        }
        // A newer load (or the pane closing) owns the state now.
        guard gate.isCurrent(ticket) else { return }
        data.apply(parsed)
    }
}

/// Pure read of the two `queue --receipts` calls, so "a failed read says so"
/// is unit-tested without a process.
enum ReceiptsLoad {
    struct Parsed {
        var receipts: [ReceiptJSON]?
        var economics: ReceiptEconomicsJSON?
        var groups: ReceiptGroupsPayload?
        var error: String?
    }

    static func parse(receipts: CommandemExec.Result, groups: CommandemExec.Result) -> Parsed {
        var out = Parsed()
        if let data = receipts.output.data(using: .utf8),
           let top = try? JSONDecoder().decode(ReceiptsPayload.self, from: data) {
            out.receipts = top.receipts
            out.economics = top.economics
        } else {
            out.error = failureText(receipts)
        }
        if let data = groups.output.data(using: .utf8),
           let top = try? JSONDecoder().decode(ReceiptGroupsPayload.self, from: data) {
            out.groups = top
        }
        return out
    }

    static func failureText(_ r: CommandemExec.Result) -> String {
        if r.stderr.contains("capture timeout") { return "The read timed out after 30 seconds." }
        let raw = (r.stderr.isEmpty ? r.output : r.stderr)
            .trimmingCharacters(in: .whitespacesAndNewlines)
        if raw.isEmpty { return "The reader returned nothing (exit \(r.exitCode))." }
        let line = raw.split(separator: "\n").first.map(String.init) ?? raw
        return String(line.prefix(240))
    }
}

/// What Run Reports shows from a read. A period change clears it as a unit, so
/// a failed read under the new header can never present the previous period's
/// rows as the new period's.
struct ReceiptsPaneData: Equatable {
    var receipts: [ReceiptJSON] = []
    var economics: ReceiptEconomicsJSON?
    var groups: [ReceiptGroupJSON] = []
    var error: String?
    var loadedOnce = false

    mutating func periodChanged() { self = ReceiptsPaneData() }

    mutating func apply(_ parsed: ReceiptsLoad.Parsed) {
        if let fresh = parsed.receipts {
            if fresh != receipts { receipts = fresh }
            economics = parsed.economics
            error = nil
        } else {
            error = parsed.error
        }
        if let g = parsed.groups { groups = g.groups; economics = g.economics }
        loadedOnce = true
    }
}

/// When the Debrief sheet may present from a Run Reports pane: the window is up
/// and no other sheet is. Pure so the wait/announce/give-up rules are tested.
/// Remembers the NSWindow a view is hosted in (weakly).
@MainActor
final class HostWindowBox {
    weak var window: NSWindow?
}

struct HostWindowReader: NSViewRepresentable {
    let box: HostWindowBox
    func makeNSView(context: Context) -> NSView {
        let v = HostWindowProbeView()
        v.box = box
        return v
    }
    func updateNSView(_ nsView: NSView, context: Context) {
        (nsView as? HostWindowProbeView)?.box = box
        box.window = nsView.window
    }
}

final class HostWindowProbeView: NSView {
    weak var box: HostWindowBox?
    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        box?.window = window
    }
}

enum DebriefOpenPlan {
    enum Step: Equatable { case present, wait(announce: Bool), giveUp }

    /// Readiness for the Debrief sheet. In a pane it is THIS window's visibility
    /// and THIS window's attached sheet: a sheet open in another window neither
    /// blocks this one nor does another window being visible make this one ready.
    /// A host-less (snapshot) mount keeps the application-wide check.
    static func readiness(hosted: Bool, hostVisible: Bool?, hostSheetUp: Bool,
                          anyVisible: Bool, anySheetUp: Bool) -> (ready: Bool, sheetUp: Bool) {
        if hosted { return (hostVisible ?? false, hostSheetUp) }
        return (anyVisible, anySheetUp)
    }
    static let announceAfter = 0.5
    static let giveUpAfter = 120.0
    static func step(windowReady: Bool, sheetUp: Bool, waited: Double) -> Step {
        if waited >= giveUpAfter { return .giveUp }
        if !windowReady { return .wait(announce: false) }
        if sheetUp { return .wait(announce: waited >= announceAfter) }
        return .present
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
        // No --period means the CLI returns its 20 most recent receipts for
        // the list; "All" overstated that.
        case .all: return "Recent 20"
        }
    }
    /// Header for the summary card. The group totals behind it cover EVERY
    /// receipt when no period is passed, while the list shows only 20.
    var summaryTitle: String { self == .all ? "All-time" : title }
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
                Text("\(period.summaryTitle) execution report").font(.headline)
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
                Text("Provider · Account · model · effort").font(.caption).foregroundStyle(.secondary)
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
            if period == .all {
                Text("The totals above cover every receipt. The list below shows the 20 most recent.")
                    .font(.caption2).foregroundStyle(.secondary)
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
    @Environment(\.renderContext) private var renderContext
    let receipt: ReceiptJSON

    // Test-only body-eval probe (PaneRowBoundaryTests): nil in production,
    // one static nil-check per body eval (same cost class as RenderWatch).
    static var bodyEvalProbe: ((ReceiptJSON) -> Void)?

    static func == (l: ReceiptRow, r: ReceiptRow) -> Bool {
        l.receipt == r.receipt
    }

    var body: some View {
        let _ = RenderWatch.tick("ReceiptRow", context: renderContext)
        let _ = Self.bodyEvalProbe?(receipt)
        let r = receipt
        let trust = receiptTrust(r)
        return VStack(alignment: .leading, spacing: Space.xs) {
            HStack(spacing: Space.sm) {
                // The trust glyph shows the state Go computed for this
                // receipt (verdict.trust_state). It replaced the old
                // reason-colored dot, which painted a plain `done` and a
                // checked run the identical green (Mission m-fed79cd3).
                // How the state is known (which check, run, arm) is one
                // hover away, never always-visible prose.
                TrustGlyphView(trust: trust.trust, font: .caption2, state: trust.state, label: trust.label)
                    .help(receiptTrustHover(trust))
                Text(r.project).font(Typography.projectName)
                Text(r.kind).font(.caption2)
                    .padding(.horizontal, 5).padding(.vertical, 1)
                    .background(Capsule().fill(Color.secondary.opacity(0.12)))
                Spacer()
                // Coordinator review (Mission m-fed79cd3): the label text
                // must say what the COLOR means, not just echo the coarse
                // stop reason -- "done" rendered red/orange/green with no
                // explanation was exactly the confusion the trust glyph
                // exists to remove. receiptDisplayLabel replaces the bare
                // word for the done/verified reasons; every other stop
                // reason (error/quota_exhausted/verify-failed/max-turns/
                // budget/stopped) keeps its own existing word untouched.
                Text(receiptDisplayLabel(r))
                    .font(.caption).foregroundStyle(receiptReasonColor(r))
                    .lineLimit(1)
                    .help(receiptTrustHover(trust))
                Text(r.costLabel).font(.caption).foregroundStyle(.secondary)
                Text(r.durationLabel).font(.caption).foregroundStyle(.secondary)
                Text(r.timestamp).font(.caption2).foregroundStyle(.secondary)
                if let runID = r.run_id, !runID.isEmpty,
                   let url = URL(string: "commandem://debrief/" + runID) {
                    Link("Debrief", destination: url).font(.caption)
                        .accessibilityIdentifier("commandcenter.receipts.debrief.\(r.accessibilitySuffix)")
                }
                if let runID = r.run_id, !runID.isEmpty,
                   let url = URL(string: "commandem://replay/" + runID) {
                    Link(ProductWorkspace.replay.title, destination: url).font(.caption)
                }
            }
            let route = [r.agent.map { "provider=\($0)" },
                         r.account.map { "account=\($0)" },
                         r.model.map { "model=\($0)" },
                         r.effort.map { "effort=\($0)" }]
                .compactMap { $0 }
                .joined(separator: " · ")
            if !route.isEmpty {
                Text(route).font(.caption2.monospaced()).foregroundStyle(.secondary)
            } else {
                Text("provider/Account/model/effort unknown (legacy receipt)")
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

// ReceiptTrustDisplay is what a receipt row shows about trust. Every field
// is Go's (the `verdict` object on `queue --receipts --json`, decided by
// missiongrade through missionstep.ReceiptTrust). The app holds no copy of
// the rule.
struct ReceiptTrustDisplay: Equatable {
    /// The coarse card word (mission_trust).
    var trust: String
    /// The named state (mission_trust_states); nil when the CLI sent none.
    var state: String?
    /// The state in plain words, shown as the row's outcome label.
    var label: String
    /// Which check, run and arm the state rests on, shown on hover.
    var knownBy: String
}

/// Shown when a receipt arrives with no trust state (a CLI older than
/// 2026-11-13). The app says it does not know; it does not guess from the
/// gate or grade fields.
enum ReceiptTrustFallback {
    static let label = "Trust not reported"
    static let knownBy = "This receipt came without a trust state. Update the commandem CLI to see how the run was checked."
}

// receiptTrust reads the trust state Go computed for one receipt.
//
// Trigger (release-readiness audit, 2026-11-13): this function used to
// re-derive the word in Swift from the receipt's gate or grade, and gave
// "verified" to a passed gate or project test that ran on the work only,
// with no base arm. Go's rule calls that "Check passed, not shown to
// discriminate" (verified needs the check seen red on the unchanged base;
// a receipt has no base arm, so a receipt row never reads verified).
// Mechanism: two copies of one rule. Change: no rule here;
// the row shows `verdict.trust_state`, `trust_label` and `known_by`.
func receiptTrust(_ r: ReceiptJSON) -> ReceiptTrustDisplay {
    guard let v = r.verdict, let state = v.trust_state, !state.isEmpty else {
        return ReceiptTrustDisplay(trust: MissionTrustVocab.unknown.rawValue, state: nil,
                                   label: ReceiptTrustFallback.label, knownBy: ReceiptTrustFallback.knownBy)
    }
    let trust = v.trust ?? MissionTrustVocab.unknown.rawValue
    return ReceiptTrustDisplay(
        trust: trust, state: state,
        label: TrustGlyph.label(for: trust, goLabel: v.trust_label),
        knownBy: v.known_by ?? "")
}

/// Hover text for the receipt row's glyph: the label and how it is known.
func receiptTrustHover(_ t: ReceiptTrustDisplay) -> String {
    TrustGlyph.hoverText(label: t.label, knownBy: t.knownBy, fallback: t.label)
}

/// Go's "how it is known" for a receipt whose label is the trust label
/// (the done/verified stop reasons). Empty when the CLI sent none or the
/// row shows a run-outcome reason instead.
func receiptKnownBy(_ r: ReceiptJSON) -> String {
    guard receiptEndsAsClaimedDone(r.reason) else { return "" }
    return r.verdict?.known_by ?? ""
}

/// Stop reasons where the run ended reporting its goal done (Go's stoppedBy
/// "goal" or a passing gate). For these the trust label is the outcome, never
/// the bare word. `sentinel` is the agent's own AUTOPILOT_DONE claim.
func receiptEndsAsClaimedDone(_ reason: String) -> Bool {
    ["done", "verified", "sentinel", "until"].contains(reason)
}

/// The receipt row's displayed OUTCOME label. For the done/verified stop
/// reasons the bare word says nothing about whether the work was checked,
/// so the row shows Go's trust label instead. Every other reason (error,
/// quota_exhausted, verify-failed, max-turns, budget, stopped) keeps
/// `reasonLabel`: those name a real run-outcome event the trust axis does
/// not speak to. Note the stop reason "verified" only means the in-loop
/// verify command passed; it is never shown as the word verified.
func receiptDisplayLabel(_ r: ReceiptJSON) -> String {
    guard receiptEndsAsClaimedDone(r.reason) else { return r.reasonLabel }
    return receiptTrust(r).label
}

// Internal (not file-private) so MissionTrustGlyphTests can pin the exact
// collapse this fix closes. Mission m-fed79cd3 fix: "done"/"verified"/
// anything else that isn't a recognized run-outcome failure now colors off
// the receipt's OWN evidence (receiptTrust), not the coarse stop reason --
// a `done` receipt with a passed gate differs visibly from a `done`
// receipt with none. `error`/`quota_exhausted`/`verify-failed`/
// `max-turns`/`budget` stay on the run-OUTCOME axis unchanged (a genuinely
// failed/capped run should look alarming regardless of what its evidence
// says).
func receiptReasonColor(_ r: ReceiptJSON) -> Color {
    switch r.reason {
    case "error", "quota_exhausted", "verify-failed": return StatusPalette.bad
    case "max-turns", "budget": return StatusPalette.warn
    default:
        let t = receiptTrust(r)
        return TrustGlyph.forState(t.state, trust: t.trust).color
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
struct ReceiptsPayload: Decodable {
    let receipts: [ReceiptJSON]
    let economics: ReceiptEconomicsJSON
}

struct ReceiptGroupsPayload: Decodable {
    let groups: [ReceiptGroupJSON]
    let economics: ReceiptEconomicsJSON
}

// GateClaimResultJSON mirrors one gatecontract.ClaimResult claim from a
// Receipt's `gate` field (internal/gatecontract/types.go). Decoded
// tolerantly (every field optional) per the contract-resilience doctrine --
// decoders degrade, never blank -- since the gate contract evolves
// independently of this view.
// Hashable (Mission m-fed79cd3 Slice 4): both Gate* types are now also
// embedded (via MissionStepJSON.gate_result) inside RoadmapMission/
// CommandemRoadmapBoard.Mission, which are Hashable -- every stored
// field here is already a Hashable type, so this is additive and free.
struct GateClaimResultJSON: Codable, Hashable {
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
struct GateResultJSON: Codable, Hashable {
    var status: String? = nil
    var aggregation: String? = nil
    var claims: [GateClaimResultJSON]? = nil
    var limitations: [String]? = nil
}

// MissionStepJSON mirrors missionstep.Result (internal/missionstep,
// Mission m-fed79cd3): the derived, never-stored indicator of how far a
// Mission's REAL work has gotten, independent of its stored
// registry.Mission.Status (scheduling intent). Decoded tolerantly --
// every field but the two cheap scalars optional -- per the
// contract-resilience doctrine (decoders degrade, never blank): an older
// CLI's `roadmap --json` simply omits the whole `step` key, which the
// owning Mission types (RoadmapMission, CommandemRoadmapBoard.Mission)
// already treat as "no evidence computed yet" via their own Optional,
// never an error.
struct MissionStepJSON: Codable, Hashable {
    var step: String = "shape"
    var step_index: Int = 0
    var trust: String = "unknown"
    var source: String = "none"
    var why: String = ""
    var reasons: [String]? = nil
    // The named evidence state behind `trust` (contract/vocab.json
    // mission_trust_states), its plain-words label and "how it is known"
    // (which check, run and arm). Go decides all three (missiongrade.Trust);
    // the app shows them as given and never derives "verified". Optional:
    // a CLI older than 2026-11-13 omits them and the row falls back to the
    // coarse `trust` word and `why`.
    var trust_state: String? = nil
    var trust_label: String? = nil
    var known_by: String? = nil
    // The optional stronger mark on a verified step: the check was also
    // approved. Go sets it; absent reads false. It never changes the word.
    var check_approved: Bool? = nil
    var run_ref: String? = nil
    var receipt_ref: String? = nil
    var landed_sha: String? = nil
    // Additive (Mission m-3dcd3ddc): the Land commit's time, and when a
    // verified result was recorded (Go sets checked_at only for verified).
    // RFC3339; nil on an older CLI or when no time is on record.
    var landed_at: String? = nil
    var checked_at: String? = nil
    // Full gate evidence (claims/limitations) for the hover card/context
    // menu -- never rendered always-visible, per the progressive-
    // disclosure render doctrine. Reuses the same GateResultJSON a
    // receipt's own `gate` field already decodes.
    var gate_result: GateResultJSON? = nil

    init(step: String = "shape", step_index: Int = 0, trust: String = "unknown",
         source: String = "none", why: String = "", reasons: [String]? = nil,
         trust_state: String? = nil, trust_label: String? = nil, known_by: String? = nil,
         check_approved: Bool? = nil,
         run_ref: String? = nil, receipt_ref: String? = nil, landed_sha: String? = nil,
         gate_result: GateResultJSON? = nil,
         landed_at: String? = nil, checked_at: String? = nil) {
        self.step = step
        self.step_index = step_index
        self.trust = trust
        self.source = source
        self.why = why
        self.reasons = reasons
        self.trust_state = trust_state
        self.trust_label = trust_label
        self.known_by = known_by
        self.check_approved = check_approved
        self.run_ref = run_ref
        self.receipt_ref = receipt_ref
        self.landed_sha = landed_sha
        self.gate_result = gate_result
        self.landed_at = landed_at
        self.checked_at = checked_at
    }
}

extension MissionStepJSON {
    private enum CodingKeys: String, CodingKey {
        case step, step_index, trust, source, why, reasons
        case trust_state, trust_label, known_by, check_approved
        case run_ref, receipt_ref, landed_sha, gate_result
        case landed_at, checked_at
    }

    // Tolerant decode (contract-resilience doctrine: "decoders degrade,
    // never blank"): every field -- including the five Go always emits
    // when the `step` object is present at all -- falls back to its own
    // default rather than failing the whole decode (and with it, the
    // owning Mission/card and potentially the surrounding array) over one
    // missing or future-schema key.
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        step = try c.decodeIfPresent(String.self, forKey: .step) ?? "shape"
        step_index = try c.decodeIfPresent(Int.self, forKey: .step_index) ?? 0
        trust = try c.decodeIfPresent(String.self, forKey: .trust) ?? "unknown"
        source = try c.decodeIfPresent(String.self, forKey: .source) ?? "none"
        why = try c.decodeIfPresent(String.self, forKey: .why) ?? ""
        reasons = try c.decodeIfPresent([String].self, forKey: .reasons)
        trust_state = try c.decodeIfPresent(String.self, forKey: .trust_state)
        trust_label = try c.decodeIfPresent(String.self, forKey: .trust_label)
        known_by = try c.decodeIfPresent(String.self, forKey: .known_by)
        check_approved = try c.decodeIfPresent(Bool.self, forKey: .check_approved)
        run_ref = try c.decodeIfPresent(String.self, forKey: .run_ref)
        receipt_ref = try c.decodeIfPresent(String.self, forKey: .receipt_ref)
        landed_sha = try c.decodeIfPresent(String.self, forKey: .landed_sha)
        gate_result = try c.decodeIfPresent(GateResultJSON.self, forKey: .gate_result)
        landed_at = try c.decodeIfPresent(String.self, forKey: .landed_at)
        checked_at = try c.decodeIfPresent(String.self, forKey: .checked_at)
    }

    func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(step, forKey: .step)
        try c.encode(step_index, forKey: .step_index)
        try c.encode(trust, forKey: .trust)
        try c.encode(source, forKey: .source)
        try c.encode(why, forKey: .why)
        try c.encodeIfPresent(reasons, forKey: .reasons)
        try c.encodeIfPresent(trust_state, forKey: .trust_state)
        try c.encodeIfPresent(trust_label, forKey: .trust_label)
        try c.encodeIfPresent(known_by, forKey: .known_by)
        try c.encodeIfPresent(check_approved, forKey: .check_approved)
        try c.encodeIfPresent(run_ref, forKey: .run_ref)
        try c.encodeIfPresent(receipt_ref, forKey: .receipt_ref)
        try c.encodeIfPresent(landed_sha, forKey: .landed_sha)
        try c.encodeIfPresent(landed_at, forKey: .landed_at)
        try c.encodeIfPresent(checked_at, forKey: .checked_at)
        try c.encodeIfPresent(gate_result, forKey: .gate_result)
    }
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

// ReceiptVerdictJSON mirrors debrief.Verdict as attached to each row of
// `queue --receipts --json`. `outcome` is the older, weaker Debrief word
// (its "verified" means a passed outcome gate with no base run) and is not
// rendered as a grade here. The trust fields are the strict state from
// missiongrade. Every field optional (decoders degrade, never blank).
struct ReceiptVerdictJSON: Decodable, Equatable {
    var outcome: String? = nil
    var gate_state: String? = nil
    var gate_source: String? = nil
    var note: String? = nil
    var trust: String? = nil
    var trust_state: String? = nil
    var trust_label: String? = nil
    var known_by: String? = nil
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
    /// Codex list-price estimate (Go est_cost_usd/est_state); never reported spend.
    var est_cost_usd: Double? = nil
    var est_state: String? = nil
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
    /// open|merged|rejected|gone from local Git (`queue --receipts --json`); nil = an older
    /// CLI or unreadable repository, shown as unknown, never guessed.
    var branch_state: String? = nil
    var origin_signal: String? = nil
    /// The agent's stated reason when it stopped as blocked (`reason == "blocked"`); nil otherwise.
    var blocked_note: String? = nil
    /// Go's reading of this receipt (`verdict` on `queue --receipts --json`),
    /// including the trust state. Nil on an older CLI.
    var verdict: ReceiptVerdictJSON? = nil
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
        // A numeric year before GoTime.minRealYear is Go's zero placeholder:
        // check it before parsing, because ISODateCache.parse returns nil for
        // it (bc714a0e1) and the raw-prefix fallback below is for corrupt text.
        if let year = Int(finished_at.prefix(4)), year < GoTime.minRealYear { return "--" }
        guard let d = ISODateCache.parse(finished_at) else {
            return finished_at.prefix(16).description
        }
        return receiptTimeFmt.string(from: d)
    }

    var reasonLabel: String {
        switch reason {
        case "done": return "done"
        // The stop reason, not a grade: the in-loop verify command passed.
        case "verified": return "verify command passed"
        case "error": return "error"
        case "quota_exhausted": return "quota exhausted"
        case "verify-failed": return "verify failed"
        case "max-turns": return "turn cap"
        case "budget": return "budget cap"
        case "stopped": return "stopped"
        // Go's autopilotReason: AUTOPILOT_DONE (the agent's own claim) and AUTOPILOT_BLOCKED.
        case "sentinel": return "agent reported done"
        case "blocked": return "agent stopped, blocked"
        case "until": return "goal check passed"
        case "gate-rejected": return "check failed"
        case "gate-vacuous": return "check could not fail"
        case "gate-inconclusive": return "check inconclusive"
        case "gate-tampered": return "check tampered with"
        default: return reason
        }
    }

    var quotaResetLabel: String {
        guard let reset = quota_reset_at, !reset.isEmpty else { return "Provider did not report a reset time." }
        return "Quota reset: \(reset)"
    }

    var costLabel: String {
        guard let c = cost_usd, c > 0 else {
            if let e = est_cost_usd { return String(format: "Cost not reported; about $%.2f at list price (estimate)", e) }
            if est_state == "unknown_model" { return "Cost not reported (no estimate: model price unknown)" }
            if est_state == "cache_split_unknown" { return "Cost not reported (no estimate: cache split not recorded)" }
            return "Cost not reported"
        }
        return String(format: "~$%.2f", c)
    }

    var durationLabel: String {
        guard let s = duration_s, s > 0 else { return "" }
        if s < 60 { return "\(s)s" }
        return "\(s / 60)m\(s % 60)s"
    }
}
