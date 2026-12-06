import XCTest
@testable import CommandemMenuBar

/// Probes (Mission 1142): the vocabulary, the settings, the policy and every kind on a chat.
@MainActor
final class ProbesTests: XCTestCase {
    private var old: UserDefaults?
    override func setUp() {
        old = TestPrefsOverride.active
        TestPrefsOverride.active = ScratchDefaults(suiteName: "probes-" + UUID().uuidString)!
        RelaunchResumePrefs.undoSecondsForTesting = 0
    }
    override func tearDown() { TestPrefsOverride.active = old; RelaunchResumePrefs.undoSecondsForTesting = nil }

    private var defaults: UserDefaults { TestPrefsOverride.defaults }

    private func chat() -> CommandemChat {
        let c = CommandemChat()
        c.registryProject = "proj"; c.registryPreferenceKey = "proj"
        return c
    }
    /// A chat where the agent spoke last mid-task, so an idle nudge is allowed.
    private func midTaskChat() -> (CommandemChat, sends: () -> [(String, ChatAutomaticReason)]) {
        let c = chat()
        var sent: [(String, ChatAutomaticReason)] = []
        c.probeSendForTesting = { sent.append(($0, $1)) }
        c.messages = [CommandemChat.ChatMessage(role: "user", text: "migrate the config loader"),
                      CommandemChat.ChatMessage(role: "assistant", text: "Migrated the first two files; the loader tests are next.")]
        return (c, { sent })
    }

    // MARK: Vocabulary (asserted against contract/vocab.json, as the Go test does)

    func testVocabularyMatchesTheContract() throws {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("contract/vocab.json")
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        XCTAssertEqual(Set(ProbeKind.allCases.map(\.rawValue)), Set(json["probe_kinds"] as? [String] ?? []))
        let noun = try XCTUnwrap(json["probe_noun"] as? [String: String])
        XCTAssertEqual(ProbeVocab.feature, noun["feature"])
        XCTAssertEqual(ProbeVocab.singular, noun["singular"])
        XCTAssertEqual(ProbeVocab.plural, noun["plural"])
        XCTAssertEqual(ProbeVocab.count(1), "1 probe")
        XCTAssertEqual(ProbeVocab.count(0), "0 probes")
        XCTAssertEqual(ProbeVocab.count(3), "3 probes")
    }

    // MARK: Settings

    func testProbesAreOnByDefaultAndEachKindToggles() {
        for kind in ProbeKind.allCases { XCTAssertTrue(ProbePrefs.enabled(kind, chatKey: nil, defaults), kind.rawValue) }
        defaults.set(false, forKey: ProbePrefs.kindKey(.idleNudge))
        XCTAssertFalse(ProbePrefs.enabled(.idleNudge, chatKey: nil, defaults))
        XCTAssertTrue(ProbePrefs.enabled(.transientRetry, chatKey: nil, defaults))
        defaults.set(false, forKey: ProbePrefs.enabledKey)
        XCTAssertFalse(ProbePrefs.enabled(.transientRetry, chatKey: nil, defaults))
    }

    func testAChatOverrideWinsEitherWayAndIsRemembered() {
        defaults.set(false, forKey: ProbePrefs.enabledKey)
        ProbePrefs.setChatOverride(.on, for: "k", defaults)
        XCTAssertTrue(ProbePrefs.enabled(.idleNudge, chatKey: "k", defaults))
        XCTAssertFalse(ProbePrefs.enabled(.idleNudge, chatKey: "other", defaults))
        defaults.set(true, forKey: ProbePrefs.enabledKey)
        ProbePrefs.setChatOverride(.off, for: "k", defaults)
        XCTAssertFalse(ProbePrefs.enabled(.idleNudge, chatKey: "k", defaults))
        ProbePrefs.setChatOverride(nil, for: "k", defaults)
        XCTAssertTrue(ProbePrefs.enabled(.idleNudge, chatKey: "k", defaults))
    }

    func testRestartContinueKeepsItsOriginalPreferenceKey() {
        XCTAssertEqual(ProbePrefs.kindKey(.restartContinue), RelaunchResumePrefs.key)
    }

