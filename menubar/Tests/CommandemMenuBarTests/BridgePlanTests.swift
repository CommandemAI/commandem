import XCTest
@testable import CommandemMenuBar

final class BridgePlanTests: XCTestCase {
    private func ids(_ plan: BridgePlan) -> [BridgeSectionID] { plan.sections.map(\.section) }
    private func plan(_ input: BridgeInput, _ scope: BridgeScope = .all) -> BridgePlan {
        BridgePlan.plan(input: input, scope: scope)
    }

    func testFixturesDecodeThroughTheRealDecoders() {
        let t = BridgeFixtures.trouble
        XCTAssertEqual(t.signals?.count, 8)
        XCTAssertEqual(t.signals?.first { $0.id == "check:Pathem" }?.fix?.state, "staged")
        XCTAssertEqual(t.signals?.first { $0.id == "service:api" }?.tier, 1)
        XCTAssertEqual(t.runs.count, 6)
        XCTAssertEqual(t.runs.first { $0.id == "run-r2" }?.node, "studio")
        XCTAssertEqual(BridgeFixtures.review.receipts.count, 4)
    }

    func testIdleHasQuietLinesOnlyAndAnIdleSentence() {
        let p = plan(BridgeFixtures.idle)
        XCTAssertEqual(ids(p), [.toReview, .quota, .sites, .hygiene])
        XCTAssertEqual(p.idleLine, "Nothing running or waiting.")
        XCTAssertNil(p.healthNote)
        XCTAssertFalse(p.showStopAll)
        XCTAssertEqual(BridgePlan.section(.hygiene, in: p)?.line, "Project hygiene: 2 projects have findings")
        XCTAssertEqual(BridgePlan.section(.sites, in: p)?.line, "Sites: 1 of 1 up")
        XCTAssertEqual(BridgePlan.section(.quota, in: p)?.line, "Quota: \(ChatAgentPrefs.label("claude")) 37% used")
        XCTAssertEqual(BridgePlan.section(.toReview, in: p)?.line, "To review: 4 finished since yesterday, 1 failed, 2 left a branch")
    }

    func testBusyOrderIsFixedAndCountsAreExact() {
        let p = plan(BridgeFixtures.busy)
        XCTAssertEqual(ids(p), [.waiting, .running, .queued, .squadrons, .toReview, .quota, .sites, .hygiene])
        XCTAssertEqual(BridgePlan.section(.waiting, in: p)?.total, 3)
        XCTAssertEqual(BridgePlan.section(.running, in: p)?.total, 1, "run-r1 folds into its squadron")
        XCTAssertEqual(BridgePlan.section(.queued, in: p)?.total, 3)
        XCTAssertNil(p.idleLine)
        XCTAssertTrue(p.showStopAll)
        XCTAssertEqual(p.windowNote, NeedsYouSummary.windowNote)
    }

    func testTroubleComesFirstAfterWaitingAndIsOrderedByKind() {
        let p = plan(BridgeFixtures.trouble)
        XCTAssertEqual(Array(ids(p).prefix(3)), [.waiting, .trouble, .running])
        let kinds = BridgePlan.section(.trouble, in: p)?.rows.map(\.kind)
        XCTAssertEqual(kinds, [.troubleSite, .troubleCheck, .troubleQuota, .troubleOutpost])
    }

    func testFixActionFollowsTheFixState() {
        let p = plan(BridgeFixtures.trouble)
        let rows = BridgePlan.section(.trouble, in: p)?.rows ?? []
        let site = rows.first { $0.kind == .troubleSite }
        XCTAssertFalse(site?.actions.contains { $0.verb == .fix } == true, "Fix with an agent is hidden until slice 7 exists")
        let check = rows.first { $0.kind == .troubleCheck }
        XCTAssertEqual(check?.fixState, "staged")
        XCTAssertFalse(check?.actions.contains { $0.verb == .fix } == true, "a staged fix is not offered twice")
        XCTAssertTrue(check?.actions.contains { $0.verb == .goTo } == true)
    }

    func testResolvedFixLeavesTrouble() {
        var input = BridgeFixtures.trouble
        input.signals = input.signals?.map { var s = $0; if s.id == "service:api" { s.fix = .init(state: "resolved", runID: "x", at: nil, reason: nil) }; return s }
        let rows = BridgePlan.section(.trouble, in: plan(input))?.rows ?? []
        XCTAssertFalse(rows.contains { $0.id == "service:api" })
    }

    func testStaleCLIShowsRunsAndNeedsYouOnlyAndSaysSo() {
        let p = plan(BridgeFixtures.staleCLI)
        XCTAssertEqual(ids(p), [.waiting, .running, .queued, .squadrons, .toReview])
        XCTAssertEqual(p.healthNote, BridgePlan.staleCLINote)
        XCTAssertNil(BridgePlan.section(.trouble, in: p))
        XCTAssertNil(BridgePlan.section(.quota, in: p))
    }

