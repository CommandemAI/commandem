import XCTest
@testable import CommandemMenuBar

final class LiveChatRelaunchPlanTests: XCTestCase {
    private func observed(_ key: String = "Harbor", sid: String? = "exact-owned-session",
                          live: Bool = true, midTurn: Bool = false,
                          privacy: String = "standard", account: String = "default",
                          recent: Bool = true) -> LiveChatRelaunchPlan.Observed {
        let quit = Date(timeIntervalSince1970: 1_800_000_000)
        return .init(project: "Harbor", namespace: key, agent: "codex", account: account,
              sessionID: sid, live: live, midTurn: midTurn, privacy: privacy,
              lastTurnAt: recent ? quit.addingTimeInterval(-3600) : nil, quitAt: quit)
    }
    private func current(_ key: String = "Harbor", open: Bool = true, privacy: String = "standard",
                         stopped: Bool = false, available: Bool = true, quota: Bool = false,
                         account: String = "default") -> LiveChatRelaunchPlan.Current {
        .init(project: "Harbor", namespace: key, agent: "codex", account: account,
              open: open, privacy: privacy, stopped: stopped, accountAvailable: available, quotaBlocked: quota)
    }

    /// Owner approval 2026-12-09 reverses "only previously live tabs resume": every OPEN lane with a saved
    /// session is journaled and replayed. An idle one reattaches without a continuation; a closed one never
    /// starts. (Before this change the idle lane was dropped, so only the Admiral came back.)
    func testEveryOpenLaneWithASessionReattachesAndClosedOnesDoNot() {
        let live = observed(), idle = observed("Harbor\u{1}tab:1", live: false)
        let closed = observed("Harbor\u{1}tab:2")
        XCTAssertEqual(LiveChatRelaunchPlan.select(observed: [live, idle, closed],
            current: [current(), current(idle.namespace), current(closed.namespace, open: false)],
            restartMode: "all", killed: false),
            [.resume(.init(observation: live, exactSessionID: "exact-owned-session", continueInterruptedTurn: false)),
             .resume(.init(observation: idle, exactSessionID: "exact-owned-session", continueInterruptedTurn: false))])
    }

    /// An idle, not-live lane with no saved session has nothing to reattach to: dropped quietly, never a
    /// "no exact saved session" interruption for a lane that was never running.
    func testIdleLaneWithoutASessionIsDroppedQuietly() {
        let idle = observed("Harbor\u{1}tab:1", sid: nil, live: false)
        XCTAssertTrue(LiveChatRelaunchPlan.select(observed: [idle], current: [current(idle.namespace)],
            restartMode: "all", killed: false).isEmpty)
    }

    /// The idle-with-claim lane continues: not live, not mid-turn, but a squadron claim was running.
    func testIdleLaneWithWorkInFlightContinues() {
        var claim = observed("Harbor\u{1}tab:1", live: false)
        claim.workInFlight = true
        XCTAssertEqual(LiveChatRelaunchPlan.select(observed: [claim], current: [current(claim.namespace)],
            restartMode: "all", killed: false),
            [.resume(.init(observation: claim, exactSessionID: "exact-owned-session", continueInterruptedTurn: true))])
    }

    /// The idle-without-work lane reattaches and sends nothing (the workInFlight bit false or absent).
    func testIdleLaneWithoutWorkReattachesWithoutContinuing() {
        for bit in [nil, false] as [Bool?] {
            var idle = observed("Harbor\u{1}tab:1", live: false)
            idle.workInFlight = bit
            XCTAssertEqual(LiveChatRelaunchPlan.select(observed: [idle], current: [current(idle.namespace)],
                restartMode: "all", killed: false),
                [.resume(.init(observation: idle, exactSessionID: "exact-owned-session", continueInterruptedTurn: false))])
        }
    }