    // MARK: Policy (every kind passes the same safeguards)

    func testPolicySafeguardsApplyToEveryKind() {
        for kind in ProbeKind.allCases {
            func decide(_ edit: (inout ProbeFacts) -> Void) -> ProbeDecision {
                var f = ProbeFacts(); edit(&f); return ProbePolicy.decide(kind, f)
            }
            XCTAssertEqual(decide { _ in }, .fire, kind.rawValue)
            XCTAssertEqual(decide { $0.turnFinished = true }, .skip(.turnFinished))
            XCTAssertEqual(decide { $0.approvalPending = true }, .skip(.approvalPending))
            XCTAssertEqual(decide { $0.ownerStopped = true }, .skip(.ownerStopped))
            XCTAssertEqual(decide { $0.probesInLastHour = 6; $0.maxPerHour = 6 }, .skip(.capReached))
            XCTAssertEqual(decide { $0.enabled = false }, .skip(.disabled))
            XCTAssertEqual(decide { $0.busy = true }, .skip(.busy))
            XCTAssertEqual(decide { $0.ownerSentSince = true }, .skip(.ownerSent))
        }
        var f = ProbeFacts(); f.attempt = 4
        XCTAssertEqual(ProbePolicy.decide(.transientRetry, f), .skip(.retriesExhausted))
    }

    func testTheLedgerCapsProbesPerHour() {
        var ledger = ProbeLedger()
        let t0 = Date(timeIntervalSince1970: 1_000_000)
        for i in 0..<6 { ledger.recordSent(now: t0.addingTimeInterval(Double(i))) }
        XCTAssertEqual(ledger.inLastHour(now: t0.addingTimeInterval(60)), 6)
        XCTAssertEqual(ledger.inLastHour(now: t0.addingTimeInterval(3700)), 0, "the cap is per hour")
    }

    // MARK: Transient-error classifier

    func testTransientClassifierIsNarrow() {
        for raw in ["API Error: 529 Overloaded", "503 Service Unavailable", "network connection lost",
                    "request timed out", "ECONNRESET", "api_error: internal server error"] {
            XCTAssertTrue(ProbeTransient.isTransient(raw), raw)
        }
        for raw in ["401 Unauthorized", "You've hit your session limit", "Prompt is too long", "usage policy violation",
                    "invalid api key", "something else broke"] {
            XCTAssertFalse(ProbeTransient.isTransient(raw), raw)
        }
    }

    // MARK: Idle nudge (the existing auto-continue loop, presented as a probe; it owns the scheduling)

    func testIdleNudgeUsesTheExistingAutoContinueSettings() {
        XCTAssertEqual(ProbePrefs.kindKey(.idleNudge), ChatAutoContinuePrefs.defaultOnKey)
        XCTAssertTrue(ProbePrefs.kindEnabled(.idleNudge, defaults), "auto-continue is armed by default")
        ChatAutoContinuePrefs.setDefaultOn(false)
        XCTAssertFalse(ProbePrefs.kindEnabled(.idleNudge, defaults), "one setting, two names")
    }

    func testTheLoopAsksProbesBeforeSendingAndTheNoteShowsOneLineWithUndo() {
        let c = chat()
        XCTAssertTrue(c.probeAllowsIdleNudge())
        c.probeNoteIdleSent()
        XCTAssertEqual(c.probeNotice?.kind, .idleNudge)
        XCTAssertEqual(c.probeNotice?.state, .sent)
        XCTAssertTrue(c.probeNotice?.canUndo ?? false)
        let line = c.probeNotice!.line(now: Date())
        XCTAssertTrue(line.hasPrefix("Probe:"), line)
        XCTAssertFalse(line.contains("\u{2014}"), "no em-dashes")
        XCTAssertEqual(c.probeLedger.inLastHour(now: Date()), 1)
    }

