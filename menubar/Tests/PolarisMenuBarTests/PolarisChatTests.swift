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
}