    func testStaleCLIWithNothingRunningDoesNotPaintAllQuiet() {
        var input = BridgeFixtures.staleCLI
        input.needsYou = []; input.runs = []
        let p = plan(input)
        XCTAssertEqual(p.healthNote, BridgePlan.staleCLINote, "the stale-CLI sentence stays next to the idle line")
        XCTAssertNil(BridgePlan.section(.hygiene, in: p))
    }

    func testUnreadHealthSaysItIsNotRead() {
        var input = BridgeFixtures.busy
        input.signals = nil
        let p = plan(input)
        XCTAssertEqual(p.healthNote, BridgePlan.notReadNote)
        XCTAssertNil(BridgePlan.section(.sites, in: p))
    }

    func testHygieneAndUnknownQuotaCanNeverEnterTrouble() {
        var input = BridgeFixtures.idle
        let forced = [
            BridgeFixtures.signal(id: "health:X", kind: "project-health", state: "fail", severity: "critical",
                                  summary: "X findings", project: "X", tier: 1),
            BridgeFixtures.signal(id: "quota:u", kind: "capacity", state: "unknown", severity: "info",
                                  summary: "unknown window", provider: "codex", tier: 3),
        ].compactMap { $0 }
        input.signals = forced
        let p = plan(input)
        XCTAssertNil(BridgePlan.section(.trouble, in: p))
        XCTAssertNil(BridgePlan.section(.quota, in: p), "an unknown window is never printed as a percentage")
    }

    func testProjectScopeNeverLeaksAnotherProject() {
        let p = plan(BridgeFixtures.trouble, .project("Pathem"))
        for section in p.sections { for row in section.rows { XCTAssertEqual(row.project, "Pathem", "\(section.section) leaked \(row.id)") } }
        XCTAssertNil(BridgePlan.section(.quota, in: p))
        XCTAssertTrue(BridgePlan.section(.squadrons, in: p)?.squadrons.isEmpty ?? true, "another project's squadron never leaks")
        XCTAssertEqual(BridgePlan.section(.toReview, in: p)?.line, "To review: open Review for Pathem.",
                       "all-project finished counts are not shown as this project's")
    }

    func testChecksLineOnlyInProjectScopeAndNeverWhenFailing() {
        var input = BridgeFixtures.idle
        input.checks = .results(passing: 3, failing: 0)
        XCTAssertNil(BridgePlan.section(.checks, in: plan(input, .all)))
        XCTAssertEqual(BridgePlan.section(.checks, in: plan(input, .project("Pathem")))?.line, "Checks: 3 passing")
        input.checks = .results(passing: 2, failing: 1)
        XCTAssertNil(BridgePlan.section(.checks, in: plan(input, .project("Pathem"))))
        input.checks = .unknown
        XCTAssertEqual(BridgePlan.section(.checks, in: plan(input, .project("Pathem")))?.line, "Checks: unknown (no result recorded)")
        input.checks = .noCommand
        XCTAssertNil(BridgePlan.section(.checks, in: plan(input, .project("Pathem"))))
    }

    func testFailedSourceIsNamedNotEmpty() {
        var input = BridgeFixtures.idle
        input.sourceErrors = ["services": "could not read monitor.json"]
        input.signals = input.signals?.filter { $0.kind != "service" }
        let line = BridgePlan.section(.sites, in: plan(input))?.line
        XCTAssertEqual(line, "Sites: could not read services (could not read monitor.json)")
    }

    func testMissingFinishedFactsReadUnknown() {
        var input = BridgeFixtures.idle
        input.finished = BridgeFinished(count: 3, failed: nil, withBranch: nil, since: nil, project: nil)
        XCTAssertEqual(BridgePlan.section(.toReview, in: plan(input))?.line, "To review: 3 finished, failed unknown, branches unknown")
        input.finished = nil
        XCTAssertEqual(BridgePlan.section(.toReview, in: plan(input))?.line, "To review: not read yet. Open Review.")
    }

    func testPlanIsDeterministic() {
        XCTAssertEqual(plan(BridgeFixtures.trouble), plan(BridgeFixtures.trouble))
    }

    func testRowsKeepTheirTotalPastTheCap() {
        let p = plan(BridgeFixtures.scaled(runs: 40))
        let q = BridgePlan.section(.queued, in: p)
        XCTAssertGreaterThan(q?.total ?? 0, BridgePlan.rowCap)
        XCTAssertEqual(q?.rows.count, q?.total, "the plan keeps every row; the document applies the cap")
    }

    func testOriginSignalLinksARunToItsSignalSummary() {
        var input = BridgeFixtures.trouble
        input.runs.append(BridgeFixtures.run(id: "run-fix", project: "Pathem", task: "Fix go test", phase: "executing",
                                             origin: "check:Pathem")!)
        let row = BridgePlan.section(.running, in: plan(input))?.rows.first { $0.id == "run-fix" }
        XCTAssertEqual(row?.forSummary, "Pathem: go test failing")
    }
}
