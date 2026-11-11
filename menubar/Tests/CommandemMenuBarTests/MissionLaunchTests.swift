import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The launch card's contract (work-loop unit 10). Decoding is tolerant, the
/// wording never turns an absent gate or an unenforced limit into reassurance,
/// and a launch is only ever built from a preview that is on screen.
@MainActor
final class MissionLaunchTests: XCTestCase {

    private func gate() -> MissionLaunchPreview { MissionLaunchFixtures.preview(MissionLaunchFixtures.gate) }
    private func noGate() -> MissionLaunchPreview { MissionLaunchFixtures.preview(MissionLaunchFixtures.noGate) }
    private func mixed() -> MissionLaunchPreview { MissionLaunchFixtures.preview(MissionLaunchFixtures.mixed) }

    // MARK: decoding

    func testDecodesTheContractShape() {
        let p = gate()
        XCTAssertEqual(p.revision, "9f3c1a77e0b2")
        XCTAssertEqual(p.goal.tasks.count, 4)
        XCTAssertEqual(p.doneMeans.state, .gate)
        XCTAssertEqual(p.doneMeans.reviewed, .yes)
        XCTAssertEqual(p.limits.count, 5)
        XCTAssertEqual(p.limits.first { $0.name == "writes" }?.enforcement, LaunchEnforcement.kernelSandbox)
        XCTAssertEqual(p.history.state, .known)
        XCTAssertEqual(p.history.costRange, [1.4, 7.9])
    }

    func testUnknownEnforcementIsUnknownNeverAMechanism() {
        let l = mixed().limits.first { $0.name == "budget" }
        XCTAssertEqual(l?.enforcement, .unknown("firewall_v2"))
        XCTAssertEqual(l?.enforcement.plain, "unknown")
        XCTAssertFalse(l?.enforcement.isHardBoundary ?? true)
    }

    func testEveryEnforcementHasPlainWords() {
        let want: [(String, String)] = [
            ("kernel_sandbox", "kernel sandbox"), ("agent_sandbox", "agent's own sandbox"),
            ("deny_list", "deny list, best-effort"), ("run_cap", "run cap"),
            ("none", "not enforced"), ("unknown", "unknown"), ("brand_new", "unknown")]
        for (wire, words) in want {
            XCTAssertEqual(LaunchEnforcement(wire: wire).plain, words, wire)
        }
        XCTAssertEqual(LaunchEnforcement(wire: nil).plain, "unknown")
        XCTAssertNotEqual(LaunchEnforcement(wire: "none").plain, LaunchEnforcement(wire: "unknown").plain,
                          "'not enforced' and 'unknown' are different statements")
    }

    func testToleratesMissingFieldsBadElementsAndBareObject() {
        let p = MissionLaunchPreview.decode("""
        {"revision": "abc", "limits": [{"name": "writes", "enforced_by": "kernel_sandbox"}, 7, "x",
                                       {"name": "turns", "value": 25, "enforced_by": "run_cap"}],
         "done_means": {"state": "something_new"}, "history": {"state": "later"}, "extra": {"a": 1}}
        """)
        XCTAssertNotNil(p)
        XCTAssertEqual(p?.limits.count, 2, "a malformed element drops itself, not the card")
        XCTAssertEqual(p?.limits.last?.value, "25", "a numeric value shows as itself")
        XCTAssertEqual(p?.doneMeans.state, .unknown("something_new"))
        XCTAssertEqual(p?.history.state, .unknown("later"))
        XCTAssertNil(MissionLaunchPreview.decode("not json"))
        XCTAssertNil(MissionLaunchPreview.decode("[1,2]"))
    }

    // MARK: wording

    func testNoGateSaysNothingWillCheckAndButtonSaysSo() {
        let p = noGate()
        XCTAssertEqual(MissionLaunchText.buttonTitle(p), "Launch without a gate")
        XCTAssertTrue(MissionLaunchText.doneMeans(p.doneMeans).joined().lowercased().contains("nothing will check this"))
    }

    func testPlainLaunchOnlyWithAReviewedPreflightedGate() {
        XCTAssertEqual(MissionLaunchText.buttonTitle(gate()), "Launch")
        XCTAssertNotEqual(MissionLaunchText.buttonTitle(mixed()), "Launch", "gate not preflighted")
        var unk = gate(); unk.doneMeans.state = .unknown("x")
        XCTAssertNotEqual(MissionLaunchText.buttonTitle(unk), "Launch")
        XCTAssertTrue(MissionLaunchText.doneMeans(unk.doneMeans).joined().contains("unknown"))
    }

