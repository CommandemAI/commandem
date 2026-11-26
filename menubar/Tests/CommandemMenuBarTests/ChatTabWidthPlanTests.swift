import AppKit
import XCTest
@testable import CommandemMenuBar

/// Trigger: owner screenshot 2026-10-31 -- five chat tabs ran off the right
/// edge of the strip with the trailing "+" button cut in half and no
/// overflow affordance, because `ChatTabBarRepresentable.sizeThatFits` gave
/// every chip its full intrinsic width inside a scroll view that never
/// shrank anything. `ChatTabWidthPlan.plan` is the pure allocation the fix
/// is built on (ChatTabBarLayout.swift). These cases pin its width-budget
/// contract; actual add-button visibility is exercised by the container
/// tests, because only the caller reserves the controls' space.
final class ChatTabWidthPlanTests: XCTestCase {
    private let spacing: CGFloat = 6

    func testFitsWhenNaturalWidthsAlreadyFit() {
        let result = ChatTabWidthPlan.plan(naturalWidths: [160, 170, 150], selectedIndex: 0,
                                            availableWidth: 600, spacing: spacing)
        XCTAssertEqual(result.widths, [160, 170, 150])
        XCTAssertFalse(result.overflowing)
    }

    func testFitsExactlyAtTheBoundaryIsNotOverflowing() {
        // 3 chips, natural total = 160+170+150 + 2*spacing(6) = 492.
        let result = ChatTabWidthPlan.plan(naturalWidths: [160, 170, 150], selectedIndex: nil,
                                            availableWidth: 492, spacing: spacing)
        XCTAssertEqual(result.widths, [160, 170, 150])
        XCTAssertFalse(result.overflowing)
    }

    func testMinimumWidthsThatExactlyFitDoNotRequireOverflowControls() {
        let result = ChatTabWidthPlan.plan(naturalWidths: [180, 180], selectedIndex: 0,
                                            availableWidth: ChatTabWidthPlan.defaultSelectedMinWidth + ChatTabWidthPlan.defaultMinWidth + spacing,
                                            spacing: spacing)
        XCTAssertEqual(result.widths, [ChatTabWidthPlan.defaultSelectedMinWidth, ChatTabWidthPlan.defaultMinWidth])
        XCTAssertFalse(result.overflowing)
    }

    func testShortTitleAndLongTitleStillRespectTheCompressedWidthBudget() {
        // A measured short title may be narrower than its readable floor.
        // Keeping it below that floor must not leave unaccounted width in
        // the allocation of a longer sibling.
        let result = ChatTabWidthPlan.plan(naturalWidths: [50, 260], selectedIndex: nil,
                                            availableWidth: ChatTabWidthPlan.defaultMinWidth * 2 + spacing + 20, spacing: spacing)
        XCTAssertFalse(result.overflowing)
        XCTAssertGreaterThanOrEqual(result.widths[0], ChatTabWidthPlan.defaultMinWidth)
        XCTAssertGreaterThanOrEqual(result.widths[1], ChatTabWidthPlan.defaultMinWidth)
        XCTAssertEqual(result.widths.reduce(0, +) + spacing, ChatTabWidthPlan.defaultMinWidth * 2 + spacing + 20, accuracy: 0.01)
    }

    func testShortSelectedTitleGetsItsReadableMinimumWhenSpaceIsAvailable() {
        let result = ChatTabWidthPlan.plan(naturalWidths: [50, 60], selectedIndex: 0,
                                            availableWidth: 300, spacing: spacing)
        XCTAssertEqual(result.widths, [ChatTabWidthPlan.defaultSelectedMinWidth, ChatTabWidthPlan.defaultMinWidth])
        XCTAssertFalse(result.overflowing)
    }

    func testZeroWidthStillRepresentsEveryTabIncludingTheSelection() {
        let result = ChatTabWidthPlan.plan(naturalWidths: [50, 220, 120], selectedIndex: 2,
                                            availableWidth: 0, spacing: spacing)
        XCTAssertTrue(result.overflowing)
        XCTAssertEqual(result.widths, [ChatTabWidthPlan.defaultMinWidth, ChatTabWidthPlan.defaultMinWidth, ChatTabWidthPlan.defaultSelectedMinWidth])
    }

    func testCompressesEvenlyTowardTheFloorWhenOverCapacity() {
        // 5 chips at 150 natural each (the owner's "Claude Opus 5.5" /
        // "Codex Sol" screenshot shape, simplified to uniform widths): they
        // don't fit 500pt, but their floor (72 each) does, so every chip
        // should shrink by the SAME amount (uniform natural widths -> equal
        // slack -> equal shrink), never below the floor.
        let natural: [CGFloat] = Array(repeating: 220, count: 5)
        let available = ChatTabWidthPlan.defaultMinWidth * 5 + spacing * 4 + 60
        let result = ChatTabWidthPlan.plan(naturalWidths: natural, selectedIndex: nil,
                                            availableWidth: available, spacing: spacing)
        XCTAssertFalse(result.overflowing)
        XCTAssertEqual(result.widths.count, 5)
        for w in result.widths {
            XCTAssertGreaterThanOrEqual(w, ChatTabWidthPlan.defaultMinWidth - 0.01)
            XCTAssertLessThan(w, 220)
        }
        // All five shrank by the same amount (uniform natural -> uniform result).
        XCTAssertEqual(Set(result.widths.map { ($0 * 100).rounded() }).count, 1)
        let totalSpacing = spacing * 4
        XCTAssertEqual(result.widths.reduce(0, +) + totalSpacing, available, accuracy: 0.01)
    }

