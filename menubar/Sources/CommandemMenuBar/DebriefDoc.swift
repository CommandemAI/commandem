import SwiftUI

// Debrief: the per-run outcome page (work loop unit 7, DESIGN.md section D).
// Reads `commandem debrief <run-id> --json` (Go owns the join; this file owns
// no business logic). Contract: loop-design/BUILD_PLAN.md "Shared contract".
//
// Decoding is TOLERANT by doctrine: every field is optional with an explicit
// "unknown" reading. An unrecognised enum value renders as "unknown (raw)",
// never blank, and an absent gate is "Unverified", never success.

// MARK: - Wire types

private extension KeyedDecodingContainer {
    /// Lossy read: a missing key OR a wrong-typed value reads as nil.
    func lossy<T: Decodable>(_ type: T.Type, _ key: Key) -> T? {
        (try? decodeIfPresent(type, forKey: key)) ?? nil
    }
}

struct DebriefPayload: Decodable, Equatable {
    var debrief: DebriefData?
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        debrief = c.lossy(DebriefData.self, .debrief)
    }
    enum CodingKeys: String, CodingKey { case debrief }
}

struct DebriefData: Decodable, Equatable {
    var schema_version: Int?
    var run_id: String?
    var project: String?
    var kind: String?
    var mission_ref: String?
    var asked_for: AskedFor?
    var who: Who?
    var started_at: String?
    var ended_at: String?
    var duration_seconds: Int?
    var result: Result?
    var gate: Gate?
    var changes: Changes?
    var cost: Cost?
    var mission: Mission?
    var evidence: Evidence?
    var failure_summary: [String]?
    var next: [Choice]?
    /// Finding kinds the privacy gate labelled on text this run sent (logged,
    /// not refused). Kinds only, never values. Additive.
    var personal_data_sent: [String]?

