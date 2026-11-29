import XCTest
@testable import CommandemMenuBar

/// Candidate-only pure harness policy controls; no App/window/CLI/file/provider.
@MainActor
final class LiveSnapshotOperationPolicyTests: XCTestCase {
    private enum Synthetic: Error { case failed }
    func testWorkPaneCensusFollowsTheRetiredAgentsRouteToBridge() {
        XCTAssertEqual(WorkPane.forCommand(WorkPane.agents.command), .bridge)
        XCTAssertEqual(LiveSnapshot.workPaneCensusView(.agents), "BridgeView")
    }

    func testFailedStateReturnsAndLaterStateRunsButFinalVerdictStillFails() async {
        var ledger = LiveSnapshotStateLedger()
        var events: [String] = []
        await ledger.runState(.operationPlan) { events.append("first"); throw Synthetic.failed }
        await ledger.runState(.operationPlan) { events.append("later") }
        XCTAssertEqual(events, ["first", "later"])
        XCTAssertEqual(ledger.failedStates.map(\.rawValue), ["operation-plan"])
        XCTAssertTrue(ledger.mustFail(incompleteCount: 0, allowIncomplete: true),
                      "An opt-out for incomplete pixels must never erase a failed state")
    }
    func testHealthyStatesAndIncompleteOptOutHaveDistinctFinalVerdicts() async {
        var ledger = LiveSnapshotStateLedger()
        await ledger.runState(.operationPlan) { }
        XCTAssertFalse(ledger.mustFail(incompleteCount: 0, allowIncomplete: false))
        XCTAssertTrue(ledger.mustFail(incompleteCount: 1, allowIncomplete: false))
        XCTAssertFalse(ledger.mustFail(incompleteCount: 1, allowIncomplete: true))
    }
    func testPlannedAndReportedRefusalAreBothKnownPreviewStates() {
        XCTAssertEqual(LiveSnapshotOperationResponse.classify(
            status: ["Preview only. No draft has been saved."], issue: []), .planned)
        XCTAssertEqual(LiveSnapshotOperationResponse.classify(
            status: ["The preview is unavailable. Review the cause before trying again."],
            issue: ["Preview could not be confirmed. Commandem reported:\nSynthetic stale-gate refusal. No Save draft was requested."]), .refused)
    }
    func testTransportTimeoutTakesPriorityOverReportedDiagnosticPrefix() {
        XCTAssertEqual(LiveSnapshotOperationResponse.classify(
            status: ["The preview is unavailable. Review the cause before trying again."],
            issue: ["Preview could not be confirmed. Commandem reported:\nSubprocess exceeded its capture timeout. No Save draft was requested."]), .transportFailure)
    }
    func testMissingOrUnknownDiagnosticCannotBecomeReportedRefusal() {
        let status = ["The preview is unavailable. Review the cause before trying again."]
        for issue in [[], ["The CLI preview reply is unavailable or incompatible."],
                      ["Preview was interrupted."],
                      ["Preview could not be confirmed. Commandem reported:"],
                      ["Preview could not be confirmed. Commandem reported: No Save draft was requested."]] {
            XCTAssertEqual(LiveSnapshotOperationResponse.classify(status: status, issue: issue), .unknown)
        }
        XCTAssertEqual(LiveSnapshotOperationResponse.classify(status: ["Reading a fresh preview. Nothing is being saved."], issue: []), .waiting)
    }
    func testEmptyIsOnlyAdmittedByExplicitCompletedCatalog() {
        XCTAssertEqual(LiveSnapshotOperationCatalog(value: "ready:0"), .ready(0))
        XCTAssertEqual(LiveSnapshotOperationCatalog(value: "ready:1"), .ready(1))
        XCTAssertEqual(LiveSnapshotOperationCatalog(value: "ready:2"), .ready(2))
        XCTAssertEqual(LiveSnapshotOperationCatalog(value: "loading"), .loading)
        XCTAssertEqual(LiveSnapshotOperationCatalog(value: "failed"), .failed)
        for bad in ["", "ready:-1", "ready:01", "ready:unknown", "no controls", "ready:999999999999999999999"] {
            XCTAssertNil(LiveSnapshotOperationCatalog(value: bad), "Unknown observation must not become empty: \(bad)")
        }
    }

    func testNeverCompletingLoadTimesOutAndKeepsFinalVerdictFailed() async {
        var ledger = LiveSnapshotStateLedger()
        let started = ProcessInfo.processInfo.systemUptime
        await ledger.runState(.operationPlan) {
            try await LiveSnapshotOperationWait.until(timeout: 0.01) { false }
        }
        XCTAssertTrue(ledger.mustFail(incompleteCount: 0, allowIncomplete: true))
        XCTAssertLessThan(ProcessInfo.processInfo.systemUptime - started, 1)
        await ledger.runState(.operationPlan) {
            try await LiveSnapshotOperationWait.until(timeout: 1) { true }
        }
        XCTAssertEqual(ledger.failedStates, [.operationPlan])
    }

}

