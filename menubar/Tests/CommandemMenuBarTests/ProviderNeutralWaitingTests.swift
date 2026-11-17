import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProviderNeutralWaitingTests: XCTestCase {
    private func project(_ fields: [String: Any] = [:]) throws -> CommandemProject {
        var wire: [String: Any] = ["name": "waiting-fixture", "working_dir": "/fixture", "bucket": "active"]
        wire.merge(fields) { _, value in value }
        return try JSONDecoder().decode(CommandemProject.self,
            from: JSONSerialization.data(withJSONObject: wire))
    }

    func testOlderCoreAndNeutralProviderPredicate() throws {
        XCTAssertFalse(try project().hasWaitingChat)
        for agent in ["codex", "gemini", "local", "antigravity", "api:fixture"] {
            let value = try project(["chat_waiting_input": true, "chat_waiting_agent": agent])
            XCTAssertNil(value.claude)
            XCTAssertTrue(value.hasWaitingChat)
            XCTAssertTrue(summary(of: value).contains("waiting for input"))
        }
        XCTAssertTrue(try project(["claude": ["session_count": 1, "waiting_input": true]]).hasWaitingChat)
        XCTAssertFalse(try project(["chat_waiting_input": false, "chat_waiting_agent": "codex"]).hasWaitingChat)
    }

    func testNeutralWaitSelectsDockMoodAndPreservesAttention() throws {
        let model = CommandemModel()
        model.streamConnected = true
        model.projects = [try project(["chat_waiting_input": true, "chat_waiting_agent": "codex"])]
        XCTAssertEqual(bearMood(model), .waitingInput)
        model.projects = [try project(["chat_waiting_input": true, "bucket": "attention"])]
        XCTAssertEqual(bearMood(model), .waitingInput)
        XCTAssertEqual(model.attentionProjects.count, 1, "Waiting mood preserves the Needs you attention count")
        model.projects = [try project(["bucket": "attention"])]
        XCTAssertEqual(bearMood(model), .attention(1))
        model.projects = [try project()]
        XCTAssertEqual(bearMood(model), .working)
    }
}
