import XCTest
@testable import CommandemMenuBar

/// Owner report: "the 'usage needs your attention' notice seems kinda
/// redundant if we have usage notices within the message input area."
/// `ChatPaneView.headerHasHeadroom` (pure, extracted like `rateLimitBanner`
/// above it) is the one place that redundancy is resolved: the header's
/// `.headroom` notice must suppress exactly when the composer's own
/// `ComposerWeeklyQuotaMeter` would show a value -- the SAME
/// `ComposerWeeklyQuotaPresentation.select` predicate the composer itself
/// gates rendering on, never a second, independently-maintained guess.
final class ChatPaneHeadroomSuppressionTests: XCTestCase {

    private func window(_ value: Double?, tag: String = "7d") -> ProviderQuotaWindow {
        .init(tag: tag, title: "Weekly (7d)", usedPercentage: value, status: "allowed",
              overage: false, stale: false, resetsAt: nil)
    }

    // MARK: headerHasHeadroom in isolation

    func testHeadroomShowsWhenComposerHasNoWeeklyQuotaToShow() {
        XCTAssertTrue(ChatPaneView.headerHasHeadroom(
            hasNonSilentRateLimit: true, quotaHoldActive: false, limitResumeActive: false,
            composerWeeklyQuotaVisible: false), "ORIGINAL_BEHAVIOR_PRESERVED")
    }

    func testHeadroomSuppressedWhenComposerAlreadyShowsWeeklyQuota() {
        XCTAssertFalse(ChatPaneView.headerHasHeadroom(
            hasNonSilentRateLimit: true, quotaHoldActive: false, limitResumeActive: false,
            composerWeeklyQuotaVisible: true), "NO_REDUNDANT_HEADER_NOTICE")
    }

    func testComposerSuppressionNeverResurrectsAHeadroomNoticeTheLegacyChainAlreadyMasked() {
        // The pre-existing quotaHold/limitResume exclusivity still wins even
        // when the composer itself shows nothing -- this change only adds a
        // new way to suppress, never a way to re-enable.
        XCTAssertFalse(ChatPaneView.headerHasHeadroom(
            hasNonSilentRateLimit: true, quotaHoldActive: true, limitResumeActive: false,
            composerWeeklyQuotaVisible: false))
        XCTAssertFalse(ChatPaneView.headerHasHeadroom(
            hasNonSilentRateLimit: true, quotaHoldActive: false, limitResumeActive: true,
            composerWeeklyQuotaVisible: false))
    }

    func testNoHeadroomSignalAtAllStaysSuppressedRegardlessOfComposerState() {
        for composerVisible in [false, true] {
            XCTAssertFalse(ChatPaneView.headerHasHeadroom(
                hasNonSilentRateLimit: false, quotaHoldActive: false, limitResumeActive: false,
                composerWeeklyQuotaVisible: composerVisible))
        }
    }

    // MARK: Cannot-disagree integration with the composer's own predicate.
    //
    // This drives `ComposerWeeklyQuotaPresentation.select` -- the exact
    // function `ComposerWeeklyQuotaMeter.body` renders on -- through
    // realistic window shapes and feeds its `!= nil` result straight into
    // `headerHasHeadroom`, proving the two surfaces share one source of
    // truth rather than two independently-maintained conditions that could
    // drift apart.

    func testClaudeWeeklyPercentageVisibleInComposerSuppressesHeaderHeadroom() {
        let claudeWindows = [window(42)]
        let composerVisible = ComposerWeeklyQuotaPresentation.select(
            agent: "claude", claudeWindows: claudeWindows, codexWindows: [],
            hasCodexReport: false) != nil
        XCTAssertTrue(composerVisible, "COMPOSER_PREDICATE_ADMISSION")
        XCTAssertFalse(ChatPaneView.headerHasHeadroom(
            hasNonSilentRateLimit: true, quotaHoldActive: false, limitResumeActive: false,
            composerWeeklyQuotaVisible: composerVisible))
    }

    func testUnsupportedAgentNeverVisibleInComposerLeavesHeaderHeadroomEligible() {
        // gemini/antigravity/local never get a composer meter (Meter.select
        // returns nil for them); headroom must stay reachable there.
        let composerVisible = ComposerWeeklyQuotaPresentation.select(
            agent: "gemini", claudeWindows: [window(99)], codexWindows: [window(99)],
            hasCodexReport: true) != nil
        XCTAssertFalse(composerVisible, "COMPOSER_PREDICATE_ADMISSION")
        XCTAssertTrue(ChatPaneView.headerHasHeadroom(
            hasNonSilentRateLimit: true, quotaHoldActive: false, limitResumeActive: false,
            composerWeeklyQuotaVisible: composerVisible))
    }

    func testCodexWithNoWeeklyWindowYetLeavesHeaderHeadroomEligible() {
        // Meter.select returns nil for codex until a 7d window actually
        // exists (even with a report already received) -- same here.
        let composerVisible = ComposerWeeklyQuotaPresentation.select(
            agent: "codex", claudeWindows: [], codexWindows: [window(10, tag: "5h")],
            hasCodexReport: true) != nil
        XCTAssertFalse(composerVisible, "COMPOSER_PREDICATE_ADMISSION")
        XCTAssertTrue(ChatPaneView.headerHasHeadroom(
            hasNonSilentRateLimit: true, quotaHoldActive: false, limitResumeActive: false,
            composerWeeklyQuotaVisible: composerVisible))
    }
}