    func testLimitsAreGroupedAndNoLimitIsDropped() {
        let p = mixed()
        let grouped = MissionLaunchText.Group.allCases.flatMap { MissionLaunchText.limits(p, in: $0) }
        XCTAssertEqual(grouped.count, p.limits.count)
        var extra = p
        extra.limits.append(.init(name: "gpu", value: "1", enforcement: .none, note: ""))
        XCTAssertEqual(MissionLaunchText.limits(extra, in: .other).map(\.name), ["gpu"])
    }

    func testHistoryIsWordedAsPastRunsAndNeverForecasts() {
        XCTAssertTrue(MissionLaunchText.history(gate().history).contains("past run"))
        XCTAssertTrue(MissionLaunchText.history(noGate().history).contains("No past runs"))
        let all = [gate(), noGate(), mixed()].flatMap { p in
            MissionLaunchText.doneMeans(p.doneMeans) + [MissionLaunchText.history(p.history),
                                                         MissionLaunchText.buttonTitle(p)]
        }.joined(separator: " ").lowercased()
        for banned in ["will pass", "likely", "expected", "estimated", "predict", "probably"] {
            XCTAssertFalse(all.contains(banned), "card wording must not forecast: \(banned)")
        }
    }

    // MARK: argv

    func testPreviewAndExecuteUseTheSameFlagsAndExecuteCarriesTheRevision() {
        let i = MissionLaunchInputs(agent: "codex", model: "gpt", effort: "", account: "work")
        let pv = MissionLaunchArgs.preview(project: "Commandem", mission: "m-1", inputs: i)
        XCTAssertEqual(pv, ["launch", "Commandem", "--mission", "m-1", "--agent=codex", "--model=gpt",
                            "--account=work", "--json"])
        let ex = MissionLaunchArgs.execute(project: "Commandem", mission: "m-1", inputs: i, revision: "abc")
        XCTAssertEqual(ex, ["launch", "Commandem", "--mission", "m-1", "--agent=codex", "--model=gpt",
                            "--account=work",
                            "--execute", "--revision", "abc"])
        XCTAssertFalse(pv.contains("--execute"))
    }

    func testAFlagLikeValueCannotBecomeAFlag() {
        let i = MissionLaunchInputs(agent: "--execute")
        XCTAssertEqual(MissionLaunchArgs.preview(project: "P", mission: "m", inputs: i),
                       ["launch", "P", "--mission", "m", "--agent=--execute", "--json"])
    }

    /// enqueue (the default route) refuses --max-turns/--max-budget-usd, so the
    /// card must never send them.
    func testOnlyTheBudgetCapIsEverSentAndNeverATurnCap() {
        let none = MissionLaunchArgs.preview(project: "P", mission: "m", inputs: MissionLaunchInputs(agent: "claude"))
        XCTAssertFalse(none.joined().contains("max-"), "blank cap sends no flag")
        let capped = MissionLaunchArgs.preview(project: "P", mission: "m",
                                               inputs: MissionLaunchInputs(agent: "claude", maxBudgetUSD: "1"))
        XCTAssertTrue(capped.contains("--max-budget-usd=1"))
        XCTAssertFalse(capped.joined().contains("max-turns"))
        XCTAssertNotNil(MissionLaunchInputs(maxBudgetUSD: "0").validationError)
        XCTAssertNotNil(MissionLaunchInputs(maxBudgetUSD: "abc").validationError)
        XCTAssertNil(MissionLaunchInputs(maxBudgetUSD: "2.5").validationError)
    }

    /// The real capped sample: the cap shows with where it is enforced from,
    /// never as a bare promise.
    func testCappedSampleShowsTheCapWithItsEnforcementAndCaveat() {
        let p = MissionLaunchFixtures.preview(MissionLaunchFixtures.unitNineCappedSample)
        let b = p.limits.first { $0.name == "budget" }
        XCTAssertEqual(b?.value, "$1.00 per run")
        XCTAssertEqual(b?.enforcement, LaunchEnforcement.runCap)
        XCTAssertTrue(MissionLaunchText.runCapCaveat.contains("overshoot"))
        XCTAssertTrue(MissionLaunchText.runCapCaveat.contains("cost is unknown"))
        XCTAssertNil(p.launchBlock)
    }

