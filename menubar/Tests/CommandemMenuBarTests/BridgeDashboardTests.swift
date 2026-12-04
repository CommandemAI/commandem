import Darwin
import XCTest
@testable import CommandemMenuBar

/// The Bridge dashboard (Mission m-fd46e6ce): tile counts from fixture data
/// through the same plan the pane draws, unknown never read as zero, tile
/// clicks that scroll to their section, capped sections, the Failed tile and
/// its list agreeing, and the Fleet grouping.
final class BridgeDashboardTests: XCTestCase {
    private func derive(_ input: BridgeInput, _ scope: BridgeScope = .all, failedOnly: Bool = false) -> BridgeDerived {
        BridgeDashboard.derive(input: input, scope: scope, debriefFailedOnly: failedOnly, now: BridgeFixtures.now)
    }

    private func rows(_ items: [BridgeDashItem]) -> [BridgeRow] {
        items.compactMap { if case .row(let r) = $0 { return r }; return nil }
    }

    private func headers(_ items: [BridgeDashItem]) -> [BridgeSectionID] {
        items.compactMap { if case .header(let id, _, _) = $0 { return id }; return nil }
    }

    func testSquadronsHeaderIsShownEmptyForTheLaunchButton() {
        for input in [BridgeFixtures.dashboardEmpty, BridgeFixtures.dashboardBusy] {
            let items = derive(input).items
            let squadronHeaders = items.compactMap { item -> Int? in
                if case .header(.squadrons, let count, _) = item { return count }; return nil
            }
            XCTAssertEqual(squadronHeaders.count, 1, "exactly one Squadrons header, so Launch squadron is always reachable")
        }
        let empty = derive(BridgeFixtures.dashboardEmpty).items
        XCTAssertTrue(empty.contains { if case .header(.squadrons, 0, _) = $0 { return true }; return false })
    }

    func testTileCountsComeFromTheFixture() {
        let c = derive(BridgeFixtures.dashboardBusy).counts
        XCTAssertEqual(c.waiting, .exact(3), "approval, plan and failed run")
        XCTAssertEqual(c.running, .exact(3), "executing, planning and executing; awaiting approval is not in flight")
        XCTAssertEqual(c.queued, .exact(3))
        XCTAssertEqual(c.failedLastDay, 2)
        XCTAssertEqual(c.usage.map(\.label), ["Claude · personal", "Codex · work", "Gemini"])

        let tiles = BridgeDashboard.tiles(c)
        XCTAssertEqual(tiles.map(\.id), ["waiting", "running", "queued", "failed", "usage"])
        XCTAssertEqual(tiles.first?.label, "Decisions")
        XCTAssertEqual(tiles.map(\.value), ["3", "3", "3", "2", "88%"])
        XCTAssertEqual(tiles[0].systemImage, "exclamationmark.bubble.fill")
        XCTAssertEqual(tiles[1].systemImage, "waveform")
        XCTAssertEqual(tiles[0].tone, .needsYou)
        XCTAssertEqual(tiles[3].tone, .failed)
        XCTAssertEqual(tiles[4].detail, "Codex · work, highest of 3", "the Usage tile names the account its value is")
    }

    func testAFailedQueueReadIsUnknownNotZero() {
        var input = BridgeFixtures.dashboardBusy
        input.runs = []
        input.runsState = .failed("commandem queue: exit 1")
        let d = derive(input)
        XCTAssertEqual(d.counts.running, .unknown)
        XCTAssertEqual(d.counts.queued, .unknown)
        let tiles = BridgeDashboard.tiles(d.counts)
        XCTAssertEqual(tiles[1].value, "Unknown")
        XCTAssertEqual(tiles[2].value, "Unknown")
        XCTAssertTrue(tiles[1].unknown)
        XCTAssertNil(d.plan.idleLine, "a failed read never says nothing is running")
        XCTAssertTrue(d.items.contains { if case .note(let t) = $0 { return t.contains("Runs could not be read") }; return false })
    }

