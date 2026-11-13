import AppKit
import Observation
import SwiftUI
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
    private static var pendingPaths: [String: String] = [:]
    private static var observing = false
    private static var rowRefreshTasks: [String: Task<Void, Never>] = [:]
    private static var rowReadAt: [String: TimeInterval] = [:]
    private static var rowSeen: [String: CommandemProject] = [:]
    private static var visiblePages: [String: Set<UUID>] = [:]
    private static var pageOwners: [String: Set<UUID>] = [:]
    private static var manifestTokens: [String: Date] = [:]
    private static var newsTab: [String: Bool] = [:]
    private static var backstop: Task<Void, Never>?
    private static var backstopProject: String?
    private static var pageClocks: [String: ProjectNewsBadgeClock] = [:]

    /// Only the selected project's changed stream row can request this read.
    /// A burst has one trailing read after the 30s floor; unchanged rows never
    /// reach here. The visible-page leaf cancels pending work when hidden.
    static func streamRowChanged(project: String, row: CommandemProject?, commandemPath: String?, clock: ProjectNewsBadgeClock) {
        guard current?.project == project, rowSeen[project] != row else { return }
        rowSeen[project] = row
        rowRefreshTasks.removeValue(forKey: project)?.cancel()
        let remaining = max(0, (rowReadAt[project] ?? -.infinity) + 30 - clock.now())
        rowRefreshTasks[project] = Task { @MainActor in
            if remaining > 0 {
                do { try await clock.sleep(UInt64(remaining * 1_000_000_000)) } catch { return }
            }
            guard !Task.isCancelled, current?.project == project else { return }
            rowReadAt[project] = clock.now()
            rowRefreshTasks[project] = nil
            refresh(project: project, commandemPath: commandemPath)
        }
    }

    static func pageHidden(project: String) {
        rowRefreshTasks.removeValue(forKey: project)?.cancel()
    }

    /// One logical page-open read across staggered panes, even if the first
    /// request has completed before another pane finishes its initial load.
    static func pageOpened(project: String, owner: UUID, commandemPath: String?) {
        guard !Task.isCancelled, pageOwners[project, default: []].insert(owner).inserted,
              pageOwners[project]?.count == 1 else { return }
        if current == nil { noteSelected(project: project, commandemPath: commandemPath) }
        else if newsTab[project] != true {
            // A distinct-project companion still gets its one initial read;
            // it does not replace the primary activation/backstop selection.
            refresh(project: project, commandemPath: commandemPath)
        }
    }

    static func pageClosed(project: String, owner: UUID) {
        pageOwners[project]?.remove(owner)
        if pageOwners[project]?.isEmpty != false {
            pageOwners[project] = nil; newsTab[project] = nil
        }
    }

    /// The actual file stamp is shared by panes, not just their inflight slot.
    /// Called synchronously immediately after stat, so a later pane cannot
    /// deliver an older captured stamp after a newer event was already read.
    static func manifestChanged(project: String, stamp: Date, commandemPath: String?) {
        guard manifestTokens[project] != stamp else { return }
        manifestTokens[project] = stamp
        refresh(project: project, commandemPath: commandemPath)
    }

    /// A remembered subtab change reaches every same-project pane; consume the
    /// transition once, including when the first receiver has already closed.
    static func newsTabChanged(project: String, isNews: Bool, commandemPath: String?) {
        guard newsTab[project] != isNews else { return }
        newsTab[project] = isNews
        if isNews { refresh(project: project, commandemPath: commandemPath) }
    }

    /// Multiple panes share one selected-project backstop, not one per view.
    static func pageVisibility(_ visible: Bool, owner: UUID, project: String,
                               commandemPath: String?, clock: ProjectNewsBadgeClock) {
        if visible {
            visiblePages[project, default: []].insert(owner)
            pageClocks[project] = clock
        } else {
            visiblePages[project]?.remove(owner)
            if visiblePages[project]?.isEmpty != false {
                visiblePages[project] = nil; pageClocks[project] = nil
                pageHidden(project: project)
            }
        }
        synchronizeBackstop()
    }

    private static func synchronizeBackstop() {
        let selected = current.flatMap { c in
            visiblePages[c.project]?.isEmpty == false ? c : nil
        }
        guard selected?.project != backstopProject else { return }
        backstop?.cancel(); backstop = nil; backstopProject = selected?.project
        guard let selected, let clock = pageClocks[selected.project] else { return }
        backstop = Task { @MainActor in
            while !Task.isCancelled {
                do { try await clock.sleep(120_000_000_000) } catch { return }
                guard !Task.isCancelled, let c = current, c.project == selected.project else { return }
                refresh(project: c.project, commandemPath: c.path)
            }
        }
    }

    /// The unread count for `project`, computed exactly as RoadmapView's badge
    /// refresh always did (the same `activity --news-json` call, the same
    /// last-read marker); nil when the call or its decode fails, so a failure
    /// never writes a wrong count. The subprocess runs off the main actor.
    #if DEBUG
    /// Finite mounted-view controls replace only the unread receiver; other CLI
    /// reads still use the fixture executable. Reset before leaving the cohort.
    static var fetcherForTesting: (@MainActor (String, String?) async -> Int?)?
    static func isRefreshingForTesting(_ project: String) -> Bool { inflight.contains(project) }
    #endif

    static func computeUnread(project: String, commandemPath: String?) async -> Int? {
        #if DEBUG
        if let fetcherForTesting { return await fetcherForTesting(project, commandemPath) }
        #endif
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

    /// Events during a read coalesce into one fresh trailing read. A request
    /// may already have captured old data, so an inflight slot cannot consume
    /// a later genuine event. There is no timer or read without an event.
    static func refresh(project: String, commandemPath: String?) {
        guard let commandemPath, !commandemPath.isEmpty else { return }
        if inflight.contains(project) {
            pendingPaths[project] = commandemPath
            return
        }
        inflight.insert(project)
        Task { @MainActor in
            defer { inflight.remove(project) }
            var path = commandemPath
            while true {
                if let n = await computeUnread(project: project, commandemPath: path) {
                    set(n, for: project)
                }
                guard let pending = pendingPaths.removeValue(forKey: project) else { break }
                path = pending
            }
        }
    }

    /// Called when a project is selected: refresh it once, remember it as the
    /// current project, and (once per process) refresh it again each time the
    /// app becomes active. Only the selected visible page has a backstop.
    static func noteSelected(project: String, commandemPath: String?) {
        if current?.project != project, let previous = current?.project { pageHidden(project: previous) }
        current = (project, commandemPath)
        synchronizeBackstop()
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

/// The manifest watcher and badge backstop share this clock seam. Production
/// time is monotonic; a mounted-view control can advance without waiting minutes.
struct ProjectNewsBadgeClock {
    var now: @MainActor () -> TimeInterval = { ProcessInfo.processInfo.systemUptime }
    var sleep: @MainActor (UInt64) async throws -> Void = { try await Task.sleep(nanoseconds: $0) }
}

/// Reads the hot project row only in this leaf, not CommandemWindow. It has no
/// rendered content and no source IO. Backstop lifetime follows actual page
/// visibility, including hidden ancestors through ProjectNewsVisibilityProbe.
struct ProjectNewsBadgeTriggers: ViewModifier {
    let project: String
    let model: CommandemModel
    let visible: Bool
    let enabled: Bool
    let clock: ProjectNewsBadgeClock
    let owner: UUID

    private func visibility(_ shown: Bool, project: String) {
        ProjectNewsUnreadStore.pageVisibility(shown && enabled, owner: owner,
            project: project, commandemPath: model.commandemPath, clock: clock)
    }

    func body(content: Content) -> some View {
        let row = model.projects.first { $0.name == project }
        content
            .onChange(of: row) { _, next in
                guard enabled, visible else { return }
                ProjectNewsUnreadStore.streamRowChanged(project: project, row: next,
                    commandemPath: model.commandemPath, clock: clock)
            }
            .onAppear { visibility(visible, project: project) }
            .onChange(of: visible) { _, shown in visibility(shown, project: project) }
            .onChange(of: project) { old, next in
                ProjectNewsUnreadStore.pageClosed(project: old, owner: owner)
                visibility(false, project: old)
                visibility(visible, project: next)
            }
            .onDisappear {
                ProjectNewsUnreadStore.pageClosed(project: project, owner: owner)
                visibility(false, project: project)
            }
    }
}