    func testBlockedLaunchOffersNoStartButtonState() {
        let p = MissionLaunchFixtures.preview(MissionLaunchFixtures.blocked)
        XCTAssertNotNil(p.launchBlock, "the sheet hides Launch whenever launchBlock is non-nil")
    }

    func testActiveLoadoutTranslatesIntoTheWhoFields() {
        let l = WorkMode(name: "Deep", agent: "claude", model: "opus", effort: "high", account: "work",
                         roleBindings: ["worker": "codex/gpt@medium"],
                         taskRoles: ["implement": "worker"])
        let i = MissionLaunchInputs.from(loadout: l)
        XCTAssertEqual(i.agent, "codex")
        XCTAssertEqual(i.model, "gpt")
        XCTAssertEqual(i.effort, "medium")
    }

    // MARK: what changed

    func testDiffNamesWhatMoved() {
        var new = gate()
        new.limits[0].enforcement = .none
        new.doneMeans = noGate().doneMeans
        let c = MissionLaunchDiff.changes(from: gate(), to: new).joined(separator: "\n")
        XCTAssertTrue(c.contains("Done means changed"), c)
        XCTAssertTrue(c.contains("Writes changed"), c)
        XCTAssertTrue(c.contains("not enforced"), c)
        XCTAssertTrue(MissionLaunchDiff.changes(from: gate(), to: gate()).isEmpty)
    }

    // MARK: launch availability

    func testLaunchOnlyOfferedForTheExactPreviewOnScreen() {
        let m = MissionLaunchModel(project: "Commandem", missionID: "m-1a2b3c4d", fixture: gate())
        XCTAssertTrue(m.canLaunch)
        XCTAssertNil(m.launchBlockedReason)
        m.inputs.model = "changed"
        XCTAssertFalse(m.canLaunch, "an edit makes the shown preview stale until it is refetched")
        XCTAssertEqual(m.launchBlockedReason, "The preview is out of date with your changes.")
    }

    func testNoRevisionOrNoMissionIdCannotLaunch() {
        var p = gate(); p.revision = nil
        XCTAssertFalse(MissionLaunchModel(project: "P", missionID: "m", fixture: p).canLaunch)
        XCTAssertFalse(MissionLaunchModel(project: "P", missionID: nil, fixture: gate()).canLaunch)
    }

    // MARK: launchable / notes / real sample

    func testBlockedPreviewDisablesLaunchAndSaysWhy() {
        let p = MissionLaunchFixtures.preview(MissionLaunchFixtures.blocked)
        XCTAssertEqual(p.launchable, false)
        let m = MissionLaunchModel(project: "P", missionID: "m-1", fixture: p)
        XCTAssertFalse(m.canLaunch)
        XCTAssertEqual(m.launchBlockedReason,
                       "Cannot launch: a codex run with no gate has nothing to verify it; attach a gate first")
        var empty = p; empty.blockedReason = ""
        XCTAssertTrue(MissionLaunchText.blocked(empty).contains("did not say why"))
    }

    /// FAIL CLOSED: a build that does not report `launchable`, or a card missing
    /// the facts a person judges it by, must not offer Launch.
    func testIncompleteOrUnreportedCardsFailClosed() {
        func canLaunch(_ p: MissionLaunchPreview) -> Bool {
            MissionLaunchModel(project: "P", missionID: "m-1", fixture: p).canLaunch
        }
        XCTAssertTrue(canLaunch(gate()), "control: the complete card launches")
        var noFlag = gate(); noFlag.launchable = nil
        XCTAssertFalse(canLaunch(noFlag))
        XCTAssertTrue(noFlag.launchBlock?.contains("doesn't report whether a launch is allowed") ?? false)
        var noLimits = gate(); noLimits.limits = []
        XCTAssertFalse(canLaunch(noLimits))
        var noDone = gate(); noDone.hasDoneMeans = false
        XCTAssertFalse(canLaunch(noDone))
        var futureSchema = gate(); futureSchema.schemaVersion = 2
        XCTAssertFalse(canLaunch(futureSchema))
        var noSchema = gate(); noSchema.schemaVersion = nil
        XCTAssertFalse(canLaunch(noSchema))
        var autopilot = gate(); autopilot.via = "autopilot"
        XCTAssertFalse(canLaunch(autopilot), "the card only queues; it must not launch another route")
        var unknownDone = gate(); unknownDone.doneMeans.state = .unknown("x")
        XCTAssertFalse(canLaunch(unknownDone))
    }

