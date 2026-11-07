import XCTest
@testable import CommandemMenuBar

final class AgentQueueReadHonestyTests: XCTestCase {
    func testOneMalformedRowCannotHideAwaitingApproval() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("audit-queue-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let cli = dir.appendingPathComponent("commandem-fixture")
        try Data("""
        #!/bin/sh
        cat <<'JSON'
        {"runs":[{"run_id":"approval-1","project":"fixture","task":"review me","phase":"awaiting-approval"},{"run_id":false}]}
        JSON
        """.utf8).write(to: cli)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: cli.path)
        let outcome = await CommandemAgentRuns.list(commandemPath: cli.path)
        let runs = outcome.runs ?? []
        XCTAssertTrue(outcome.error?.contains("incomplete") == true)
        XCTAssertEqual(runs.map(\.runID), ["approval-1"], "a malformed neighbor must not erase an owner approval")
        XCTAssertTrue(runs.first?.isAwaitingApproval == true)
    }
    func testFailedPollRetainsRowsAndDisclosesFailureThenRecovers() throws {
        var state = CommandemAgentRuns.ListState()
        let good = CommandemAgentRuns.outcome(ok: true, output: #"{"runs":[{"run_id":"approval-1","project":"fixture","task":"review me","phase":"awaiting-approval"}]}"#, detail: "")
        state.apply(good)
        XCTAssertEqual(state.runs.map(\.runID), ["approval-1"])
        for result in [CommandemAgentRuns.outcome(ok: false, output: "", detail: "timed out"),
                       CommandemAgentRuns.outcome(ok: true, output: "{}", detail: "")] {
            state.apply(result)
            XCTAssertEqual(state.runs.map(\.runID), ["approval-1"])
            XCTAssertTrue(state.error?.contains("last successful") == true)
        }
        state.apply(CommandemAgentRuns.outcome(ok: true, output: #"{"runs":[]}"#, detail: ""))
        XCTAssertTrue(state.runs.isEmpty)
        XCTAssertNil(state.error)
    }

    func testLegacyAndNullEmptyAreReadableButMalformedIsNotEmpty() {
        for text in ["[]", #"{"runs":null}"#] {
            let result = CommandemAgentRuns.outcome(ok: true, output: text, detail: "")
            XCTAssertEqual(result.runs, [])
            XCTAssertNil(result.error)
        }
        let result = CommandemAgentRuns.outcome(ok: true, output: "not json", detail: "")
        XCTAssertNil(result.runs)
        XCTAssertNotNil(result.error)
    }
}
