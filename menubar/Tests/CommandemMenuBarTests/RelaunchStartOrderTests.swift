import XCTest
@testable import CommandemMenuBar

final class RelaunchStartOrderTests: XCTestCase {
    private func item(_ ns: String, _ t: Double?) -> RelaunchStartItem {
        .init(namespace: ns, lastUsed: t.map { Date(timeIntervalSince1970: $0) })
    }
    private func drain(_ q: RelaunchStartQueue) -> [String] {
        var q = q; var out: [String] = []
        while let i = q.next() { out.append(i.namespace) }
        return out
    }
    private var items: [RelaunchStartItem] { [item("A", 100), item("B", 300), item("C", 200), item("D", nil)] }

    // MARK: Order

    func testVisibleTabFirstThenMostRecentUseThenUnknown() {
        XCTAssertEqual(drain(.init(items: items, selected: ["C"])), ["C", "B", "A", "D"])
    }

    func testWithNothingSelectedItIsPureRecency() {
        XCTAssertEqual(drain(.init(items: items, selected: [])), ["B", "C", "A", "D"])
    }

    func testSeveralVisiblePanesKeepTheirPaneOrderAtTheFront() {
        XCTAssertEqual(drain(.init(items: items, selected: ["A", "D"])), ["A", "D", "B", "C"])
    }

    func testTiesAndUnknownRecencyKeepTheJournalOrder() {
        let tied = [item("X", nil), item("Y", nil), item("Z", 50), item("W", 50)]
        XCTAssertEqual(drain(.init(items: tied, selected: [])), ["Z", "W", "X", "Y"])
    }

    func testASelectedNamespaceThatIsNotPendingChangesNothing() {
        XCTAssertEqual(drain(.init(items: items, selected: ["nope"])), ["B", "C", "A", "D"])
    }

    // MARK: Selecting a pending tab

    func testSelectingAPendingTabJumpsItToTheFront() {
        var q = RelaunchStartQueue(items: items, selected: ["C"])
        q.promote(namespace: "A")
        XCTAssertEqual(drain(q), ["A", "C", "B", "D"])
    }

    func testPromotingAfterSomeStartedOnlyReordersWhatIsStillPending() {
        var q = RelaunchStartQueue(items: items, selected: ["C"])
        XCTAssertEqual(q.next()?.namespace, "C")
        q.promote(namespace: "D")
        q.promote(namespace: "C") // already started: nothing to promote
        XCTAssertEqual(drain(q), ["D", "B", "A"])
    }

    func testPromotingTheFrontOrAnUnknownTabIsHarmless() {
        var q = RelaunchStartQueue(items: items, selected: ["C"])
        q.promote(namespace: "C"); q.promote(namespace: "ghost")
        XCTAssertEqual(drain(q), ["C", "B", "A", "D"])
    }

    // MARK: Concurrency

    func testThreeReadinessWaitsMayRunAtOnce() {
        XCTAssertEqual(RelaunchStartPolicy.maxConcurrentReadiness, 3)
        XCTAssertEqual(RelaunchStartPolicy.slots(running: 0), 3)
        XCTAssertEqual(RelaunchStartPolicy.slots(running: 2), 1)
        XCTAssertEqual(RelaunchStartPolicy.slots(running: 3), 0)
        XCTAssertEqual(RelaunchStartPolicy.slots(running: 9), 0)
    }

    // MARK: Reconnecting versus the setup card

    func testReconnectingWinsOverTheSetupCard() {
        XCTAssertEqual(ChatBlankState.resolve(reconnecting: true, setupEligible: true), .reconnecting)
        XCTAssertEqual(ChatBlankState.resolve(reconnecting: true, setupEligible: false), .reconnecting)
        XCTAssertEqual(ChatBlankState.resolve(reconnecting: false, setupEligible: true), .setupCard)
        XCTAssertEqual(ChatBlankState.resolve(reconnecting: false, setupEligible: false), .none)
    }

