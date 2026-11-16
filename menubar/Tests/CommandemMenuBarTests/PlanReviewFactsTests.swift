import XCTest
@testable import CommandemMenuBar

// Owner complaint 2026-11-16: the plan review card did not say who asked or
// why, what the plan changes and costs, or let the owner edit or discard it.
final class PlanReviewFactsTests: XCTestCase {
    func testAskerUsesOnlyRecordedFacts() {
        var f = PlanReviewFacts()
        XCTAssertEqual(f.askerPhrase, "Asker not recorded")
        f.unattended = true
        XCTAssertEqual(f.askerPhrase, "Started by an unattended run")
        f.kind = "orchestrate"
        XCTAssertEqual(f.askerPhrase, "Started by an orchestrate run across projects")
        f.kind = nil; f.unattended = false; f.originSignal = "checks-failing"
        XCTAssertEqual(f.askerPhrase, "Started by automation reacting to checks failing")
        f.originSignal = nil; f.requestedBy = "owner"; f.requestedFrom = "Project7 chat"
        XCTAssertEqual(f.askerPhrase, "Asked by you from the Project7 chat")
    }

    func testWhyIsFirstSentenceCappedAndExpandable() {
        var f = PlanReviewFacts()
        f.task = "Fix the flaky sync test. Then also rework the whole runner."
        XCTAssertEqual(f.why, "Fix the flaky sync test.")
        XCTAssertTrue(f.whyHasMore)
        f.task = String(repeating: "word ", count: 80)
        XCTAssertLessThanOrEqual(f.why.count, PlanReviewFacts.whyCap + 1)
        XCTAssertTrue(f.why.hasSuffix("…"))
        f.task = "Short"
        XCTAssertFalse(f.whyHasMore)
    }

    func testCostSaysNoEstimateAndNeverInvents() {
        var f = PlanReviewFacts()
        XCTAssertTrue(f.touchLines.contains("Cost: No estimate"))
        XCTAssertTrue(f.touchLines.contains("Files: the plan does not name any"))
        f.tokens = 4_200
        XCTAssertTrue(f.touchLines.contains { $0.contains("No estimate for the run") && $0.contains("4.2k") })
        XCTAssertFalse(f.touchLines.joined().contains("$"))
    }

    func testFilesAreReadFromBackticksAndDeduplicated() {
        let plan = "1. Edit `internal/a/b.go:42` and `cmd/x.go`.\n2. Run `go test ./...` then `internal/a/b.go` again. Use `foo(bar)`."
        XCTAssertEqual(PlanReviewFacts.files(inPlan: plan), ["internal/a/b.go", "cmd/x.go"])
    }

    func testDecodesRunRecordAndStoredPreview() throws {
        let run = ##"{"run":{"run_id":"r","task":"T","agent":"claude","model":"opus","kind":"conduct","enqueued_at":"2026-11-16T14:05:00Z","in_tokens":10,"out_tokens":5,"posture":{"enforced_by":"tool floor"}}}"##
        let f = try XCTUnwrap(PlanReviewFacts.decode(run, project: "Project7", plan: ""))
        XCTAssertEqual(f.kind, "conduct"); XCTAssertEqual(f.tokens, 15); XCTAssertEqual(f.enforcedBy, "tool floor")
        XCTAssertNotNil(f.askedAt)
        let prev = ##"{"plan":{"project":"P","task":"T2","plan":"p","agent":"codex","created_at":"2026-11-16T14:05:00.123456Z"}}"##
        let g = try XCTUnwrap(PlanReviewFacts.decode(prev, project: "P", plan: "p"))
        XCTAssertEqual(g.agent, "codex"); XCTAssertEqual(g.task, "T2"); XCTAssertNotNil(g.askedAt)
        XCTAssertNil(PlanReviewFacts.decode("nope", project: nil, plan: ""))
    }

    func testEditDraftCarriesRequestAndPlanAndIsNotSent() {
        let d = PlanReviewFacts.editDraft(task: "Do X", plan: "# Plan\n1. a")
        XCTAssertTrue(d.contains("Do X")); XCTAssertTrue(d.contains("# Plan\n1. a"))
    }

    func testDecidedCardOffersNoActions() {
        let done = AgentPlanCard(runID: "r", task: "t", commandemPath: nil, initialPlan: "p",
                                 approval: PlanApprovalUI(canApprove: true, completed: true), onApprove: {})
        XCTAssertNotNil(done.decidedLine)
        let open = AgentPlanCard(runID: "r", task: "t", commandemPath: nil, initialPlan: "p",
                                 approval: PlanApprovalUI(canApprove: true), onApprove: {})
        XCTAssertNil(open.decidedLine)
        XCTAssertNotEqual(done, open, "approval state must reach the equatable card")
    }

    func testLeadingPlanHeadingIsStrippedAndOthersDemotedTwoLevels() {
        let md = PlanReviewFacts.cardMarkdown("# Plan\n\n## Changes\n1. a\n```\n# not a heading\n```\n### Deep")
        XCTAssertFalse(md.hasPrefix("# Plan"))
        XCTAssertTrue(md.contains("#### Changes"))
        XCTAssertTrue(md.contains("# not a heading"), "fenced code is untouched")
        XCTAssertTrue(md.contains("##### Deep"))
        XCTAssertEqual(PlanReviewFacts.cardMarkdown("## Proposed plan\ntext"), "text")
        XCTAssertTrue(PlanReviewFacts.cardMarkdown("# Retire polling\nx").hasPrefix("### Retire polling"))
    }

    func testRefusalsAreMappedOnlyFromKnownGoStrings() {
        XCTAssertTrue(PlanRefusal.explain("isolated worktree: git worktree add: exit 128 (retry with --in-place)").sentence
            .hasPrefix("Could not start: the isolated branch"))
        XCTAssertTrue(PlanRefusal.explain("plan revision changed; reload the stored plan before approving.").sentence.contains("changed"))
        XCTAssertTrue(PlanRefusal.explain("proj has failing checks: build").sentence.contains("failing checks"))
        let unknown = PlanRefusal.explain("weird provider outage")
        XCTAssertEqual(unknown.sentence, "Could not start: weird provider outage")
        XCTAssertFalse(unknown.known)
    }

    func testBannerDoesNotApproveWithoutReview() throws {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/CommandemMenuBar/CommandemWindow.swift")
        let src = try String(contentsOf: url, encoding: .utf8)
        let start = try XCTUnwrap(src.range(of: "Agent plan awaiting approval"))
        let banner = String(src[start.lowerBound...].prefix(1_200))
        XCTAssertFalse(banner.contains("approveAgentRun("), "the banner must open the review card, not approve with no plan revision")
        XCTAssertTrue(banner.contains("Review in Control"))
    }
}
