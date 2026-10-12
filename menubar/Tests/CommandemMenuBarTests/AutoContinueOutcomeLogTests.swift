import XCTest
import Darwin
@testable import CommandemMenuBar

// The outcome instrument's gate. Design: docs/design-stuck-aware-auto-continue.md
// slice 1 -- an armed GUI loop must write a line carrying `kind`,
// `turn_did_work_before` and `state`, and the FOLLOWING turn must fill
// `next_turn.tool_uses`. Without that the loop cannot be judged, only assumed.
final class AutoContinueOutcomeLogTests: XCTestCase {

    private var dir: URL!

    override func setUp() {
        super.setUp()
        dir = URL(fileURLWithPath: NSTemporaryDirectory())
            .appendingPathComponent("aco-\(UUID().uuidString)", isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        // Never touch the owner's real log.
        AutoContinueOutcomeLog.pathOverride =
            dir.appendingPathComponent("autocontinue_outcomes.jsonl")
    }

    override func tearDown() {
        AutoContinueOutcomeLog.pathOverride = nil
        try? FileManager.default.removeItem(at: dir)
        super.tearDown()
    }

    private func fixture(didWork: Bool = true) -> AutoContinueOutcome {
        AutoContinueOutcome(project: "Commandem", sessionID: "sess-1",
                            composer: "composed", kind: "next_step",
                            state: SessionStateSwift.idleAfterReply.rawValue,
                            turnDidWorkBefore: didWork, remaining: 4,
                            decision: "continue", decisionSource: "rule")
    }

    func testLineCarriesTheGoFieldSet() throws {
        let o = fixture()
        let obj = try XCTUnwrap(
            JSONSerialization.jsonObject(with: Data(o.line().utf8)) as? [String: Any])
        // The field set the Go writer uses -- one shape, two surfaces.
        XCTAssertEqual(obj["source"] as? String, "gui")
        XCTAssertEqual(obj["project"] as? String, "Commandem")
        XCTAssertEqual(obj["session_id"] as? String, "sess-1")
        XCTAssertEqual(obj["composer"] as? String, "composed")
        XCTAssertEqual(obj["kind"] as? String, "next_step")
        XCTAssertEqual(obj["state"] as? String, "idle_after_reply")
        XCTAssertEqual(obj["turn_did_work_before"] as? Bool, true)
        XCTAssertEqual(obj["remaining"] as? Int, 4)
        XCTAssertEqual(obj["decision"] as? String, "continue")
        XCTAssertEqual(obj["decision_source"] as? String, "rule")
        XCTAssertNotNil(obj["ts"] as? String)
        // next_turn is absent until the following turn completes -- an intent
        // line and an evidence line must be distinguishable.
        XCTAssertNil(obj["next_turn"])
    }

    // Trigger (2026-10-12 field report): a halt line logged the instant a
    // turn ended -- because the agent's reply itself needed a decision, not
    // because 10 minutes had passed -- read as "auto-continue fired early"
    // with nothing in the line to say the idle window was never consulted.
    // These pin the two new fields that make the line self-describing.
    func testImmediateDecisionRecordsItNeverConsultedTheIdleWindow() throws {
        var o = fixture()
        o.decision = "halt_waiting"
        o.halt_reason = "awaiting_decision"
        o.evaluated_after_idle = false
        o.idle_window_s = 600
        let obj = try XCTUnwrap(
            JSONSerialization.jsonObject(with: Data(o.line().utf8)) as? [String: Any])
        XCTAssertEqual(obj["evaluated_after_idle"] as? Bool, false)
        XCTAssertEqual(obj["idle_window_s"] as? Double, 600)
    }

    func testAfterIdleDecisionRecordsItWaitedOutTheWindow() throws {
        var o = fixture()
        o.evaluated_after_idle = true
        o.idle_window_s = 600
        let obj = try XCTUnwrap(
            JSONSerialization.jsonObject(with: Data(o.line().utf8)) as? [String: Any])
        XCTAssertEqual(obj["evaluated_after_idle"] as? Bool, true)
    }

    /// A row from before this field existed omits it entirely (nil, never a
    /// guessed `false`) -- the additive-field contract every state file here
    /// follows.
    func testLegacyRowsLeaveTheGateUnknownRatherThanGuessed() throws {
        let obj = try XCTUnwrap(
            JSONSerialization.jsonObject(with: Data(fixture().line().utf8)) as? [String: Any])
        XCTAssertNil(obj["evaluated_after_idle"])
    }

    /// The exact bug scenario: CommandemChat.logAutoOutcome is the function
    /// maybeAutoContinue's completion backstop calls, synchronously, the
    /// instant a turn ends -- before the idle timer is ever armed. Calling
    /// it the way that backstop does (evaluatedAfterIdle: false) must write
    /// a line that says so, with the configured threshold alongside it, so
    /// a reader never has to re-derive "did this wait?" from code.
    @MainActor
    func testLogAutoOutcomeFromTheImmediateBackstopIsSelfDescribing() throws {
        let chat = CommandemChat()
        chat.logAutoOutcome(composer: "composed", kind: "next_step", state: "parked",
                            turnDidWork: true, decision: "halt_waiting", decisionSource: "rule",
                            haltReason: "awaiting_decision", evaluatedAfterIdle: false)
        let row = try XCTUnwrap(AutoContinueOutcomeLog.read().last)
        XCTAssertEqual(row.evaluated_after_idle, false)
        XCTAssertNotNil(row.idle_window_s, "the configured idle window is always recorded, gated or not")
        XCTAssertGreaterThan(row.idle_window_s ?? 0, 0)
    }

    func testTurnDidWorkBeforeIsFalseWhenThePriorTurnMadeNoToolCalls() throws {
        let obj = try XCTUnwrap(JSONSerialization.jsonObject(
            with: Data(fixture(didWork: false).line().utf8)) as? [String: Any])
        XCTAssertEqual(obj["turn_did_work_before"] as? Bool, false)
    }

    func testAppendThenNextTurnFillsTheResult() throws {
        let outcome = fixture()
        AutoContinueOutcomeLog.append(outcome)
        AutoContinueOutcomeLog.updateNextTurn(
            AutoContinueNextTurn(tool_uses: 3, result_kind: "success", duration_s: 12),
            outcomeID: try XCTUnwrap(outcome.outcome_id))
        let rows = AutoContinueOutcomeLog.read()
        XCTAssertEqual(rows.count, 1)
        XCTAssertEqual(rows.first?.next_turn?.tool_uses, 3)
        XCTAssertEqual(rows.first?.next_turn?.result_kind, "success")
    }

    func testAHaltLineNeverGetsANextTurn() throws {
        var halt = fixture()
        halt.decision = "halt_done"
        halt.halt_reason = "done_phrase"
        AutoContinueOutcomeLog.append(halt)
        AutoContinueOutcomeLog.updateNextTurn(AutoContinueNextTurn(tool_uses: 9),
                                              outcomeID: try XCTUnwrap(halt.outcome_id))
        XCTAssertNil(AutoContinueOutcomeLog.read().last?.next_turn,
                     "a halt sent nothing, so it can have no result")
    }

    func testTheLogIsOwnerReadableOnly() throws {
        AutoContinueOutcomeLog.append(fixture())
        let attrs = try FileManager.default.attributesOfItem(
            atPath: AutoContinueOutcomeLog.url.path)
        XCTAssertEqual(attrs[.posixPermissions] as? Int, 0o600,
                       "the log carries session ids and every project name")
    }

    func testInterleavedChatResultMustNotBelongToTheLatestOtherChat() throws {
        let first = fixture()
        var other = fixture()
        other.project = "OtherProject"
        other.session_id = "sess-2"
        AutoContinueOutcomeLog.append(first)
        AutoContinueOutcomeLog.append(other)
        AutoContinueOutcomeLog.updateNextTurn(AutoContinueNextTurn(tool_uses: 3),
                                              outcomeID: try XCTUnwrap(first.outcome_id))
        let rows = AutoContinueOutcomeLog.read()
        XCTAssertEqual(rows.first?.next_turn?.tool_uses, 3)
        XCTAssertNil(rows.last?.next_turn,
                     "the first chat's result must not be assigned to a later unrelated continuation")
    }

    func testExactIDHandlesTwoOverlappingTurnsInTheSameSession() throws {
        let first = fixture()
        let second = fixture()
        XCTAssertNotEqual(first.outcome_id, second.outcome_id)
        AutoContinueOutcomeLog.append(first)
        AutoContinueOutcomeLog.append(second)
        AutoContinueOutcomeLog.updateNextTurn(AutoContinueNextTurn(tool_uses: 5),
                                              outcomeID: try XCTUnwrap(second.outcome_id))
        AutoContinueOutcomeLog.updateNextTurn(AutoContinueNextTurn(tool_uses: 2),
                                              outcomeID: try XCTUnwrap(first.outcome_id))
        XCTAssertEqual(AutoContinueOutcomeLog.read().map { $0.next_turn?.tool_uses }, [2, 5])
    }

    func testMissingDuplicateAndCompletedIDsNeverGuessOrOverwrite() throws {
        let row = fixture()
        let id = try XCTUnwrap(row.outcome_id)
        AutoContinueOutcomeLog.append(row)
        AutoContinueOutcomeLog.updateNextTurn(AutoContinueNextTurn(tool_uses: 5), outcomeID: "missing")
        XCTAssertNil(AutoContinueOutcomeLog.read().first?.next_turn)
        AutoContinueOutcomeLog.updateNextTurn(AutoContinueNextTurn(tool_uses: 2), outcomeID: id)
        AutoContinueOutcomeLog.updateNextTurn(AutoContinueNextTurn(tool_uses: 9), outcomeID: id)
        XCTAssertEqual(AutoContinueOutcomeLog.read().first?.next_turn?.tool_uses, 2)
        AutoContinueOutcomeLog.append(row)
        AutoContinueOutcomeLog.updateNextTurn(AutoContinueNextTurn(tool_uses: 7), outcomeID: id)
        XCTAssertNil(AutoContinueOutcomeLog.read().last?.next_turn)
    }

    func testRawUnknownAndTornLinesSurviveAnExactUpdate() throws {
        let row = fixture()
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(row.line().utf8)) as? [String: Any])
        object["future_provenance"] = ["marker": "keep"]
        let first = try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys])
        let legacy = "{\"ts\":\"legacy\",\"source\":\"cli\",\"agent\":\"gemini\",\"future\":42}"
        let torn = "unfinished-json"
        let raw = String(decoding: first, as: UTF8.self) + "\n\n" + legacy + "\n" + torn + "\n"
        try Data(raw.utf8).write(to: AutoContinueOutcomeLog.url)
        AutoContinueOutcomeLog.updateNextTurn(AutoContinueNextTurn(tool_uses: 3),
                                              outcomeID: try XCTUnwrap(row.outcome_id))
        let updated = try String(contentsOf: AutoContinueOutcomeLog.url, encoding: .utf8)
        XCTAssertTrue(updated.hasSuffix("\n\n" + legacy + "\n" + torn + "\n"))
        let result = try XCTUnwrap(JSONSerialization.jsonObject(
            with: Data(updated.components(separatedBy: "\n")[0].utf8)) as? [String: Any])
        XCTAssertEqual((result["future_provenance"] as? [String: String])?["marker"], "keep")
    }

    func testConsultHistoryRequiresExactProjectProviderProfileAndSession() throws {
        var first = fixture()
        first.agent = "codex"; first.account = "primary"
        AutoContinueOutcomeLog.append(first)
        for dimension in 0..<4 {
            var row = first
            if dimension == 0 { row.project = "Other" }
            if dimension == 1 { row.agent = "claude" }
            if dimension == 2 { row.account = "secondary" }
            if dimension == 3 { row.session_id = "other-session" }
            AutoContinueOutcomeLog.append(row)
        }
        var unknown = first
        unknown.agent = nil; unknown.account = nil; unknown.outcome_id = nil
        AutoContinueOutcomeLog.append(unknown)
        XCTAssertEqual(AutoContinueOutcomeLog.latest(project: first.project, sessionID: first.session_id,
                                                     agent: first.agent, account: first.account), first)
        XCTAssertNil(AutoContinueOutcomeLog.latest(project: first.project, sessionID: "missing",
                                                   agent: first.agent, account: first.account))
    }

    func testCrossProcessLockContentionSkipsTelemetryWithoutMutatingTheLog() throws {
        let row = fixture()
        AutoContinueOutcomeLog.append(row)
        let before = try Data(contentsOf: AutoContinueOutcomeLog.url)
        let fd = Darwin.open(AutoContinueOutcomeLog.url.path + ".lck", O_RDWR)
        XCTAssertGreaterThanOrEqual(fd, 0)
        defer { Darwin.close(fd) }
        XCTAssertEqual(flock(fd, LOCK_EX | LOCK_NB), 0)
        defer { _ = flock(fd, LOCK_UN) }
        AutoContinueOutcomeLog.append(fixture())
        AutoContinueOutcomeLog.updateNextTurn(AutoContinueNextTurn(tool_uses: 3),
                                              outcomeID: try XCTUnwrap(row.outcome_id))
        XCTAssertEqual(try Data(contentsOf: AutoContinueOutcomeLog.url), before)
    }

    func testAppendSeparatesATornTailAndTheNewRowRemainsAddressable() throws {
        let torn = Data("unfinished-json".utf8)
        try torn.write(to: AutoContinueOutcomeLog.url)
        let row = fixture()
        AutoContinueOutcomeLog.append(row)
        XCTAssertTrue(try Data(contentsOf: AutoContinueOutcomeLog.url).starts(with: torn + Data([10])))
        AutoContinueOutcomeLog.updateNextTurn(AutoContinueNextTurn(tool_uses: 3),
                                              outcomeID: try XCTUnwrap(row.outcome_id))
        XCTAssertEqual(AutoContinueOutcomeLog.read().last?.next_turn?.tool_uses, 3)
    }

    func testAnExistingUnreadableLogIsNeverReplacedAsEmpty() throws {
        if getuid() == 0 { throw XCTSkip("root can read a write-only fixture") }
        let before = Data("retained-evidence\n".utf8)
        try before.write(to: AutoContinueOutcomeLog.url)
        let fm = FileManager.default
        try fm.setAttributes([.posixPermissions: 0o200], ofItemAtPath: AutoContinueOutcomeLog.url.path)
        defer { try? fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: AutoContinueOutcomeLog.url.path) }
        XCTAssertThrowsError(try Data(contentsOf: AutoContinueOutcomeLog.url))
        AutoContinueOutcomeLog.append(fixture())
        try fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: AutoContinueOutcomeLog.url.path)
        XCTAssertEqual(try Data(contentsOf: AutoContinueOutcomeLog.url), before)
    }

    @MainActor
    func testIncognitoCreatesNeitherOutcomeNorLockAndInvalidatesPendingEvidence() throws {
        let chat = CommandemChat()
        chat.incognitoActive = true
        chat.logAutoOutcome(composer: "composed", kind: "next_step", state: "idle_after_reply",
                            turnDidWork: true, decision: "continue", decisionSource: "rule")
        chat.completeAutoOutcome(toolUses: 2)
        XCTAssertFalse(FileManager.default.fileExists(atPath: AutoContinueOutcomeLog.url.path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: AutoContinueOutcomeLog.url.path + ".lck"))
        chat.incognitoActive = false
        chat.logAutoOutcome(composer: "composed", kind: "next_step", state: "idle_after_reply",
                            turnDidWork: true, decision: "continue", decisionSource: "rule")
        chat.incognitoActive = true
        chat.completeAutoOutcome(toolUses: 7)
        chat.incognitoActive = false
        chat.completeAutoOutcome(toolUses: 9)
        XCTAssertNil(AutoContinueOutcomeLog.read().first?.next_turn)
    }

    @MainActor
    func testEachChatCapturesItsOwnOutcomeIDAndIgnoresARepeatedCompletion() throws {
        let first = CommandemChat()
        let other = CommandemChat()
        first.logAutoOutcome(composer: "composed", kind: "next_step", state: "idle_after_reply",
                             turnDidWork: true, decision: "continue", decisionSource: "rule")
        other.logAutoOutcome(composer: "composed", kind: "next_step", state: "idle_after_reply",
                             turnDidWork: true, decision: "fallback", decisionSource: "rule")
        first.completeAutoOutcome(toolUses: 2)
        other.completeAutoOutcome(toolUses: 5)
        first.completeAutoOutcome(toolUses: 99)
        XCTAssertEqual(AutoContinueOutcomeLog.read().map { $0.next_turn?.tool_uses }, [2, 5])
    }

    @MainActor
    func testManualTakeoverLeavesTheAutoMeasurementMissing() throws {
        InteractionEventJournal.pathOverride = dir.appendingPathComponent("interactions.jsonl")
        defer { InteractionEventJournal.pathOverride = nil }
        let chat = CommandemChat()
        chat.logAutoOutcome(composer: "composed", kind: "next_step", state: "idle_after_reply",
                            turnDidWork: true, decision: "continue", decisionSource: "rule")
        chat.send("manual takeover") // disconnected fixture, no provider launch
        chat.completeAutoOutcome(toolUses: 9)
        XCTAssertNil(AutoContinueOutcomeLog.read().first?.next_turn)
    }

    @MainActor
    func testAChangedGenerationCannotAttachALaterResult() throws {
        let chat = CommandemChat()
        chat.logAutoOutcome(composer: "composed", kind: "next_step", state: "idle_after_reply",
                            turnDidWork: true, decision: "continue", decisionSource: "rule")
        chat.stop() // empty, process-free fixture; increments the generation
        chat.completeAutoOutcome(toolUses: 9)
        XCTAssertNil(AutoContinueOutcomeLog.read().first?.next_turn)
    }

    @MainActor
    func testConfiguredIncognitoAndStrictAreSilentBeforeTheReadyEvent() throws {
        for mode in [PrivacyMode.incognito, .strict] {
            let chat = CommandemChat()
            chat.setLastStartArgsForTesting(privacyMode: mode)
            XCTAssertFalse(chat.incognitoActive, "fixture models the gap before provider ready")
            chat.logAutoOutcome(composer: "composed", kind: "next_step", state: "idle_after_reply",
                                turnDidWork: true, decision: "continue", decisionSource: "rule")
            chat.completeAutoOutcome(toolUses: 3)
            XCTAssertFalse(FileManager.default.fileExists(atPath: AutoContinueOutcomeLog.url.path))
            XCTAssertFalse(FileManager.default.fileExists(atPath: AutoContinueOutcomeLog.url.path + ".lck"))
        }
    }
}
