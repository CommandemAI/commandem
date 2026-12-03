import Darwin
import XCTest
@testable import CommandemMenuBar

// Tests for CommandemChat's state machine: ChatEvent decoding +
// handle() / flushHistory / attachToolResult. The chat is the
// most user-facing surface; its event-routing logic determines
// whether messages show up at all.
@MainActor
final class CommandemChatTests: XCTestCase {
    func testFullPaneControlKeyPreservesTheVisiblePaneFormat() {
        XCTAssertEqual(CommandemChat.paneControlKey(project: "Harbor", resume: nil,
            mode: "default", agent: "codex", autonomy: "guarded", allowElevated: true,
            allowOverride: false, workbench: false, account: "work", privacyMode: .standard,
            namespace: "Harbor\u{1}tab:1", checkScopeID: "owned-scope", reloadNonce: 2),
            "Harbor||default|codex||e|main|account:work|privacy:standard|pane:Harbor\u{1}tab:1|check:owned-scope|r2")
    }

    func testCompletedAssistantTextUsesOnlyTheCurrentLiveTurn() {
        var old = CommandemChat.ChatMessage(role: "assistant", text: "restored answer")
        old.historical = true
        var oldUser = CommandemChat.ChatMessage(role: "user", text: "restored question")
        oldUser.historical = true
        let currentUser = CommandemChat.ChatMessage(role: "user", text: "new question")
        let tool = CommandemChat.ChatMessage(role: "tool", text: "")
        let answer = CommandemChat.ChatMessage(role: "assistant", text: "  new answer  ")

        XCTAssertEqual(CommandemChat.completedAssistantText(
            in: [oldUser, old, currentUser, tool, answer]), "new answer")
        XCTAssertNil(CommandemChat.completedAssistantText(in: [oldUser, old]))
        XCTAssertNil(CommandemChat.completedAssistantText(in: [currentUser, tool]))
    }

    // Convenience: pipe lines arrive as Data through handle(); tests
    // are nicer with multiline string literals.
    fileprivate func handleJSONHelper(_ chat: CommandemChat, _ line: String) {
        if let data = line.data(using: .utf8) { chat.handle(data) }
    }

    func testDecodeHelloEvent() throws {
        let json = """
        {"event":"hello","ts":"2026-05-21T00:00:00Z",
         "schema_version":4,"mode":"default","project":"P"}
        """.data(using: .utf8)!
        let e = try JSONDecoder().decode(ChatEvent.self, from: json)
        XCTAssertEqual(e.event, "hello")
        XCTAssertEqual(e.schemaVersion, 4)
        XCTAssertEqual(e.mode, "default")
        XCTAssertEqual(e.project, "P")
    }

    func testDecodeRateLimitEvent() throws {
        // The wire shape per ratelimit.jsonl. Required for the chat
        // headroom banner to fire correctly.
        let json = """
        {"event":"ratelimit","ts":"2026-05-21T00:00:00Z",
         "rate_status":"allowed","rate_type":"five_hour",
         "resets_at":"2026-05-21T05:00:00Z","overage":false}
        """.data(using: .utf8)!
        let e = try JSONDecoder().decode(ChatEvent.self, from: json)
        XCTAssertEqual(e.event, "ratelimit")
        XCTAssertEqual(e.rateStatus, "allowed")
        XCTAssertEqual(e.rateType, "five_hour")
        XCTAssertEqual(e.overage, false)
    }

    func testElevatedConfirmDecodesAndDrivesPendingConfirm() throws {
        // The Go proxy labels a normally-denied (liftable) tool it routes to
        // the gate under elevated approval. The window must carry that label
        // through to the card so it can show the heightened "normally blocked"
        // prompt instead of a plain one.
        let c = CommandemChat()
        handleJSONHelper(c, """
        {"event":"confirm","ts":"2026-07-05T00:00:00Z","confirm_id":"t1",
         "tool":"Bash","tool_input":"git push origin main",
         "elevated":true,"elevated_note":"git push"}
        """)
        let pc = try XCTUnwrap(c.pendingConfirm)
        XCTAssertTrue(pc.elevated)
        XCTAssertEqual(pc.elevatedNote, "git push")
        XCTAssertNil(pc.approvalSource)
        XCTAssertNil(pc.approvalReason)
        XCTAssertEqual(pc.tool, "Bash")

        // An ordinary (non-elevated) confirm keeps the plain styling.
        let c2 = CommandemChat()
        handleJSONHelper(c2, """
        {"event":"confirm","ts":"2026-07-05T00:00:00Z","confirm_id":"t2",
         "tool":"Bash","tool_input":"ls -la"}
        """)
        let pc2 = try XCTUnwrap(c2.pendingConfirm)
        XCTAssertFalse(pc2.elevated)
        XCTAssertEqual(pc2.elevatedNote, "")
    }

    func testLiveConfirmCarriesApprovalProvenanceAndReason() throws {
        let chat = CommandemChat()
        handleJSONHelper(chat, """
        {"event":"confirm","confirm_id":"approval-1","tool":"Bash",
         "tool_input":"private fixture preview","approval_source":"cross_worktree",
         "approval_reason":"This request targets another workbench."}
        """)
        let confirm = try XCTUnwrap(chat.pendingConfirm)
        XCTAssertEqual(confirm.approvalSource, "cross_worktree")
        XCTAssertEqual(confirm.approvalReason, "This request targets another workbench.")
    }