    struct AskedFor: Decodable, Equatable {
        var task: String?
        var mission_title: String?
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            task = c.lossy(String.self, .task); mission_title = c.lossy(String.self, .mission_title)
        }
        enum CodingKeys: String, CodingKey { case task, mission_title }
    }
    struct Who: Decodable, Equatable {
        var agent: String?, model: String?, effort: String?, account: String?
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            agent = c.lossy(String.self, .agent); model = c.lossy(String.self, .model)
            effort = c.lossy(String.self, .effort); account = c.lossy(String.self, .account)
        }
        enum CodingKeys: String, CodingKey { case agent, model, effort, account }
    }
    struct Result: Decodable, Equatable {
        var phase: String?, reason: String?, stopped_by: String?
        static func make(phase: String?, stopped_by: String?, reason: String? = nil) -> Result {
            Result(phase: phase, reason: reason, stopped_by: stopped_by)
        }
        private init(phase: String?, reason: String?, stopped_by: String?) {
            self.phase = phase; self.reason = reason; self.stopped_by = stopped_by
        }
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            phase = c.lossy(String.self, .phase); reason = c.lossy(String.self, .reason)
            stopped_by = c.lossy(String.self, .stopped_by)
        }
        enum CodingKeys: String, CodingKey { case phase, reason, stopped_by }
    }
    struct Gate: Decodable, Equatable {
        var state: String?, source: String?, name: String?, evidence: String?
        var evidence_age_seconds: Int?
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            state = c.lossy(String.self, .state); source = c.lossy(String.self, .source)
            name = c.lossy(String.self, .name)
            evidence = c.lossy(String.self, .evidence)
            evidence_age_seconds = c.lossy(Int.self, .evidence_age_seconds)
        }
        enum CodingKeys: String, CodingKey { case state, source, name, evidence, evidence_age_seconds }
    }
    struct Changes: Decodable, Equatable {
        var state: String?, branch: String?
        var files: Int?, insertions: Int?, deletions: Int?
        var left_dirty: String?
        var touched_rules: [String]?
        var touched_rules_truncated: Bool?
        var base_note: String?
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            state = c.lossy(String.self, .state); branch = c.lossy(String.self, .branch)
            files = c.lossy(Int.self, .files); insertions = c.lossy(Int.self, .insertions)
            deletions = c.lossy(Int.self, .deletions); left_dirty = c.lossy(String.self, .left_dirty)
            touched_rules = c.lossy([String].self, .touched_rules)
            touched_rules_truncated = c.lossy(Bool.self, .touched_rules_truncated)
            base_note = c.lossy(String.self, .base_note)
        }
        enum CodingKeys: String, CodingKey {
            case state, branch, files, insertions, deletions, left_dirty, touched_rules
            case touched_rules_truncated, base_note
        }
    }
    struct Cost: Decodable, Equatable {
        var state: String?
        var usd: Double?
        var turns: Int?
        var note: String?
        var est_usd: Double?
        var est_state: String?
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            est_usd = c.lossy(Double.self, .est_usd); est_state = c.lossy(String.self, .est_state)
            state = c.lossy(String.self, .state); usd = c.lossy(Double.self, .usd)
            turns = c.lossy(Int.self, .turns); note = c.lossy(String.self, .note)
        }
        enum CodingKeys: String, CodingKey { case state, usd, turns, note, est_usd, est_state }
    }
    struct Mission: Decodable, Equatable {
        var status: String?, changed_during_run: String?, changed_to: String?, backed_by_gate: String?
        var note: String?
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            status = c.lossy(String.self, .status)
            changed_during_run = c.lossy(String.self, .changed_during_run)
            changed_to = c.lossy(String.self, .changed_to)
            backed_by_gate = c.lossy(String.self, .backed_by_gate)
            note = c.lossy(String.self, .note)
        }
        enum CodingKeys: String, CodingKey { case status, changed_during_run, changed_to, backed_by_gate, note }
    }
    struct Evidence: Decodable, Equatable {
        var state: String?
        var missing: [String]?
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            state = c.lossy(String.self, .state); missing = c.lossy([String].self, .missing)
        }
        enum CodingKeys: String, CodingKey { case state, missing }
    }
    struct Choice: Decodable, Equatable, Identifiable {
        var id: String
        var label: String?
        var argv: [String]?
        var side_effects: String?
        var available: Bool?
        var unavailable_reason: String?
        var surface: String?
        var needs_input: String?
        var runnable: Bool?
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            runnable = c.lossy(Bool.self, .runnable)
            surface = c.lossy(String.self, .surface); needs_input = c.lossy(String.self, .needs_input)
            id = c.lossy(String.self, .id) ?? "unknown"
            label = c.lossy(String.self, .label); argv = c.lossy([String].self, .argv)
            side_effects = c.lossy(String.self, .side_effects)
            available = c.lossy(Bool.self, .available)
            unavailable_reason = c.lossy(String.self, .unavailable_reason)
        }
        enum CodingKeys: String, CodingKey { case id, label, argv, side_effects, available, unavailable_reason, surface, needs_input, runnable }
        init(id: String, label: String? = nil, argv: [String]? = nil, side_effects: String? = nil,
             available: Bool? = true, unavailable_reason: String? = nil,
             surface: String? = nil, needs_input: String? = nil, runnable: Bool? = nil) {
            self.runnable = runnable
            self.surface = surface; self.needs_input = needs_input
            self.id = id; self.label = label; self.argv = argv; self.side_effects = side_effects
            self.available = available; self.unavailable_reason = unavailable_reason
        }
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        schema_version = c.lossy(Int.self, .schema_version)
        run_id = c.lossy(String.self, .run_id); project = c.lossy(String.self, .project)
        kind = c.lossy(String.self, .kind); mission_ref = c.lossy(String.self, .mission_ref)
        asked_for = c.lossy(AskedFor.self, .asked_for); who = c.lossy(Who.self, .who)
        started_at = c.lossy(String.self, .started_at); ended_at = c.lossy(String.self, .ended_at)
        duration_seconds = c.lossy(Int.self, .duration_seconds)
        result = c.lossy(Result.self, .result); gate = c.lossy(Gate.self, .gate)
        changes = c.lossy(Changes.self, .changes); cost = c.lossy(Cost.self, .cost)
        mission = c.lossy(Mission.self, .mission); evidence = c.lossy(Evidence.self, .evidence)
        failure_summary = c.lossy([String].self, .failure_summary)
        next = c.lossy([Choice].self, .next)
        personal_data_sent = c.lossy([String].self, .personal_data_sent)
    }
    enum CodingKeys: String, CodingKey {
        case schema_version, run_id, project, kind, mission_ref, asked_for, who, started_at, ended_at
        case duration_seconds, result, gate, changes, cost, mission, evidence, failure_summary, next
        case personal_data_sent
    }
}

