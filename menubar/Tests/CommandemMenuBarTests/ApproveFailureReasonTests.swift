import XCTest
@testable import CommandemMenuBar

// 2026-09-25 owner report: approving from the app "usually just says
// they're already executing". The flash showed the FIRST line of combined
// output, which for approve is always the stdout progress line. These use
// the real failure transcripts from that night.
final class ApproveFailureReasonTests: XCTestCase {
    private func combined(_ stderrTail: String) -> String {
        """
        commandem: executing run 1790344901-331dd176754e (Commandem, write permission)...
        commandem: approved 0, failed 1.
        commandem: run 1790344901-331dd176754e: executing in isolated worktree /tmp/x (branch polaris/approve-x)
        policy: floor lifted: "git push" is PERMITTED by unsafe_allow (global policy)
        \(stderrTail)
        """
    }

    func testSessionLimitReasonIsShownNotTheProgressLine() {
        let r = CommandemModel.approveFailureReason(combined(
            "commandem: run 1790344901-331dd176754e failed: claude (default) failed: You've hit your session limit · resets 1pm (America/New_York)"))
        XCTAssertTrue(r.hasPrefix("claude (default) failed: You've hit your session limit"), r)
        XCTAssertFalse(r.contains("executing run"))
    }

    func testBudgetCapReason() {
        let r = CommandemModel.approveFailureReason(combined(
            "commandem: run 1790337872-bc913bb5dfeb failed: claude (acceptEdits) failed: Reached maximum budget ($5)"))
        XCTAssertEqual(r, "claude (acceptEdits) failed: Reached maximum budget ($5)")
    }

    func testVerifyFailureKeepsOnlyItsFirstLine() {
        let r = CommandemModel.approveFailureReason(combined(
            "commandem: run 1790301144-20d1154e0fe1 failed: verify failed: exit status 1: testing: warning: no tests to run\nPASS\nok  \tgithub.com/x/internal/llm\t0.008s [no tests to run]"))
        XCTAssertEqual(r, "verify failed: exit status 1: testing: warning: no tests to run")
    }

    func testRefusedRunFallsBackToTheDiagnostic() {
        let r = CommandemModel.approveFailureReason(
            "commandem: run 1790301165-7a0f81dfd85b is \"executing\", not 'awaiting-approval' - refused.")
        XCTAssertEqual(r, "run 1790301165-7a0f81dfd85b is \"executing\", not 'awaiting-approval' - refused.")
    }
}
