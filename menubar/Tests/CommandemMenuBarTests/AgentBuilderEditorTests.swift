import XCTest
@testable import CommandemMenuBar

// Agent Builder editor (Mission m-ad137ec2, round 2): the pure model logic.
// The Go core owns validation and the write; these pin what Swift decides:
// which keys a draft sends, the dirty/Save gating, tolerant decode of the
// source fields and the set verdict, and the capability toggle merge.
@MainActor
final class AgentBuilderEditorTests: XCTestCase {

    private func base() -> AgentEditorFields {
        var f = AgentEditorFields()
        f.name = "Reviewer"; f.description = "d"; f.system = "s"
        f.toolsAllow = ["read", "Bash(go test:*)"]
        return f
    }

    func testPatchHoldsOnlyChangedKeys() {
        var d = base()
        XCTAssertTrue(AgentEditorFields.patch(from: base(), to: d).isEmpty)
        d.description = "new"
        d.toolsAllow = ["read", "grep", "Bash(go test:*)"]
        d.allowWeb = true
        let p = AgentEditorFields.patch(from: base(), to: d)
        XCTAssertEqual(Set(p.keys), ["description", "tools.allow", "permissions.allow_web"])
        XCTAssertEqual(p["tools.allow"] as? [String], ["read", "grep", "Bash(go test:*)"])
        XCTAssertEqual(p["permissions.allow_web"] as? Bool, true)
    }

    func testNewScheduleWritesTheOnlyLegalMode() {
        var d = base()
        d.scheduleCron = "0 9 * * 1"
        let p = AgentEditorFields.patch(from: base(), to: d)
        XCTAssertEqual(p["properties.schedule.cron"] as? String, "0 9 * * 1")
        XCTAssertEqual(p["properties.schedule.mode"] as? String, "stage")
        // An existing schedule keeps its mode untouched.
        var b = base(); b.scheduleCron = "x"; b.scheduleMode = "stage"
        var e = b; e.scheduleCron = "y"
        XCTAssertNil(AgentEditorFields.patch(from: b, to: e)["properties.schedule.mode"])
    }

    func testGateWithoutGoalSendsAnEmptyGoalSoGoExplainsTheProblem() {
        var d = base(); d.outcomeGate = ".commandem/gates/x.json"
        let p = AgentEditorFields.patch(from: base(), to: d)
        XCTAssertEqual(p["properties.outcome.goal"] as? String, "")
    }

    func testDirtyRevertAndSaveGating() {
        let m = AgentEditorModel()
        m.seedLoaded(base(), slug: "reviewer")
        XCTAssertFalse(m.isDirty)
        XCTAssertFalse(m.canSave)
        m.draft.description = "changed"
        XCTAssertTrue(m.isDirty)
        XCTAssertFalse(m.canSave, "no verdict from Go yet: never saveable")
        var ok = AgentSetResult(); ok.valid = true; ok.changed = true
        m.seedLoaded(base(), slug: "reviewer", draft: { var d = base(); d.description = "changed"; return d }(), verdict: ok)
        XCTAssertTrue(m.canSave)
        var bad = AgentSetResult(); bad.valid = false; bad.error = "nope"
        m.seedLoaded(base(), slug: "reviewer", draft: { var d = base(); d.description = "changed"; return d }(), verdict: bad)
        XCTAssertFalse(m.canSave, "a draft Go refused cannot be saved")
        m.revert()
        XCTAssertFalse(m.isDirty)
        XCTAssertEqual(m.draftKey, "", "a clean draft has nothing to validate")
    }

    func testPatchJSONIsStableAndSorted() throws {
        let m = AgentEditorModel()
        var d = base(); d.description = "x"; d.name = "N"
        m.seedLoaded(base(), slug: "reviewer", draft: d)
        let json = try XCTUnwrap(m.patchJSON)
        XCTAssertEqual(json, #"{"description":"x","name":"N"}"#)
    }

    func testSourceFieldsDecodeTolerantly() throws {
        let json = """
        {"name":"R","description":"d","system":"s","model.id":"m","tools.allow":["read"],
         "permissions.allow_web":true,"properties.outcome.goal":"g",
         "mcp_servers":[{"name":"commandem","commandem":true},{"name":"x","url":"https://e"}],
         "future_key":1}
        """
        let f = try JSONDecoder().decode(AgentEditorFields.self, from: json.data(using: .utf8)!)
        XCTAssertEqual(f.modelID, "m")
        XCTAssertEqual(f.toolsAllow, ["read"])
        XCTAssertTrue(f.allowWeb)
        XCTAssertEqual(f.outcomeGoal, "g")
        XCTAssertEqual(f.mcpServers.map(\.name), ["commandem", "x"])
        XCTAssertEqual(f.scheduleCron, "", "absent keys decode to empty, never fail")
        let empty = try JSONDecoder().decode(AgentEditorFields.self, from: "{}".data(using: .utf8)!)
        XCTAssertEqual(empty, AgentEditorFields())
    }

    func testSetVerdictDecodesAndMapsToTheSharedStatus() throws {
        let valid = try JSONDecoder().decode(AgentSetResult.self, from: #"{"set":{"slug":"a","valid":true,"changed":true}}"#
            .data(using: .utf8)!.wrappedSet())
        XCTAssertEqual(valid.status, .ready(checks: ["schema", "fleet policy"]))
        let notSetUp = try JSONDecoder().decode(AgentSetResult.self, from: #"{"set":{"slug":"a","valid":true,"outcome_check":"not_set_up","next_step":"n","gate":{"path":"g","missing":true}}}"#
            .data(using: .utf8)!.wrappedSet())
        XCTAssertEqual(notSetUp.status, .outcomeNotSetUp(nextStep: "n"))
        let invalid = try JSONDecoder().decode(AgentSetResult.self, from: #"{"set":{"slug":"a","valid":false,"error":"unknown agent capability \"x\""}}"#
            .data(using: .utf8)!.wrappedSet())
        XCTAssertEqual(invalid.status, .invalid("unknown agent capability \"x\""))
    }

    func testCapabilityToggleKeepsOrderAndUnknownEntries() {
        let list = ["read", "Bash(go test:*)"]
        XCTAssertEqual(AgentBuilderEditorView.setting("grep", on: true, in: list), ["read", "grep", "Bash(go test:*)"])
        XCTAssertEqual(AgentBuilderEditorView.setting("read", on: false, in: list), ["Bash(go test:*)"])
        XCTAssertEqual(AgentBuilderEditorView.setting("bash", on: true, in: ["web_search", "read"]), ["read", "bash", "web_search"])
    }

    func testMCPServersAreSummarizedAsReadOnly() {
        XCTAssertTrue(AgentBuilderEditorView.mcpSummary([]).contains("not editable here"))
        let s = AgentBuilderEditorView.mcpSummary([.init(name: "commandem", commandem: true), .init(name: "x", url: "https://e")])
        XCTAssertTrue(s.contains("commandem (Commandem)") && s.contains("x (https://e)"))
    }
}

private extension Data {
    /// The tests above decode the inner `set` object the way the model does.
    func wrappedSet() -> Data {
        guard let obj = try? JSONSerialization.jsonObject(with: self) as? [String: Any],
              let inner = obj["set"], let d = try? JSONSerialization.data(withJSONObject: inner) else { return self }
        return d
    }
}