    func testAFailedWaitingReadIsAtLeastOrUnknown() {
        var input = BridgeFixtures.dashboardBusy
        input.needsYouPhase = .failed
        XCTAssertEqual(derive(input).counts.waiting, BridgeCount(value: 3, partial: true))
        XCTAssertEqual(BridgeDashboard.tiles(derive(input).counts)[0].value, "3+")
        input.needsYou = []
        XCTAssertEqual(derive(input).counts.waiting, .unknown)
        input.needsYouPhase = .loading
        let loading = BridgeDashboard.tiles(derive(input).counts)[0]
        XCTAssertEqual(loading.value, "Loading…")
        XCTAssertNil(loading.detail)
        XCTAssertFalse(loading.unknown)
    }

    func testQuietSessionsAreNotWaitingOnYou() {
        var input = BridgeFixtures.dashboardBusy
        var stalled = NeedsYouItem(id: "stalled:Pathem:claude:s1", kind: .stalled, project: "Pathem",
                                   reason: "stopped mid-job", age: "2h", ref: "s1")
        stalled.reasonKind = "stopped_mid_job"
        var oddBlocked = NeedsYouItem(id: "b1", kind: .blocked, project: "Pathem", reason: "quiet", ref: "b1")
        oddBlocked.reasonKind = "agent_silent"
        input.needsYou += [stalled, oddBlocked]
        XCTAssertEqual(derive(input).counts.waiting, .exact(3), "only Go's waiting_on_you decisions count")
    }

    func testEmptyFleetReadsZero() {
        let c = derive(BridgeFixtures.dashboardEmpty).counts
        XCTAssertEqual([c.waiting, c.running, c.queued], [.exact(0), .exact(0), .exact(0)])
        XCTAssertEqual(c.failedLastDay, 0)
    }

    func testProjectScopeCountsOnlyThatProject() {
        let c = derive(BridgeFixtures.dashboardBusy, .project("Pathem")).counts
        XCTAssertEqual(c.waiting, .exact(1))
        XCTAssertEqual(c.running, .exact(0))
        XCTAssertEqual(c.queued, .exact(1))
        XCTAssertEqual(c.failedLastDay, 1)
    }

    func testTilesScrollToTheirSections() {
        let items = derive(BridgeFixtures.dashboardBusy).items
        XCTAssertEqual(BridgeDashboard.target(forTile: "waiting", in: items), BridgeAnchor.waiting.id)
        XCTAssertEqual(BridgeDashboard.target(forTile: "running", in: items), BridgeAnchor.running.id)
        XCTAssertEqual(BridgeDashboard.target(forTile: "queued", in: items), BridgeAnchor.queued.id)
        XCTAssertEqual(BridgeDashboard.target(forTile: "failed", in: items), BridgeAnchor.debrief.id)
        XCTAssertNil(BridgeDashboard.target(forTile: "usage", in: items), "Usage opens the Usage pane")
        for a in [BridgeAnchor.waiting, .running, .queued, .debrief] {
            XCTAssertEqual(items.filter { $0.anchor == a }.count, 1, "one scroll target for \(a)")
        }
    }

    func testFailedTileAndItsListAgree() {
        let now = BridgeFixtures.now
        // 30 failures inside 24h: more than the recent cap of 12.
        let receipts = (0..<30).compactMap {
            BridgeFixtures.receipt(id: "f\($0)", project: "P", task: "t", reason: $0 % 2 == 0 ? "error" : "gate-rejected", minutesAgo: $0 * 10)
        }
        let f = BridgeLive.finished(from: receipts, now: now)
        XCTAssertEqual(f?.failedLastDay, 30)
        var input = BridgeFixtures.dashboardBusy
        input.finished = f
        input.recent = BridgeLive.recent(from: receipts)
        input.failedRecent = BridgeLive.failedLastDay(from: receipts, now: now)
        XCTAssertEqual(input.recent?.count, BridgeLive.recentCap)
        XCTAssertEqual(input.failedRecent?.count, 30, "the failed list is the full 24h set, not the recent cap")
        let d = derive(input, failedOnly: true)
        guard case .debrief(let card)? = d.items.first(where: { if case .debrief = $0 { return true }; return false })
        else { return XCTFail("Debrief card missing") }
        XCTAssertTrue(card.failedOnly)
        XCTAssertEqual(card.total, d.counts.failedLastDay)
        XCTAssertEqual(card.runs.count, BridgeDashboard.debriefShown)
        XCTAssertTrue(card.runs.allSatisfy(\.failed))
    }

