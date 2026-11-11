import Foundation
import Observation

// The LAUNCH CARD's data layer (work-loop unit 10, DESIGN.md section C).
//
// The Go verb `commandem launch <project> --mission <id> --json` owns every
// fact on the card; this file only decodes it, words it, and builds the argv
// the app hands back. Nothing here predicts an outcome, a file set or a cost:
// the contract has no such field, and the card must not invent one.
//
// Decoding is TOLERANT by design (the app and the binary ship separately): an
// unknown enum value decodes to `.unknown(raw)` and renders as "unknown", an
// absent optional stays absent, and one malformed element drops that element,
// never the card. Unknown stays unknown: nothing absent is ever rendered as a
// pass.

private extension KeyedDecodingContainer {
    /// A field that is absent OR of the wrong type reads as nil, never throws.
    func opt<T: Decodable>(_ type: T.Type, _ key: Key) -> T? {
        ((try? decodeIfPresent(type, forKey: key)) ?? nil)
    }
}

/// Decodes an array one element at a time so a single bad element is dropped.
private struct LossyList<T: Decodable>: Decodable {
    var items: [T]
    init(from decoder: Decoder) throws {
        var c = try decoder.unkeyedContainer()
        var out: [T] = []
        while !c.isAtEnd {
            if let v = try? c.decode(T.self) { out.append(v) } else { _ = try? c.decode(Discard.self) }
        }
        items = out
    }
    private struct Discard: Decodable {}
}

// MARK: - Wire vocabulary (tolerant)

/// yes / no / unknown, the contract's tri-state spelling.
enum LaunchTri: Equatable {
    case yes, no, unknown
    init(wire: String?) {
        switch wire {
        case "yes": self = .yes
        case "no": self = .no
        default: self = .unknown
        }
    }
}

/// `limits[].enforced_by`. An unrecognised value is kept verbatim.
enum LaunchEnforcement: Equatable {
    case kernelSandbox, agentSandbox, denyList, runCap, none
    case unknown(String)

    init(wire: String?) {
        guard let wire else { self = .unknown(""); return }
        // Unwrap first: switching over the Optional would bind a vocab case
        // named `none` to Optional.none and never match the wire value "none".
        guard let v = LaunchEnforcedByVocab(rawValue: wire) else { self = .unknown(wire); return }
        switch v {
        case .kernelSandbox: self = .kernelSandbox
        case .agentSandbox: self = .agentSandbox
        case .denyList: self = .denyList
        case .runCap: self = .runCap
        case .none: self = LaunchEnforcement.none
        case .unknown: self = .unknown("")
        }
    }

    /// Plain words for how the limit is enforced. "Not enforced" and
    /// "unknown" are deliberately different statements.
    var plain: String {
        switch self {
        case .kernelSandbox: return "kernel sandbox"
        case .agentSandbox: return "agent's own sandbox"
        case .denyList: return "deny list, best-effort"
        case .runCap: return "run cap"
        case .none: return "not enforced"
        case .unknown: return "unknown"
        }
    }

    /// True only for a mechanism that is not a promise. `none`/`unknown`/a
    /// best-effort list never read as a hard boundary.
    var isHardBoundary: Bool {
        switch self {
        case .kernelSandbox, .runCap: return true
        default: return false
        }
    }
}

enum LaunchDoneState: Equatable {
    case gate, noGate
    case unknown(String)
    init(wire: String?) {
        guard let wire else { self = .unknown(""); return }
        guard let v = LaunchDoneStateVocab(rawValue: wire) else { self = .unknown(wire); return }
        switch v {
        case .gate: self = .gate
        case .noGate: self = .noGate
        }
    }
}

enum LaunchHistoryState: Equatable {
    case known, none
    case unknown(String)
    init(wire: String?) {
        guard let wire else { self = .unknown(""); return }
        guard let v = LaunchHistoryStateVocab(rawValue: wire) else { self = .unknown(wire); return }
        switch v {
        case .known: self = .known
        case .none: self = LaunchHistoryState.none
        case .unknown: self = .unknown("unknown")
        }
    }
}

// MARK: - The preview

