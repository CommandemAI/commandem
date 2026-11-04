import CryptoKit
import Foundation

/// Pure formatting of the supplied Go projection. No decoder, joins, urgency
/// classification, opaque-value inspection, route lookup or action authority.
///
/// Voice: truthful but quiet. A healthy source says at most "Updated 5m ago";
/// a stale, partial, missing or unavailable source says so in plain language
/// and keeps the supplied reason. Limitations that stay true of healthy data
/// (rows are stored records, not proof of running work) are one short line.
enum ProjectDashboardPresentation {
    typealias Document = ProjectDashboardDocument
    typealias Snapshot = ProjectDashboardSnapshot

    /// `project` and `publication` belong to the receiving owner. Only root's
    /// existing safe navigation routes may populate `navigation`. Tracker action
    /// capability hints never populate it and never authorize Steer or Stop.
    /// `now` only phrases relative ages ("Updated 5m ago"); it grants nothing.
    static func make(_ snapshot: Snapshot, project: Document.Key, publication: Document.Key,
                     navigation: [Document.Section: Document.Action] = [:],
                     now: Date = Date()) -> Document.Input {
        let sections: [Document.SectionInput] = [
            needsYou(snapshot, project: project, navigation: navigation[.needsYou], now: now),
            tracker(snapshot, project: project, navigation: navigation[.tracker], now: now),
            missions(snapshot, project: project, navigation: navigation[.nowNext], now: now),
            news(snapshot, project: project, navigation: navigation[.news], now: now),
            health(snapshot, project: project, navigation: navigation[.health], now: now)
        ]
        return Document.Input(project: project, publication: publication, sections: sections)
    }

    /// Presentation range key only, never a new lane/run/news identity. Exact
    /// byte framing distinguishes separators and Unicode canonical equivalents.
    /// Duplicate supplied IDs produce the SAME key; the document refuses them.
    private static func key(project: Document.Key, section: Document.Section,
                            kind: String, supplied: String) -> Document.Key {
        guard project.usable, !supplied.isEmpty, supplied.utf8.count <= 256 else { return .init("") }
        var payload = Data()
        for part in [Data("dashboard-presentation-v1".utf8), project.bytes,
                     Data(section.rawValue.utf8), Data(kind.utf8), Data(supplied.utf8)] {
            var length = UInt64(part.count).bigEndian
            withUnsafeBytes(of: &length) { payload.append(contentsOf: $0) }
            payload.append(part)
        }
        let digest = SHA256.hash(data: payload).map { String(format: "%02x", $0) }.joined()
        return .init("presentation-" + digest)
    }

    private static func bounded(_ value: String, limit: Int = 256) -> String {
        var out = "", used = 0
        for scalar in value.unicodeScalars {
            let n = scalar.value
            let bytes = n <= 0x7F ? 1 : n <= 0x7FF ? 2 : n <= 0xFFFF ? 3 : 4
            guard used + bytes <= limit else { out.append("…"); break }
            used += bytes
            if n == 0 || (n < 32 && n != 10 && n != 9) { out.append(" ") }
            else { out.unicodeScalars.append(scalar) }
        }
        return out
    }
    private static func value(_ text: String?, limit: Int = 128) -> String {
        guard let text, !text.isEmpty else { return "Unknown (not supplied)" }
        return bounded(text, limit: limit)
    }
    private static func present(_ text: String?, limit: Int = 128) -> String? {
        guard let text, !text.isEmpty else { return nil }
        return bounded(text, limit: limit)
    }
    private static func count(_ value: Int?) -> String { value.map(String.init) ?? "Unknown" }

    // MARK: Time and source voice

    private static func parse(_ text: String?) -> Date? {
        guard let text else { return nil }
        let withFraction = ISO8601DateFormatter()
        withFraction.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let d = withFraction.date(from: text) { return d }
        return ISO8601DateFormatter().date(from: text)
    }
    /// "5m ago" style age; nil when the supplied time does not parse.
    static func age(_ text: String?, now: Date) -> String? {
        guard let date = parse(text) else { return nil }
        let s = max(0, Int(now.timeIntervalSince(date)))
        if s < 60 { return "just now" }
        if s < 3600 { return "\(s / 60)m ago" }
        if s < 86_400 { return "\(s / 3600)h ago" }
        return "\(s / 86_400)d ago"
    }
    /// Where a time is shown for a reader: a short date or the supplied text.
    private static func when(_ text: String?, now: Date) -> String {
        if let a = age(text, now: now) { return a }
        return value(text, limit: 32)
    }

