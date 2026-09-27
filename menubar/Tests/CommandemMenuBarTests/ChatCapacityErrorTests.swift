import XCTest
@testable import CommandemMenuBar

final class ChatCapacityErrorTests: XCTestCase {
    @MainActor
    func testChatErrorEventStopsSpinnerAndShowsRecovery() {
        let chat = CommandemChat()
        chat.busy = true
        chat.handle(Data(#"{"event":"error","message":"You've hit your session limit · resets 1:30am"}"#.utf8))
        XCTAssertFalse(chat.busy)
        // A limit is a HOLD, not a red error row: the banner is the one surface.
        XCTAssertNil(chat.lastError)
        XCTAssertEqual(chat.quotaHold?.kind, .limit)
        XCTAssertEqual(chat.quotaHold?.reason, "You've hit your session limit · resets 1:30am")
        XCTAssertNotNil(chat.quotaHold?.resetsAt)
    }
    func testSessionLimitKeepsResetAndExplainsRecovery() {
        let raw = "You've hit your session limit · resets 1:30am (America/New_York)"
        let message = ChatCapacityError.message(raw)
        XCTAssertTrue(message.hasPrefix(raw))
        XCTAssertTrue(message.contains("switch agents"))
        XCTAssertTrue(message.contains("available provider credits"))
    }

    func testExhaustedCreditsExplainsAccountAction() {
        XCTAssertTrue(ChatCapacityError.message("Credit balance is too low").contains("Check the provider account"))
    }

    func testUnrelatedErrorsRemainUnchanged() {
        XCTAssertEqual(ChatCapacityError.message("test failed: budget calculation mismatch"), "test failed: budget calculation mismatch")
    }

    func testSelectedModelCapacityIsDistinctFromProfileQuota() {
        let raw = "codex exit status 1: Selected model is at capacity. Please try a different model."
        XCTAssertTrue(ChatCapacityError.isModelCapacity(raw))
        XCTAssertNil(ChatCapacityError.kind(raw))
        let message = ChatCapacityError.message(raw)
        XCTAssertTrue(message.hasPrefix(raw))
        XCTAssertTrue(message.contains("Choose another model"))
    }

    func testOrdinaryCapacityTextDoesNotBecomeModelRecovery() {
        XCTAssertFalse(ChatCapacityError.isModelCapacity("The planning view has capacity for four workers"))
        XCTAssertFalse(ChatCapacityError.isModelCapacity("Provider connection failed"))
    }

    @MainActor
    func testModelCapacityStopsTurnWithoutStartingQuotaHold() {
        let chat = CommandemChat()
        chat.busy = true
        chat.handle(Data(#"{"event":"error","message":"Selected model is at capacity. Please try a different model."}"#.utf8))
        XCTAssertFalse(chat.busy)
        XCTAssertNil(chat.quotaHold)
        XCTAssertTrue(ChatCapacityError.isModelCapacity(chat.lastError ?? ""))
    }

    @MainActor
    func testModelCapacityRetryPreservesLatestRejectedPromptOnce() {
        let chat = CommandemChat()
        chat.messages = [
            .init(role: "user", text: "older"),
            .init(role: "assistant", text: "answer"),
            .init(role: "user", text: "retry this"),
            .init(role: "user", text: "queued later", queued: true),
        ]
        chat.lastError = "Selected model is at capacity. Please try a different model."
        XCTAssertTrue(chat.prepareModelCapacityRetry())
        XCTAssertEqual(chat.pendingResend, "retry this")
        XCTAssertNil(chat.pendingResendRoadmapRef)
        XCTAssertNil(chat.lastError)
    }

    func testCodex451TransportFailureBecomesReadableRecoveryState() {
        let raw = "Codex turn failed: stream disconnected before completion: no_biscuit_no_service\n"
            + "\u{001B}[31m[ERROR][mcp::transport::worker]\u{001B}[m worker quit: UnexpectedServerResponse(\"HTTP 451\")\n"
            + "\u{001B}[31m[ERROR][mcp::transport::worker]\u{001B}[m worker quit: UnexpectedServerResponse(\"HTTP 451\")"
        let message = ChatCapacityError.message(raw)
        XCTAssertEqual(message, "Codex's provider rejected the connection (HTTP 451) before the turn completed. Reconnect and retry. If it repeats, sign in to Codex again and check whether your account or network permits the service.")
        XCTAssertFalse(message.contains("\u{001B}"))
        XCTAssertFalse(message.contains("mcp::transport"))
    }

    func testUnknownErrorStripsANSIAndDuplicateLines() {
        let raw = "\u{001B}[31mfailed\u{001B}[0m\nfailed"
        XCTAssertEqual(ChatCapacityError.message(raw), "failed")
    }

    func testOSCBackslashTerminatorsDoNotEatInterveningDiagnostic() {
        let raw = "\u{001B}]8;;https://example.com\u{001B}\\link\u{001B}]8;;\u{001B}\\\nimportant failure"
        XCTAssertEqual(ChatCapacityError.sanitized(raw), "link\nimportant failure")
    }

    func testCapturedInterruptedOSCKeepsFollowingDiagnostic() {
        let raw = "transport worker stopped\n"
            + "\u{001B}]8;;https://accounts.example.invalid/auth\n"
            + "provider authentication failed"
        XCTAssertEqual(
            ChatCapacityError.sanitized(raw),
            "transport worker stopped\nprovider authentication failed")
    }

    func testCapturedNestedOSCEscapesDoNotConsumeVisibleText() {
        // A title-setting OSC interrupted an OSC-8 opener in one captured
        // worker line. The first terminator closes the nested control; the
        // later OSC-8 closer must still be removed independently.
        let raw = "\u{001B}]8;;https://example.invalid"
            + "\u{001B}]0;provider worker\u{0007}visible failure"
            + "\u{001B}]8;;\u{001B}\\"
        XCTAssertEqual(ChatCapacityError.sanitized(raw), "visible failure")
    }

    func testUnattributedHTTP451KeepsItsOriginalDiagnostic() {
        let raw = "[mcp::transport::worker] UnexpectedServerResponse(HTTP 451)"
        XCTAssertEqual(ChatCapacityError.message(raw), raw)
    }
}

final class ChatCapacityResetParsingTests: XCTestCase {
    func testKindClassifiesLimitsCreditsAndNothingElse() {
        XCTAssertEqual(ChatCapacityError.kind("You've hit your session limit · resets 1am"), .limit)
        XCTAssertEqual(ChatCapacityError.kind("Individual quota reached. Resets in 3h23m36s."), .limit)
        XCTAssertEqual(ChatCapacityError.kind("Credit balance is too low"), .credits)
        XCTAssertNil(ChatCapacityError.kind("the budget calculation mismatch"))
    }

    func testRelativeResetAddsToNow() {
        let now = Date(timeIntervalSince1970: 1_000_000)
        let d = ChatCapacityError.resetDate(in: "Individual quota reached. Please upgrade. Resets in 3h23m36s.", now: now)
        XCTAssertEqual(d?.timeIntervalSince(now), 3 * 3600 + 23 * 60 + 36)
        let d2 = ChatCapacityError.resetDate(in: "rate limited · resets in 2h 13m", now: now)
        XCTAssertEqual(d2?.timeIntervalSince(now), 2 * 3600 + 13 * 60)
    }

    func testAbsoluteResetResolvesToNextOccurrenceInNamedZone() {
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = TimeZone(identifier: "America/New_York")!
        // 22:46 New York on 2026-09-14
        let now = cal.date(from: DateComponents(year: 2026, month: 9, day: 14, hour: 22, minute: 46))!
        let d = ChatCapacityError.resetDate(in: "You've hit your session limit · resets 1am (America/New_York)", now: now, calendar: cal)
        let expect = cal.date(from: DateComponents(year: 2026, month: 9, day: 15, hour: 1, minute: 0))!
        XCTAssertEqual(d, expect)
        let d2 = ChatCapacityError.resetDate(in: "resets 1:30pm", now: now, calendar: cal)
        let expect2 = cal.date(from: DateComponents(year: 2026, month: 9, day: 15, hour: 13, minute: 30))!
        XCTAssertEqual(d2, expect2)
    }

    func testNoResetHintYieldsNil() {
        XCTAssertNil(ChatCapacityError.resetDate(in: "You've hit your session limit"))
    }
}


final class ChatQuotaHoldTests: XCTestCase {
    private func limitError() -> Data {
        Data(#"{"event":"error","message":"You've hit your session limit · resets 1am (America/New_York)"}"#.utf8)
    }

    @MainActor
    func testQueuedMessagesFreezeInsteadOfDrainingIntoTheLimit() {
        let chat = CommandemChat()
        chat.busy = true
        chat.messages = [
            .init(role: "user", text: "first"),
            .init(role: "assistant", text: "working"),
            .init(role: "user", text: "second", queued: true),
            .init(role: "user", text: "third", queued: true),
        ]
        chat.handle(limitError())
        XCTAssertNotNil(chat.quotaHold)
        XCTAssertEqual(chat.heldCount, 2, "both queued messages are held locally")
        // advanceQueue did NOT run: the bubbles stay queued, nothing went live.
        XCTAssertEqual(chat.messages.filter { $0.queued }.count, 2)
        XCTAssertFalse(chat.busy)
    }

    @MainActor
    func testRepeatedLimitTextCollapsesIntoTheHoldCounter() {
        let chat = CommandemChat()
        chat.handle(limitError())
        let limit = #"{"event":"message","role":"assistant","text":"You've hit your session limit · resets 1am"}"#
        chat.handle(Data(limit.utf8))
        chat.handle(Data(limit.utf8))
        chat.handle(Data(limit.utf8))
        let bubbles = chat.messages.filter { $0.role == "assistant" && ChatCapacityError.kind($0.text) != nil }
        XCTAssertEqual(bubbles.count, 1, "the provider's limit line appears once")
        XCTAssertEqual(chat.quotaHold?.hits, 3, "repeats bump the counter")
    }

    @MainActor
    func testSendWhileHeldQueuesLocallyAndForceBypasses() {
        let chat = CommandemChat()
        chat.handle(limitError())
        chat.send("hello while limited")
        XCTAssertEqual(chat.heldCount, 1)
        XCTAssertEqual(chat.messages.last?.queued, true)
        XCTAssertEqual(chat.messages.last?.text, "hello while limited")
        XCTAssertNil(chat.lastError, "a held send is not an error")
        // force goes past the hold: it is NOT held (with no stdin here it is
        // the pre-existing silent no-op, exactly as before the hold existed)
        chat.send("urgent", force: true)
        XCTAssertEqual(chat.heldCount, 1)
        XCTAssertEqual(chat.messages.last?.text, "hello while limited")
    }

    @MainActor
    func testSecondLimitErrorExtendsTheEpisodeRatherThanRestarting() {
        let chat = CommandemChat()
        chat.handle(limitError())
        let started = chat.quotaHold!.startedAt
        chat.handle(limitError())
        XCTAssertEqual(chat.quotaHold?.hits, 2)
        XCTAssertEqual(chat.quotaHold?.startedAt, started)
    }

    @MainActor
    func testReleaseWithoutDispatchKeepsHeldMessagesQueued() {
        let chat = CommandemChat()
        chat.handle(limitError())
        chat.send("later")
        chat.releaseQuotaHold(dispatch: false)
        XCTAssertNil(chat.quotaHold)
        XCTAssertEqual(chat.heldCount, 1)
        XCTAssertEqual(chat.messages.last?.queued, true)
    }

    // Owner decision 2026-09-27: a new hold WAITS and sends at the reset by
    // default (queuing across 5-hour windows on by default); the banner's
    // choice persists as the next hold's default.
    @MainActor
    func testNewHoldDefaultsToWaitThenSendAndTheChoicePersists() {
        let key = ChatLifecyclePrefs.sendAtResetKey
        let saved = UserDefaults.standard.object(forKey: key)
        defer { if let saved { UserDefaults.standard.set(saved, forKey: key) } else { UserDefaults.standard.removeObject(forKey: key) } }
        UserDefaults.standard.removeObject(forKey: key)
        let chat = CommandemChat()
        chat.handle(limitError())
        XCTAssertEqual(chat.quotaHold?.sendAtReset, true, "default: wait, then send")
        chat.armSendAtReset(false)
        XCTAssertEqual(chat.quotaHold?.sendAtReset, false)
        XCTAssertEqual(ChatLifecyclePrefs.sendAtReset, false, "the banner choice becomes the next default")
        let next = CommandemChat()
        next.handle(limitError())
        XCTAssertEqual(next.quotaHold?.sendAtReset, false, "a later hold honors the persisted choice")
        next.armSendAtReset(true)
        XCTAssertEqual(ChatLifecyclePrefs.sendAtReset, true)
    }

    @MainActor
    func testCreditsExhaustionIsAHoldToo() {
        let chat = CommandemChat()
        chat.handle(Data(#"{"event":"error","message":"Credit balance is too low"}"#.utf8))
        XCTAssertEqual(chat.quotaHold?.kind, .credits)
        XCTAssertNil(chat.quotaHold?.resetsAt)
    }

    // 2026-09-24: an autopilot run resumed at reset in a BRAND-NEW session,
    // discarding the interrupted turn's work; the desktop chat has the same
    // hazard, so a limit that cuts off a LIVE reply (no queued follow-up)
    // must resume that reply at release rather than stranding it at the
    // passive "limit has reset" banner.
    @MainActor
    func testMidTurnLimitWithNothingQueuedMarksTheHoldForResume() {
        let chat = CommandemChat()
        chat.busy = true  // a turn was actively running when the limit hit
        chat.handle(limitError())
        XCTAssertEqual(chat.quotaHold?.midTurn, true)
        XCTAssertEqual(chat.heldCount, 0)
    }

    @MainActor
    func testLimitWithoutALiveTurnDoesNotMarkMidTurn() {
        let chat = CommandemChat()
        chat.busy = false
        chat.handle(limitError())
        XCTAssertEqual(chat.quotaHold?.midTurn, false)
    }

    @MainActor
    func testReleaseOfAMidTurnHoldResumesWithAContinuationNotTheOriginalPrompt() {
        let chat = CommandemChat()
        chat.busy = true
        chat.handle(limitError())
        chat.setLastStartArgsForTesting()
        chat.releaseQuotaHold(dispatch: true)
        XCTAssertNil(chat.quotaHold)
        XCTAssertEqual(chat.messages.last?.role, "system")
        XCTAssertTrue(chat.messages.last?.text.contains("resuming the reply that was cut off") == true)
        // The continuation prompt, not the interrupted turn's original text --
        // the session already holds that turn's history.
        XCTAssertEqual(chat.pendingResend, CommandemChat.autoContinuePrompt)
    }

    @MainActor
    func testReleaseOfAMidTurnHoldWithNoStartArgsFallsBackToANotice() {
        let chat = CommandemChat()
        chat.busy = true
        chat.handle(limitError())
        // No prior start() call: there is nothing to resume with, so this
        // must not crash or silently strand the reply with no explanation.
        chat.releaseQuotaHold(dispatch: true)
        XCTAssertNil(chat.quotaHold)
        XCTAssertEqual(chat.notice, "The limit has reset. Reopen the chat to continue.")
        XCTAssertFalse(chat.messages.contains { $0.role == "system" })
    }

    @MainActor
    func testMidTurnHoldWithAQueuedFollowUpDispatchesTheFollowUpNotAContinuation() {
        let chat = CommandemChat()
        chat.busy = true
        chat.messages = [
            .init(role: "user", text: "first"),
            .init(role: "user", text: "typed while busy", queued: true),
        ]
        chat.handle(limitError())
        XCTAssertEqual(chat.quotaHold?.midTurn, true)
        XCTAssertEqual(chat.heldCount, 1, "the follow-up freezes like any other queued send")
        chat.setLastStartArgsForTesting()
        chat.releaseQuotaHold(dispatch: true)
        // A queued follow-up takes priority over the mid-turn continuation:
        // the user already told this session what to do next.
        XCTAssertFalse(chat.messages.contains { $0.role == "system" && $0.text.contains("resuming the reply") })
        XCTAssertNotEqual(chat.pendingResend, CommandemChat.autoContinuePrompt)
    }

    func testHeadlineReadsAsOneLine() {
        let now = Date(timeIntervalSince1970: 1_700_000_000)
        let hold = CommandemChat.QuotaHold(kind: .limit, reason: "x", resetsAt: now.addingTimeInterval(2 * 3600 + 13 * 60),
                                           hits: 3, startedAt: now, sendAtReset: false)
        let h = ChatQuotaHoldBanner.headline(hold: hold, heldCount: 2, currentAgent: "claude",
                                             window: "five_hour", now: now)
        XCTAssertTrue(h.hasPrefix("Claude · 5-hour limit · 2 held · resets "))
        XCTAssertTrue(h.contains("(in 2h 13m)"))
        XCTAssertTrue(h.hasSuffix("hit 3x"))
    }

    func testHeadlineDoesNotInventAWindowForGenericCodexLimit() {
        let now = Date(timeIntervalSince1970: 1_700_000_000)
        let hold = CommandemChat.QuotaHold(kind: .limit, reason: "usage limit", resetsAt: nil,
                                           hits: 1, startedAt: now, sendAtReset: false)
        let h = ChatQuotaHoldBanner.headline(hold: hold, heldCount: 0, currentAgent: "codex",
                                             window: nil, now: now)
        XCTAssertEqual(h, "Codex · usage limit")
        XCTAssertFalse(h.localizedCaseInsensitiveContains("session"))
        XCTAssertFalse(h.contains("5-hour"))
    }

    @MainActor
    func testAutoContinueWaitsOnceForKnownResetThenDisarmsOnSecondRefusal() throws {
        let logURL = FileManager.default.temporaryDirectory
            .appendingPathComponent("autocontinue-quota-\(UUID().uuidString).jsonl")
        AutoContinueOutcomeLog.pathOverride = logURL
        var scheduled: (() -> Void)?
        var resumed = 0
        CommandemChat.autoContinueQuotaScheduler = { _, action in scheduled = action }
        CommandemChat.autoContinueQuotaResumeProbe = { _ in resumed += 1 }
        defer {
            CommandemChat.autoContinueQuotaScheduler = nil
            CommandemChat.autoContinueQuotaResumeProbe = nil
            AutoContinueOutcomeLog.pathOverride = nil
            try? FileManager.default.removeItem(at: logURL)
        }

        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let chat = CommandemChat()
        chat.autoContinue = true
        let originalBudget = chat.autoContinueRemaining
        chat.rateLimit = .init(status: "rejected", type: "five_hour",
                               resetsAt: now.addingTimeInterval(60), overage: false)

        XCTAssertEqual(chat.handleAutoContinueQuotaReset(turnDidWork: false, now: now), .waiting)
        XCTAssertEqual(chat.autoContinueRemaining, originalBudget,
                       "waiting must not spend or erase the next continuation")
        XCTAssertNotNil(chat.autoContinueQuotaResetAt)
        XCTAssertNotNil(scheduled)

        scheduled?() // fake clock reaches resets_at
        XCTAssertEqual(resumed, 1, "the reset should re-enter the continuation gates exactly once")
        XCTAssertNil(chat.autoContinueQuotaResetAt)
        let firstLines = AutoContinueOutcomeLog.read()
        XCTAssertEqual(firstLines.map(\.halt_reason), ["quota", nil])
        XCTAssertEqual(firstLines.last?.resumed_after, "quota")

        chat.rateLimit = .init(status: "rejected", type: "five_hour",
                               resetsAt: now.addingTimeInterval(120), overage: false)
        XCTAssertEqual(chat.handleAutoContinueQuotaReset(turnDidWork: false, now: now), .stopped)
        XCTAssertEqual(chat.autoContinueRemaining, 0)
        XCTAssertEqual(resumed, 1, "a second consecutive refusal must not schedule another resume")
        XCTAssertTrue(chat.notice?.contains("second quota interruption") == true)
    }
}