    func testFailoverLinksDecodeAndSpendChangingOnesAreCalledOut() {
        var p = gate()
        p.who.failoverLinks = ["agent:claude", "account:work2", "model:opus"]
        let lines = MissionLaunchText.failoverLines(p.who)
        XCTAssertTrue(lines[1].contains("different account is billed"))
        XCTAssertTrue(lines[2].contains("can change spend"))
        XCTAssertEqual(unitNine().who.failoverLinks, [])
    }

    func testHistoryShowsItsScope() {
        var h = gate().history; h.scope = "this Mission"
        XCTAssertTrue(MissionLaunchText.history(h).contains("(this Mission)"))
    }

    func testNotesPolicyAndFallbacksDecode() {
        XCTAssertEqual(gate().notes.count, 1)
        XCTAssertEqual(mixed().who.fallbackAgents, ["claude"])
        var p = gate(); p.policy.lifted = ["git push"]; p.policy.floorMode = "disclosed"
        XCTAssertEqual(MissionLaunchText.policyLines(p.policy).count, 2)
        XCTAssertTrue(MissionLaunchText.policyLines(.init()).isEmpty)
    }

    func testHistoryCostNullMeansNotReportedNotZero() {
        var h = gate().history
        h.costRange = []
        XCTAssertTrue(MissionLaunchText.history(h).contains("Cost was not reported"))
        XCTAssertFalse(MissionLaunchText.history(h).contains("$0"))
        h.estCostRange = [2, 4]; h.estCostRuns = 2
        XCTAssertTrue(MissionLaunchText.history(h).contains("Cost was not reported; about $2.00 to $4.00 at list price (estimate, 2 runs)"))
    }

    private func unitNine() -> MissionLaunchPreview {
        MissionLaunchFixtures.preview(MissionLaunchFixtures.unitNineSample)
    }

    /// A verbatim copy of unit 9's `launch-sample.json`, so this stays hermetic.
    func testDecodesUnitNinesRealSample() {
        let p = unitNine()
        XCTAssertEqual(p.launchable, true)
        XCTAssertNil(p.launchBlock, "the real sample is a complete, launchable card")
        XCTAssertEqual(p.doneMeans.state, .noGate)
        XCTAssertEqual(MissionLaunchText.buttonTitle(p), "Launch without a gate")
        XCTAssertEqual(MissionLaunchText.doneMeans(p.doneMeans),
                       ["No gate is attached to this Mission: nothing will check this."],
                       "commandem's own plain text is shown as sent")
        XCTAssertEqual(p.limits.first { $0.name == "turns" }?.enforcement, LaunchEnforcement.none)
        XCTAssertEqual(p.limits.count, 5)
        XCTAssertEqual(p.history.state, LaunchHistoryState.none)
        XCTAssertTrue(p.history.costRange.isEmpty)
        XCTAssertEqual(p.notes.count, 1)
        XCTAssertTrue(p.limits.allSatisfy { !$0.note.isEmpty }, "limit notes are the point of the card")
    }

    /// The wire value "none" must map to .none, not fall through to unknown.
    func testWireNoneIsNotUnknown() {
        XCTAssertEqual(LaunchEnforcement(wire: "none"), LaunchEnforcement.none)
        XCTAssertEqual(LaunchHistoryState(wire: "none"), LaunchHistoryState.none)
        XCTAssertEqual(LaunchHistoryState(wire: "unknown"), .unknown("unknown"))
    }

    // MARK: the launch() failure paths, through an injected exec seam

    private final class Calls {
        var all: [[String]] = []
        var executes: [[String]] { all.filter { $0.contains("--execute") } }
        var previews: [[String]] { all.filter { !$0.contains("--execute") } }
    }

    private func scripted(previews: [String], execute: CommandemExec.Result)
        -> (MissionLaunchModel, Calls) {
        let calls = Calls()
        var queue = previews
        let m = MissionLaunchModel(project: "Commandem", missionID: "m-1", commandemPath: nil,
                                   exec: { args, _ in
            calls.all.append(args)
            if args.contains("--execute") { return execute }
            let next = queue.isEmpty ? "" : queue.removeFirst()
            return CommandemExec.Result(ok: true, output: next, stderr: "", exitCode: 0)
        })
        return (m, calls)
    }

    private static let gateChanged = MissionLaunchFixtures.gate
        .replacingOccurrences(of: "\"value\": \"25\"", with: "\"value\": \"40\"")
        .replacingOccurrences(of: "9f3c1a77e0b2", with: "aaaa11112222")

