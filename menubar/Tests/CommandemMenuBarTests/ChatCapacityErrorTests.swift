import XCTest
@testable import CommandemMenuBar

final class ChatCapacityErrorTests: XCTestCase {
    @MainActor
    func testChatErrorEventStopsSpinnerAndShowsRecovery() {
        let chat = CommandemChat()
        chat.busy = true
        chat.handle(Data(#"{"event":"error","message":"You've hit your session limit · resets 1:30am"}"#.utf8))
        XCTAssertFalse(chat.busy)
        XCTAssertTrue(chat.lastError?.contains("resets 1:30am") == true)
        XCTAssertTrue(chat.lastError?.contains("resend your message") == true)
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
}
