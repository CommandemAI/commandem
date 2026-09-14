import XCTest
@testable import CommandemMenuBar

final class CommitteeAuditPanelTests: XCTestCase {
    func testArgumentsAreDeterministicAndDryRunByDefault() {
        let args = CommitteeAuditPanel.arguments(
            project: "Commandem", judges: ["local", "claude"], question: "  check races  ",
            execute: false)
        XCTAssertEqual(args, ["audit", "Commandem", "--judges", "claude,local",
                              "--question", "check races"])
        XCTAssertFalse(args.contains("--execute"))
    }

    func testExecuteAndEmptyQuestion() {
        let args = CommitteeAuditPanel.arguments(
            project: "API", judges: ["apple"], question: "  ", execute: true)
        XCTAssertEqual(args, ["audit", "API", "--judges", "apple", "--execute"])
    }
}
