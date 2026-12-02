import XCTest
@testable import Commandem

// The Suggested row showed raw backticks. Inline code must render as code
// (monospace via the code presentation intent), with the backticks gone.
final class MobileInlineCodeTests: XCTestCase {
    func testBackticksBecomeCodeRuns() {
        let out = MobileInlineCode.attributed("review the PR, then `commandem next commandem`")
        XCTAssertEqual(String(out.characters), "review the PR, then commandem next commandem")
        let code = out.runs.filter { $0.inlinePresentationIntent?.contains(.code) == true }
        XCTAssertEqual(code.map { String(out[$0.range].characters) }, ["commandem next commandem"])
    }

    func testPlainTextAndUnbalancedTickPassThrough() {
        XCTAssertEqual(String(MobileInlineCode.attributed("investigate the failing check").characters),
                       "investigate the failing check")
        XCTAssertEqual(String(MobileInlineCode.attributed("odd ` tick").characters).contains("odd"), true)
    }
}