struct MissionLaunchPreview: Equatable, Decodable {
    struct Task: Equatable {
        var title: String
        var status: String
    }
    struct Goal: Equatable {
        var title = ""
        var note = ""
        var tasks: [Task] = []
        var tasksOmitted = 0
    }
    struct DoneMeans: Equatable {
        var state: LaunchDoneState = .unknown("")
        var gate = ""
        var reviewed: LaunchTri = .unknown
        var preflighted: LaunchTri = .unknown
        var plain = ""
    }
    struct Limit: Equatable {
        var name: String
        var value: String
        var enforcement: LaunchEnforcement
        var note: String
    }
    struct Who: Equatable {
        var agent = ""
        var model = ""
        var effort = ""
        var account = ""
        var source = ""
        var fallbackAgents: [String] = []
        /// Every failover link in order (agent:, account:, model:). An account
        /// link changes who is billed, a model link changes the model.
        var failoverLinks: [String] = []
    }
    struct Policy: Equatable {
        var lifted: [String] = []
        var added: [String] = []
        var refusedLifts: [String] = []
        var floorMode = ""
        var isEmpty: Bool { lifted.isEmpty && added.isEmpty && refusedLifts.isEmpty && floorMode.isEmpty }
    }
    struct History: Equatable {
        var state: LaunchHistoryState = .unknown("")
        var runs = 0
        var passed = 0
        var failed = 0
        var unchecked = 0
        var scope = ""
        var costRange: [Double] = []
        var costReportedRuns = 0
        /// Codex list-price estimate range (Go est_cost_range_usd); display only.
        var estCostRange: [Double] = []
        var estCostRuns = 0
        var label = ""
    }

    var schemaVersion: Int?
    var revision: String?
    var project = ""
    var missionRef = ""
    var via = ""
    var goal = Goal()
    var doneMeans = DoneMeans()
    var limits: [Limit] = []
    var who = Who()
    var policy = Policy()
    /// Whether the done_means / who objects were present and decodable.
    var hasDoneMeans = false
    /// nil = an older binary that does not say. Only an explicit false blocks.
    var launchable: Bool?
    var blockedReason = ""
    var history = History()
    var notes: [String] = []
    var argv: [String] = []

    private enum Top: String, CodingKey { case launch }
    private enum K: String, CodingKey {
        case schemaVersion = "schema_version", revision, project
        case missionRef = "mission_ref", via, goal
        case doneMeans = "done_means", limits, who, history, argv, policy, launchable, notes
        case blockedReason = "blocked_reason"
    }

    init() {}

    /// Accepts `{"launch": {...}}` (the contract) and, tolerantly, the bare object.
    init(from decoder: Decoder) throws {
        let top = try decoder.container(keyedBy: Top.self)
        let inner: Decoder
        if top.contains(.launch) { inner = try top.superDecoder(forKey: .launch) } else { inner = decoder }
        let c = try inner.container(keyedBy: K.self)
        schemaVersion = c.opt(Int.self, .schemaVersion)
        revision = c.opt(String.self, .revision)
        project = c.opt(String.self, .project) ?? ""
        missionRef = c.opt(String.self, .missionRef) ?? ""
        via = c.opt(String.self, .via) ?? ""
        argv = c.opt([String].self, .argv) ?? []
        notes = (c.opt([String].self, .notes) ?? []).filter { !$0.isEmpty }
        launchable = c.opt(Bool.self, .launchable)
        blockedReason = c.opt(String.self, .blockedReason) ?? ""
        if let p = c.opt(PolicyDTO.self, .policy) {
            policy = Policy(lifted: p.lifted ?? [], added: p.added ?? [],
                            refusedLifts: p.refused_lifts ?? [], floorMode: p.floor_mode ?? "")
        }
        if let g = c.opt(GoalDTO.self, .goal) {
            goal = Goal(title: g.title ?? "", note: g.note ?? "",
                        tasks: (g.tasks?.items ?? []).map { Task(title: $0.title ?? "", status: $0.status ?? "") },
                        tasksOmitted: g.tasks_omitted ?? 0)
        }
        if let d = c.opt(DoneDTO.self, .doneMeans) {
            hasDoneMeans = true
            doneMeans = DoneMeans(state: LaunchDoneState(wire: d.state), gate: d.gate ?? "",
                                  reviewed: LaunchTri(wire: d.reviewed),
                                  preflighted: LaunchTri(wire: d.preflighted), plain: d.plain ?? "")
        }
        if let l = c.opt(LossyList<LimitDTO>.self, .limits) {
            limits = l.items.map {
                Limit(name: $0.name ?? "", value: $0.value ?? "",
                      enforcement: LaunchEnforcement(wire: $0.enforced_by), note: $0.note ?? "")
            }
        }
        if let w = c.opt(WhoDTO.self, .who) {
            who = Who(agent: w.agent ?? "", model: w.model ?? "", effort: w.effort ?? "",
                      account: w.account ?? "", source: w.source ?? "",
                      fallbackAgents: w.fallback_agents ?? [],
                      failoverLinks: w.failover_links ?? [])
        }
        if let h = c.opt(HistoryDTO.self, .history) {
            history = History(state: LaunchHistoryState(wire: h.state), runs: h.runs ?? 0,
                              passed: h.passed ?? 0, failed: h.failed ?? 0,
                              unchecked: h.unchecked ?? 0, scope: h.scope ?? "",
                              costRange: h.cost_range_usd ?? [],
                              costReportedRuns: h.cost_reported_runs ?? 0,
                              estCostRange: h.est_cost_range_usd ?? [], estCostRuns: h.est_cost_runs ?? 0,
                              label: h.label ?? "")
        }
    }

