import XCTest
@testable import CommandemMenuBar

// The proxy's drift alarm (an unrecognized claude frame, e.g. claude
// 2.1.281's command_lifecycle) arrives as a notice. It must not end the turn:
// as an "error" it cleared busy mid-turn, and the next send's tier router then
// restarted the session under a live turn (owner screenshots 2026-09-24).
@MainActor
final class ChatNoticeEventTests: XCTestCase {
    func testNoticeKeepsTurnStateAndShowsText() {
        let chat = CommandemChat()
        chat.busy = true
        chat.loading = true
        chat.handle(Data(#"{"event":"notice","text":"claude emitted an unrecognized event type \"x\""}"#.utf8))
        XCTAssertTrue(chat.busy, "a notice must not end the turn")
        XCTAssertTrue(chat.loading)
        XCTAssertNil(chat.lastError)
        XCTAssertEqual(chat.notice, #"claude emitted an unrecognized event type "x""#)
    }
}
