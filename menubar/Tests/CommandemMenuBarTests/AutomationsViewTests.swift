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
}