    func testIdleNudgeRespectsOwnerStopApprovalChatOverrideAndMasterSwitch() {
        var c = chat()
        c.interrupt() // the owner's Stop leaves its durable mark
        XCTAssertFalse(c.probeAllowsIdleNudge())

        c = chat()
        c.pendingConfirm = .init(id: "c1", tool: "Bash", preview: "ls")
        XCTAssertFalse(c.probeAllowsIdleNudge())

        c = chat()
        c.setProbeOverride(.off)
        XCTAssertFalse(c.probeAllowsIdleNudge(), "a chat override turns the loop's nudge off")

        c = chat()
        defaults.set(false, forKey: ProbePrefs.enabledKey)
        XCTAssertFalse(c.probeAllowsIdleNudge())
        ChatAutoContinuePrefs.setDefaultOn(false)
        defaults.set(true, forKey: ProbePrefs.enabledKey)
        let last = chat()
        ProbePrefs.setChatOverride(nil, for: last.probeChatKey!, defaults) // the earlier override is remembered per chat
        ChatTurnGuardPrefs.clear(for: last.probeChatKey!) // so are the Stop and approval marks
        XCTAssertTrue(last.probeAllowsIdleNudge(), "an armed chat nudges even when the new-chat default is off; facts: \(last.probeFacts(.idleNudge))")
    }

    func testHourlyCapStopsALoopingChat() {
        let c = chat()
        defaults.set(2, forKey: ProbePrefs.maxPerHourKey)
        var allowed = 0
        for _ in 0..<4 {
            if c.probeAllowsIdleNudge() { allowed += 1; c.probeNoteIdleSent() }
        }
        XCTAssertEqual(allowed, 2, "the cap holds however often the loop asks")
    }

    func testOwnerSendDuringARetryWindowCancelsTheProbe() {
        let c = chat()
        var sent = 0
        c.probeSendForTesting = { _, _ in sent += 1 }
        c.probeOnTurnError("503 Service Unavailable")
        let id = c.probeNotice!.id
        c.probeOwnerSent()
        c.firePendingProbe(id: id)
        XCTAssertEqual(sent, 0)
    }

    func testProbeCaptionsCarryTheBrandAndVoiceOverStaysDescriptive() {
        XCTAssertEqual(ChatAutomaticReason.idleContinue.caption, "Probe \u{00B7} idle")
        XCTAssertEqual(ChatAutomaticReason.providerRetry.caption, "Probe \u{00B7} retry")
        XCTAssertEqual(ChatAutomaticReason.quotaResume.caption, "Probe \u{00B7} limit reset")
        XCTAssertEqual(ChatAutomaticReason.reconnect.caption, "Probe \u{00B7} restart")
        XCTAssertEqual(ChatAutomaticReason.idleContinue.accessibilityCaption, "Automatic message from a probe: idle continuation")
        XCTAssertEqual(ChatAutomaticReason.operatorNote.caption, "Automatic \u{00B7} operator note", "non-probe reasons keep their label")
        XCTAssertEqual(ChatAutomaticReason.operatorNote.accessibilityCaption, "Automatic \u{00B7} operator note")
    }

    func testTheIdleWindowSeamOnlyAppliesWhenSet() {
        XCTAssertEqual(SessionStateSwift.idleWindow(autoContinueDelaySec: 180), SessionStateSwift.minStallWindowSec / 2)
        defaults.set(6.0, forKey: SessionStateSwift.idleWindowTestKey)
        XCTAssertEqual(SessionStateSwift.idleWindow(autoContinueDelaySec: 180), 6)
    }

    // MARK: Transient-error retry (new kind)

    func testTransientErrorRetriesWithBackoffThenGivesUpAndTellsTheOwner() {
        let c = chat()
        var sent: [String] = []
        c.probeSendForTesting = { text, _ in sent.append(text) }
        c.messages = [CommandemChat.ChatMessage(role: "user", text: "build it")]
        for attempt in 1...3 {
            c.probeOnTurnError("API Error: 529 Overloaded")
            XCTAssertEqual(c.probeNotice?.kind, .transientRetry)
            XCTAssertEqual(c.probeNotice?.attempt, attempt)
            guard case .pending(let deadline)? = c.probeNotice?.state else { return XCTFail("pending, attempt \(attempt)") }
            XCTAssertEqual(deadline.timeIntervalSinceNow, ProbeBackoff.delay(attempt: attempt), accuracy: 2, "backoff grows")
            c.firePendingProbe(id: c.probeNotice!.id)
        }
        XCTAssertEqual(sent.count, 3)
        c.probeOnTurnError("API Error: 529 Overloaded")
        XCTAssertEqual(c.probeNotice?.state, .gaveUp, "a fourth failure gives up")
        XCTAssertEqual(sent.count, 3, "max 3 retries")
        XCTAssertTrue(c.probeNotice!.line(now: Date()).contains("needs you"))
    }