    private static func res(_ ok: Bool, out: String = "", err: String = "", code: Int32) -> CommandemExec.Result {
        CommandemExec.Result(ok: ok, output: out, stderr: err, exitCode: code)
    }

    /// A stale revision: the verb refuses, the card shows what changed, NOTHING
    /// is retried, and Launch is offered again only for the refreshed preview.
    func testStaleRevisionShowsTheChangeStartsNothingAndReEnablesAfterRefresh() async {
        let (m, calls) = scripted(
            previews: [MissionLaunchFixtures.gate, Self.gateChanged],
            execute: Self.res(false, err: "commandem: the launch changed since the preview you reviewed: limits differ(s). Re-run the preview, read it again, and pass its new --revision. Nothing was started.", code: 2))
        await m.refresh()
        XCTAssertTrue(m.canLaunch)
        await m.launch()
        XCTAssertEqual(calls.executes.count, 1, "exactly one attempt, never a retry")
        XCTAssertTrue(calls.executes[0].contains("9f3c1a77e0b2"), "the reviewed revision was sent")
        XCTAssertTrue(m.notice?.headline.contains("Nothing was queued") ?? false)
        XCTAssertTrue((m.notice?.changes ?? []).joined().contains("Turns changed"), "\(m.notice?.changes ?? [])")
        XCTAssertNil(m.launchedOutput)
        XCTAssertFalse(m.outcomeUnknown)
        XCTAssertEqual(m.preview?.revision, "aaaa11112222", "the card refreshed to the new facts")
        XCTAssertTrue(m.canLaunch, "re-enabled, for the refreshed preview only")
    }

    func testNotLaunchableIsNeverSentAndAServerRefusalLeavesItBlocked() async {
        // Blocked preview: launch() must not call execute at all.
        let (blocked, bcalls) = scripted(previews: [MissionLaunchFixtures.blocked],
                                         execute: Self.res(true, out: "should not run", code: 0))
        await blocked.refresh()
        await blocked.launch()
        XCTAssertTrue(bcalls.executes.isEmpty, "a blocked launch sends nothing")
        // The binary refuses at execute time (the preview said launchable).
        let (m, calls) = scripted(
            previews: [MissionLaunchFixtures.gate, MissionLaunchFixtures.blocked],
            execute: Self.res(false, err: "commandem: this launch would not run: a codex run with no gate. Nothing was started.", code: 2))
        await m.refresh()
        await m.launch()
        XCTAssertEqual(calls.executes.count, 1)
        XCTAssertTrue(m.notice?.headline.contains("Nothing was queued") ?? false)
        XCTAssertFalse(m.canLaunch)
        XCTAssertTrue(m.launchBlockedReason?.contains("Cannot launch") ?? false)
    }

    /// A real timeout: the run may be queued. Launch stays off, with no refresh,
    /// until the person says they checked the queue.
    func testTimeoutIsUnknownAndHoldsLaunchUntilTheQueueIsChecked() async {
        let (m, calls) = scripted(
            previews: [MissionLaunchFixtures.gate],
            execute: Self.res(false, err: "Subprocess exceeded its capture timeout.", code: -1))
        await m.refresh()
        await m.launch()
        XCTAssertTrue(m.outcomeUnknown)
        XCTAssertTrue(m.notice?.headline.contains("outcome is unknown") ?? false)
        XCTAssertEqual(calls.previews.count, 1, "no refresh after an unknown outcome")
        XCTAssertFalse(m.canLaunch)
        XCTAssertTrue(m.launchBlockedReason?.contains("may have been queued") ?? false)
        m.confirmQueueChecked()
        XCTAssertFalse(m.outcomeUnknown)
        XCTAssertNil(m.notice)
        XCTAssertTrue(m.canLaunch)
    }

    func testSuccessfulQueueShowsOutputAndOffersNoSecondLaunch() async {
        let (m, calls) = scripted(previews: [MissionLaunchFixtures.gate],
                                  execute: Self.res(true, out: "queued run-abc123 on Commandem", code: 0))
        await m.refresh()
        await m.launch()
        XCTAssertEqual(m.launchedOutput, "queued run-abc123 on Commandem")
        XCTAssertNil(m.notice)
        XCTAssertFalse(m.canLaunch)
        await m.launch()
        XCTAssertEqual(calls.executes.count, 1, "a second launch is not possible")
    }

