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
        XCTAssertTrue(CommandemChat.persistsLiveSession(agent: "claude"))
    }

    /// Grok Build advertises session loading (initialize-only sample in
    /// docs/design-grok-build-local-qualification.md) and its engine requires
    /// and uses session/load, so a Grok tab saves and resumes its session id
    /// the way ACP presets do. Without this the tab opened an empty new
    /// conversation after every relaunch (EMPTY-AFTER-RECONCILE provider=grok).
    @MainActor func testGrokSavesAndResumesItsSessionID() {
        let project = "grok-resume-" + UUID().uuidString
        let pref = "Commandem\u{1}tab:21"
        defer { ChatLiveSessionPrefs.clear(for: project, agent: "grok", preferenceKey: pref) }
        XCTAssertTrue(CommandemChat.persistsLiveSession(agent: "grok"))
        ChatLiveSessionPrefs.set("grok-sid", for: project, agent: "grok", preferenceKey: pref)
        XCTAssertEqual(CommandemChat.resumeID(agent: "grok", pick: .auto, project: project, preferenceKey: pref), "grok-sid")
        XCTAssertNil(CommandemChat.resumeID(agent: "grok", pick: .fresh, project: project, preferenceKey: pref))
    }
}
