import XCTest
@testable import CommandemMenuBar

/// Review and the Bridge read a receipt's stop reason through ReviewPlan.isFailure,
/// reasonLabel and receiptKnownBy. Trigger (Fable review, 2026-11-19): a real
/// gate-rejected receipt with no branch appeared in no Review section, and the
/// to-decide rows (all `blocked` or `sentinel`) showed raw wire words and no
/// evidence. The reason set mirrors DebriefDoc.reasonText and Go's stoppedBy.
final class ReceiptReasonVocabTests: XCTestCase {
    private func receipt(_ reason: String, branch: String? = nil, blockedNote: String? = nil,
                         knownBy: String? = "check ran once on the work") -> ReceiptJSON {
        let note = blockedNote.map { ",\"blocked_note\":\"\($0)\"" } ?? ""
        let known = knownBy.map { "\"\($0)\"" } ?? "null"
        let json = """
        {"project":"P","task":"t","kind":"autopilot","model":null,"reason":"\(reason)","turns":1,"cost_usd":null,
         "duration_s":1,"verify_fails":0,"run_id":"r1","branch":\(branch.map { "\"\($0)\"" } ?? "null"),"diff_stat":null,
         "verdict":{"trust":"unverified","trust_state":"declared_done","trust_label":"Claimed, not checked","known_by":\(known)},
         "finished_at":"2026-11-12T19:00:00Z"\(note)}
        """
        return try! JSONDecoder().decode(ReceiptJSON.self, from: Data(json.utf8))
    }

    func testGateOutcomesAreFailures() {
        for r in ["gate-rejected", "gate-vacuous", "gate-inconclusive", "gate-tampered"] {
            XCTAssertTrue(ReviewPlan.isFailure(r), r)
        }
        XCTAssertFalse(ReviewPlan.isFailure("sentinel"))
        XCTAssertFalse(ReviewPlan.isFailure("done"))
    }

    func testAGateRejectedRunWithoutABranchIsListedInReview() {
        let now = ISODateCache.parse("2026-11-12T20:00:00Z")!
        let sections = ReviewPlan.plan(input: ReviewInput(receipts: [receipt("gate-rejected")], pullRequests: [], decided: nil),
                                       scope: .all, now: now)
        XCTAssertEqual(sections.first { $0.section == .failedOrStopped }?.total, 1)
    }

    func testStopReasonsReadAsWords() {
        XCTAssertEqual(receipt("sentinel").reasonLabel, "agent reported done")
        XCTAssertEqual(receipt("blocked").reasonLabel, "agent stopped, blocked")
        XCTAssertEqual(receipt("gate-rejected").reasonLabel, "check failed")
        XCTAssertEqual(receipt("until").reasonLabel, "goal check passed")
    }

    func testAgentReportedDoneShowsTheTrustLabelAndHowItIsKnown() {
        let r = receipt("sentinel", branch: "agent/x")
        XCTAssertEqual(receiptDisplayLabel(r), "Claimed, not checked")
        XCTAssertEqual(receiptKnownBy(r), "check ran once on the work")
        XCTAssertFalse(receiptDisplayLabel(r).lowercased().contains("verified"))
    }

    func testBlockedNoteDecodes() {
        XCTAssertEqual(receipt("blocked", blockedNote: "the signing secret is not configured").blocked_note,
                       "the signing secret is not configured")
    }

    func testDecidedLineSaysItCountsByRunFinishTime() {
        XCTAssertEqual(ReviewPlan.decidedLine(ReviewDecided(period: "7 days", count: 9, merged: 6, rejected: 2, estimatedCostUSD: nil)),
                       "Runs from 7 days: 6 merged, 2 rejected, by run finish time")
    }
}
