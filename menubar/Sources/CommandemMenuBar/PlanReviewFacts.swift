import Foundation

/// Everything the plan review card says about a pending plan, built from the
/// fields Go already stores (`queue --run --json` and `approve --discard
/// --json`). Pure value type: no subprocess, no file read, so the card can
/// build it once on load and render it without touching I/O.
///
/// Honesty rule: a field Go does not record is never guessed. There is no
/// estimate of execution cost in the run record, so the card says "No
/// estimate". Who asked (owner, agent, automation) and from which tab are
/// not recorded either; `requestedBy`/`requestedFrom` decode `requested_by`
/// and `requested_from` if Go ever adds them, and until then the asker is
/// inferred only from fields that prove it (kind, origin_signal, unattended).
struct PlanReviewFacts: Equatable {
    var project: String?
    var task: String = ""
    var agent: String?
    var model: String?
    var effort: String?
    var mode: String?
    var kind: String?
    var originSignal: String?
    var unattended = false
    var requestedBy: String?
    var requestedFrom: String?
    var askedAt: Date?
    var enforcedBy: String?
    var tokens: Int64 = 0
    /// File paths the plan text names in backticks, in order, deduplicated.
    var files: [String] = []

    static let whyCap = 140
    static let fileCap = 8
    static let taskDisplayCap = 2_000

    // MARK: asker

    /// Plain words for who asked, only from recorded facts.
    var askerPhrase: String {
        switch requestedBy {
        case "owner":
            if let from = requestedFrom, !from.isEmpty { return "Asked by you from the \(from)" }
            return "Asked by you"
        case "agent": return "Asked by an agent run"
        case "automation": return "Asked by automation"
        default: break
        }
        if let originSignal, !originSignal.isEmpty {
            let words = originSignal.replacingOccurrences(of: "-", with: " ").replacingOccurrences(of: "_", with: " ")
            // origin_signal can be set by hand, so claim only the signal.
            return "Started with signal \(words)"
        }
        if let kind, kind == "conduct" || kind == "orchestrate" {
            return "Started by \(kind == "conduct" ? "a" : "an") \(kind) run across projects"
        }
        if unattended { return "Started by an unattended run" }
        return "Asker not recorded"
    }

    /// "Asked by you from the Project7 chat, Nov 16, 2:05 PM, for Project7 with claude (opus)".
    var headerLine: String {
        var parts = [askerPhrase]
        if let askedAt { parts.append(Self.timeText(askedAt)) }
        var line = parts.joined(separator: ", ")
        if let project, !project.isEmpty { line += " for \(project)" }
        if let agentText = agentLabel { line += " with \(agentText)" }
        return line
    }

    var agentLabel: String? {
        let a = (agent?.isEmpty == false) ? agent! : "claude"
        var detail: [String] = []
        if let model, !model.isEmpty { detail.append(model) }
        if let effort, !effort.isEmpty { detail.append(effort + " effort") }
        return detail.isEmpty ? a : "\(a) (\(detail.joined(separator: ", ")))"
    }

    static func timeText(_ d: Date) -> String {
        d.formatted(.dateTime.month(.abbreviated).day().hour().minute())
    }

    // MARK: why

    /// The first sentence of the request, at most `whyCap` characters.
    var why: String {
        let flat = task.split(whereSeparator: \.isNewline)
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .first { !$0.isEmpty } ?? ""
        var sentence = flat
        if let r = flat.range(of: ". ") { sentence = String(flat[..<r.lowerBound]) + "." }
        guard sentence.count > Self.whyCap else { return sentence }
        let cut = sentence.prefix(Self.whyCap)
        if let space = cut.lastIndex(of: " "), cut.distance(from: cut.startIndex, to: space) > Self.whyCap / 2 {
            return String(cut[..<space]) + "…"
        }
        return String(cut) + "…"
    }

    /// True when the full request says more than the one-line summary.
    var whyHasMore: Bool {
        let full = task.trimmingCharacters(in: .whitespacesAndNewlines)
        return full != why && !full.isEmpty
    }

    var whyFull: String {
        let full = task.trimmingCharacters(in: .whitespacesAndNewlines)
        return full.count > Self.taskDisplayCap ? String(full.prefix(Self.taskDisplayCap)) + "…" : full
    }

    // MARK: touches and cost

    /// Lines for "What it costs and touches". Every line is a recorded fact
    /// or an explicit "No estimate" / "not named" statement.
    var touchLines: [String] {
        var lines: [String] = []
        if files.isEmpty {
            lines.append("Files: the plan does not name any")
        } else {
            let shown = files.prefix(Self.fileCap).joined(separator: ", ")
            let more = files.count > Self.fileCap ? " and \(files.count - Self.fileCap) more" : ""
            lines.append("Files named by the plan: \(shown)\(more)")
        }
        lines.append("On approval: runs with write permission on an isolated branch you review and merge")
        if let enforcedBy, !enforcedBy.isEmpty {
            let known = LaunchEnforcedByVocab(rawValue: enforcedBy)
            if known != LaunchEnforcedByVocab.unknown {
                lines.append("Limits enforced by: \(Self.enforcedByLabel(known, raw: enforcedBy))")
            }
        }
        lines.append(tokens > 0
            ? "Cost: No estimate for the run. Planning used \(Self.tokenText(tokens)) tokens"
            : "Cost: No estimate")
        return lines
    }

