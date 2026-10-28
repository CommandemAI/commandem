import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatHistoryReadingCostTests: XCTestCase {
    func testLocalToolInputAndResultCannotHaveZeroCost() {
        var tool = CommandemChat.ChatMessage(role: "tool", text: "")
        tool.toolInput = "command\narguments"
        tool.toolResult = "output\nmore"
        XCTAssertEqual(ChatHistoryReadingCost.cost(tool), tool.toolInput.utf8.count + tool.toolResult!.utf8.count + 80)
        XCTAssertGreaterThan(ChatHistoryReadingCost.cost(tool), ChatHistoryDocument.cost(tool))
    }
    func testSidecarAnswerAddsToQuestionCost() {
        var sidecar = CommandemChat.ChatMessage(role: "sidecar", text: "question")
        sidecar.sidecarAnswer = "answer\ncontinued"
        XCTAssertEqual(ChatHistoryReadingCost.cost(sidecar), sidecar.text.utf8.count + sidecar.sidecarAnswer!.utf8.count + 40)
    }
    func testOrdinaryMessageAndPartialCallRetainExistingTextPolicy() {
        let plain = CommandemChat.ChatMessage(role: "assistant", text: "answer\nmore")
        XCTAssertEqual(ChatHistoryReadingCost.cost(plain), ChatHistoryDocument.cost(plain))
        var partial = CommandemChat.ChatMessage(role: "history_activity", text: "")
        partial.historyActivityKind = "tool_call"
        partial.toolInput = "input\nbody"
        XCTAssertEqual(ChatHistoryReadingCost.cost(partial), ChatHistoryDocument.cost(partial))
    }
}
