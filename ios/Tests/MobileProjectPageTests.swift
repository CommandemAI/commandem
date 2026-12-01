import XCTest
@testable import Commandem

// Roadmap, Queue, Review and Diff are no longer root tabs; they live under
// the project page. These tests cover the page's sections and the project
// scoping of the payloads each section shows.
final class MobileProjectPageTests: XCTestCase {
    private func run(_ id: String, _ project: String) -> WebRun {
        WebRun(runID: id, project: project, task: "t", phase: "executing", kind: nil, err: nil,
               outTokens: nil, startedAt: nil, live: nil)
    }

    private func receipt(_ project: String?, branch: String?) -> Receipt {
        var object: [String: Any] = [:]
        if let project { object["project"] = project }
        if let branch { object["branch"] = branch }
        return try! JSONDecoder().decode(Receipt.self, from: JSONSerialization.data(withJSONObject: object))
    }

    func testPageSectionsAreThePlanQueueReviewDiffOrder() {
        XCTAssertEqual(MobileProjectSection.allCases.map(\.title), ["Plan", "Queue", "Review", "Diff"])
    }

    func testRunsAndReceiptsAreScopedToTheProject() {
        XCTAssertEqual(MobileProjectScope.runs([run("1", "a"), run("2", "b"), run("3", "a")], project: "a").map(\.runID),
                       ["1", "3"])
        let receipts = [receipt("a", branch: "x"), receipt("b", branch: "y"), receipt(nil, branch: "z")]
        XCTAssertEqual(MobileProjectScope.receipts(receipts, project: "a").count, 1)
    }

    func testDiffTargetsNeedABranchAndDeduplicate() {
        let receipts = [receipt("a", branch: "agent/one"), receipt("a", branch: nil),
                        receipt("a", branch: ""), receipt("a", branch: "agent/one"),
                        receipt("a", branch: "agent/two"), receipt("b", branch: "agent/other")]
        XCTAssertEqual(MobileProjectScope.diffTargets(receipts, project: "a").map(\.branch),
                       ["agent/one", "agent/two"])
    }

    func testReviewIsScopedToTheProject() {
        let approvals = DemoData.approvals  // one approval for "commandem"
        XCTAssertEqual(MobileProjectScope.approvals(approvals, project: "commandem").count, 1)
        XCTAssertTrue(MobileProjectScope.approvals(approvals, project: "other").isEmpty)
        let inbox = DemoData.inbox          // commandem, fable, gamesim
        XCTAssertEqual(MobileProjectScope.inbox(inbox, project: "fable").map(\.kind), ["plan"])
    }
}