    struct Note { let text: String; let problem: Bool }

    /// Nil never means "hidden limitation": it is returned only for a source
    /// that reports available. Everything else gets a plain-language line that
    /// keeps the supplied reason and says what to do.
    static func sourceNote(status: Snapshot.SourceStatus, asOf: String?, reason: String, now: Date) -> Note? {
        let why = bounded(reason, limit: 160)
        let ago = age(asOf, now: now)
        let raw = present(asOf, limit: 48)
        let last = ago.map { " Last updated \($0)." } ?? raw.map { " Last updated \($0)." } ?? ""
        switch status.rawValue {
        case "available":
            return nil // The header carries one "Updated" line; a healthy section adds nothing.
        case "stale":
            return Note(text: "Saved data that may be out of date.\(last) \(why) Refresh to update.", problem: true)
        case "missing":
            return Note(text: "Nothing has been saved for this yet. \(why)", problem: true)
        case "invalid":
            return Note(text: "Saved data could not be read. \(why) Open the detailed view to check.", problem: true)
        case "unavailable":
            return Note(text: "Not available. \(why)", problem: true)
        case "partial":
            return Note(text: "Partly available. \(why)", problem: true)
        default:
            return Note(text: "Source state not recognized (\(bounded(status.rawValue, limit: 32))). \(why)", problem: true)
        }
    }
    // MARK: When this view read, and when a section's source last changed