    private struct GoalDTO: Decodable {
        var title: String?; var note: String?; var tasks: LossyList<TaskDTO>?
        var tasks_omitted: Int?
        enum CodingKeys: String, CodingKey { case title, note, tasks, tasks_omitted }
        init(from d: Decoder) throws {
            let c = try d.container(keyedBy: CodingKeys.self)
            title = c.opt(String.self, .title); note = c.opt(String.self, .note)
            tasks = c.opt(LossyList<TaskDTO>.self, .tasks)
            tasks_omitted = c.opt(Int.self, .tasks_omitted)
        }
    }
    private struct TaskDTO: Decodable {
        var title: String?; var status: String?
        enum CodingKeys: String, CodingKey { case title, status }
        init(from d: Decoder) throws {
            let c = try d.container(keyedBy: CodingKeys.self)
            title = c.opt(String.self, .title); status = c.opt(String.self, .status)
        }
    }
    private struct DoneDTO: Decodable {
        var state: String?; var gate: String?; var reviewed: String?
        var preflighted: String?; var plain: String?
        enum CodingKeys: String, CodingKey { case state, gate, reviewed, preflighted, plain }
        init(from d: Decoder) throws {
            let c = try d.container(keyedBy: CodingKeys.self)
            state = c.opt(String.self, .state); gate = c.opt(String.self, .gate)
            reviewed = c.opt(String.self, .reviewed); preflighted = c.opt(String.self, .preflighted)
            plain = c.opt(String.self, .plain)
        }
    }
    private struct LimitDTO: Decodable {
        var name: String?; var value: String?; var enforced_by: String?; var note: String?
        enum CodingKeys: String, CodingKey { case name, value, enforced_by, note }
        init(from d: Decoder) throws {
            let c = try d.container(keyedBy: CodingKeys.self)
            name = c.opt(String.self, .name); enforced_by = c.opt(String.self, .enforced_by)
            note = c.opt(String.self, .note)
            // The value may arrive as a number or a string; show whichever it is.
            if let s = c.opt(String.self, .value) { value = s }
            else if let n = c.opt(Double.self, .value) {
                value = n == n.rounded() ? String(Int(n)) : String(n)
            }
        }
    }
    private struct WhoDTO: Decodable {
        var agent: String?; var model: String?; var effort: String?
        var account: String?; var source: String?; var fallback_agents: [String]?
        var failover_links: [String]?
        enum CodingKeys: String, CodingKey { case agent, model, effort, account, source, fallback_agents, failover_links }
        init(from d: Decoder) throws {
            let c = try d.container(keyedBy: CodingKeys.self)
            agent = c.opt(String.self, .agent); model = c.opt(String.self, .model)
            effort = c.opt(String.self, .effort); account = c.opt(String.self, .account)
            source = c.opt(String.self, .source)
            fallback_agents = c.opt([String].self, .fallback_agents)
            failover_links = c.opt([String].self, .failover_links)
        }
    }
    private struct PolicyDTO: Decodable {
        var lifted: [String]?; var added: [String]?; var refused_lifts: [String]?; var floor_mode: String?
        enum CodingKeys: String, CodingKey { case lifted, added, refused_lifts, floor_mode }
        init(from d: Decoder) throws {
            let c = try d.container(keyedBy: CodingKeys.self)
            lifted = c.opt([String].self, .lifted); added = c.opt([String].self, .added)
            refused_lifts = c.opt([String].self, .refused_lifts); floor_mode = c.opt(String.self, .floor_mode)
        }
    }
    private struct HistoryDTO: Decodable {
        var state: String?; var runs: Int?; var passed: Int?; var failed: Int?
        var cost_range_usd: [Double]?; var label: String?
        var unchecked: Int?; var scope: String?; var cost_reported_runs: Int?
        var est_cost_range_usd: [Double]?; var est_cost_runs: Int?
        enum CodingKeys: String, CodingKey { case state, runs, passed, failed, cost_range_usd, label, unchecked, scope, cost_reported_runs, est_cost_range_usd, est_cost_runs }
        init(from d: Decoder) throws {
            let c = try d.container(keyedBy: CodingKeys.self)
            state = c.opt(String.self, .state); runs = c.opt(Int.self, .runs)
            passed = c.opt(Int.self, .passed); failed = c.opt(Int.self, .failed)
            unchecked = c.opt(Int.self, .unchecked); scope = c.opt(String.self, .scope)
            cost_reported_runs = c.opt(Int.self, .cost_reported_runs)
            est_cost_range_usd = c.opt([Double].self, .est_cost_range_usd); est_cost_runs = c.opt(Int.self, .est_cost_runs)
            cost_range_usd = c.opt([Double].self, .cost_range_usd); label = c.opt(String.self, .label)
        }
    }

