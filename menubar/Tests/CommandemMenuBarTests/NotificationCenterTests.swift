import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Tests for the unified notification center (Mission 138): the pure merge that
// folds every source into ONE ranked stream, and the Equatable row boundary
// (the same contract PaneRowBoundaryTests pins -- a row whose value data did
// not change compares equal, so the poll/stream churn can skip its body).
final class NotificationCenterTests: XCTestCase {

    // MARK: fixtures

    static func attn(_ name: String, urgency: Int, suggest: String,
                     links: LinksInfo? = nil,
                     checks: [CheckResult]? = nil) -> CommandemProject {
        var p = CommandemProject(
            name: name, workingDir: "/tmp/\(name)", isPeriodic: true,
            checkOK: false, checkResults: checks, error: nil, runningPID: nil,
            lastCompletion: nil, git: nil, gh: nil, agent: nil, claude: nil,
            vscodeOpen: nil, tags: nil, group: nil, bucket: "attention",
            suggest: suggest, links: links)
        p.urgency = urgency
        return p
    }

    static func inboxItem(kind: String, urgency: Int, project: String,
                          ref: String, notify: Bool = true,
                          episode: String = "") -> CommandemInbox.Item {
        .init(kind: kind, urgency: urgency, project: project,
              title: "\(kind) in \(project)", detail: nil, ref: ref,
              action: "x", url: nil, age: nil, node: nil,
              notify: notify, episode: episode)
    }

    static func approval(_ id: String, project: String,
                         pattern: String? = "npm") -> ApprovalItem {
        ApprovalItem(id: id, project: project, tool: "Bash",
                     preview: "rm -rf build", pattern: pattern)
    }

    static func fleet(run: String, phase: String) -> FleetAttnItem {
        FleetAttnItem(run: run, node: "box", project: "demo", task: "ship it",
                      phase: phase, reason: phase, err: nil)
    }

    static func denial(_ command: String) -> NotificationCenterView.DenialRow {
        NotificationCenterView.DenialRow(id: command, project: "demo", tool: "Bash",
                                         command: command, ts: "2026-09-10T04:11:00Z")
    }

    static func notif(_ id: String, title: String = "Needs review",
                      age: String = "1m", revision: String = "") -> NotifItem {
        NotifItem(id: id, kind: .review, urgency: 60, project: "demo",
                  title: title, detail: "Open pull request", age: age, ref: id,
                  url: "https://example.com/\(id)", node: nil, pattern: nil,
                  revision: revision)
    }

    @MainActor
    func isolatedStore() -> (NotificationCenterStore, UserDefaults, String) {
        let suite = "NotificationCenterTests.\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suite)!
        defaults.removePersistentDomain(forName: suite)
        return (NotificationCenterStore(defaults: defaults), defaults, suite)
    }

    // MARK: merge ranking

    // 2026-09-22 audit F1: the app-lifetime badge poll spawned `inbox --json`
    // every 25 s, a 7.5 s `gh` fan-out. The background cadence must pass
    // --no-prs; an on-demand pane refresh keeps the PR items.
    func testBackgroundPollSkipsPRFanOut() {
        XCTAssertFalse(NotificationCenterStore.backgroundIncludesPRs)
        XCTAssertEqual(CommandemInbox.arguments(includePRs: false), ["inbox", "--json", "--no-prs"])
        XCTAssertEqual(CommandemInbox.arguments(includePRs: true), ["inbox", "--json"])
    }

    func testOpenPaneRefreshesStalePRRowsOnSlowCadence() throws {
        let fastTick = NotificationCenterStore.paneTickIncludesPRs(
            secondsSincePRRefresh: NotificationCenterStore.pollInterval)
        XCTAssertFalse(fastTick)
        XCTAssertTrue(CommandemInbox.arguments(includePRs: fastTick).contains("--no-prs"))
        XCTAssertFalse(NotificationCenterStore.paneTickIncludesPRs(secondsSincePRRefresh: 299))
        let slowTick = NotificationCenterStore.paneTickIncludesPRs(secondsSincePRRefresh: 300)
        XCTAssertTrue(slowTick)
        func item(_ ref: String, _ kind: String) throws -> CommandemInbox.Item {
            CommandemInbox.Item(kind: kind, urgency: 1, project: "p", title: "t", detail: nil,
                                ref: ref, action: "", url: nil, age: nil, node: nil)
        }
        let pr = try item("pr1", "review"), run = try item("r1", "run")
        let kept = NotificationCenterStore.mergedInboxItems(fresh: [run], previous: [pr, try item("r0", "run")], includePRs: fastTick)
        XCTAssertEqual(kept.map(\.ref), ["r1", "pr1"])
        XCTAssertEqual(NotificationCenterStore.mergedInboxItems(fresh: [run], previous: [pr], includePRs: slowTick).map(\.ref), ["r1"])
    }

    func testBackgroundCadenceIsMinutesScale() {
        XCTAssertGreaterThanOrEqual(NotificationCenterStore.backgroundPollInterval, 60)
        XCTAssertLessThan(NotificationCenterStore.pollInterval,
                          NotificationCenterStore.backgroundPollInterval)
    }

    func testTitlebarNotificationKeyChangesForCountAndActiveState() {
        let baseline = CommandemWindowView.titlebarNotificationKey(count: 10,
                                                                    active: true)
        XCTAssertNotEqual(
            baseline,
            CommandemWindowView.titlebarNotificationKey(count: 0, active: true),
            "Clear All must reassign the separately hosted title-bar bell")
        XCTAssertNotEqual(
            baseline,
            CommandemWindowView.titlebarNotificationKey(count: 10, active: false),
            "closing Notifications must update the bell's active appearance")
    }

    @MainActor
    func testBoardContextActionDisablesAfterSharedReadProjection() throws {
        let (store, defaults, suite) = isolatedStore()
        defer { defaults.removePersistentDomain(forName: suite) }
        let data = try JSONSerialization.data(withJSONObject: [
            "id": "board-1", "from": "api", "to": "you", "kind": "note",
            "body": "ready", "at": "2026-09-23T01:00:00Z", "read": false,
        ])
        store.boardMessages = [try JSONDecoder().decode(CommandemBoard.Message.self,
                                                         from: data)]

        XCTAssertTrue(store.hasUnreadBoardMessages)
        store.applyReadIDs(["board-1"])
        XCTAssertFalse(store.hasUnreadBoardMessages,
                       "toolbar and context-menu clear actions share this projection")
    }

