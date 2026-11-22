import XCTest
@testable import CommandemMenuBar

/// ACP preset tabs ("acp:copilot", ...) must save the session id the Go proxy
/// emits and hand it back as the resume id, like every other provider.
final class ChatACPSessionPersistenceTests: XCTestCase {
    @MainActor func testACPPresetsSaveAndResumeTheirSessionID() {
        for agent in ["acp:copilot", "acp:opencode", "acp:cursor"] {
            let project = "acp-resume-" + UUID().uuidString
            let pref = "Commandem\u{1}tab:20"
            defer { ChatLiveSessionPrefs.clear(for: project, agent: agent, preferenceKey: pref) }
            XCTAssertTrue(CommandemChat.persistsLiveSession(agent: agent), agent)
            ChatLiveSessionPrefs.set("acp-sid", for: project, agent: agent, preferenceKey: pref)
            XCTAssertEqual(CommandemChat.resumeID(agent: agent, pick: .auto, project: project, preferenceKey: pref),
                           "acp-sid", agent)
            XCTAssertNil(CommandemChat.resumeID(agent: agent, pick: .fresh, project: project, preferenceKey: pref))
        }
    }

    @MainActor func testUnrelatedProvidersUnchanged() {
        XCTAssertFalse(CommandemChat.persistsLiveSession(agent: "gemini"))
        XCTAssertFalse(CommandemChat.persistsLiveSession(agent: "grok"))
        XCTAssertTrue(CommandemChat.persistsLiveSession(agent: "claude"))
    }
}
