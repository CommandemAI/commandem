import XCTest
@testable import Commandem

// Needs you rows carry their decision inline: Approve is one tap, Deny, Stop,
// Open and Ack/Snooze sit on the row. Ranking stays in Go; these tests cover
// only which inline actions a row offers and how they dispatch.
final class MobileNeedsYouActionsTests: XCTestCase {
    private func project(_ name: String, reason: String? = "stalled") -> NeedsYouRow {
        let p = Project(name: name, workingDir: nil, bucket: "attention", summary: "s", tags: nil,
                        suggest: nil, gitBranch: nil, gitDirty: nil, gitAhead: nil, gitBehind: nil)
        return NeedsYouRow(source: .project(p), urgency: 50)
    }

    private func run(_ id: String, project: String, phase: String) -> WebRun {
        WebRun(runID: id, project: project, task: "t", phase: phase, kind: nil, err: nil,
               outTokens: nil, startedAt: nil, live: nil)
    }

    func testToolApprovalIsOneTapApproveThenDeny() {
        let row = NeedsYouRow(source: .approval(DemoData.approvals[0]), urgency: 100)
        XCTAssertEqual(row.actions(inFlight: []), [.approve, .deny])
    }

    func testActionablePlanIsApproveThenDeny() {
        let plan = DemoData.inbox.first { $0.kind == "plan" }!
        let row = NeedsYouRow(source: .inbox(plan), urgency: 70)
        XCTAssertEqual(row.actions(inFlight: []), [.approve, .deny])
    }

    func testReviewItemOnlyOpens() {
        let review = DemoData.inbox.first { $0.kind == "review" }!
        XCTAssertEqual(NeedsYouRow(source: .inbox(review), urgency: 60).actions(inFlight: []), [.open])
    }

    func testProjectRowOffersOpenAckSnooze() {
        XCTAssertEqual(project("a").actions(inFlight: []), [.open, .ack, .snooze])
    }

    func testProjectWithLiveRunAlsoOffersStopFirst() {
        let runs = [run("r1", project: "a", phase: "executing")]
        XCTAssertEqual(project("a").actions(inFlight: runs), [.stop, .open, .ack, .snooze])
        XCTAssertEqual(project("a").stoppableRun(in: runs)?.runID, "r1")
    }

    func testFinishedOrOtherProjectRunsDoNotOfferStop() {
        let runs = [run("r1", project: "a", phase: "done"), run("r2", project: "b", phase: "executing")]
        XCTAssertEqual(project("a").actions(inFlight: runs), [.open, .ack, .snooze])
        XCTAssertNil(project("a").stoppableRun(in: runs))
    }

    func testDispatchVerbsUseExistingEndpoints() {
        XCTAssertEqual(NeedsYouAction.stop.dispatchVerb, "kill")
        XCTAssertEqual(NeedsYouAction.open.dispatchVerb, "open")
        XCTAssertEqual(NeedsYouAction.ack.dispatchVerb, "ack")
        XCTAssertEqual(NeedsYouAction.snooze.dispatchVerb, "snooze")
        XCTAssertNil(NeedsYouAction.approve.dispatchVerb)
    }
}