    func testSelectedChipKeepsALargerFloorUnderHeavyCompression() {
        let natural: [CGFloat] = Array(repeating: 150, count: 5)
        // availableWidth forces every chip down near the floor, but must
        // clear the TRUE floor total (4 unselected floors + the selected
        // chip's own larger floor, not a uniform floor * 5) so this stays a
        // compress case rather than tipping into overflow.
        let floorTotal = ChatTabWidthPlan.defaultMinWidth * 4 + ChatTabWidthPlan.defaultSelectedMinWidth
            + spacing * 4
        let available = floorTotal + 40
        let result = ChatTabWidthPlan.plan(naturalWidths: natural, selectedIndex: 2,
                                            availableWidth: available, spacing: spacing)
        XCTAssertFalse(result.overflowing)
        for (i, w) in result.widths.enumerated() where i != 2 {
            XCTAssertLessThan(w, result.widths[2])
        }
    }

    func testOverflowsWhenEvenFloorWidthsDoNotFit() {
        // 5 chips, floor defaultMinWidth each (none selected) -> floor total = 5*72 + 4*6 = 384.
        // Only 300pt available: must overflow, every chip pinned at its floor.
        let natural: [CGFloat] = Array(repeating: 220, count: 5)
        let result = ChatTabWidthPlan.plan(naturalWidths: natural, selectedIndex: nil,
                                            availableWidth: 300, spacing: spacing)
        XCTAssertTrue(result.overflowing)
        XCTAssertEqual(result.widths, Array(repeating: ChatTabWidthPlan.defaultMinWidth, count: 5))
    }

    func testOverflowSelectedChipStillGetsItsOwnLargerFloor() {
        let natural: [CGFloat] = Array(repeating: 220, count: 5)
        let result = ChatTabWidthPlan.plan(naturalWidths: natural, selectedIndex: 1,
                                            availableWidth: 300, spacing: spacing)
        XCTAssertTrue(result.overflowing)
        XCTAssertEqual(result.widths[1], ChatTabWidthPlan.defaultSelectedMinWidth)
        for (i, w) in result.widths.enumerated() where i != 1 {
            XCTAssertEqual(w, ChatTabWidthPlan.defaultMinWidth)
        }
    }

    /// The caller (ChatTabBarContainerView) is REQUIRED to subtract the "+"
    /// button's own width from `availableWidth` before calling `plan` --
    /// this function has no concept of it and so can never allocate chip
    /// space into it. Modeled here as: the same five chips that "fit" at a
    /// width that already excludes a plausible add-button reservation must
    /// NOT additionally fit if that reservation is re-added back in (i.e.
    /// plan correctly treats availableWidth as the hard ceiling for chips
    /// alone, with no implicit slack for anything else).
    func testAvailableWidthIsChipsOnlyNeverImplicitlyWidenedForTheAddButton() {
        let natural: [CGFloat] = [150, 150, 150, 150, 150]
        let addButtonWidth: CGFloat = 28
        let totalBarWidth: CGFloat = 5 * 150 + 4 * spacing + 14
        let chipsAvailable = totalBarWidth - addButtonWidth
        let result = ChatTabWidthPlan.plan(naturalWidths: natural, selectedIndex: 0,
                                            availableWidth: chipsAvailable, spacing: spacing)
        let totalSpacing = spacing * 4
        XCTAssertLessThanOrEqual(result.widths.reduce(0, +) + totalSpacing, chipsAvailable + 0.01)
        // Never silently consumes the add button's reserved width even
        // though the full bar width would have let these fit uncompressed.
        XCTAssertNotEqual(result.widths, natural)
    }

    func testEmptyInputIsNotOverflowing() {
        let result = ChatTabWidthPlan.plan(naturalWidths: [], selectedIndex: nil,
                                            availableWidth: 300, spacing: spacing)
        XCTAssertEqual(result.widths, [])
        XCTAssertFalse(result.overflowing)
    }

    func testSingleChipNeverShrinksBelowItsOwnNaturalWidthWhenItFits() {
        let result = ChatTabWidthPlan.plan(naturalWidths: [160], selectedIndex: 0,
                                            availableWidth: 400, spacing: spacing)
        XCTAssertEqual(result.widths, [160])
        XCTAssertFalse(result.overflowing)
    }

    func testNegativeAvailableWidthIsClampedNotNegativeWidths() {
        let result = ChatTabWidthPlan.plan(naturalWidths: [150, 150], selectedIndex: nil,
                                            availableWidth: -40, spacing: spacing)
        XCTAssertTrue(result.overflowing)
        for w in result.widths { XCTAssertGreaterThanOrEqual(w, 0) }
    }
}

extension ChatTabWidthPlanTests {
    func testReadableMinimumShowsAtLeastTenCharactersOfCaption() {
        let font = NSFont.systemFont(ofSize: 12)
        let ten = ("nnnnnnnnnn" as NSString).size(withAttributes: [.font: font]).width
        XCTAssertGreaterThanOrEqual(ChatTabWidthPlan.defaultMinWidth - ChatTabWidthPlan.chipChromeWidth, ten)
        XCTAssertGreaterThan(ChatTabWidthPlan.defaultMinWidth, 100, "the old 72pt floor left room for one letter")
        XCTAssertGreaterThan(ChatTabWidthPlan.defaultSelectedMinWidth, ChatTabWidthPlan.defaultMinWidth)
    }
}
