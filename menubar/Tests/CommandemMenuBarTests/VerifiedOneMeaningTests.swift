import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Branch audit 2026-11-13: after the Mission card and receipt rows moved to
/// Go's one rule, the word still reached the owner from weaker evidence on
/// Week ("Verified by receipt" plus a green seal for any linked run), the
/// Overview tiles (a work-only outcome gate) and chat checks (a
/// discriminating pass read "Unverified"). These pin each surface to the
/// trust fields Go sends.
final class VerifiedOneMeaningTests: XCTestCase {
    private let unproven = "Check passed, not shown to discriminate"

    private func review(status: String, receipt: String?) throws -> CommandemWeek.Review {
        let r = receipt.map { ",\"receipt\":" + $0 } ?? ""
        return try JSONDecoder().decode(CommandemWeek.Review.self, from: Data(
            "{\"ref\":\"P@m-1\",\"project\":\"P\",\"mission\":1,\"title\":\"T\",\"status\":\"\(status)\"\(r)}".utf8))
    }

    private func weekReceipt(_ trust: String) -> String {
        "{\"project\":\"P\",\"task\":\"t\",\"kind\":\"autopilot\",\"reason\":\"verified\",\"run_id\":\"r-1\",\"graded\":\"pass\",\"finished_at\":\"2026-11-13T00:00:00Z\"\(trust)}"
    }

    // Week: the frozen status "verified" is a linked run, not a grade.
    func testWeekLinkedRunShowsItsRealTrustState() throws {
        let item = try review(status: WeekReviewStatusVocab.linkedRun.rawValue, receipt: weekReceipt(
            ",\"trust\":\"unverified\",\"trust_state\":\"check_passed_unproven\",\"trust_label\":\"\(unproven)\",\"known_by\":\"project tests, run r-1: passed on the work arm\""))
        let shown = WeekReviewPresentation.display(item)
        XCTAssertTrue(shown.detail.hasPrefix(unproven), shown.detail)
        XCTAssertFalse(shown.detail.lowercased().contains("verified"), shown.detail)
        XCTAssertNotEqual(shown.icon, "checkmark.seal.fill", "an unproven pass must not draw the verified seal")
        XCTAssertNotEqual(shown.color, StatusPalette.good)
        XCTAssertTrue(shown.help.contains("How it is known: project tests, run r-1"), shown.help)
    }

    func testWeekLinkedRunVerifiedByCheckDrawsTheSeal() throws {
        let item = try review(status: WeekReviewStatusVocab.linkedRun.rawValue, receipt: weekReceipt(
            ",\"trust\":\"verified\",\"trust_state\":\"verified\",\"trust_label\":\"Verified by check\",\"known_by\":\"k\""))
        let shown = WeekReviewPresentation.display(item)
        XCTAssertTrue(shown.detail.hasPrefix("Verified by check"), shown.detail)
        XCTAssertEqual(shown.icon, "checkmark.seal.fill")
        XCTAssertEqual(shown.color, StatusPalette.good)
    }

    // An older CLI: a linked run with no trust state says so. `graded: pass`
    // on the receipt must not be read as a grade.
    func testWeekLinkedRunWithoutTrustStateIsNotGuessed() throws {
        let item = try review(status: WeekReviewStatusVocab.linkedRun.rawValue, receipt: weekReceipt(""))
        let shown = WeekReviewPresentation.display(item)
        XCTAssertTrue(shown.detail.hasPrefix(ReceiptTrustFallback.label), shown.detail)
        XCTAssertFalse(shown.detail.lowercased().contains("verified"))
        XCTAssertNotEqual(shown.icon, "checkmark.seal.fill")
        XCTAssertEqual(WeekReviewPresentation.display(try review(status: "unverified", receipt: nil)).warn, true)
        XCTAssertEqual(WeekReviewPresentation.display(try review(status: "a_future_status", receipt: nil)).icon, "circle.dashed")
    }

    func testWeekReviewStatusVocabMatchesContract() throws {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().appendingPathComponent("contract/vocab.json")
        struct V: Decodable { let week_review_statuses: [String] }
        let v = try JSONDecoder().decode(V.self, from: Data(contentsOf: url))
        XCTAssertEqual(Set(WeekReviewStatusVocab.allCases.map(\.rawValue)), Set(v.week_review_statuses))
    }

    // Overview: the frozen verdict outcome "verified" (a gate that passed on
    // the work only) is not the Verified bucket unless Go's state says so.
    private func overviewReceipt(_ verdict: String) throws -> OverviewReceipt {
        try JSONDecoder().decode(OverviewReceipt.self, from: Data(
            "{\"project\":\"P\",\"task\":\"t\",\"reason\":\"done\",\"run_id\":\"r-1\",\"finished_at\":\"2026-11-13T00:00:00Z\",\"verdict\":\(verdict)}".utf8))
    }

