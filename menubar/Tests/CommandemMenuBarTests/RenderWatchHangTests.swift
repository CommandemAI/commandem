import XCTest
@testable import CommandemMenuBar

// Main-thread hang-detection policy.
//
// Incident that motivated this (2026-07-22): the app sat at 99.6% CPU with its
// main thread pinned inside StackLayout.placeChildren / sizeThatFits -- wedged
// INSIDE a single layout pass. RenderWatch's storm/burst/warn tiers count BODY
// evaluations, and a layout wedge evaluates no bodies, so every tier stayed
// silent and the perf log flatlined mid-pass. The freeze was found only by
// sampling the process by hand.
//
// The heartbeat closes that from the other side ("is main answering at all?").
// These pin the reporting policy: it must fire once the threshold is crossed,
// must NOT re-fire every second for the rest of a long freeze, and must stay
// disable-able (threshold 0) so a debugging session can silence it.
final class RenderWatchHangTests: XCTestCase {

    // Existing request-budget API. Low CPU must remain diagnostic context,
    // not suppress the stack that could distinguish blocking from starvation.
    func testStarvedHangStillClaimsOneEligibleDiagnosticRequest() {
        let beat = Date(timeIntervalSince1970: 1000)
        let now = beat.addingTimeInterval(6)
        var ordinary = RenderWatch.SampleBudget()
        XCTAssertEqual(ordinary.claimRequest(tier: .hang, expectedBeat: beat, currentBeat: beat,
            starved: false, threshold: 5, cooldown: 180, now: now), .requested)
        var starved = RenderWatch.SampleBudget()
        XCTAssertEqual(starved.claimRequest(tier: .hang, expectedBeat: beat, currentBeat: beat,
            starved: true, threshold: 5, cooldown: 180, now: now), .requested,
            "STARVED_HANG_MUST_NOT_DISCARD_ITS_ONLY_STACK_EVIDENCE")
        XCTAssertEqual(starved.claimRequest(tier: .stall, expectedBeat: beat, currentBeat: beat,
            starved: true, threshold: 1, cooldown: 180, now: now), .alreadyRequested)
        var early = RenderWatch.SampleBudget()
        XCTAssertEqual(early.claimRequest(tier: .hang, expectedBeat: beat, currentBeat: beat,
            starved: true, threshold: 5, cooldown: 180, now: beat.addingTimeInterval(2)), .ineligible)
    }


    func testReportsOnceThresholdCrossed() {
        XCTAssertTrue(RenderWatch.shouldReportHang(since: 5, threshold: 5, alreadyReported: false),
                      "a stall at the threshold must report")
        XCTAssertTrue(RenderWatch.shouldReportHang(since: 42, threshold: 5, alreadyReported: false),
                      "a stall well past the threshold must report")
    }

    func testDoesNotReportBelowThreshold() {
        XCTAssertFalse(RenderWatch.shouldReportHang(since: 1, threshold: 5, alreadyReported: false),
                       "a 1s stall is routine (a big paint), not a hang")
        XCTAssertFalse(RenderWatch.shouldReportHang(since: 4.9, threshold: 5, alreadyReported: false))
    }

    // A 10-minute freeze must produce ONE alert, not 600. The episode flag is
    // what makes an always-on watchdog trustworthy rather than ignorable --
    // the same lesson the storm tier learned from its sustain requirement.
    func testDoesNotRepeatWithinAnEpisode() {
        XCTAssertFalse(RenderWatch.shouldReportHang(since: 600, threshold: 5, alreadyReported: true),
                       "an already-reported hang episode must not re-alert every tick")
    }

    // Threshold 0 is the documented off switch (COMMANDEM_HANG_THRESHOLD_SECONDS=0).
    func testZeroThresholdDisablesTheTier() {
        XCTAssertFalse(RenderWatch.shouldReportHang(since: 9_999, threshold: 0, alreadyReported: false),
                       "threshold 0 must disable hang detection entirely")
    }

