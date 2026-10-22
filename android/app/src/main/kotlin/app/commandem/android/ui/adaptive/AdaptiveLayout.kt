package app.commandem.android.ui.adaptive

import androidx.compose.material3.windowsizeclass.WindowWidthSizeClass

/**
 * Top-level navigation chrome for the app's five primary destinations
 * (Status/Inbox/Queue/Approvals/Roadmap): a bottom bar on a phone or a
 * folded screen, a navigation rail once there's enough width for one to
 * sit alongside content (an unfolded inner display, a tablet,
 * landscape). Pure function of [WindowWidthSizeClass] -- no Activity, no
 * emulator needed to exercise it -- wired into `CommandemNavHost`'s
 * `NavigationSuiteScaffold` as its `layoutType`.
 */
enum class NavChrome { BOTTOM_BAR, RAIL }

fun navChromeFor(widthSizeClass: WindowWidthSizeClass): NavChrome =
    if (widthSizeClass == WindowWidthSizeClass.Compact) NavChrome.BOTTOM_BAR else NavChrome.RAIL

/**
 * Orientation of a device's hinge, mirroring
 * [androidx.window.layout.FoldingFeature.Orientation] without depending
 * on that Android-framework-backed type in this file, so [foldPostureFor]
 * stays a plain, framework-free JVM unit test (see `rememberFoldPosture`
 * in WindowState.kt for the Composable that maps the real
 * `FoldingFeature` into this enum).
 */
enum class HingeOrientation { VERTICAL, HORIZONTAL }

/**
 * How a foldable device is physically held right now, derived from its
 * hinge. [FoldPosture.BOOK] (a vertical, *separating* hinge -- left/right
 * halves, held open like a book) is handled natively by the Material3
 * adaptive library's `ListDetailPaneScaffold`: its scaffold directive
 * already excludes the hinge's own bounds from both panes, so "avoid
 * placing content across a vertical hinge" needs no extra code here.
 * [FoldPosture.TABLETOP] (a horizontal, separating hinge -- e.g. propped
 * half-open on a table, a laptop-like stance) is NOT something that
 * component handles sensibly: a side-by-side list+detail split makes no
 * sense straddling a *horizontal* hinge, so [paneArrangementFor] below
 * falls back to a single pane in that posture regardless of width class
 * -- the same single-column reading layout a phone gets, so the usable
 * (upper) half of the screen renders one coherent screen instead of two
 * squeezed columns split by a hinge that isn't even between them.
 * [FoldPosture.FLAT] covers every non-foldable device, plus a foldable
 * that is fully open (flat) or fully closed -- i.e. no *separating*
 * hinge is actually in play.
 */
enum class FoldPosture { FLAT, BOOK, TABLETOP }

fun foldPostureFor(isSeparating: Boolean, orientation: HingeOrientation?): FoldPosture = when {
    !isSeparating || orientation == null -> FoldPosture.FLAT
    orientation == HingeOrientation.VERTICAL -> FoldPosture.BOOK
    else -> FoldPosture.TABLETOP
}

/**
 * Whether a list screen (the Status project list today; Inbox is a
 * natural future consumer of the same host pattern) shows its detail
 * pane inline beside the list, or keeps the existing single-pane
 * nav-stack push/pop every screen already used before this Mission
 * phase. Compact width never has room for both panes; [FoldPosture.
 * TABLETOP] is excluded even at medium/expanded width for the reason
 * documented on [FoldPosture] -- see `HomeAdaptiveHost.kt` for where
 * this gates the `ListDetailPaneScaffold` vs the plain single-pane host.
 */
enum class PaneArrangement { SINGLE_PANE, LIST_DETAIL }

fun paneArrangementFor(widthSizeClass: WindowWidthSizeClass, posture: FoldPosture): PaneArrangement = when {
    posture == FoldPosture.TABLETOP -> PaneArrangement.SINGLE_PANE
    widthSizeClass == WindowWidthSizeClass.Compact -> PaneArrangement.SINGLE_PANE
    else -> PaneArrangement.LIST_DETAIL
}

/**
 * How many horizontal panes [HomeAdaptiveHost]'s [PaneArrangement.LIST_DETAIL]
 * branch TARGETS -- a pure specification, independent of whichever
 * Material3 adaptive library directive calculation implements it. This
 * function is the reason `HomeAdaptiveHost.kt` passes
 * `calculatePaneScaffoldDirectiveWithTwoPanesOnMediumWidth` explicitly
 * rather than relying on `rememberListDetailPaneScaffoldNavigator`'s own
 * default directive: the library's PLAIN `calculatePaneScaffoldDirective`
 * only grants 2 partitions at Expanded width (~840dp+), which disagreed
 * with this spec at Medium width -- found by a coordinator screenshot
 * review (2026-10-21) showing an unfolded-portrait foldable (~674dp,
 * Medium) rendering as an effective single pane despite
 * [paneArrangementFor] already saying LIST_DETAIL for that case. [posture]
 * is independent of partition count here: [FoldPosture.TABLETOP] is
 * excluded upstream by [paneArrangementFor] (this function is never
 * reached in that case via [HomeAdaptiveHost]), so a direct call with
 * TABLETOP still reports the single-pane fallback honestly rather than
 * claiming a pane count that would never actually render.
 */
fun targetHorizontalPanes(widthSizeClass: WindowWidthSizeClass, posture: FoldPosture): Int = when {
    posture == FoldPosture.TABLETOP -> 1
    widthSizeClass == WindowWidthSizeClass.Compact -> 1
    else -> 2
}
