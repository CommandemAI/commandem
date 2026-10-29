import XCTest
@testable import CommandemMenuBar

/// The BLANK-transcript detector (owner report 2026-10-29: "the chat pane
/// sometimes goes blank briefly and then comes back", intermittent, not on
/// every send). Nobody could name the mechanism because nothing recorded
/// WHICH frame went blank -- RenderWatch.noteBlankTranscript exists to name
/// it next time. These pin the PURE decision/line-building logic the same
/// way RenderWatchHangTests pins `shouldReportHang`/`shouldRecover`: no
/// lock, no dispatch, no filesystem, so the test needs neither
/// `RenderWatch.start()` nor a live app.
final class BlankTranscriptDetectorTests: XCTestCase {

    // MARK: - shouldFireBlank

    /// RED-before/GREEN-after shape: an empty-transcript-with-messages frame
    /// (the owner's reported symptom) must fire.
    func testFiresOnEmptyTranscriptWithMessages() {
        XCTAssertTrue(RenderWatch.shouldFireBlank(
            sessionHasMessages: true, renderedCount: 0,
            lastFireAt: nil, now: Date()),
            "a session with messages rendering zero rows is exactly the reported symptom")
    }

    /// A brand-new, genuinely empty session rendering zero rows is NORMAL
    /// (nothing to show), not a blank flash -- must stay silent.
    func testStaysSilentOnGenuinelyEmptySession() {
        XCTAssertFalse(RenderWatch.shouldFireBlank(
            sessionHasMessages: false, renderedCount: 0,
            lastFireAt: nil, now: Date()),
            "an empty session has nothing to show; rendering nothing is correct, not a bug")
    }

    /// The ordinary, healthy state (messages exist and some are rendered)
    /// must stay silent.
    func testStaysSilentOnNormalRenderedState() {
        XCTAssertFalse(RenderWatch.shouldFireBlank(
            sessionHasMessages: true, renderedCount: 6,
            lastFireAt: nil, now: Date()),
            "messages present and rendered is the normal case")
    }

    /// Rate limit: a second blank frame inside the window must not re-fire
    /// (the exact spam the HOST-reassign tally already had to guard
    /// against) -- but once the window elapses, it must fire again (a
    /// SECOND genuine episode is not the same episode).
    func testRateLimited() {
        let t0 = Date()
        XCTAssertTrue(RenderWatch.shouldFireBlank(
            sessionHasMessages: true, renderedCount: 0, lastFireAt: nil, now: t0))
        XCTAssertFalse(RenderWatch.shouldFireBlank(
            sessionHasMessages: true, renderedCount: 0,
            lastFireAt: t0, now: t0.addingTimeInterval(1)),
            "a second blank frame inside the rate-limit window must not re-fire")
        XCTAssertTrue(RenderWatch.shouldFireBlank(
            sessionHasMessages: true, renderedCount: 0,
            lastFireAt: t0, now: t0.addingTimeInterval(RenderWatch.blankFireMinInterval + 0.1)),
            "a NEW episode past the rate-limit window must fire again")
    }

    // MARK: - blankTranscriptLine

    func testLineNamesPaneAndContext() {
        let line = RenderWatch.blankTranscriptLine(
            pane: "ChatTranscript[Commandem]", recentHosts: ["composerBar[canSend]"],
            sentRecently: true)
        XCTAssertEqual(line,
            "BLANK pane=ChatTranscript[Commandem] recentHosts=composerBar[canSend] sentRecently=yes")
    }

    func testLineReportsNoneAndNoCleanly() {
        let line = RenderWatch.blankTranscriptLine(
            pane: "ChatTranscript[Commandem]", recentHosts: [], sentRecently: false)
        XCTAssertEqual(line, "BLANK pane=ChatTranscript[Commandem] recentHosts=none sentRecently=no")
    }

    // MARK: - sentWithin (the "did a send just happen" context field)

    func testSentWithinTrueJustAfterASend() {
        let sentAt = Date()
        XCTAssertTrue(RenderWatch.sentWithin(lastSendAt: sentAt,
                                             now: sentAt.addingTimeInterval(1.5), seconds: 2))
    }

    func testSentWithinFalsePastTheWindow() {
        let sentAt = Date()
        XCTAssertFalse(RenderWatch.sentWithin(lastSendAt: sentAt,
                                              now: sentAt.addingTimeInterval(2.5), seconds: 2))
    }

    func testSentWithinFalseWithNoRecordedSend() {
        XCTAssertFalse(RenderWatch.sentWithin(lastSendAt: nil, now: Date(), seconds: 2))
    }
}
