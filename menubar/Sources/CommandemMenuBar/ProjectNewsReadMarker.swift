import AppKit
import Observation
import ProjectNewsContract
import Foundation

/// "Since you last looked" tracking for the Roadmap's News tab (Phase B,
/// Mission: m-6719091c, committee audit follow-up). The News tab label gets
/// a badge count ("News 3") of non-maintenance items newer than the last
/// time the user actually VIEWED the tab, and the news document itself
/// shows a divider at that same point.
///
/// Mirrors ChatLastRead's pattern exactly (ChatPrefs.swift): one key PER
/// PROJECT, read/written directly through UserDefaults, NOT an
/// @AppStorage-backed JSON map. CLAUDE.md's render-performance doctrine
/// notes every @AppStorage property in a view subscribes to UserDefaults'
/// GLOBAL change notification, so a per-chat read bookmark written on every
/// streamed message once re-rendered CommandemWindowView's whole body at
/// ~1.4/s -- the exact incident ChatLastRead's coalesced, non-@AppStorage
/// design exists to avoid. The marker is written ONLY when the News tab is
/// actually viewed (RoadmapView.selectTab / beginProject resolving to
/// .news), never on render.
enum ProjectNewsLastRead {
    private static func key(_ p: String) -> String { "commandem.newsLastRead.\(p)" }

    // COALESCED like ChatLastRead: at most one disk write per flushInterval
    // per project, with the latest value kept in memory meanwhile so reads
    // stay correct within the session.
    private static var pending: [String: Date] = [:]
    private static var lastWrite: [String: Date] = [:]
    static let flushInterval: TimeInterval = 5

    static func get(_ project: String) -> Date? {
        if let p = pending[project] { return p }
        let t = TestPrefsOverride.defaults.double(forKey: key(project))
        return t > 0 ? Date(timeIntervalSince1970: t) : nil
    }

    static func markViewed(_ project: String, at date: Date = Date()) {
        pending[project] = date
        let now = Date()
        if let w = lastWrite[project], now.timeIntervalSince(w) < flushInterval { return }
        writeThrough(project, date, at: now)
    }

    /// Force the pending value to disk (pane teardown, app terminate).
    static func flush(_ project: String) {
        guard let d = pending[project] else { return }
        writeThrough(project, d, at: Date())
    }

    static func flushAll() {
        let now = Date()
        for (proj, d) in pending { writeThrough(proj, d, at: now) }
    }

    private static func writeThrough(_ project: String, _ d: Date, at now: Date) {
        TestPrefsOverride.defaults.set(d.timeIntervalSince1970, forKey: key(project))
        lastWrite[project] = now
    }

    #if DEBUG
    static func resetForTesting() { pending.removeAll(); lastWrite.removeAll() }
    static func pendingForTesting(_ p: String) -> Date? { pending[p] }
    #endif
}

/// Pure badge-count model: non-maintenance rows newer than `since` (nil =
/// never viewed -- every non-maintenance row counts as unread, the honest
/// "you have never looked at this" reading). A test can call this directly
/// with no SwiftUI/UserDefaults involved. An unparseable timestamp counts as
/// unread rather than being silently dropped -- "never silently hide" is
/// the same doctrine the rest of this feed/news surface already holds to.
enum ProjectNewsBadge {
    static func unreadCount(_ rows: [ProjectNewsRow], since: Date?) -> Int {
        rows.filter { row in
            let c = ActivitySignificance.classify(kind: row.event.kind, title: row.event.title,
                                                   ok: row.event.ok, significance: row.event.significance)
            guard c != .maintenance else { return false }
            guard let since else { return true }
            guard let ts = ActivityFeedView.parseISO(row.event.ts) else { return true }
            return ts > since
        }.count
    }

    /// The index within `rows` (newest-first) of the first row at/older
    /// than `since` -- where ProjectNewsDocumentMemo splices the "since you
    /// last looked" divider. nil when there is no boundary to draw: every
    /// row is unread (since is nil, or every row postdates it) or every row
    /// predates it (nothing new since the marker) -- a divider at index 0
    /// or at the very end would be a decoration with nothing either side of
    /// it to separate.
    static func dividerIndex(_ rows: [ProjectNewsRow], since: Date) -> Int? {
        guard let boundary = rows.firstIndex(where: { row in
            guard let ts = ActivityFeedView.parseISO(row.event.ts) else { return false }
            return ts <= since
        }), boundary > 0, boundary < rows.count else { return nil }
        return boundary
    }
}

