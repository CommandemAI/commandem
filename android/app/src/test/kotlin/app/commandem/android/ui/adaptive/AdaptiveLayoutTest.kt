package app.commandem.android.ui.adaptive

import androidx.compose.material3.windowsizeclass.WindowWidthSizeClass
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * Pure unit tests for the size-class -> layout decisions driving the
 * foldable/adaptive work (owner, 2026-10-21): no Activity, no emulator,
 * no Compose runtime needed -- [navChromeFor], [foldPostureFor], and
 * [paneArrangementFor] are plain functions of enums.
 */
class AdaptiveLayoutTest {

    // -- navChromeFor: bottom bar on compact, a rail once there's room --

    @Test
    fun navChrome_compact_isBottomBar() {
        assertEquals(NavChrome.BOTTOM_BAR, navChromeFor(WindowWidthSizeClass.Compact))
    }

    @Test
    fun navChrome_medium_isRail() {
        assertEquals(NavChrome.RAIL, navChromeFor(WindowWidthSizeClass.Medium))
    }

    @Test
    fun navChrome_expanded_isRail() {
        assertEquals(NavChrome.RAIL, navChromeFor(WindowWidthSizeClass.Expanded))
    }

    // -- foldPostureFor: classify a hinge into flat/book/tabletop --

    @Test
    fun foldPosture_nonSeparating_isFlat() {
        assertEquals(FoldPosture.FLAT, foldPostureFor(isSeparating = false, orientation = HingeOrientation.VERTICAL))
        assertEquals(FoldPosture.FLAT, foldPostureFor(isSeparating = false, orientation = HingeOrientation.HORIZONTAL))
    }

    @Test
    fun foldPosture_noOrientationReported_isFlat() {
        // A non-foldable device (or a foldable with no FoldingFeature
        // reported at all) has no orientation to classify.
        assertEquals(FoldPosture.FLAT, foldPostureFor(isSeparating = true, orientation = null))
    }

    @Test
    fun foldPosture_separatingVertical_isBook() {
        assertEquals(FoldPosture.BOOK, foldPostureFor(isSeparating = true, orientation = HingeOrientation.VERTICAL))
    }

    @Test
    fun foldPosture_separatingHorizontal_isTabletop() {
        assertEquals(FoldPosture.TABLETOP, foldPostureFor(isSeparating = true, orientation = HingeOrientation.HORIZONTAL))
    }

    // -- paneArrangementFor: tabletop always wins (even at expanded width); --
    // -- otherwise compact is single-pane, medium/expanded is list-detail  --

    @Test
    fun paneArrangement_compactFlat_isSinglePane() {
        assertEquals(
            PaneArrangement.SINGLE_PANE,
            paneArrangementFor(WindowWidthSizeClass.Compact, FoldPosture.FLAT),
        )
    }

    @Test
    fun paneArrangement_mediumFlat_isListDetail() {
        assertEquals(
            PaneArrangement.LIST_DETAIL,
            paneArrangementFor(WindowWidthSizeClass.Medium, FoldPosture.FLAT),
        )
    }

    @Test
    fun paneArrangement_expandedFlat_isListDetail() {
        assertEquals(
            PaneArrangement.LIST_DETAIL,
            paneArrangementFor(WindowWidthSizeClass.Expanded, FoldPosture.FLAT),
        )
    }

    @Test
    fun paneArrangement_expandedBook_isListDetail() {
        // A book-postured fold at expanded width is exactly the
        // "unfolded inner display" case list-detail exists for; the
        // Material3 adaptive library's own directive keeps content off
        // the (vertical) hinge.
        assertEquals(
            PaneArrangement.LIST_DETAIL,
            paneArrangementFor(WindowWidthSizeClass.Expanded, FoldPosture.BOOK),
        )
    }

    @Test
    fun paneArrangement_expandedTabletop_fallsBackToSinglePane() {
        // The one case a pure width check would get wrong: an expanded
        // width class held tabletop (horizontal hinge) must NOT get a
        // side-by-side list+detail split -- there is no sensible way to
        // lay two horizontally-arranged panes across a horizontal hinge.
        assertEquals(
            PaneArrangement.SINGLE_PANE,
            paneArrangementFor(WindowWidthSizeClass.Expanded, FoldPosture.TABLETOP),
        )
    }

    @Test
    fun paneArrangement_mediumTabletop_fallsBackToSinglePane() {
        assertEquals(
            PaneArrangement.SINGLE_PANE,
            paneArrangementFor(WindowWidthSizeClass.Medium, FoldPosture.TABLETOP),
        )
    }

    @Test
    fun paneArrangement_compactTabletop_isSinglePane() {
        // Redundant with the compact-is-always-single-pane rule, but
        // pins that the two conditions agree rather than conflict.
        assertEquals(
            PaneArrangement.SINGLE_PANE,
            paneArrangementFor(WindowWidthSizeClass.Compact, FoldPosture.TABLETOP),
        )
    }

    // -- targetHorizontalPanes: the directive-choice spec (coordinator --
    // -- review, 2026-10-21). Medium width must target 2 panes, not 1 -- --
    // -- the gap that made HomeAdaptiveHost pass                        --
    // -- calculatePaneScaffoldDirectiveWithTwoPanesOnMediumWidth explicitly --
    // -- instead of relying on the library's own default directive.     --

    @Test
    fun targetPanes_compact_isOne() {
        assertEquals(1, targetHorizontalPanes(WindowWidthSizeClass.Compact, FoldPosture.FLAT))
    }

    @Test
    fun targetPanes_mediumFlat_isTwo() {
        assertEquals(2, targetHorizontalPanes(WindowWidthSizeClass.Medium, FoldPosture.FLAT))
    }

    @Test
    fun targetPanes_mediumBook_isTwo() {
        // The unfolded-portrait / half-opened-book case the coordinator
        // review flagged: Medium width with a vertical hinge must still
        // target 2 panes, split at the hinge.
        assertEquals(2, targetHorizontalPanes(WindowWidthSizeClass.Medium, FoldPosture.BOOK))
    }

    @Test
    fun targetPanes_expandedFlat_isTwo() {
        assertEquals(2, targetHorizontalPanes(WindowWidthSizeClass.Expanded, FoldPosture.FLAT))
    }

    @Test
    fun targetPanes_mediumTabletop_isOne() {
        assertEquals(1, targetHorizontalPanes(WindowWidthSizeClass.Medium, FoldPosture.TABLETOP))
    }

    @Test
    fun targetPanes_expandedTabletop_isOne() {
        assertEquals(1, targetHorizontalPanes(WindowWidthSizeClass.Expanded, FoldPosture.TABLETOP))
    }
}
