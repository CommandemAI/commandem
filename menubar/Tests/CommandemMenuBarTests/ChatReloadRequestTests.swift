import XCTest
@testable import CommandemMenuBar

final class ChatReloadRequestTests: XCTestCase {
    func testAnIdleChatReloadsAndResumesItsOwnSession() {
        XCTAssertEqual(ChatReloadRequest.decide(busy: false, force: false, sessionID: "s1"), .reload(resume: "s1"))
    }

    func testABusyChatRefusesUnlessForced() {
        XCTAssertEqual(ChatReloadRequest.decide(busy: true, force: false, sessionID: "s1"), .refuseBusy)
        XCTAssertEqual(ChatReloadRequest.decide(busy: true, force: true, sessionID: "s1"), .reload(resume: "s1"))
    }

    func testWithoutASessionThereIsNothingToResumeEvenForced() {
        XCTAssertEqual(ChatReloadRequest.decide(busy: false, force: false, sessionID: nil), .refuseNoSession)
        XCTAssertEqual(ChatReloadRequest.decide(busy: true, force: true, sessionID: ""), .refuseNoSession)
    }

    func testTheDisclosureAndRefusalLinesAreExactAndNameTheReason() {
        XCTAssertEqual(ChatReloadRequest.disclosure(reason: "owner lifted the floor"),
            "Reloaded this chat to re-read settings and policy (reason: owner lifted the floor). Its session was resumed.")
        XCTAssertEqual(ChatReloadRequest.refusal(reason: "x", decision: .refuseBusy),
            "A reload was requested (reason: x) but a turn is running, so it was not applied. Send it again with --force to interrupt the turn.")
        XCTAssertEqual(ChatReloadRequest.refusal(reason: "x", decision: .refuseNoSession),
            "A reload was requested (reason: x) but this chat has no session to resume yet, so it was not applied.")
    }

    func testAnAnnounceRecordWithTheReloadCommandBecomesAReloadWire() throws {
        let json = #"{"id":"a","project":"P","message":"/reload","command":"reload","reason":"why","force":true}"#
        let rec = try JSONDecoder().decode(AnnounceRecord.self, from: Data(json.utf8))
        XCTAssertEqual(AnnounceWatch.wire(for: rec, composed: "[operator] /reload"), .reload(reason: "why", force: true))
        let plain = try JSONDecoder().decode(AnnounceRecord.self,
            from: Data(#"{"id":"a","project":"P","message":"/reload","command":"reload","reason":"r"}"#.utf8))
        XCTAssertEqual(AnnounceWatch.wire(for: plain, composed: "x"), .reload(reason: "r", force: false))
        // compact is unchanged
        let compact = try JSONDecoder().decode(AnnounceRecord.self, from: Data(#"{"id":"a","project":"P","message":"/compact","command":"compact"}"#.utf8))
        XCTAssertEqual(AnnounceWatch.wire(for: compact, composed: "x"), .bare("/compact"))
    }
}
