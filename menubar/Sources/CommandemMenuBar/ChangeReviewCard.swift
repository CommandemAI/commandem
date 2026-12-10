import SwiftUI

// The REVIEW-shaped change surface (phase 167; owner decision 2026-08-14:
// build the full card, own-agents-only -- "coderabbit seems like an excessive
// subscription; we want to handle what it can do.. we're already using
// agentic agents"). The second pane's change view now LEADS with review
// framing -- WHAT changed, WHY (the cross-project state only commandem
// holds), RISK, an own-stack AI summary -- and the raw hunk list (DiffDoc)
// is one drill-down away, unchanged.
//
// Render doctrine (the freeze campaign's rules, applied from birth):
//   - Every LIST-shaped piece of model/tool output renders as ONE Text over
//     a composed string (the DiffText/TranscriptDoc precedent) -- intent
//     groups, risk flags, file lists can never become a row-architecture
//     surface.
//   - Sections are Equatable value structs; the card holds plain value
//     @State assigned once per load, no observable reads in hot paths.
//   - Buttons only, no Menus (nothing eager, nothing AppKit-popup-shaped).
//   - RenderWatch.tick names the view in every census and wedge line.
//
// Spend doctrine: the structured summary auto-runs through `review
// --structured` which routes FREE-ONLY (on-device/local) and serves a
// per-change cache -- cloud never spends silently. The "Deep review" button
// is the explicit paid opt-in (labeled as spending, --model auto --execute).

// ChangeCardData is the card's value snapshot, assembled off-main in .task.
struct ChangeCardData: Equatable {
    var branch = ""
    var statSummary = ""      // "5 files changed, 120 insertions(+), ..."
    var statFiles = ""        // per-file stat block (rendered as one Text)
    var whyRun = ""           // latest agent-run receipt line for this project
    var whyMission = ""       // the roadmap mission currently "now"
    var checksLine = ""       // check results summary from the live snapshot
    var guardrails = ""       // receipt-derived: worktree/caps/floor line
    /// Cross-project blast radius: which OTHER registered projects depend on
    /// this one (`deps --json` -> used_by). The fleet-shaped risk signal a
    /// single-repo reviewer structurally cannot have -- a change here is not
    /// local if three other repos consume it.
    var blastRadius = ""

    // blastRadiusLine: which OTHER projects depend on `project`, from the
    // `deps --json` graph. Pure + static so the decode is unit-tested
    // (BlastRadiusTests) rather than only observable through a live shell.
    // "" when nothing depends on it, so a leaf repo's card gains no noise.
    static func blastRadiusLine(json: Any?, project: String) -> String {
        guard let obj = json as? [String: Any],
              let graph = obj["graph"] as? [[String: Any]],
              let mine = graph.first(where: { ($0["name"] as? String) == project }),
              let users = mine["used_by"] as? [String], !users.isEmpty else { return "" }
        let shown = users.prefix(4).joined(separator: ", ")
        let more = users.count > 4 ? " (+\(users.count - 4) more)" : ""
        return "Blast radius: \(users.count) project\(users.count == 1 ? "" : "s") "
            + "depend on this -- \(shown)\(more)"
    }
    var loaded = false
}

// StructuredReviewData mirrors the `structured_review` wire object, decoded
// lossily (additive contract; unknown keys ignored, absent keys default).
struct StructuredReviewData: Equatable {
    var available = false
    var cached = false
    var provider = ""
    var reason = ""
    var groupsText = ""     // pre-composed document text (pure builder below)
    /// The same groups, STRUCTURED. groupsText remains the rendered document
    /// (list-shaped content stays a document, never rows); this carries the
    /// file lists the intent-group LENS needs, since a composed string cannot
    /// be clicked back apart. A handful of groups is exactly the "short and
    /// shallow list" exception to the document rule, so the lens buttons below
    /// are rows without reopening the row-architecture hazard.
    var groups: [Group] = []