    func testSectionsAreCappedWithShowAll() {
        let d = derive(BridgeFixtures.dashboardMany)
        XCTAssertEqual(rows(d.items).filter { $0.kind == .waitingTool }.count, BridgeDashboard.cardCap)
        XCTAssertTrue(d.items.contains { if case .more(.waiting, 24) = $0 { return true }; return false })
        XCTAssertTrue(d.items.contains { if case .more(.queued, _) = $0 { return true }; return false })
        XCTAssertLessThanOrEqual(d.items.count, 40, "the screen never composes hundreds of cards")
    }

    func testFiftyProjectFleetStaysCapped() {
        let crowded = BridgeFixtures.dashboardCrowded
        let d = derive(crowded)
        guard case .fleet(let fleet)? = d.items.first(where: { if case .fleet = $0 { return true }; return false })
        else { return XCTFail("Fleet missing") }
        XCTAssertEqual(fleet.total, 50)
        XCTAssertEqual(fleet.active.count, BridgeFleet.cardCap)
        XCTAssertEqual(fleet.hiddenActive, 50 - BridgeFleet.cardCap)
        XCTAssertLessThanOrEqual(d.items.filter { if case .squadron = $0 { return true }; return false }.count, BridgeDashboard.squadronCap)
        XCTAssertLessThanOrEqual(rows(d.items).count, 4 * BridgeDashboard.cardCap, "every card section capped")
        // Measure thread CPU time (not wall-clock Date) with the fixture
        // constructed outside the loop so concurrent load preemption and
        // repeated JSON fixture decoding do not flake the 50 ms derive budget.
        let startNS = clock_gettime_nsec_np(CLOCK_THREAD_CPUTIME_ID)
        for _ in 0..<20 { _ = derive(crowded) }
        let elapsedSeconds = Double(clock_gettime_nsec_np(CLOCK_THREAD_CPUTIME_ID) - startNS) / 1_000_000_000
        XCTAssertLessThan(elapsedSeconds / 20, 0.05, "deriving the crowded screen stays under 50 ms CPU")
    }

    func testDerivedScreenIsCachedPerInput() {
        let cache = BridgeDashboardCache()
        let input = BridgeFixtures.dashboardBusy
        let key = BridgeDashboardCache.Key(input: input, scope: "", debriefFailedOnly: false)
        for _ in 0..<5 { _ = cache.derived(key) { derive(input) } }
        XCTAssertEqual(cache.builds, 1)
        _ = cache.derived(.init(input: input, scope: "", debriefFailedOnly: true)) { derive(input, failedOnly: true) }
        XCTAssertEqual(cache.builds, 2)
    }

    func testApprovalCardsHandOffToTheInboxWithAPreview() {
        var input = BridgeFixtures.dashboardBusy
        input.needsYou = input.needsYou.map { var i = $0; if i.kind == .approval { i.preview = "git push origin main" }; return i }
        let tool = BridgePlan.section(.waiting, in: derive(input).plan)?.rows.first { $0.kind == .waitingTool }
        XCTAssertEqual(tool?.detail, "git push origin main")
        XCTAssertEqual(tool?.actions.map(\.verb), [.reviewApproval, .open], "no inline decision: the Inbox owns it")
        XCTAssertEqual(BridgeActionMap.effect(verb: .reviewApproval, id: "appr-1", context: BridgeActionContext()), .handoff(.approvals))
    }

    func testWireApprovalCarriesReasonKindAndCommand() {
        let w = NextItemWire(id: "a1", source: "inbox", kind: "approval", project: "P", reason: "waiting on your approval: Bash",
                             reason_kind: "waiting_on_you", ref: "ap1", detail: "make deploy")
        let item = NeedsYouBuilder.item(from: w)
        XCTAssertEqual(item.reasonKind, "waiting_on_you")
        XCTAssertEqual(item.preview, "make deploy")
    }

