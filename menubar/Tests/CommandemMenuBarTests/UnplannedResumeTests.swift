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

    private func decide(_ state: UnplannedTurnState, mark: ChatTurnGuardPrefs.Mark? = nil,
                        workInFlight: Bool) -> UnplannedResumePolicy.Outcome {
        UnplannedResumePolicy.decide(agent: "claude", session: "s1", state: state, mark: mark,
                                     facts: RelaunchResumeFacts(enabled: true), workInFlight: workInFlight)
    }

    /// Owner approval 2026-12-09: a finished or unreadable transcript no longer vetoes a lane that had work in
    /// flight (an idle lane with a squadron claim). Both skips used to leave the lane idle or behind a banner.
    func testWorkInFlightOutranksAFinishedOrUnknownTranscript() {
        XCTAssertEqual(decide(.finished, workInFlight: false), .none(.turnFinished), "control: no work, no continue")
        XCTAssertEqual(decide(.unknown, workInFlight: false), .none(.transcriptUnknown), "control")
        XCTAssertEqual(decide(.finished, workInFlight: true), .policy(.autoSend))
        XCTAssertEqual(decide(.unknown, workInFlight: true), .policy(.autoSend))
    }

    /// The owner's Stop, an open approval card and the policy's own vetoes still win over work in flight.
    func testWorkInFlightNeverOverridesStopApprovalOrTheSetting() {
        XCTAssertEqual(decide(.ownerStopped, workInFlight: true), .none(.ownerStopped))
        XCTAssertEqual(decide(.finished, mark: .stopped, workInFlight: true), .none(.ownerStopped))
        XCTAssertEqual(decide(.finished, mark: .approval, workInFlight: true), .none(.approvalPending))
        XCTAssertEqual(UnplannedResumePolicy.decide(agent: "claude", session: "s1", state: .finished, mark: nil,
            facts: RelaunchResumeFacts(enabled: false), workInFlight: true), .policy(.offerContinue))
        XCTAssertEqual(UnplannedResumePolicy.decide(agent: "claude", session: nil, state: .finished, mark: nil,
            facts: RelaunchResumeFacts(), workInFlight: true), .none(.noSession))
    }

    func testCutOffClaudeTurnAutoContinuesAfterAnyRestart() {
        XCTAssertEqual(UnplannedTurnProbe.state(agent: "claude", lines: [human, toolUse]), .cutOff)
        XCTAssertEqual(decide(.cutOff), .policy(.autoSend))
        XCTAssertEqual(decide(.cutOff, agent: "codex"), .policy(.autoSend))
    }
    /// A Grok home with one saved session whose chat_history.jsonl holds `records`.
    private func grokHome(_ records: [String]) throws -> URL {
        let home = FileManager.default.temporaryDirectory.appendingPathComponent("grok-" + UUID().uuidString)
        let dir = home.appendingPathComponent(".grok/sessions/%2Ftmp%2Fproj/s1", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        try (records.joined(separator: "\n") + "\n").write(to: dir.appendingPathComponent("chat_history.jsonl"),
                                                          atomically: true, encoding: .utf8)
        return home
    }
    private func grokState(_ home: URL) -> UnplannedTurnState {
        UnplannedTurnLocator.state(agent: "grok", account: nil, session: "s1", support: home, home: home, environment: [:])
    }
    private let grokUser = #"{"type":"user","content":"[{'type': 'text', 'text': 'go'}]"}"#
    private let grokToolCall = #"{"type":"assistant","content":"checking","tool_calls":"[{'id': 'c1', 'name': 'run_terminal_command'}]"}"#
    private let grokToolResult = #"{"type":"tool_result","tool_call_id":"c1","content":"exit: 0"}"#
    private let grokFinalReply = #"{"type":"assistant","content":"Holding. Nothing further to do."}"#

    func testGrokCutOffTurnAutoContinuesOnce() throws {
        XCTAssertEqual(decide(.cutOff, agent: "grok"), .policy(.autoSend))
        XCTAssertEqual(decide(.cutOff, mark: .stopped, agent: "grok"), .none(.ownerStopped))
        // A transcript that ends on a tool result is a genuinely cut-off turn.
        XCTAssertEqual(grokState(try grokHome([grokUser, grokToolCall, grokToolResult])), .cutOff)
    }
    // Trigger 2026-12-08: a Pathem chat was told to continue six times while every reply was complete.
    func testGrokShortCompleteTurnIsNotResumed() throws {
        XCTAssertEqual(grokState(try grokHome([grokUser, grokToolCall, grokToolResult, grokFinalReply])), .finished)
        XCTAssertEqual(grokState(try grokHome([grokUser, grokFinalReply])), .finished)
    }
    func testGrokWithoutATranscriptIsUnknownNotCutOff() {
        let empty = FileManager.default.temporaryDirectory.appendingPathComponent("grok-" + UUID().uuidString)
        XCTAssertEqual(grokState(empty), .unknown)
        XCTAssertEqual(decide(.unknown, agent: "grok"), .none(.transcriptUnknown))
    }
    func testClaudeShortCompleteTurnIsNotCutOff() {
        // A short reply the model ended with a stop sequence or a refusal still ended the turn.
        for reason in ["stop_sequence", "refusal"] {
            let ended = #"{"type":"assistant","message":{"role":"assistant","stop_reason":"\#(reason)","content":[{"type":"text","text":"Holding."}]}}"#
            XCTAssertEqual(UnplannedTurnProbe.state(agent: "claude", lines: [human, ended]), .finished, reason)
        }
        // Control: a turn that stopped on max_tokens was cut off.
        let cut = #"{"type":"assistant","message":{"role":"assistant","stop_reason":"max_tokens","content":[{"type":"text","text":"Holding"}]}}"#
        XCTAssertEqual(UnplannedTurnProbe.state(agent: "claude", lines: [human, cut]), .cutOff)
    }
    func testFinishedTurnIsNeverResent() {
        XCTAssertEqual(UnplannedTurnProbe.state(agent: "claude", lines: [human, toolUse, endTurn]), .finished)
        XCTAssertEqual(decide(.finished), .none(.turnFinished))
        let codexDone = [#"{"type":"event_msg","payload":{"type":"task_started"}}"#, #"{"type":"event_msg","payload":{"type":"task_complete"}}"#]
        XCTAssertEqual(UnplannedTurnProbe.state(agent: "codex", lines: codexDone), .finished)
    }
    func testFinishedAdmiralClearsLegacyInterruptionNoticeWithoutSending() {
        let chat = CommandemChat()
        chat.registryProject = "fixture"
        chat.registryPreferenceKey = AdmiralTab.ensureNamespace(host: "fixture")
        chat.setLastStartArgsForTesting(project: "fixture", agent: "claude")
        chat.interruptedNotice = true

        let outcome = chat.applyUnplannedResume(state: .finished, session: "fixture-session",
            key: chat.registryPreferenceKey, generation: chat.generation)

        XCTAssertEqual(outcome, UnplannedResumePolicy.Outcome.none(.turnFinished))
        XCTAssertFalse(chat.interruptedNotice)
        XCTAssertNil(chat.relaunchResume)
        XCTAssertFalse(chat.busy)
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
        XCTAssertEqual(decide(.cutOff, agent: "goose"), .none(.unsupportedAgent))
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

    private let gemUser = #"{"id":"u1","timestamp":"2026-11-11T20:01:22.718Z","type":"user","content":[{"text":"go"}]}"#
    private let gemSet = #"{"$set":{"lastUpdated":"2026-11-11T20:01:22.718Z"}}"#
    private let gemTool = #"{"id":"g1","type":"gemini","content":"","toolCalls":[{"id":"t1","name":"run_shell_command","status":"success","result":[{"functionResponse":{"id":"t1","name":"run_shell_command","response":{"output":"ok"}}}]}]}"#
    private let gemAnswer = #"{"id":"g2","type":"gemini","content":"all done","thoughts":[]}"#
    private let gemEmpty = #"{"id":"g3","type":"gemini","content":"  "}"#
    private let gemInfo = #"{"id":"i1","type":"info","content":"note"}"#

    func testGeminiTurnStateFollowsItsSavedSession() {
        func state(_ lines: [String]) -> UnplannedTurnState { UnplannedTurnProbe.state(agent: "gemini", lines: lines) }
        XCTAssertEqual(state([gemUser, gemSet]), .cutOff)
        XCTAssertEqual(state([gemUser, gemSet, gemTool, gemSet]), .cutOff, "a tool step is not the answer")
        XCTAssertEqual(state([gemUser, gemTool, gemAnswer, gemSet]), .finished)
        XCTAssertEqual(state([gemUser, #"{"id":"g9","type":"gemini","content":[{"text":"done"}]}"#]), .finished, "a parts list is an answer too")
        XCTAssertEqual(state([gemUser, gemAnswer, gemInfo]), .finished, "an info note does not reopen the turn")
        XCTAssertEqual(state([gemUser, gemEmpty]), .unknown, "an empty reply proves nothing")
        XCTAssertEqual(state([gemUser, gemAnswer, #"{"$rewindTo":"u1"}"#]), .unknown, "a rewind makes the tail unreliable")
        XCTAssertEqual(state([gemSet]), .unknown)
        XCTAssertEqual(state([]), .unknown)
        XCTAssertEqual(state(["not json"]), .unknown)
        XCTAssertEqual(decide(.cutOff, agent: "gemini"), .policy(.autoSend))
        XCTAssertEqual(decide(.finished, agent: "gemini"), .none(.turnFinished))
        XCTAssertEqual(decide(.cutOff, mark: .approval, agent: "gemini"), .none(.approvalPending))
        XCTAssertEqual(decide(.cutOff, mark: .stopped, agent: "gemini"), .none(.ownerStopped))
        XCTAssertEqual(decide(.cutOff, enabled: false, agent: "gemini"), decide(.cutOff, enabled: false, agent: "claude"))
    }

    func testGeminiSessionIsLocatedByExactIDPrefixOnly() throws {
        let home = FileManager.default.temporaryDirectory.appendingPathComponent("gem-" + UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: home) }
        let id = "a246297d-3320-4d8c-b360-92dc5f319892"
        let dir = home.appendingPathComponent(".gemini/tmp/proj-3/chats")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let file = dir.appendingPathComponent("session-2026-11-11T20-01-a246297d.jsonl")
        try "{\"sessionId\":\"\(id)\"}\n".write(to: file, atomically: true, encoding: .utf8)
        let other = dir.appendingPathComponent("session-2026-11-11T20-02-a246297d.jsonl")
        try "{\"sessionId\":\"a246297d-ffff-4d8c-b360-92dc5f319892\"}\n".write(to: other, atomically: true, encoding: .utf8)
        XCTAssertEqual(StuckTurnLocator.geminiSession(sessionID: id, home: home)?.resolvingSymlinksInPath().path, file.resolvingSymlinksInPath().path,
                       "the file whose own sessionId matches wins over a same-prefix sibling")
        XCTAssertNil(StuckTurnLocator.geminiSession(sessionID: "../" + id, home: home))
        XCTAssertNil(StuckTurnLocator.geminiSession(sessionID: "99999999-3320-4d8c-b360-92dc5f319892", home: home))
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