    // Auto-recovery escalates a LONG wedge into a restart, so a frozen app
    // doesn't lock the user out. It must fire only past the (larger) recover
    // threshold, only once per wedge, and be disable-able with 0.
    func testAutoRecoveryPolicy() {
        // Past the recover threshold, not yet recovering -> restart.
        XCTAssertTrue(RenderWatch.shouldRecover(since: 30, threshold: 30, alreadyRecovering: false))
        XCTAssertTrue(RenderWatch.shouldRecover(since: 120, threshold: 30, alreadyRecovering: false))
        // A reported-but-short hang (past report, before recover) must NOT restart.
        XCTAssertFalse(RenderWatch.shouldRecover(since: 6, threshold: 30, alreadyRecovering: false),
                       "a 6s hang reports but must not trigger an auto-restart")
        // Fire once: a second tick during the same wedge must not double-spawn.
        XCTAssertFalse(RenderWatch.shouldRecover(since: 60, threshold: 30, alreadyRecovering: true))
        // 0 disables auto-restart (report-only).
        XCTAssertFalse(RenderWatch.shouldRecover(since: 9_999, threshold: 0, alreadyRecovering: false),
                       "recover threshold 0 must disable auto-restart")
    }

    // REGRESSION (caught by live probe, not by unit tests): the first cut
    // measured "time since main last ANSWERED" instead of "time since the
    // outstanding beat was ENQUEUED". Because beats are posted once per 1s
    // sampler tick, that gap reaches ~1s even when main answers in a
    // millisecond -- reporting "1.1s hang, recovered after 1.1s" every second
    // against a HEALTHY app. A responsive main has no outstanding beat, so its
    // stall is 0 and must never report at any threshold.
    func testResponsiveMainHasZeroStallAndNeverReports() {
        // since == 0 is what a serviced (non-pending) heartbeat yields.
        XCTAssertFalse(RenderWatch.shouldReportHang(since: 0, threshold: 1, alreadyReported: false),
                       "a responsive main thread must never be reported as hung")
        XCTAssertFalse(RenderWatch.shouldReportHang(since: 0, threshold: 0.2, alreadyReported: false),
                       "even a sub-second threshold must not fire on a responsive main")
    }
}

// STALL tier policy (the sub-HANG gap the 2026-07-26 switch-probe session
// exposed: 1-4.9s wedges were invisible and unsampleable after the fact).
extension RenderWatchHangTests {
    func testStallLogsAtThresholdButNeverUnderOrWhenHangOwned() {
        XCTAssertTrue(RenderWatch.shouldLogStall(duration: 1.0, threshold: 1, hangReported: false))
        XCTAssertTrue(RenderWatch.shouldLogStall(duration: 4.9, threshold: 1, hangReported: false))
        XCTAssertFalse(RenderWatch.shouldLogStall(duration: 0.9, threshold: 1, hangReported: false),
                       "sub-threshold service is normal, not a stall")
        XCTAssertFalse(RenderWatch.shouldLogStall(duration: 7, threshold: 1, hangReported: true),
                       "a HANG-reported episode logs as HANG + recovery, never twice")
        XCTAssertFalse(RenderWatch.shouldLogStall(duration: 3, threshold: 0, hangReported: false),
                       "0 disables the tier")
    }

    func testStallSampleOncePerEpisodeWithCooldown() {
        let now = Date()
        XCTAssertTrue(RenderWatch.shouldSampleStall(since: 1.5, threshold: 1, alreadySampled: false,
                                                    lastSample: nil, cooldown: 180, now: now))
        XCTAssertFalse(RenderWatch.shouldSampleStall(since: 2.5, threshold: 1, alreadySampled: true,
                                                     lastSample: nil, cooldown: 180, now: now),
                       "one capture per wedge")
        XCTAssertFalse(RenderWatch.shouldSampleStall(since: 1.5, threshold: 1, alreadySampled: false,
                                                     lastSample: now.addingTimeInterval(-60), cooldown: 180, now: now),
                       "cooldown holds across episodes so a recurring stall can't spam captures")
        XCTAssertTrue(RenderWatch.shouldSampleStall(since: 1.5, threshold: 1, alreadySampled: false,
                                                    lastSample: now.addingTimeInterval(-200), cooldown: 180, now: now))
        XCTAssertFalse(RenderWatch.shouldSampleStall(since: 0.4, threshold: 1, alreadySampled: false,
                                                     lastSample: nil, cooldown: 180, now: now))
    }

