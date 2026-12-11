import XCTest
import SwiftUI
import AppKit
@testable import CommandemMenuBar

// Probes for the all-projects Home redesign, phase 1 (Mission m-3e8cf49c):
// the Needs you ordering and row, the vitals, the conditional chips, the
// quota and due summaries, the layout migration's effect on Home, the
// render-discipline invariants of the new files, and a render of the standing
// snapshot cases (so the PNGs can be looked at from a test run).
@MainActor
final class HomeAllProjectsTests: XCTestCase {

    // What `commandem inbox --next --json` emits (internal/nextitem.Item),
    // in the binary's own order: approval 100, stalled 90 and 85, plan 70,
    // review 60, failed run 50.
    private static let nextJSON = #"""
    {"next":{"id":"approval:Pathem:ap-1"},"index":1,"total":6,"line":"1 of 6: waiting on your approval",
     "items":[
      {"id":"approval:Pathem:ap-1","source":"inbox","kind":"approval","project":"Pathem","urgency":100,
       "reason":"waiting on your approval: git push origin main (12m)","reason_kind":"waiting_on_you","age":"12m","ref":"ap-1","action":"approve-tool ap-1"},
      {"id":"stalled:Harvest:codex:s-9","source":"stalled","kind":"stalled","project":"Harvest","urgency":90,
       "reason":"quiet mid-task: you spoke last and the agent went silent (idle 5h)","reason_kind":"agent_silent","age":"5h","ref":"s-9"},
      {"id":"stalled:Mesa-api:claude:s-4","source":"stalled","kind":"stalled","project":"Mesa-api","urgency":85,
       "reason":"stopped mid-job: the agent finished a step and nothing moved (idle 1h 22m)","reason_kind":"stopped_mid_job","age":"1h 22m","ref":"s-4"},
      {"id":"plan:Exampleapp:run-7","source":"inbox","kind":"plan","project":"Exampleapp","urgency":70,
       "reason":"plan waiting for your approval: refresh the patch parser (40m)","reason_kind":"waiting_on_you","age":"40m","ref":"run-7"},
      {"id":"review:Quill-web:41","source":"inbox","kind":"review","project":"Quill-web","urgency":60,
       "reason":"PR waiting for your review: tighten the form validation (3h)","reason_kind":"waiting_on_you","age":"3h","ref":"41","url":"https://example.test/pr/41"},
      {"id":"run:Relay-api:run-3","source":"inbox","kind":"run","project":"Relay-api","urgency":50,
       "reason":"run failed: bump the HTTP client (2h)","reason_kind":"waiting_on_you","age":"2h","ref":"run-3"}
     ]}
    """#

    private func wire() throws -> [NextItemWire] {
        try JSONDecoder().decode(NextItemEnvelope.self, from: Data(Self.nextJSON.utf8)).items ?? []
    }

    private func merged(tiered: Bool = true) throws -> [NeedsYouItem] {
        NeedsYouBuilder.merged(
            wire: try wire(),
            approvals: [NeedsYouApprovalInput(id: "ap-1", project: "Pathem", tool: "Bash"),
                        NeedsYouApprovalInput(id: "ap-2", project: "Atlas", tool: "Edit")],
            attention: [NeedsYouAttentionInput(name: "Sampleform", reason: "investigate failing check: container"),
                        NeedsYouAttentionInput(name: "Harvest", reason: "investigate failing check: lint")],
            tiered: tiered)
    }

    // The real shape of `inbox --next --json` (internal/nextitem on main):
    // tier, detail, per-source status and muted_count. One source failed.
    private static let realShapeFailedJSON = #"""
    {"index":1,"total":2,"line":"1 of 2: waiting on your approval (couldn't check: runs)","muted_count":2,
     "sources":{"approvals":{"status":"ok","count":1},"runs":{"status":"error","count":0,"error":"queue unreadable"},
                "snapshot":{"status":"ok","count":1},"stalled":{"status":"ok","count":0}},
     "items":[
      {"id":"approval:Pathem:ap-1","source":"inbox","kind":"approval","tier":"decide","project":"Pathem","urgency":100,
       "reason":"waiting on your approval: git push (12m)","reason_kind":"waiting_on_you","age":"12m","detail":"git push origin main","ref":"ap-1"},
      {"id":"check:Exampleapp","source":"snapshot","kind":"check","tier":"check","project":"Exampleapp","urgency":50,
       "reason":"2 checks failing","reason_kind":"waiting_on_you","action":"commandem check Exampleapp"}]}
    """#

    func testRealShapeFailedSourceIsNeverNothingNeedsYou() throws {
        let env = try JSONDecoder().decode(NextItemEnvelope.self, from: Data(Self.realShapeFailedJSON.utf8))
        let src = NeedsYouSource.read(env)
        XCTAssertEqual(src, .next(env.items ?? [], failed: ["runs"], muted: 2))
        let items = NeedsYouBuilder.merged(wire: env.items ?? [])
        XCTAssertEqual(items.map(\.kind), [.approval, .check], "Go's order is kept; checks are Go's own rows")
        XCTAssertEqual(items.first?.reason, "waiting on your approval: git push", "detail (the command) is never the reason")
        XCTAssertEqual(NeedsYouPanel.mutedLine(2), "2 muted by ack or snooze.")
        XCTAssertNil(NeedsYouPanel.mutedLine(0))
        let empty = try JSONDecoder().decode(NextItemEnvelope.self, from: Data(
            #"{"items":[],"sources":{"runs":{"status":"error","error":"x"}}}"#.utf8))
        if case .next(let w, let failed, _, _) = NeedsYouSource.read(empty) {
            XCTAssertTrue(w.isEmpty); XCTAssertEqual(failed, ["runs"])
        } else { XCTFail("expected .next") }
    }

    func testOtherWorkspaceRowsNeverLeaveAnUnqualifiedAllClear() throws {
        let env = try JSONDecoder().decode(NextItemEnvelope.self, from: Data(
            #"{"items":[],"out_of_workspace":3,"line":"Nothing here (3 more in other workspaces)"}"#.utf8))
        XCTAssertEqual(env.out_of_workspace, 3)
        XCTAssertEqual(NeedsYouSource.read(env), .next([], failed: [], muted: 0, otherWorkspaces: 3))
        XCTAssertEqual(NeedsYouPanel.otherWorkspacesLine(3), "3 more in other workspaces")
        XCTAssertNil(NeedsYouPanel.otherWorkspacesLine(0))
        XCTAssertEqual(NeedsYouPanel.quietTitle(fallback: false, repos: 12, reviewTotal: nil, otherWorkspaces: 3),
                       "Nothing needs you in this workspace")
        XCTAssertEqual(NeedsYouPanel.quietTitle(fallback: false, repos: 12, reviewTotal: nil, otherWorkspaces: 0),
                       "Nothing needs you across 12 repos")
        // An older binary omits the field: decodes, reads as 0, wording unchanged.
        let old = try JSONDecoder().decode(NextItemEnvelope.self, from: Data(#"{"items":[]}"#.utf8))
        XCTAssertNil(old.out_of_workspace)
        XCTAssertEqual(NeedsYouSource.read(old), .next([], failed: [], muted: 0, otherWorkspaces: 0))
        let bad = try JSONDecoder().decode(NextItemEnvelope.self, from: Data(
            #"{"items":[{"kind":"approval","project":"P"}],"out_of_workspace":"many"}"#.utf8))
        XCTAssertEqual(bad.items?.count, 1, "a wrong-typed count must not blank the list")
        XCTAssertNil(bad.out_of_workspace)
        // A negative value is clamped to 0.
        let neg = try JSONDecoder().decode(NextItemEnvelope.self, from: Data(#"{"items":[],"out_of_workspace":-2}"#.utf8))
        XCTAssertEqual(NeedsYouSource.read(neg), .next([], failed: [], muted: 0, otherWorkspaces: 0))
    }

    func testNextPathPreservesTheBinarysOrder() throws {
        // Ranking belongs to Go: on the --next path the shell adds only live
        // approvals (first) and unlisted checks (last), and never reorders.
        let items = try merged(tiered: false)
        XCTAssertEqual(items.map(\.project),
                       ["Atlas", "Pathem", "Harvest", "Mesa-api", "Exampleapp", "Quill-web", "Relay-api", "Sampleform"])
    }

    func testFallbackStalledRowsAreSentencesNotShellCommands() throws {
        let stalled = try JSONDecoder().decode(StalledWidgetEnvelope.self, from: Data(#"""
        {"stalled":[{"project":"H","owned":false,"idle":"5h","suggestion":"adopt with `commandem chat H --agent codex`","source":"codex","session_id":"s"},
                    {"project":"M","owned":true,"idle":"1h","suggestion":"nudge with `commandem nudge M`","source":"claude","session_id":"t"}]}
        """#.utf8)).stalled ?? []
        let items = NeedsYouBuilder.merged(wire: NeedsYouBuilder.fallbackWire(inbox: [], stalled: stalled), tiered: true)
        for i in items { XCTAssertFalse(i.reason.contains("commandem"), i.reason); XCTAssertFalse(i.reason.contains("`")) }
        XCTAssertEqual(items[0].reason, "External session went quiet; open its chat to pick it up")
        XCTAssertEqual(items[1].reason, "Session went quiet; you can nudge it to continue")
        // Only an OWNED session is resumed; an external one opens the Chat.
        XCTAssertEqual(NeedsYouRoute.route(for: items[0]), .projectTab("H", .chat))
        XCTAssertEqual(NeedsYouRoute.route(for: items[1]), .adoptSession(project: "M", session: "t", agent: "claude"))
    }

    func testFallbackQuietLineDoesNotClaimWhatItDidNotRead() {
        XCTAssertEqual(NeedsYouPanel.quietTitle(fallback: true, repos: 56, reviewTotal: nil),
                       "No approvals, runs or stalled sessions across 56 repos")
        XCTAssertEqual(NeedsYouPanel.quietTitle(fallback: true, repos: 56, reviewTotal: 3),
                       "No approvals, runs or stalled sessions across 56 repos")
        XCTAssertEqual(NeedsYouPanel.quietTitle(fallback: true, repos: 56, reviewTotal: 0),
                       "Nothing needs you across 56 repos")
        XCTAssertEqual(NeedsYouPanel.quietTitle(fallback: false, repos: 56, reviewTotal: nil),
                       "Nothing needs you across 56 repos")
    }

    func testRowButtonsDoNotPromiseTheExactItem() {
        for k in [NeedsYouItem.Kind.approval, .plan, .failedRun, .finishedRun, .review, .stalled, .check] {
            XCTAssertNotEqual(k.primaryLabel, "Review", "\(k)")
            XCTAssertNotEqual(k.primaryLabel, "Open", "\(k)")
        }
    }

    // MARK: - Needs you ordering

    func testBinaryFixtureDecodesIncludingTolerance() throws {
        XCTAssertEqual(try wire().count, 6)
        // A newer or sparser binary must decode, never throw or invent fields.
        let sparse = try JSONDecoder().decode(NextItemEnvelope.self,
                                              from: Data(#"{"items":[{"kind":"approval","extra":1}]}"#.utf8))
        XCTAssertEqual(sparse.items?.count, 1)
        XCTAssertNil(sparse.items?.first?.project)
        let none = try JSONDecoder().decode(NextItemEnvelope.self, from: Data(#"{"next":null,"items":[]}"#.utf8))
        XCTAssertEqual(none.items, [])
    }

    func testRankIsByKindNotBinaryUrgency() throws {
        let items = try merged()
        // Spec order: approval and plan, then a failed run, then stalled, then
        // review, then checks. The binary ranks stalled (90, 85) above a plan
        // (70) and a failed run (50); the tiering corrects that, and keeps the
        // binary's own order inside a tier.
        XCTAssertEqual(items.map(\.project),
                       ["Atlas", "Pathem", "Exampleapp", "Relay-api", "Harvest", "Mesa-api", "Quill-web", "Sampleform"])
        XCTAssertEqual(items.map(\.kind),
                       [.approval, .approval, .plan, .failedRun, .stalled, .stalled, .review, .check])
        XCTAssertEqual(items.map { $0.kind.rank }, items.map { $0.kind.rank }.sorted(),
                       "ranks must be non-decreasing top to bottom")
    }

    func testStreamApprovalsAndAttentionAreMergedWithoutDuplicates() throws {
        let items = try merged()
        XCTAssertEqual(items.filter { $0.kind == .approval && $0.ref == "ap-1" }.count, 1,
                       "the stream approval the binary already lists is not repeated")
        XCTAssertTrue(items.contains { $0.kind == .approval && $0.ref == "ap-2" }, "a live approval the binary has not seen is added")
        XCTAssertEqual(items.filter { $0.project == "Harvest" }.count, 1,
                       "a project already listed for a stall is not repeated as a check row")
        XCTAssertEqual(items.last?.kind, .check)
        XCTAssertNil(items.last?.age, "no age is invented for a check row")
    }

    func testFailedAndFinishedRunsAreToldApartAndStalledCarriesItsAgent() throws {
        let items = try merged()
        XCTAssertEqual(items.first { $0.project == "Relay-api" }?.kind, .failedRun)
        XCTAssertEqual(NeedsYouBuilder.kind(of: NextItemWire(kind: "run", reason: "run finished, needs your review (1h)")),
                       .finishedRun)
        let harvest = try XCTUnwrap(items.first { $0.project == "Harvest" })
        XCTAssertEqual(harvest.agent, "codex")
        XCTAssertEqual(harvest.sessionID, "s-9")
        XCTAssertEqual(items.first { $0.project == "Mesa-api" }?.agent, "claude")
        XCTAssertNil(items.first { $0.project == "Pathem" }?.agent,
                     "the merged list names no agent for an approval, so none is shown")
    }

    func testReasonDropsTheAgeTheColumnAlreadyShows() throws {
        let items = try merged()
        XCTAssertEqual(items.first { $0.project == "Pathem" }?.reason, "waiting on your approval: git push origin main")
        XCTAssertEqual(items.first { $0.project == "Harvest" }?.reason,
                       "quiet mid-task: you spoke last and the agent went silent")
        XCTAssertEqual(NeedsYouBuilder.reasonWithoutAge("plain reason", age: "5m"), "plain reason")
        XCTAssertEqual(NeedsYouBuilder.reasonWithoutAge("x (5m)", age: nil), "x (5m)")
    }

    func testCapAndRouteTable() throws {
        XCTAssertEqual(NeedsYouBuilder.cap, 5)
        let items = try merged()
        XCTAssertEqual(items.count - NeedsYouBuilder.cap, 3, "eight rows show five and '+3 more'")
        func route(_ project: String) -> NeedsYouRoute {
            NeedsYouRoute.route(for: items.first { $0.project == project }!)
        }
        XCTAssertEqual(route("Pathem"), .windowCommand("approvals"))
        XCTAssertEqual(route("Exampleapp"), .windowCommand("inbox"))
        XCTAssertEqual(route("Relay-api"), .debrief(runID: "run-3"))
        XCTAssertEqual(route("Harvest"), .projectTab("Harvest", .chat), "owner unknown: never resume")
        XCTAssertEqual(route("Quill-web"), .url("https://example.test/pr/41"))
        XCTAssertEqual(route("Sampleform"), .project("Sampleform"))
    }

    func testOnlyChecksAndStallsCanBeSnoozedOrDismissed() throws {
        for item in try merged() {
            XCTAssertEqual(item.kind.canMute, item.kind == .check || item.kind == .stalled, "\(item.kind)")
        }
    }

    func testFallbackFromTheOlderVerbsFeedsTheSameBuilder() throws {
        let inbox = try JSONDecoder().decode(InboxWidgetEnvelope.self, from: Data(#"""
        {"items":[
          {"kind":"approval","urgency":100,"project":"A","title":"Run tests","detail":"Tool approval needed","ref":"ap-9","action":"approve-tool ap-9"},
          {"kind":"killed","urgency":40,"project":"B","title":"x","ref":"r","action":"queue"},
          {"kind":"run","urgency":50,"project":"C","title":"bump deps","detail":"failed: exit 1","ref":"r-2","action":"queue --receipts"}
        ]}
        """#.utf8))
        let stalled = try JSONDecoder().decode(StalledWidgetEnvelope.self, from: Data(#"""
        {"stalled":[{"project":"D","owned":false,"idle":"2h","suggestion":"Adopt this external session","source":"codex","session_id":"s-1"}]}
        """#.utf8))
        let w = NeedsYouBuilder.fallbackWire(inbox: inbox.items ?? [], stalled: stalled.stalled ?? [])
        XCTAssertFalse(w.contains { $0.kind == "killed" }, "an owner-initiated kill is not something waiting on you")
        let items = NeedsYouBuilder.merged(wire: w)
        XCTAssertEqual(items.map(\.kind), [.approval, .failedRun, .stalled])
        XCTAssertEqual(items.last?.agent, "codex")
    }

    func testRowEqualityIgnoresClosuresButSeesContent() throws {
        let item = try XCTUnwrap(try merged().first)
        let a = NeedsYouRow(item: item, onPrimary: {})
        let b = NeedsYouRow(item: item, onPrimary: { _ = 1 })
        XCTAssertTrue(a == b, "closures are excluded from == (the equatable-row doctrine)")
        let changed = NeedsYouItem(id: item.id, kind: item.kind, project: item.project, reason: "different",
                               age: item.age, agent: item.agent, ref: item.ref)
        XCTAssertFalse(a == NeedsYouRow(item: changed, onPrimary: {}))
    }

    // MARK: - Vitals

    private func summary(running: Int = 0, queued: Int = 0, loaded: Bool = true, stale: Bool = false,
                         quota: HomeQuotaState = .unreported, due: HomeDueSummary? = nil) -> HomeFeedSummary {
        HomeFeedSummary(running: running, queued: queued, runsLoaded: loaded, runsStale: stale,
                        quota: quota, due: due)
    }

    func testQuietVitalsShowOnlyTheThreeAlwaysOnes() {
        let v = HomeVitals.build(tally: NeedsYouTally(total: 0, phase: .ok), summary: summary())
        XCTAssertEqual(v.map(\.id), ["waiting", "running"], "quota lives in the header only")
        XCTAssertEqual(v.first { $0.id == "waiting" }?.tone, .neutral, "zero waiting is not amber")
        XCTAssertEqual(HomeQuotaState.unreported.text, "unreported", "an unknown quota says so, never 0%")
        XCTAssertNil(HomeQuotaState.unreported.fraction)
    }

    func testQueuedAndDueSoonAppearOnlyWhenNonzero() {
        let due = HomeDueSummary(soonCount: 3, overdueCount: 1, next: nil)
        let v = HomeVitals.build(tally: NeedsYouTally(total: 4, phase: .ok),
                                 summary: summary(running: 2, queued: 1, quota: .reported(label: "claude 5h", pct: 91), due: due))
        XCTAssertEqual(v.map(\.id), ["waiting", "running", "queued", "due"])
        XCTAssertEqual(v.first { $0.id == "waiting" }?.tone, .needsYou)
        XCTAssertEqual(v.first { $0.id == "due" }?.tone, .needsYou, "overdue is a need")
        XCTAssertEqual(HomeQuotaState.reported(label: "claude 5h", pct: 91).tone, .needsYou)
        XCTAssertEqual(HomeQuotaState.reported(label: "claude 5h", pct: 91).fraction ?? 0, 0.91, accuracy: 0.001)
        let zeroDue = HomeVitals.build(tally: NeedsYouTally(total: 0, phase: .ok),
                                       summary: summary(due: HomeDueSummary(soonCount: 0, overdueCount: 0, next: nil)))
        XCTAssertFalse(zeroDue.contains { $0.id == "due" })
    }

    func testAFailedSourceLooksDifferentFromZero() {
        let v = HomeVitals.build(tally: NeedsYouTally(total: 2, phase: .failed),
                                 summary: summary(running: 3, stale: true, quota: .unavailable))
        XCTAssertEqual(v.first { $0.id == "waiting" }?.value, "2?")
        // Muted, not red: the one red banner belongs to the list that failed.
        XCTAssertEqual(v.first { $0.id == "waiting" }?.tone, .neutral)
        XCTAssertEqual(v.first { $0.id == "running" }?.value, "3 (stale)")
        XCTAssertEqual(v.first { $0.id == "running" }?.tone, .neutral)
        XCTAssertEqual(HomeQuotaState.unavailable.text, "unavailable")
        XCTAssertEqual(HomeQuotaState.unavailable.tone, .neutral)
        let loading = HomeVitals.build(tally: nil, summary: summary(loaded: false, quota: .loading))
        XCTAssertEqual(loading.map(\.value), ["…", "…"], "loading is not zero either")
    }

    func testQuotaStateFromFleetUsageRows() {
        func row(_ p: String, _ w: String, _ pct: Double?) -> FleetUsageRow {
            FleetUsageRow(provider: p, account: "default", kind: "subscription", window: w,
                          evidence: pct == nil ? "unreported" : "reported", used_pct: pct, source: "t")
        }
        XCTAssertEqual(HomeQuotaState.from(rows: nil, loaded: false), .loading)
        XCTAssertEqual(HomeQuotaState.from(rows: nil, loaded: true), .unavailable)
        XCTAssertEqual(HomeQuotaState.from(rows: [row("claude", "5h", nil)], loaded: true), .unreported)
        XCTAssertEqual(HomeQuotaState.from(rows: [], loaded: true), .unreported)
        XCTAssertEqual(HomeQuotaState.from(rows: [row("claude", "5h", 37), row("codex", "5h", 54.4), row("gemini", "plan", nil)],
                                           loaded: true),
                       .reported(label: "codex 5h", pct: 54))
        XCTAssertEqual(HomeQuotaState.reported(label: "x", pct: 54).text, "x 54%")
    }

    // MARK: - Due soon

    func testDueSummaryUsesOnlyRealDatesAndOpenMissions() throws {
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = TimeZone(identifier: "UTC")!
        let today = try XCTUnwrap(cal.date(from: DateComponents(year: 2026, month: 11, day: 4, hour: 12)))
        func m(_ title: String, _ status: String, _ due: String?) -> CommandemRoadmapBoard.Mission {
            CommandemRoadmapBoard.Mission(project: "P", workingDir: "/p", index: 1, title: title, status: status,
                                          note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: due)
        }
        let s = HomeDue.summarize([m("late", "now", "2026-11-02"), m("soon", "next", "2026-11-08"),
                                   m("far", "later", "2026-11-20"), m("done", "done", "2026-10-01"),
                                   m("undated", "now", nil), m("garbled", "now", "soonish")],
                                  today: today, calendar: cal)
        XCTAssertEqual(s.soonCount, 2)
        XCTAssertEqual(s.overdueCount, 1)
        XCTAssertEqual(s.next?.title, "late")
        XCTAssertEqual(s.next?.when, "2 days overdue")
        XCTAssertEqual(HomeDue.phrase(days: 0), "today")
        XCTAssertEqual(HomeDue.phrase(days: 8), "in 8 days")
        let none = HomeDue.summarize([m("undated", "now", nil)], today: today, calendar: cal)
        XCTAssertEqual(none, HomeDueSummary(soonCount: 0, overdueCount: 0, next: nil),
                       "no date is invented when no Mission has one")
        XCTAssertNil(NeedsYouPanel.dueLine(none))
        XCTAssertEqual(NeedsYouPanel.dueLine(s), "Next due: late (P), 2 days overdue.")
    }

    // MARK: - Chips

    func testHealthyStateProducesNoChips() {
        let machine = MachineWidgetData(
            pressure: MachineWidgetPressure(load_per_core: 0.2, mem_used_pct: 40, saturated: false, top: []),
            clis: [MachineWidgetRow(name: "claude", installed: "2.1", latest: "2.1", behind: false, status: "ok")])
        let monitors = MonitorsWidgetData(checks: [MonitorsWidgetRow(project: "A", url: "u", status: "up", latency_ms: 4)],
                                          deploys: [MonitorsWidgetDeploy(ts: "t", project: "A", version: "v", ok: true, duration_s: 1)])
        let git = ReposWidgetSummary(total: 56, git: 52, dirty: 51, ahead: 9, behind: 0, extra_branches: 52)
        XCTAssertEqual(HomeChips.build(machine: machine, monitors: monitors, boardUnread: 0, reminders: [],
                                       git: git, failed: []), [],
                       "51 dirty repos and 52 extra branches are hygiene, not a chip")
    }

    func testEachAbnormalStateGetsExactlyItsChip() {
        let machine = MachineWidgetData(
            pressure: MachineWidgetPressure(load_per_core: 2, mem_used_pct: 90, saturated: true, top: []),
            clis: [MachineWidgetRow(name: "codex", installed: "1", latest: "2", behind: true, status: "behind"),
                   MachineWidgetRow(name: "claude", installed: "2", latest: "2", behind: false, status: "degraded"),
                   MachineWidgetRow(name: "gemini", installed: "2", latest: "2", behind: false, status: "ok")])
        let monitors = MonitorsWidgetData(checks: [MonitorsWidgetRow(project: "A", url: "u", status: "down", latency_ms: 0)],
                                          deploys: [MonitorsWidgetDeploy(ts: "t", project: "B", version: "v", ok: false, duration_s: 1)])
        let now = Date()
        let iso = ISO8601DateFormatter()
        let reminders = [RemindersWidgetRow(id: "a", label: "x", fires_at: iso.string(from: now.addingTimeInterval(60)), remaining: "1m"),
                         RemindersWidgetRow(id: "b", label: "y", fires_at: iso.string(from: now.addingTimeInterval(86_400)), remaining: "24h")]
        let git = ReposWidgetSummary(total: 56, git: 52, dirty: 1, ahead: 0, behind: 3, extra_branches: 0)
        let chips = HomeChips.build(machine: machine, monitors: monitors, boardUnread: 2, reminders: reminders,
                                    git: git, failed: [], now: now)
        XCTAssertEqual(chips.map(\.id), ["cli", "pressure", "down", "deploy", "board", "reminders", "behind"])
        XCTAssertEqual(chips.first { $0.id == "cli" }?.text, "CLI drift: codex, claude")
        XCTAssertEqual(chips.first { $0.id == "reminders" }?.text, "Reminders due: 1")
        XCTAssertEqual(chips.first { $0.id == "down" }?.tone, .failed)
    }

    func testAFailedSourceShowsAnUnavailableChipInsteadOfNothing() {
        let chips = HomeChips.build(machine: nil, monitors: nil, boardUnread: 0, reminders: nil, git: nil,
                                    failed: ["machine", "monitors", "reminders", "repos"])
        XCTAssertEqual(chips.map(\.id), ["machine", "monitors", "reminders", "git"])
        XCTAssertTrue(chips.allSatisfy { $0.tone == .neutral && $0.text.contains("unavailable") },
                      "a failed source is a muted chip, not a stack of red")
        // Not yet read (nil, not failed) is silent: loading is not an alarm.
        XCTAssertEqual(HomeChips.build(machine: nil, monitors: nil, boardUnread: 0, reminders: nil, git: nil, failed: []), [])
    }

    // MARK: - Layout default and sources

    private func source(_ name: String) throws -> String {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        return try String(contentsOf: root.appendingPathComponent("Sources/CommandemMenuBar/" + name), encoding: .utf8)
    }

    func testNewHomeFilesFollowTheRenderDoctrine() throws {
        for name in ["HomeSurface.swift", "HomeNeedsYou.swift", "HomeVitals.swift", "HomeClassicWidgets.swift"] {
            let text = try source(name)
            XCTAssertFalse(text.contains("@AppStorage"), "\(name): a hot @AppStorage subscribes to every defaults write")
            XCTAssertFalse(text.contains("DispatchQueue.main.sync"), name)
            XCTAssertFalse(text.contains("Process()"), "\(name): no subprocess in a render path")
            XCTAssertFalse(text.contains("chat.streaming") || text.contains("chat.thinking"),
                           "\(name): never read token-rate chat state")
        }
        let needs = try source("HomeNeedsYou.swift")
        XCTAssertTrue(needs.contains(".task {"), "the poll loop lives in .task")
        // The refresh body moved from the view into NeedsYouStore (f83beed42); the
        // assign-only-on-change rule lives with the store now.
        let store = try source("NeedsYouStore.swift")
        XCTAssertTrue(store.contains("if next != source { source = next }"), "assign only on change")
        XCTAssertTrue(needs.contains("equatable()"), "rows are equatable")
        let feed = try source("HomeCommandCenter.swift")
        XCTAssertFalse(feed.contains("atAGlance"), "the second glance bar is gone")
        XCTAssertFalse(feed.contains("refreshGit"), "one repos read feeds the chips, hygiene line and widget")
        XCTAssertEqual(feed.components(separatedBy: "[\"repos\", \"--json\"]").count - 1, 1)
        let overview = try source("OverviewDialog.swift")
        XCTAssertFalse(overview.contains("ReviewQueueSummary(count:"), "the Review tile is off the default page")
        XCTAssertFalse(overview.contains("CommandemUsage.fetch"), "the page-open usage spawn moved to the opt-in Usage block")
        XCTAssertFalse(overview.contains("HomeConnectPhoneButton"), "the phone banner is an opt-in widget")
        XCTAssertFalse(overview.contains("HomeRemindersPanel") || overview.contains("HomeStuckSessionsPanel"),
                       "the duplicate pollers are not mounted on Home")
    }

    func testTheFixedHomeSectionsAreMountedUnconditionally() throws {
        // The default Home is built from always-on elements, not widgets. If a
        // refactor gates one behind the layout pref (or drops it), this fails
        // even though a fresh layout mounts no widget at all.
        let overview = try source("OverviewDialog.swift")
        for needle in ["HomeHeaderLine(", "NeedsYouPanel(", "HomeFleetFeed(", "startWorkSection",
                       "HomeCollapsible(\"Roadmap\"", "HomeCollapsible(\"Log\""] {
            XCTAssertTrue(overview.contains(needle), "Overview lost \(needle)")
        }
        let feed = try source("HomeCommandCenter.swift")
        let body = try XCTUnwrap(feed.range(of: "var body: some View {\n        let _ = RenderWatch.tick(\"HomeFleetFeed\", context: renderContext)"))
        let tail = String(feed[body.lowerBound...])
        let masonry = try XCTUnwrap(tail.range(of: "// OPT-IN WIDGETS (everything"))
        let fixed = String(tail[..<masonry.lowerBound])
        for needle in ["HomeWorkingNowCard(", "HomeVitalsLine(", "HomeChipsRow(", "HomeHygieneLine("] {
            XCTAssertTrue(fixed.contains(needle), "\(needle) must come before, and outside, the optional widget columns")
        }
        XCTAssertFalse(fixed.contains("layout.mounted()"), "fixed sections must not depend on the widget layout")
    }

    func testClassicInboxAndStalledAreHiddenOnceAndStayHiddenUntilOptedIn() {
        var saved = HomeLayout().normalized()
        saved.toggle("inbox"); saved.toggle("stalled"); saved.toggle("fleet")
        let (migrated, version) = saved.migratingDefaultVisibility(fromStoredVersion: 2)
        XCTAssertEqual(version, HomeLayout.currentMigrationVersion)
        XCTAssertFalse(migrated.items.first { $0.id == "inbox" }!.visible, "Needs you already covers it")
        XCTAssertFalse(migrated.items.first { $0.id == "stalled" }!.visible)
        XCTAssertTrue(migrated.items.first { $0.id == "fleet" }!.visible, "other choices survive")
        var optedIn = migrated
        optedIn.toggle("inbox")
        XCTAssertEqual(optedIn.migratingDefaultVisibility(fromStoredVersion: version).layout, optedIn,
                       "an explicit opt-in afterwards is never undone")
        let classic = migrated.showingClassicWidgets()
        XCTAssertTrue(classic.items.first { $0.id == "fleet" }!.visible)
        XCTAssertFalse(classic.items.first { $0.id == "inbox" }!.visible)
        let feed = (try? source("HomeCommandCenter.swift")) ?? ""
        XCTAssertTrue(feed.contains("Hide all widgets (new default)"))
        XCTAssertTrue(feed.contains("Show classic widgets"))
    }

    func testHeaderAndWorkingNowShareOneDefinitionOfWorking() throws {
        let vitals = try source("HomeVitals.swift")
        let overview = try source("OverviewDialog.swift")
        XCTAssertTrue(vitals.contains("HomeWorkingNowCard.workingChats().count"),
                      "the header counts the same chats the Working now card lists")
        XCTAssertFalse(overview.contains("activeChats"),
                       "isRunning (a live claude process) is not what Working now lists")
        XCTAssertFalse(vitals.contains("live\")"), "the header names what it counts: working")
    }

    func testTheQueueReadStartsBeforeTheOpenTimeReads() throws {
        let feed = try source("HomeCommandCenter.swift")
        let first = try XCTUnwrap(feed.range(of: "async let firstQueueRead: Void = pollFast()"))
        let usage = try XCTUnwrap(feed.range(of: "await refreshUsage()\n            await refreshDue()"))
        XCTAssertLessThan(first.lowerBound, usage.lowerBound)
    }

    func testFailedReadsAreMarkedNotSwallowed() throws {
        let stuck = try source("HomeStuckSessionsPanel.swift")
        XCTAssertTrue(stuck.contains("failedRead = true"))
        XCTAssertTrue(stuck.contains("HomeFailureLine"))
        let reminders = try source("HomeRemindersPanel.swift")
        XCTAssertTrue(reminders.contains("failedRead = true"))
        XCTAssertTrue(reminders.contains("HomeFailureLine"))
        let feed = try source("HomeCommandCenter.swift")
        XCTAssertTrue(feed.contains("markFailed(\"queue\", nr == nil)"))
        // Usage now retains prior rows in the shared store; nil is no longer
        // the read-failure signal. Unsupported/unknown quota is valid data.
        XCTAssertTrue(feed.contains("markFailed(\"usage\", store.lastError != nil)"))
    }

    // MARK: - Standing snapshot cases, rendered from a test run

    func testRenderRedesignCases() throws {
        _ = NSApplication.shared
        let supplied = ProcessInfo.processInfo.environment["COMMANDEM_HOME_REDESIGN_SNAPSHOT_DIR"]
        let root = supplied.map { URL(fileURLWithPath: $0) }
            ?? FileManager.default.temporaryDirectory.appendingPathComponent("home-redesign-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { if supplied == nil { try? FileManager.default.removeItem(at: root) } }
        let cases = Snapshot.homeRedesignCases()
        XCTAssertEqual(cases.count, 18, "12 standing cases + 4 other-workspaces cases + 2 stale-quota cases")
        XCTAssertTrue(cases.contains { $0.name == "home-redesign-quota-stale-dark" })
        for c in cases {
            let host = NSHostingView(rootView: AnyView(c.make().frame(width: c.size.width, height: c.size.height)
                .background(Color(nsColor: .windowBackgroundColor))))
            host.frame = NSRect(origin: .zero, size: c.size)
            let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: c.size.width, height: c.size.height),
                                  styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host
            window.initialFirstResponder = nil
            window.setIsVisible(true)
            window.makeFirstResponder(nil)
            defer { window.contentView = nil; window.close() }
            // Settle until the pixels stop changing (0.4 s quiet), never
            // longer than the old fixed 1.2 s: same worst case, ~16 x 0.7 s
            // less in the common case (was 20.4 s for 16 fixed waits).
            Snapshot.settleUntilStable(host: host, hardCap: 1.2)
            host.layoutSubtreeIfNeeded()
            let image = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
            host.cacheDisplay(in: host.bounds, to: image)
            let png = try XCTUnwrap(image.representation(using: .png, properties: [:]))
            XCTAssertGreaterThan(png.count, 8_000, "\(c.name) rendered blank")
            try png.write(to: root.appendingPathComponent(c.name + ".png"))
        }
    }
}
