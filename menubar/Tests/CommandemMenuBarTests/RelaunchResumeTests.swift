import XCTest
@testable import CommandemMenuBar

final class RelaunchResumeTests: XCTestCase {
    private func facts(_ edit: (inout RelaunchResumeFacts) -> Void = { _ in }) -> RelaunchResumeFacts {
        var f = RelaunchResumeFacts(interrupted: true)
        edit(&f)
        return f
    }

    // MARK: Which chats resume

    func testInterruptedChatResumesAutomaticallyByDefault() {
        XCTAssertEqual(RelaunchResumePolicy.decide(facts()), .autoSend)
    }

    func testChatThatWasNotMidTurnIsLeftAlone() {
        XCTAssertEqual(RelaunchResumePolicy.decide(facts { $0.interrupted = false }), .none(.notInterrupted))
    }

    func testNeverUnderQuotaPrivacyReviewOrPendingApproval() {
        XCTAssertEqual(RelaunchResumePolicy.decide(facts { $0.quotaHold = true }), .none(.quotaHold))
        XCTAssertEqual(RelaunchResumePolicy.decide(facts { $0.privacyReview = true }), .none(.privacyReview))
        XCTAssertEqual(RelaunchResumePolicy.decide(facts { $0.pendingApproval = true }), .none(.pendingApproval))
    }

    func testNeverAfterTheOwnerAlreadySentSomething() {
        XCTAssertEqual(RelaunchResumePolicy.decide(facts { $0.ownerSentSinceRestart = true }), .none(.ownerSent))
    }

    func testExactlyOncePerInterruptedTurn() {
        XCTAssertEqual(RelaunchResumePolicy.decide(facts { $0.alreadyResumed = true }), .none(.alreadyResumed))
    }

    func testSettingOffOffersOneTapContinueInsteadOfSending() {
        XCTAssertEqual(RelaunchResumePolicy.decide(facts { $0.enabled = false }), .offerContinue)
        // The offer is withheld in exactly the cases where an automatic send would be.
        XCTAssertEqual(RelaunchResumePolicy.decide(facts { $0.enabled = false; $0.quotaHold = true }), .none(.quotaHold))
        XCTAssertEqual(RelaunchResumePolicy.decide(facts { $0.enabled = false; $0.ownerSentSinceRestart = true }), .none(.ownerSent))
    }

    func testSettingDefaultsOnAndReadsAnExplicitOff() {
        let suite = "relaunch-resume-" + UUID().uuidString
        let d = ScratchDefaults(suiteName: suite)!
        defer { d.removePersistentDomain(forName: suite) }
        XCTAssertTrue(RelaunchResumePrefs.enabled(d))
        d.set(false, forKey: RelaunchResumePrefs.key)
        XCTAssertFalse(RelaunchResumePrefs.enabled(d))
    }

    // MARK: Undo window

    func testUndoBeforeTheWindowEndsCancelsAndNothingIsSent() {
        let t0 = Date(timeIntervalSince1970: 1_000)
        var c = RelaunchResumeCountdown(startedAt: t0)
        XCTAssertEqual(c.undo(now: t0.addingTimeInterval(3)), .cancelled)
        XCTAssertEqual(c.fire(now: t0.addingTimeInterval(11), facts: facts()), .skip)
        XCTAssertEqual(c.state, .cancelled)
    }

    func testFiringBeforeTheDeadlineDoesNothingYet() {
        let t0 = Date(timeIntervalSince1970: 1_000)
        var c = RelaunchResumeCountdown(startedAt: t0)
        XCTAssertEqual(c.fire(now: t0.addingTimeInterval(4), facts: facts()), .notYet)
        XCTAssertEqual(c.state, .pending)
    }

    func testAtTheDeadlineItSendsOnceThenUndoOffersStop() {
        let t0 = Date(timeIntervalSince1970: 1_000)
        var c = RelaunchResumeCountdown(startedAt: t0)
        XCTAssertEqual(c.fire(now: t0.addingTimeInterval(10), facts: facts()), .send)
        XCTAssertEqual(c.state, .sent)
        XCTAssertEqual(c.fire(now: t0.addingTimeInterval(12), facts: facts()), .notYet, "never a second send")
        XCTAssertEqual(c.undo(now: t0.addingTimeInterval(12)), .offerStop)
    }

    func testFactsChangingDuringTheWindowCancelTheSend() {
        let t0 = Date(timeIntervalSince1970: 1_000)
        for edit: (inout RelaunchResumeFacts) -> Void in
            [{ $0.ownerSentSinceRestart = true }, { $0.quotaHold = true }, { $0.pendingApproval = true },
             { $0.privacyReview = true }] {
            var c = RelaunchResumeCountdown(startedAt: t0)
            XCTAssertEqual(c.fire(now: t0.addingTimeInterval(10), facts: facts(edit)), .skip)
            XCTAssertEqual(c.state, .cancelled)
        }
    }

    func testUndoAfterCancelHasNothingToUndo() {
        let t0 = Date(timeIntervalSince1970: 1_000)
        var c = RelaunchResumeCountdown(startedAt: t0)
        _ = c.undo(now: t0.addingTimeInterval(1))
        XCTAssertEqual(c.undo(now: t0.addingTimeInterval(2)), .nothingToUndo)
    }