    /// Why this card must not offer Launch, or nil. FAIL CLOSED: a binary that
    /// does not say whether a launch is allowed, or sends a card missing the
    /// facts a person judges it by, predates truthful limits.
    static let understoodSchema = 1
    var launchBlock: String? {
        if schemaVersion != Self.understoodSchema {
            return "This card understands launch contract version \(Self.understoodSchema); this commandem sent \(schemaVersion.map(String.init) ?? "none"). Update the app or commandem."
        }
        if (revision ?? "").isEmpty { return "The preview carries no revision, so it cannot be launched." }
        if launchable == nil { return "This commandem build doesn't report whether a launch is allowed, so the card won't offer one." }
        if launchable == false { return MissionLaunchText.blocked(self) }
        if via != "enqueue" { return "This card only queues work (via enqueue); this preview is for \(via.isEmpty ? "an unnamed route" : via)." }
        if limits.isEmpty { return "The preview lists no limits, so what this run is bound by is unknown." }
        if !hasDoneMeans { return "The preview does not say what done means, so it won't be launched." }
        if case .unknown = doneMeans.state { return "The preview's done-means state is not one this card knows, so it won't be launched." }
        return nil
    }

    static func decode(_ text: String) -> MissionLaunchPreview? {
        guard let data = text.data(using: .utf8) else { return nil }
        return try? JSONDecoder().decode(MissionLaunchPreview.self, from: data)
    }
}

// MARK: - What the person can change

/// Only WHO is editable and pre-filled (DESIGN.md: pre-filling more is the
/// automation-bias pattern). Blank means "let the CLI resolve it".
///
/// The one cap editable here is the per-run budget: `launch --via enqueue`
/// carries it (--max-budget-usd, claude only). It is NOT pre-filled: with no
/// flag the card shows the invocation backstop, and filling a number would
/// silently change which cap is in force. --max-turns is autopilot-only and
/// refused with enqueue, so it is not offered and never sent.
struct MissionLaunchInputs: Equatable {
    var agent = ""
    var model = ""
    var effort = ""
    var account = ""
    /// Per-run cost cap in USD. Blank = no cap flag (the preview then shows the
    /// invocation backstop instead). Claude only; commandem refuses a larger
    /// value than its backstop and any agent whose cost is not tracked.
    var maxBudgetUSD = ""

    /// Problems that stop a preview being requested at all.
    var validationError: String? {
        let b = maxBudgetUSD.trimmingCharacters(in: .whitespaces)
        if !b.isEmpty, !((Double(b) ?? 0) > 0) { return "Max budget must be a number above 0." }
        return nil
    }

    /// The active Loadout translated into flags the way the dispatch review
    /// does (`DispatchRoute.resolved`), so the card and the app agree.
    static func from(loadout: WorkMode) -> MissionLaunchInputs {
        let r = CommandemGate.DispatchRoute.resolved(from: loadout)
        return MissionLaunchInputs(agent: r.agent, model: r.model, effort: r.effort, account: r.account)
    }
}

enum MissionLaunchArgs {
    /// `--flag=value` spelling, so a value that begins with "-" can never be
    /// read as a flag of its own.
    private static func flags(_ i: MissionLaunchInputs) -> [String] {
        var out: [String] = []
        func add(_ name: String, _ v: String) {
            let t = v.trimmingCharacters(in: .whitespacesAndNewlines)
            if !t.isEmpty { out.append("--\(name)=\(t)") }
        }
        add("agent", i.agent); add("model", i.model); add("effort", i.effort)
        add("account", i.account); add("max-budget-usd", i.maxBudgetUSD)
        return out
    }

    static func preview(project: String, mission: String, inputs: MissionLaunchInputs) -> [String] {
        ["launch", project, "--mission", mission] + flags(inputs) + ["--json"]
    }

