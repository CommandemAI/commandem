import XCTest
@testable import CommandemMenuBar

@MainActor
final class ClickWindowCoordinationTests: XCTestCase {
    func testHarborChatIncludesLaneNotesAndCommandemNotice() {
        let messages = ClickWindowCapture.conversation(agent: "claude", now: Date())
        let notes = messages.filter { $0.automaticReason == .operatorNote }.map(\.text)
        XCTAssertEqual(notes.count, 2)
        XCTAssertTrue(notes.contains { $0.contains("@codex-1") })
        XCTAssertTrue(notes.contains { $0.contains("@gemini-1") })
        XCTAssertTrue(messages.contains { $0.role == "system" && $0.text.contains("Harbor launch readiness") })
    }
}