    @MainActor
    func testModelOwnedClearAllUpdatesTheSharedBadgeProjection() {
        let (store, defaults, suite) = isolatedStore()
        defer { defaults.removePersistentDomain(forName: suite) }
        let model = CommandemModel(notificationCenter: store)
        store.inboxItems = [Self.inboxItem(kind: "review", urgency: 60,
                                           project: "demo", ref: "42")]
        model.refreshNotificationCount()
        XCTAssertEqual(model.notificationCount, 1)

        defaults.set(false, forKey: NotificationPreferences.badgeKey)
        store.preferencesDidChange()
        XCTAssertEqual(model.notificationCount, 0)
        XCTAssertTrue(store.hasClearableItems(model: model),
                      "Clear All must remain available when badge display is disabled")

        XCTAssertEqual(model.clearAllNotifications(), 1)
        XCTAssertEqual(model.notificationCount, 0,
                       "pane and bell context actions must publish through one projection")
        XCTAssertTrue(store.items(model: model).isEmpty)
    }

    @MainActor
    func testVisibleItemsMemoizedAcrossReads() {
        let (store, defaults, suite) = isolatedStore()
        defer { defaults.removePersistentDomain(forName: suite) }
        let model = CommandemModel()
        store.inboxItems = [Self.inboxItem(kind: "review", urgency: 60,
                                         project: "demo", ref: "42")]
        let initial = store.items(model: model)
        XCTAssertEqual(initial.count, 1)
        XCTAssertEqual(store.visibilityHashCount, 1)
        for _ in 0..<20 {
            XCTAssertEqual(store.count(model: model), 1)
            XCTAssertEqual(store.items(model: model), initial)
        }
        XCTAssertEqual(store.visibilityHashCount, 1,
                       "cached badge and pane reads must not rehash observations")

        let keys = store.markSeen(initial)
        XCTAssertEqual(store.count(model: model), 0)
        XCTAssertTrue(store.items(model: model).isEmpty)
        XCTAssertEqual(store.visibilityHashCount, 2,
                       "changing the seen ledger must recompute visibility once")

        store.restore(keys)
        XCTAssertEqual(store.count(model: model), 1)
        XCTAssertEqual(store.visibilityHashCount, 3)
        store.inboxItems.append(Self.inboxItem(kind: "review", urgency: 60,
                                               project: "demo", ref: "43"))
        XCTAssertEqual(store.count(model: model), 2)
        XCTAssertEqual(store.visibilityHashCount, 5,
                       "changing a raw source must invalidate the cache")
        model.pendingApprovals = [Self.approval("approval", project: "other")]
        XCTAssertEqual(store.count(model: model), 3)
        XCTAssertEqual(store.visibilityHashCount, 8,
                       "model-owned sources must invalidate the cache too")
        XCTAssertEqual(store.count(model: model), 3)
        XCTAssertEqual(store.visibilityHashCount, 8)
    }

    @MainActor
    func testCachedVisibilityRemainsObservable() {
        let (store, defaults, suite) = isolatedStore()
        defer { defaults.removePersistentDomain(forName: suite) }
        let model = CommandemModel()
        store.inboxItems = [Self.inboxItem(kind: "review", urgency: 60,
                                         project: "demo", ref: "42")]
        let items = store.items(model: model)
        let changed = expectation(description: "a cache-hit reader observes invalidation")
        withObservationTracking {
            XCTAssertEqual(store.count(model: model), 1)
        } onChange: {
            changed.fulfill()
        }
        store.markSeen(items)
        wait(for: [changed], timeout: 1)
        XCTAssertEqual(store.count(model: model), 0)
    }

    func testUpdatePinnedTopThenUrgencyOrder() {
        let items = NotificationCenterView.merge(
            inbox: [Self.inboxItem(kind: "plan", urgency: 70, project: "p1", ref: "r1"),
                    Self.inboxItem(kind: "review", urgency: 60, project: "p2", ref: "42")],
            approvals: [Self.approval("a1", project: "examplebot")],
            attention: [Self.attn("landscape", urgency: 40, suggest: "monitor down")],
            fleet: [Self.fleet(run: "box:9", phase: "failed")],
            denials: [Self.denial("git push origin main")],
            updateAvailable: true)

        // Update first (urgency 130), then approval (100), then plan (70),
        // review (60), fleet-failed (50), attention (40), blocked (30).
        let kinds = items.map(\.kind)
        XCTAssertEqual(kinds, [.update, .approval, .plan, .review, .fleet, .attention, .blocked],
                       "the merged stream must rank most-urgent first, update pinned")
    }

    // Companion to WireVocabTests' NotifKind-mapping pin: proves the FULL
    // merge path for a "conflict" inbox item (D6 follow-up, commit 8f5a5c04's
    // documented gap) resolves to its own kind, not the `?? .run` fallback,
    // and that the Go item's own `action` string survives the merge (the
    // conflict row's primary action runs it verbatim when no single project
    // owns the batched card -- see NotificationCenterView.openConflict).
    func testConflictInboxItemMergesWithOwnKindAndAction() {
        let conflict = Self.inboxItem(kind: "conflict", urgency: 55, project: "",
                                      ref: "roadmap-conflicts")
        let items = NotificationCenterView.merge(
            inbox: [conflict], approvals: [], attention: [], fleet: [], denials: [],
            updateAvailable: false)
        XCTAssertEqual(items.count, 1)
        XCTAssertEqual(items.first?.kind, .conflict,
                       "a conflict inbox item must not fall back to .run")
        XCTAssertEqual(items.first?.action, "x",
                       "the Go inbox item's own action string must survive the merge")
    }

