import XCTest
@testable import PolarisMenuBar

// Tests for PolarisChat's state machine: ChatEvent decoding +
// handle() / flushHistory / attachToolResult. The chat is the
// most user-facing surface; its event-routing logic determines
// whether messages show up at all.
@MainActor
final class PolarisChatTests: XCTestCase {

    // Convenience: pipe lines arrive as Data through handle(); tests
    // are nicer with multiline string literals.
    fileprivate func handleJSONHelper(_ chat: PolarisChat, _ line: String) {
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

    func testRateLimitSeverity() throws {
        // The banner-state classifier. The regression this guards: claude
        // emits "allowed_warning" (nearing the window limit but with
        // headroom left) which was being shown as the red "rate limited"
        // — marking projects limited before they actually were. Only
        // "rejected" is a hard limit.
        func rl(_ status: String, overage: Bool = false) -> PolarisChat.RateLimit {
            PolarisChat.RateLimit(status: status, type: "five_hour",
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
        let c = PolarisChat()
        XCTAssertFalse(c.connected)
        handleJSONHelper(c, """
        {"event":"hello","ts":"2026-05-21T00:00:00Z","schema_version":4}
        """)
        XCTAssertTrue(c.connected,
                      "hello must flip connected so the UI exits its disconnected state")
    }

    func testHandleSessionUpdatesSessionID() {
        let c = PolarisChat()
        handleJSONHelper(c, """
        {"event":"session","ts":"2026-05-21T00:00:00Z",
         "session_id":"984e7201-0cdc-4b87-abec-51366108a006"}
        """)
        XCTAssertEqual(c.sessionID, "984e7201-0cdc-4b87-abec-51366108a006")
    }

    func testHistoricalMessageDoesNotAppendUntilFlush() {
        // A historical message buffers; it should NOT enter
        // chat.messages until ready (or first live content) flushes.
        let c = PolarisChat()
        handleJSONHelper(c, """
        {"event":"message","ts":"2026-05-21T00:00:00Z",
         "role":"assistant","text":"old turn","historical":true}
        """)
        XCTAssertEqual(c.messages.count, 0,
                       "historical messages must buffer, not paint")
    }

    func testReadyFlushesBufferedHistory() {
        let c = PolarisChat()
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
        let c = PolarisChat()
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
        let c = PolarisChat()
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
        let cleaned = PolarisChat.cleanChatText(input)
        XCTAssertFalse(cleaned.contains("task-notification"))
        XCTAssertFalse(cleaned.contains("bjzq3t1jy"))
        XCTAssertTrue(cleaned.contains("Some text before."))
        XCTAssertTrue(cleaned.contains("Some text after."))
    }

    func testCleanChatTextStripsSystemReminder() {
        let input = "Hello.\n<system-reminder>You must do X.</system-reminder>\nWorld."
        let cleaned = PolarisChat.cleanChatText(input)
        XCTAssertFalse(cleaned.contains("system-reminder"))
        XCTAssertFalse(cleaned.contains("You must do X"))
        XCTAssertTrue(cleaned.contains("Hello."))
        XCTAssertTrue(cleaned.contains("World."))
    }

    func testCleanChatTextPreservesNormalMarkdown() {
        let input = "# Title\n\n```swift\nlet x = 1\n```\n\nSome **bold** text."
        let cleaned = PolarisChat.cleanChatText(input)
        XCTAssertEqual(cleaned, input)
    }

    func testCleanChatTextCollapsesExtraBlankLines() {
        let input = "Before.\n\n\n\n\nAfter."
        let cleaned = PolarisChat.cleanChatText(input)
        XCTAssertFalse(cleaned.contains("\n\n\n"))
    }

    func testCleanChatTextStripsIDEDiagnostics() {
        let input = "Code looks good.\n<ide_diagnostics>error at line 5</ide_diagnostics>"
        let cleaned = PolarisChat.cleanChatText(input)
        XCTAssertFalse(cleaned.contains("ide_diagnostics"))
        XCTAssertTrue(cleaned.contains("Code looks good."))
    }

    func testCleanChatTextStripsIDEOpenedFile() {
        let input = "<ide_opened_file>The user opened foo.go in the IDE.</ide_opened_file>why did it crash?"
        let cleaned = PolarisChat.cleanChatText(input)
        XCTAssertFalse(cleaned.contains("ide_opened_file"))
        XCTAssertFalse(cleaned.contains("opened foo.go"))
        XCTAssertTrue(cleaned.contains("why did it crash?"))
    }

    // C4: an unknown proxy event must neither render a message nor set
    // lastError -- the forward-compat `default: break` contract, so a new
    // Go-side ChatEvent can ship without breaking an older shell.
    func testUnknownEventIsForwardCompatNoOp() {
        let c = PolarisChat()
        c.lastError = nil
        handleJSONHelper(c, #"{"event":"some_future_event","ts":"2026-05-21T00:00:00Z"}"#)
        XCTAssertEqual(c.messages.count, 0, "unknown event must not render a message")
        XCTAssertNil(c.lastError, "unknown event must not set lastError")
        XCTAssertFalse(c.busy, "unknown event must not change busy state")
    }

}
