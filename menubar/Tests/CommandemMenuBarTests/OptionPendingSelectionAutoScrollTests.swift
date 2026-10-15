import XCTest
@testable import CommandemMenuBar

/// BUG 1 (owner report 2026-10-15, linked to bug 2): "options like this still
/// don't work when they're followed by text" / "more messages had appeared
/// below that assistant message" -- the owner ticked an options-multi box,
/// pressed "Use N selected", and nothing landed in the composer; they had to
/// copy/paste the option text by hand.
///
/// CONVICTED MECHANISM: both transcript renderers (AppKitTranscriptView's
/// `updateNSView`, and the SwiftUI path's `StreamScrollDriver`) auto-scroll
/// to follow new content whenever the reader was already pinned to the
/// bottom. The options block the owner was looking at WAS the newest message
/// when it rendered, so the very next message to land (subagent chatter
/// leaking into the main transcript was bug 2's mechanism; an ordinary
/// multi-step coordinator reply reproduces the same class) auto-scrolled the
/// viewport to follow it -- carrying the checkbox / "Use N selected" row out
/// from under the reader between the tick and the tap. The resulting click
/// lands on whatever now occupies that screen position, not the link: no
/// error, no composer text, no rebuild -- indistinguishable from a dead
/// button, and NOT reproducible as a pure NSAttributedString/NSLayoutManager
/// geometry test (OptionSendLinkGeometryTests' own equivalent probe with a
/// following message stays tight; the viewport, not the glyph geometry, is
/// what moves).
///
/// These pin the NEW gate (`TranscriptDoc.hasPendingOptionSelection`) both
/// auto-follow call sites now require before moving the reader's viewport on
/// ordinary activity. `firstPaint` (opening/navigating to the conversation)
/// is deliberately UNCHANGED -- only the "new activity arrived, follow it"
/// path is held while a selection is mid-decision.
final class OptionPendingSelectionAutoScrollTests: XCTestCase {

    override func setUp() {
        super.setUp()
        TranscriptDoc.clearOptionChecks()
    }

    override func tearDown() {
        TranscriptDoc.clearOptionChecks()
        super.tearDown()
    }

    func testNoPendingSelectionByDefault() {
        XCTAssertFalse(TranscriptDoc.hasPendingOptionSelection,
                       "a fresh session has no ticked-but-unsent option")
    }

    func testCheckingAnOptionMarksASelectionPending() {
        let id = TranscriptDoc.registerCopyPayload("Close the issues")
        TranscriptDoc.toggleOption(id)
        XCTAssertTrue(TranscriptDoc.hasPendingOptionSelection,
                      "a ticked, unsent option must block activity-driven auto-follow")
    }

    func testUncheckingTheLastOptionClearsPending() {
        let id = TranscriptDoc.registerCopyPayload("Close the issues")
        TranscriptDoc.toggleOption(id)   // check
        TranscriptDoc.toggleOption(id)   // uncheck
        XCTAssertFalse(TranscriptDoc.hasPendingOptionSelection,
                       "unchecking the only ticked option releases the auto-follow hold")
    }

    func testMultipleCheckedOptionsStillReportPending() {
        let a = TranscriptDoc.registerCopyPayload("Commit the deck fixes")
        let b = TranscriptDoc.registerCopyPayload("Mark LLC filing done")
        TranscriptDoc.toggleOption(a)
        TranscriptDoc.toggleOption(b)
        XCTAssertTrue(TranscriptDoc.hasPendingOptionSelection)
        TranscriptDoc.toggleOption(a)   // one of two unchecked
        XCTAssertTrue(TranscriptDoc.hasPendingOptionSelection,
                      "still pending while ANY option stays checked")
    }

    /// The real optionsend success path (what `clickedOnLink`'s "optionsend"
    /// case calls once copyToComposer fires) must release the hold -- so
    /// ordinary auto-follow resumes immediately after a successful send,
    /// never sticking the reader in place forever.
    func testSendingClearsPendingAndRestoresAutoFollow() {
        let id = TranscriptDoc.registerCopyPayload("Close the issues")
        TranscriptDoc.toggleOption(id)
        XCTAssertTrue(TranscriptDoc.hasPendingOptionSelection)
        TranscriptDoc.clearOptionChecks()   // what a successful optionsend does
        XCTAssertFalse(TranscriptDoc.hasPendingOptionSelection,
                       "a completed send must not leave the viewport stuck")
    }

    // MARK: - The exact gate expression each renderer evaluates

    /// Mirrors AppKitTranscriptView.updateNSView's auto-follow condition
    /// (`firstPaint || (activityChanged && autoScrollMode.followsActivity(...)
    /// && !TranscriptDoc.hasPendingOptionSelection)`), isolating just the
    /// activity-follow half (firstPaint is a separate, intentionally
    /// unconditional path -- opening a conversation must still land at the
    /// bottom even with a stale pending selection from a previous session).
    private func activityShouldFollow(mode: ChatAutoScrollMode, wasAtBottom: Bool) -> Bool {
        mode.followsActivity(wasAtBottom: wasAtBottom) && !TranscriptDoc.hasPendingOptionSelection
    }

    func testActivityFollowGateRedBeforeFix() {
        // RED (the bug, pre-fix): wasAtBottom + an activity-following mode
        // alone decided whether to scroll -- a pending selection had no say.
        // This assertion documents that `followsActivity` ALONE (the old,
        // sole condition) says yes here, which is exactly the owner's "it
        // moved the page out from under me" mechanism: mode.followsActivity
        // is true regardless of a pending pick.
        XCTAssertTrue(ChatAutoScrollMode.atBottomOnly.followsActivity(wasAtBottom: true),
                      "the mode alone follows at the bottom -- the gap the fix closes")
    }

    func testActivityFollowGateGreenAfterFix() {
        let id = TranscriptDoc.registerCopyPayload("Alpha")
        TranscriptDoc.toggleOption(id)
        XCTAssertFalse(activityShouldFollow(mode: .atBottomOnly, wasAtBottom: true),
                       "a pending selection must hold the viewport even though the reader "
                       + "was pinned to the bottom and the mode would otherwise follow")

        TranscriptDoc.clearOptionChecks()
        XCTAssertTrue(activityShouldFollow(mode: .atBottomOnly, wasAtBottom: true),
                      "once nothing is pending, ordinary auto-follow resumes")
    }
}