    /// Plain words for a `launch_enforced_by` value; a value this build does
    /// not know is shown as Go sent it.
    static func enforcedByLabel(_ value: LaunchEnforcedByVocab?, raw: String) -> String {
        guard let value else { return raw }
        switch value {
        case .kernelSandbox: return "the operating system sandbox"
        case .agentSandbox: return "the agent's own sandbox"
        case .denyList: return "the tool deny list"
        case .runCap: return "a run cap"
        case .none: return "nothing (no enforcement)"
        case .unknown: return raw
        }
    }

    static func tokenText(_ n: Int64) -> String {
        n >= 1_000 ? String(format: "%.1fk", Double(n) / 1_000) : "\(n)"
    }

    // MARK: plan text

    /// Backticked tokens that look like file paths. Bounded to the stored
    /// plan's size; run once when the plan loads, never per render.
    static func files(inPlan plan: String) -> [String] {
        var out: [String] = []
        var seen = Set<String>()
        var token = ""
        var inTick = false
        for ch in plan.prefix(70_000) {
            if ch == "`" {
                if inTick, let path = pathLike(token), seen.insert(path).inserted { out.append(path) }
                token = ""; inTick.toggle()
            } else if inTick {
                if ch.isNewline || token.count > 160 { inTick = false; token = "" } else { token.append(ch) }
            }
        }
        return out
    }

    private static func pathLike(_ raw: String) -> String? {
        var t = raw.trimmingCharacters(in: .whitespaces)
        if let colon = t.firstIndex(of: ":"), t[t.index(after: colon)...].allSatisfy(\.isNumber) { t = String(t[..<colon]) }
        guard !t.isEmpty, !t.contains(" "), !t.contains("("), !t.contains("=") else { return nil }
        let ext = t.split(separator: ".").last.map(String.init) ?? ""
        let hasExt = t.contains(".") && (1...5).contains(ext.count) && ext.allSatisfy { $0.isLetter || $0.isNumber }
        let hasDir = t.contains("/") && !t.hasPrefix("http")
        return (hasExt && !t.hasPrefix(".") || hasDir) ? t : nil
    }

    /// The composer draft for Edit: the plan to revise, handed to the
    /// project's chat for the owner to change and send. Never auto-sent.
    static func editDraft(task: String, plan: String) -> String {
        let ask = task.trimmingCharacters(in: .whitespacesAndNewlines)
        return "Revise this plan before it runs. My change:\n\n\nOriginal request:\n\(ask)\n\nCurrent plan:\n\(plan)"
    }

    // MARK: card markdown

    /// The plan as the card renders it: a leading heading that only repeats
    /// "Plan" is dropped and the remaining headings drop two levels (capped
    /// at 6), so the card title stays the largest text. Fenced code is left
    /// alone. Runs once per plan change, not per render.
    static func cardMarkdown(_ plan: String) -> String {
        var lines = plan.split(separator: "\n", omittingEmptySubsequences: false).map(String.init)
        while let first = lines.first, first.trimmingCharacters(in: .whitespaces).isEmpty { lines.removeFirst() }
        if let first = lines.first, let h = headingText(first),
           ["plan", "the plan", "proposed plan", "implementation plan"].contains(h.lowercased()) {
            lines.removeFirst()
            while let n = lines.first, n.trimmingCharacters(in: .whitespaces).isEmpty { lines.removeFirst() }
        }
        var inFence = false
        for i in lines.indices {
            let t = lines[i].trimmingCharacters(in: .whitespaces)
            if t.hasPrefix("```") { inFence.toggle(); continue }
            guard !inFence, t.hasPrefix("#") else { continue }
            let hashes = t.prefix { $0 == "#" }.count
            guard hashes <= 6, t.dropFirst(hashes).first == " " else { continue }
            lines[i] = String(repeating: "#", count: min(6, hashes + 2)) + t.dropFirst(hashes)
        }
        return lines.joined(separator: "\n")
    }

    private static func headingText(_ line: String) -> String? {
        let t = line.trimmingCharacters(in: .whitespaces)
        let hashes = t.prefix { $0 == "#" }.count
        guard (1...6).contains(hashes), t.dropFirst(hashes).first == " " else { return nil }
        return t.dropFirst(hashes).trimmingCharacters(in: .whitespaces)
    }

    // MARK: decoding

