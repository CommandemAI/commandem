import SwiftUI

// The Squadrons section of the Bridge document (docs/design-squadron-view.md
// sections 3.1 to 3.4). It adds attributed runs to the same one document; no
// view per row. Every derived fact (staleness, overlap, grade, wait position)
// comes from Go through SquadronJSON; this file only words and lays it out.
//
// Caps: task text 120 characters, reasons 200, 64 members per squadron (the
// write bound), the whole-document byte budget in BridgeDoc.build.
extension BridgeDoc {
    static let squadronMemberCap = 64

    static func squadronChips(_ squadron: BridgeSquadron) -> [BridgeSquadronMember] {
        func priority(_ member: SquadronMemberJSON) -> Int {
            switch member.stalenessVocab {
            case .dead?: return 0
            case .stale?: return 1
            default: break
            }
            switch member.statusVocab {
            case .blocked: return 2
            case .waitingOwner: return 3
            case .running: return 4
            case .waitingBuildSlot: return 5
            case .stopped: return 6
            case .done: return 7
            }
        }
        let ordered = squadron.members
            .map { (priority: priority($0.member), entry: $0) }
            .sorted { ($0.priority, $0.entry.id) < ($1.priority, $1.entry.id) }
        return ordered.prefix(12).map(\.entry)
    }

    static func squadronCardWarning(_ squadron: BridgeSquadron) -> String? {
        var parts: [String] = []
        if let silent = squadron.coordinatorSilent, !silent.isEmpty { parts.append(clip(silent, 100)) }
        if let files = squadronSharedFileLine(squadron) {
            parts.append(files)
        } else if !squadron.overlaps.isEmpty {
            let count = squadron.overlaps.count
            parts.append("\(count) \(count == 1 ? "overlap" : "overlaps")")
        }
        if let next = squadron.landingOrder.first { parts.append("next to land: " + clip(next.member, 32)) }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    // MARK: wording (pure, tested)

    /// The status words for a member, through the vocab enums and never literals.
    /// Staleness overrides: a stale lane keeps its last reported status in the
    /// data, but the row must not read as plain "running".
    static func memberStatusWord(_ m: SquadronMemberJSON) -> String {
        switch m.stalenessVocab {
        case .stale?: return "STALE"
        case .dead?: return "stopped (process ended)"
        default: break
        }
        switch m.statusVocab {
        case .running: return "running"
        case .waitingBuildSlot:
            if let p = m.wait_position, let of = m.wait_of, p > 0, of > 0 { return "waiting slot \(p) of \(of)" }
            return "waiting build slot"
        case .waitingOwner: return "waiting on you"
        case .blocked: return "blocked"
        case .done: return "done"
        case .stopped: return "stopped"
        }
    }

    /// "9 members: 5 running, 2 waiting build slot, 1 blocked, 1 stale".
    static func squadronCountsLine(_ sq: BridgeSquadron) -> String {
        let s = sq.summary
        let total = max(s.members, sq.members.count)
        var parts: [String] = []
        func add(_ n: Int, _ word: String) { if n > 0 { parts.append("\(n) \(word)") } }
        add(s.running, "running")
        add(s.waiting_build_slot, "waiting build slot")
        add(s.waiting_owner, "waiting on you")
        add(s.blocked, "blocked")
        add(s.stale, "stale")
        add(s.stopped, "stopped")
        let head = "\(total) \(total == 1 ? "member" : "members")"
        return parts.isEmpty ? head : head + ": " + parts.joined(separator: ", ")
    }

    /// "3 claimed done, 1 verified": done members graded through the trust vocab.
    static func squadronGradeLine(_ sq: BridgeSquadron) -> String? {
        let done = sq.members.filter { $0.member.statusVocab == .done }
        guard !done.isEmpty else { return nil }
        let verified = done.filter { MissionTrustStateVocab.from($0.member.grade?.state) == .verified }.count
        let claimed = done.count - verified
        var parts: [String] = []
        if claimed > 0 { parts.append("\(claimed) claimed done") }
        if verified > 0 { parts.append("\(verified) verified") }
        return parts.joined(separator: ", ")
    }

    static func squadronModelWord(_ member: SquadronMemberJSON) -> String {
        guard let model = member.model, !model.isEmpty else {
            let started = [member.session_id, member.heartbeat_at].contains { $0?.isEmpty == false }
            return LaneModelText.text(model: nil, started: started)
        }
        let name = [member.agent, model].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: "/")
        return clip(name, 48) + (member.model_source == "reported" ? " (reported)" : "")
    }