    // Exercise the same state transition used at the production request
    // sites. Skip -> resume must leave a request possible; both tiers then
    // share that one request, without moving the cooldown on duplicates.
    func testSamplingBudgetStarvedAndNormalShareOneRequestAcrossTiers() {
        let beat = Date(timeIntervalSince1970: 1000)
        var budget = RenderWatch.SampleBudget()
        let requestedAt = beat.addingTimeInterval(2)
        XCTAssertEqual(budget.claimRequest(tier: .stall, expectedBeat: beat, currentBeat: beat,
            starved: true, threshold: 1, cooldown: 180, now: requestedAt), .requested)
        XCTAssertTrue(budget.episodeSampled)
        XCTAssertTrue(budget.captureActive)
        XCTAssertEqual(budget.lastStallSampleAt, requestedAt)
        XCTAssertEqual(budget.claimRequest(tier: .hang, expectedBeat: beat, currentBeat: beat,
            starved: true, threshold: 5, cooldown: 180, now: beat.addingTimeInterval(6)), .alreadyRequested)
        XCTAssertEqual(budget.claimRequest(tier: .stall, expectedBeat: beat, currentBeat: beat,
            starved: false, threshold: 1, cooldown: 180, now: beat.addingTimeInterval(7)), .alreadyRequested)
        XCTAssertEqual(budget.lastStallSampleAt, requestedAt, "duplicates cannot extend the cooldown")
    }

    func testActiveDiagnosticSpansEpisodesUntilBothComponentsFinish() {
        let beat = Date(timeIntervalSince1970: 1000)
        let next = beat.addingTimeInterval(10)
        var budget = RenderWatch.SampleBudget()
        XCTAssertEqual(budget.claimRequest(tier: .hang, expectedBeat: beat, currentBeat: beat,
            starved: true, threshold: 5, cooldown: 180, now: beat.addingTimeInterval(6)), .requested)
        budget.completeEpisode()
        XCTAssertEqual(budget.claimRequest(tier: .hang, expectedBeat: next, currentBeat: next,
            starved: false, threshold: 5, cooldown: 180, now: next.addingTimeInterval(6)), .captureBusy)
        XCTAssertFalse(budget.episodeSampled, "busy rejection cannot consume the next episode")
        let completion = HangPressureSnapshot.Completion { budget.completeCapture() }
        completion.finish("sample")
        XCTAssertTrue(budget.captureActive)
        completion.finish("top")
        XCTAssertFalse(budget.captureActive)
        XCTAssertEqual(budget.claimRequest(tier: .hang, expectedBeat: next, currentBeat: next,
            starved: true, threshold: 5, cooldown: 180, now: next.addingTimeInterval(7)), .requested)
    }

    func testSamplingBudgetRetainsStallCooldownButHangCanRequest() {
        let beat = Date(timeIntervalSince1970: 1000)
        var budget = RenderWatch.SampleBudget()
        let requestedAt = beat.addingTimeInterval(2)
        XCTAssertEqual(budget.claimRequest(tier: .stall, expectedBeat: beat, currentBeat: beat,
                                           starved: false, threshold: 1, cooldown: 180,
                                           now: requestedAt), .requested)
        budget.completeEpisode(); budget.completeCapture()
        let nextBeat = beat.addingTimeInterval(60)
        XCTAssertEqual(budget.claimRequest(tier: .stall, expectedBeat: nextBeat, currentBeat: nextBeat,
                                           starved: false, threshold: 1, cooldown: 180,
                                           now: nextBeat.addingTimeInterval(2)), .ineligible)
        XCTAssertFalse(budget.episodeSampled, "cooldown rejection must leave the episode request available")
        XCTAssertEqual(budget.claimRequest(tier: .hang, expectedBeat: nextBeat, currentBeat: nextBeat,
                                           starved: false, threshold: 5, cooldown: 180,
                                           now: nextBeat.addingTimeInterval(5)), .requested)
        XCTAssertEqual(budget.lastStallSampleAt, requestedAt, "HANG preserves the STALL-only cooldown")
        budget.completeEpisode(); budget.completeCapture()
        let laterBeat = beat.addingTimeInterval(190)
        XCTAssertEqual(budget.claimRequest(tier: .stall, expectedBeat: laterBeat, currentBeat: laterBeat,
                                           starved: false, threshold: 1, cooldown: 180,
                                           now: laterBeat.addingTimeInterval(2)), .requested)
    }

