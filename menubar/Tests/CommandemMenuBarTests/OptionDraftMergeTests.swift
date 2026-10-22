import XCTest
@testable import CommandemMenuBar

/// OptionDraftMerge is the pure text-merge behind "live-populate the
/// composer while checking options-multi boxes" (owner, 2026-10-21:
/// "i select multiple options but they don't populate or stack in chat").
/// Every case here drives the merge directly, with no AppKit/SwiftUI
/// involved -- the live-click path (AppKitTranscriptView / TranscriptDocView
/// -> ChatPaneView.applyOptionsSelection) is covered separately by
/// OptionSendLiveProbe / SettledDocOptionChipClickTests.
final class OptionDraftMergeTests: XCTestCase {

    // MARK: - First checkbox: append, never clobber

    func testFirstCheckOnEmptyDraftWritesJustTheBlock() {
        let r = OptionDraftMerge.apply(draft: "", lastManaged: nil, selected: ["Alpha"])
        XCTAssertEqual(r.draft, "Alpha")
        XCTAssertEqual(r.managedBlock, "Alpha")
        XCTAssertFalse(r.editedExternally)
    }

    func testFirstCheckAppendsBelowExistingTypedTextUnchanged() {
        let r = OptionDraftMerge.apply(draft: "please review this", lastManaged: nil,
                                       selected: ["Alpha"])
        XCTAssertEqual(r.draft, "please review this\nAlpha")
    }

    func testFirstCheckOnDraftAlreadyEndingInNewlineDoesNotDoubleIt() {
        let r = OptionDraftMerge.apply(draft: "please review this\n", lastManaged: nil,
                                       selected: ["Alpha"])
        XCTAssertEqual(r.draft, "please review this\nAlpha")
    }

    func testCheckingWithNoSelectionAndNoExistingBlockIsANoOp() {
        let r = OptionDraftMerge.apply(draft: "some text", lastManaged: nil, selected: [])
        XCTAssertNil(r.draft)
        XCTAssertNil(r.managedBlock)
        XCTAssertFalse(r.editedExternally)
    }

    // MARK: - Second checkbox: update the SAME block in place, in order

    func testSecondCheckUpdatesBlockInPlacePreservingOrder() {
        let afterFirst = OptionDraftMerge.apply(draft: "", lastManaged: nil, selected: ["Alpha"])
        let afterSecond = OptionDraftMerge.apply(draft: afterFirst.draft!,
                                                 lastManaged: afterFirst.managedBlock,
                                                 selected: ["Alpha", "Beta"])
        XCTAssertEqual(afterSecond.draft, "Alpha\nBeta")
        XCTAssertEqual(afterSecond.managedBlock, "Alpha\nBeta")
    }

    func testBlockOrderMatchesSelectionOrderNotCheckOrder() {
        // The caller always hands over the block's own on-screen order
        // (checkedOptionTexts filters the block's original id order), so a
        // later-checked EARLIER row still sorts first.
        let r = OptionDraftMerge.apply(draft: "Beta", lastManaged: "Beta",
                                       selected: ["Alpha", "Beta"])
        XCTAssertEqual(r.draft, "Alpha\nBeta")
    }

    func testUpdateInPlacePreservesTextBeforeAndAfterTheBlock() {
        let draft = "pre-text\nAlpha\npost-text, unrelated"
        let r = OptionDraftMerge.apply(draft: draft, lastManaged: "Alpha",
                                       selected: ["Alpha", "Beta"])
        XCTAssertEqual(r.draft, "pre-text\nAlpha\nBeta\npost-text, unrelated")
    }

    // MARK: - Unchecking: shrink the block, or remove it entirely

    func testUncheckingOneOfTwoShrinksTheBlock() {
        let r = OptionDraftMerge.apply(draft: "Alpha\nBeta", lastManaged: "Alpha\nBeta",
                                       selected: ["Beta"])
        XCTAssertEqual(r.draft, "Beta")
        XCTAssertEqual(r.managedBlock, "Beta")
    }

    func testUncheckingTheLastBoxRemovesTheBlockEntirely() {
        let r = OptionDraftMerge.apply(draft: "Alpha", lastManaged: "Alpha", selected: [])
        XCTAssertEqual(r.draft, "")
        XCTAssertNil(r.managedBlock)
    }

    func testUncheckingTheLastBoxPreservesPrecedingTypedTextExactly() {
        // Deliberately NOT trimming the separator newline this file added --
        // see the comment in OptionDraftMerge.apply. A harmless blank line
        // may remain; the user's own text is never touched.
        let r = OptionDraftMerge.apply(draft: "please review this\nAlpha",
                                       lastManaged: "Alpha", selected: [])
        XCTAssertEqual(r.draft, "please review this\n")
        XCTAssertNil(r.managedBlock)
    }

    func testUncheckingTheLastBoxPreservesTrailingTypedTextExactly() {
        let r = OptionDraftMerge.apply(draft: "Alpha and then more notes",
                                       lastManaged: "Alpha", selected: [])
        XCTAssertEqual(r.draft, " and then more notes")
    }

    // MARK: - Hand-edited block: stop managing, never clobber

    func testHandEditedBlockStopsManagementAndReportsIt() {
        // The user tweaked "Alpha" to "Alpha!" by hand; the exact text this
        // last wrote is gone.
        let r = OptionDraftMerge.apply(draft: "Alpha!", lastManaged: "Alpha",
                                       selected: ["Alpha", "Beta"])
        XCTAssertNil(r.draft, "must leave the hand-edited draft untouched")
        XCTAssertNil(r.managedBlock, "management must stop, not reassert stale state")
        XCTAssertTrue(r.editedExternally)
    }

    func testHandEditedBlockFiresTheNoticeExactlyOnceNotOnEveryToggle() {
        let first = OptionDraftMerge.apply(draft: "Alpha!", lastManaged: "Alpha",
                                           selected: ["Alpha", "Beta"])
        XCTAssertTrue(first.editedExternally)
        // The caller stores `first.managedBlock` (nil) as the new
        // `lastManaged`. The NEXT toggle starts from "nothing managed yet"
        // and must not re-report the same edit.
        let second = OptionDraftMerge.apply(draft: "Alpha!", lastManaged: first.managedBlock,
                                            selected: ["Alpha", "Beta", "Gamma"])
        XCTAssertFalse(second.editedExternally)
        XCTAssertEqual(second.draft, "Alpha!\nAlpha\nBeta\nGamma")
    }

    func testFullyClearedDraftResetsSilentlyNotAsAnEdit() {
        // The common real case: the user sent the turn, which empties the
        // composer. Not a hand edit -- no notice, clean restart.
        let r = OptionDraftMerge.apply(draft: "", lastManaged: "Alpha\nBeta",
                                       selected: ["Alpha"])
        XCTAssertEqual(r.draft, "Alpha")
        XCTAssertEqual(r.managedBlock, "Alpha")
        XCTAssertFalse(r.editedExternally)
    }

    // MARK: - blockText

    func testBlockTextJoinsInOrderOneLinePerOption() {
        XCTAssertEqual(OptionDraftMerge.blockText(for: ["Alpha", "Beta", "Gamma"]),
                       "Alpha\nBeta\nGamma")
        XCTAssertEqual(OptionDraftMerge.blockText(for: []), "")
    }
}