    static func squadronSharedFileLine(_ sq: BridgeSquadron) -> String? {
        guard !sq.overlapFiles.isEmpty else { return nil }
        let files = sq.overlapFiles.count
        let lanes = Set(sq.overlapFiles.flatMap(\.members)).count
        return "\(files) shared \(files == 1 ? "file" : "files") across \(lanes) lanes"
    }

    static func overlapLine(_ o: SquadronOverlapJSON) -> String {
        let who = o.members.joined(separator: " and ")
        var what: [String] = []
        if let paths = o.paths, !paths.isEmpty { what.append("both touch " + clip(paths.prefix(4).joined(separator: ", "), 120)) }
        if let reserved = o.reserved, !reserved.isEmpty { what.append("reserved files " + clip(reserved.prefix(3).joined(separator: ", "), 100)) }
        if let claims = o.claims, !claims.isEmpty { what.append("both claim " + claims.prefix(3).map { "\"\($0)\"" }.joined(separator: ", ")) }
        return "! OVERLAP  \(who): " + what.joined(separator: "; ")
    }

    // MARK: attributed text

    private static func piece(_ text: String, _ font: Font, _ color: Color? = nil) -> AttributedString {
        var a = AttributedString(text)
        a.font = font
        if let color { a.foregroundColor = color }
        return a
    }

    private static func link(_ action: BridgeAction) -> AttributedString {
        var run = AttributedString(action.label)
        run.link = url(for: action)
        run.font = .caption
        run.foregroundColor = action.verb == .stopMember || action.verb == .stopSquadron ? StatusPalette.bad : .accentColor
        return run
    }

    static func squadronQueueStatus(_ queue: SquadronQueueJSON) -> String {
        if queue.finished_at != nil { return "Queue finished" }
        if !queue.enabled { return "Queue off" }
        if queue.paused_at != nil {
            let reason = queue.pause_reason.map { " · " + clip($0, 110) } ?? ""
            return "Queue paused" + reason
        }
        return "Queue active"
    }

    static func squadronTaskLine(_ task: SquadronPlannedTaskJSON, titleLimit: Int) -> String {
        var facts = [task.boardState.rawValue.capitalized]
        if let holder = task.claimed_by, !holder.isEmpty {
            facts.append(clip(holder, 32))
        }
        let attempts = task.attempts ?? 0
        facts.append(attempts == 1 ? "1 attempt" : "\(attempts) attempts")
        return "\(clip(task.ref, 28))  \(clip(task.title, titleLimit)) · " + facts.joined(separator: " · ")
    }

