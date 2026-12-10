import XCTest
@testable import CommandemMenuBar

final class TaskDoneEvidenceTests: XCTestCase {
    func testGradeOrderCheckThenOwnerThenJudge() {
        XCTAssertEqual(TaskDoneEvidence.pick(checkPassed: true, ownerAccepted: true, judged: true), .check)
        XCTAssertEqual(TaskDoneEvidence.pick(checkPassed: false, ownerAccepted: true, judged: true), .owner)
        XCTAssertEqual(TaskDoneEvidence.pick(checkPassed: false, ownerAccepted: false, judged: true), .judge)
        XCTAssertEqual(TaskDoneEvidence.pick(checkPassed: false, ownerAccepted: false, judged: false), .unrecorded)
    }
    func testLabelsHaveNoEmDash() {
        for g: TaskDoneGrade in [.check, .owner, .judge, .unrecorded] { XCTAssertFalse(g.label.contains("\u{2014}")) }
        XCTAssertEqual(TaskDoneGrade.unrecorded.label, "Done, how not recorded")
    }
    func testOnlyDoneTasksGetEvidence() {
        XCTAssertNil(TaskDoneEvidence.evidence(for: RoadmapTask(title: "t", done: false)))
        XCTAssertEqual(TaskDoneEvidence.evidence(for: RoadmapTask(title: "t", done: true))?.grade, .unrecorded)
    }
    func testOwnerStepClosedByAnswerIsOwnerAccepted() {
        let t = RoadmapTask(title: "t", done: true, closed_by: "answer")
        XCTAssertEqual(TaskDoneEvidence.evidence(for: t)?.grade, .owner)
    }
    func testCheckOutranksOwnerOnOneTask() {
        let t = RoadmapTask(title: "t", done: true, closed_by: "answer", grade: "check")
        XCTAssertEqual(TaskDoneEvidence.evidence(for: t)?.grade, .check)
    }
    func testReferenceFindsReceiptOrCommitOnly() {
        XCTAssertEqual(TaskDoneEvidence.reference(inNote: "run r-4f9a21c7 passed"), "r-4f9a21c7")
        XCTAssertEqual(TaskDoneEvidence.reference(inNote: "see commit 9c1e7ab."), "9c1e7ab")
        XCTAssertNil(TaskDoneEvidence.reference(inNote: "deadbeef is words; facade accepted"))
        XCTAssertNil(TaskDoneEvidence.reference(inNote: nil))
    }
}