    func testFleetShowsFailedFirstAndKeepsQuietProjectsOutOfTheCards() throws {
        let failed = try XCTUnwrap(BridgeFixtures.receipt(
            id: "run-failed", project: "Zulu Failed", task: "Run fixtures",
            reason: "verify-failed", minutesAgo: 20))
        let input = BridgeInput(
            needsYou: [NeedsYouItem(id: "approval", kind: .approval, project: "Alpha Waiting",
                                   reason: "Waiting on an answer", ref: "offer")],
            failedRecent: [failed],
            fleet: [
                BridgeFleetProject(name: "A Quiet"),
                BridgeFleetProject(name: "Recent", lastActivity: BridgeFixtures.ago(25)),
                BridgeFleetProject(name: "Alpha Waiting"),
                BridgeFleetProject(name: "Zulu Failed"),
            ],
            recent: [failed])
        let fleet = try XCTUnwrap(derive(input).items.first {
            if case .fleet = $0 { return true }
            return false
        })
        guard case .fleet(let selection) = fleet else { return XCTFail("Fleet missing") }
        XCTAssertEqual(selection.active.map(\.project.name), ["Zulu Failed", "Alpha Waiting", "Recent"])
        XCTAssertEqual(selection.quiet.map(\.project.name), ["A Quiet"])
        XCTAssertEqual(selection.active.map(\.action.label), ["Retry", "Open chat", "Open"])
        XCTAssertEqual(selection.active.map(\.action.targetID), ["run-failed", "Alpha Waiting", "Recent"])
    }

    func testFleetUsesRiskBeforeRunningAndReviewsOnlyWithAnOpenResult() throws {
        let projects = [
            BridgeFleetProject(name: "Stale", lastActivity: BridgeFixtures.ago(8 * 24 * 60)),
            BridgeFleetProject(name: "Recent", lastActivity: BridgeFixtures.ago(20)),
            BridgeFleetProject(name: "Review"),
            BridgeFleetProject(name: "Running", activeChatAgents: ["codex"]),
            BridgeFleetProject(name: "Risk", mission: BridgeMissionProgress(title: "Ship it", deadline: .atRisk)),
        ]
        let receipt = try XCTUnwrap(BridgeFixtures.receipt(
            id: "finished", project: "Review", task: "Run fixtures", reason: "done",
            branch: "work/example", branchState: "open", minutesAgo: 30))
        let work = try XCTUnwrap(BridgeFixtures.run(id: "running", project: "Running", task: "Write tests",
                                                   phase: "executing", agent: "claude"))
        let input = BridgeInput(runs: [work], recent: [receipt])
        let fleet = BridgeFleet.select(projects, input: input, scope: .all, now: BridgeFixtures.now)
        XCTAssertEqual(fleet.active.map(\.project.name), ["Risk", "Running", "Recent", "Review"])
        XCTAssertEqual(fleet.active.map(\.action.label), ["Open", "Open chat", "Open", "Review"])
        XCTAssertEqual(fleet.active[1].liveWork, "2 agents running: Claude on Write tests")
        XCTAssertEqual(fleet.active.last?.action.targetID, "finished")
        XCTAssertEqual(fleet.quiet.map(\.project.name), ["Stale"])
    }

    func testFleetChatActivitySuppressesTheIdleSummary() {
        let input = BridgeInput(fleet: [BridgeFleetProject(name: "Live", activeChatAgents: ["codex"])])
        XCTAssertNil(derive(input).plan.idleLine)
    }

    func testFleetChatActionKeepsTheNamedProject() throws {
        let action = BridgeAction(verb: .openChat, targetID: "Example Project", label: "Open chat")
        let decoded = try XCTUnwrap(BridgeDoc.url(for: action).flatMap(BridgeDoc.action(from:)))
        XCTAssertEqual(BridgeActionMap.effect(verb: decoded.verb, id: decoded.id, context: .init()),
                       .openProjectChat("Example Project"))
    }

    func testCurrentMissionIsTheFirstNow() {
        func m(_ project: String, _ index: Int, _ status: String, _ title: String) -> CommandemRoadmapBoard.Mission {
            CommandemRoadmapBoard.Mission(project: project, workingDir: "/x", index: index, title: title, status: status,
                                          note: nil, issue: nil, tasksDone: 1, tasksTotal: 4, due: nil)
        }
        let cur = BridgeFleet.currentMissions([m("P", 3, "now", "Third"), m("P", 1, "next", "First"), m("P", 2, "now", "Second")])
        XCTAssertEqual(cur["P"]?.title, "Second")
    }
}
