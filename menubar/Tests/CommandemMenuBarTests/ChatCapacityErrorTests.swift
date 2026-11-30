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
    @MainActor
    func testCodexCurlyApostropheUsageLimitIsAHoldNotATransientRetry() {
        // Real Codex wording 2026-11-30 (U+2019). It once fell through to the
        // transient-retry probe, which gave up, so no hold and no auto-resume.
        let raw = "Codex turn failed: You\u{2019}ve hit your usage limit. Visit https://chatgpt.com/settings/usage to purchase more credits or try again later."
        XCTAssertEqual(ChatCapacityError.kind(raw), .limit)
        XCTAssertFalse(ProbeTransient.isTransient(raw))
        XCTAssertEqual(ChatCapacityError.kind("You\u{2019}ve hit your session limit"), .limit)
        let chat = CommandemChat()
        chat.busy = true
        let event = try! JSONSerialization.data(withJSONObject: ["event": "error", "message": raw])
        chat.handle(event)
        XCTAssertEqual(chat.quotaHold?.kind, .limit)
    }
    @MainActor
    func testProjectChatCapRefusalIsAnErrorNotAQuotaHold() {
        // The exact refusal the 2026-10-05 field binary sent when two codex
        // chats held Commandem's per-project slots.
        let old = #"project chat session limit (2) reached for "Commandem"; active sessions: Codex:default chat (1h27m45s), Codex:reg-at-example-corp chat (1h1m17s) - finish or stop one, then retry"#
        let current = old.replacingOccurrences(of: "chat session limit", with: "chat limit")
        for raw in [old, current, #"global agent limit (8) reached; oldest is "X" (pid 1, 1s ago) - stop one or raise COMMANDEM_MAX_AGENTS"#] {
            XCTAssertNil(ChatCapacityError.kind(raw), raw)
            let chat = CommandemChat()
            chat.busy = true
            let event = try! JSONSerialization.data(withJSONObject: ["event": "error", "message": raw])
            chat.handle(event)
            XCTAssertFalse(chat.busy)
            XCTAssertNil(chat.quotaHold, raw)
            XCTAssertEqual(chat.lastError, raw)
        }
        // Claude's real session-limit wording still holds.
        XCTAssertEqual(ChatCapacityError.kind("You've hit your session limit · resets 1:30am"), .limit)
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

    // Owner report (2026-10-28 screenshot): a "Codex turn failed" banner
    // (Agent setup.../Reconnect buttons) stayed visible through several
    // LATER, visibly successful turns in the same session -- nothing ever
    // cleared `lastError` on a completed turn. Same real failure text as
    // testCodex451TransportFailureBecomesReadableRecoveryState, fed through
    // the real event pipeline this time to prove the end-to-end symptom,
    // not just the string formatter.
    @MainActor
    func testSuccessfulResultClearsAStaleTurnFailureError() {
        let chat = CommandemChat()
        let raw = "Codex turn failed: stream disconnected before completion: no_biscuit_no_service\n"
            + "worker quit: UnexpectedServerResponse(\"HTTP 451\")"
        chat.handle(Data(try! JSONSerialization.data(withJSONObject: ["event": "error", "message": raw])))
        XCTAssertNotNil(chat.lastError, "ERROR_ADMISSION: the turn-failure text must set lastError")
        XCTAssertNil(chat.quotaHold, "this failure text is not a quota/credit pattern")
        chat.handle(Data(#"{"event":"result","text":"A later turn completed fine."}"#.utf8))
        XCTAssertNil(chat.lastError,
                     "a later successful turn must clear the stale turn-failure banner")
    }

    // A quotaHold describes messages actually held for a known reset; an
    // unrelated later success must never silently drop that state.
    @MainActor
    func testSuccessfulResultDoesNotClearAnActiveQuotaHold() {
        let chat = CommandemChat()
        chat.handle(Data(#"{"event":"error","message":"You've hit your session limit · resets 1:30am"}"#.utf8))
        XCTAssertNotNil(chat.quotaHold, "ERROR_ADMISSION: the limit text must enter a hold")
        chat.handle(Data(#"{"event":"result","text":"An unrelated turn completed fine."}"#.utf8))
        XCTAssertNotNil(chat.quotaHold, "an active hold must only clear via its own explicit release")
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

    // Live-verified 2026-09-30: claude's exact wording for a context-window
    // overflow on resume. Distinct from kind(_:) -- there is no reset to wait
    // for, so it must NOT classify as .limit/.credits (that would enter a
    // quotaHold with a meaningless countdown).
    func testContextOverflowIsDistinctFromLimitOrCredits() {
        XCTAssertTrue(ChatCapacityError.isContextOverflow("Prompt is too long"))
        XCTAssertNil(ChatCapacityError.kind("Prompt is too long"))
        XCTAssertFalse(ChatCapacityError.isContextOverflow("You've hit your session limit · resets 1am"))
    }

    func testContextOverflowMessageNamesTheRetryAndOffersAnEscape() {
        let message = ChatCapacityError.message("Prompt is too long")
        XCTAssertTrue(message.hasPrefix("Prompt is too long"))
        XCTAssertTrue(message.contains("retried once"))
        XCTAssertTrue(message.contains("Start a new chat"))
    }
}


// ISOLATION: several tests here write ChatLifecyclePrefs.sendAtResetKey, a
// GLOBAL key with no injectable `defaults` parameter -- redirected through
// TestPrefsOverride into a per-test isolated suite rather than racing other
// `swift test` processes on the real, shared UserDefaults.standard domain.
final class ChatQuotaHoldTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-chat-quota-hold-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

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
        let saved = defaults.object(forKey: key)
        defer { if let saved { defaults.set(saved, forKey: key) } else { defaults.removeObject(forKey: key) } }
        defaults.removeObject(forKey: key)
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

    private func contextOverflowError() -> Data {
        Data(#"{"event":"error","message":"Prompt is too long"}"#.utf8)
    }

    // Live incident 2026-09-30 (see contextOverflowRetries' doc comment): a
    // context overflow must retry once (respawn + resend), never enter
    // quotaHold (there is no reset time for it to show).
    @MainActor
    func testContextOverflowRetriesOnceWithATrimmedRespawn() {
        let chat = CommandemChat()
        chat.messages = [.init(role: "user", text: "keep going", queued: false)]
        chat.setLastStartArgsForTesting()
        chat.busy = true  // This unit fixture models a rejected in-flight turn.
        chat.handle(contextOverflowError())
        XCTAssertNil(chat.quotaHold, "an overflow is not a quota hold")
        XCTAssertNil(chat.lastError, "the retry is the recovery; nothing to show as an error yet")
        XCTAssertEqual(chat.contextOverflowRetries, 1)
        XCTAssertEqual(chat.pendingResend, "keep going")
        XCTAssertTrue(chat.messages.contains {
            $0.role == "system" && $0.text.contains("Retrying once with the invisible resume context trimmed")
        })
    }

    // A mid-turn resume's failed attempt was the literal auto-continue
    // sentinel (a real "user" bubble per send()'s own label rule), not
    // anything the human typed -- the retry must carry that forward, not a
    // stale earlier prompt.
    @MainActor
    func testContextOverflowDuringAutoContinueRetriesTheContinuationPrompt() {
        let chat = CommandemChat()
        chat.messages = [.init(role: "user", text: CommandemChat.autoContinuePrompt, queued: false)]
        chat.setLastStartArgsForTesting()
        chat.busy = true  // This unit fixture models a rejected in-flight turn.
        chat.handle(contextOverflowError())
        XCTAssertEqual(chat.pendingResend, CommandemChat.autoContinuePrompt)
    }

    @MainActor
    func testContextOverflowGivesUpAfterTheRetryCapAndSurfacesAnError() {
        let chat = CommandemChat()
        chat.messages = [.init(role: "user", text: "keep going", queued: false)]
        chat.setLastStartArgsForTesting()
        chat.busy = true  // This unit fixture models a rejected in-flight turn.
        chat.handle(contextOverflowError())
        XCTAssertEqual(chat.contextOverflowRetries, CommandemChat.maxContextOverflowRetries)
        chat.busy = true  // The retry was rejected; the cap must prevent another respawn.
        chat.handle(contextOverflowError())
        XCTAssertEqual(chat.contextOverflowRetries, CommandemChat.maxContextOverflowRetries,
                       "must not retry past the cap")
        XCTAssertNotNil(chat.lastError, "past the cap this is a real, actionable error")
        XCTAssertTrue(chat.lastError?.contains("Start a new chat") == true)
    }

    @MainActor
    func testContextOverflowRetryBudgetResetsAfterASuccessfulTurn() {
        let chat = CommandemChat()
        chat.contextOverflowRetries = CommandemChat.maxContextOverflowRetries
        chat.handle(Data(#"{"event":"result","text":"done"}"#.utf8))
        XCTAssertEqual(chat.contextOverflowRetries, 0, "a completed turn earns a fresh retry budget")
    }

    // Owner report 2026-09-30: a 5-hour session limit should keep waiting
    // automatically (near reset), but a weekly limit hit early in its window
    // can be days away -- silently arming a multi-day wait is a worse
    // surprise than the wall it replaces.
    @MainActor
    func testFarResetDefaultsToQueueForMeAndNotifiesInstead() {
        let key = ChatLifecyclePrefs.sendAtResetKey
        let saved = defaults.object(forKey: key)
        defer { if let saved { defaults.set(saved, forKey: key) } else { defaults.removeObject(forKey: key) } }
        defaults.set(true, forKey: key)  // the standing default: wait

        let chat = CommandemChat()
        chat.rateLimit = .init(status: "rejected", type: "seven_day",
                               resetsAt: Date().addingTimeInterval(4 * 86_400), overage: false)
        chat.handle(limitError())
        XCTAssertEqual(chat.quotaHold?.sendAtReset, false,
                       "a reset days away must not silently arm a multi-day wait")
        XCTAssertTrue(chat.notice?.contains("won't wait automatically") == true)
        // The standing preference itself is untouched -- only this episode's
        // default changed.
        XCTAssertTrue(ChatLifecyclePrefs.sendAtReset)
    }

    @MainActor
    func testNearWeeklyResetStillWaitsByDefault() {
        let key = ChatLifecyclePrefs.sendAtResetKey
        let saved = defaults.object(forKey: key)
        defer { if let saved { defaults.set(saved, forKey: key) } else { defaults.removeObject(forKey: key) } }
        defaults.set(true, forKey: key)

        let chat = CommandemChat()
        chat.rateLimit = .init(status: "rejected", type: "seven_day",
                               resetsAt: Date().addingTimeInterval(3 * 3600), overage: false)
        chat.handle(limitError())
        XCTAssertEqual(chat.quotaHold?.sendAtReset, true, "close enough to wait automatically")
        XCTAssertNil(chat.notice)
    }
}