    /// The same flags as the preview that was shown, plus the revision of
    /// that preview. Never built without a revision.
    static func execute(project: String, mission: String, inputs: MissionLaunchInputs,
                        revision: String) -> [String] {
        ["launch", project, "--mission", mission] + flags(inputs)
            + ["--execute", "--revision", revision]
    }
}

// MARK: - Wording

enum MissionLaunchText {
    /// Fallback only, used when commandem's own `plain` text is empty. It says
    /// nothing about how the run ends: that is not the card's to claim.
    static let noGateFallback = "No gate is attached to this Mission: nothing will check this."

    /// The button never reads plain "Launch" unless a reviewed, preflighted
    /// gate stands behind it.
    static func buttonTitle(_ p: MissionLaunchPreview) -> String {
        switch p.doneMeans.state {
        case .noGate: return "Launch without a gate"
        case .unknown: return "Launch (gate unknown)"
        case .gate:
            if p.doneMeans.reviewed == .yes && p.doneMeans.preflighted == .yes { return "Launch" }
            return "Launch (gate not preflighted)"
        }
    }

    /// The Done means line(s). An absent gate is said to be absent.
    static func doneMeans(_ d: MissionLaunchPreview.DoneMeans) -> [String] {
        switch d.state {
        case .noGate:
            // commandem's own words first; the fallback guarantees the
            // statement even from a build that sends an empty `plain`.
            let said = d.plain.trimmingCharacters(in: .whitespacesAndNewlines)
            return [said.lowercased().contains("nothing will check") ? said : (said.isEmpty ? noGateFallback : said + " " + noGateFallback)]
        case .unknown:
            return ["Whether a gate checks this is unknown. Treat it as unchecked."]
        case .gate:
            var lines = ["Gate: \(d.gate.isEmpty ? "(unnamed)" : d.gate)"]
            func phrase(_ t: LaunchTri, _ yes: String, _ no: String, _ unk: String) -> String {
                t == .yes ? yes : (t == .no ? no : unk)
            }
            lines.append(phrase(d.reviewed, "Reviewed", "Not reviewed", "Review state unknown")
                         + ", " + phrase(d.preflighted, "preflighted", "not preflighted", "preflight state unknown"))
            if !d.plain.isEmpty { lines.append(d.plain) }
            return lines
        }
    }

    enum LaunchOutcome: Equatable { case queued, notStarted, unknown }

    /// What a finished `launch --execute` tells us about whether a run was
    /// queued. Only a timeout, a kill or an unrecognised exit stays unknown:
    /// commandem's own refusals say "Nothing was started.", a spawn failure
    /// never ran anything, and exit 1/2 are the verb's refusal and usage codes.
    static func outcome(_ r: CommandemExec.Result) -> LaunchOutcome {
        if r.ok { return .queued }
        if (r.stderr + "\n" + r.output).contains("Nothing was started") { return .notStarted }
        if r.output.hasPrefix("spawn failed:") || r.output == "commandem path not resolved yet." { return .notStarted }
        if r.exitCode == -1 { return .unknown }   // capture timeout or kill
        if r.exitCode == 1 || r.exitCode == 2 { return .notStarted }
        return .unknown
    }

    /// By the button. What `enqueue` does: it stages a run and executes nothing;
    /// the runner plans it read-only and a person approves it. An auto-execute
    /// runner is the one thing that skips that approval, so it is named.
    static let queueStatement = "Queues a plan-only run. Nothing executes until you approve it, unless an auto-execute runner is on."

    /// Said under every limit enforced by a run cap. Never a promise.
    static let runCapCaveat = "A run cap can overshoot by up to one turn, and it does not apply when a turn's cost is unknown."

    /// Why commandem says this cannot be launched, in its own words.
    static func blocked(_ p: MissionLaunchPreview) -> String {
        let r = p.blockedReason.trimmingCharacters(in: .whitespacesAndNewlines)
        return r.isEmpty ? "commandem says this cannot be launched, and did not say why."
                         : "Cannot launch: \(r)"
    }

    /// Past runs only. Worded as history; never as a forecast.
    static func history(_ h: MissionLaunchPreview.History) -> String {
        switch h.state {
        case .none: return "No past runs recorded for this Mission."
        case .unknown: return "History unknown."
        case .known:
            var s = "\(h.runs) past run\(h.runs == 1 ? "" : "s")"
            if !h.scope.isEmpty { s += " (\(h.scope))" }
            s += ": \(h.passed) passed, \(h.failed) failed"
            if h.unchecked > 0 { s += ", \(h.unchecked) ended without a verifying result" }
            if h.costRange.count == 2 {
                s += String(format: ". Recorded cost $%.2f to $%.2f", h.costRange[0], h.costRange[1])
                s += " (reported by \(h.costReportedRuns) of \(h.runs))"
            } else if h.estCostRange.count == 2 {
                s += String(format: ". Cost was not reported; about $%.2f to $%.2f at list price (estimate, %d run%@)",
                            h.estCostRange[0], h.estCostRange[1], h.estCostRuns, h.estCostRuns == 1 ? "" : "s")
            } else {
                s += ". Cost was not reported."
            }
            return s
        }
    }