    func testNoUpdateRowWhenNotAvailable() {
        let items = NotificationCenterView.merge(
            inbox: [], approvals: [], attention: [], fleet: [], denials: [],
            updateAvailable: false)
        XCTAssertTrue(items.isEmpty, "nothing pending -> an empty stream (clear state)")
    }

    func testCapApprovalRetainsTouchIDSemanticsInUnifiedFeed() {
        let cap = ApprovalItem(id: "cap-1", project: "Commandem", tool: "CapBroker",
                               preview: "git push origin main", kind: "cap")
        let items = NotificationCenterView.merge(
            inbox: [], approvals: [cap], attention: [], fleet: [], denials: [],
            updateAvailable: false)
        XCTAssertEqual(items.count, 1)
        XCTAssertEqual(items[0].approvalKind, "cap")
        XCTAssertTrue(items[0].detail.contains("fingerprint"))
        XCTAssertNil(items[0].pattern, "cap requests must never offer standing Allow")
    }

    // A project already surfaced by a precise inbox/approval row must NOT also
    // appear as a duplicate generic attention row.
    func testAttentionDedupedByInboxAndApprovals() {
        let items = NotificationCenterView.merge(
            inbox: [Self.inboxItem(kind: "plan", urgency: 70, project: "covered-by-inbox", ref: "r1")],
            approvals: [Self.approval("a1", project: "covered-by-approval")],
            attention: [
                Self.attn("covered-by-inbox", urgency: 90, suggest: "x"),
                Self.attn("covered-by-approval", urgency: 90, suggest: "y"),
                Self.attn("only-attention", urgency: 40, suggest: "checks failing"),
            ],
            fleet: [], denials: [], updateAvailable: false)

        let attentionRows = items.filter { $0.kind == .attention }.map(\.project)
        XCTAssertEqual(attentionRows, ["only-attention"],
                       "an inbox/approval-covered project must not double as an attention row")
    }

    // Fleet awaiting-approval outranks a fleet failure (70 vs 50), mirroring the
    // local plan-vs-failed tiers.
    func testFleetAwaitingOutranksFailed() {
        let items = NotificationCenterView.merge(
            inbox: [], approvals: [],
            attention: [],
            fleet: [Self.fleet(run: "box:1", phase: "failed"),
                    Self.fleet(run: "box:2", phase: "awaiting-approval")],
            denials: [], updateAvailable: false)
        XCTAssertEqual(items.first?.ref, "box:2",
                       "an awaiting-approval fleet run must sort above a failed one")
    }

    func testUnreadBoardMessagesJoinFeedAndReadMessagesStayCleared() {
        let unread = CommandemBoard.Message(
            id: "m1", from: "API Server", to: "Mobile App", kind: "handoff",
            body: "Retry contract is ready", at: "2026-09-21T18:00:00Z")
        var read = CommandemBoard.Message(
            id: "m2", from: "Mobile App", to: "all", kind: "status",
            body: "Verified", at: "2026-09-21T17:00:00Z")
        read.read = true
        let items = NotificationCenterView.merge(
            inbox: [], approvals: [], attention: [], fleet: [], board: [unread, read],
            denials: [], updateAvailable: false)
        XCTAssertEqual(items.count, 1)
        XCTAssertEqual(items.first?.kind, .message)
        XCTAssertEqual(items.first?.project, "Mobile App")
        XCTAssertEqual(items.first?.ref, "m1")
    }

    // MARK: notification-center redesign (docs/design-notification-center.md)

    // The merge-level half of the redesign: a killed run must arrive marked
    // notify=false (an actionable plan must not). This is what the owner
    // reported as noise (40 of 43 live inbox items were killed runs) --
    // pinned at the pure `merge` boundary so the classification can never
    // silently drift back to "notify everything".
    //
    // OWNER DECISION 2026-10-14 widened the board half of this test: EVERY
    // board message is notify=false now, not only `status`. A real
    // board.jsonl audit (2,253 posts) found 2,025 sent agent/project-to-
    // project-or-`all` and 228 From=="" (the owner/orchestrator posting to
    // itself); zero recipients were ever a person. So this covers all four
    // combinations the owner named: status/note crossed with agent-sent/
    // owner-sent (empty `from`) -- none notify, and the board stays a full
    // audit/tracking record regardless (commandem board / BoardPaneView /
    // the Activity feed still show every one of these unchanged; this test
    // only pins the notification-surface gate).
    func testMergeMarksKilledRunsAndEveryBoardMessageNonNotifying() {
        let killed = Self.inboxItem(kind: "killed", urgency: 65, project: "demo",
                                    ref: "run-1", notify: false, episode: "ep-killed")
        let plan = Self.inboxItem(kind: "plan", urgency: 70, project: "demo2",
                                  ref: "plan-1", notify: true, episode: "ep-plan")
        let status = CommandemBoard.Message(id: "b1", from: "lane", to: "Commandem",
                                            kind: "status", body: "building...",
                                            at: "2026-10-13T00:00:00Z")
        let agentNote = CommandemBoard.Message(id: "b2", from: "api", to: "Commandem",
                                               kind: "note", body: "ready for review",
                                               at: "2026-10-13T00:05:00Z")
        let ownerHandoff = CommandemBoard.Message(id: "b3", from: "", to: "Commandem",
                                                  kind: "handoff", body: "picking up here",
                                                  at: "2026-10-13T00:10:00Z")
        let ownerNote = CommandemBoard.Message(id: "b4", from: "", to: "all",
                                               kind: "note", body: "heads up fleet-wide",
                                               at: "2026-10-13T00:15:00Z")

        let items = NotificationCenterView.merge(
            inbox: [killed, plan], approvals: [], attention: [], fleet: [],
            board: [status, agentNote, ownerHandoff, ownerNote],
            denials: [], updateAvailable: false)

        let byID = Dictionary(uniqueKeysWithValues: items.map { ($0.id, $0) })
        XCTAssertEqual(byID["killed:demo:run-1"]?.notify, false,
                       "a killed run must never be notification-worthy")
        XCTAssertEqual(byID["plan:demo2:plan-1"]?.notify, true,
                       "an actionable plan keeps notifying")
        XCTAssertEqual(byID["message:b1"]?.notify, false,
                       "status board chatter must never notify")
        XCTAssertEqual(byID["message:b2"]?.notify, false,
                       "an agent-sent note must never notify a human -- it is addressed to a project, not a person")
        XCTAssertEqual(byID["message:b3"]?.notify, false,
                       "an owner-sent (from=\"\") handoff must never notify -- notifying the owner about their own post is noise too")
        XCTAssertEqual(byID["message:b4"]?.notify, false,
                       "an owner-sent note must never notify")
    }