    /// Work in flight still honors the recovery setting and the approval wait: Off reattaches only, and a lane
    /// waiting on the owner's decision is never continued over it.
    func testWorkInFlightHonorsOffAndAwaitingDecision() {
        var tab = observed(live: false)
        tab.workInFlight = true
        XCTAssertEqual(LiveChatRelaunchPlan.select(observed: [tab], current: [current()],
            restartMode: "off", killed: false),
            [.resume(.init(observation: tab, exactSessionID: "exact-owned-session", continueInterruptedTurn: false))])
        tab.awaitingDecision = true
        XCTAssertEqual(LiveChatRelaunchPlan.select(observed: [tab], current: [current()],
            restartMode: "all", killed: false),
            [.resume(.init(observation: tab, exactSessionID: "exact-owned-session", continueInterruptedTurn: false))])
    }

    /// Additive field: a record written before it decodes with nil, and one with it round-trips.
    func testWorkInFlightIsAnAdditiveJournalField() throws {
        let old = #"{"project":"Harbor","namespace":"Harbor","agent":"codex","account":"default","sessionID":"s","live":true,"midTurn":false,"privacy":"standard"}"#
        let decoded = try JSONDecoder().decode(LiveChatRelaunchPlan.Observed.self, from: Data(old.utf8))
        XCTAssertNil(decoded.workInFlight)
        var tab = observed()
        tab.workInFlight = true
        let round = try JSONDecoder().decode(LiveChatRelaunchPlan.Observed.self, from: JSONEncoder().encode(tab))
        XCTAssertEqual(round.workInFlight, true)
        XCTAssertNil(tab.reattachOnly.workInFlight, "a closed window clears the continuation")
    }

    func testAdmiralStartsFirstEvenAfterTwoDaysAndWithRecoveryOff() {
        var admiral = observed("Harbor\u{1}admiral", sid: "admiral-session", live: false)
        admiral.lastTurnAt = admiral.quitAt?.addingTimeInterval(-2 * 24 * 3600)
        var hidden = current(admiral.namespace)
        hidden.isAdmiral = true
        hidden.visible = false
        let visible = observed()
        let decisions = LiveChatRelaunchPlan.select(observed: [visible, admiral],
            current: [current(), hidden], restartMode: "off", killed: false)
        XCTAssertEqual(decisions, [
            .resume(.init(observation: admiral, exactSessionID: "admiral-session", continueInterruptedTurn: false)),
            .resume(.init(observation: visible, exactSessionID: "exact-owned-session", continueInterruptedTurn: false))
        ])
    }

    func testAdmiralAlwaysContinuesInterruptedTurnUnlessAwaitingDecision() {
        var tab = observed("Harbor\u{1}admiral", midTurn: true, recent: false)
        var admiral = current(tab.namespace)
        admiral.isAdmiral = true
        admiral.visible = false
        for awaiting in [false, true] {
            tab.awaitingDecision = awaiting
            XCTAssertEqual(LiveChatRelaunchPlan.select(observed: [tab], current: [admiral],
                restartMode: "off", killed: false),
                [.resume(.init(observation: tab, exactSessionID: "exact-owned-session",
                               continueInterruptedTurn: !awaiting))])
        }
    }

    func testAdmiralQuotaWaitIsTimerOnlyEvenWhenInterrupted() {
        var tab = observed("Harbor\u{1}admiral", midTurn: true, recent: false)
        tab.quotaBlocked = true
        var admiral = current(tab.namespace, quota: true)
        admiral.isAdmiral = true
        admiral.pendingQuotaSession = tab.sessionID
        XCTAssertEqual(LiveChatRelaunchPlan.select(observed: [tab], current: [admiral],
            restartMode: "off", killed: false),
            [.timerOnly(.init(observation: tab, exactSessionID: "exact-owned-session",
                              continueInterruptedTurn: false))])
    }

    func testMidTurnContinuationHonorsOffWhileStillReattaching() {
        let tab = observed(midTurn: true)
        for mode in ["off", "current", "all"] {
            XCTAssertEqual(LiveChatRelaunchPlan.select(observed: [tab], current: [current()],
                restartMode: mode, killed: false), [.resume(.init(observation: tab,
                    exactSessionID: "exact-owned-session", continueInterruptedTurn: mode != "off"))])
        }
    }