// MARK: - Document

enum DebriefDoc {
    // Content caps (CLAUDE.md "PORT THE CONTENT CAPS"): the task text and each
    // failure line are free-form and unbounded upstream. One unbounded string
    // in a document re-creates the wedge inside the fix.
    static let taskCap = 1200
    static let lineCap = 400
    static let listCap = 12
    static let docCap = 12_000

    static func decode(_ data: Data) -> DebriefData? {
        decodeJSON(DebriefPayload.self, from: data, context: "debrief")?.debrief
    }

    /// Slice at a character boundary and say so.
    static func cap(_ s: String, _ limit: Int) -> String {
        let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
        guard t.count > limit else { return t }
        return String(t.prefix(limit)) + " … (\(t.count - limit) more characters not shown)"
    }

    // MARK: Plain-language readings (pure, unit-tested)

    /// Unknown enum values read "unknown (raw)", never blank.
    static func unknownLabel(_ raw: String?) -> String {
        guard let raw, !raw.isEmpty else { return "unknown" }
        return "unknown (\(raw))"
    }

    static func stoppedBy(_ raw: String?) -> String {
        switch raw {
        case "goal": return "the agent finished its goal"
        case "gate": return "the gate stopped it"
        case "turn_cap": return "the turn cap"
        case "budget_cap": return "the budget cap"
        case "kill": return "you stopped it (kill)"
        case "error": return "an error"
        case "unknown": return "not recorded"
        default: return unknownLabel(raw)
        }
    }

    enum Tone { case good, warn, bad, neutral }

    /// Which kind of check established the gate state, so a plain verify
    /// command never reads as an outcome gate.
    static func gateSourceLabel(_ raw: String?) -> String? {
        switch raw {
        case "outcome_gate": return "Checked by an outcome gate"
        case "verify_command": return "Checked by the run's own verify command, not an outcome gate"
        case "verify_url": return "Checked by the run's own URL check, not an outcome gate"
        case "until_command": return "Checked by the run's --until goal command, not an outcome gate"
        case "grade": return "Only the post-run repo health grade, which does not check this work"
        case "none": return nil
        case "unknown": return "Which check applied is unknown"
        case nil: return nil
        default: return "Check kind: \(unknownLabel(raw))"
        }
    }

