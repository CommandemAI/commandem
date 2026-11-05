import XCTest
@testable import CommandemMenuBar

final class AutomationsViewTests: XCTestCase {
    func testDecodePreservesAuthorityQuotaDependenciesAndHistoryRevision() throws {
        let data = Data(#"{"schema_version":1,"revision":"sha256:config","config_path":"/tmp/triggers.toml","arming":"user-started-watch","automations":[{"id":"a-1","name":"brief","revision":"sha256:rule","kind":"schedule","trigger":"@daily","condition":"scheduled occurrence becomes due","scope":"Commandem","owner":"ops","profile":"work","arming_state":"manual-arm","next_evaluation":"2026-09-24T00:00:00Z","effect":{"kind":"enqueue","authority":"stage-plan-only","task":"brief"},"depends_on":["health"],"fallback":"notify","warnings":["unknown fallback: notify"],"quota":{"relevant":true,"paused":true,"until":"2026-09-23T12:00:00Z","reason":"overage"}}],"history":[{"id":"ae-1","automation_id":"a-1","automation_name":"brief","revision":"sha256:rule","config_revision":"sha256:config","evaluated_at":"2026-09-23T09:00:00Z","project":"Commandem","status":"succeeded","reason":"schedule due","effect":"enqueue","authority":"stage-plan-only","owner":"ops","profile":"work","permission":"queue.plan","downstream_run":"run-1","open_replay":"commandem://replay/run-1"}]}"#.utf8)
        let index = try XCTUnwrap(AutomationsDoc.decode(data))
        XCTAssertEqual(index.schema_version, 1)
        XCTAssertEqual(index.automations.first?.effect.authority, "stage-plan-only")
        XCTAssertEqual(index.automations.first?.depends_on, ["health"])
        XCTAssertEqual(index.automations.first?.quota.paused, true)
        XCTAssertEqual(index.history.first?.revision, "sha256:rule")
        XCTAssertEqual(index.history.first?.config_revision, "sha256:config")
        XCTAssertEqual(index.history.first?.downstream_run, "run-1")
    }

    /// Captured from the installed CLI (`commandem automations --json`) with the
    /// config path generalised. Go marshals a nil slice as null, so a rule with
    /// no dependencies and no warnings carries `"depends_on":null,"warnings":null`.
    /// Before the tolerant decoder this whole payload failed and the pane read
    /// "Automations unavailable".
    func testDecodeRealCapturedPayloadWithNullSlices() throws {
        let data = Data(#"{"schema_version":1,"revision":"sha256:85650ce7622a27a5accf3b675a4db4ac4cffd064f59a3d3b8a58959551037925","config_path":"/tmp/triggers.toml","arming":"user-started-watch","automations":[{"id":"a-042456bf","name":"notify-all","revision":"sha256:85157e272238705d8603e83cccd18287078cf6692a8e39915a638ec3e03000ce","kind":"event","trigger":"attention","condition":"condition enters matching state","scope":"*","owner":"local-user","arming_state":"manual-arm","effect":{"kind":"notify","authority":"local-notification"},"depends_on":null,"retry_policy":"none (effects are never duplicated implicitly)","warnings":null,"quota":{"relevant":false,"paused":false}}],"history":[]}"#.utf8)
        let index = try XCTUnwrap(AutomationsDoc.decode(data))
        XCTAssertEqual(index.automations.count, 1)
        XCTAssertEqual(index.automations.first?.depends_on, [])
        XCTAssertEqual(index.automations.first?.warnings, [])
    }

    /// One malformed row costs one row, not the pane; null top-level arrays degrade to empty.
    func testOneBadRowDropsOnlyThatRow() throws {
        let good = #"{"id":"a-1","name":"ok","revision":"r","kind":"event","trigger":"attention","condition":"c","scope":"*","owner":"o","arming_state":"manual-arm","effect":{"kind":"notify","authority":"local-notification"},"depends_on":null,"warnings":null,"quota":{"relevant":false,"paused":false}}"#
        let bad = #"{"id":"a-2","name":"broken"}"#
        let data = Data(#"{"schema_version":1,"revision":"r","config_path":"/tmp/t.toml","arming":"x","automations":[\#(good),\#(bad)],"history":null}"#.utf8)
        let index = try XCTUnwrap(AutomationsDoc.decode(data))
        XCTAssertEqual(index.automations.map(\.id), ["a-1"])
        XCTAssertEqual(index.history.count, 0)
    }

    private static let goodRule = #"{"id":"a-1","name":"ok","revision":"r","kind":"event","trigger":"attention","condition":"c","scope":"*","owner":"o","arming_state":"manual-arm","effect":{"kind":"notify","authority":"local-notification"},"depends_on":null,"warnings":null,"quota":{"relevant":false,"paused":false}}"#
    private static func doc(automations: String, history: String) -> String {
        #"{"schema_version":1,"revision":"r","config_path":"/tmp/t.toml","arming":"x","automations":\#(automations),"history":\#(history)}"#
    }

    /// A dropped row must reach the view's state, not just stderr.
    func testDroppedCountsReachViewState() throws {
        let out = Self.doc(automations: "[\(Self.goodRule),{\"id\":\"bad\"}]",
                           history: #"[{"id":"h"},{"id":"h2"}]"#)
        let index = try XCTUnwrap(try? AutomationsDoc.outcome(forOutput: out).get())
        XCTAssertEqual(index.droppedAutomations, 1)
        XCTAssertEqual(index.droppedHistory, 2)
        XCTAssertEqual(index.unreadableNotice, "3 rows could not be read")
        XCTAssertNil(index.loadFailure, "one readable rule keeps the pane usable")
    }

    func testEveryRuleDroppedIsAnErrorNotEmpty() {
        let out = Self.doc(automations: #"[{"id":"bad"},{"id":"bad2"}]"#, history: "[]")
        switch AutomationsDoc.outcome(forOutput: out) {
        case .success: XCTFail("all rows dropped must not read as an empty, healthy list")
        case .failure(let e): XCTAssertTrue(e.text.contains("2 automation row"), e.text)
        }
    }

    func testGenuinelyEmptyIsStillEmptyAndQuiet() throws {
        let index = try XCTUnwrap(try? AutomationsDoc.outcome(forOutput: Self.doc(automations: "[]", history: "[]")).get())
        XCTAssertTrue(index.automations.isEmpty)
        XCTAssertNil(index.unreadableNotice)
    }

    /// Every key real Go can omit (`omitempty` strings) is absent here.
    func testDecodesWhenEveryGoOmittableKeyIsAbsent() throws {
        let hist = #"{"id":"h","automation_id":"a-1","automation_name":"ok","revision":"r","config_revision":"c","evaluated_at":"2026-01-01T00:00:00Z","status":"succeeded","reason":"","effect":"notify","authority":"local-notification","owner":"o","permission":"notification.local"}"#
        let index = try XCTUnwrap(try? AutomationsDoc.outcome(forOutput: Self.doc(automations: "[\(Self.goodRule)]", history: "[\(hist)]")).get())
        XCTAssertEqual(index.history.count, 1)
        XCTAssertNil(index.history.first?.project)
        XCTAssertNil(index.automations.first?.profile)
        XCTAssertEqual(index.unreadableNotice, nil)
    }
}