    static let historyLabelFallback = "past runs, not a prediction"

    /// Which of the card's rows a limit belongs to. Unknown names are not
    /// dropped: they get their own group.
    enum Group: Int, CaseIterable {
        case canTouch, cannot, stopsAt, other
        var title: String {
            switch self {
            case .canTouch: return "Can touch"
            // Not "Cannot": a deny list or an unknown mechanism promises less than
            // that word does. The pill on each row carries the strength.
            case .cannot: return "Limits"
            case .stopsAt: return "Stops at"
            case .other: return "Other limits"
            }
        }
    }

    static func group(for name: String) -> Group {
        switch name {
        case "writes": return .canTouch
        case "egress", "commands": return .cannot
        case "turns", "budget": return .stopsAt
        default: return .other
        }
    }

    static func displayName(_ name: String) -> String {
        switch name {
        case "writes": return "Writes"
        case "egress": return "Network"
        case "commands": return "Commands"
        case "turns": return "Turns"
        case "budget": return "Budget"
        default: return name.isEmpty ? "(unnamed)" : name
        }
    }

    static func limits(_ p: MissionLaunchPreview, in group: Group) -> [MissionLaunchPreview.Limit] {
        p.limits.filter { self.group(for: $0.name) == group }
    }

    /// Plain words for a person looking at who will run this.
    static func whoLine(_ w: MissionLaunchPreview.Who) -> String {
        func v(_ s: String, _ empty: String) -> String { s.isEmpty ? empty : s }
        return "\(v(w.agent, "agent not named")) / \(v(w.model, "default model")) · "
            + "\(v(w.effort, "default effort")) · \(v(w.account, "default account"))"
    }

    /// Failover links, with the two that change spend or model called out.
    static func failoverLines(_ w: MissionLaunchPreview.Who) -> [String] {
        w.failoverLinks.map { link in
            if link.hasPrefix("account:") { return "Failover \(link) (a different account is billed)" }
            if link.hasPrefix("model:") { return "Failover \(link) (a different model, which can change spend)" }
            return "Failover \(link)"
        }
    }

    /// Policy that bears on this run, only the parts that say something.
    static func policyLines(_ p: MissionLaunchPreview.Policy) -> [String] {
        var out: [String] = []
        if !p.lifted.isEmpty { out.append("Policy permits (lifted from the default floor): " + p.lifted.joined(separator: ", ")) }
        if !p.added.isEmpty { out.append("Policy also denies: " + p.added.joined(separator: ", ")) }
        if !p.refusedLifts.isEmpty { out.append("Policy lifts that were refused: " + p.refusedLifts.joined(separator: ", ")) }
        if !p.floorMode.isEmpty { out.append("Floor mode: " + p.floorMode) }
        return out
    }

    /// Caps used to keep one pathological field from dominating the card.
    static let noteCap = 600
    /// Per-limit notes are the point of the card, so they get room: the real
    /// capped sample's budget note is ~550 characters.
    static let limitNoteCap = 1200
    static let taskCap = 12
    static func capped(_ s: String, _ cap: Int) -> String {
        s.count > cap ? String(s.prefix(cap)) + "\u{2026}" : s
    }
}

// MARK: - What changed between two previews