    func testRateLimitSeverity() throws {
        // The banner-state classifier. The regression this guards: claude
        // emits "allowed_warning" (nearing the window limit but with
        // headroom left) which was being shown as the red "rate limited"
        // — marking projects limited before they actually were. Only
        // "rejected" is a hard limit.
        func rl(_ status: String, overage: Bool = false) -> CommandemChat.RateLimit {
            CommandemChat.RateLimit(status: status, type: "five_hour",
                                  resetsAt: nil, overage: overage)
        }
        // Plain allowed, no overage -> nothing shown.
        XCTAssertEqual(rl("allowed").severity, .silent)
        // Approaching the limit is NOT a hard limit.
        XCTAssertEqual(rl("allowed_warning").severity, .warning)
        // Only an actual rejection is "rate limited".
        XCTAssertEqual(rl("rejected").severity, .blocked)
        // Case-insensitive (the view lowercases too).
        XCTAssertEqual(rl("REJECTED").severity, .blocked)
        // Allowed but drawing on the overage allowance -> overage line.
        XCTAssertEqual(rl("allowed", overage: true).severity, .overage)
        // A rejection while on overage is still a hard limit, not overage.
        XCTAssertEqual(rl("rejected", overage: true).severity, .blocked)
        // An unforeseen intermediate status degrades to the soft warning,
        // never a false hard limit.
        XCTAssertEqual(rl("queued").severity, .warning)
    }

    func testDecodeMessageWithHistorical() throws {
        // historical=true is the load-bearing flag the resume
        // pipeline uses to buffer instead of paint.
        let json = """
        {"event":"message","ts":"2026-05-21T00:00:00Z",
         "role":"assistant","text":"Hello","historical":true}
        """.data(using: .utf8)!
        let e = try JSONDecoder().decode(ChatEvent.self, from: json)
        XCTAssertEqual(e.role, "assistant")
        XCTAssertEqual(e.historical, true)
    }

    func testHandleHelloSetsConnected() {
        let c = CommandemChat()
        XCTAssertFalse(c.connected)
        handleJSONHelper(c, """
        {"event":"hello","ts":"2026-05-21T00:00:00Z","schema_version":4}
        """)
        XCTAssertTrue(c.connected,
                      "hello must flip connected so the UI exits its disconnected state")
    }

