import XCTest
@testable import CommandemMenuBar

final class CrossAgentHandoffTests: XCTestCase {
    func testCapsuleUsesRecentConversationAndNamesProvenance() {
        var messages = (0..<12).map {
            CommandemChat.ChatMessage(role: $0.isMultiple(of: 2) ? "user" : "assistant",
                                      text: "message-\($0)")
        }
        messages.insert(CommandemChat.ChatMessage(role: "tool", text: "secret tool trace"), at: 10)

        let handoff = CrossAgentHandoff.make(
            messages: messages, project: "Commandem", sourceAgent: "claude",
            sourceSession: "source-session-123456", targetAgent: "codex")

        XCTAssertEqual(handoff.sourceAgent, "claude")
        XCTAssertEqual(handoff.sourceSession, "source-session-123456")
        XCTAssertEqual(handoff.targetAgent, "codex")
        XCTAssertTrue(handoff.capsule.contains("fresh Codex session"))
        XCTAssertTrue(handoff.capsule.contains("Claude session source-sessi"))
        XCTAssertTrue(handoff.capsule.contains("Project: Commandem"))
        XCTAssertFalse(handoff.capsule.contains("message-0"))
        XCTAssertTrue(handoff.capsule.contains("message-11"))
        XCTAssertFalse(handoff.capsule.contains("secret tool trace"))
    }

    func testCapsuleIsBoundedAndKeepsReviewInstruction() {
        let huge = String(repeating: "x", count: 40_000)
        let messages = (0..<20).map {
            CommandemChat.ChatMessage(role: $0.isMultiple(of: 2) ? "user" : "assistant",
                                      text: huge)
        }
        let handoff = CrossAgentHandoff.make(
            messages: messages, project: "P", sourceAgent: "gemini",
            sourceSession: nil, targetAgent: "local")

        XCTAssertLessThanOrEqual(handoff.capsule.count, CrossAgentHandoff.maxCharacters)
        XCTAssertTrue(handoff.capsule.contains("Gemini CLI session local draft"))
        XCTAssertTrue(handoff.capsule.hasSuffix(
            "Continue from this context. Confirm what you understand before making changes."))
    }

    @MainActor
    func testGraphSelectionMovesToOwningProviderSession() {
        // ISOLATION: ProjectViewState's underlying pref stores have no
        // injectable `defaults` parameter -- routed through
        // TestPrefsOverride into an isolated suite instead of racing other
        // `swift test` processes on the real, shared UserDefaults.standard
        // domain.
        let suiteName = "commandem-cross-agent-handoff-test-\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
        let project = "graph-handoff-" + UUID().uuidString
        defer {
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suiteName)
        }
        let state = ProjectViewState(project: project)
        state.selectSession("codex-child", agent: "codex", account: "work")

        XCTAssertEqual(state.chatAgent, "codex")
        XCTAssertEqual(state.chatPick, .providerResume("codex", "codex-child"))
        XCTAssertEqual(AgentAccountPrefs.account(agent: "codex", for: project), "work")
        XCTAssertEqual(state.tab, .chat)
        XCTAssertEqual(state.chatReloadNonce, 1)
    }
}