/// The last unread-News count each project's RoadmapView computed, kept so the
/// Review button and the News strip entry can show it without a second poll. It is written ONLY
/// by RoadmapView's existing badge refresh (and when News is viewed) and read
/// on the main actor. The backing model is @Observable, so a SwiftUI body that
/// reads `count(for:)` re-evaluates when it changes (the AppKit toolbar host
/// reads it from its body; it declares no @State of its own). A project never
/// refreshed reads 0.
@MainActor
@Observable
final class ProjectNewsUnreadModel {
    static let shared = ProjectNewsUnreadModel()
    fileprivate(set) var counts: [String: Int] = [:]
}

@MainActor
enum ProjectNewsUnreadStore {
    /// Also announced on NotificationCenter for non-SwiftUI observers.
    static let didChange = Notification.Name("commandem.projectNewsUnreadChanged")

    static func count(for project: String) -> Int { ProjectNewsUnreadModel.shared.counts[project] ?? 0 }

    static func set(_ count: Int, for project: String) {
        let n = max(0, count)
        guard (ProjectNewsUnreadModel.shared.counts[project] ?? 0) != n else { return }
        ProjectNewsUnreadModel.shared.counts[project] = n
        NotificationCenter.default.post(name: didChange, object: nil)
    }
}

extension ProjectNewsBadge {
    /// The Review button's text. The count belongs to NEWS, so beside any other
    /// name it is spelled out ("Campaigns · 10 news"): "Campaigns 10" would
    /// read as ten campaigns. On the News tab itself it is the plain "News 10".
    static func chipLabel(_ name: String, count: Int, isNews: Bool) -> String {
        guard count > 0 else { return name }
        return isNews ? "\(name) \(count)" : "\(name) \u{00B7} \(count) news"
    }

    /// The one place a title gets its unread count ("News 3"); the strip's
    /// News entry uses it (the Review button uses `chipLabel`).
    static func label(_ title: String, count: Int) -> String {
        count > 0 ? "\(title) \(count)" : title
    }
}

extension ProjectNewsUnreadStore {
    private static var current: (project: String, path: String?)?
    private static var inflight = Set<String>()
    private static var observing = false

    /// The unread count for `project`, computed exactly as RoadmapView's badge
    /// refresh always did (the same `activity --news-json` call, the same
    /// last-read marker); nil when the call or its decode fails, so a failure
    /// never writes a wrong count. The subprocess runs off the main actor.
    static func computeUnread(project: String, commandemPath: String?) async -> Int? {
        let r = await CommandemExec.capture(commandemPath: commandemPath,
            ["activity", project, "--news-json", "--limit", "\(ProjectNewsSessions.newsRowLimit)"])
        guard r.ok, let data = r.output.data(using: .utf8),
              let decoded = try? JSONDecoder().decode(ProjectNewsResponse.self, from: data)
        else { return nil }
        let rows = (decoded.events ?? []).enumerated().map {
            ProjectNewsRow(id: .init(snapshot: decoded.snapshotId, index: $0.offset), event: $0.element)
        }
        return ProjectNewsBadge.unreadCount(rows, since: ProjectNewsLastRead.get(project))
    }

    /// Refresh `project`'s count ONCE, now. Skipped without a CLI path (tests)
    /// and while a refresh for the same project is already running.
    static func refresh(project: String, commandemPath: String?) {
        guard commandemPath?.isEmpty == false, !inflight.contains(project) else { return }
        inflight.insert(project)
        Task { @MainActor in
            defer { inflight.remove(project) }
            if let n = await computeUnread(project: project, commandemPath: commandemPath) {
                set(n, for: project)
            }
        }
    }

    /// Called when a project is selected: refresh it once, remember it as the
    /// current project, and (once per process) refresh it again each time the
    /// app becomes active. No timer, no other project is ever scanned.
    static func noteSelected(project: String, commandemPath: String?) {
        current = (project, commandemPath)
        if !observing {
            observing = true
            NotificationCenter.default.addObserver(forName: NSApplication.didBecomeActiveNotification,
                                                   object: nil, queue: .main) { _ in
                MainActor.assumeIsolated {
                    if let c = ProjectNewsUnreadStore.current { refresh(project: c.project, commandemPath: c.path) }
                }
            }
        }
        refresh(project: project, commandemPath: commandemPath)
    }
}