/// Precondition skips (fable audit 2026-11-29): the jump-to-latest pill state skipped on every
/// clean run because the seeded chat was two messages long, and nothing counted the skip.
final class LiveSnapshotPreconditionSkipTests: XCTestCase {
    func testAnUnlistedSkipIsReportedAndAListedOneIsNot() {
        let skipped = ["live-07c-chat-jump-pill", "live-08-project-switcher"]
        XCTAssertEqual(LiveSnapshot.unlistedPreconditionSkips(skipped, known: [:]), skipped)
        XCTAssertEqual(LiveSnapshot.unlistedPreconditionSkips(
            skipped, known: ["live-08-project-switcher": "needs two recent projects"]),
            ["live-07c-chat-jump-pill"])
        XCTAssertTrue(LiveSnapshot.unlistedPreconditionSkips([], known: [:]).isEmpty)
    }
    func testNoPreconditionSkipIsKnownSkippableWithoutAReason() {
        for (name, why) in LiveSnapshot.knownSkippablePreconditions {
            XCTAssertFalse(why.trimmingCharacters(in: .whitespaces).isEmpty, "\(name) needs a written reason")
        }
    }
    func testSeededTranscriptIsLongEnoughToScroll() {
        let msgs = LiveSnapshot.longTranscript(endingAt: Date())
        XCTAssertGreaterThanOrEqual(msgs.count, 60, "the pill state needs a document taller than the viewport")
        XCTAssertEqual(Set(msgs.map(\.id)).count, msgs.count)
        XCTAssertTrue(msgs.contains { $0.role == "assistant" && $0.text.contains("\n") })
    }
}

/// Stall labels name the Work pane doing the work, not only the detail tab behind it.
final class RenderWatchStallLabelTests: XCTestCase {
    func testLabelNamesBothTheDetailTabAndTheOpenWorkPane() {
        XCTAssertEqual(RenderWatch.composeContext(detail: "detail:Chat", pane: "plan"), "detail:Chat+pane:plan")
        XCTAssertEqual(RenderWatch.composeContext(detail: "detail:Chat", pane: ""), "detail:Chat")
    }
    func testMarkPaneReachesTheLabelAndClearsOnClose() {
        RenderWatch.mark("detail:Chat")
        RenderWatch.markPane("plan")
        XCTAssertTrue(RenderWatch.contextForCrash().hasSuffix("+pane:plan"))
        RenderWatch.markPane("")
        XCTAssertFalse(RenderWatch.contextForCrash().contains("+pane:"))
    }
}

final class RenderWatchBuildStampTests: XCTestCase {
    func testStampedEnvNamesTheBuildWhenThereIsNoBundlePlist() {
        XCTAssertEqual(RenderWatch.buildCommit(info: nil, env: ["COMMANDEM_BUILD_COMMIT": "abc123def"]), "abc123def")
        XCTAssertEqual(RenderWatch.buildCommit(info: ["CommandemGitCommit": "fromplist"],
                                               env: ["COMMANDEM_BUILD_COMMIT": "abc123def"]), "fromplist")
        XCTAssertNil(RenderWatch.buildCommit(info: [:], env: [:]))
        XCTAssertEqual(RenderWatch.lineTag(pid: 7, commit: RenderWatch.buildCommit(info: nil, env: ["COMMANDEM_BUILD_COMMIT": "abc"]), debug: true),
                       "[pid=7 build=abc+debug]")
    }
}

final class PlanMountLimitTests: XCTestCase {
    func testMeasuredMacOS27ReadingsPassAndTheKnownRegressionFails() {
        let limit = PlanMountProbe.limitSeconds(env: [:])
        for gap in [1.037, 1.185, 1.3] { XCTAssertFalse(PlanMountProbe.limitVerdict(gap: gap, limit: limit).exceeded, "\(gap)") }
        XCTAssertTrue(PlanMountProbe.limitVerdict(gap: 22.371, limit: limit).exceeded)
        XCTAssertTrue(PlanMountProbe.limitVerdict(gap: 2.5, limit: limit).line.hasSuffix("EXCEEDED"))
    }
    func testLimitOverrideAndBadValues() {
        XCTAssertEqual(PlanMountProbe.limitSeconds(env: ["COMMANDEM_PLAN_MOUNT_LIMIT_SECONDS": "3.5"]), 3.5)
        XCTAssertEqual(PlanMountProbe.limitSeconds(env: ["COMMANDEM_PLAN_MOUNT_LIMIT_SECONDS": "-1"]), 2.0)
        XCTAssertEqual(PlanMountProbe.limitSeconds(env: ["COMMANDEM_PLAN_MOUNT_LIMIT_SECONDS": "x"]), 2.0)
    }
}

#if DEBUG
final class HarnessPhaseTests: XCTestCase {
    func testRecordAccumulatesPerPhaseAndResets() {
        HarnessPhase.reset()
        HarnessPhase.record("recomputeColumns", seconds: 0.2)
        HarnessPhase.record("recomputeColumns", seconds: 0.4)
        XCTAssertTrue(HarnessPhase.summary().contains("recomputeColumns n=2 total=0.600s max=0.400s"))
        HarnessPhase.reset()
        XCTAssertEqual(HarnessPhase.summary(), "")
    }
    func testOnsetBudgetClaimsOncePerWindowAndNotWhileCaptureActive() {
        var b = RenderWatch.SampleBudget()
        let t = Date()
        XCTAssertTrue(b.claimOnset(now: t))
        XCTAssertFalse(b.claimOnset(now: t.addingTimeInterval(1)), "capture still active")
        b.completeCapture()
        XCTAssertFalse(b.claimOnset(now: t.addingTimeInterval(2)), "inside the 5 s window")
        XCTAssertTrue(b.claimOnset(now: t.addingTimeInterval(6)))
    }
}
#endif
