import XCTest
@testable import CommandemMenuBar

/// claude accepts --effort low|medium|high|xhigh|max (internal/agents.effortArgs).
/// The Swift side previously forwarded only low|medium|high, so choosing
/// Extra high or Ultracode silently ran at claude's default.
@MainActor
final class ClaudeEffortArgsTests: XCTestCase {
    private func args(_ effort: String) -> [String] {
        CommandemChat.launchArguments(project: "P", mode: "default", resume: nil,
                                      fork: false, model: "opus", effort: effort, agent: "claude")
    }

    func testEveryAcceptedClaudeEffortReachesTheCLI() {
        for e in ["low", "medium", "high", "xhigh", "max"] {
            let a = args(e)
            guard let i = a.firstIndex(of: "--effort") else {
                return XCTFail("effort \(e) was dropped; claude would run at its default")
            }
            XCTAssertEqual(a[i + 1], e, "effort \(e) must reach the CLI verbatim")
        }
    }

    func testDefaultPassesNoEffortFlag() {
        XCTAssertFalse(args("default").contains("--effort"))
        XCTAssertFalse(args("").contains("--effort"))
    }

    func testTheGuardWouldHaveCaughtTheOldBug() {
        // The regression, stated as data: the old allowlist omitted these two.
        let old = ["low", "medium", "high"]
        for e in ["xhigh", "max"] {
            XCTAssertFalse(old.contains(e), "precondition: \(e) was outside the old allowlist")
            XCTAssertTrue(args(e).contains("--effort"), "\(e) must now reach the CLI")
        }
    }
}