    // The store-level half: a non-notifying killed run and EVERY board
    // message (status/note/handoff, agent-sent and owner-sent alike --
    // OWNER DECISION 2026-10-14) must not count toward the shared badge/pane
    // projection, even though they still arrive in the raw merge (so
    // Activity/board surfaces can still see them -- this is a filtering fix,
    // never a source removal: `commandem board --json` / BoardPaneView /
    // the Activity feed read the board store directly and never consult
    // NotifItem.notify, so they are unaffected by construction).
    @MainActor
    func testCountExcludesNonActionableKilledRunsAndEveryBoardMessage() {
        let (store, defaults, suite) = isolatedStore()
        defer { defaults.removePersistentDomain(forName: suite) }
        let model = CommandemModel(notificationCenter: store)
        store.inboxItems = [
            Self.inboxItem(kind: "killed", urgency: 65, project: "demo",
                           ref: "run-1", notify: false, episode: "ep-killed"),
            Self.inboxItem(kind: "plan", urgency: 70, project: "demo2",
                           ref: "plan-1", notify: true, episode: "ep-plan"),
        ]
        store.boardMessages = [
            CommandemBoard.Message(id: "b1", from: "lane", to: "Commandem",
                                   kind: "status", body: "building...",
                                   at: "2026-10-13T00:00:00Z"),
            CommandemBoard.Message(id: "b2", from: "api", to: "Commandem",
                                   kind: "note", body: "ready for review",
                                   at: "2026-10-13T00:05:00Z"),
            CommandemBoard.Message(id: "b3", from: "", to: "all",
                                   kind: "handoff", body: "picking up here",
                                   at: "2026-10-13T00:10:00Z"),
        ]

        XCTAssertEqual(store.count(model: model), 1,
                       "killed runs and every board message (any kind, any sender) must never count toward the badge")
        XCTAssertEqual(store.rawItems(model: model).count, 5,
                       "the raw merge still carries all five -- only the badge/pane projection filters")
    }

    // The episode-dedupe half (deferred item 2): the server-computed
    // `episode` string, not presentation copy, decides whether two polls
    // describe the SAME observation. A reworded/re-detailed re-poll with the
    // identical episode must dedupe; a genuinely different episode must not.
    func testEpisodeDrivenRevisionDedupesAcrossPresentationChanges() {
        let original = CommandemInbox.Item(
            kind: "killed", urgency: 65, project: "demo", title: "killed in demo",
            detail: nil, ref: "run-1", action: "x", url: nil, age: nil, node: nil,
            notify: false, episode: "ep-1")
        let reworded = CommandemInbox.Item(
            kind: "killed", urgency: 65, project: "demo", title: "a different wording",
            detail: "new detail", ref: "run-1", action: "x", url: nil, age: "9m", node: nil,
            notify: false, episode: "ep-1")
        let newEpisode = CommandemInbox.Item(
            kind: "killed", urgency: 65, project: "demo", title: "killed in demo",
            detail: nil, ref: "run-1", action: "x", url: nil, age: nil, node: nil,
            notify: false, episode: "ep-2")

        func key(_ item: CommandemInbox.Item) -> String {
            let merged = NotificationCenterView.merge(
                inbox: [item], approvals: [], attention: [], fleet: [],
                denials: [], updateAvailable: false)
            return NotificationCenterStore.observationKey(merged[0])
        }

        XCTAssertEqual(key(original), key(reworded),
                       "the same server episode must dedupe even when title/detail/age change")
        XCTAssertNotEqual(key(original), key(newEpisode),
                          "a different episode must be treated as a new observation")
    }

    // Decided which notifications are discoverable at all: a non-notifying
    // killed run must never get a native OS banner, even though killed is
    // not independently delivered (the same `notify` gate `items()` uses).
    @MainActor
    func testNativeAnnouncementCandidatesExcludeNonNotifyingItems() {
        let killed = NotifItem(id: "killed:demo:run-1", kind: .killed, urgency: 65,
                               project: "demo", title: "t", detail: "", age: "",
                               ref: "run-1", url: nil, node: nil, pattern: nil,
                               notify: false)
        let plan = NotifItem(id: "plan:demo:plan-1", kind: .plan, urgency: 70,
                             project: "demo", title: "t", detail: "", age: "",
                             ref: "plan-1", url: nil, node: nil, pattern: nil)
        XCTAssertEqual(NotificationCenterStore.nativeAnnouncementCandidates(
            [killed, plan], known: []).map(\.id), ["plan:demo:plan-1"])
    }

    // directive_sync (deferred item 5): the pure item constructor and its
    // place in the sort -- below every actionable kind (pure housekeeping,
    // never urgent).
    func testDirectiveSyncItemAppearsOnlyWhenOutOfDate() {
        XCTAssertNil(NotificationCenterView.directiveSyncItem(outOfDateCount: 0))
        let item = NotificationCenterView.directiveSyncItem(outOfDateCount: 3)
        XCTAssertEqual(item?.kind, .directiveSync)
        XCTAssertTrue(item?.title.contains("3") ?? false, "\(item?.title ?? "")")
        XCTAssertEqual(item?.urgency, NotificationCenterView.urgencyDirectiveSync)
        XCTAssertLessThan(NotificationCenterView.urgencyDirectiveSync,
                          NotificationCenterView.urgencyBlocked,
                          "directive sync must sort below every actionable kind")
    }

