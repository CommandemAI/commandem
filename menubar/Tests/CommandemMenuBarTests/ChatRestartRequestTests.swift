import XCTest
@testable import CommandemMenuBar

final class ChatRestartRequestTests: XCTestCase {
    private func request(session: String = "s-old") -> ChatRestartRequest {
        ChatRestartRequest(brief: "BRIEF", session: session, tokens: 312_000,
                           reason: "second compaction since the last restart")
    }

    func testAValidRequestIsAccepted() {
        XCTAssertEqual(ChatRestartRequest.decide(request(), currentSession: "s-old", busy: false, queued: false), .accept)
    }

    func testAStaleSessionIsDroppedEvenWhenIdle() {
        XCTAssertEqual(ChatRestartRequest.decide(request(session: "s-old"), currentSession: "s-new", busy: false, queued: false), .dropStale)
        XCTAssertEqual(ChatRestartRequest.decide(request(), currentSession: nil, busy: false, queued: false), .dropStale)
    }

    func testABusyChatOrAQueuedTurnRefuses() {
        XCTAssertEqual(ChatRestartRequest.decide(request(), currentSession: "s-old", busy: true, queued: false), .refuseBusy)
        XCTAssertEqual(ChatRestartRequest.decide(request(), currentSession: "s-old", busy: false, queued: true), .refuseBusy)
    }

    func testStaleWinsOverBusy() {
        XCTAssertEqual(ChatRestartRequest.decide(request(session: "s-old"), currentSession: "s-new", busy: true, queued: true), .dropStale)
    }

    func testTheDisclosureLineIsExact() {
        XCTAssertEqual(ChatRestartRequest.disclosure(tokens: 312_000, reason: "second compaction since the last restart"),
            "Restarted this chat with a short brief instead of compacting again (context was 312k tokens; reason: second compaction since the last restart). The earlier conversation is kept in history.")
        XCTAssertFalse(ChatRestartRequest.disclosure(tokens: 1, reason: "x").contains("\u{2014}"))
    }

    func testTheEventDecodesToARequestOnlyWhenComplete() throws {
        func event(_ json: String) throws -> ChatEvent { try JSONDecoder().decode(ChatEvent.self, from: Data(json.utf8)) }
        let ok = try event(#"{"event":"restart_requested","text":"BRIEF","session_id":"s1","prompt_tokens":312000,"message":"idle past the cache TTL"}"#)
        XCTAssertEqual(ChatRestartRequest(ok), ChatRestartRequest(brief: "BRIEF", session: "s1", tokens: 312_000, reason: "idle past the cache TTL"))
        XCTAssertNil(ChatRestartRequest(try event(#"{"event":"restart_requested","text":"BRIEF"}"#)), "no session to link back to")
        XCTAssertNil(ChatRestartRequest(try event(#"{"event":"restart_requested","session_id":"s1"}"#)), "no brief")
        XCTAssertNil(ChatRestartRequest(try event(#"{"event":"result","text":"BRIEF","session_id":"s1"}"#)), "not a restart event")
    }
}
