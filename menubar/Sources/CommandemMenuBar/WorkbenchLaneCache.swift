import Foundation
import SwiftUI

// WorkbenchLane: one row from `commandem workbench ls <project> --json`
// (cmd/commandem/workbench.go's workbenchListItem, mirrored field-for-
// field). Backs the sidebar's "N workbenches" chip expansion and the row
// context menu's "Workbenches" submenu -- see WorkbenchLaneCache's doc
// comment for why this is now a SEPARATE, on-demand fetch rather than
// riding the main stream.
struct WorkbenchLane: Decodable, Identifiable, Equatable {
    let agent: String
    let branch: String
    let dir: String
    let trunk: String
    let dirty: Bool
    let ahead: Int
    let behind: Int
    let summary: String
    var missing: Bool? = nil
    struct Owner: Decodable, Equatable {
        var agent: String? = nil
        var account: String? = nil
    }
    var owner: Owner? = nil
    var task: String? = nil
    var state: String? = nil
    var age_seconds: Int? = nil

    var id: String { agent }

    // The lane's REGISTERED project name. `commandem workbench new`
    // (internal/workbench.New) always names a lane `<Base>-<agent>`, the
    // same convention SidebarTree.parent(of:among:) reads back out of a
    // full project list; `workbench ls --json` reports the agent, not the
    // derived project name, so this resolves it client-side from that
    // shared rule rather than inventing a second one.
    func projectName(base: String) -> String { "\(base)-\(agent)" }
}

private struct WorkbenchLaneListEnvelope: Decodable {
    let project: String?
    let workbenches: [WorkbenchLane]
}

// WorkbenchLaneCache is the ON-DEMAND secondary fetch for workbench lane
// rows -- the follow-up named in both 327cbeba's own comment ("the Go call
// is cheap to add; the restart-the-stream-on-toggle plumbing is not a
// one-line change") and e19157bc's revert comment at the stream spawn site
// ("they now fetch those on demand ... via WorkbenchLaneCache (lane
// claude-swift-flakefetch)").
//
// Before this, `commandem stream --include-workbenches` put every lane
// into `model.projects` continuously, so the sidebar's "N workbenches"
// chip expansion and the row context menu's "Workbenches" submenu were
// just CLIENT-SIDE FILTERS over data already in memory (SidebarTree.
// children/rowHidden). That cost real money: the owner's app sat at
// ~98% CPU with HANG/STALL lines every few seconds once a 260-project
// registry's 208 lanes rode the 3s tick (e19157bc's finding). The fix
// landed in two parts, on two lanes: e19157bc removed
// --include-workbenches from CommandemStream.streamArguments (pinned by
// StreamArgumentsTests -- the 3s tick itself must NEVER carry lanes,
// checked again below so this cache's own test suite proves it, not just
// trusts it); this file is the SECOND half, restoring the lane ROWS the
// revert cost, scoped to exactly the project a view asks about.
//
// Three guarantees this type exists to hold, all exercised by
// WorkbenchLaneCacheTests:
//   1. SINGLE IN-FLIGHT per project -- `inFlight` rejects a second
//      concurrent fetchIfNeeded for the same project outright, so a chip
//      expand followed immediately by a context-menu open (or a SwiftUI
//      `.task(id:)` re-running on reappear) can never spawn two
//      overlapping subprocesses.
//   2. TTL, not forever -- a cached result is reused for `ttl` seconds,
//      then the next ask re-fetches (a lane list changes when the user
//      runs `workbench new/land/rm`, which this cache has no signal for,
//      so bounded staleness stands in for invalidation rather than never
//      refreshing at all).
//   3. NEVER on the 3s tick -- nothing in this type is driven by
//      CommandemStream; every fetch traces back to an explicit view call
//      (chip expand, submenu open), proven by StreamArgumentsTests staying
//      green independently of anything here.
//
// Not @MainActor (unlike CommandemModel): this follows the plain-class
// precedent other @State-held window helpers use (PaneProjectBox,
// WindowPreferences, ...), constructed inline as a @State default value --
// the mutating work happens inside an explicit Task { @MainActor in }
// below, which is what actually guarantees the UI-consistency SwiftUI
// needs, not a type-level isolation annotation on the box itself.
@Observable
final class WorkbenchLaneCache {
    // 5 minutes: long enough that re-expanding a chip a user just collapsed
    // never re-spawns the subprocess, short enough that a `workbench
    // new`/`land`/`rm` run in another pane during the SAME session shows up
    // without a relaunch. A var (not let) so a test can shrink it instead of
    // sleeping real wall-clock seconds to observe expiry.
    var ttl: TimeInterval = 300
    // Injectable clock, same reason: TestClock-free, no real sleeping
    // needed to prove TTL expiry (defaults to the real clock in production).
    var now: () -> Date = Date.init

