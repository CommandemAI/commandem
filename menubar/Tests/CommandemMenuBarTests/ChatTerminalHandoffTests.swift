import XCTest
@testable import CommandemMenuBar

/// Open in Terminal pauses the tab's chat process so the app and Terminal never share a live session.
final class ChatTerminalHandoffTests: XCTestCase {
    private func decide(agent: String = "claude", session: String? = "s-1", running: Bool = true,
                        busy: Bool = false, ephemeral: Bool = false, paused: Bool = false)
        -> ChatTerminalHandoff.PauseDecision {
        ChatTerminalHandoff.pauseDecision(agent: agent, session: session, running: running, busy: busy,
                                          ephemeral: ephemeral, alreadyPaused: paused)
    }

    func testRunningIdleClaudeTabWithASessionPauses() {
        XCTAssertEqual(decide(), .pause(session: "s-1"))
    }

    func testNothingLiveOrAlreadyPausedJustOpens() {
        XCTAssertEqual(decide(running: false), .openOnly)
        XCTAssertEqual(decide(paused: true), .openOnly)
    }

    func testUnsafeStatesRefuseInsteadOfOpeningAFightingTerminal() {
        for d in [decide(agent: "codex"), decide(session: nil), decide(session: ""),
                  decide(busy: true), decide(ephemeral: true)] {
            guard case .refuse(let why) = d else { return XCTFail("expected refuse, got \(d)") }
            XCTAssertFalse(why.isEmpty)
        }
    }

    func testResumeCommandAndDockItem() {
        XCTAssertEqual(ChatTerminalHandoff.resumeCommand(session: "s-1"), "claude --resume s-1")
        let items = ChatDockProjection.items(.init(lastError: "boom", terminalHandoffSession: "s-1"))
        XCTAssertEqual(items.first?.source, .terminalHandoff)
        XCTAssertEqual(items.first?.title, "Continuing in Terminal")
        XCTAssertEqual(items.first?.action?.kind, .resumeFromTerminal)
        XCTAssertEqual(items.first?.action?.title, "Resume")
        XCTAssertTrue(ChatDockProjection.items(.init()).isEmpty, "control: no handoff, no item")
    }
}