    func testSamplingBudgetHangFirstPreventsBothTierDuplicatesWithoutStallCooldown() {
        let beat = Date(timeIntervalSince1970: 1000)
        var budget = RenderWatch.SampleBudget()
        XCTAssertEqual(budget.claimRequest(tier: .hang, expectedBeat: beat, currentBeat: beat,
                                           starved: false, threshold: 5, cooldown: 180,
                                           now: beat.addingTimeInterval(5)), .requested)
        XCTAssertTrue(budget.episodeSampled)
        XCTAssertNil(budget.lastStallSampleAt)
        XCTAssertEqual(budget.claimRequest(tier: .stall, expectedBeat: beat, currentBeat: beat,
                                           starved: false, threshold: 1, cooldown: 180,
                                           now: beat.addingTimeInterval(6)), .alreadyRequested)
        XCTAssertEqual(budget.claimRequest(tier: .hang, expectedBeat: beat, currentBeat: beat,
                                           starved: false, threshold: 5, cooldown: 180,
                                           now: beat.addingTimeInterval(7)), .alreadyRequested)
        XCTAssertNil(budget.lastStallSampleAt, "a HANG request or duplicate must not start the STALL cooldown")
    }

    func testSamplingBudgetRejectsCompletedAndRearmedHeartbeatSnapshots() {
        let oldBeat = Date(timeIntervalSince1970: 1000)
        var budget = RenderWatch.SampleBudget()
        budget.completeEpisode()
        XCTAssertEqual(budget.claimRequest(tier: .stall, expectedBeat: oldBeat, currentBeat: nil,
                                           starved: false, threshold: 1, cooldown: 180,
                                           now: oldBeat.addingTimeInterval(6)), .episodeEnded)
        let newBeat = oldBeat.addingTimeInterval(10)
        XCTAssertEqual(budget.claimRequest(tier: .hang, expectedBeat: oldBeat, currentBeat: newBeat,
                                           starved: false, threshold: 5, cooldown: 180,
                                           now: newBeat.addingTimeInterval(1)), .episodeEnded)
        XCTAssertFalse(budget.episodeSampled, "a stale tick must not consume the new episode's budget")
        XCTAssertNil(budget.lastStallSampleAt)
        XCTAssertEqual(budget.claimRequest(tier: .stall, expectedBeat: newBeat, currentBeat: newBeat,
                                           starved: false, threshold: 1, cooldown: 180,
                                           now: newBeat.addingTimeInterval(2)), .requested)
    }

    func testSamplingBudgetDisabledTierLeavesBothBudgetsUnused() {
        let beat = Date(timeIntervalSince1970: 1000)
        var budget = RenderWatch.SampleBudget()
        for tier in [RenderWatch.SampleTier.stall, .hang] {
            XCTAssertEqual(budget.claimRequest(tier: tier, expectedBeat: beat, currentBeat: beat,
                                               starved: false, threshold: 0, cooldown: 180,
                                               now: beat.addingTimeInterval(20)), .ineligible)
        }
        XCTAssertFalse(budget.episodeSampled)
        XCTAssertNil(budget.lastStallSampleAt)
    }

