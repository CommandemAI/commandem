import AppKit
import Foundation

/// In-memory index from a bare Mission id (m-xxxxxxxx) or task id (t-xxxxxxxx)
/// to the project, owning Mission and a display name. Chat and the activity feed
/// use it to link and name bare ids that agents write without a project prefix.
///
/// Fed off the render path, from the roadmap data the app already loads (the
/// board snapshot and the per-project task read), so building a document never
/// reads a file or runs a subprocess. Lock-guarded like
/// `TranscriptDoc.knownProjectNames`: written on a loader's task, read on the
/// document build thread.
enum MissionNameIndex {
    struct Entry: Equatable {
        let project: String
        /// The Mission to open. Equal to the id itself for a Mission entry.
        let missionID: String
        /// A Mission title, or the task's own title for a task id.
        let title: String
        /// Hover-card facts, additive: nil when the source did not carry them.
        var state: String? = nil
        var openTasks: Int? = nil
        var lastEvidence: String? = nil
        /// A task entry's Mission title (the card's "Task in ...").
        var missionTitle: String? = nil
    }

    private static let lock = NSLock()
    private static var entries: [String: Entry] = [:]

    static func lookup(_ id: String) -> Entry? {
        lock.lock(); defer { lock.unlock() }
        return entries[id]
    }

    /// A copy of the whole index, for one document pass (one lock per pass).
    static func snapshot() -> [String: Entry] {
        lock.lock(); defer { lock.unlock() }
        return entries
    }

    /// Replaces every Mission entry for each project present in `missions`.
    static func updateMissions(_ missions: [CommandemRoadmapBoard.Mission]) {
        var byProject: [String: [String: Entry]] = [:]
        for m in missions {
            var fresh = byProject[m.project] ?? [:]
            if let id = m.missionID, id.hasPrefix("m-") {
                let open = m.tasksTotal.map { max($0 - (m.tasksDone ?? 0), 0) }
                fresh[id] = Entry(project: m.project, missionID: id, title: m.title, state: m.status,
                                  openTasks: open, lastEvidence: m.step?.trust_label ?? m.lastComment)
            }
            byProject[m.project] = fresh
        }
        lock.lock(); defer { lock.unlock() }
        for (project, fresh) in byProject {
            entries = entries.filter { !($0.key.hasPrefix("m-") && $0.value.project == project) }
            entries.merge(fresh) { _, new in new }
        }
    }

    /// Replaces the task entries (and re-asserts the Mission entries) of one project.
    static func updateTasks(project: String, missions: [RoadmapMission]) {
        var fresh: [String: Entry] = [:]
        for m in missions {
            guard let mid = m.stableID, mid.hasPrefix("m-") else { continue }
            let open = m.tasks.map { $0.filter { $0.effectiveState == "pending" || $0.effectiveState == "ask" }.count }
            fresh[mid] = Entry(project: project, missionID: mid, title: m.title, state: m.status, openTasks: open,
                               lastEvidence: m.step?.trust_label ?? m.step?.why)
            for t in m.tasks ?? [] {
                guard let tid = t.id, tid.hasPrefix("t-") else { continue }
                fresh[tid] = Entry(project: project, missionID: mid, title: t.title, state: t.effectiveState,
                                   missionTitle: m.title)
            }
        }
        lock.lock(); defer { lock.unlock() }
        entries = entries.filter { !($0.key.hasPrefix("t-") && $0.value.project == project) }
        entries.merge(fresh) { _, new in new }
    }

    static func replaceAll(_ new: [String: Entry]) {
        lock.lock(); entries = new; lock.unlock()
    }

    /// Title as shown next to an id: one line, capped.
    static func displayTitle(_ title: String, limit: Int = 60) -> String {
        let one = title.split(whereSeparator: { $0.isNewline }).joined(separator: " ")
            .trimmingCharacters(in: .whitespaces)
        guard one.count > limit else { return one }
        return String(one.prefix(limit - 1)).trimmingCharacters(in: .whitespaces) + "\u{2026}"
    }

    /// Bare ids only: not preceded by a word character, `@`, `/` or `-` (a
    /// `<project>@m-id` ref belongs to the project-prefixed linker).
    static let bareIDPattern = try? NSRegularExpression(
        pattern: #"(?<![\w@/\-])([mt]-[0-9a-f]{8})\b"#)

    static func linkURL(_ e: Entry) -> URL? {
        let enc = e.project.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? e.project
        return URL(string: "commandem://roadmap/\(enc)/\(e.missionID)")
    }
}

extension TranscriptDoc {
    /// Links bare `m-xxxxxxxx` and `t-xxxxxxxx` ids that exist in the index to
    /// their Mission's roadmap deep link and names them: the id text stays and
    /// ` (<title>)` follows it. A task id opens its Mission and shows the task
    /// title. Unknown ids stay plain; ranges already carrying a link (including
    /// `<project>@m-id` refs) are skipped; an id inside inline code is linked and
    /// keeps its code styling, while the appended title drops it.
    static func linkBareMissionIDs(_ out: NSMutableAttributedString,
                                   index: [String: MissionNameIndex.Entry]? = nil) {
        guard let re = MissionNameIndex.bareIDPattern, out.length >= 10 else { return }
        let known = index ?? MissionNameIndex.snapshot()
        guard !known.isEmpty else { return }
        let text = out.string
        var hits: [(NSRange, MissionNameIndex.Entry)] = []
        re.enumerateMatches(in: text, range: NSRange(location: 0, length: out.length)) { m, _, _ in
            guard let m, let r = Range(m.range(at: 1), in: text),
                  let entry = known[String(text[r])],
                  out.attribute(.link, at: m.range.location, effectiveRange: nil) == nil
            else { return }
            hits.append((m.range(at: 1), entry))
        }
        // Back to front so earlier ranges stay valid while titles are inserted.
        for (range, entry) in hits.reversed() {
            guard let url = MissionNameIndex.linkURL(entry) else { continue }
            let linkAttrs: [NSAttributedString.Key: Any] = [
                .link: url,
                .foregroundColor: NSColor.linkColor,
                .underlineStyle: NSUnderlineStyle.single.rawValue,
                .underlineColor: NSColor.tertiaryLabelColor]
            let title = MissionNameIndex.displayTitle(entry.title)
            if !title.isEmpty {
                var attrs = out.attributes(at: range.location, effectiveRange: nil)
                attrs.removeValue(forKey: .backgroundColor)
                if let f = attrs[.font] as? NSFont, f.fontDescriptor.symbolicTraits.contains(.monoSpace) {
                    attrs[.font] = NSFont.systemFont(ofSize: f.pointSize)
                }
                for (k, v) in linkAttrs { attrs[k] = v }
                out.insert(NSAttributedString(string: " (\(title))", attributes: attrs),
                           at: range.location + range.length)
            }
            out.addAttributes(linkAttrs, range: range)
        }
    }
}