enum MissionLaunchDiff {
    /// Plain statements of what differs, for the "the revision changed" notice.
    /// Revision and argv are bookkeeping; the facts a person judges are listed.
    static func changes(from old: MissionLaunchPreview, to new: MissionLaunchPreview) -> [String] {
        var out: [String] = []
        if old.goal.title != new.goal.title { out.append("The goal title changed.") }
        if old.goal.note != new.goal.note { out.append("The goal note changed.") }
        if old.goal.tasks != new.goal.tasks { out.append("The task list changed.") }
        if old.doneMeans != new.doneMeans {
            let was = MissionLaunchText.doneMeans(old.doneMeans).joined(separator: " ")
            let now = MissionLaunchText.doneMeans(new.doneMeans).joined(separator: " ")
            out.append("Done means changed. Before: \(was) Now: \(now)")
        }
        for l in new.limits {
            guard let before = old.limits.first(where: { $0.name == l.name }) else {
                out.append("\(MissionLaunchText.displayName(l.name)) limit is new."); continue
            }
            if before != l {
                out.append("\(MissionLaunchText.displayName(l.name)) changed: \(before.value) (\(before.enforcement.plain)) is now \(l.value) (\(l.enforcement.plain)).")
            }
        }
        for l in old.limits where !new.limits.contains(where: { $0.name == l.name }) {
            out.append("\(MissionLaunchText.displayName(l.name)) limit is no longer listed.")
        }
        if old.who.failoverLinks != new.who.failoverLinks { out.append("Failover links changed: \(new.who.failoverLinks.joined(separator: ", ")).") }
        if old.who != new.who { out.append("Who changed: \(MissionLaunchText.whoLine(old.who)) is now \(MissionLaunchText.whoLine(new.who)).") }
        if old.launchable != new.launchable { out.append(new.launchable == false ? "This launch is now blocked." : "This launch is no longer blocked.") }
        if old.notes != new.notes { out.append("The notes changed.") }
        if old.policy != new.policy { out.append("Policy changed.") }
        if out.isEmpty, old.revision != new.revision {
            out.append("The revision changed, but none of the listed facts differ. Something outside the card changed.")
        }
        return out
    }
}

// MARK: - Model

/// Holds the sheet's state. Every read of the CLI runs off the main actor
/// (CommandemExec.capture), and a stale response is dropped by generation.
@MainActor
@Observable
final class MissionLaunchModel {
    struct Notice: Equatable {
        var headline: String
        var detail: String
        var changes: [String]
    }

    /// One command run: argv and a timeout in. Injected so the failure paths
    /// (stale revision, refusal, timeout) are testable without a binary.
    typealias Exec = (_ args: [String], _ timeout: TimeInterval) async -> CommandemExec.Result

    let project: String
    let missionID: String?
    let commandemPath: String?
    /// False in snapshot/probe use: the card is rendered from a given state.
    private let fetchEnabled: Bool
    private let exec: Exec
    /// The Loadout is read once, off the render path, when the sheet opens.
    private var loadoutResolved: Bool

    var inputs: MissionLaunchInputs
    private(set) var loadoutName: String?
    private(set) var preview: MissionLaunchPreview?
    /// The inputs the CURRENT preview was fetched with. A Launch is only
    /// offered while this equals `inputs`.
    private(set) var previewInputs: MissionLaunchInputs?
    private(set) var loading = false
    private(set) var fetchError: String?
    private(set) var notice: Notice?
    private(set) var launching = false
    private(set) var launchedOutput: String?
    /// Set when a launch may or may not have been queued. Launch stays off
    /// until the person says they checked the queue.
    private(set) var outcomeUnknown = false

    private var generation = 0

    init(project: String, missionID: String?, commandemPath: String?,
         loadout: WorkMode? = nil, fetchEnabled: Bool = true, exec: Exec? = nil) {
        self.project = project
        self.missionID = missionID
        self.commandemPath = commandemPath
        self.fetchEnabled = fetchEnabled
        self.exec = exec ?? { args, timeout in
            await CommandemExec.capture(commandemPath: commandemPath, args, timeout: timeout)
        }
        self.inputs = loadout.map(MissionLaunchInputs.from(loadout:)) ?? MissionLaunchInputs()
        self.loadoutName = loadout?.name
        // A given Loadout (or a test's injected exec) means there is nothing to read.
        self.loadoutResolved = loadout != nil || exec != nil
    }

    /// Snapshot/probe seam: a card in a fixed state, nothing fetched.
    init(project: String, missionID: String?, fixture preview: MissionLaunchPreview,
         inputs: MissionLaunchInputs = MissionLaunchInputs(), loadoutName: String? = nil,
         notice: Notice? = nil) {
        self.project = project
        self.missionID = missionID
        self.commandemPath = nil
        self.fetchEnabled = false
        self.exec = { _, _ in
            CommandemExec.Result(ok: false, output: "", stderr: "fixture: nothing is run", exitCode: -1)
        }
        self.loadoutResolved = true
        self.inputs = inputs
        self.loadoutName = loadoutName
        self.preview = preview
        self.previewInputs = inputs
        self.notice = notice
    }

    /// The active Loadout for a project, read once when the sheet opens.
    nonisolated static func activeLoadout(project: String) -> WorkMode? {
        guard let id = WorkModeStore.activeID(project: project), !id.isEmpty else { return nil }
        return WorkModeStore.all().first(where: { $0.id == id })
    }