    func testUnknownOrLatestSessionProducesInterruptedInsteadOfGuessing() {
        for sid in [nil, "", "@latest", "latest", "bad\nidentifier"] {
            let tab = observed(sid: sid)
            XCTAssertEqual(LiveChatRelaunchPlan.select(observed: [tab], current: [current()],
                restartMode: "all", killed: false), [.interrupted(tab)])
        }
    }

    func testPreviouslyLiveOffscreenTabsReattachEvenWithoutRecentTurnTime() {
        let tabs = (0..<8).map { index in
            observed("Harbor\u{1}tab:\(index)", sid: "exact-\(index)", recent: index < 4)
        }
        let openTabs = tabs.enumerated().map { index, tab in
            var value = current(tab.namespace)
            value.visible = index == 5
            return value
        }
        let decisions = LiveChatRelaunchPlan.select(observed: tabs, current: openTabs,
            restartMode: "all", killed: false)
        XCTAssertEqual(decisions, ([tabs[5]] + tabs.enumerated().compactMap { index, tab in
            index == 5 ? nil : tab
        }).map { .resume(.init(observation: $0, exactSessionID: $0.sessionID!, continueInterruptedTurn: false)) })
    }

    func testPrivacyStopKillQuotaAccountAndAmbiguityRefuse() {
        let tab = observed()
        for blocked in [current(open: false), current(privacy: "incognito"), current(privacy: "strict"),
                        current(stopped: true), current(available: false), current(quota: true),
                        current(account: "other")] {
            XCTAssertTrue(LiveChatRelaunchPlan.select(observed: [tab], current: [blocked],
                restartMode: "all", killed: false).isEmpty)
        }
        for privacy in ["incognito", "strict", "unknown"] {
            XCTAssertTrue(LiveChatRelaunchPlan.select(observed: [observed(privacy: privacy)], current: [current()],
                restartMode: "all", killed: false).isEmpty)
        }
        XCTAssertTrue(LiveChatRelaunchPlan.select(observed: [tab], current: [current()], restartMode: "all", killed: true).isEmpty)
        XCTAssertTrue(LiveChatRelaunchPlan.select(observed: [tab, tab], current: [current()], restartMode: "all", killed: false).isEmpty)
        XCTAssertTrue(LiveChatRelaunchPlan.select(observed: [tab], current: [current(), current()], restartMode: "all", killed: false).isEmpty)
    }

    func testNamespaceAndAccountAreByteExactAndUnknownModeRefuses() {
        let nfc = "Harbor\u{1}caf\u{e9}", nfd = "Harbor\u{1}cafe\u{301}"
        XCTAssertNotEqual(Array(nfc.utf8), Array(nfd.utf8))
        XCTAssertTrue(LiveChatRelaunchPlan.select(observed: [observed(nfc)], current: [current(nfd)],
            restartMode: "all", killed: false).isEmpty)
        XCTAssertTrue(LiveChatRelaunchPlan.select(observed: [observed()], current: [current()],
            restartMode: "unknown", killed: false).isEmpty)
    }
    func testCurrentModeDoesNotContinueHiddenOrAwaitingDecisionTabs() {
        var hidden = current()
        hidden.visible = false
        let prior = observed(midTurn: true)
        XCTAssertEqual(LiveChatRelaunchPlan.select(observed: [prior], current: [hidden], restartMode: "current", killed: false),
            [.resume(.init(observation: prior, exactSessionID: "exact-owned-session", continueInterruptedTurn: false))])
        var awaiting = prior
        awaiting.awaitingDecision = true
        XCTAssertEqual(LiveChatRelaunchPlan.select(observed: [awaiting], current: [current()], restartMode: "all", killed: false),
            [.resume(.init(observation: awaiting, exactSessionID: "exact-owned-session", continueInterruptedTurn: false))])
        var quota = prior
        quota.quotaBlocked = true
        XCTAssertTrue(LiveChatRelaunchPlan.select(observed: [quota], current: [current()], restartMode: "all", killed: false).isEmpty)
    }

}
