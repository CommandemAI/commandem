import XCTest
@testable import CommandemMenuBar

final class StuckTurnRecoveryTests: XCTestCase {
    // MARK: Fixtures (Claude JSONL shapes seen in real transcripts)

    private func user(_ text: String) -> String {
        #"{"type":"user","message":{"role":"user","content":"\#(text)"},"timestamp":"2026-11-18T14:00:00.000Z"}"#
    }
    private func toolResult() -> String {
        #"{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]},"timestamp":"2026-11-18T14:00:05.000Z"}"#
    }
    private func assistant(_ text: String, stop: String?) -> String {
        let reason = stop.map { "\"\($0)\"" } ?? "null"
        return #"{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"\#(text)"}],"stop_reason":\#(reason)},"timestamp":"2026-11-18T14:00:09.000Z"}"#
    }
    private func toolUse() -> String {
        #"{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{}}],"stop_reason":"tool_use"},"timestamp":"2026-11-18T14:00:03.000Z"}"#
    }
    private let noise = [#"{"type":"queue-operation","operation":"enqueue"}"#, #"{"type":"api-request","n":1}"#, "not json at all"]

    // MARK: When to look

    func testProbesOnlyAfterThirtySecondsOfSilenceWhileBusy() {
        let now = Date(timeIntervalSince1970: 1_000_000)
        func probe(_ silent: TimeInterval, busy: Bool = true, inFlight: Bool = false, recovered: Bool = false) -> Bool {
            StuckTurnPolicy.shouldProbe(busy: busy, lastEventAt: now.addingTimeInterval(-silent), now: now,
                                        probeInFlight: inFlight, alreadyRecovered: recovered)
        }
        XCTAssertFalse(probe(29))
        XCTAssertTrue(probe(30))
        XCTAssertTrue(probe(600))
        XCTAssertFalse(probe(600, busy: false))
        XCTAssertFalse(probe(600, inFlight: true))
        XCTAssertFalse(probe(600, recovered: true), "once per stuck turn")
    }

    // MARK: Claude transcript

    func testAFinishedTurnAfterTheLastUserInputIsEnded() {
        let lines = noise + [user("fix it"), toolUse(), toolResult(), assistant("All done.", stop: "end_turn")]
        XCTAssertEqual(StuckTurnProbe.claude(lines: lines), .ended(texts: ["All done."], endedAt: ISO8601DateFormatter.withFractional.date(from: "2026-11-18T14:00:09.000Z")))
    }

    func testAToolUseAtTheEndMeansTheTurnIsStillRunning() {
        XCTAssertEqual(StuckTurnProbe.claude(lines: [user("go"), toolUse()]), .running)
        XCTAssertEqual(StuckTurnProbe.claude(lines: [user("go"), toolUse(), toolResult()]), .running)
    }

    func testANewHumanInputAfterTheEndOfTurnMeansANewTurnIsRunning() {
        let lines = [user("one"), assistant("Done one.", stop: "end_turn"), user("two")]
        XCTAssertEqual(StuckTurnProbe.claude(lines: lines), .running)
    }

    func testAnEarlierFinishedTurnDoesNotCountForTheCurrentOne() {
        let lines = [user("one"), assistant("Done one.", stop: "end_turn"), user("two"), assistant("working", stop: nil)]
        XCTAssertEqual(StuckTurnProbe.claude(lines: lines), .running)
    }

    func testNoHumanInputInTheTailIsUnknown() {
        XCTAssertEqual(StuckTurnProbe.claude(lines: noise), .unknown)
        XCTAssertEqual(StuckTurnProbe.claude(lines: [toolResult(), assistant("x", stop: "end_turn")]), .unknown)
    }

    // MARK: Codex rollout

    private func event(_ type: String) -> String { #"{"type":"event_msg","payload":{"type":"\#(type)"}}"# }
    private func codexMessage(_ text: String) -> String {
        #"{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"\#(text)"}]}}"#
    }

    func testCodexTaskCompleteAfterTheLastTaskStartedIsEnded() {
        let complete = #"{"timestamp":"2026-11-18T14:00:09.000Z","type":"event_msg","payload":{"type":"task_complete"}}"#
        let lines = [event("task_started"), codexMessage("Finished."), complete, codexMessage("Outside completed turn.")]
        let endedAt = ISO8601DateFormatter.withFractional.date(from: "2026-11-18T14:00:09.000Z")
        XCTAssertEqual(StuckTurnProbe.codex(lines: lines), .ended(texts: ["Finished."], endedAt: endedAt))
    }

    func testCodexTaskStartedWithoutCompletionIsRunning() {
        XCTAssertEqual(StuckTurnProbe.codex(lines: [event("task_started"), event("task_complete"), event("task_started")]), .running)
        XCTAssertEqual(StuckTurnProbe.codex(lines: [event("task_started")]), .running)
        XCTAssertEqual(StuckTurnProbe.codex(lines: [codexMessage("x")]), .unknown)
    }

    // MARK: The recovery decision on a chat

    @MainActor func testRecoveryCannotApplyAReplyFromAnotherSession() throws {
        let chat = CommandemChat()
        chat.setSessionIDForTesting("other")
        chat.busy = true
        let observation = try XCTUnwrap(chat.stuckTurnObservation())
        chat.setSessionIDForTesting("current")
        XCTAssertFalse(chat.applyStuckTurnVerdict(.ended(texts: ["Wrong session."], endedAt: Date()),
                                                  observation: observation, trigger: "silence"))
        XCTAssertTrue(chat.busy)
        XCTAssertTrue(chat.messages.isEmpty)
    }

    @MainActor func testAPriorCompletionCannotRecoverALongCurrentToolCall() throws {
        let chat = CommandemChat()
        chat.setSessionIDForTesting("current")
        chat.busy = true
        let observation = try XCTUnwrap(chat.stuckTurnObservation())
        let previous = StuckTurnVerdict.ended(texts: ["Previous turn."], endedAt: observation.startedAt.addingTimeInterval(-1))
        XCTAssertFalse(chat.applyStuckTurnVerdict(previous, observation: observation,
                                                  trigger: "silence", now: observation.startedAt.addingTimeInterval(600)))
        XCTAssertTrue(chat.busy)
        XCTAssertTrue(chat.messages.isEmpty)
    }

    @MainActor func testNativeSessionEventClearsTheUnconfirmedReattachBanner() throws {
        let suite = "stuck-turn-reattach-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = prior
            defaults.removePersistentDomain(forName: suite)
        }
        let session = UUID().uuidString
        let chat = CommandemChat()
        chat.setLastStartArgsForTesting()
        chat.setRequestedResumeForTesting(session)
        chat.showRelaunchInterruption("Session reattached, but Claude has not confirmed its session. No automatic message was sent. Reconnect manually.",
                                      awaitingNativeSession: session)
        XCTAssertTrue(chat.interruptedNotice)
        chat.handle(Data(#"{"event":"hello","provider":"claude","resumed":"\#(session)"}"#.utf8))
        XCTAssertTrue(chat.interruptedNotice, "Proxy hello alone does not confirm the native session")
        chat.handle(Data(#"{"event":"session","session_id":"\#(session)","historical":true}"#.utf8))
        XCTAssertTrue(chat.interruptedNotice, "History replay is not native confirmation")
        chat.handle(Data(#"{"event":"session","session_id":"\#(session)"}"#.utf8))
        XCTAssertEqual(chat.sessionID, session)
        XCTAssertFalse(chat.interruptedNotice)
        XCTAssertNil(chat.notice)
    }

    @MainActor func testAnEndedTurnStopsTheSpinnerAndLoadsTheFinishedReplyOnlyIfNothingArrivedSince() throws {
        let chat = CommandemChat()
        chat.setSessionIDForTesting("current")
        chat.busy = true
        let observation = try XCTUnwrap(chat.stuckTurnObservation())
        let ended = StuckTurnVerdict.ended(texts: ["All done."], endedAt: Date())
        let stale = StuckTurnObservation(session: observation.session, generation: observation.generation,
                                         startedAt: observation.startedAt, lastEventAt: observation.lastEventAt.addingTimeInterval(-1))
        XCTAssertFalse(chat.applyStuckTurnVerdict(ended, observation: stale, trigger: "silence"))
        let undated = StuckTurnVerdict.ended(texts: ["Unknown turn."], endedAt: nil)
        XCTAssertFalse(chat.applyStuckTurnVerdict(undated, observation: observation, trigger: "silence"))
        XCTAssertTrue(chat.busy)
        XCTAssertFalse(chat.applyStuckTurnVerdict(.running, observation: observation, trigger: "silence"))
        XCTAssertTrue(chat.busy)
        XCTAssertTrue(chat.applyStuckTurnVerdict(ended, observation: observation, trigger: "silence"))
        XCTAssertFalse(chat.busy, "the spinner stops")
        XCTAssertEqual(chat.messages.filter { $0.role == "assistant" }.map(\.text), ["All done."])
        // A late duplicate verdict from the old turn must not complete a new one.
        chat.busy = true
        XCTAssertFalse(chat.applyStuckTurnVerdict(ended, observation: observation, trigger: "select"))
        XCTAssertTrue(chat.busy)
        XCTAssertEqual(chat.messages.filter { $0.role == "assistant" }.count, 1)
    }

    // MARK: Finding and reading the file

    func testTheTranscriptsAreFoundBySessionIdWithoutKnowingTheWorkingDirectory() throws {
        let home = FileManager.default.temporaryDirectory.appendingPathComponent("stuck-home-" + UUID().uuidString)
        addTeardownBlock { try? FileManager.default.removeItem(at: home) }
        let claude = home.appendingPathComponent(".claude/projects/-Users-x-Code-Thing/abc-123.jsonl")
        let codex = home.appendingPathComponent(".codex/sessions/2026/11/18/rollout-2026-11-18T14-00-00-def-456.jsonl")
        for url in [claude, codex] {
            try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
            try Data("{}\n".utf8).write(to: url)
        }
        XCTAssertEqual(StuckTurnLocator.claudeTranscript(sessionID: "abc-123", home: home)?.resolvingSymlinksInPath().path,
                       claude.resolvingSymlinksInPath().path)
        XCTAssertEqual(StuckTurnLocator.codexRollout(sessionID: "def-456", home: home)?.resolvingSymlinksInPath().path,
                       codex.resolvingSymlinksInPath().path)
        XCTAssertNil(StuckTurnLocator.claudeTranscript(sessionID: "nope", home: home))
        XCTAssertNil(StuckTurnLocator.codexRollout(sessionID: "nope", home: home))
    }

    func testClaudeRecoveryUsesOnlyTheRequestedAccountWithOneExactMatch() throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("stuck-accounts-" + UUID().uuidString)
        addTeardownBlock { try? FileManager.default.removeItem(at: root) }
        let home = root.appendingPathComponent("home")
        let named = root.appendingPathComponent("named")
        let support = root.appendingPathComponent("support")
        func write(_ data: Data, to url: URL) throws {
            try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
            try data.write(to: url)
        }
        let registry = try JSONSerialization.data(withJSONObject: ["profiles": [["name": "work", "home": named.path]]])
        try write(registry, to: support.appendingPathComponent("agent-accounts/claude/accounts.json"))
        let wrong = [user("default"), assistant("Default reply.", stop: "end_turn")].joined(separator: "\n")
        try write(Data(wrong.utf8), to: home.appendingPathComponent(".claude/projects/default/same.jsonl"))
        let right = [user("named"), toolUse()].joined(separator: "\n")
        try write(Data(right.utf8), to: named.appendingPathComponent("projects/named/same.jsonl"))
        func verdict(_ account: String) -> StuckTurnVerdict {
            StuckTurnProbe.verdict(agent: "claude", sessionID: "same", home: home, account: account,
                                   support: support, environment: [:])
        }
        XCTAssertEqual(verdict("work"), .running)
        XCTAssertEqual(verdict("missing"), .unknown)
        try write(Data(wrong.utf8), to: named.appendingPathComponent("projects/duplicate/same.jsonl"))
        XCTAssertEqual(verdict("work"), .unknown)
    }

    func testTailReadsOnlyTheEndOfALargeFileAsCompleteLines() throws {
        let url = FileManager.default.temporaryDirectory.appendingPathComponent("tail-" + UUID().uuidString + ".jsonl")
        addTeardownBlock { try? FileManager.default.removeItem(at: url) }
        let body = (0..<5000).map { #"{"n":\#($0),"pad":"xxxxxxxxxxxxxxxxxxxx"}"# }.joined(separator: "\n") + "\n"
        try Data(body.utf8).write(to: url)
        let lines = StuckTurnProbe.tail(of: url, maxBytes: 4096)
        XCTAssertFalse(lines.isEmpty)
        XCTAssertLessThan(lines.count, 200)
        XCTAssertTrue(lines.last?.contains("\"n\":4999") == true)
        XCTAssertTrue(lines.allSatisfy { $0.hasPrefix("{") && $0.hasSuffix("}") }, "a partial first line is dropped")
    }
}

private extension ISO8601DateFormatter {
    static let withFractional: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter(); f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]; return f
    }()
}
