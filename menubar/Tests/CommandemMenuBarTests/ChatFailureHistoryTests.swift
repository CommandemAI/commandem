import XCTest
@testable import CommandemMenuBar

#if DEBUG
/// A terminal failure and its recovery each leave one system line in the
/// transcript, so the history says what happened after the dock clears.
@MainActor final class ChatFailureHistoryTests: XCTestCase {
    private func systemLines(_ chat: CommandemChat) -> [String] {
        chat.messages.filter { $0.role == "system" }.map(\.text)
    }
    private func fail(_ chat: CommandemChat, _ message: String) throws {
        chat.handle(try JSONSerialization.data(withJSONObject: ["event": "error", "message": message]))
    }

    func testTerminalFailureLeavesOneSystemLine() throws {
        let chat = CommandemChat()
        chat.setLastStartArgsForTesting(project: "p", agent: "codex", account: "default")
        try fail(chat, "send failed: synthetic 4417")
        XCTAssertEqual(systemLines(chat), ["Chat error: send failed: synthetic 4417"])
        try fail(chat, "send failed: synthetic 4417")
        XCTAssertEqual(systemLines(chat).count, 1, "an identical repeat does not stack lines")
    }

    func testRecoveryLeavesOneLineOnlyAfterAFailure() throws {
        let chat = CommandemChat()
        chat.setLastStartArgsForTesting(project: "p", agent: "codex", account: "default")
        chat.handle(Data(#"{"event":"ready"}"#.utf8))
        XCTAssertFalse(systemLines(chat).contains("Recovered: the chat is connected again."),
                       "a healthy start says nothing")
        try fail(chat, "send failed: synthetic 4418")
        chat.handle(Data(#"{"event":"ready"}"#.utf8))
        XCTAssertEqual(systemLines(chat).filter { $0.hasPrefix("Recovered") },
                       ["Recovered: the chat is connected again."])
        chat.handle(Data(#"{"event":"ready"}"#.utf8))
        XCTAssertEqual(systemLines(chat).filter { $0.hasPrefix("Recovered") }.count, 1)
    }

    func testUsageLimitDoesNotAddAFailureLine() throws {
        let chat = CommandemChat()
        chat.setLastStartArgsForTesting(project: "p", agent: "codex", account: "default")
        try fail(chat, "You've hit your usage limit. Try again at Nov 20th, 2026 5:34 PM.")
        XCTAssertFalse(systemLines(chat).contains { $0.hasPrefix("Chat error:") })
    }

    func testHistoryWordingHasNoEmDash() throws {
        let chat = CommandemChat()
        try fail(chat, "x")
        for line in systemLines(chat) { XCTAssertFalse(line.contains("\u{2014}")) }
    }
}
#endif
