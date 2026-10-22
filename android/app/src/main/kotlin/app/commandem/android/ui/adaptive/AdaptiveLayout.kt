package app.commandem.android.ui.adaptive

import androidx.compose.material3.windowsizeclass.WindowWidthSizeClass
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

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

/**
 * One of [StatusScreen]'s top-app-bar actions. [duplicatesNavDestination]
 * marks the four that are ALSO reachable as a `NavigationSuiteScaffold`
 * item (Approvals/Roadmap/Inbox/Queue, see `CommandemNavHost.kt`'s
 * `topLevelDestinations`); Refresh is the one action that is never a nav
 * destination.
 */
enum class AppBarAction(val duplicatesNavDestination: Boolean) {
    APPROVALS(duplicatesNavDestination = true),
    ROADMAP(duplicatesNavDestination = true),
    INBOX(duplicatesNavDestination = true),
    QUEUE(duplicatesNavDestination = true),
    REFRESH(duplicatesNavDestination = false),
}

/** [appBarActionPlanFor]'s result: which actions render as an inline
 * [androidx.compose.material3.IconButton] beside the title, and which
 * move into the overflow (three-dot) menu as a labelled row. */
data class AppBarActionPlan(val inline: List<AppBarAction>, val overflow: List<AppBarAction>)

/** StatusScreen's title ("Commandem") was truncating to "Com..." in the
 * narrow list pane of a two-pane (medium/expanded, [NavChrome.RAIL])
 * layout -- five action icons left it no room, and truncating the
 * product name looks broken (coordinator review, 2026-10-21 round 2).
 * Round 3 (same day, device-screenshot evidence) found the SAME failure
 * on [NavChrome.BOTTOM_BAR] too, at two real widths round 2's "measured
 * to fit on a real phone screenshot" claim never covered: a genuinely
 * narrow phone (945px / 420dpi = 360dp, the common Android `sw360dp`
 * baseline -- `adb shell wm size 945x2100` on `commandem-fold`
 * reproduced "Comman...") and `commandem-fold`'s own CLOSED/cover-screen
 * width (884px / 420dpi = ~337dp, narrower still -- `wm size 884x2208`
 * reproduced "Comm..."). A THIRD probe at 1080px/420dpi = 411dp (the
 * width round 2 actually verified against) showed the full title with
 * all five icons, confirming 411dp genuinely fits and the bug is
 * specific to narrower BOTTOM_BAR widths round 2's single screenshot
 * never exercised. [narrowBottomBarWidthThreshold] (400dp) sits between
 * the measured-failing 360dp and the measured-passing 411dp, so it never
 * changes round 2's already-verified 411dp-phone behavior while fixing
 * both newly-reproduced failures.
 *
 * One rule now covers both chrome types, captured as one pure function
 * of [navChrome] and the live [widthDp] so the UI layer only has to call
 * it, never re-derive it: whenever the available width is narrow enough
 * that five icons risk crowding the title -- [NavChrome.RAIL] always (its
 * list pane is narrow by construction), or [NavChrome.BOTTOM_BAR] below
 * [narrowBottomBarWidthThreshold] -- every action that [AppBarAction.
 * duplicatesNavDestination] is DROPPED outright (not inlined, not
 * overflowed). This is not merely a width hack: `CommandemNavHost` shows
 * a `NavigationSuiteScaffold` destination (a rail on RAIL, a bottom
 * [androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteType.
 * NavigationBar] on BOTTOM_BAR) that ALREADY reaches Approvals/Roadmap/
 * Inbox/Queue regardless of chrome type, so repeating them as app-bar
 * icons is pure duplication either way. Only Refresh remains, which
 * always fits inline (never truncates the title) --
 * [maxInlineActionsOnRail] is a safety cap in case a future non-duplicate
 * action is ever added without re-measuring; past the cap it moves to
 * the overflow (three-dot) menu rather than being silently dropped.
 * At or above the threshold, BOTTOM_BAR keeps all five actions inline,
 * unchanged from round 2's verified phone behavior.
 */
private const val maxInlineActionsOnRail = 2
private val narrowBottomBarWidthThreshold = 400.dp

private fun droppingNavDuplicates(actions: List<AppBarAction>): AppBarActionPlan {
    val nonDuplicates = actions.filterNot { it.duplicatesNavDestination }
    return AppBarActionPlan(
        inline = nonDuplicates.take(maxInlineActionsOnRail),
        overflow = nonDuplicates.drop(maxInlineActionsOnRail),
    )
}

fun appBarActionPlanFor(
    navChrome: NavChrome,
    widthDp: Dp,
    actions: List<AppBarAction> = AppBarAction.entries,
): AppBarActionPlan = when (navChrome) {
    NavChrome.RAIL -> droppingNavDuplicates(actions)
    NavChrome.BOTTOM_BAR -> if (widthDp < narrowBottomBarWidthThreshold) {
        droppingNavDuplicates(actions)
    } else {
        AppBarActionPlan(inline = actions, overflow = emptyList())
    }
}