    static func squadronText(_ sq: BridgeSquadron, now: Date, columns: Int,
                             expanded: Bool, includeHeader: Bool = true,
                             appearance: OverviewAppearance = .neutral) -> AttributedString {
        let taskLimit = min(taskCap, max(40, columns * 2))
        var out = AttributedString()
        if includeHeader {
            // Header: the whole line toggles expansion.
            var head = AttributedString((expanded ? "v " : "> ") + clip(sq.title, 80))
            head.font = .subheadline
            head.link = squadronURL(sq.id)
            out += head
            var facts: [String] = [sq.project]
            facts.append(sq.missionRef.flatMap { $0.isEmpty ? nil : $0 } ?? "(no Mission)")
            if let c = sq.coordinator, !c.isEmpty { facts.append("coordinator: " + clip(c, 40)) }
            if let at = sq.createdAt, !at.isEmpty {
                let age = monitorAgo(at, now: now)
                if age != "?" { facts.append("started " + age) }
            }
            out += piece("   " + facts.joined(separator: "  ") + "\n", .caption, .secondary)
            if let silent = sq.coordinatorSilent, !silent.isEmpty {
                out += piece("  " + clip(silent, 100) + "\n", .caption, StatusPalette.warn)
            }
            var counts = "  " + squadronCountsLine(sq)
            if let g = squadronGradeLine(sq) { counts += "   " + g }
            out += piece(counts + "\n", .caption, .secondary)
            if !sq.overlaps.isEmpty {
                let n = sq.overlaps.count
                out += piece("  ! \(n) overlap\(n == 1 ? "" : "s")\n", .caption, StatusPalette.warn)
            }
        }
        if includeHeader, let queue = sq.queue {
            out += piece("  " + squadronQueueStatus(queue), .caption, .secondary)
            if let action = sq.queueAction {
                out += AttributedString("  ") + link(action)
            }
            out += AttributedString("\n")
        }
        guard expanded else {
            if let stop = sq.stopAll {
                out += AttributedString("  ") + link(stop) + AttributedString("\n")
            }
            out += AttributedString("\n")
            return out
        }

        if !sq.plannedTasks.isEmpty {
            out += piece("  Task board (\(sq.plannedTasks.count))\n", .subheadline, .primary)
            for task in sq.plannedTasks.prefix(squadronMemberCap) {
                let color: Color = task.boardState == .failed ? StatusPalette.bad : .secondary
                out += piece("    " + squadronTaskLine(task, titleLimit: taskLimit) + "\n", .caption, color)
            }
            let hidden = sq.plannedTasks.count - squadronMemberCap
            if hidden > 0 {
                out += piece("    +\(hidden) more\n", .caption, .secondary)
            }
        }
        out += piece("  Members (\(sq.members.count))\n",
                     includeHeader ? .subheadline : .system(size: 13, weight: .semibold),
                     includeHeader ? .primary : appearance.heading)
        var sawInProcess = false
        for entry in sq.members.prefix(squadronMemberCap) {
            let m = entry.member
            let handle = entry.displayName.map { clip($0, 44) } ?? clip(m.id, 24)
            let who = squadronModelWord(m)
            let star = m.in_process == true ? "*" : ""
            if m.in_process == true { sawInProcess = true }
            let word = memberStatusWord(m)
            let task = m.task.flatMap { $0.isEmpty ? nil : $0 } ?? entry.run?.task ?? "no task reported"
            let tone: Color = {
                switch m.stalenessVocab {
                case .stale?: return StatusPalette.warn
                case .dead?: return StatusPalette.bad
                default: break
                }
                switch m.statusVocab {
                case .blocked, .waitingOwner: return StatusPalette.warn
                case .stopped: return StatusPalette.bad
                default: return .primary
                }
            }()
            if includeHeader {
                let line1 = "  \(m.role ?? "member")  \(handle)  \(who)\(star)  \(word)  \(clip(task, taskLimit))\n"
                out += piece(line1, .system(.caption, design: .monospaced), tone)
            } else {
                out += piece("  " + handle, .system(size: 13, weight: .semibold), appearance.primary)
                out += piece("  ·  " + word + "\n", .system(size: 11, weight: .medium),
                             appearance.dash(BridgeSquadronCard.tone(m)))
                out += piece("  " + clip(task, taskLimit) + "\n", .system(size: 13), appearance.primary)
            }
            var notes: [String] = []
            if !includeHeader { notes.append("\(m.role ?? "member") · \(who)\(star)") }
            if let heartbeat = m.heartbeat_at, monitorAgo(heartbeat, now: now) != "?" {
                notes.append("pulse " + monitorAgo(heartbeat, now: now))
            }
            if m.git_branch != nil || m.ahead != nil || m.behind != nil {
                let ahead = m.ahead ?? 0, behind = m.behind ?? 0
                notes.append("branch +\(ahead) -\(behind)" + (m.dirty == true ? " · uncommitted" : ""))
            }
            if let why = m.why, !why.isEmpty { notes.append(clip(why, 120)) }
            if m.statusVocab == .blocked, let r = m.blocked_reason, !r.isEmpty { notes.append("blocked: " + clip(r, detailCap)) }
            if let c = m.last_commit, !c.sha.isEmpty {
                var s = "last commit " + String(c.sha.prefix(7))
                if let at = c.at, !at.isEmpty, monitorAgo(at, now: now) != "?" { s += " " + monitorAgo(at, now: now) }
                notes.append(s)
            } else if m.statusVocab == .done || m.stalenessVocab == .dead {
                notes.append("no commit seen")
            }
            if let ff = m.fail_first, ["none", "claimed", "seen"].contains(ff) {
                notes.append("fail-first: " + (ff == "claimed" ? "claimed, not seen" : ff))
            }
            if let run = entry.run { notes.append("run \(run.phase)" + ((run.live ?? "").isEmpty ? "" : ": " + clip(run.live ?? "", 80))) }
            if !notes.isEmpty {
                out += piece("    " + notes.joined(separator: " · ") + "\n",
                             includeHeader ? .caption : .system(size: 11),
                             includeHeader ? .secondary : appearance.secondary)
            }
            if let grade = m.grade, !grade.label.isEmpty {
                let verified = MissionTrustStateVocab.from(grade.state) == .verified
                out += piece("    grade: " + clip(grade.label, 120) + "\n", .caption,
                             includeHeader ? (verified ? StatusPalette.good : .secondary)
                                           : (verified ? appearance.dash(.good) : appearance.secondary))
            } else if m.statusVocab == .done {
                out += piece("    grade: done (claimed)\n", .caption, .secondary)
            }
            var line = AttributedString("    ")
            for (i, a) in entry.actions.enumerated() {
                if i > 0 { line += AttributedString("  ") }
                line += link(a)
            }
            out += line + AttributedString(includeHeader ? "\n" : "\n\n")
        }
        if sq.members.count > squadronMemberCap {
            out += piece("  \(sq.members.count - squadronMemberCap) more members not shown here.\n", .caption, .secondary)
        }
        if let shared = squadronSharedFileLine(sq) {
            out += piece("  " + shared + "\n", .caption, StatusPalette.warn)
            for file in sq.overlapFiles.prefix(8) {
                var lanes = file.members.prefix(5).joined(separator: " · ")
                if file.members.count > 5 { lanes += " · +\(file.members.count - 5) more" }
                let reserved = file.reserved == true ? " (reserved)" : ""
                out += piece("    " + clip(file.path, 100) + reserved + "   " + lanes + "\n", .caption, .secondary)
            }
            if sq.overlapFiles.count > 8 {
                out += piece("    +\(sq.overlapFiles.count - 8) more files\n", .caption, .secondary)
            }
        } else {
            for o in sq.overlaps.prefix(8) {
                out += piece("  " + overlapLine(o) + "\n", .caption, StatusPalette.warn)
            }
        }
        if !sq.landingOrder.isEmpty {
            out += piece("  Suggested landing order (not a conflict check)\n", .caption, .secondary)
            for step in sq.landingOrder.prefix(squadronMemberCap) {
                let summary = "\(step.rank). \(clip(step.member, 24)) · \(step.shared_files) shared · \(clip(step.why, 100))"
                out += piece("    " + summary + "\n", .caption, step.ready ? .primary : .secondary)
            }
        }
        if sawInProcess {
            out += piece("  * runs inside the coordinator's process; usage is not split per member\n", .caption2, .secondary)
        }
        if includeHeader, let stop = sq.stopAll { out += AttributedString("  ") + link(stop) + AttributedString("  ") }
        out += link(BridgeAction(verb: .closeSquadron, targetID: sq.id, label: "Close squadron", confirm: true))
        out += AttributedString("\n")
        return out
    }
}
