import CryptoKit
import Foundation

/// Pure formatting of the supplied Go projection. No decoder, joins, urgency
/// classification, opaque-value inspection, route lookup or action authority.
enum ProjectDashboardPresentation {
    typealias Document = ProjectDashboardDocument
    typealias Snapshot = ProjectDashboardSnapshot

    /// `project` and `publication` belong to the receiving owner. Only root's
    /// existing safe navigation routes may populate `navigation`. Tracker action
    /// capability hints never populate it and never authorize Steer or Stop.
    static func make(_ snapshot: Snapshot, project: Document.Key, publication: Document.Key,
                     navigation: [Document.Section: Document.Action] = [:]) -> Document.Input {
        let sections: [Document.SectionInput] = [
            opaqueSection(.needsYou, value: snapshot.needsYou, observedAt: snapshot.observedAt,
                          project: project, navigation: navigation[.needsYou]),
            tracker(snapshot, project: project, navigation: navigation[.tracker]),
            missions(snapshot, project: project, navigation: navigation[.nowNext]),
            news(snapshot, project: project, navigation: navigation[.news]),
            health(snapshot, project: project, navigation: navigation[.health])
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
    private static func count(_ value: Int?) -> String { value.map(String.init) ?? "Unknown" }
    private static func source(status: Snapshot.SourceStatus, asOf: String?, reason: String,
                               observedAt: String) -> String {
        "Source status: \(value(status.rawValue, limit: 64))\n"
            + "Source as of: \(value(asOf, limit: 64))\n"
            + "Collection observed at: \(value(observedAt, limit: 64)) (collection time only)\n"
            + "Source reason: \(value(reason, limit: 160))"
    }
    private static func coverage(shown: Int, supplied: Int, hasMore: Bool) -> String {
        var text = "Displaying \(shown) of \(supplied) supplied rows."
        if hasMore { text += " Source reports additional rows beyond this response; total is unknown." }
        if shown < supplied { text += " Remaining supplied rows are outside this summary." }
        return text
    }
    private static func metadata(_ text: String, project: Document.Key,
                                 section: Document.Section) -> Document.Block {
        Document.Block(id: key(project: project, section: section, kind: "local", supplied: "source-summary"),
                       text: text, role: .secondary)
    }
    private static func appendNavigation(_ action: Document.Action?, to blocks: inout [Document.Block],
                                         project: Document.Key, section: Document.Section) {
        guard let action else { return }
        blocks.append(Document.Block(id: key(project: project, section: section, kind: "local", supplied: "navigation"),
                                     text: "Open the existing detailed destination", role: .secondary, action: action))
    }
    private static func opaqueSection(_ section: Document.Section, value sectionValue: Snapshot.Section<Snapshot.OpaqueValue>,
                                      observedAt: String, project: Document.Key,
                                      navigation: Document.Action?) -> Document.SectionInput {
        var text = source(status: sectionValue.status, asOf: sectionValue.asOf,
                          reason: sectionValue.reason, observedAt: observedAt)
        // No populated row schema is published in the draft. Presence is not
        // absence, and unavailable [] never means no work or no unread updates.
        if !sectionValue.rows.isEmpty {
            text += "\n\(sectionValue.rows.count) supplied records are not displayed: row details are unsupported by this adapter."
        } else { text += "\nNo supported row detail is displayed; this is not an all-clear." }
        if sectionValue.hasMore { text += "\nSource reports more records; lifetime total is unknown." }
        var blocks = [metadata(text, project: project, section: section)]
        appendNavigation(navigation, to: &blocks, project: project, section: section)
        return Document.SectionInput(section: section, blocks: blocks)
    }
    private static func tracker(_ snapshot: Snapshot, project: Document.Key,
                                navigation: Document.Action?) -> Document.SectionInput {
        let section = Document.Section.tracker
        let availableRows = section.limit - 1 - (navigation == nil ? 0 : 1)
        let rows = Array(snapshot.tracker.rows.prefix(availableRows))
        let slots = snapshot.accountSlots
        let usage = snapshot.usage
        var text = source(status: snapshot.tracker.status, asOf: snapshot.tracker.asOf,
                          reason: snapshot.tracker.reason, observedAt: snapshot.observedAt)
        text += "\nAccount slots: used \(count(slots.used)); limit \(count(slots.limit))"
        text += "\nAccount-slot source: \(value(slots.status.rawValue, limit: 48)); \(value(slots.reason, limit: 48))"
        text += "\nUsage source: \(value(usage.status.rawValue, limit: 48)); as of \(value(usage.asOf, limit: 64)); \(value(usage.reason, limit: 48))"
        if !usage.rows.isEmpty { text += "\nUsage details unsupported: \(usage.rows.count) supplied records are not displayed." }
        if usage.hasMore { text += "\nUsage source reports more records; total is unknown." }
        text += "\n" + coverage(shown: rows.count, supplied: snapshot.tracker.rows.count, hasMore: snapshot.tracker.hasMore)
        var blocks = [metadata(text, project: project, section: section)]
        for row in rows {
            var body = "Record kind: \(value(row.kind, limit: 32))\nAgent: \(value(row.agent, limit: 32))\nObserved model: \(value(row.model, limit: 32))"
            body += "\nAccount: \(value(row.account, limit: 32))\nReported state: \(value(row.state, limit: 32))"
            body += row.liveVerified
                ? "\nLiveness verification reported: true (not independently checked by this view)"
                : "\nLiveness: Unverified (source reports false)"
            body += "\nReported current task: \(value(row.currentTask, limit: 512))"
            body += "\nStored task label (not execution evidence): \(value(row.recordedTask, limit: 512))"
            if let last = row.lastCompleted {
                // Go supplied this association. Do not search runs/receipts or reuse
                // the recorded completed task as current/queued work.
                body += "\nLast completed task: \(value(last.task, limit: 512))"
                body += "\nCompleted run: \(value(last.runID, limit: 32)); finished: \(value(last.finishedAt, limit: 32))"
                body += "\nCompletion reason: \(value(last.reason, limit: 32))"
            } else { body += "\nLast completed task: Unknown (not supplied)" }
            let taskFields = [row.currentTask, row.recordedTask, row.lastCompleted?.task]
            if taskFields.contains(where: { ($0?.utf8.prefix(513).count ?? 0) > 512 }) {
                body += "\nTask text is an excerpt; full stored descriptions are not shown."
            }
            body += "\nOpen source hint: \(row.actions.open.available ? "available" : "unavailable"); \(value(row.actions.open.reason, limit: 32))"
            body += "\nSteer — Unavailable: exact native route and authority are not bound. Source hint: "
                + (row.actions.steer.available ? "available" : "unavailable") + "; " + value(row.actions.steer.reason, limit: 32)
            body += "\nStop — Unavailable: exact native route and authority are not bound. Source hint: "
                + (row.actions.stop.available ? "available" : "unavailable") + "; " + value(row.actions.stop.reason, limit: 32)
            blocks.append(Document.Block(id: key(project: project, section: section, kind: "row", supplied: row.id),
                                         text: body, role: .body))
        }
        appendNavigation(navigation, to: &blocks, project: project, section: section)
        return Document.SectionInput(section: section, blocks: blocks)
    }
    private static func missions(_ snapshot: Snapshot, project: Document.Key,
                                 navigation: Document.Action?) -> Document.SectionInput {
        let section = Document.Section.nowNext
        let limit = section.limit - 1 - (navigation == nil ? 0 : 1)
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
        let shownNow = rows.filter { $0.status == "now" }.count
        let shownNext = rows.filter { $0.status == "next" }.count
        let suppliedNow = supplied.filter { $0.status == "now" }.count
        let suppliedNext = supplied.filter { $0.status == "next" }.count
        let text = source(status: snapshot.missions.status, asOf: snapshot.missions.asOf,
                          reason: snapshot.missions.reason, observedAt: snapshot.observedAt)
            + "\n" + coverage(shown: rows.count, supplied: supplied.count, hasMore: snapshot.missions.hasMore)
            + "\nNow summary: \(shownNow) of \(suppliedNow) supplied rows; Next summary: \(shownNext) of \(suppliedNext) supplied rows."
            + " Bounded summary; no complete Next-list claim."
        var blocks = [metadata(text, project: project, section: section)]
        for row in rows {
            let body = "Mission: \(value(row.title, limit: 512))\nReported status: \(value(row.status))"
                + "\nReported progress: \(row.done)/\(row.total)\nSaved roadmap intent; not execution evidence."
            blocks.append(Document.Block(id: key(project: project, section: section, kind: "row", supplied: row.id),
                                         text: body, role: .body))
        }
        appendNavigation(navigation, to: &blocks, project: project, section: section)
        return Document.SectionInput(section: section, blocks: blocks)
    }
    private static func news(_ snapshot: Snapshot, project: Document.Key,
                             navigation: Document.Action?) -> Document.SectionInput {
        let section = Document.Section.news
        let limit = section.limit - 1 - (navigation == nil ? 0 : 1)
        let rows = Array(snapshot.news.rows.prefix(limit))
        let text = source(status: snapshot.news.status, asOf: snapshot.news.asOf,
                          reason: snapshot.news.reason, observedAt: snapshot.observedAt)
            + "\n" + coverage(shown: rows.count, supplied: snapshot.news.rows.count, hasMore: snapshot.news.hasMore)
            + "\nSaved source updates; display does not acknowledge seen or establish unread totals."
        var blocks = [metadata(text, project: project, section: section)]
        for row in rows {
            let body = "Update: \(value(row.title, limit: 512))\nReported kind: \(value(row.kind, limit: 64))"
                + "\nSource timestamp: \(value(row.ts, limit: 64)); reported project: \(value(row.project, limit: 64))"
                + "\nDetail: \(value(row.detail, limit: 256))"
            // Equal source event IDs remain equal/ambiguous presentation keys.
            // No occurrence token, index identity, URL route or seen fact is minted.
            blocks.append(Document.Block(id: key(project: project, section: section, kind: "row", supplied: row.id),
                                         text: body, role: .body))
        }
        appendNavigation(navigation, to: &blocks, project: project, section: section)
        return Document.SectionInput(section: section, blocks: blocks)
    }
    private static func health(_ snapshot: Snapshot, project: Document.Key,
                               navigation: Document.Action?) -> Document.SectionInput {
        let section = Document.Section.health
        var text = source(status: snapshot.health.status, asOf: snapshot.health.asOf,
                          reason: snapshot.health.reason, observedAt: snapshot.observedAt)
        let sourceKeys = snapshot.sources.keys.sorted()
        for name in sourceKeys.prefix(2) {
            guard let fact = snapshot.sources[name] else { continue }
            text += "\nSource \(value(name, limit: 32)): \(value(fact.status.rawValue, limit: 32)); as of \(value(fact.asOf, limit: 48)); \(value(fact.reason, limit: 80))"
        }
        if sourceKeys.count > 2 { text += "\nAdditional supplied source entries are not displayed." }
        var details = "Saved observations only; this does not establish current healthy status."
        if let facts = snapshot.health.project {
            if let git = facts.git {
                details += "\nSaved Git branch: \(value(git.branch, limit: 64)); dirty: \(git.dirty); ahead: \(git.ahead); behind: \(git.behind)"
                details += "\nGit fetched as of: \(value(git.fetchedAt, limit: 64)); dirty file count: \(count(git.dirtyFileCount))"
            } else { details += "\nSaved Git observation: Unknown (not supplied)" }
            if let monitor = facts.monitor {
                details += "\nSaved monitor status: \(value(monitor.status, limit: 64)); checked as of: \(value(monitor.lastChecked, limit: 64))"
                details += "\nSaved monitor latency ms: \(monitor.latencyMS.map(String.init) ?? "Unknown")"
            } else { details += "\nSaved monitor observation: Unknown (not supplied)" }
            details += "\nSaved last action: \(value(facts.lastAction, limit: 96)); as of: \(value(facts.lastActionTime, limit: 64))"
            details += "\nReported workbenches: \(facts.workbenchCount) (not occupied agent slots)"
        } else { details += "\nSaved health observation details not supplied; health is unknown." }
        for limitation in snapshot.limits.prefix(3) { details += "\nSource limit: " + value(limitation, limit: 80) }
        if snapshot.limits.count > 3 { details += "\nAdditional supplied source limits are not displayed." }
        var blocks = [metadata(text, project: project, section: section),
                      Document.Block(id: key(project: project, section: section, kind: "local", supplied: "saved-details"),
                                     text: details, role: .secondary)]
        appendNavigation(navigation, to: &blocks, project: project, section: section)
        return Document.SectionInput(section: section, blocks: blocks)
    }
}
