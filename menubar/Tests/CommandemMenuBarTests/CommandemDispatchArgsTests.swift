import XCTest
@testable import CommandemMenuBar

// B5: pin the argv for the highest-stakes dispatches. These are
// fire-and-forget (no stdout capture), so a typo'd verb or a misordered
// flag fails silently. snooze's `--for` and approve-tool's decision MUST
// precede their positional (stdlib flag-before-positional quirk).
final class CommandemDispatchArgsTests: XCTestCase {
    func testAckArgs() {
        XCTAssertEqual(CommandemDispatch.ackArgs(project: "P", clear: false), ["ack", "P"])
        XCTAssertEqual(CommandemDispatch.ackArgs(project: "P", clear: true), ["ack", "P", "--clear"])
    }

    func testSnoozeArgsOrdering() {
        // --for MUST come before the positional project.
        XCTAssertEqual(
            CommandemDispatch.snoozeArgs(project: "P", duration: "2h", clear: false),
            ["snooze", "--for", "2h", "P"])
        XCTAssertEqual(
            CommandemDispatch.snoozeArgs(project: "P", duration: "", clear: true),
            ["snooze", "P", "--clear"])
    }

    func testApproveToolArgs() {
        XCTAssertEqual(CommandemDispatch.approveToolArgs(id: "tu1", allow: true),
                       ["approve-tool", "--allow", "--source", "macos_app", "tu1"])
        XCTAssertEqual(CommandemDispatch.approveToolArgs(id: "tu1", allow: false),
                       ["approve-tool", "--deny", "--source", "macos_app", "tu1"])
    }

    func testApproveRunArgs() {
        XCTAssertEqual(CommandemDispatch.approveRunArgs(runID: "run-1"),
                       ["approve", "--run", "run-1"])
    }

    func testGroupArgs() {
        XCTAssertEqual(CommandemDispatch.groupArgs(add: true, group: "G", project: "P"),
                       ["group", "add", "G", "P"])
        XCTAssertEqual(CommandemDispatch.groupArgs(add: false, group: "G", project: "P"),
                       ["group", "rm", "G", "P"])
    }
}