    struct Group: Equatable, Identifiable {
        let id = UUID()
        var intent = ""
        var summary = ""
        var files: [String] = []
        static func == (a: Group, b: Group) -> Bool {
            a.intent == b.intent && a.summary == b.summary && a.files == b.files
        }
    }
    var contractsText = ""
    var migrationsText = ""
    var risksText = ""
    var raw = ""
    var loaded = false

    // Pure + unit-tested: fold the wire JSON into the section documents.
    static func from(json: Any?) -> StructuredReviewData {
        var d = StructuredReviewData()
        guard let top = json as? [String: Any],
              let sr = top["structured_review"] as? [String: Any] else { return d }
        d.loaded = true
        d.available = sr["available"] as? Bool ?? false
        d.cached = sr["cached"] as? Bool ?? false
        d.provider = sr["provider"] as? String ?? ""
        d.reason = sr["reason"] as? String ?? ""
        d.raw = sr["raw"] as? String ?? ""
        if let groups = sr["groups"] as? [[String: Any]] {
            var lines: [String] = []
            for g in groups {
                let intent = g["intent"] as? String ?? ""
                guard !intent.isEmpty else { continue }
                lines.append("\u{25B8} " + intent)
                let summary = g["summary"] as? String ?? ""
                if !summary.isEmpty { lines.append("   " + summary) }
                let files = (g["files"] as? [String]) ?? []
                if !files.isEmpty {
                    lines.append("   files: " + files.joined(separator: ", "))
                }
                d.groups.append(Group(intent: intent, summary: summary, files: files))
            }
            d.groupsText = lines.joined(separator: "\n")
        }
        let bullets = { (key: String) -> String in
            ((sr[key] as? [String]) ?? []).map { "\u{2022} " + $0 }.joined(separator: "\n")
        }
        d.contractsText = bullets("contracts")
        d.migrationsText = bullets("migrations")
        d.risksText = bullets("risks")
        return d
    }
}

struct ChangeReviewCard: View {
    @Environment(\.renderContext) private var renderContext
    let project: String
    let workingDir: String
    let model: CommandemModel
    /// Files to lens the raw diff to; EMPTY means the whole diff, so the
    /// plain "Show raw diff" button and a group click are one path.
    let onShowDiff: (_ intent: String, _ files: [String]) -> Void

    @State private var data = ChangeCardData()
    @State private var ai = StructuredReviewData()
    @State private var deepRunning = false
    private let isFixture: Bool

    init(project: String, workingDir: String, model: CommandemModel,
         onShowDiff: @escaping (_ intent: String, _ files: [String]) -> Void,
         fixture: (ChangeCardData, StructuredReviewData)? = nil) {
        self.project = project
        self.workingDir = workingDir
        self.model = model
        self.onShowDiff = onShowDiff
        self.isFixture = fixture != nil
        if let f = fixture {
            _data = State(initialValue: f.0)
            _ai = State(initialValue: f.1)
        }
    }

    var body: some View {
        let _ = RenderWatch.tick("ChangeReviewCard", context: renderContext)
        ScrollView {
            VStack(alignment: .leading, spacing: Space.md) {
                header
                CardSection(title: "What changed",
                            body: data.loaded
                                ? (data.statSummary.isEmpty ? "Working tree clean." : data.statSummary)
                                : "Loading\u{2026}",
                            detail: data.statFiles)
                CardSection(title: "Why",
                            body: [data.whyRun, data.whyMission]
                                .filter { !$0.isEmpty }
                                .joined(separator: "\n"),
                            emptyText: "No linked run or active roadmap mission.")
                CardSection(title: "Risk",
                            body: [data.checksLine, data.guardrails, data.blastRadius]
                                .filter { !$0.isEmpty }
                                .joined(separator: "\n"),
                            emptyText: "No check or guardrail signals.")
                aiSection
                actions
            }
            .padding()
            .frame(maxWidth: .infinity, alignment: .leading)
            // In-content layout-pass beacon: the card is the other new
            // default surface (the Diff tab leads with it); without a site
            // its wedges would read layout=+0/s blind, like the roadmap's.
            .background(LayoutBeaconProbe(sub: .card))
        }
        .task(id: workingDir) { if !isFixture { await load() } }
    }