    func testReconnectingLineShowsWholeElapsedSeconds() {
        XCTAssertEqual(RelaunchReconnectingText.line(elapsed: 0), "Reconnecting\u{2026} 0s")
        XCTAssertEqual(RelaunchReconnectingText.line(elapsed: 7.9), "Reconnecting\u{2026} 7s")
        XCTAssertEqual(RelaunchReconnectingText.line(elapsed: -3), "Reconnecting\u{2026} 0s")
        XCTAssertFalse(RelaunchReconnectingText.line(elapsed: 12).contains("\u{2014}"))
    }

    /// The pane uses ChatSetupCardEligibility.showsCard (a release-compiler
    /// workaround); it must keep ChatBlankState's truth table, and must not
    /// read eligibility (a preferences read) while reconnecting.
    func testSetupCardDecisionMatchesBlankStateTruthTable() {
        for reconnecting in [false, true] {
            for eligible in [false, true] {
                var asked = false
                let shows = ChatSetupCardEligibility.showsCard(reconnecting: reconnecting) { asked = true; return eligible }
                XCTAssertEqual(shows, ChatBlankState.resolve(reconnecting: reconnecting, setupEligible: eligible) == .setupCard,
                               "reconnecting=\(reconnecting) eligible=\(eligible)")
                XCTAssertEqual(asked, !reconnecting)
            }
        }
    }

    // MARK: Instrument

    func testReadySuffixIsAnAdditiveFieldOrNothing() {
        XCTAssertEqual(RelaunchLogFields.readySuffix(milliseconds: 4321), " ready_ms=4321")
        XCTAssertEqual(RelaunchLogFields.readySuffix(milliseconds: nil), "")
        XCTAssertEqual(RelaunchLogFields.readySuffix(milliseconds: -5), " ready_ms=0")
    }
}

final class RelaunchReadinessWatchTests: XCTestCase {
    func testStalledTicksStillTimeOutByElapsedTimeNotTickCount() {
        var w = RelaunchReadinessWatch()
        XCTAssertEqual(w.verdict(elapsed: .milliseconds(200)), .waiting)
        // One tick that resumes 423 s later: the old 150-tick loop would have kept waiting.
        XCTAssertEqual(w.verdict(elapsed: .seconds(423)), .timedOut)
    }
    func testSlowIsReportedOnceThenTimeout() {
        var w = RelaunchReadinessWatch()
        XCTAssertEqual(w.verdict(elapsed: .seconds(11)), .slow)
        XCTAssertEqual(w.verdict(elapsed: .seconds(12)), .waiting)
        XCTAssertEqual(w.verdict(elapsed: .seconds(30)), .timedOut)
    }
    func testSlowLineNamesStageAndStart() {
        let l = RelaunchReadinessWatch.slowLine(project: "p", namespace: "p", startedAtISO: "2026-11-18T17:23:58Z", elapsedMs: 10100, stage: "awaiting_provider_ready", ticks: 12)
        XCTAssertTrue(l.contains("stage=awaiting_provider_ready") && l.contains("started_at=2026-11-18T17:23:58Z") && l.contains("elapsed_ms=10100"))
    }
    /// The 2026-11-18 shape: ticks arrive at 0.2 s, then none for 420 s of clock time, then one.
    func testStalledTickSourceLogsSlowOnceAndEndsOnElapsedTime() {
        var w = RelaunchReadinessWatch()
        var slow = 0, ended: Duration?
        for at in [Duration.milliseconds(200), .seconds(423), .seconds(423)] {
            switch w.verdict(elapsed: at) {
            case .slow: slow += 1
            case .timedOut: ended = ended ?? at
            case .waiting: break
            }
            if ended != nil { break }
        }
        XCTAssertEqual(ended, .seconds(423), "must end on elapsed time at the first tick after the stall")
        XCTAssertLessThanOrEqual(slow, 1)
        // A stall that lands between slowAfter and deadline reports slow exactly once.
        var v = RelaunchReadinessWatch()
        XCTAssertEqual(v.verdict(elapsed: .seconds(15)), .slow)
        XCTAssertEqual(v.verdict(elapsed: .seconds(16)), .waiting)
    }
}