    // MARK: Tabs that could not reattach

    func testEverySkipReasonThatLeavesAnEmptyTabGetsAPlainLineAndReopen() {
        let reasons = ["settings_privacy_or_account_changed", "policy_or_ambiguous_identity_refused_record_retired",
                       "prestart_state_changed", "exact_saved_session_missing", "saved_session_selection_mismatch",
                       "saved_history_scope_refused_record_retired", "process_exited_before_ready",
                       "exact_session_not_confirmed", "started_state_changed", "readiness_timeout",
                       "native_session_unconfirmed_no_message", "some_future_reason", "account_changed", "agent_changed",
                       "pick_changed", "profile_missing", "privacy_changed", "chat_state_missing", "chat_missing"]
        for reason in reasons {
            let line = RelaunchReattachFailure.line(forSkipReason: reason)
            XCTAssertNotNil(line, reason)
            XCTAssertEqual(line?.offersReopen, true, reason)
            XCTAssertFalse(line?.text.contains("\u{2014}") ?? true, reason)
            XCTAssertFalse(line?.text.contains("_") ?? true, "no raw reason code in the owner's line: \(reason)")
        }
    }

    func testAClosedTabOrAdoptedProcessNeedsNoLine() {
        XCTAssertNil(RelaunchReattachFailure.line(forSkipReason: "project_or_tab_closed"))
        XCTAssertNil(RelaunchReattachFailure.line(forSkipReason: "existing_process_preserved"))
    }

    func testDistinctCausesReadDifferently() {
        let a = RelaunchReattachFailure.line(forSkipReason: "settings_privacy_or_account_changed")?.text
        let b = RelaunchReattachFailure.line(forSkipReason: "prestart_state_changed")?.text
        XCTAssertNotNil(a); XCTAssertNotEqual(a, b)
        let names = ["account_changed", "agent_changed", "pick_changed", "profile_missing", "privacy_changed", "chat_missing"]
        let lines = names.compactMap { RelaunchReattachFailure.line(forSkipReason: $0)?.text }
        XCTAssertEqual(Set(lines).count, names.count, "each condition reads differently")
    }
}

/// Convicted 2026-12-11 (chat_events.log 17:16:52Z, `RELAUNCH-RESTORE step=fire ... outcome=notYet`, then
/// nothing): the wake-up fired a hair before the deadline, `.notYet` returned with no reschedule, and the
/// banner sat at "0 s" forever. Both the unplanned and the planned schedulers share this firing driver.
@MainActor
final class RelaunchResumeNotYetTests: XCTestCase {
    private var old: UserDefaults?
    override func setUp() {
        old = TestPrefsOverride.active
        TestPrefsOverride.active = ScratchDefaults(suiteName: "relaunch-notyet-" + UUID().uuidString)!
    }
    override func tearDown() { TestPrefsOverride.active = old }

    private func pendingChat(planned: Bool, started: Date) -> (CommandemChat, RelaunchResumeCountdown) {
        let chat = CommandemChat()
        chat.registryProject = "fixture-\(planned ? "planned" : "unplanned")"
        chat.registryPreferenceKey = "fixture-key-\(planned)"
        chat.setLastStartArgsForTesting(project: chat.registryProject ?? "fixture", agent: "codex")
        let countdown = RelaunchResumeCountdown(startedAt: started)
        chat.relaunchResumeCountdown = countdown
        chat.relaunchResume = .pending(deadline: countdown.deadline)
        chat.interruptedNotice = true
        return (chat, countdown)
    }

    func testWakingAHairEarlyRetriesAndLeavesNoOrphanedBanner() async {
        for planned in [false, true] {
            let started = Date(timeIntervalSince1970: 1_000_000)
            let (chat, countdown) = pendingChat(planned: planned, started: started)
            var clock = countdown.deadline.addingTimeInterval(-0.01)
            var slept: [TimeInterval] = []
            await chat.runRelaunchResumeFire(session: "s1", generation: chat.generation, now: { clock },
                                             sleep: { slept.append($0); clock = clock.addingTimeInterval($0) })
            XCTAssertEqual(slept.count, 1, "planned=\(planned): one retry after the early wake")
            XCTAssertEqual(slept.first ?? 0, 0.26, accuracy: 0.001, "remaining 0.01 s plus the 0.25 s margin")
            XCTAssertNotEqual(chat.relaunchResume, .pending(deadline: countdown.deadline),
                              "planned=\(planned): the banner must not stay pending")
            XCTAssertNotEqual(chat.relaunchResumeCountdown?.state, .pending)
        }
    }

    func testAnEndlessEarlyClockEndsInTheManualContinueNotAStuckBanner() async {
        let started = Date(timeIntervalSince1970: 2_000_000)
        let (chat, countdown) = pendingChat(planned: false, started: started)
        let frozen = countdown.deadline.addingTimeInterval(-5)
        var sleeps = 0
        await chat.runRelaunchResumeFire(session: "s1", generation: chat.generation, now: { frozen },
                                         sleep: { _ in sleeps += 1 })
        XCTAssertEqual(sleeps, 3, "bounded retries")
        XCTAssertEqual(chat.relaunchResume, .manualOffer)
        XCTAssertTrue(chat.interruptedNotice)
    }
}
