import XCTest
@testable import CommandemMenuBar

final class WorkPaneBackTests: XCTestCase {
    @MainActor
    func testDetachOwnerReleasesTheWindowAndLeavesTheCallbacksInert() {
        final class Owner { var calls = 0 }
        weak var weakOwner: Owner?
        let host = WorkPaneHost()
        do {
            let o = Owner(); weakOwner = o
            host.close = { o.calls += 1 }
            host.handoff = { _ in o.calls += 1 }
        }
        XCTAssertNotNil(weakOwner, "control: the host's callbacks do retain the owner")
        host.detachOwner()
        XCTAssertNil(weakOwner, "detaching releases the owner")
        host.close(); host.handoff(.pane(.usage))        // inert, no crash

        weak var weakTarget: Owner?
        let actions = MatrixPaneActions()
        do {
            let o = Owner(); weakTarget = o
            actions.selectProject = { _ in o.calls += 1 }
            actions.openSession = { _ in o.calls += 1 }
        }
        XCTAssertNotNil(weakTarget)
        actions.detach()
        XCTAssertNil(weakTarget)
    }

    func testReplayHandoffAndReturnSteps() {
        XCTAssertEqual(WorkPaneHandoff.replayFrom(runID: "r1", back: .receipts(filter: "gpt", period: .thirtyDays)).steps,
                       [.openReplayFrom(runID: "r1", back: .receipts(filter: "gpt", period: .thirtyDays))])
        XCTAssertEqual(WorkPaneHandoff.backFromReplay.steps, [.returnFromReplay])
        XCTAssertEqual(ReplayReturn.receipts(filter: "", period: .day).title, "Run Reports")
        XCTAssertEqual(ReplayReturn.monitor.title, ProductWorkspace.monitor.title)
    }

    // MARK: Second review

    func testAdmissionOrder() {
        func d(_ cur: WorkPane?, _ req: WorkPane, dirty: Bool = false, sheet: Bool = false, ok: Bool = false) -> WorkPaneAdmission {
            WorkPaneAdmission.decide(current: cur, requested: req, dirty: dirty, sheetUp: sheet, handoffApproved: ok)
        }
        XCTAssertEqual(d(nil, .plan, dirty: true, sheet: true), .open)
        XCTAssertEqual(d(.plan, .plan, dirty: true), .open, "same-pane reopen keeps its mounted state")
        XCTAssertEqual(d(.plan, .monitor), .open)
        XCTAssertEqual(d(.plan, .monitor, dirty: true), .askFirst)
        XCTAssertEqual(d(.plan, .monitor, sheet: true), .refuseSheetUp)
        XCTAssertEqual(d(.plan, .monitor, dirty: true, sheet: true), .refuseSheetUp)
        XCTAssertEqual(d(.receipts, .replay, dirty: true, sheet: true, ok: true), .open, "the pane's own hand-off")
    }

    @MainActor
    func testTransitionAsksThenContinuesOrDropsTheRoute() {
        let host = WorkPaneHost()
        var closed = 0, went = 0
        host.close = { closed += 1 }
        XCTAssertFalse(host.askBeforeTransition { went += 1 }, "nothing at risk: caller proceeds")
        host.hasUnsavedWork = { true }
        XCTAssertTrue(host.askBeforeTransition { went += 1 })
        XCTAssertTrue(host.confirmingDiscard)
        host.cancelDiscard()                       // Keep editing
        XCTAssertEqual(went, 0); XCTAssertNil(host.pendingTransition)
        XCTAssertTrue(host.askBeforeTransition { went += 1 })
        host.confirmDiscard()                      // Discard and continue
        XCTAssertEqual(went, 1); XCTAssertEqual(closed, 0, "continues to the requested route instead of closing")
        host.confirmDiscard()
        XCTAssertEqual(closed, 1, "a plain discard still closes")
    }