    /// Reads the active Loadout once, OFF the main actor, and adopts it only if
    /// the person has not already changed the fields. Called from the sheet's
    /// .task, never from a view init or body.
    func resolveLoadout() async {
        guard !loadoutResolved else { return }
        loadoutResolved = true
        let project = self.project
        let found = await Task.detached { Self.activeLoadout(project: project) }.value
        if let found, inputs == MissionLaunchInputs() {
            inputs = MissionLaunchInputs.from(loadout: found)
            loadoutName = found.name
        }
    }

    var inputsMatchPreview: Bool { previewInputs == inputs }

    var canLaunch: Bool {
        guard fetchEnabled || preview != nil, let p = preview, !launching, !loading,
              launchedOutput == nil, missionID != nil, inputs.validationError == nil,
              inputsMatchPreview, !outcomeUnknown, p.launchBlock == nil,
              let r = p.revision, !r.isEmpty else { return false }
        return true
    }

    /// Why Launch is unavailable, in words, or nil when it is available.
    var launchBlockedReason: String? {
        if missionID == nil { return "This Mission has no durable id yet, so it cannot be launched." }
        if let e = inputs.validationError { return e }
        if loading { return "Refreshing the preview." }
        guard let p = preview else { return fetchError ?? "No preview yet." }
        if outcomeUnknown { return "The last launch may have been queued. Check the queue, then confirm below." }
        if let b = p.launchBlock { return b }
        if !inputsMatchPreview { return "The preview is out of date with your changes." }
        return nil
    }

    func refresh(explainChange: Bool = false) async {
        guard fetchEnabled, let missionID else {
            if missionID == nil { fetchError = "This Mission has no durable id yet, so it cannot be launched." }
            return
        }
        if let e = inputs.validationError { fetchError = e; return }
        generation += 1
        let mine = generation
        let asked = inputs
        loading = true
        let r = await exec(
            MissionLaunchArgs.preview(project: project, mission: missionID, inputs: asked), 45)
        guard mine == generation else { return }
        loading = false
        // A failed refresh must never leave an older preview launchable.
        guard r.ok else {
            preview = nil; previewInputs = nil
            fetchError = r.stderr.isEmpty ? (r.output.isEmpty ? "launch preview failed" : r.output) : r.stderr
            return
        }
        guard let p = MissionLaunchPreview.decode(r.output) else {
            preview = nil; previewInputs = nil
            fetchError = "The launch preview could not be read. The app and the commandem binary may be out of step."
            return
        }
        fetchError = nil
        let before = preview
        preview = p
        previewInputs = asked
        // After a refused launch the card was refreshed; say what moved.
        if explainChange, var n = notice, n.changes.isEmpty, let before {
            n.changes = MissionLaunchDiff.changes(from: before, to: p)
            notice = n
        }
    }

    /// Runs the launch for exactly the preview on screen. A refusal is shown,
    /// the card is refreshed, and nothing is retried.
    func launch() async {
        guard canLaunch, let missionID, let p = preview, let revision = p.revision else { return }
        launching = true
        notice = nil
        let r = await exec(
            MissionLaunchArgs.execute(project: project, mission: missionID, inputs: inputs, revision: revision),
            120)
        launching = false
        switch MissionLaunchText.outcome(r) {
        case .queued:
            // enqueue STAGES a plan-only run; it executes only when approved
            // (or by an auto-execute runner, if one is on).
            launchedOutput = r.output.isEmpty ? "(commandem printed nothing)" : r.output
            return
        case .unknown:
            // A timeout or kill: the run may already be queued.
            outcomeUnknown = true
            let said = (r.stderr.isEmpty ? r.output : r.stderr)
            notice = Notice(
                headline: "The outcome is unknown. The run may already be queued.",
                detail: said.isEmpty ? "commandem gave no reason (it may have timed out)." : said,
                changes: ["Check the queue (commandem queue) before launching again. Launch stays off until you confirm."])
            return
        case .notStarted:
            break
        }
        let said = (r.stderr.isEmpty ? r.output : r.stderr)
        let changed = said.contains("changed since the preview")
        notice = Notice(
            headline: changed
                ? "Nothing was queued. This launch changed after the card was built."
                : "Nothing was queued. The launch was refused.",
            detail: said.isEmpty ? "No reason was given." : said,
            changes: [])
        await refresh(explainChange: true)
        // If the preview did not move, the empty list is itself the answer.
        if var n = notice, n.changes.isEmpty, changed {
            n.changes = ["The refreshed card shows no difference in the listed facts."]
            notice = n
        }
    }

    /// The person has looked at the queue after an unknown outcome.
    func confirmQueueChecked() { outcomeUnknown = false; notice = nil }
}