    // Saturation defers the restart (2026-08-14 contention conviction): the
    // A/B reproduced the field wedge class under DEFAULT-priority load
    // (identical signature at nice-19 was 0/12), so a wedge under a pegged
    // machine may involve contention, but these inputs do not exclude a
    // blocked main thread. The bar rises 4x under saturation instead of
    // suppressing outright: a pending heartbeat still recovers, later.
    func testSaturationRaisesTheRestartBar() {
        // Unsaturated: the normal bar fires as before.
        XCTAssertTrue(RenderWatch.shouldRecover(since: 31, threshold: 30,
                                                alreadyRecovering: false, saturated: false))
        // Saturated: the same wedge defers.
        XCTAssertFalse(RenderWatch.shouldRecover(since: 31, threshold: 30,
                                                 alreadyRecovering: false, saturated: true))
        // The elevated bar (4x) still fires -- deferral, not suppression.
        XCTAssertTrue(RenderWatch.shouldRecover(since: 121, threshold: 30,
                                                alreadyRecovering: false, saturated: true))
        XCTAssertFalse(RenderWatch.shouldRecover(since: 119, threshold: 30,
                                                 alreadyRecovering: false, saturated: true))
        // Disabled + already-recovering guards hold in both modes.
        XCTAssertFalse(RenderWatch.shouldRecover(since: 500, threshold: 0,
                                                 alreadyRecovering: false, saturated: true))
        XCTAssertFalse(RenderWatch.shouldRecover(since: 500, threshold: 30,
                                                 alreadyRecovering: true, saturated: true))
        // The 3-arg overload keeps its exact prior behavior (back-compat).
        XCTAssertTrue(RenderWatch.shouldRecover(since: 31, threshold: 30,
                                                alreadyRecovering: false))
    }

    // The per-graph wedge-line field (field wedge 39's double negative:
    // layout=+0 AND winlayout=+0 during a 1000-sample layout storm, which
    // EXCLUDED both instrumented graphs and proved the process runs more
    // SwiftUI graphs than the campaign was counting). Every graph now has a
    // counter, so an all-zero line is only possible when nothing laid out --
    // the next wedge NAMES its graph.
    func testGraphDeltaFieldNamesEveryGraph() {
        let line = RenderWatch.formatGraphDeltas([0, 0, 412, 0, 0],
                                                 ages: [-1, -1, 0.2, -1, -1])
        XCTAssertEqual(line, "content:0@- win:0@- title:412@0.2s side:0@- tray:0@-",
                       "the field must name every graph, in a stable order")
        // The enumeration must cover the whole process: a missing name here
        // is a graph that can wedge invisibly (the wedge-39 failure mode).
        XCTAssertEqual(RenderWatch.GraphBeacons.names.count, 5)
        for c in [LayoutBeaconProbe.Counter.content, .window, .titlebar, .sidebar, .tray] {
            XCTAssertTrue(RenderWatch.GraphBeacons.names.contains(where: {
                c.rawValue.hasPrefix($0) || $0.hasPrefix(String(c.rawValue.prefix(4)))
            }), "counter \(c.rawValue) has no field name")
        }
    }

    // The FALSE-EXONERATION fix (field wedge 40): a zero count means "idle"
    // ONLY when that graph's last tick is stale. A graph that entered one
    // enormous layout pass before the sampler window and is still inside it
    // also reads zero -- and reading that as innocence is how an
    // under-sensitive counter misleads worse than no counter at all. The
    // age disambiguates the two zeros, in the line itself.
    func testZeroCountWithFreshAgeIsNotExoneration() {
        let line = RenderWatch.formatGraphDeltas([0, 0, 0, 0, 0],
                                                 ages: [0.3, 44.0, -1, -1, -1])
        XCTAssertTrue(line.contains("content:0@0.3s"), """
            a graph that ticked 0.3s ago and then went silent is INSIDE a \
            pass -- the wedging graph, not an idle one
            """)
        XCTAssertTrue(line.contains("win:0@44.0s"), "a stale age is the real idle signal")
        XCTAssertTrue(line.contains("title:0@-"), "never-ticked graphs read '-'")
    }