    /// none, unknown and vacuous all read "Unverified": none of them confirms the work.
    static func gateReading(_ g: DebriefData.Gate?) -> (title: String, detail: String, tone: Tone, bold: Bool) {
        let name = (g?.name).flatMap { $0.isEmpty ? nil : $0 }
        switch g?.state {
        case "passed":
            // Green and bold "Passed" only for a passed outcome gate; any other passing check is
            // the run's own check, neutral and quiet.
            if g?.source != "outcome_gate" {
                return ("Passed its own check", "The run's own check passed, not a task-specific gate.", .neutral, false)
            }
            return ("Passed", name.map { "Gate \($0) passed." } ?? "The check passed.", .good, true)
        case "failed":
            return ("Failed", name.map { "Gate \($0) failed." } ?? "The check failed.", .bad, true)
        case "vacuous":
            return ("Unverified (vacuous)",
                    "Vacuous: the check would pass with nothing built, so it proves nothing about this work.", .warn, true)
        case "none":
            return ("Unverified", "No gate checked this run. Nothing here confirms the work.", .warn, true)
        case "unknown":
            return ("Unverified (unknown)", "Whether anything checked this run was not recorded.", .warn, true)
        case nil:
            return ("Unverified", "Gate information is missing from this record.", .warn, true)
        default:
            return ("Unverified (unknown)", "This build does not recognize the gate state \(unknownLabel(g?.state)).", .warn, true)
        }
    }

    static func missionReading(_ m: DebriefData.Mission?, ref: String?) -> (text: String, tone: Tone) {
        guard let ref, !ref.isEmpty else { return ("No Mission. Plan choices do not apply.", .neutral) }
        let status = (m?.status).flatMap { $0.isEmpty ? nil : $0 } ?? "unknown"
        switch m?.changed_during_run {
        case "yes":
            let to = (m?.changed_to).flatMap { $0.isEmpty ? nil : $0 } ?? "a new status"
            switch m?.backed_by_gate {
            case "yes": return ("Mission status changed to \(to) during this run, backed by a passing gate.", .good)
            case "no": return ("Mission status changed to \(to) during this run. No passing gate backs it.", .warn)
            default: return ("Mission status changed to \(to) during this run. Whether a gate backs it is unknown.", .warn)
            }
        case "no", nil: return ("Mission status: \(status)", .neutral)
        case "unknown": return ("Mission status: \(status). Whether it changed during this run is unknown.", .neutral)
        default: return ("Mission status: \(status). Change during run: \(unknownLabel(m?.changed_during_run)).", .neutral)
        }
    }

    static func costReading(_ c: DebriefData.Cost?) -> String {
        switch c?.state {
        case "reported":
            var parts: [String] = []
            if let usd = c?.usd { parts.append(String(format: "$%.2f", usd)) }
            if let t = c?.turns { parts.append("\(t) turn\(t == 1 ? "" : "s")") }
            return parts.isEmpty ? "Reported, no figures" : parts.joined(separator: " · ")
        case "not_reported", nil:
            let turns = c?.turns.map { " · \($0) turn\($0 == 1 ? "" : "s")" } ?? ""
            var est = ""
            if let usd = c?.est_usd {
                est = String(format: " (about $%.2f at list price (estimate))", usd)
            } else if c?.est_state == "unknown_model" {
                est = " (no estimate (model price unknown))"
            } else if c?.est_state == "cache_split_unknown" {
                est = " (no estimate (cache split not recorded))"
            }
            return "Cost not reported" + est + turns
        default: return unknownLabel(c?.state)
        }
    }

    static func changesReading(_ c: DebriefData.Changes?) -> String {
        switch c?.state {
        case "known":
            let f = c?.files ?? 0
            var s = "\(f) file\(f == 1 ? "" : "s") changed, +\(c?.insertions ?? 0) −\(c?.deletions ?? 0)"
            if let b = c?.branch, !b.isEmpty { s += " on branch \(b)" }
            return s
        case "none": return "No changes recorded."
        case "unknown", nil: return "What changed is unknown."
        default: return "Changes: \(unknownLabel(c?.state))."
        }
    }

    static func dirtyReading(_ raw: String?) -> String? {
        switch raw {
        case "yes": return "The run left uncommitted changes in the working tree."
        case "no": return "The working tree was left clean."
        case "no_checkout": return "No checkout of this branch remains."
        case "unknown": return "Whether it left uncommitted changes is unknown."
        case nil: return nil
        default: return "Uncommitted changes: \(unknownLabel(raw))."
        }
    }

