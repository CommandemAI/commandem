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
    // Antigravity: the agy transcript's last non-system step decides.
    private let agyUser = #"{"type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>go</USER_REQUEST>"}"#
    private let agyTool = #"{"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command"}]}"#
    private let agyResult = #"{"type":"GENERIC","status":"DONE","content":"out"}"#
    private let agyAnswer = #"{"type":"PLANNER_RESPONSE","status":"DONE","content":"all done"}"#
    private let agySystem = #"{"type":"SYSTEM_MESSAGE","status":"DONE","content":"note"}"#
    private let agyError = #"{"type":"ERROR_MESSAGE","status":"DONE","content":"capacity","error":"x"}"#

    func testAntigravityTurnStateFollowsItsTranscript() {
        func state(_ lines: [String]) -> UnplannedTurnState { UnplannedTurnProbe.state(agent: "antigravity", lines: lines) }
        XCTAssertEqual(state([agyUser, agyTool]), .cutOff)
        XCTAssertEqual(state([agyUser, agyTool, agyResult]), .cutOff)
        XCTAssertEqual(state([agyUser]), .cutOff)
        XCTAssertEqual(state([agyUser, agyTool, agyResult, agyAnswer]), .finished)
        XCTAssertEqual(state([agyUser, agyAnswer, agySystem]), .finished, "a system note does not reopen the turn")
        XCTAssertEqual(state([agyUser, agyTool, agyError]), .unknown, "a provider error is not proof of a cut-off turn")
        XCTAssertEqual(state([]), .unknown)
        XCTAssertEqual(state(["not json"]), .unknown)
        XCTAssertEqual(decide(.cutOff, agent: "antigravity"), .policy(.autoSend))
        XCTAssertEqual(decide(.finished, agent: "antigravity"), .none(.turnFinished))
        XCTAssertEqual(decide(.cutOff, mark: .stopped, agent: "antigravity"), .none(.ownerStopped))
    }

    func testAntigravityTranscriptIsLocatedByExactSessionIDOnly() throws {
        let home = FileManager.default.temporaryDirectory.appendingPathComponent("agy-" + UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: home) }
        let id = "11111111-2222-3333-4444-555555555555"
        let dir = home.appendingPathComponent(".gemini/antigravity-cli/brain/\(id)/.system_generated/logs")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let file = dir.appendingPathComponent("transcript.jsonl")
        try "x\n".write(to: file, atomically: true, encoding: .utf8)
        XCTAssertEqual(StuckTurnLocator.antigravityTranscript(sessionID: id, home: home)?.path, file.path)
        XCTAssertNil(StuckTurnLocator.antigravityTranscript(sessionID: "../" + id, home: home))
        XCTAssertNil(StuckTurnLocator.antigravityTranscript(sessionID: "99999999-2222-3333-4444-555555555555", home: home))
    }

    func testUndoCancelsTheSharedCountdown() {
        var c = RelaunchResumeCountdown(startedAt: Date(), window: 10)
        XCTAssertEqual(c.undo(now: Date()), .cancelled)
        XCTAssertEqual(c.fire(now: Date().addingTimeInterval(11), facts: RelaunchResumeFacts()), .skip)
    }

    // The chat writes the durable marks the next launch reads.
    // Regression (your-day F3, 2026-11-19): a fresh controller after a restart assigns nil to the card properties
    // while it starts; that must not wipe the PREVIOUS run's approval mark before the resume decision reads it.
    func testPreviousRunsApprovalMarkSurvivesAFreshControllerStarting() {
        let chat = CommandemChat()
        chat.registryProject = "proj"; chat.registryPreferenceKey = "proj"
        let key = try! XCTUnwrap(chat.unsentStorageKey)
        ChatTurnGuardPrefs.set(.approval, for: key)
        chat.pendingConfirm = nil; chat.pendingPlan = nil; chat.flaggedTurn = nil
        XCTAssertEqual(ChatTurnGuardPrefs.mark(for: key), .approval)
    }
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
