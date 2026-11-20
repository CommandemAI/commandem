import Foundation
import XCTest
@testable import CommandemMenuBar

final class MessageInfoTests: XCTestCase {
    func testAssistantUsesRecordedTurnMetadataAndCountsSuccessfulFileChanges() {
        let answer = CommandemChat.ChatMessage(role: "assistant", text: "Finished")
        let launch = ChatTurnMeta(agent: "Codex", model: "model-fixture", account: "work",
                                  durationSeconds: 48, promptTokens: 120, outputTokens: 34, contextPercent: 41)
        let previous = [
            CommandemChat.ChatMessage(role: "user", text: "Older request"),
            CommandemChat.ChatMessage(role: "tool", text: "", toolName: "Edit", filePath: "/older", toolResult: "changed"),
            CommandemChat.ChatMessage(role: "user", text: "Current request"),
            CommandemChat.ChatMessage(role: "tool", text: "", toolName: "Edit", filePath: "/one", toolResult: "changed"),
            CommandemChat.ChatMessage(role: "tool", text: "", toolName: "Write", filePath: "/one", toolResult: "changed"),
            CommandemChat.ChatMessage(role: "tool", text: "", toolName: "Read", filePath: "/read", toolResult: "read"),
            CommandemChat.ChatMessage(role: "tool", text: "", toolName: "Edit", filePath: "/failed", toolError: true),
        ]
        let rows = MessageInfo.rows(for: answer, meta: launch, preceding: previous[...])
        XCTAssertTrue(rows.contains(.init(label: "Agent", value: "Codex")), "MESSAGE_INFO_RECORDED_AGENT")
        XCTAssertTrue(rows.contains(.init(label: "Model", value: "model-fixture")))
        XCTAssertTrue(rows.contains(.init(label: "Account", value: "work")))
        XCTAssertTrue(rows.contains(.init(label: "Tools", value: "4")))
        XCTAssertTrue(rows.contains(.init(label: "Files changed", value: "1")))
        XCTAssertTrue(rows.contains(.init(label: "Context", value: "41%")))
    }

    func testRestoredMessageDistinguishesMissingRecordedMetadata() {
        let saved = CommandemChat.ChatMessage(role: "assistant", text: "Restored", timestamp: CommandemChat.ChatMessage.noTimestamp, historical: true)
        let rows = MessageInfo.rows(for: saved, meta: .init(model: "must-not-leak"))
        XCTAssertTrue(rows.contains(.init(label: "Turn details", value: "Not recorded for restored messages")), "MESSAGE_INFO_RESTORED")
        XCTAssertFalse(rows.contains { ["Time", "Model"].contains($0.label) })
    }

    func testOperatorNoteShowsAutomaticReasonAndResolvedSender() {
        let note = CommandemChat.ChatMessage(role: "user", text: "Fixture note", automaticReason: .operatorNote)
        let sender = OperatorNoteSender(handle: "@fixture-lane", provider: "codex",
                                        tab: .init(project: "Fixture", preferenceKey: "fixture", caption: "Test tab"))
        let rows = MessageInfo.rows(for: note, meta: nil, noteSender: sender)
        XCTAssertTrue(rows.contains(.init(label: "Automatic", value: ChatAutomaticReason.operatorNote.caption)), "MESSAGE_INFO_AUTOMATIC")
        XCTAssertTrue(rows.contains(.init(label: "Sender", value: "@fixture-lane")))
        XCTAssertTrue(rows.contains(.init(label: "Sender tab", value: "Test tab")))
    }
}