    /// Receipt-vocabulary reasons (`verified`, `blocked`, `error`, ...) are never printed raw.
    /// `verified` and `done` say nothing the gate section does not, so they print nothing.
    static func reasonText(_ reason: String?, phase: String?) -> String? {
        guard let reason, !reason.isEmpty else { return nil }
        switch reason {
        case "verified", "done", "sentinel", "blocked": return nil
        case "error": return "an error"
        case "max-turns": return "the turn cap was reached"
        case "budget": return "the budget cap was reached"
        case "quota_exhausted": return "the provider quota ran out"
        case "verify-failed": return "its own check kept failing"
        // The stop line already says which way the check went.
        case "gate-rejected", "gate-vacuous", "gate-inconclusive", "gate-tampered": return nil
        case "stopped": return "it was stopped"
        default: return phase == "failed" ? cap(reason, lineCap) : nil
        }
    }

    static func resultReading(_ r: DebriefData.Result?, gate: DebriefData.Gate? = nil) -> (text: String, tone: Tone) {
        let phase = (r?.phase).flatMap { $0.isEmpty ? nil : $0 }
        let stop = r?.stopped_by
        var head: String
        var tone: Tone
        switch phase {
        case "done": head = "Done"; tone = .neutral // green is reserved for a passed outcome gate
        case "failed": head = "Failed"; tone = .bad
        case "killed": head = "Stopped"; tone = .warn
        case nil: head = "Unknown"; tone = .warn
        default: head = phase!.capitalized; tone = .neutral
        }
        if r?.reason == "blocked" { head = "Blocked, did not finish"; tone = .warn }
        var stopLine: String
        switch stop {
        case nil, "", "unknown":
            // A passed outcome gate is what let a gated run finish, even from a
            // Debrief that did not name it as the stop.
            if phase == "done" && gate?.state == "passed" && gate?.source == "outcome_gate" {
                stopLine = "Stopped when its own check passed."
            } else {
                stopLine = "Stop reason not recorded."
            }
        case "gate":
            if phase == "failed" {
                // Key on the recorded reason: stopped_by gate only says the
                // check's verdict ended the run, not which verdict.
                switch r?.reason {
                case "gate-rejected": stopLine = "Its check failed."
                case "gate-vacuous", "gate-inconclusive": stopLine = "Its check ran but could not confirm the work."
                case "gate-tampered": stopLine = "Its check was tampered with."
                default: stopLine = "Its check did not pass."
                }
            } else {
                stopLine = "Stopped when its own check passed."
                if gate?.state == "vacuous" { stopLine += " That check passes without the work too." }
            }
        default: stopLine = "Stopped by: \(stoppedBy(stop))."
        }
        if r?.reason == "blocked" && (stop == nil || stop == "" || stop == "unknown") { stopLine = "" }
        var text = stopLine.isEmpty ? "\(head)." : "\(head). \(stopLine)"
        if let why = reasonText(r?.reason, phase: phase) { text += " Because \(why)." }
        return (text, tone)
    }

    // MARK: Builder

    private static func heading(_ s: String) -> AttributedString {
        var a = AttributedString("\n" + s.uppercased() + "\n")
        a.font = .caption.bold(); a.foregroundColor = .secondary
        return a
    }
    private static func body(_ s: String, tone: Tone = .neutral, bold: Bool = false) -> AttributedString {
        var a = AttributedString(s + "\n")
        let f: Font = bold ? Font.body.bold() : Font.body
        a.font = f
        switch tone {
        case .good: a.foregroundColor = StatusPalette.good
        case .warn: a.foregroundColor = StatusPalette.warn
        case .bad: a.foregroundColor = StatusPalette.bad
        case .neutral: break
        }
        return a
    }
    private static func note(_ s: String) -> AttributedString {
        var a = AttributedString(s + "\n")
        a.font = .caption; a.foregroundColor = .secondary
        return a
    }