    private(set) var lanes: [String: [WorkbenchLane]] = [:]
    private var fetchedAt: [String: Date] = [:]
    private var inFlight: Set<String> = []

    // Fetches `project`'s lanes unless a result younger than `ttl` is
    // already cached, or a fetch for it is already in flight. Safe to call
    // on every render pass that needs it (a `.task(id:)` that reruns on
    // reappear, a context menu rebuilt on every right-click): within the
    // TTL window it is a no-op -- even an empty result counts as cached --
    // so repeated calls from an expanded chip or a reopened menu never
    // re-spawn the subprocess. This is the ONLY path that ever calls
    // CommandemExec here; nothing in this type is reachable from
    // CommandemStream's 3s tick.
    func fetchIfNeeded(project: String, commandemPath: String?) {
        guard !project.isEmpty, !inFlight.contains(project) else { return }
        if let at = fetchedAt[project], now().timeIntervalSince(at) < ttl { return }
        inFlight.insert(project)
        Task { @MainActor [weak self] in
            defer { self?.inFlight.remove(project) }
            let result = await CommandemExec.capture(
                commandemPath: commandemPath, ["workbench", "ls", project, "--json"], timeout: 15)
            guard let self, result.ok,
                  let data = result.output.data(using: .utf8),
                  let envelope = try? JSONDecoder().decode(WorkbenchLaneListEnvelope.self, from: data),
                  envelope.project == nil || envelope.project == project
            else { return }
            self.lanes[project] = envelope.workbenches
            self.fetchedAt[project] = self.now()
        }
    }

    // Drops a cached result so the next fetchIfNeeded re-fetches regardless
    // of TTL. Not wired to a caller yet (workbench new/land/rm all dispatch
    // through other verbs today, outside this cache's view); kept as the
    // seam a future "refresh after dispatch" caller uses rather than a dead
    // stub.
    func invalidate(_ project: String) {
        lanes[project] = nil
        fetchedAt[project] = nil
    }

    #if DEBUG
    // Test/fixture seam: inject lanes without a subprocess, for unit tests
    // and the off-screen snapshot harness ("fixture data only, no
    // network" -- Snapshot.swift's own doctrine). Stamps fetchedAt too, so
    // a seeded project is subject to the SAME TTL a real fetch would be
    // (seedForTesting isn't a bypass of the staleness contract).
    func seedForTesting(_ project: String, _ value: [WorkbenchLane]) {
        lanes[project] = value
        fetchedAt[project] = now()
    }
    #endif
}

// WorkbenchLaneRow: the inline child row shown under a parent whose
// "N workbenches" chip is expanded (CommandemWindow.section). Deliberately
// NOT ProjectRow: a lane has no attention bucket, status text, group, or
// icon -- the on-demand `workbench ls --json` fetch is git-status-only,
// not the full merged-snapshot pipeline a real project row renders from.
// A short, shallow, per-project list (a handful of lanes at most), so the
// render-performance doctrine's document-over-rows rule does not apply
// here (see CLAUDE.md's "EXCEPTIONS" to that rule); Equatable over value
// data like every other list row in this app.
struct WorkbenchLaneRow: View, Equatable {
    let name: String
    let dirty: Bool

    static func == (a: WorkbenchLaneRow, b: WorkbenchLaneRow) -> Bool {
        a.name == b.name && a.dirty == b.dirty
    }

    var body: some View {
        HStack(spacing: 6) {
            Circle()
                .fill(dirty ? Color.orange : Color.secondary.opacity(0.35))
                .frame(width: 6, height: 6)
            Text(name)
                .font(.caption)
                .lineLimit(1)
                .truncationMode(.middle)
            Spacer(minLength: 0)
        }
        .padding(.leading, 20)
        .contentShape(Rectangle())
    }
}
