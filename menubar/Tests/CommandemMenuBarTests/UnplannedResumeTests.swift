import XCTest
@testable import CommandemMenuBar

@MainActor
final class UnplannedResumeTests: XCTestCase {
    private var old: UserDefaults?
    override func setUp() {
        old = TestPrefsOverride.active
        TestPrefsOverride.active = ScratchDefaults(suiteName: "unplanned-resume-" + UUID().uuidString)!
    }
    override func tearDown() { TestPrefsOverride.active = old; RelaunchResumePrefs.undoSecondsForTesting = nil }

    // Transcript fixtures (provider JSONL, oldest first).
    private let human = #"{"type":"user","message":{"role":"user","content":"do the thing"}}"#
    private let toolUse = #"{"type":"assistant","message":{"role":"assistant","stop_reason":"tool_use","content":[{"type":"tool_use","id":"t1"}]}}"#
    private let endTurn = #"{"type":"assistant","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"done"}]}}"#
    private let stopLine = #"{"type":"user","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user]"}]}}"#

    private func decide(_ state: UnplannedTurnState, mark: ChatTurnGuardPrefs.Mark? = nil, enabled: Bool = true,
                        agent: String = "claude", session: String? = "s1") -> UnplannedResumePolicy.Outcome {
        UnplannedResumePolicy.decide(agent: agent, session: session, state: state, mark: mark,
                                     facts: RelaunchResumeFacts(enabled: enabled))
    }

    func testCutOffClaudeTurnAutoContinuesAfterAnyRestart() {
        XCTAssertEqual(UnplannedTurnProbe.state(agent: "claude", lines: [human, toolUse]), .cutOff)
        XCTAssertEqual(decide(.cutOff), .policy(.autoSend))
        XCTAssertEqual(decide(.cutOff, agent: "codex"), .policy(.autoSend))
    }
    func testFinishedTurnIsNeverResent() {
        XCTAssertEqual(UnplannedTurnProbe.state(agent: "claude", lines: [human, toolUse, endTurn]), .finished)
        XCTAssertEqual(decide(.finished), .none(.turnFinished))
        let codexDone = [#"{"type":"event_msg","payload":{"type":"task_started"}}"#, #"{"type":"event_msg","payload":{"type":"task_complete"}}"#]
        XCTAssertEqual(UnplannedTurnProbe.state(agent: "codex", lines: codexDone), .finished)
    }
    func testOwnerStoppedTurnIsNotContinued() {
        XCTAssertEqual(UnplannedTurnProbe.state(agent: "claude", lines: [human, toolUse, stopLine]), .ownerStopped)
        XCTAssertEqual(decide(.ownerStopped), .none(.ownerStopped))
        XCTAssertEqual(decide(.cutOff, mark: .stopped), .none(.ownerStopped))
        let aborted = [#"{"type":"event_msg","payload":{"type":"task_started"}}"#, #"{"type":"event_msg","payload":{"type":"turn_aborted"}}"#]
        XCTAssertEqual(UnplannedTurnProbe.state(agent: "codex", lines: aborted), .ownerStopped)
    }
    func testApprovalPendingTurnIsNotContinued() {
        XCTAssertEqual(decide(.cutOff, mark: .approval), .none(.approvalPending))
    }
    func testSettingOffOffersInsteadOfSending() {
        XCTAssertEqual(decide(.cutOff, enabled: false), .policy(.offerContinue))
    }
    func testUnknownTranscriptOrSessionNeverSends() {
        XCTAssertEqual(decide(.unknown), .none(.transcriptUnknown))
        XCTAssertEqual(decide(.cutOff, session: nil), .none(.noSession))
        XCTAssertEqual(decide(.cutOff, agent: "gemini"), .none(.unsupportedAgent))
    }
    func testUndoCancelsTheSharedCountdown() {
        var c = RelaunchResumeCountdown(startedAt: Date(), window: 10)
        XCTAssertEqual(c.undo(now: Date()), .cancelled)
        XCTAssertEqual(c.fire(now: Date().addingTimeInterval(11), facts: RelaunchResumeFacts()), .skip)
    }

    // The chat writes the durable marks the next launch reads.
    func testChatWritesApprovalAndStopMarks() {
        let chat = CommandemChat()
        chat.registryProject = "proj"; chat.registryPreferenceKey = "proj"
        let key = try! XCTUnwrap(chat.unsentStorageKey)
        chat.pendingConfirm = .init(id: "c1", tool: "Bash", preview: "ls")
        XCTAssertEqual(ChatTurnGuardPrefs.mark(for: key), .approval)
        chat.pendingConfirm = nil
        XCTAssertNil(ChatTurnGuardPrefs.mark(for: key))
        chat.interrupt()
        XCTAssertEqual(ChatTurnGuardPrefs.mark(for: key), .stopped)
        chat.send("next", auto: true)
        XCTAssertNil(ChatTurnGuardPrefs.mark(for: key), "a new turn supersedes the Stop")
    }
}