    /// Run ids reach argv, so they must not be able to parse as a flag.
    static func isValidRunID(_ s: String) -> Bool {
        guard let first = s.unicodeScalars.first,
              CharacterSet.alphanumerics.contains(first), first.isASCII else { return false }
        return s.unicodeScalars.allSatisfy {
            $0.isASCII && (CharacterSet.alphanumerics.contains($0) || ":_.-".unicodeScalars.contains($0))
        }
    }

    /// Plain-language load failure. Never raw CLI prose, never blank.
    static func loadErrorText(stderr: String, exitCode: Int32, runID: String) -> String {
        let low = stderr.lowercased()
        if low.contains("capture timeout") {
            return "The Debrief did not load within 20 seconds. Retry, or check that commandem is responding."
        }
        if low.contains("not found") || low.contains("no run") || low.contains("unknown run") {
            return "No Debrief exists for run \(runID). It may be an older run, or one from another machine."
        }
        if low.contains("unknown command") || low.contains("unknown verb") {
            return "This commandem build has no Debrief command. Update commandem and retry."
        }
        return "The Debrief could not be loaded (the command failed). Retry."
    }

    /// Non-nil when the loaded record is not the one requested.
    static func mismatch(_ d: DebriefData, requested: String) -> String? {
        guard let id = d.run_id, !id.isEmpty, id != requested else { return nil }
        return "This record is for run \(cap(id, 80)), not the requested run \(requested). Nothing is offered."
    }

    static func docText(_ d: DebriefData) -> AttributedString {
        var out = AttributedString()
        if let v = d.schema_version, v > 1 {
            out += body("This Debrief is newer than this build understands (schema \(v)). Some facts may be missing.", tone: .warn)
        }

        out += heading("Asked for")
        let task = (d.asked_for?.task).flatMap { $0.isEmpty ? nil : $0 }
        out += body(task.map { cap($0, taskCap) } ?? "The task text was not recorded.")
        if let t = d.asked_for?.mission_title, !t.isEmpty { out += note("Mission: \(cap(t, lineCap))") }
        if let w = d.who {
            let who = [w.agent, w.model, w.effort, w.account].compactMap { $0 }.filter { !$0.isEmpty }
            if !who.isEmpty { out += note(who.joined(separator: " · ")) }
        }
        // One quiet line, not an alert: the run sent personal data and it was
        // logged. Kinds pass the same category-shape filter as a chat label.
        let sent = ChatPrivacyLabelPayload.kinds(d.personal_data_sent ?? [])
        if !sent.isEmpty {
            out += note("Personal data sent: \(PrivacyFindingKind.list(sent)). Logged on a privacy receipt, not blocked.")
        }

        out += heading("Result")
        let r = resultReading(d.result, gate: d.gate)
        out += body(r.text, tone: r.tone)

        out += heading("Gate")
        let g = gateReading(d.gate)
        out += body(g.title, tone: g.tone, bold: g.bold)
        out += note(g.detail)
        if let src = gateSourceLabel(d.gate?.source) { out += note(src) }
        if let ev = d.gate?.evidence, !ev.isEmpty { out += note("Evidence: \(cap(ev, lineCap))") }
        if let age = d.gate?.evidence_age_seconds, age > 0 {
            out += note("Evidence is \(ageLabel(age)) old.")
        }

        out += heading("What changed")
        out += body(changesReading(d.changes))
        if let bn = d.changes?.base_note, !bn.isEmpty { out += note(cap(bn, lineCap)) }
        if let dirty = dirtyReading(d.changes?.left_dirty) { out += note(dirty) }
        if d.changes?.state == "unknown" {
            // never an empty "touched nothing" reading when the diff is unknown
        } else if let rules = d.changes?.touched_rules, !rules.isEmpty {
            out += body("This run touched its own rules", tone: .warn, bold: true)
            for p in rules.prefix(listCap) { out += note("  \(cap(p, lineCap))") }
            if rules.count > listCap { out += note("  … and \(rules.count - listCap) more") }
            else if d.changes?.touched_rules_truncated == true { out += note("  … and more") }
            out += note("Gates, policy and manifests changed during the run it is judged by. Review them first.")
        }

        out += heading("Mission")
        let m = missionReading(d.mission, ref: d.mission_ref)
        out += body(m.text, tone: m.tone)
        if let n = d.mission?.note, !n.isEmpty { out += note(cap(n, lineCap)) }

        out += heading("Cost")
        out += body(costReading(d.cost))
        if let n = d.cost?.note, !n.isEmpty { out += note(cap(n, lineCap)) }

        if d.evidence?.state != "recorded" {
            out += heading("Evidence")
            switch d.evidence?.state {
            case "incomplete":
                out += body("Incomplete", tone: .warn, bold: true)
                for line in (d.evidence?.missing ?? []).prefix(listCap) { out += note("  \(cap(line, lineCap))") }
            case "unknown", nil:
                out += body("Whether the evidence is complete is unknown.", tone: .warn)
            default:
                out += body("Evidence: \(unknownLabel(d.evidence?.state))", tone: .warn)
            }
        }

        let failure = d.failure_summary ?? []
        if !failure.isEmpty {
            out += heading("Why it failed")
            for (i, line) in failure.prefix(listCap).enumerated() { out += body("\(i + 1). \(cap(line, lineCap))") }
            if failure.count > listCap { out += note("… and \(failure.count - listCap) more lines") }
        }

        // Whole-document bound: a belt over the per-field braces.
        if out.characters.count > docCap {
            let end = out.index(out.startIndex, offsetByCharacters: docCap)
            out = AttributedString(out[out.startIndex..<end])
            out += note("\n… the rest of this page is not shown.")
        }
        return out
    }