    /// File modification time is weak evidence: it says when a store last changed, not
    /// that its contents are current, and a quiet project's old time is not a problem.
    /// So nothing here is called fresh, and age is only said per section.
    private static func latestChange(_ snapshot: Snapshot, _ names: [String]) -> Date? {
        names.compactMap { name -> Date? in
            guard let s = snapshot.sources[name], s.status.isAvailable || s.status.rawValue == "stale" else { return nil }
            return parse(s.asOf)
        }.max()
    }
    private static func trackerSources(_ snapshot: Snapshot) -> Date? { latestChange(snapshot, ["lanes", "runs", "receipts"]) }
    /// Said only when the section's source last changed more than an hour ago.
    private static func changedNote(_ own: Date?, snapshot: Snapshot, now: Date) -> String {
        guard let own, now.timeIntervalSince(own) > 3600,
              let a = age(ISO8601DateFormatter().string(from: own), now: now) else { return "" }
        return "Last changed \(a)"
    }
    /// Header line: when THIS VIEW read its sources (the collection time), plus a plain
    /// note if health is not healthy.
    static func headerLine(_ snapshot: Snapshot, now: Date) -> String? {
        var parts: [String] = []
        if let a = age(snapshot.observedAt, now: now) { parts.append(a == "just now" ? "Read just now" : "Read \(a)") }
        switch snapshot.health.status.rawValue {
        case "available": break
        case "stale": parts.append("health may be out of date")
        case "missing": parts.append("no saved health yet")
        default: parts.append("health \(bounded(snapshot.health.status.rawValue, limit: 32))")
        }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    private static func coverage(shown: Int, supplied: Int, hasMore: Bool, destination: String) -> String? {
        guard hasMore || shown < supplied else { return nil }
        return "Showing \(shown) of \(supplied)\(hasMore ? "+" : ""). Open \(destination) for all."
    }
    /// Nil when there is nothing to say: quiet sections carry no note block.
    private static func metadata(_ lines: [String], problem: Bool, project: Document.Key,
                                 section: Document.Section) -> Document.Block? {
        let text = lines.filter { !$0.isEmpty }.joined(separator: "\n")
        guard !text.isEmpty else { return nil }
        return Document.Block(id: key(project: project, section: section, kind: "local", supplied: "source-summary"),
                       text: text, role: problem ? .warning : .secondary)
    }
    private static func appendNavigation(_ action: Document.Action?, to blocks: inout [Document.Block],
                                         project: Document.Key, section: Document.Section) {
        // A destination that cannot open says nothing here; the section text already
        // says what to do. An openable one is just its link.
        guard let action, action.enabled else { return }
        blocks.append(Document.Block(id: key(project: project, section: section, kind: "local", supplied: "navigation"),
                                     text: "", role: .secondary, action: action))
    }

    // MARK: Sections

    private static func needsYou(_ snapshot: Snapshot, project: Document.Key,
                                 navigation: Document.Action?, now: Date) -> Document.SectionInput {
        let section = Document.Section.needsYou
        let value = snapshot.needsYou
        var blocks: [Document.Block] = []
        var rows: [(title: String, detail: String, id: String)] = []
        let avail = section.limit - 1 - (navigation?.enabled == true ? 1 : 0)
        let rowRoom = value.rows.count > avail ? avail - 1 : avail
        for row in value.rows.prefix(max(0, rowRoom)) {
            guard case .object(let o) = row, case .string(let title)? = o["title"] else { continue }
            var detail = ""
            if case .string(let kind)? = o["kind"] { detail = bounded(kind, limit: 24) }
            if case .string(let d)? = o["detail"], !d.isEmpty { detail += (detail.isEmpty ? "" : " · ") + bounded(d, limit: 160) }
            var id = ""
            if case .string(let r)? = o["ref"] { id = r }
            rows.append((bounded(title, limit: 200), detail, id))
        }
        let parsedAll = rows.count == min(value.rows.count, max(0, rowRoom))
        if value.status.isAvailable && rows.isEmpty && value.rows.isEmpty {
            // A clear result reads as clear. Its reason names what was read.
            blocks.append(contentsOf: metadata([bounded(value.reason, limit: 240), changedNote(parse(value.asOf), snapshot: snapshot, now: now)],
                problem: false, project: project, section: section).map { [$0] } ?? [])
        } else if (value.status.isAvailable || value.status.rawValue == "partial") && parsedAll {
            let partialNote = value.status.rawValue == "partial"
                ? sourceNote(status: value.status, asOf: value.asOf, reason: value.reason, now: now)?.text ?? "" : bounded(value.reason, limit: 240)
            blocks.append(contentsOf: metadata([partialNote, changedNote(parse(value.asOf), snapshot: snapshot, now: now)],
                problem: value.status.rawValue == "partial", project: project, section: section).map { [$0] } ?? [])
            for r in rows {
                blocks.append(Document.Block(id: key(project: project, section: section, kind: "row", supplied: r.id),
                                             text: r.title + (r.detail.isEmpty ? "" : "\n" + r.detail),
                                             role: .body, emphasizeFirstLine: true))
            }
            if value.hasMore || value.rows.count > rows.count {
                blocks.append(Document.Block(id: key(project: project, section: section, kind: "local", supplied: "more"),
                                             text: value.rows.count > rows.count ? "\(value.rows.count - rows.count) more. Open Inbox." : "More are waiting. Open Inbox.", role: .secondary))
            }
        } else {
            var lines = [sourceNote(status: value.status, asOf: value.asOf, reason: value.reason, now: now)?.text ?? ""]
            if !value.rows.isEmpty { lines.append("\(value.rows.count) supplied records could not be shown here. Open Inbox.") }
            else { lines.append("Empty here is not an all-clear. Open Inbox to check.") }
            blocks.append(contentsOf: metadata(lines, problem: true, project: project, section: section).map { [$0] } ?? [])
        }
        appendNavigation(navigation, to: &blocks, project: project, section: section)
        return Document.SectionInput(section: section, blocks: blocks)
    }

    private static func slotsLines(_ snapshot: Snapshot) -> [String] {
        let slots = snapshot.accountSlots, usage = snapshot.usage
        var lines: [String] = []
        let slotsUnknown = slots.used == nil && slots.limit == nil
        if slotsUnknown && !usage.status.isAvailable {
            // Verified 2026-11-03: no account-bound limit, lane count or usage is recorded anywhere.
            lines.append("Per-account limits and usage aren't tracked yet.")
        } else {
            if slotsUnknown { lines.append("Per-account lane limits aren't tracked yet.") }
            else {
                lines.append("Account slots: used \(count(slots.used)); limit \(count(slots.limit))")
                if !slots.status.isAvailable { lines.append("Account-slot source: \(value(slots.status.rawValue, limit: 48)); \(value(slots.reason, limit: 120))") }
            }
            if usage.status.isAvailable {
                if !usage.rows.isEmpty { lines.append("Usage details unsupported: \(usage.rows.count) supplied records are not displayed.") }
            } else { lines.append("Per-account usage isn't tracked yet.") }
        }
        if usage.hasMore { lines.append("Usage source reports more records; total is unknown.") }
        return lines
    }

    /// A task as a title: stored prompts often start "TASK:" or "TASK WIN-1:".
    private static func taskTitle(_ text: String, limit: Int = 512) -> String {
        var t = text
        // Only the generated, upper-case shape; a real title like "Goal: x" is kept.
        if let r = t.range(of: #"^TASK\b[^\n:]{0,48}:\s*"#, options: .regularExpression) {
            t.removeSubrange(r)
        }
        return bounded(t, limit: limit)
    }

    private static func tracker(_ snapshot: Snapshot, project: Document.Key,
                                navigation: Document.Action?, now: Date) -> Document.SectionInput {
        let section = Document.Section.tracker
        let availableRows = section.limit - 1 - (navigation?.enabled == true ? 1 : 0)
        let rows = Array(snapshot.tracker.rows.prefix(availableRows))
        let note = sourceNote(status: snapshot.tracker.status, asOf: snapshot.tracker.asOf,
                              reason: snapshot.tracker.reason, now: now)
        var lines: [String] = []
        if let note { lines.append(note.text) }
        let ch = changedNote(trackerSources(snapshot), snapshot: snapshot, now: now)
        if !ch.isEmpty { lines.append(ch) }
        if snapshot.tracker.status.isAvailable || snapshot.tracker.status.rawValue == "stale" {
            // One statement of the limitation, instead of a repeat under every row.
            lines.append("These are saved records, not live status. To control a lane, open its chat.")
        }
        lines += slotsLines(snapshot)
        if let c = coverage(shown: rows.count, supplied: snapshot.tracker.rows.count, hasMore: snapshot.tracker.hasMore, destination: "the full lane list") { lines.append(c) }
        var blocks: [Document.Block] = metadata(lines, problem: note?.problem ?? false, project: project, section: section).map { [$0] } ?? []
        // Task-less rows with identical kind, agent, model, account, state and
        // live flag say the same thing; they collapse into one counted line at
        // the first member's position. The cap above already counted records, so
        // this only shortens the display. A row with a task is never merged.
        func taskText(_ row: Snapshot.TrackerRow) -> String? {
            present(row.currentTask, limit: 512) ?? present(row.recordedTask, limit: 512)
                ?? present(row.lastCompleted?.task, limit: 512)
        }
        func factsFor(_ row: Snapshot.TrackerRow) -> [String] {
            let kind = bounded(row.kind, limit: 32)
            var facts = [kind.isEmpty ? "Record" : kind.prefix(1).uppercased() + kind.dropFirst()]
            facts.append(present(row.agent, limit: 32) ?? "unknown agent")
            if let m = present(row.model, limit: 32) { facts.append(m) }
            if let a = present(row.account, limit: 32) { facts.append("account \(a)") }
            return facts
        }
        var emptyCounts: [String: Int] = [:]
        func emptyKey(_ row: Snapshot.TrackerRow) -> String {
            (factsFor(row) + [value(row.state, limit: 32), row.liveVerified ? "live" : "saved"]).joined(separator: "\u{1F}")
        }
        for row in rows where taskText(row) == nil { emptyCounts[emptyKey(row), default: 0] += 1 }
        var emitted: Set<String> = []
        for row in rows {
            var facts = factsFor(row)
            let state = value(row.state, limit: 32)
            let task = taskText(row)
            let rowKey = key(project: project, section: section, kind: "row", supplied: row.id)
            guard let task else {
                let k = emptyKey(row)
                let n = emptyCounts[k] ?? 1
                if n > 1 {
                    guard emitted.insert(k).inserted else { continue }
                    // "4 Claude lanes": plural of the kind word, agent capitalised.
                    var head = facts
                    let kindWord = head.removeFirst().lowercased()
                    let agent = head.isEmpty ? "unknown agent" : head.removeFirst()
                    let agentWord = agent.prefix(1).uppercased() + agent.dropFirst()
                    var line = (["\(n) \(agentWord) \(kindWord)s"] + head).joined(separator: " · ") + " · state \(state) · no task recorded"
                    if row.liveVerified { line += " · live status reported (not independently checked)" }
                    // A group in a state that needs a look must not read as a quiet row.
                    let needsLook = ["stalled", "blocked"].contains(row.state.lowercased())
                    blocks.append(Document.Block(id: key(project: project, section: section, kind: "row", supplied: "group-" + row.id),
                                                 text: line, role: needsLook ? .warning : .secondary))
                    continue
                }
                var line = facts.joined(separator: " · ") + " · \(state) · no task recorded"
                if row.liveVerified { line += " · live status reported (not independently checked)" }
                blocks.append(Document.Block(id: rowKey, text: line, role: .secondary))
                continue
            }
            if row.currentTask != nil { facts.append("in progress (\(state))") }
            else if let last = row.lastCompleted {
                facts.append("\(state) \(when(last.finishedAt, now: now))")
                facts.append(value(last.reason, limit: 32))
            } else { facts.append(state) }
            var body = taskTitle(task) + "\n" + facts.joined(separator: " · ")
            // Shown only when it differs from the title.
            if let last = row.lastCompleted, let lt = present(last.task, limit: 512),
               taskTitle(lt) != taskTitle(task), row.currentTask != nil || row.recordedTask != nil {
                body += "\nLast completed: \(taskTitle(lt))"
            }
            if row.currentTask != nil, let rt = present(row.recordedTask, limit: 512), taskTitle(rt) != taskTitle(task) {
                body += "\nStored label: \(taskTitle(rt))"
            }
            let taskFields = [row.currentTask, row.recordedTask, row.lastCompleted?.task]
            if taskFields.contains(where: { ($0?.utf8.prefix(513).count ?? 0) > 512 }) {
                body += "\nTask text is an excerpt; full stored descriptions are not shown."
            }
            // A per-row note only where this row departs from the section rule.
            if row.liveVerified { body += "\nLive status reported (not independently checked by this view)." }
            else if row.currentTask == nil && row.lastCompleted == nil && row.recordedTask != nil {
                body += "\nStored task label only; not evidence this work ran."
            }
            blocks.append(Document.Block(id: rowKey, text: body, role: .body, emphasizeFirstLine: true))
        }
        appendNavigation(navigation, to: &blocks, project: project, section: section)
        return Document.SectionInput(section: section, blocks: blocks)
    }
    private static func missions(_ snapshot: Snapshot, project: Document.Key,
                                 navigation: Document.Action?, now: Date) -> Document.SectionInput {
        let section = Document.Section.nowNext
        let limit = section.limit - 1 - (navigation?.enabled == true ? 1 : 0)
        let supplied = snapshot.missions.rows
        var selected: Set<Int> = []
        // Display grouping only. Preserve supplied order within the selected
        // subsequence while reserving one slot for each supplied Now/Next group.
        for status in ["now", "next"] {
            if selected.count < limit, let index = supplied.firstIndex(where: { $0.status == status }) {
                selected.insert(index)
            }
        }
        for index in supplied.indices where selected.count < limit { selected.insert(index) }
        let rows = supplied.enumerated().filter { selected.contains($0.offset) }.map(\.element)
        let note = sourceNote(status: snapshot.missions.status, asOf: snapshot.missions.asOf,
                              reason: snapshot.missions.reason, now: now)
        var lines: [String] = []
        if let note { lines.append(note.text) }
        let ch = changedNote(parse(snapshot.missions.asOf), snapshot: snapshot, now: now)
        if !ch.isEmpty { lines.append(ch) }
        if let c = coverage(shown: rows.count, supplied: supplied.count, hasMore: snapshot.missions.hasMore, destination: "Missions") { lines.append(c) }
        if rows.isEmpty && !(note?.problem ?? false) { lines.append("Nothing planned yet.") }
        var blocks: [Document.Block] = metadata(lines, problem: note?.problem ?? false, project: project, section: section).map { [$0] } ?? []
        for row in rows {
            let status = value(row.status)
            let body = "\(value(row.title, limit: 512))\n\(status.prefix(1).uppercased() + status.dropFirst())\(row.total == 0 && row.done == 0 ? "" : " · \(row.done) of \(row.total) tasks done")"
            blocks.append(Document.Block(id: key(project: project, section: section, kind: "row", supplied: row.id),
                                         text: body, role: .body, emphasizeFirstLine: true))
        }
        appendNavigation(navigation, to: &blocks, project: project, section: section)
        return Document.SectionInput(section: section, blocks: blocks)
    }
    private static func news(_ snapshot: Snapshot, project: Document.Key,
                             navigation: Document.Action?, now: Date) -> Document.SectionInput {
        let section = Document.Section.news
        let limit = section.limit - 1 - (navigation?.enabled == true ? 1 : 0)
        let rows = Array(snapshot.news.rows.prefix(limit))
        let note = sourceNote(status: snapshot.news.status, asOf: snapshot.news.asOf,
                              reason: snapshot.news.reason, now: now)
        var lines: [String] = []
        if let note { lines.append(note.text) }
        if !snapshot.news.status.isAvailable && snapshot.news.rows.isEmpty { lines.append("Empty here is not an all-clear.") }
        if let c = coverage(shown: rows.count, supplied: snapshot.news.rows.count, hasMore: snapshot.news.hasMore, destination: "News") { lines.append(c) }
        if rows.isEmpty && snapshot.news.status.isAvailable { lines.append("No recent activity.") }
        var blocks: [Document.Block] = metadata(lines, problem: note?.problem ?? false, project: project, section: section).map { [$0] } ?? []
        for row in rows {
            var body = "\(value(row.title, limit: 512))\n\(value(row.kind, limit: 64)) · \(when(row.ts, now: now))"
            if row.project != snapshot.project.name, let p = present(row.project, limit: 64) { body += " · \(p)" }
            if let d = present(row.detail, limit: 256) {
                // A short detail (a hash) joins the detail line; prose gets its own.
                body += d.count <= 24 ? " · \(d)" : "\n\(d)"
            }
            // Equal source event IDs remain equal/ambiguous presentation keys.
            // No occurrence token, index identity, URL route or seen fact is minted.
            blocks.append(Document.Block(id: key(project: project, section: section, kind: "row", supplied: row.id),
                                         text: body, role: .body, emphasizeFirstLine: true))
        }
        appendNavigation(navigation, to: &blocks, project: project, section: section)
        return Document.SectionInput(section: section, blocks: blocks)
    }
    private static func health(_ snapshot: Snapshot, project: Document.Key,
                               navigation: Document.Action?, now: Date) -> Document.SectionInput {
        let section = Document.Section.health
        let note = sourceNote(status: snapshot.health.status, asOf: snapshot.health.asOf,
                              reason: snapshot.health.reason, now: now)
        var lines: [String] = []
        if let note { lines.append(note.text) }
        let ch = changedNote(parse(snapshot.health.asOf), snapshot: snapshot, now: now)
        if !ch.isEmpty { lines.append(ch) }
        // Only sources with something to say; healthy sources stay quiet.
        var problem = note?.problem ?? false
        let sourceKeys = snapshot.sources.keys.sorted()
        var listed = 0
        for name in sourceKeys {
            guard let fact = snapshot.sources[name], let n = sourceNote(status: fact.status, asOf: fact.asOf, reason: fact.reason, now: now), n.problem else { continue }
            guard listed < 2 else { lines.append("Additional source notes are not displayed."); break }
            lines.append("Source \(value(name, limit: 32)): \(n.text)")
            problem = true; listed += 1
        }
        // Plain facts; the header already says these are saved records.
        var details: [String] = []
        if let facts = snapshot.health.project {
            if let git = facts.git {
                var parts = [value(git.branch, limit: 64)]
                if git.dirty {
                    parts.append(git.dirtyFileCount.map { "\($0) uncommitted" } ?? "uncommitted changes")
                } else { parts.append("clean") }
                if git.ahead == 0 && git.behind == 0 {
                    parts.append(present(git.fetchedAt, limit: 64) == nil ? "no fetch recorded" : "up to date with origin")
                } else {
                    var d: [String] = []
                    if git.ahead > 0 { d.append("\(git.ahead) ahead") }
                    if git.behind > 0 { d.append("\(git.behind) behind") }
                    parts.append(d.joined(separator: ", ") + " origin")
                }
                if let f = present(git.fetchedAt, limit: 64) { parts.append("fetched \(when(f, now: now))") }
                details.append(parts.joined(separator: " · "))
            } else { details.append("No saved Git state.") }
            if let monitor = facts.monitor {
                var m = "Monitor: \(value(monitor.status, limit: 32))"
                if let c = present(monitor.lastChecked, limit: 64) { m += " · checked \(when(c, now: now))" }
                if let l = monitor.latencyMS { m += " · \(l) ms" }
                details.append(m)
            }
            if let act = present(facts.lastAction, limit: 96) {
                var l = "Last check: \(act)"
                if let t = present(facts.lastActionTime, limit: 64) { l += " · \(when(t, now: now))" }
                details.append(l)
            }
            if facts.workbenchCount > 0 { details.append("\(facts.workbenchCount) workbenches (not occupied agent slots)") }
        } else { details.append("No saved health details yet.") }
        var blocks = (metadata(lines, problem: problem, project: project, section: section).map { [$0] } ?? []) + [
                      Document.Block(id: key(project: project, section: section, kind: "local", supplied: "saved-details"),
                                     text: details.joined(separator: "\n"), role: .body)]
        appendNavigation(navigation, to: &blocks, project: project, section: section)
        return Document.SectionInput(section: section, blocks: blocks)
    }
}
