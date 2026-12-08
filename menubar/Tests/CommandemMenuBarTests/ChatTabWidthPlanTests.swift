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
                                            availableWidth: 700, spacing: spacing)
        XCTAssertEqual(result.widths, [200, 200, 200], "equal widths capped at maxTabWidth, not natural")
        XCTAssertFalse(result.overflowing)
    }

    func testFitsExactlyAtTheBoundaryIsNotOverflowing() {
        // 3 chips, natural total = 160+170+150 + 2*spacing(6) = 492.
        let result = ChatTabWidthPlan.plan(naturalWidths: [160, 170, 150], selectedIndex: nil,
                                            availableWidth: 492, spacing: spacing)
        XCTAssertEqual(result.widths, [160, 160, 160])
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

    func testShortSelectedTitleGetsItsSelectedMinimumWhenSpaceIsAvailable() {
        let result = ChatTabWidthPlan.plan(naturalWidths: [20, 24], selectedIndex: 0,
                                            availableWidth: 500, spacing: spacing)
        XCTAssertEqual(result.widths, [200, 200])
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
        // 5 chips at the icon-only floor (none selected): 5 * 28 + 4 * spacing.
        // Only 100pt available: must overflow, every chip pinned at its floor.
        let natural: [CGFloat] = Array(repeating: 220, count: 5)
        let result = ChatTabWidthPlan.plan(naturalWidths: natural, selectedIndex: nil,
                                            availableWidth: 100, spacing: spacing)
        XCTAssertTrue(result.overflowing)
        XCTAssertEqual(result.widths, Array(repeating: ChatTabWidthPlan.defaultMinWidth, count: 5))
    }

    func testOverflowSelectedChipStillGetsItsOwnLargerFloor() {
        let natural: [CGFloat] = Array(repeating: 220, count: 5)
        let result = ChatTabWidthPlan.plan(naturalWidths: natural, selectedIndex: 1,
                                            availableWidth: 100, spacing: spacing)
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
        XCTAssertLessThan(result.widths[1], 150)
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
        XCTAssertEqual(result.widths, [200], "a lone tab stops at maxTabWidth")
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
    /// Owner 2026-12-05, Chrome as the reference: tabs shrink to the icon
    /// alone before anything scrolls. The unselected floor is the icon-only
    /// width; the selected tab keeps room for its icon and close button.
    func testIconOnlyFloorIs28AndSelectedKeepsIconAndClose() {
        XCTAssertEqual(ChatTabWidthPlan.iconOnlyWidth, 28)
        XCTAssertEqual(ChatTabWidthPlan.defaultMinWidth, ChatTabWidthPlan.iconOnlyWidth)
        XCTAssertEqual(ChatTabWidthPlan.defaultSelectedMinWidth, ChatTabWidthPlan.selectedIconOnlyWidth)
        // 4 pad + 20 icon box + 4 + 16 close + 4 pad
        XCTAssertGreaterThanOrEqual(ChatTabWidthPlan.selectedIconOnlyWidth, 48)
        XCTAssertGreaterThan(ChatTabWidthPlan.captionMinWidth, ChatTabWidthPlan.chipChromeWidth)
    }

    /// Crowded fixture where icon-only tabs fit but readable (120pt) tabs do
    /// not: must NOT overflow, and every unselected tab lands on exactly 28.
    func testCrowdedStripShrinksToIconOnlyBeforeOverflowing() {
        let natural: [CGFloat] = Array(repeating: 160, count: 12)
        let available = 28 * 11 + 50 + spacing * 11  // exactly icon-only
        let result = ChatTabWidthPlan.plan(naturalWidths: natural, selectedIndex: 4,
                                            availableWidth: available, spacing: spacing)
        XCTAssertFalse(result.overflowing, "icon-only tabs fit, so nothing scrolls")
        for (i, w) in result.widths.enumerated() {
            XCTAssertEqual(w, i == 4 ? 50 : 28, accuracy: 0.01, "tab \(i)")
        }
        let tooNarrow = ChatTabWidthPlan.plan(naturalWidths: natural, selectedIndex: 4,
                                               availableWidth: available - 1, spacing: spacing)
        XCTAssertTrue(tooNarrow.overflowing, "scrolling starts only when even icon-only tabs do not fit")
    }

    /// Trigger: owner screenshot 2026-12-07 -- a Codex tab showed its icon
    /// only while a Grok tab beside it kept a long caption. Mechanism: the
    /// compress step shrank every chip's slack by one shared ratio, so a short
    /// natural width (Codex, about 85) fell under `captionMinWidth` while long
    /// chips stayed wide. A chip that fits its caption must keep it while any
    /// other chip is still wider than it.
    func testShortAndLongTitlesGetTheSameWidth() {
        // The browser model supersedes the 2026-12-07 water-filling fix: a
        // short caption (Codex) and long ones (Grok) share one width, so it
        // keeps its caption because every tab does, not because it is short.
        let natural: [CGFloat] = [85, 230, 230]
        let available: CGFloat = 480 + spacing * 2
        let result = ChatTabWidthPlan.plan(naturalWidths: natural, selectedIndex: nil,
                                            availableWidth: available, spacing: spacing)
        XCTAssertFalse(result.overflowing)
        XCTAssertEqual(result.widths, [160, 160, 160])
        XCTAssertGreaterThanOrEqual(result.widths[0], ChatTabWidthPlan.captionMinWidth)
    }

    func testEveryUnselectedTabSharesOneWidthWhateverTheTitles() {
        let natural: [CGFloat] = [40, 90, 130, 210, 300, 75]
        for available: CGFloat in [260, 400, 700, 1500] {
            let result = ChatTabWidthPlan.plan(naturalWidths: natural, selectedIndex: 3,
                                                availableWidth: available, spacing: spacing)
            let others = result.widths.enumerated().filter { $0.offset != 3 }.map { $0.element }
            XCTAssertEqual(Set(others.map { ($0 * 100).rounded() }).count, 1, "available \(available): \(result.widths)")
            XCTAssertLessThanOrEqual(others[0], ChatTabWidthPlan.maxTabWidth + 0.01)
        }
    }
}