    func testHelloSurfacesOnlyObservedCacheContinuityResetAndClearsStaleState() throws {
        let c = CommandemChat()
        handleJSONHelper(c, """
        {"event":"hello","ts":"2026-09-25T20:00:00Z","schema_version":4,
         "continuity_reason":"profile_switch"}
        """)
        let reset = try XCTUnwrap(c.cacheContinuity)
        XCTAssertEqual(reset.reason, "profile_switch")
        XCTAssertEqual(reset.shortLabel, "cache reset · Profile")
        XCTAssertTrue(reset.explanation.contains("did not observe"),
                      "copy must not upgrade a detected boundary into a cache-miss claim")

        handleJSONHelper(c, #"{"event":"hello","ts":"2026-09-25T20:01:00Z","schema_version":4}"#)
        XCTAssertNil(c.cacheContinuity,
                     "a later spawn with no explicit reason must not retain a stale reset badge")
    }

    func testCompactionMessageUpdatesCacheContinuityWithoutBreakingTheMessage() throws {
        let c = CommandemChat()
        handleJSONHelper(c, """
        {"event":"message","ts":"2026-09-25T20:02:00Z","role":"system",
         "text":"Conversation compacted.","continuity_reason":"compaction"}
        """)
        XCTAssertEqual(try XCTUnwrap(c.cacheContinuity).shortLabel, "cache reset · compacted")
        XCTAssertEqual(c.messages.last?.text, "Conversation compacted.")
    }

    func testFutureContinuityReasonDegradesToHonestGenericCopy() throws {
        let c = CommandemChat()
        handleJSONHelper(c, #"{"event":"hello","continuity_reason":"provider_epoch_change"}"#)
        let reset = try XCTUnwrap(c.cacheContinuity)
        XCTAssertEqual(reset.shortLabel, "cache continuity unknown")
        XCTAssertTrue(reset.explanation.contains("newer cache-prefix reset reason"))
    }

    func testHandleSessionUpdatesSessionID() {
        let c = CommandemChat()
        handleJSONHelper(c, """
        {"event":"session","ts":"2026-05-21T00:00:00Z",
         "session_id":"984e7201-0cdc-4b87-abec-51366108a006"}
        """)
        XCTAssertEqual(c.sessionID, "984e7201-0cdc-4b87-abec-51366108a006")
    }

    func testHistoricalMessageDoesNotAppendUntilFlush() {
        // A historical message buffers; it should NOT enter
        // chat.messages until ready (or first live content) flushes.
        let c = CommandemChat()
        handleJSONHelper(c, """
        {"event":"message","ts":"2026-05-21T00:00:00Z",
         "role":"assistant","text":"old turn","historical":true}
        """)
        XCTAssertEqual(c.messages.count, 0,
                       "historical messages must buffer, not paint")
    }

    func testReadyFlushesBufferedHistory() {
        let c = CommandemChat()
        for i in 0..<5 {
            handleJSONHelper(c, """
            {"event":"message","ts":"2026-05-21T00:00:00Z",
             "role":"assistant","text":"msg \(i)","historical":true}
            """)
        }
        XCTAssertEqual(c.messages.count, 0)
        handleJSONHelper(c, """
        {"event":"ready","ts":"2026-05-21T00:00:00Z"}
        """)
        XCTAssertEqual(c.messages.count, 5,
                       "ready must flush the historical buffer in one batch")
        XCTAssertFalse(c.loading,
                       "ready clears the initial loading overlay")
    }

    func testLiveMessageAppendsImmediately() {
        let c = CommandemChat()
        handleJSONHelper(c, """
        {"event":"message","ts":"2026-05-21T00:00:00Z",
         "role":"user","text":"hi"}
        """)
        XCTAssertEqual(c.messages.count, 1,
                       "non-historical messages must paint immediately")
        XCTAssertEqual(c.messages[0].role, "user")
        XCTAssertEqual(c.messages[0].text, "hi")
    }

    func testResultEventClearsStreamingAndBusy() {
        let c = CommandemChat()
        handleJSONHelper(c, """
        {"event":"hello","ts":"2026-05-21T00:00:00Z","schema_version":4}
        """)
        // result terminates the turn; busy must drop.
        handleJSONHelper(c, """
        {"event":"result","ts":"2026-05-21T00:00:00Z","cost_usd":0.123}
        """)
        XCTAssertFalse(c.busy)
        XCTAssertEqual(c.streaming, "")
        XCTAssertEqual(c.costUSD, 0.123, accuracy: 0.0001)
    }

    func testResultPublishesOneTerminalResponseForSpeech() {
        let c = CommandemChat()
        c.autoContinue = false
        handleJSONHelper(c, #"{"event":"message","role":"user","text":"question"}"#)
        handleJSONHelper(c, #"{"event":"message","role":"assistant","text":"answer"}"#)
        XCTAssertEqual(c.completedResponseSerial, 0,
                       "a streamed/final message is not terminal until result")

        handleJSONHelper(c, #"{"event":"result"}"#)
        XCTAssertEqual(c.completedResponseSerial, 1)
        XCTAssertEqual(c.completedResponseText, "answer")

        handleJSONHelper(c, #"{"event":"result"}"#)
        XCTAssertEqual(c.completedResponseSerial, 1,
                       "a result with no new user turn must not replay old speech")
    }

    // MARK: - cleanChatText

    func testCleanChatTextStripsTaskNotification() {
        let input = """
        Some text before.
        <task-notification>
        <task-id>bjzq3t1jy</task-id>
        <tool-use-id>toolu_01Ju2VeyX4JjBye9HeUPssLM</tool-use-id>
        <output-file>/tmp/tasks/bjzq3t1jy.output</output-file>
        <status>completed</status>
        <summary>Background command completed</summary>
        </task-notification>
        Some text after.
        """
        let cleaned = CommandemChat.cleanChatText(input)
        XCTAssertFalse(cleaned.contains("task-notification"))
        XCTAssertFalse(cleaned.contains("bjzq3t1jy"))
        XCTAssertTrue(cleaned.contains("Some text before."))
        XCTAssertTrue(cleaned.contains("Some text after."))
    }

    func testCleanChatTextStripsSystemReminder() {
        let input = "Hello.\n<system-reminder>You must do X.</system-reminder>\nWorld."
        let cleaned = CommandemChat.cleanChatText(input)
        XCTAssertFalse(cleaned.contains("system-reminder"))
        XCTAssertFalse(cleaned.contains("You must do X"))
        XCTAssertTrue(cleaned.contains("Hello."))
        XCTAssertTrue(cleaned.contains("World."))
    }

    func testCleanChatTextPreservesNormalMarkdown() {
        let input = "# Title\n\n```swift\nlet x = 1\n```\n\nSome **bold** text."
        let cleaned = CommandemChat.cleanChatText(input)
        XCTAssertEqual(cleaned, input)
    }

    func testCleanChatTextCollapsesExtraBlankLines() {
        let input = "Before.\n\n\n\n\nAfter."
        let cleaned = CommandemChat.cleanChatText(input)
        XCTAssertFalse(cleaned.contains("\n\n\n"))
    }

    func testCleanChatTextStripsIDEDiagnostics() {
        let input = "Code looks good.\n<ide_diagnostics>error at line 5</ide_diagnostics>"
        let cleaned = CommandemChat.cleanChatText(input)
        XCTAssertFalse(cleaned.contains("ide_diagnostics"))
        XCTAssertTrue(cleaned.contains("Code looks good."))
    }

    func testCleanChatTextStripsIDEOpenedFile() {
        let input = "<ide_opened_file>The user opened foo.go in the IDE.</ide_opened_file>why did it crash?"
        let cleaned = CommandemChat.cleanChatText(input)
        XCTAssertFalse(cleaned.contains("ide_opened_file"))
        XCTAssertFalse(cleaned.contains("opened foo.go"))
        XCTAssertTrue(cleaned.contains("why did it crash?"))
    }

    // C4: an unknown proxy event must neither render a message nor set
    // lastError -- the forward-compat `default: break` contract, so a new
    // Go-side ChatEvent can ship without breaking an older shell.
    func testUnknownEventIsForwardCompatNoOp() {
        let c = CommandemChat()
        c.lastError = nil
        handleJSONHelper(c, #"{"event":"some_future_event","ts":"2026-05-21T00:00:00Z"}"#)
        XCTAssertEqual(c.messages.count, 0, "unknown event must not render a message")
        XCTAssertNil(c.lastError, "unknown event must not set lastError")
        XCTAssertFalse(c.busy, "unknown event must not change busy state")
    }

    // MARK: - Phase 29: accepted_mid_turn (chat steering)

    func testDecodeAcceptedMidTurnEvent() throws {
        // Mirrors the queued ack's identifying field (pending), plus the
        // additive event name. Decode must not throw on the new shape.
        let json = """
        {"event":"accepted_mid_turn","ts":"2026-05-21T00:00:00Z","pending":1}
        """.data(using: .utf8)!
        let e = try JSONDecoder().decode(ChatEvent.self, from: json)
        XCTAssertEqual(e.event, "accepted_mid_turn")
        XCTAssertEqual(e.pending, 1)
    }

    func testAcceptedMidTurnConvertsQueuedToSteering() {
        // A send-while-busy message shows as queued optimistically; when the
        // NEW proxy reports it was delivered INTO the running turn, the bubble
        // flips to the "delivered mid-turn" (steering) state.
        let c = CommandemChat()
        handleJSONHelper(c, #"{"event":"hello","ts":"2026-05-21T00:00:00Z","schema_version":4}"#)
        handleJSONHelper(c, #"{"event":"message","ts":"2026-05-21T00:00:00Z","role":"user","text":"first"}"#)
        c.messages.append(CommandemChat.ChatMessage(role: "user", text: "steer me", queued: true))
        handleJSONHelper(c, #"{"event":"accepted_mid_turn","ts":"2026-05-21T00:00:00Z","pending":1}"#)
        let held = c.messages.last!
        XCTAssertFalse(held.queued, "an accepted mid-turn message is no longer queued")
        XCTAssertTrue(held.steering, "it flips to the delivered-mid-turn steering state")
    }

    func testAcceptedMidTurnMissingIsGracefulQueuedFallback() {
        // Old proxy: no accepted_mid_turn ever arrives. The queued rendering
        // must remain (the contract's graceful fallback).
        let c = CommandemChat()
        c.messages.append(CommandemChat.ChatMessage(role: "user", text: "held", queued: true))
        handleJSONHelper(c, #"{"event":"delta","ts":"2026-05-21T00:00:00Z","text":"tok"}"#)
        XCTAssertTrue(c.messages.last!.queued, "without accepted_mid_turn the bubble stays queued")
        XCTAssertFalse(c.messages.last!.steering)
    }

    func testResultClearsSteeringState() {
        // The steering annotation is transient: the running turn consuming it
        // (result) clears it back to an ordinary bubble.
        let c = CommandemChat()
        c.messages.append({
            var m = CommandemChat.ChatMessage(role: "user", text: "steered")
            m.steering = true
            return m
        }())
        handleJSONHelper(c, #"{"event":"result","ts":"2026-05-21T00:00:00Z","cost_usd":0.01}"#)
        XCTAssertFalse(c.messages.last!.steering,
                       "result must clear steering (the turn consumed the mid-turn message)")
    }

    // MARK: - Phase 30: sidecar (side questions)

    func testDecodeSidecarStartEvent() throws {
        let json = """
        {"event":"sidecar_start","ts":"2026-05-21T00:00:00Z",
         "id":"11111111-2222-3333-4444-555555555555"}
        """.data(using: .utf8)!
        let e = try JSONDecoder().decode(ChatEvent.self, from: json)
        XCTAssertEqual(e.event, "sidecar_start")
        XCTAssertEqual(e.sidecarID, "11111111-2222-3333-4444-555555555555")
    }

    func testDecodeSidecarResultEvent() throws {
        let json = """
        {"event":"sidecar_result","ts":"2026-05-21T00:00:00Z",
         "id":"abc","text":"The failing test is TestFoo."}
        """.data(using: .utf8)!
        let e = try JSONDecoder().decode(ChatEvent.self, from: json)
        XCTAssertEqual(e.event, "sidecar_result")
        XCTAssertEqual(e.sidecarID, "abc")
        XCTAssertEqual(e.text, "The failing test is TestFoo.")
    }

    func testDecodeSidecarErrorEvent() throws {
        let json = """
        {"event":"sidecar_error","ts":"2026-05-21T00:00:00Z",
         "id":"abc","message":"busy"}
        """.data(using: .utf8)!
        let e = try JSONDecoder().decode(ChatEvent.self, from: json)
        XCTAssertEqual(e.event, "sidecar_error")
        XCTAssertEqual(e.sidecarID, "abc")
        XCTAssertEqual(e.message, "busy")
    }

    func testSidecarLifecycleStartThenResult() {
        // sidecar_start flips the bubble's spinner; sidecar_result fills the
        // answer. Correlated by id. (askSidecar needs a live pipe, so the
        // bubble is seeded directly and the events drive handle().)
        let c = CommandemChat()
        var m = CommandemChat.ChatMessage(role: "sidecar", text: "why did it fail?")
        m.sidecarID = "side-1"
        c.messages.append(m)
        handleJSONHelper(c, #"{"event":"sidecar_start","ts":"2026-05-21T00:00:00Z","id":"side-1"}"#)
        XCTAssertTrue(c.messages.last!.sidecarStarted, "sidecar_start flips the started flag")
        XCTAssertNil(c.messages.last!.sidecarAnswer)
        handleJSONHelper(c, #"{"event":"sidecar_result","ts":"2026-05-21T00:00:00Z","id":"side-1","text":"TestFoo is flaky."}"#)
        XCTAssertEqual(c.messages.last!.sidecarAnswer, "TestFoo is flaky.")
        XCTAssertFalse(c.messages.last!.sidecarError)
    }

    func testSidecarErrorSurfacesInlineOnBubble() {
        // A third in-flight sidecar is refused with sidecar_error "busy"; it
        // must land on the bubble (inline), not raise lastError (no alert).
        let c = CommandemChat()
        var m = CommandemChat.ChatMessage(role: "sidecar", text: "one more?")
        m.sidecarID = "side-2"
        c.messages.append(m)
        handleJSONHelper(c, #"{"event":"sidecar_error","ts":"2026-05-21T00:00:00Z","id":"side-2","message":"busy"}"#)
        XCTAssertEqual(c.messages.last!.sidecarAnswer, "busy")
        XCTAssertTrue(c.messages.last!.sidecarError)
        XCTAssertNil(c.lastError, "a sidecar error is inline, never a top-level chat error")
    }

    func testSidecarEventForUnknownIDIsNoOp() {
        // A result for an id we don't have (already torn down) must not crash
        // or mutate unrelated state.
        let c = CommandemChat()
        c.messages.append(CommandemChat.ChatMessage(role: "assistant", text: "hi"))
        handleJSONHelper(c, #"{"event":"sidecar_result","ts":"2026-05-21T00:00:00Z","id":"ghost","text":"x"}"#)
        XCTAssertEqual(c.messages.count, 1)
        XCTAssertEqual(c.messages.last!.role, "assistant")
    }

}

extension CommandemChatTests {
    // The graceful-stop policy: an armed auto-continue loop halts when the last
    // turn took no action (agent talked / waited / done), and keeps going when
    // the turn did work. Disarmed never halts (nothing to stop).
    func testAutoContinueHaltsOnNoWork() {
        XCTAssertTrue(CommandemChat.autoContinueShouldHalt(armed: true, turnDidWork: false),
                      "armed + no work should halt")
        XCTAssertFalse(CommandemChat.autoContinueShouldHalt(armed: true, turnDidWork: true),
                       "armed + work should keep going")
        XCTAssertFalse(CommandemChat.autoContinueShouldHalt(armed: false, turnDidWork: false),
                       "disarmed never halts")
    }
}

extension CommandemChatTests {
    // Full-auto arm persists per project (survives relaunch) and appears in the
    // armed-projects enumeration used by the launch resume pass.
    func testAutoContinueArmPersistence() {
        let proj = "TestProj-\(UUID().uuidString)"
        XCTAssertFalse(ChatAutoContinuePrefs.isArmed(for: proj), "unset -> not armed")
        ChatAutoContinuePrefs.setArmed(true, for: proj)
        XCTAssertTrue(ChatAutoContinuePrefs.isArmed(for: proj), "set -> armed")
        XCTAssertTrue(ChatAutoContinuePrefs.armedProjects().contains(proj), "armed -> enumerated")
        ChatAutoContinuePrefs.setArmed(false, for: proj)
        XCTAssertFalse(ChatAutoContinuePrefs.isArmed(for: proj), "cleared -> not armed")
        XCTAssertFalse(ChatAutoContinuePrefs.armedProjects().contains(proj), "cleared -> not enumerated")
    }

    // Restart defaults to reattach-only; explicit legacy modes retain their flags.
    func testFullAutoRestartMode() {
        // ISOLATION: ChatAutoContinuePrefs.restartModeKey is GLOBAL with no
        // injectable `defaults` parameter -- routed through
        // TestPrefsOverride into an isolated suite instead of racing other
        // `swift test` processes on the real, shared UserDefaults.standard
        // domain.
        let suiteName = "commandem-chat-full-auto-restart-mode-test-\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suiteName)
        }
        XCTAssertEqual(ChatAutoContinuePrefs.restartMode, "off", "default spends no turn")
        XCTAssertFalse(ChatAutoContinuePrefs.shouldResumeAllOnLaunch)
        XCTAssertFalse(ChatAutoContinuePrefs.shouldContinueOnRestart)
        defaults.set("all", forKey: ChatAutoContinuePrefs.restartModeKey)
        XCTAssertTrue(ChatAutoContinuePrefs.shouldResumeAllOnLaunch)
        XCTAssertTrue(ChatAutoContinuePrefs.shouldContinueOnRestart)

        defaults.set("current", forKey: ChatAutoContinuePrefs.restartModeKey)
        XCTAssertFalse(ChatAutoContinuePrefs.shouldResumeAllOnLaunch, "current -> no launch spawn")
        XCTAssertTrue(ChatAutoContinuePrefs.shouldContinueOnRestart, "current -> still continues")

        defaults.set("off", forKey: ChatAutoContinuePrefs.restartModeKey)
        XCTAssertFalse(ChatAutoContinuePrefs.shouldResumeAllOnLaunch)
        XCTAssertFalse(ChatAutoContinuePrefs.shouldContinueOnRestart, "off -> resume only")
    }

    // The control-key format is a single source of truth: the pane and the
    // launch pass must produce identical keys, the autonomy tier only
    // participates in bypassPermissions mode, and the arm toggles (elevated /
    // hard-floor override) participate in every mode except plan -- flipping
    // either must yield a distinct key so the live session restarts+resumes
    // with the new --disallowedTools wall (the "arming takes effect immediately"
    // fix), while plan mode (no gate) ignores them to avoid a pointless restart.
    func testControlKeyFormat() {
        XCTAssertEqual(
            CommandemChat.controlKey(project: "API", resume: "@latest",
                                     mode: "bypassPermissions", agent: "claude", autonomy: "full"),
            "API|@latest|bypassPermissions|claude|full|")
        // Non-bypass mode drops the tier (empty), even if an autonomy is set.
        XCTAssertEqual(
            CommandemChat.controlKey(project: "API", resume: nil,
                                     mode: "acceptEdits", agent: "claude", autonomy: "full"),
            "API||acceptEdits|claude||")
        // Arm toggles change the spawned claude's wall, so they are folded into
        // the identity in a gate-bearing mode: elevated -> "e", override -> "o".
        XCTAssertEqual(
            CommandemChat.controlKey(project: "API", resume: nil, mode: "default",
                                     agent: "claude", autonomy: "full",
                                     allowElevated: true, allowOverride: true),
            "API||default|claude||eo")
        XCTAssertEqual(
            CommandemChat.controlKey(project: "API", resume: nil, mode: "default",
                                     agent: "claude", autonomy: "full",
                                     allowElevated: false, allowOverride: true),
            "API||default|claude||o")
        // Flipping override yields a DISTINCT key from the same session unarmed --
        // this is what triggers the restart+resume the fix relies on.
        XCTAssertNotEqual(
            CommandemChat.controlKey(project: "API", resume: "@latest", mode: "default",
                                     agent: "claude", autonomy: "full", allowOverride: false),
            CommandemChat.controlKey(project: "API", resume: "@latest", mode: "default",
                                     agent: "claude", autonomy: "full", allowOverride: true))
        // Plan mode has no gate: the arm flags are ignored (no pointless restart).
        XCTAssertEqual(
            CommandemChat.controlKey(project: "API", resume: nil, mode: "plan",
                                     agent: "claude", autonomy: "full",
                                     allowElevated: true, allowOverride: true),
            "API||plan|claude||")
        // resumeID: claude resolves the pick; other agents start fresh.
        let proj = "resumeid-test-\(UUID().uuidString.prefix(6))"
        ChatLiveSessionPrefs.clear(for: proj)
        // Auto with NO recorded live session = cold start -> the proxy's @latest.
        XCTAssertEqual(CommandemChat.resumeID(agent: "claude", pick: .auto, project: proj), "@latest")
        // Auto with a recorded live session resumes THAT exact session -- the
        // app's own record, not the shared @latest slot (the reboot-drift fix).
        ChatLiveSessionPrefs.set("sess-live-1", for: proj)
        XCTAssertEqual(CommandemChat.resumeID(agent: "claude", pick: .auto, project: proj), "sess-live-1")
        // Non-claude agents never resume by claude session id, recorded or not.
        XCTAssertNil(CommandemChat.resumeID(agent: "codex", pick: .auto, project: proj))
        // Explicit pin and fresh are untouched by the live record.
        XCTAssertEqual(CommandemChat.resumeID(agent: "claude", pick: .resume("abc"), project: proj), "abc")
        XCTAssertNil(CommandemChat.resumeID(agent: "claude", pick: .fresh, project: proj))
        ChatLiveSessionPrefs.clear(for: proj)
        XCTAssertEqual(CommandemChat.resumeID(agent: "claude", pick: .auto, project: proj), "@latest",
                       "clearing the live record must restore the @latest fallback")
    }
}

extension CommandemChatTests {
    // The GUI kill-sentinel path must mirror the Go core
    // (internal/agents/sentinel.go: support.Path("agents.runner.stop")). The
    // support directory can be relocated; only the filename is invariant.
    func testKillSentinelPathContract() {
        XCTAssertEqual(KillSentinel.path,
                       CommandemSupportDir.resolved.appendingPathComponent("agents.runner.stop").path)
    }

    func testKillSentinelPathHonorsCustomSupportDirectory() {
        let previousSupport = getenv("COMMANDEM_SUPPORT_DIR").map { String(cString: $0) }
        let previousHome = getenv("COMMANDEM_HOME").map { String(cString: $0) }
        defer {
            if let previousSupport { setenv("COMMANDEM_SUPPORT_DIR", previousSupport, 1) }
            else { unsetenv("COMMANDEM_SUPPORT_DIR") }
            if let previousHome { setenv("COMMANDEM_HOME", previousHome, 1) }
            else { unsetenv("COMMANDEM_HOME") }
        }
        // Resolve a synthetic path only: do not create or inspect a sentinel.
        // Its basename deliberately differs from the ordinary default.
        let support = "/fixture/relocated-support-\(UUID().uuidString)"
        XCTAssertEqual(setenv("COMMANDEM_SUPPORT_DIR", support, 1), 0)
        XCTAssertEqual(setenv("COMMANDEM_HOME", support, 1), 0)
        XCTAssertEqual(KillSentinel.path, support + "/agents.runner.stop")
        XCTAssertFalse(KillSentinel.path.hasSuffix("commandem/agents.runner.stop"))
    }
}

extension CommandemChatTests {
    // The quota backstop: unattended full-auto pauses on a hard rate limit or an
    // overage draw, but not on the soft/silent states (the user is on quota).
    func testAutoContinueQuotaHalt() {
        XCTAssertTrue(CommandemChat.autoContinueQuotaHalt(.blocked), "rate-limited -> pause")
        XCTAssertTrue(CommandemChat.autoContinueQuotaHalt(.overage), "overage -> pause")
        XCTAssertFalse(CommandemChat.autoContinueQuotaHalt(.warning), "warning -> keep going")
        XCTAssertFalse(CommandemChat.autoContinueQuotaHalt(.silent), "silent -> keep going")
        XCTAssertFalse(CommandemChat.autoContinueQuotaHalt(nil), "no signal -> keep going")
    }
}

// MARK: - Bounded chat-resume replay

extension CommandemChatTests {
    // A resumed session replays its ENTIRE transcript; retaining thousands of
    // rows is what made a resumed pane heavy. Feeding many historical messages
    // must leave the retained transcript bounded, and flag the truncation.
    func testResumeReplayIsBounded() throws {
        let c = CommandemChat()
        let n = CommandemChat.maxRetainedHistory + 900 // well past the cap + slack
        for i in 0..<n {
            handleJSONHelper(c, """
            {"event":"message","role":"assistant","text":"historical row \(i)","historical":true}
            """)
        }
        // Commit the buffered history the way `ready` does.
        c.flushHistory()

        XCTAssertLessThanOrEqual(c.messages.count, CommandemChat.maxRetainedHistory,
            "retained transcript must be capped, got \(c.messages.count)")
        XCTAssertTrue(c.historyTruncated, "dropping older rows must set historyTruncated")
        // The rows kept are the MOST RECENT (the last row must survive).
        XCTAssertEqual(c.messages.last?.text, "historical row \(n - 1)",
            "the newest replayed message must be retained")
    }

    // A small resume is untouched: nothing dropped, no truncation flag.
    func testSmallResumeNotTruncated() throws {
        let c = CommandemChat()
        for i in 0..<20 {
            handleJSONHelper(c, """
            {"event":"message","role":"assistant","text":"row \(i)","historical":true}
            """)
        }
        c.flushHistory()
        XCTAssertEqual(c.messages.count, 20)
        XCTAssertFalse(c.historyTruncated)
    }
}

extension CommandemChatTests {
    // Regression: an "allowed_warning" event that is ALSO drawing on overage must
    // read as .overage (not .warning), so the full-auto quota backstop halts.
    func testRateLimitOverageBeatsWarning() {
        func rl(_ status: String, overage: Bool) -> CommandemChat.RateLimit {
            CommandemChat.RateLimit(status: status, type: "five_hour", resetsAt: nil, overage: overage)
        }
        XCTAssertEqual(rl("allowed_warning", overage: true).severity, .overage,
                       "overage must take precedence over the soft-warning branch")
        XCTAssertEqual(rl("allowed_warning", overage: false).severity, .warning)
        XCTAssertEqual(rl("rejected", overage: true).severity, .blocked, "hard limit still wins")
        XCTAssertTrue(CommandemChat.autoContinueQuotaHalt(rl("allowed_warning", overage: true).severity),
                      "the masked-overage case must now halt the loop")
    }
}

// MARK: - Live-event coalescing (the tool-burst storm fix)

extension CommandemChatTests {
    // A burst of live tool events must NOT mutate `messages` per event (that
    // re-evaluated the transcript 40+x/s); they buffer and commit on the render
    // tick / at a sync point. An assistant message commits synchronously.
    func testLiveToolBurstCoalesces() throws {
        let c = CommandemChat()
        for i in 0..<30 {
            handleJSONHelper(c, """
            {"event":"tool","tool":"Bash","tool_id":"t\(i)","tool_input":"cmd \(i)"}
            """)
        }
        XCTAssertEqual(c.messages.count, 0,
            "live tool events must buffer, not mutate messages per event (got \(c.messages.count))")
        // An assistant message ends the stream -> synchronous commit of the
        // whole buffer, in order.
        handleJSONHelper(c, """
        {"event":"message","role":"assistant","text":"done"}
        """)
        XCTAssertEqual(c.messages.count, 31)
        XCTAssertEqual(c.messages.last?.text, "done")
        XCTAssertEqual(c.messages.first?.toolID, "t0", "buffered order must be preserved")
    }

    // A tool_result arriving while its call is still buffered must attach to
    // the buffered row -- no permanent spinner, no duplicate orphan.
    func testToolResultAttachesIntoBuffer() throws {
        let c = CommandemChat()
        handleJSONHelper(c, """
        {"event":"tool","tool":"Bash","tool_id":"tx","tool_input":"ls"}
        """)
        handleJSONHelper(c, """
        {"event":"tool_result","tool_id":"tx","text":"ok","tool_error":false}
        """)
        handleJSONHelper(c, """
        {"event":"message","role":"assistant","text":"done"}
        """)
        let row = c.messages.first(where: { $0.toolID == "tx" })
        XCTAssertEqual(row?.toolResult, "ok", "result must fold into the buffered call row")
        XCTAssertEqual(c.messages.filter { $0.toolID == "tx" }.count, 1, "no orphan duplicate")
    }

    func testToolResultImagesDecodeAndAttachIntoBuffer() throws {
        let c = CommandemChat()
        handleJSONHelper(c, #"{"event":"tool","tool":"Screenshot","tool_id":"img1"}"#)
        handleJSONHelper(c, #"{"event":"tool_result","tool_id":"img1","text":"ready\n[image]","images":[{"id":"abc","path":"/tmp/fixture.png","media_type":"image/png","size_bytes":123}]}"#)
        handleJSONHelper(c, #"{"event":"message","role":"assistant","text":"done"}"#)

        let row = try XCTUnwrap(c.messages.first(where: { $0.toolID == "img1" }))
        XCTAssertEqual(row.toolResult, "ready\n[image]")
        XCTAssertEqual(row.toolImages, [ChatImageReference(
            id: "abc", path: "/tmp/fixture.png", mediaType: "image/png", sizeBytes: 123)])
    }

    // (send()-ordering isn't unit-testable headless: send() early-returns
    // without a live proxy. The commitLive()-first guarantee at each sync
    // point is covered structurally + by the two coalescing tests above,
    // which prove buffered order is preserved on commit.)

    // A giant historical/replayed message has its STORED text capped so a big
    // resumed session can't blow up materialization (the 220MB->27GB freeze).
    func testHistoricalTextCapBoundsGiantMessage() {
        let big = CommandemChat.ChatMessage(role: "assistant",
                                            text: String(repeating: "x", count: 500_000))
        let bounded = CommandemChat.boundHistorical(big)
        XCTAssertLessThan(bounded.text.count, CommandemChat.historicalTextCap + 120,
                          "giant historical text must be capped near the cap")
        XCTAssertTrue(bounded.text.contains("truncated"), "shows a truncation marker")
        // A normal-size message is returned untouched (identity).
        let small = CommandemChat.ChatMessage(role: "assistant", text: "hello")
        XCTAssertEqual(CommandemChat.boundHistorical(small).text, "hello")
    }

    // A tool event carries a structured file_path (the "view files in chat"
    // surface): it decodes onto the message AND folds into filesTouched.
    func testToolEventFilePathDecodesAndCollects() throws {
        let json = """
        {"event":"tool","tool":"Edit","tool_id":"t1","file_path":"/a/y.go"}
        """.data(using: .utf8)!
        let e = try JSONDecoder().decode(ChatEvent.self, from: json)
        XCTAssertEqual(e.filePath, "/a/y.go", "file_path must decode")

        let c = CommandemChat()
        handleJSONHelper(c, #"{"event":"tool","tool":"Edit","tool_id":"t1","file_path":"/a/y.go"}"#)
        // filesTouched updates synchronously at handle time (storm-safe).
        XCTAssertEqual(c.filesTouched.first?.path, "/a/y.go")
        XCTAssertTrue(c.filesTouched.first?.edited ?? false, "Edit is an editing tool")
        // The tool row buffers in liveBuf; a following message flushes it to
        // `messages` (the same commit path the coalescing tests use).
        handleJSONHelper(c, #"{"event":"message","role":"assistant","text":"done"}"#)
        let row = c.messages.first(where: { $0.toolID == "t1" })
        XCTAssertEqual(row?.filePath, "/a/y.go", "filePath rides on the tool message")
    }

    // filesTouched: most-recent-first, deduped; a re-touch moves the file to
    // the front and OR-s in `edited`; a read never downgrades a prior edit.
    func testFilesTouchedOrderingAndEditFlag() {
        let c = CommandemChat()
        c.recordTouchedFile("/a/x.go", tool: "Read")   // [x(read)]
        c.recordTouchedFile("/a/y.go", tool: "Edit")   // [y(edit), x(read)]
        c.recordTouchedFile("/a/x.go", tool: "Read")   // [x(read), y(edit)]
        c.recordTouchedFile("/a/y.go", tool: "Write")  // [y(edit), x(read)]

        XCTAssertEqual(c.filesTouched.map(\.path), ["/a/y.go", "/a/x.go"],
                       "most-recent-first, deduped")
        XCTAssertEqual(c.filesTouched.first(where: { $0.path == "/a/y.go" })?.edited, true)
        XCTAssertEqual(c.filesTouched.first(where: { $0.path == "/a/x.go" })?.edited, false,
                       "a read-only file stays not-edited")

        // rebuild from a message array (the cached-restore path) reproduces it.
        var msgs: [CommandemChat.ChatMessage] = []
        for (tool, path) in [("Read", "/a/x.go"), ("Edit", "/a/y.go")] {
            var m = CommandemChat.ChatMessage(role: "tool", text: "")
            m.toolName = tool; m.filePath = path
            msgs.append(m)
        }
        c.rebuildFilesTouched(from: msgs)
        XCTAssertEqual(c.filesTouched.map(\.path), ["/a/y.go", "/a/x.go"])
    }
}