    private var header: some View {
        HStack(spacing: Space.sm) {
            Image(systemName: "checklist")
                .foregroundStyle(Color.accentColor)
            Text("Change review")
                .font(.headline)
            if !data.branch.isEmpty {
                Text(data.branch)
                    .font(.caption.monospaced())
                    .foregroundStyle(.secondary)
            }
            Spacer()
            Button {
                Task { await load(refreshAI: false) }
            } label: { Image(systemName: "arrow.clockwise") }
                .buttonStyle(.borderless)
                .help("Refresh the card")
                .accessibilityLabel("Refresh change review")
        }
    }

    @ViewBuilder private var aiSection: some View {
        if ai.available {
            let src = ai.provider + (ai.cached ? " \u{00B7} cached" : "")
            CardSection(title: "Intent groups (\(src))", body: ai.groupsText,
                        emptyText: ai.raw.isEmpty ? "No groups returned." : ai.raw)
            // THE LENS. The card already said the change set has N intents;
            // without this, acting on that meant scrolling the whole raw diff
            // matching paths by eye. Only groups that NAME files get a button
            // -- a lens with nothing to filter to would be a dead control.
            let lensable = ai.groups.filter { !$0.files.isEmpty }
            if !lensable.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    Text("Show just one intent")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(.secondary)
                    ForEach(lensable) { g in
                        Button {
                            onShowDiff(g.intent, g.files)
                        } label: {
                            HStack(spacing: 6) {
                                Image(systemName: "line.3.horizontal.decrease.circle")
                                Text(g.intent).lineLimit(1)
                                Text("\(g.files.count) file\(g.files.count == 1 ? "" : "s")")
                                    .font(.caption).foregroundStyle(.secondary)
                            }
                        }
                        .buttonStyle(.borderless)
                        .help("Filter the raw diff to this intent's files")
                    }
                }
                .padding(Space.sm)
                .frame(maxWidth: .infinity, alignment: .leading)
                // Same chrome as CardSection: without it the block sat on bare
                // background between two carded sections and read as belonging
                // to neither (snapshot 41-change-card).
                .themedSurface(.elevated, fallback: .quaternary.opacity(0.4),
                               in: RoundedRectangle(cornerRadius: 8))
            }
            CardSection(title: "Contracts affected", body: ai.contractsText, collapsesWhenEmpty: true)
            CardSection(title: "Migrations / integrations", body: ai.migrationsText, collapsesWhenEmpty: true)
            CardSection(title: "Risk flags", body: ai.risksText, collapsesWhenEmpty: true)
        } else if ai.loaded {
            CardSection(title: "AI summary",
                        body: ai.reason.isEmpty ? "Unavailable." : ai.reason)
        } else {
            CardSection(title: "AI summary", body: "Loading\u{2026}")
        }
    }

    private var actions: some View {
        HStack(spacing: Space.sm) {
            Button("Show raw diff") { onShowDiff("", []) }
                .accessibilityLabel("Show raw diff")
            Button(deepRunning ? "Deep review running\u{2026}" : "Deep review (\(ChatAgentPrefs.label("auto")), spends)") {
                Task { await deepReview() }
            }
            .disabled(deepRunning)
            .help("Routes the structured review to the strongest available model (--model auto --execute). Spends tokens; results cache per change set.")
            Button("Review in chat") {
                let chat = ChatRegistry.shared.chat(for: project)
                chat.pendingDraft = "Review the current uncommitted changes: what's risky, what's incomplete, and what should be split before committing?"
                ChatRegistry.shared.viewState(for: project).tab = .chat
            }
            .help("Hands the review to this project's chat as an editable draft.")
            Button(ReviewAction.buttonTitle) { ReviewAction.open(project: project) }
                .help(ReviewAction.help)
            Spacer()
        }
        .buttonStyle(.bordered)
        .controlSize(.small)
    }

    // load assembles the card off-main; every @State assign happens once,
    // on change, at the end (the poll-loop doctrine, one-shot form).
    private func load(refreshAI: Bool = false) async {
        var d = ChangeCardData()
        // WHAT: branch + diffstat, plain git reads.
        if let b = await CommandemExec.captureRaw(
            binary: "/usr/bin/git", args: ["-C", workingDir, "branch", "--show-current"],
            cwd: nil, stdin: nil).okOutput {
            d.branch = b.trimmingCharacters(in: .whitespacesAndNewlines)
        }
        if let stat = await CommandemExec.captureRaw(
            binary: "/usr/bin/git", args: ["-C", workingDir, "diff", "--stat", "HEAD"],
            cwd: nil, stdin: nil).okOutput {
            let lines = stat.split(separator: "\n").map(String.init)
            d.statSummary = lines.last?.trimmingCharacters(in: .whitespaces) ?? ""
            // Bounded per-file block (the read cap is not a render cap):
            d.statFiles = lines.dropLast().prefix(40).joined(separator: "\n")
        }
        // RISK: check results from the live snapshot value (no re-derivation).
        if let p = model.projects.first(where: { $0.name == project }) {
            if let results = p.checkResults, !results.isEmpty {
                let bad = results.filter { $0.ok != true }
                d.checksLine = bad.isEmpty
                    ? "Checks passing (\(results.count))."
                    : "FAILING: " + bad.compactMap(\.name).joined(separator: ", ")
            }
        }
        // WHY + guardrails: the newest agent-run receipt for this project.
        let receipts = await CommandemExec.capture(
            commandemPath: model.commandemPath, ["queue", "--receipts", "--json"])
        if receipts.ok, let obj = try? JSONSerialization.jsonObject(
            with: Data(receipts.output.utf8)) as? [String: Any] {
            let list = (obj["receipts"] as? [[String: Any]]) ?? []
            if let r = list.last(where: { ($0["project"] as? String) == project }) {
                let goal = (r["goal"] as? String) ?? (r["task"] as? String) ?? ""
                let reason = (r["reason"] as? String) ?? ""
                if !goal.isEmpty {
                    d.whyRun = "Agent run: \(String(goal.prefix(140)))"
                        + (reason.isEmpty ? "" : " (\(reason))")
                }
                var g: [String] = []
                if let wb = r["worktree_branch"] as? String, !wb.isEmpty {
                    g.append("worktree-isolated (\(wb))")
                }
                if let turns = r["turns"] { g.append("turns \(turns)") }
                if let cost = r["cost_usd"] as? Double {
                    g.append(String(format: "cost $%.2f", cost))
                }
                // Research-derived risk flags (additive receipt fields; absent
                // on older receipts and decode to nothing). VACUOUS VERIFY: the
                // gate passed on a changeless branch, so "verified" is not
                // evidence of the deliverable. GOAL RISK: the run's goal was
                // permissive/unbounded, the eliciting framings our own
                // measurements convicted -- the reviewer should read the diff
                // knowing what kind of prompt produced it.
                if (r["vacuous_verify"] as? Bool) == true {
                    g.append("\u{26A0} VACUOUS VERIFY: gate passed with no changes")
                }
                if let gr = r["goal_risk"] as? String, !gr.isEmpty {
                    g.append("\u{26A0} goal was \(gr) (eliciting framing)")
                }
                if !g.isEmpty { d.guardrails = "Run guardrails: " + g.joined(separator: " \u{00B7} ") }
            }
        }
        // RISK: cross-project blast radius. Reuses the existing `deps` graph
        // (no new data source); silent when nothing depends on this project,
        // so a leaf repo's card gains no noise.
        let dp = await CommandemExec.capture(
            commandemPath: model.commandemPath, ["deps", "--json"])
        if dp.ok {
            d.blastRadius = ChangeCardData.blastRadiusLine(
                json: try? JSONSerialization.jsonObject(with: Data(dp.output.utf8)),
                project: project)
        }

        // WHY: the roadmap Mission currently in flight.
        let rm = await CommandemExec.capture(
            commandemPath: model.commandemPath, ["roadmap", project, "--json"])
        if rm.ok, let obj = try? JSONSerialization.jsonObject(
            with: Data(rm.output.utf8)) as? [String: Any] {
            let missions = (obj["missions"] as? [[String: Any]])
                ?? (obj["phases"] as? [[String: Any]]) ?? []
            if let now = missions.first(where: { ($0["status"] as? String) == "now" }),
               let title = now["title"] as? String {
                d.whyMission = "Roadmap now: \(String(title.prefix(140)))"
            }
        }
        d.loaded = true
        if d != data { data = d }

        // AI: the free-only structured summary (cached server-side per change).
        var aiArgs = ["review", project, "--structured", "--json"]
        if refreshAI { aiArgs.append("--refresh") }
        let sr = await CommandemExec.capture(commandemPath: model.commandemPath, aiArgs)
        var parsed = StructuredReviewData.from(
            json: try? JSONSerialization.jsonObject(with: Data(sr.output.utf8)))
        parsed.loaded = true
        if parsed != ai { ai = parsed }
    }

    // deepReview is the explicit paid opt-in: strongest available model,
    // bypassing the cache so the free-tier entry can't shadow it.
    private func deepReview() async {
        deepRunning = true
        defer { deepRunning = false }
        let sr = await CommandemExec.capture(
            commandemPath: model.commandemPath,
            ["review", project, "--structured", "--json",
             "--model", "auto", "--execute", "--refresh"])
        var parsed = StructuredReviewData.from(
            json: try? JSONSerialization.jsonObject(with: Data(sr.output.utf8)))
        parsed.loaded = true
        if parsed != ai { ai = parsed }
    }
}