    // Sub-region attribution inside the convicted content graph (wedge 41):
    // same count@age reading rule one level down, and the enumeration must
    // cover every sub-region a probe can report (a missing name would be a
    // silently unattributable leaf -- the exact failure the graph-level
    // enumeration test exists to prevent).
    func testSubRegionFieldNamesEveryRegion() {
        let line = RenderWatch.formatSubDeltas([0, 0, 4, 0],
                                               ages: [0.9, 18.0, 0.0, -1])
        XCTAssertEqual(line, "tail:0@0.9s doc:0@18.0s composer:4@0.0s card:0@-")
        XCTAssertEqual(RenderWatch.SubBeacons.names.count,
                       LayoutBeaconProbe.SubRegion.allCases.count,
                       "every SubRegion case needs a field name")
    }

    // The IN-FLIGHT discriminator (field wedge 42's honest negative): the
    // sub-beacons named the composer by freshest age, but the composer probe
    // measured it CONVERGING (3 measures per width change at the owner's
    // composition) -- so a fresh age on a LEAF means "most recently entered",
    // not "stuck inside". entries > exits is the unambiguous signal, and it
    // appears in the line as INSIDE:<region>.
    func testInFlightMarksOnlyUnbalancedRegions() {
        let line = RenderWatch.formatSubDeltas([1, 0, 0, 0],
                                               ages: [0.2, -1, 0.1, -1],
                                               inFlight: ["tail"])
        XCTAssertTrue(line.contains("INSIDE:tail"),
                      "an unbalanced region must be named as in-flight")
        let settled = RenderWatch.formatSubDeltas([1, 0, 0, 0],
                                                  ages: [0.2, -1, 0.1, -1],
                                                  inFlight: [])
        XCTAssertFalse(settled.contains("INSIDE:"), """
            balanced regions must NOT be marked -- a freshest-age leaf that             entered and returned is not the wedge (the composer's measured             behavior at the owner's composition)
            """)
    }

    // The 08:10Z field defect: the wedge BEGAN saturated but load dipped
    // below the threshold by the 30s decision, the instantaneous test
    // skipped the deferral, and the restart destroyed the session at the
    // exact moment starvation was lifting. The restart bar keys on the
    // EPISODE fold: entry state seeds it, any saturated tick marks it, a
    // later dip never unmarks it, and a fresh episode re-seeds.
    func testEpisodeSaturationSurvivesAMidWedgeDip() {
        // Arm saturated -> two unsaturated ticks: episode stays saturated.
        var ep = RenderWatch.foldEpisodeSaturation(current: false, armingNow: true,
                                                   beatOutstanding: false, tickSaturated: true)
        XCTAssertTrue(ep, "entry saturation seeds the episode")
        for _ in 0..<2 {
            ep = RenderWatch.foldEpisodeSaturation(current: ep, armingNow: false,
                                                   beatOutstanding: true, tickSaturated: false)
        }
        XCTAssertTrue(ep, "a mid-wedge load dip must not drop the elevated bar")
        XCTAssertFalse(RenderWatch.shouldRecover(since: 31, threshold: 30,
                                                 alreadyRecovering: false, saturated: ep),
                       "the 08:10Z restart: deferred under the episode fold")

        // Never-saturated episode: the 30s bar is unchanged.
        var quiet = RenderWatch.foldEpisodeSaturation(current: true, armingNow: true,
                                                      beatOutstanding: false, tickSaturated: false)
        XCTAssertFalse(quiet, "a fresh episode re-seeds; the last episode's state never leaks")
        quiet = RenderWatch.foldEpisodeSaturation(current: quiet, armingNow: false,
                                                  beatOutstanding: true, tickSaturated: false)
        XCTAssertFalse(quiet)
        XCTAssertTrue(RenderWatch.shouldRecover(since: 31, threshold: 30,
                                                alreadyRecovering: false, saturated: quiet))

        // Saturation ARRIVING mid-episode marks it too (OR, not entry-only).
        var late = RenderWatch.foldEpisodeSaturation(current: false, armingNow: true,
                                                     beatOutstanding: false, tickSaturated: false)
        late = RenderWatch.foldEpisodeSaturation(current: late, armingNow: false,
                                                 beatOutstanding: true, tickSaturated: true)
        XCTAssertTrue(late, "saturation during the wedge counts, not only at entry")
    }
}