    static func ageLabel(_ s: Int) -> String {
        if s < 90 { return "\(s)s" }
        if s < 5400 { return "\(s / 60) min" }
        if s < 172_800 { return "\(s / 3600) h" }
        return "\(s / 86_400) days"
    }

    // MARK: Next choices

    /// How a choice is carried out. Merge and discard reuse the existing
    /// Review & Merge cockpit and replay the existing Replay view: this page
    /// has no second implementation of either.
    enum Route: Equatable { case branchReview, replay, argv([String]), needsTask([String]), unavailable(String) }

    static func route(for c: DebriefData.Choice, branch: String?) -> Route {
        if c.available == false {
            let why = (c.unavailable_reason).flatMap { $0.isEmpty ? nil : $0 }
            return .unavailable(why ?? "Unavailable. No reason was given.")
        }
        switch c.id {
        case "merge", "discard":
            guard let b = branch, !b.isEmpty else { return .unavailable("No branch is recorded for this run.") }
            return .branchReview
        case "replay": return .replay
        default:
            guard let argv = c.argv, argv.count > 1, argv[0] == "commandem" else {
                return .unavailable("No runnable command was provided for this choice.")
            }
            let args = Array(argv.dropFirst())
            if let n = c.needs_input, !n.isEmpty {
                // "task": the person's text is appended as the last argument
                // (after the argv's `--`). The argv alone is never run.
                guard n.hasPrefix("task") else {
                    return .unavailable("Needs input this build cannot collect (\(n)).")
                }
                // Text beginning with "-" would parse as a flag unless a "--" precedes it.
                guard args.contains("--") else {
                    return .unavailable("This choice needs task text but offered no safe place to put it.")
                }
                return .needsTask(args)
            }
            // runnable false with nothing to collect: do not run it as is.
            if c.runnable == false { return .unavailable("This choice is not runnable from here.") }
            return .argv(args)
        }
    }
}

extension DebriefDoc.Route {
    var isCommand: Bool {
        switch self {
        case .argv, .needsTask: return true
        default: return false
        }
    }
}