// CardSection: one titled block whose body is ONE Text over a composed
// string -- list-shaped content stays a document, never rows. Equatable so
// SwiftUI can skip unchanged sections wholesale.
struct CardSection: View, Equatable {
    let title: String
    let body_: String
    let detail: String
    let emptyText: String
    let collapsesWhenEmpty: Bool

    init(title: String, body: String, detail: String = "",
         emptyText: String = "", collapsesWhenEmpty: Bool = false) {
        self.title = title
        self.body_ = body
        self.detail = detail
        self.emptyText = emptyText
        self.collapsesWhenEmpty = collapsesWhenEmpty
    }

    static func == (a: CardSection, b: CardSection) -> Bool {
        a.title == b.title && a.body_ == b.body_ && a.detail == b.detail
            && a.emptyText == b.emptyText && a.collapsesWhenEmpty == b.collapsesWhenEmpty
    }

    var body: some View {
        if body_.isEmpty && collapsesWhenEmpty {
            EmptyView()
        } else {
            VStack(alignment: .leading, spacing: 4) {
                Text(title)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.secondary)
                Text(body_.isEmpty ? emptyText : body_)
                    .font(.callout)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                if !detail.isEmpty {
                    Text(detail)
                        .font(.caption.monospaced())
                        .foregroundStyle(.secondary)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
            .padding(Space.sm)
            .themedSurface(.elevated, fallback: .quaternary.opacity(0.4),
                           in: RoundedRectangle(cornerRadius: 8))
        }
    }
}

private extension CommandemExec.Result {
    var okOutput: String? { ok ? output : nil }
}