    // Demo-readiness audit 2026-10-29 (FINDINGS.md #5): the noun pluralized
    // ("project"/"projects") but the verb was hardcoded to "need", so the
    // singular case read as "1 project need the latest directives". The
    // plural case was already correct and must stay that way.
    func testDirectiveSyncItemTitleAgreesInNumberForSingularAndPlural() {
        let one = NotificationCenterView.directiveSyncItem(outOfDateCount: 1)
        XCTAssertEqual(one?.title, "1 project needs the latest directives")
        let many = NotificationCenterView.directiveSyncItem(outOfDateCount: 3)
        XCTAssertEqual(many?.title, "3 projects need the latest directives")
    }

    // Mission m-b101887a: the drift row. Counts and words are Go's, decoded
    // from the real `health --json` shape; the row shows only what is behind.
    func testDirectiveDriftReportDecodesTheGoShapeAndBuildsOneRow() throws {
        let json = """
        {"projects": [], "fleet": [], "directive_drift": {
          "counts": {"current": 40, "stale": 1, "deferred": 2, "missing": 0},
          "projects": [
            {"name": "a", "state": "deferred", "message": "deferred: x", "fix_hint": "h"},
            {"name": "b", "state": "deferred", "message": "deferred: x"},
            {"name": "c", "state": "stale", "message": "stale: x"}]}}
        """
        let report = try XCTUnwrap(DirectiveDriftCheck.decode(Data(json.utf8)))
        XCTAssertEqual(report.count(.deferred), 2)
        XCTAssertEqual(report.syncCandidates, ["a", "b", "c"])
        let item = try XCTUnwrap(NotificationCenterView.directiveDriftItem(report: report))
        XCTAssertEqual(item.id, NotificationCenterView.directiveDriftID)
        XCTAssertEqual(item.title, "3 projects are behind on directives")
        XCTAssertEqual(item.detail, "2 deferred (local guidance edits), 1 stale")
        XCTAssertEqual(item.ref.split(separator: "\n").map(String.init), ["a", "b", "c"])
        XCTAssertNil(NotificationCenterView.directiveDriftItem(report: nil))
        let none = DirectiveDriftCheck.Report(counts: ["current": 5], projects: [])
        XCTAssertNil(NotificationCenterView.directiveDriftItem(report: none), "nothing behind, no row")
        // A CLI that predates the object decodes to nil, never to a fake zero.
        XCTAssertNil(DirectiveDriftCheck.decode(Data(#"{"projects": []}"#.utf8)))
    }

    @MainActor
    func testDriftRowReplacesTheCountOnlyRow() throws {
        let (store, defaults, suite) = isolatedStore()
        defer { defaults.removePersistentDomain(forName: suite) }
        let model = CommandemModel()
        XCTAssertFalse(store.rawItems(model: model).contains { $0.kind == .directiveSync })
        store.setDirectiveDriftForTesting(.init(
            counts: ["deferred": 1],
            projects: [.init(name: "a", state: "deferred", message: "m")]))
        let rows = store.rawItems(model: model).filter { $0.kind == .directiveSync }
        XCTAssertEqual(rows.map(\.id), [NotificationCenterView.directiveDriftID])
    }

    func testDriftSyncToastNamesWhatIsStillNotClean() {
        XCTAssertEqual(DirectiveDriftCheck.toast(.init(synced: 2, refused: [])), "Synced 2 projects")
        XCTAssertEqual(DirectiveDriftCheck.toast(.init(synced: 1, refused: ["a", "b"])), "Synced 1, 2 still not clean")
    }

    @MainActor
    func testBoardReadIDsPublishThroughTheSharedStore() {
        let (store, defaults, suite) = isolatedStore()
        defer { defaults.removePersistentDomain(forName: suite) }
        store.boardMessages = [CommandemBoard.Message(
            id: "m1", from: "API", to: "Mobile", kind: "handoff",
            body: "Ready", at: "2026-09-22T10:00:00Z")]

        store.applyReadIDs(["m1"])

        XCTAssertEqual(store.readBoardMessageIDs, ["m1"])
        XCTAssertTrue(store.boardMessages[0].read,
                      "every surface must observe the same immediate read transition")
    }

    @MainActor
    // OWNER DECISION 2026-10-14 changed this test's premise: a board message
    // (any kind, including handoff) never notifies, so it can no longer
    // inflate the badge or be "cleared" out of it. The badge now counts only
    // the plan + approval; marking the board thread read still works (the
    // board pane's OWN unread state is untouched by this redesign), it just
    // has no effect on the notification count because the handoff was never
    // counted in the first place.
    func testSharedStoreCountMatchesUnifiedFeedAndBadgeCapsAt99Plus() {
        let model = CommandemModel()
        model.notificationCenter.forgetAllSeen()
        defer { model.notificationCenter.forgetAllSeen() }
        model.notificationCenter.inboxItems = [
            Self.inboxItem(kind: "plan", urgency: 70, project: "demo", ref: "r1")
        ]
        model.notificationCenter.boardMessages = [
            CommandemBoard.Message(
                id: "m1", from: "API", to: "Mobile", kind: "handoff",
                body: "Ready", at: "2026-09-22T10:00:00Z")
        ]
        model.pendingApprovals = [Self.approval("a1", project: "another")]

        XCTAssertEqual(model.notificationCenter.count(model: model), 2,
                       "the badge counts the plan + approval; a board handoff never notifies")
        XCTAssertTrue(model.notificationCenter.hasUnreadBoardMessages,
                      "the board pane's own unread tracking is independent of the notification badge")
        model.notificationCenter.markBoardProjectRead("Mobile")
        XCTAssertEqual(model.notificationCenter.count(model: model), 2,
                       "marking a board thread read must not change a count it never contributed to")
        XCTAssertFalse(model.notificationCenter.hasUnreadBoardMessages,
                       "the board pane's own read-state transition still works unchanged")
        XCTAssertEqual(NotificationBadgeIcon.label(for: 3), "3")
        XCTAssertEqual(NotificationBadgeIcon.label(for: 128), "99+")
    }

    @MainActor
    func testRootBadgeProjectionClearsWithTheSeenLedger() {
        let model = CommandemModel()
        model.notificationCenter.forgetAllSeen()
        defer { model.notificationCenter.forgetAllSeen() }
        // kind "plan" (not "killed" -- killed defaults OFF since the
        // 2026-10-13 notification-center redesign, see
        // testKilledAndSystemDefaultOff / testMergeMarksKilledRunsAndStatus
        // BoardChatterNonNotifying; this test's own concern is the seen-
        // ledger/badge projection mechanics, independent of kind).
        model.notificationCenter.inboxItems = [
            Self.inboxItem(kind: "plan", urgency: 45, project: "demo", ref: "run-1")
        ]
        model.refreshNotificationCount()
        XCTAssertEqual(model.notificationCount, 1)

        model.notificationCenter.markSeen(model.notificationCenter.items(model: model))

        XCTAssertEqual(model.notificationCount, 0,
                       "Clear All must publish zero through the same root projection every icon reads")
    }

    // MARK: Apple-style Clear All observation state

    @MainActor
    func testSeenLedgerHidesPresentationWithoutMutatingSourceWork() {
        let (store, defaults, suite) = isolatedStore()
        defer { defaults.removePersistentDomain(forName: suite) }
        let model = CommandemModel()
        store.inboxItems = [
            Self.inboxItem(kind: "review", urgency: 60, project: "demo", ref: "42")
        ]

        let raw = store.rawItems(model: model)
        XCTAssertEqual(raw.count, 1)
        let inserted = store.markSeen(raw)

        XCTAssertTrue(store.items(model: model).isEmpty,
                      "Clear All must clear the presentation immediately")
        XCTAssertEqual(store.inboxItems.count, 1,
                       "Clear All must not approve, delete, or mutate source work")
        store.restore(inserted)
        XCTAssertEqual(store.items(model: model).count, 1,
                       "Undo must restore the exact cleared observation")
    }

    @MainActor
    func testPresentationRefreshStaysClearedButSemanticRevisionResurfaces() {
        let (store, defaults, suite) = isolatedStore()
        defer { defaults.removePersistentDomain(forName: suite) }
        let original = Self.notif("42", age: "1m", revision: "build-1")
        store.markSeen([original])

        XCTAssertTrue(NotificationCenterStore.visibleItems(
            [Self.notif("42", age: "9m", revision: "build-1")],
            seen: store.seenObservationKeys).isEmpty,
            "time passing alone must not turn cleared work into new activity")
        XCTAssertTrue(NotificationCenterStore.visibleItems(
            [Self.notif("42", title: "Review updated", age: "9m", revision: "build-1")],
            seen: store.seenObservationKeys).isEmpty,
            "reformatted or re-truncated copy must not resurrect the same source item")
        XCTAssertEqual(NotificationCenterStore.visibleItems(
            [Self.notif("42", age: "9m", revision: "build-2")],
            seen: store.seenObservationKeys).count, 1,
            "a new hidden source revision must resurface even with identical copy")
        XCTAssertEqual(NotificationCenterStore.visibleItems(
            [Self.notif("43", age: "9m", revision: "build-1")],
            seen: store.seenObservationKeys).count, 1,
            "a new stable source id must resurface")
    }

    @MainActor
    func testAbsentObservationCanNotifyAgainAndUndoPreservesEarlierClears() {
        let (store, defaults, suite) = isolatedStore()
        defer { defaults.removePersistentDomain(forName: suite) }
        let earlier = Self.notif("earlier")
        let current = Self.notif("current")
        store.markSeen([earlier])
        let currentKeys = store.markSeen([current])
        store.restore(currentKeys)

        XCTAssertTrue(NotificationCenterStore.visibleItems(
            [earlier], seen: store.seenObservationKeys).isEmpty,
            "Undo must preserve notifications cleared by an earlier operation")
        XCTAssertEqual(NotificationCenterStore.visibleItems(
            [current], seen: store.seenObservationKeys).count, 1)

        store.reconcileActive([])
        XCTAssertEqual(NotificationCenterStore.visibleItems(
            [earlier], seen: store.seenObservationKeys).count, 1,
            "an observation proven absent must notify if it genuinely recurs")
    }

    @MainActor
    func testSeenLedgerPersistsHashesAndIsBounded() {
        let (store, defaults, suite) = isolatedStore()
        defer { defaults.removePersistentDomain(forName: suite) }
        for index in 0..<(NotificationCenterStore.seenLimit + 12) {
            store.markSeen([Self.notif("private-command-\(index)")])
        }

        let persisted = defaults.string(forKey: NotificationCenterStore.seenDefaultsKey) ?? ""
        XCTAssertFalse(persisted.contains("private-command"),
                       "notification content must not be persisted in plaintext")
        XCTAssertEqual(store.seenObservationKeys.count, NotificationCenterStore.seenLimit)
        let restored = NotificationCenterStore(defaults: defaults)
        XCTAssertEqual(restored.seenObservationKeys, store.seenObservationKeys,
                       "the seen layer must survive app relaunch")
    }

    @MainActor
    func testMenuBarNotificationDotStaysLegibleAcrossSupportedIconSizes() {
        XCTAssertEqual(MenuBarMascotIcon.dotDiameter(for: 14), 4.5)
        XCTAssertEqual(MenuBarMascotIcon.dotDiameter(for: 18), 5.04, accuracy: 0.001)
        XCTAssertEqual(MenuBarMascotIcon.dotDiameter(for: 22), 6)
    }

    // MARK: denial pattern derivation

    func testDenialPatternTakesTwoTokensForGitGh() {
        XCTAssertEqual(Self.denial("git push origin main").pattern, "git push")
        XCTAssertEqual(Self.denial("gh pr merge 5").pattern, "gh pr")
        XCTAssertEqual(Self.denial("curl https://x").pattern, "curl")
    }

    @MainActor
    func testPolicyAuditUsesCurrentPositionalLimitContract() {
        XCTAssertEqual(NotificationCenterStore.denialArguments,
                       ["policy", "audit", "20", "--json"])
        XCTAssertFalse(NotificationCenterStore.denialArguments.contains("-n"),
                       "the removed -n flag makes a notification refresh partial")
    }

    // MARK: row boundary (== excludes nothing here -- the row is display-only)

    func testNotifRowEquality() {
        let a = NotifItem(id: "x", kind: .plan, urgency: 70, project: "p",
                          title: "t", detail: "d", age: "", ref: "r",
                          url: nil, node: nil, pattern: nil)
        XCTAssertEqual(NotifRow(item: a, focused: false), NotifRow(item: a, focused: false))
        XCTAssertNotEqual(NotifRow(item: a, focused: false), NotifRow(item: a, focused: true),
                          "focusing a row must re-render it (the action bar appears)")
        let b = NotifItem(id: "x", kind: .plan, urgency: 70, project: "p",
                          title: "t2", detail: "d", age: "", ref: "r",
                          url: nil, node: nil, pattern: nil)
        XCTAssertNotEqual(NotifRow(item: a, focused: false), NotifRow(item: b, focused: false),
                          "a changed title must re-render the row")
    }

    func testNotificationReviewTargetExpandsTheMatchingPR() {
        let pr = CommandemReviews.PR(
            project: "demo", workingDir: "/tmp/demo", number: 42,
            title: "Fix retry", url: "https://example.com/42", author: "octocat",
            age: "2d", baseRefName: "main", headRefName: "fix/retry")
        XCTAssertEqual(ReviewsDialog.initialExpansion("demo#42", in: [pr]), "demo#42")
        XCTAssertNil(ReviewsDialog.initialExpansion("demo#41", in: [pr]))
        XCTAssertNil(ReviewsDialog.initialExpansion(nil, in: [pr]))
    }
}

extension NotificationCenterTests {
    // Mission 139: a dismissed denial clears from the merged feed (view state
    // only -- the audit log is append-only and untouched); undismissed
    // denials stay. The third action on a blocked row, so a denial is never
    // a lingering wall: Allow here / Allow everywhere / Dismiss.
    func testDismissedDenialClearsFromFeed() {
        let d1 = NotificationCenterView.DenialRow(
            id: "t1-git push", project: "demo", tool: "Bash", command: "git push", ts: "t1")
        let d2 = NotificationCenterView.DenialRow(
            id: "t2-curl x", project: "demo", tool: "Bash", command: "curl x", ts: "t2")
        let items = NotificationCenterView.merge(
            inbox: [], approvals: [], attention: [], fleet: [],
            denials: [d1, d2], dismissedDenials: ["t1-git push"],
            updateAvailable: false)
        let blocked = items.filter { $0.kind == .blocked }
        XCTAssertEqual(blocked.count, 1, "\(blocked)")
        XCTAssertEqual(blocked.first?.title, "curl x")
    }

    @MainActor
    func testDismissedDenialSurvivesFreshStore() {
        let prefs = PrivateDemoMemoryPreferences()
        let d = NotificationCenterView.DenialRow(
            id: "t1-git show", project: "demo", tool: "Bash", command: "git show", ts: "t1")
        let first = NotificationCenterStore(defaults: prefs)
        first.denials = [d]
        first.dismissDenial(d.id)
        let second = NotificationCenterStore(defaults: prefs)
        second.denials = [d]
        let items = NotificationCenterView.merge(
            inbox: [], approvals: [], attention: [], fleet: [],
            denials: second.denials, dismissedDenials: second.effectiveDismissedDenials,
            updateAvailable: false)
        XCTAssertTrue(items.filter { $0.kind == .blocked }.isEmpty)
        XCTAssertFalse((prefs.string(forKey: NotificationCenterStore.dismissedDenialsDefaultsKey) ?? "")
            .contains("git show"), "ids persist hashed, not as command text")
    }

    func testGateControlDenialCarriesCauseAndExplanation() {
        let d = NotificationCenterView.DenialRow(
            id: "t1-git -C x show", project: "demo", tool: "Bash",
            command: "git -C x show", ts: "t1", cause: "gate_control")
        let plain = NotificationCenterView.DenialRow(
            id: "t2-curl x", project: "demo", tool: "Bash", command: "curl x", ts: "t2")
        let items = NotificationCenterView.merge(
            inbox: [], approvals: [], attention: [], fleet: [],
            denials: [d, plain], dismissedDenials: [], updateAvailable: false)
        let gate = items.first { $0.title == "git -C x show" }
        XCTAssertEqual(gate?.denialCause, "gate_control")
        XCTAssertTrue(gate?.detail.contains("cannot cover") ?? false, "\(String(describing: gate))")
        XCTAssertFalse(gate?.detail.contains("\u{2014}") ?? true)
        XCTAssertEqual(items.first { $0.title == "curl x" }?.denialCause, "")
    }

    @MainActor
    func testAllowDenialNeverResolvesGateControlRowsAndKeepsError() async {
        let store = NotificationCenterStore(defaults: PrivateDemoMemoryPreferences())
        let gate = NotificationCenterView.DenialRow(
            id: "t1-git show", project: "demo", tool: "Bash", command: "git show",
            ts: "t1", cause: "gate_control")
        store.denials = [gate]
        let ok = await store.allowDenial(pattern: "git show", project: nil) { _ in
            CommandemExec.Result(ok: true, output: "", stderr: "", exitCode: 0)
        }
        XCTAssertEqual(ok, .allowed(resolved: []))
        let bad = await store.allowDenial(pattern: "git show", project: nil) { _ in
            CommandemExec.Result(ok: false, output: "", stderr: "commandem: nope", exitCode: 1)
        }
        XCTAssertEqual(bad, .failed("commandem: nope"))
        XCTAssertEqual(store.policyWriteError, "Policy write failed: commandem: nope")
    }

    func testDenialAgeIsLocalTime() {
        let la = TimeZone(identifier: "America/Los_Angeles")!
        XCTAssertEqual(NotificationCenterView.localAge("2026-12-03T01:30:00Z", timeZone: la),
                       "2026-12-02 17:30")
        XCTAssertEqual(NotificationCenterView.localAge("2026-12-03T01:30:00.123Z", timeZone: la),
                       "2026-12-02 17:30")
        XCTAssertEqual(NotificationCenterView.localAge("garbage-stamp-here-x", timeZone: la),
                       "garbage-stamp-he")
        let d = NotificationCenterView.DenialRow(
            id: "i", project: "p", tool: "Bash", command: "ls", ts: "2026-12-03T01:30:00Z")
        let items = NotificationCenterView.merge(
            inbox: [], approvals: [], attention: [], fleet: [],
            denials: [d], dismissedDenials: [], updateAvailable: false)
        XCTAssertEqual(items.first?.age,
                       NotificationCenterView.localAge("2026-12-03T01:30:00Z"))
    }

    @MainActor
    func testSharedAttentionDismissalClearsHomeAndNotificationsTogether() {
        let model = CommandemModel()
        let attention = Self.attn("demo", urgency: 40, suggest: "checks failing")
        model.projects = [attention]

        XCTAssertEqual(model.attentionProjects.map(\.name), ["demo"])
        XCTAssertEqual(model.notificationCenter.rawItems(model: model)
            .filter { $0.kind == .attention }.map(\.project), ["demo"])

        model.beginAttentionDismissal(attention)

        XCTAssertTrue(model.attentionProjects.isEmpty,
                      "Home must read the shared optimistic acknowledgement")
        XCTAssertTrue(model.notificationCenter.rawItems(model: model)
            .filter { $0.kind == .attention }.isEmpty,
                      "Notifications must read the same model-owned acknowledgement")
    }

    @MainActor
    func testClearAllTargetsAttentionEvenWhenPreciseRowSuppressesGenericRow() {
        let attention = Self.attn("demo", urgency: 100, suggest: "approve tool")
        let approval = ApprovalItem(id: "a1", project: "demo", tool: "Bash",
                                    preview: "go test ./...", pattern: "go test",
                                    kind: "approval")
        let items = NotificationCenterView.merge(
            inbox: [], approvals: [approval], attention: [attention], fleet: [],
            denials: [], updateAvailable: false)

        XCTAssertEqual(items.map(\.kind), [.approval],
                       "the precise row should continue to suppress the generic duplicate")
        XCTAssertEqual(NotificationCenterView.attentionClearTargets(
            items: items, attention: [attention]).map(\.name), ["demo"],
            "Clear All must still clear the same project's Home attention card")
    }

    func testAttentionRevisionTracksConditionNotIncidentalProjectChurn() {
        let old = Self.attn(
            "demo", urgency: 40, suggest: "repair two links",
            links: LinksInfo(ok: false, brokenCount: 2,
                             lastChecked: "2026-09-22T10:00:00Z", errored: false),
            checks: [CheckResult(name: "build", ok: false),
                     CheckResult(name: "lint", ok: true)])
        let refreshed = Self.attn(
            "demo", urgency: 40, suggest: "repair two links",
            links: LinksInfo(ok: false, brokenCount: 2,
                             lastChecked: "2026-09-22T11:00:00Z", errored: false),
            checks: [CheckResult(name: "lint", ok: true),
                     CheckResult(name: "build", ok: false)])
        let changed = Self.attn(
            "demo", urgency: 40, suggest: "repair three links",
            links: LinksInfo(ok: false, brokenCount: 3,
                             lastChecked: "2026-09-22T11:00:00Z", errored: false))

        XCTAssertEqual(NotificationCenterView.attentionRevision(old),
                       NotificationCenterView.attentionRevision(refreshed),
                       "timestamps and check ordering must not resurrect the same condition")
        XCTAssertNotEqual(NotificationCenterView.attentionRevision(old),
                          NotificationCenterView.attentionRevision(changed),
                          "a changed actionable condition must resurface")
    }
}

extension NotificationCenterTests {
    private static func denial(_ ts: String, _ project: String, _ cmd: String) -> NotificationDenialRow {
        NotificationDenialRow(id: ts + cmd, project: project, tool: "Bash", command: cmd, ts: ts)
    }

    private static func result(ok: Bool, out: String = "", err: String = "") -> CommandemExec.Result {
        CommandemExec.Result(ok: ok, output: out, stderr: err, exitCode: ok ? 0 : 1)
    }

    @MainActor
    func testAllowHereDismissesSamePatternRowsInThatProjectOnly() async {
        let store = NotificationCenterStore()
        store.denials = [Self.denial("t1", "demo", "curl a"), Self.denial("t2", "demo", "curl b"),
                         Self.denial("t3", "other", "curl c"), Self.denial("t4", "demo", "rm x")]
        var seen: [[String]] = []
        let outcome = await store.allowDenial(pattern: "curl", project: "demo") { args in
            seen.append(args); return Self.result(ok: true)
        }
        XCTAssertEqual(seen, [["policy", "add", "allow", "curl", "demo"]])
        XCTAssertEqual(outcome, .allowed(resolved: ["t1curl a", "t2curl b"]))
        XCTAssertEqual(store.dismissedDenials, ["t1curl a", "t2curl b"])
    }

    @MainActor
    func testAllowEverywhereDismissesSamePatternRowsInEveryProject() async {
        let store = NotificationCenterStore()
        store.denials = [Self.denial("t1", "demo", "curl a"), Self.denial("t3", "other", "curl c"),
                         Self.denial("t4", "demo", "rm x")]
        _ = await store.allowDenial(pattern: "curl", project: nil) { args in
            XCTAssertEqual(args, ["policy", "add", "allow", "curl"]); return Self.result(ok: true)
        }
        XCTAssertEqual(store.dismissedDenials, ["t1curl a", "t3curl c"])
    }

    @MainActor
    func testFailedAllowKeepsRowsAndReturnsCLIErrorText() async {
        let store = NotificationCenterStore()
        store.denials = [Self.denial("t1", "gone", "curl a")]
        let outcome = await store.allowDenial(pattern: "curl", project: "gone") { _ in
            Self.result(ok: false, err: "commandem: no project matches \"gone\"\nusage: ...")
        }
        XCTAssertEqual(outcome, .failed("commandem: no project matches \"gone\""))
        XCTAssertTrue(store.dismissedDenials.isEmpty)
    }
}