    func testSpawnFailureAndUnattendedRefusalAreNotStartedButAKillIsUnknown() async {
        let spawn = scripted(previews: [MissionLaunchFixtures.gate],
                             execute: Self.res(false, out: "spawn failed: no such file", code: -1))
        await spawn.0.refresh(); await spawn.0.launch()
        XCTAssertFalse(spawn.0.outcomeUnknown, "a process that never spawned queued nothing")
        XCTAssertTrue(spawn.0.notice?.headline.contains("Nothing was queued") ?? false)

        let unattended = scripted(previews: [MissionLaunchFixtures.gate],
                                  execute: Self.res(false, err: "commandem: `launch --execute` is refused inside an unattended agent run or a plugin: starting work is a human act. Run it yourself. Nothing was started.", code: 1))
        await unattended.0.refresh(); await unattended.0.launch()
        XCTAssertFalse(unattended.0.outcomeUnknown)

        let killed = scripted(previews: [MissionLaunchFixtures.gate],
                              execute: Self.res(false, err: "", code: 137))
        await killed.0.refresh(); await killed.0.launch()
        XCTAssertTrue(killed.0.outcomeUnknown)
    }

    func testOutcomeClassification() {
        typealias O = MissionLaunchText.LaunchOutcome
        XCTAssertEqual(MissionLaunchText.outcome(Self.res(true, code: 0)), O.queued)
        XCTAssertEqual(MissionLaunchText.outcome(Self.res(false, err: "x. Nothing was started.", code: 3)), O.notStarted)
        XCTAssertEqual(MissionLaunchText.outcome(Self.res(false, out: "commandem path not resolved yet.", code: -1)), O.notStarted)
        XCTAssertEqual(MissionLaunchText.outcome(Self.res(false, err: "Subprocess exceeded its capture timeout.", code: -1)), O.unknown)
        XCTAssertEqual(MissionLaunchText.outcome(Self.res(false, code: 9)), O.unknown)
        XCTAssertEqual(MissionLaunchText.outcome(Self.res(false, err: "usage", code: 2)), O.notStarted)
    }

    func testLoadoutIsNotReadWhenTheModelIsBuilt() {
        // Building the model (what the host does in init) must not read the
        // Loadout; it is resolved later, in the sheet's .task.
        let m = MissionLaunchModel(project: "Commandem", missionID: "m-1", commandemPath: nil)
        XCTAssertNil(m.loadoutName)
        XCTAssertEqual(m.inputs, MissionLaunchInputs())
    }

    func testCannotSectionIsRetitled() {
        XCTAssertEqual(MissionLaunchText.Group.cannot.title, "Limits")
        XCTAssertTrue(MissionLaunchText.queueStatement.contains("unless an auto-execute runner is on"))
        XCTAssertTrue(MissionLaunchText.queueStatement.contains("plan-only"))
    }

    // MARK: probe: the sheet renders every section and settles

    /// HONEST SCOPE: this proves only that the sheet lays out, paints a
    /// non-blank bitmap, and does not re-evaluate in a loop. It does not prove
    /// each row is present; the wording of every row is pinned by the pure
    /// tests above, and the rows themselves were read in the snapshots.
    func testSheetLaysOutAndPaintsWithoutLooping() throws {
        let before = RenderWatch.evaluationCount(for: "MissionLaunchSheet")
        let model = MissionLaunchModel(project: "Commandem", missionID: "m-1a2b3c4d", fixture: mixed(),
                                       loadoutName: "Codex deep work")
        let host = NSHostingView(rootView: MissionLaunchSheet(model: model, missionTitle: "T", onClose: {}))
        host.frame = CGRect(x: 0, y: 0, width: 640, height: 700)
        let win = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        win.contentView = host
        host.layoutSubtreeIfNeeded()
        RunLoop.current.run(until: Date().addingTimeInterval(0.3))
        let after = RenderWatch.evaluationCount(for: "MissionLaunchSheet")
        XCTAssertLessThan(after - before, 8, "a static card must not re-evaluate in a loop")
        let rep = try XCTUnwrap(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: rep)
        // The sheet draws no background of its own, so count painted pixels
        // (text, capsules, banners) rather than opacity.
        var painted = 0
        for y in stride(from: 0, to: rep.pixelsHigh, by: 2) {
            for x in stride(from: 0, to: rep.pixelsWide, by: 2) {
                if let c = rep.colorAt(x: x, y: y), c.alphaComponent > 0.5 { painted += 1 }
            }
        }
        XCTAssertGreaterThan(painted, 300, "card rendered blank (\(painted) painted samples)")
    }
}
