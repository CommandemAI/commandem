import XCTest
@testable import CommandemMenuBar

/// Explicit owner policy: usage headroom is not a pane notice. This exercises
/// the production eligibility function consumed by ChatPaneView's builder.
final class ChatHeadroomNoticePolicyTests: XCTestCase {
    func testAdvisoryHeadroomAloneNeverCreatesPaneNotice() {
        let input = ChatNoticeHeaderEligibility.Input(headroom: true)
        XCTAssertTrue(input.headroom, "Advisory condition must actually be delivered")
        XCTAssertFalse(ChatNoticeHeaderEligibility.legacySources(input).contains(.headroom),
            "Advisory headroom must be absent regardless of meter visibility or pane width")
    }

    func testPendingLimitResumeRemainsEligibleWithHeadroom() {
        let sources = ChatNoticeHeaderEligibility.legacySources(.init(
            limitResume: true, quotaHold: true, headroom: true))
        XCTAssertEqual(sources, [.limitResume])
    }

    func testActiveQuotaHoldRemainsEligibleWithHeadroom() {
        let sources = ChatNoticeHeaderEligibility.legacySources(.init(quotaHold: true, headroom: true))
        XCTAssertEqual(sources, [.quotaHold])
    }

    func testModelCapacityErrorKeepsItsRecoveryEligibility() {
        let message = "Selected model is at capacity. Please try a different model."
        XCTAssertTrue(ChatCapacityError.isModelCapacity(message))
        let sources = ChatNoticeHeaderEligibility.legacySources(.init(error: true, headroom: true))
        XCTAssertTrue(sources.contains(.error), "Model capacity must retain the production error/recovery source")
        // ChatPaneView maps this same .error plus classifier to .modelCapacity;
        // its classification/action construction is unchanged by the patch.
    }
}
