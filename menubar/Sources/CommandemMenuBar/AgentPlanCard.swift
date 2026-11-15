import AppKit
import SwiftUI

/// The awaiting-approval card in the Actions pane: a short title from the
/// task, then the PLAN the agent produced -- not the task text.
///
/// Before 2026-09-24 the pane rendered `Plan ready: <task>`, so a queued task
/// written as a ~1,300-character brief showed up as one giant unbroken block,
/// and the plan itself (320 lines for mission 542) was never visible anywhere
/// in the app. The plan is fetched on demand with `queue --run <id> --json`
/// (the stream snapshot deliberately carries no plan text: it ticks every 3s
/// for every project), collapsed to a preview by default, and bounded when
/// expanded -- a read cap is not a render cap.
struct AgentPlanCard: View, Equatable {
    let runID: String
    let task: String
    let commandemPath: String?
    let project: String?
    let onReadable: ((Bool, String?) -> Void)?
    let onDiscarded: (() -> Void)?

    @State private var plan: String? = nil
    @State private var loadFailed = false
    @State private var expanded = false
    @State private var revision: String?
    @State private var validatedReadable: Bool
    @State private var loadedIdentity: String
    @State private var confirmDiscard = false
    @State private var discarding = false
    @State private var discardOutcome: String?

    /// initialPlan seeds the card without a CLI round trip (snapshot
    /// fixtures); nil fetches the run's plan on appear.
    init(runID: String, task: String, commandemPath: String?,
         initialPlan: String? = nil, expanded: Bool = false, initialRevision: String? = nil,
         project: String? = nil, onReadable: ((Bool, String?) -> Void)? = nil,
         onDiscarded: (() -> Void)? = nil) {
        self.runID = runID
        self.task = task
        self.commandemPath = commandemPath
        self.project = project
        self.onReadable = onReadable
        self.onDiscarded = onDiscarded
        _plan = State(initialValue: initialPlan)
        _expanded = State(initialValue: expanded)
        _revision = State(initialValue: initialRevision)
        _validatedReadable = State(initialValue: initialPlan?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty == false)
        _loadedIdentity = State(initialValue: Self.identity(runID, project, task, commandemPath))
    }

    static func == (a: Self, b: Self) -> Bool {
        a.runID == b.runID && a.task == b.task && a.commandemPath == b.commandemPath && a.project == b.project
    }

    /// Longest title shown; the full task is one click away in the tooltip.
    static let titleCap = 140
    /// Lines of plan shown while collapsed.
    static let previewLines = 8
    /// Most plan text laid out when expanded (the Go side already caps what
    /// it stores at 64KB; this bounds what one layout pass has to measure).
    static let displayCap = 12_000

    /// First non-empty line of the task, clipped. A task written as a long
    /// brief becomes a readable headline instead of the whole brief.
    static func title(task: String) -> String {
        let first = task.split(whereSeparator: \.isNewline)
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .first { !$0.isEmpty } ?? ""
        guard first.count > titleCap else { return first }
        let cut = first.prefix(titleCap)
        if let space = cut.lastIndex(of: " "), cut.distance(from: cut.startIndex, to: space) > titleCap / 2 {
            return String(cut[..<space]) + "…"
        }
        return String(cut) + "…"
    }

    /// The first `lines` non-blank lines of the plan, and whether more exist.
    static func preview(plan: String, lines: Int = previewLines) -> (text: String, truncated: Bool) {
        let all = plan.split(separator: "\n", omittingEmptySubsequences: false)
        var kept: [Substring] = []
        var i = 0
        while i < all.count && kept.count < lines {
            if !(kept.isEmpty && all[i].trimmingCharacters(in: .whitespaces).isEmpty) {
                kept.append(all[i])
            }
            i += 1
        }
        let rest = all[i...].contains { !$0.trimmingCharacters(in: .whitespaces).isEmpty }
        return (kept.joined(separator: "\n"), rest)
    }

    /// Plan text bounded for layout, cut on a line boundary with a note.
    static func display(plan: String, cap: Int = displayCap) -> String {
        guard plan.count > cap else { return plan }
        let head = plan.prefix(cap)
        let cut = head.lastIndex(of: "\n") ?? head.endIndex
        return String(head[..<cut]) + "\n\n… plan continues (\(plan.count - head.distance(from: head.startIndex, to: cut)) more characters). Use Copy plan or `commandem queue --run` for the rest."
    }