    private struct Wire: Decodable {
        let task: String?, agent: String?, model: String?, effort: String?, mode: String?
        let kind: String?, originSignal: String?, unattended: Bool?
        let requestedBy: String?, requestedFrom: String?
        let enqueuedAt: String?, createdAt: String?
        let inTokens: Int64?, outTokens: Int64?
        struct Posture: Decodable { let enforcedBy: String?
            enum CodingKeys: String, CodingKey { case enforcedBy = "enforced_by" } }
        let posture: Posture?
        enum CodingKeys: String, CodingKey {
            case task, agent, model, effort, mode, kind, unattended, posture
            case originSignal = "origin_signal", requestedBy = "requested_by", requestedFrom = "requested_from"
            case enqueuedAt = "enqueued_at", createdAt = "created_at"
            case inTokens = "in_tokens", outTokens = "out_tokens"
        }
    }

    /// Reads the run record (`{"run": {...}}`) or the stored-plan preview
    /// (`{"plan": {...}}`). Unknown or missing fields stay nil.
    static func decode(_ json: String, project: String?, plan: String) -> PlanReviewFacts? {
        struct Run: Decodable { let run: Wire? }
        struct Prev: Decodable { let plan: Wire? }
        guard let data = json.data(using: .utf8) else { return nil }
        let wire = (try? JSONDecoder().decode(Run.self, from: data))?.run
            ?? (try? JSONDecoder().decode(Prev.self, from: data))?.plan
        guard let w = wire else { return nil }
        var f = PlanReviewFacts()
        f.project = project; f.task = w.task ?? ""
        f.agent = w.agent; f.model = w.model; f.effort = w.effort; f.mode = w.mode
        f.kind = w.kind; f.originSignal = w.originSignal; f.unattended = w.unattended ?? false
        f.requestedBy = w.requestedBy; f.requestedFrom = w.requestedFrom
        f.askedAt = parseDate(w.enqueuedAt) ?? parseDate(w.createdAt)
        f.enforcedBy = w.posture?.enforcedBy
        f.tokens = (w.inTokens ?? 0) + (w.outTokens ?? 0)
        f.files = files(inPlan: plan)
        return f
    }

    private static func parseDate(_ s: String?) -> Date? {
        guard let s, !s.isEmpty else { return nil }
        let a = ISO8601DateFormatter(); a.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let b = ISO8601DateFormatter()
        guard let d = a.date(from: s) ?? b.date(from: s), d.timeIntervalSince1970 > 86_400 else { return nil }
        return d
    }
}

/// What the parent knows about the approval, passed into the card so
/// the card can own the Approve button and the refusal text in place.
struct PlanApprovalUI: Equatable {
    var canApprove = false
    var busy = false
    var completed = false
    var refusal: String?
}

/// Plain-words refusal text for the card. Mapped only from strings Go
/// really emits (verified in cmd/commandem/verbs.go and agentq.go); anything
/// else shows the raw reason. The raw text is always kept for Details.
enum PlanRefusal {
    static func explain(_ raw: String) -> (sentence: String, known: Bool) {
        let r = raw.lowercased()
        // verbs.go:1994 and :2000, agentq.go:263 (worktree creation failed)
        // The colon keeps the success line ("executing in isolated worktree
        // <dir>") from ever matching.
        if r.contains("isolated worktree:") {
            return ("Could not start: the isolated branch could not be created. Discard this plan, or retry from the terminal with --in-place.", true)
        }
        // verbs.go:1949 (stale revision)
        if r.contains("plan revision changed") || r.contains("stale reviewed plan revision") {
            return ("Could not start: the plan changed since you opened it. Reload the stored plan, then approve again.", true)
        }
        // verbs.go:1670 (project checks failing)
        if r.contains("has failing checks") {
            return ("Could not start: this project has failing checks. Fix them, then approve again. From the terminal, approve with --force to start anyway.", true)
        }
        // verbs.go:1981 (claim refused)
        // Go wraps several failures in "approval claim refused"
        // (internal/agents/plan_discard.go:20-28); only the claim cases get
        // the claim sentence, a busy store gets its own, the rest stay raw.
        if r.contains("plan already approved") || r.contains("already claimed by another runner") {
            return ("Could not start: this plan was already claimed by another approval. Reload the stored plan.", true)
        }
        if r.contains("store lock unavailable") {
            return ("Could not start: Commandem was busy; try again.", true)
        }
        // verbs.go:1968
        if r.contains("caller identity is unavailable") {
            return ("Could not start: the app could not identify this process to the runner. Try again.", true)
        }
        // plan_execution_record.go:81 prints "execute failed: <err>" both for a
        // run that never started (worktree not recorded; the worktree-creation
        // case is mapped above) and for one that executed and failed.
        if r.contains("record worktree before execution") {
            return ("Could not start: " + raw, false)
        }
        if r.contains("execute failed") {
            return ("The run started but failed. Its work is kept on the isolated branch for inspection; nothing was merged.", true)
        }
        return ("Could not start: " + raw, false)
    }
}