    @MainActor
    func testTwoMountsOfTheSamePaneDoNotAliasTheirTeardown() {
        let host = WorkPaneHost()
        host.willOpen(.receipts, current: nil)
        let control = host.generation              // the old shared token
        let controlReplacement = host.generation
        XCTAssertEqual(control, controlReplacement, "control: the per-pane generation cannot tell mounts apart")

        let outgoing = host.claimMount()
        let replacement = host.claimMount()        // a second run-report open: new .id, same enum case
        host.escapeConsumer = { true }             // the replacement installed its handlers first
        host.reset(generation: outgoing)           // the outgoing mount's late onDisappear
        XCTAssertNotNil(host.escapeConsumer, "a predecessor's teardown must not wipe its replacement")
        host.reset(generation: replacement)
        XCTAssertNil(host.escapeConsumer)
    }

    func testReconciliationKeepsUnrelatedTypedFields() {
        func m(priority: Int?, end: String?) -> CommandemRoadmapBoard.Mission {
            var c = CommandemRoadmapBoard.Mission(project: "p", workingDir: "", missionID: "m-00000001", index: 1,
                title: "t", status: "now", note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: nil, pinned: nil)
            c.priority = priority; c.plannedEnd = end
            return c
        }
        let old = m(priority: nil, end: nil)
        let typed = PlanPlanningDraft.Fields(priority: 2, estimate: "", start: "", end: "2026-12-0", dependencies: "")
        // Priority saved as P2: the half-typed End survives, Priority matches the save.
        let afterSave = PlanPlanningDraft.reconciled(current: typed, old: old, new: m(priority: 2, end: nil))
        XCTAssertEqual(afterSave.end, "2026-12-0")
        XCTAssertEqual(afterSave.priority, 2)
        // A poll that changed End itself takes the saved value; Priority is untouched.
        let afterPoll = PlanPlanningDraft.reconciled(current: typed, old: old, new: m(priority: nil, end: "2027-01-01"))
        XCTAssertEqual(afterPoll.end, "2027-01-01")
        XCTAssertEqual(afterPoll.priority, 2)
    }

    func testDebriefReadinessLooksAtTheHostingWindowOnly() {
        // Window A has a sheet; the Debrief is requested in window B, which is free.
        let hosted = DebriefOpenPlan.readiness(hosted: true, hostVisible: true, hostSheetUp: false,
                                               anyVisible: true, anySheetUp: true)
        XCTAssertTrue(hosted.ready); XCTAssertFalse(hosted.sheetUp)
        // Not found yet / hidden: not ready, even though another window is visible.
        XCTAssertFalse(DebriefOpenPlan.readiness(hosted: true, hostVisible: nil, hostSheetUp: false,
                                                 anyVisible: true, anySheetUp: false).ready)
        XCTAssertTrue(DebriefOpenPlan.readiness(hosted: true, hostVisible: true, hostSheetUp: true,
                                                anyVisible: true, anySheetUp: false).sheetUp)
        // A host-less (snapshot) mount keeps the application-wide check.
        let snap = DebriefOpenPlan.readiness(hosted: false, hostVisible: nil, hostSheetUp: false,
                                             anyVisible: true, anySheetUp: true)
        XCTAssertTrue(snap.ready); XCTAssertTrue(snap.sheetUp)
    }

    @MainActor
    func testPlanRowActionsReleaseTheViewOnDetach() {
        final class Owner { var n = 0 }
        weak var weakOwner: Owner?
        let actions = PlanRowActions()
        do {
            let o = Owner(); weakOwner = o
            actions.select = { _ in o.n += 1 }
            actions.togglePin = { _ in o.n += 1 }
        }
        XCTAssertNotNil(weakOwner)
        actions.detach()
        XCTAssertNil(weakOwner)
    }

    @MainActor
    func testSeeUsageDetailsOpensTheUsagePaneNotMonitorProviders() {
        let model = CommandemModel()
        SeeUsageDetailsButton.open(on: model)
        XCTAssertEqual(model.pendingWindowCommand, "usageDetails")
        XCTAssertEqual(WorkPane.forCommand(model.pendingWindowCommand ?? ""), .usage)
        XCTAssertNotEqual(model.pendingWindowCommand, "usage", "bare usage opens Monitor's Providers")
    }
}