    func testTransientRetryIsNotAttemptedForOtherErrorsOrAfterACompletedTurn() {
        let c = chat()
        var sent = 0
        c.probeSendForTesting = { _, _ in sent += 1 }
        c.probeOnTurnError("401 Unauthorized")
        XCTAssertNil(c.probeNotice)
        c.probeOnTurnError("503 Service Unavailable")
        let id = c.probeNotice!.id
        c.probeOnTurnCompleted() // the turn finished some other way before the window ended
        c.firePendingProbe(id: id)
        XCTAssertEqual(sent, 0, "never resend a finished turn")
    }

    func testTransientRetryNeverPassesAnApprovalOrAnOwnerStop() {
        var c = chat(); var sent = 0
        c.probeSendForTesting = { _, _ in sent += 1 }
        c.pendingConfirm = .init(id: "c1", tool: "Bash", preview: "ls")
        c.probeOnTurnError("503 Service Unavailable")
        XCTAssertNil(c.probeNotice)
        c = chat(); c.probeSendForTesting = { _, _ in sent += 1 }
        c.interrupt()
        c.probeOnTurnError("503 Service Unavailable")
        XCTAssertNil(c.probeNotice)
        XCTAssertEqual(sent, 0)
    }

    func testGivingUpIsTheOnlyPathThatRaisesNeedsYou() {
        let c = chat()
        var posted: [String] = []
        NotificationManager.postInterceptor = { posted.append($0.body) }
        defer { NotificationManager.postInterceptor = nil }
        c.probeSendForTesting = { _, _ in }
        c.probeOnTurnError("503 Service Unavailable")
        c.firePendingProbe(id: c.probeNotice!.id)
        XCTAssertTrue(posted.isEmpty, "a retry in progress is not an alert")
        for _ in 0..<3 { c.probeOnTurnError("503 Service Unavailable"); if let id = c.probeNotice?.id { c.firePendingProbe(id: id) } }
        XCTAssertEqual(posted.count, 1)
    }

    // MARK: Limit reset and stuck turn (existing kinds under the same rules)

    func testLimitResetContinueIsGatedByItsSetting() {
        let c = chat()
        XCTAssertTrue(c.probeAllowsLimitResetContinue())
        XCTAssertEqual(c.probeNotice?.kind, .limitReset)
        defaults.set(false, forKey: ProbePrefs.kindKey(.limitReset))
        XCTAssertFalse(chat().probeAllowsLimitResetContinue())
    }

    func testStuckTurnRecoveryIsGatedByItsSetting() async throws {
        defaults.set(false, forKey: ProbePrefs.kindKey(.stuckTurn))
        let c = chat()
        XCTAssertFalse(c.probeEnabled(.stuckTurn))
        defaults.set(true, forKey: ProbePrefs.kindKey(.stuckTurn))
        c.setSessionIDForTesting("s")
        c.busy = true
        let observation = try XCTUnwrap(c.stuckTurnObservation())
        XCTAssertTrue(c.applyStuckTurnVerdict(.ended(texts: ["Done."], endedAt: Date()), observation: observation, trigger: "silence"))
        XCTAssertEqual(c.probeNotice?.kind, .stuckTurn)
        XCTAssertFalse(c.probeNotice!.canUndo, "a recovery sends nothing, so there is nothing to undo")
    }

    func testRestartContinueFollowsTheChatOverride() {
        let c = chat()
        XCTAssertTrue(c.relaunchResumeFacts(interrupted: true, enabled: true).enabled)
        c.setProbeOverride(.off)
        XCTAssertEqual(RelaunchResumePolicy.decide(c.relaunchResumeFacts(interrupted: true, enabled: true)), .offerContinue)
    }
}