    func testOverviewWorkOnlyGateIsNotTheVerifiedBucket() throws {
        let workOnly = try overviewReceipt(
            "{\"outcome\":\"verified\",\"gate_state\":\"passed\",\"gate_source\":\"outcome_gate\",\"trust_state\":\"check_passed_unproven\",\"trust_label\":\"\(unproven)\",\"known_by\":\"outcome gate g, run r-1: passed on the work arm\"}")
        XCTAssertEqual(workOnly.outcome, .unverified)
        XCTAssertEqual(workOnly.outcomeNote?.hasPrefix(unproven), true)
        XCTAssertEqual(workOnly.outcomeNote?.contains("How it is known: outcome gate g"), true)

        let real = try overviewReceipt(
            "{\"outcome\":\"verified\",\"gate_state\":\"passed\",\"gate_source\":\"outcome_gate\",\"trust_state\":\"verified\",\"trust_label\":\"Verified by check\",\"known_by\":\"k\"}")
        XCTAssertEqual(real.outcome, .verified)

        // An older CLI: the frozen word with nothing behind it is Unverified.
        let old = try overviewReceipt("{\"outcome\":\"verified\",\"gate_state\":\"passed\",\"gate_source\":\"outcome_gate\"}")
        XCTAssertEqual(old.outcome, .unverified)
        XCTAssertEqual(old.outcomeNote, ReceiptTrustFallback.label)

        // The other buckets are untouched.
        let failed = try overviewReceipt("{\"outcome\":\"failed\",\"gate_state\":\"failed\",\"gate_source\":\"outcome_gate\",\"trust_state\":\"failed\",\"trust_label\":\"Check failed\"}")
        XCTAssertEqual(failed.outcome, .failed)
        XCTAssertFalse(OverviewJobCopy.help(.verified).lowercased().contains("outcome gate passed"))
    }

    // The receipt stop reason "verified" is never printed as the word.
    func testStopReasonVerifiedIsNotPrintedAsTheWord() throws {
        let r = try JSONDecoder().decode(ReceiptJSON.self, from: Data(
            "{\"project\":\"P\",\"task\":\"t\",\"kind\":\"autopilot\",\"reason\":\"verified\",\"finished_at\":\"2026-11-13T00:00:00Z\"}".utf8))
        XCTAssertEqual(r.reasonLabel, "verify command passed")
        XCTAssertFalse(receiptDisplayLabel(r).lowercased().contains("verified"))
    }

    // Chat checks: Go's trust label is the headline.
    func testChatCheckHeadlineIsGoTrustLabel() throws {
        let a = try JSONDecoder().decode(ChatCheckPresentation.Attempt.self, from: Data(
            "{\"id\":\"c-1\",\"status\":\"unverified\",\"reason\":\"passed a check nobody approved\",\"subject_kind\":\"chat\",\"trust_state\":\"verified\",\"trust_label\":\"Verified by check\",\"known_by\":\"outcome gate g, chat check c-1: failed on base 1a2b3c4, passed on work the chat candidate, check g\"}".utf8))
        XCTAssertEqual(ChatCheckPresentation.headline(status: a.status, trustLabel: a.shownTrustLabel(processOK: true)),
                       "Verified by check")
        // A verified label from a check process that failed is not shown.
        XCTAssertNil(a.shownTrustLabel(processOK: false))
        XCTAssertEqual(ChatCheckPresentation.headline(status: "inconclusive", trustLabel: nil), "No bound verdict")
        XCTAssertTrue(ChatCheckPresentation.message(reason: a.reason, knownBy: a.knownBy)
            .contains("How it is known: outcome gate g, chat check c-1: failed on base 1a2b3c4"))
        // An older CLI keeps the status wording.
        let old = try JSONDecoder().decode(ChatCheckPresentation.Attempt.self, from: Data(
            "{\"id\":\"c-1\",\"status\":\"unverified\",\"reason\":\"r\",\"subject_kind\":\"chat\"}".utf8))
        XCTAssertEqual(ChatCheckPresentation.headline(status: old.status, trustLabel: old.shownTrustLabel(processOK: true)), "Unverified")
        // A problem label is shown even when the process exited nonzero.
        let failed = try JSONDecoder().decode(ChatCheckPresentation.Attempt.self, from: Data(
            "{\"id\":\"c-1\",\"status\":\"failed\",\"reason\":\"r\",\"subject_kind\":\"chat\",\"trust_state\":\"failed\",\"trust_label\":\"Check failed\"}".utf8))
        XCTAssertEqual(failed.shownTrustLabel(processOK: false), "Check failed")
    }
}