    /// Decodes `commandem queue --run <id> --json` -> the run's plan.
    static func decodePlan(_ json: String) -> String? {
        struct Wrapper: Decodable { struct Run: Decodable { let plan: String? }; let run: Run }
        guard let data = json.data(using: .utf8),
              let w = try? JSONDecoder().decode(Wrapper.self, from: data) else { return nil }
        return w.run.plan ?? ""
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.xs) {
            Label(Self.title(task: task), systemImage: "checklist")
                .font(.callout.weight(.semibold))
                .lineLimit(2)
                .help(task)
            planBody
            if runID.isEmpty, project != nil, revision != nil {
                Button("Discard plan", role: .destructive) { confirmDiscard = true }
                    .disabled(discarding || discardOutcome == "Discarded. Nothing executed; the request and plan are kept.")
            }
            if let discardOutcome {
                Text(String(discardOutcome.prefix(500))).font(.caption).textSelection(.enabled)
            }
        }
        .task(id: Self.identity(runID, project, task, commandemPath)) { await load() }
        .alert("Discard the stored plan for \(project ?? "this project")?", isPresented: $confirmDiscard) {
            Button("Cancel", role: .cancel) {}
            Button("Discard plan", role: .destructive) { Task { await discard() } }
        } message: {
            Text("The request and plan are kept. Nothing executes.")
        }
    }

    @ViewBuilder private var planBody: some View {
        if let plan, !plan.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            if expanded {
                // Inline in the Actions pane's own scroller, bounded by the
                // display cap -- NOT a nested ScrollView with .frame(maxHeight:),
                // the content-probe wedge class NestedScrollGuardTests forbids
                // (two field freezes, 2026-08-10).
                MarkdownText(text: Self.display(plan: plan))
                    .linkOpenRouted()
                    .font(.callout)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .textSelection(.enabled)
            } else {
                // Rendered as markdown like the expanded view (raw `#`/`##`
                // and backticks read as noise); 8 lines is cheap to lay out.
                MarkdownText(text: Self.preview(plan: Self.display(plan: plan)).text)
                    .linkOpenRouted()
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            HStack(spacing: Space.sm) {
                if expanded || Self.preview(plan: plan).truncated || plan.count > Self.displayCap {
                    Button(expanded ? "Collapse plan" : "Show full plan") { expanded.toggle() }
                }
                Button("Copy plan") {
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(plan, forType: .string)
                }
            }
            .buttonStyle(.link)
            .font(.caption)
        } else if loadFailed {
            Text("Could not load a readable stored plan. Approval is unavailable until the plan can be reviewed.")
                .font(.caption).foregroundStyle(.secondary)
        } else if plan != nil {
            Text("This run recorded no plan text.")
                .font(.caption).foregroundStyle(.secondary)
        } else {
            Text("Loading plan…").font(.caption).foregroundStyle(.secondary)
        }
    }

    struct StoredPreview: Decodable {
        let plan: Plan
        struct Plan: Decodable {
            let plan: String
            let revision: String
            let phase: String
            let readable: Bool
        }
    }

    private static func identity(_ runID: String, _ project: String?, _ task: String, _ path: String?) -> String {
        [runID, project ?? "", task, path ?? ""].map { "\($0.utf8.count):\($0)" }.joined()
    }

    @MainActor private func load() async {
        guard !Task.isCancelled else { return }
        let identity = Self.identity(runID, project, task, commandemPath)
        if loadedIdentity != identity {
            plan = nil; revision = nil; validatedReadable = false; discardOutcome = nil
            loadedIdentity = identity
        }
        if plan != nil {
            onReadable?(validatedReadable, revision)
            return
        }
        loadFailed = false
        onReadable?(false, nil)
        if runID.isEmpty {
            guard let project else { loadFailed = true; return }
            let r = await CommandemExec.capture(commandemPath: commandemPath,
                ["approve", "--discard", "--json", project], timeout: 10)
            guard !Task.isCancelled, loadedIdentity == identity else { return }
            if r.ok, let data = r.output.data(using: .utf8),
               let preview = try? JSONDecoder().decode(StoredPreview.self, from: data) {
                plan = preview.plan.plan
                revision = preview.plan.revision
                validatedReadable = preview.plan.readable && AgentPhase(rawValue: preview.plan.phase) == .planned
                onReadable?(validatedReadable, revision)
            } else { loadFailed = true }
        } else {
            let r = await CommandemExec.capture(commandemPath: commandemPath,
                ["queue", "--run", runID, "--json"], timeout: 10)
            guard !Task.isCancelled, loadedIdentity == identity else { return }
            if r.ok, let p = Self.decodePlan(r.output) {
                plan = p
                validatedReadable = !p.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                onReadable?(validatedReadable, nil)
            } else { loadFailed = true }
        }
    }

    @MainActor private func discard() async {
        guard let project, let revision, !discarding else { return }
        discarding = true
        defer { discarding = false }
        let result = await CommandemExec.capture(commandemPath: commandemPath,
            ["approve", "--discard", "--yes", "--expect-plan", revision, project])
        if result.ok {
            validatedReadable = false; self.revision = nil
            discardOutcome = "Discarded. Nothing executed; the request and plan are kept."
            onReadable?(false, nil)
            onDiscarded?()
        } else {
            discardOutcome = "Discard refused: " + String(CommandemModel.approveFailureReason(result.combined).prefix(500))
        }
    }
}
