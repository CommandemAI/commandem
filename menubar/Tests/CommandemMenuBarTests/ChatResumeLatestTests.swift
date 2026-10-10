import XCTest
@testable import CommandemMenuBar

/// "Resume latest session" in a fresh chat tab (owner request, 2026-10-10).
/// Pins the decision: newest by lastActivity regardless of input order, the
/// provider-qualified pick, and the one safety rule -- never resume a session
/// another open tab already holds.
@MainActor
final class ChatResumeLatestTests: XCTestCase {
    private func session(_ id: String, _ at: String, provider: String? = nil) -> CommandemSessions.SessionInfo {
        CommandemSessions.SessionInfo(id: id, provider: provider, title: nil,
                                      lastActivity: at, messages: 3, path: "/dev/null")
    }

    func testPicksTheNewestSessionEvenWhenTheListIsNotSorted() {
        let sessions = [session("old", "2026-10-01T10:00:00Z"),
                        session("new", "2026-10-09T10:00:00Z"),
                        session("mid", "2026-10-05T10:00:00Z")]
        XCTAssertEqual(ChatPaneView.resumeLatestDecision(sessions: sessions, heldSessionIDs: []),
                       .resume(.resume("new")))
    }

    func testANonClaudeSessionResumesThroughItsOwnProvider() {
        let sessions = [session("cx", "2026-10-09T10:00:00Z", provider: "codex")]
        XCTAssertEqual(ChatPaneView.resumeLatestDecision(sessions: sessions, heldSessionIDs: []),
                       .resume(.providerResume("codex", "cx")))
    }

    func testTheLatestSessionHeldByAnotherTabIsReportedNotResumed() {
        let sessions = [session("old", "2026-10-01T10:00:00Z"),
                        session("new", "2026-10-09T10:00:00Z")]
        XCTAssertEqual(ChatPaneView.resumeLatestDecision(sessions: sessions, heldSessionIDs: ["new"]),
                       .heldElsewhere,
                       "two tabs on one conversation interleave turns; claude refuses a live-held resume outright")
    }

    func testNoEarlierSessionIsReportedAsSuch() {
        XCTAssertEqual(ChatPaneView.resumeLatestDecision(sessions: [], heldSessionIDs: []), .noSession)
    }

    // MARK: Cmd+F ownership (the shortcut was never wired before this unit)

    func testOnlyThePrimaryPanesChatsOwnCmdF() {
        let project = "findowner-" + UUID().uuidString
        let primary = ChatRegistry.storageKey(for: project, secondary: false)
        let secondary = ChatRegistry.storageKey(for: project, secondary: true)
        XCTAssertTrue(ChatPaneView.ownsFindShortcut(namespace: primary, project: project), "primary tab 0")
        XCTAssertTrue(ChatPaneView.ownsFindShortcut(
            namespace: ChatRegistry.chatTabKey(paneKey: primary, tab: 3), project: project), "an extra primary tab")
        XCTAssertFalse(ChatPaneView.ownsFindShortcut(namespace: secondary, project: project),
                       "a second pane registering Cmd+F too would make the chord ambiguous")
        XCTAssertFalse(ChatPaneView.ownsFindShortcut(
            namespace: ChatRegistry.chatTabKey(paneKey: secondary, tab: 2), project: project))
    }
}
