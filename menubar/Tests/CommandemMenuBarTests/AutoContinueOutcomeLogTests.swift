import XCTest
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

    func testTurnDidWorkBeforeIsFalseWhenThePriorTurnMadeNoToolCalls() throws {
        let obj = try XCTUnwrap(JSONSerialization.jsonObject(
            with: Data(fixture(didWork: false).line().utf8)) as? [String: Any])
        XCTAssertEqual(obj["turn_did_work_before"] as? Bool, false)
    }

    func testAppendThenNextTurnFillsTheResult() throws {
        AutoContinueOutcomeLog.append(fixture())
        AutoContinueOutcomeLog.updateLastNextTurn(
            AutoContinueNextTurn(tool_uses: 3, result_kind: "success", duration_s: 12))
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
        AutoContinueOutcomeLog.updateLastNextTurn(AutoContinueNextTurn(tool_uses: 9))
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
}
