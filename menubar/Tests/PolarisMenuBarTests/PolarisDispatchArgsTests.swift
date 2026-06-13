import XCTest
@testable import PolarisMenuBar

// B5: pin the argv for the highest-stakes dispatches. These are
// fire-and-forget (no stdout capture), so a typo'd verb or a misordered
// flag fails silently. snooze's `--for` and approve-tool's decision MUST
// precede their positional (stdlib flag-before-positional quirk).
final class PolarisDispatchArgsTests: XCTestCase {
    func testAckArgs() {
        XCTAssertEqual(PolarisDispatch.ackArgs(project: "P", clear: false), ["ack", "P"])
        XCTAssertEqual(PolarisDispatch.ackArgs(project: "P", clear: true), ["ack", "P", "--clear"])
    }

    func testSnoozeArgsOrdering() {
        // --for MUST come before the positional project.
        XCTAssertEqual(
            PolarisDispatch.snoozeArgs(project: "P", duration: "2h", clear: false),
            ["snooze", "--for", "2h", "P"])
        XCTAssertEqual(
            PolarisDispatch.snoozeArgs(project: "P", duration: "", clear: true),
            ["snooze", "P", "--clear"])
    }

    func testApproveToolArgs() {
        XCTAssertEqual(PolarisDispatch.approveToolArgs(id: "tu1", allow: true),
                       ["approve-tool", "--allow", "tu1"])
        XCTAssertEqual(PolarisDispatch.approveToolArgs(id: "tu1", allow: false),
                       ["approve-tool", "--deny", "tu1"])
    }

    func testGroupArgs() {
        XCTAssertEqual(PolarisDispatch.groupArgs(add: true, group: "G", project: "P"),
                       ["group", "add", "G", "P"])
        XCTAssertEqual(PolarisDispatch.groupArgs(add: false, group: "G", project: "P"),
                       ["group", "rm", "G", "P"])
    }
}
