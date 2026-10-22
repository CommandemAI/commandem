package app.commandem.android.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.adaptive.ExperimentalMaterial3AdaptiveApi
import androidx.compose.material3.adaptive.currentWindowAdaptiveInfo
import androidx.compose.material3.adaptive.layout.AnimatedPane
import androidx.compose.material3.adaptive.layout.ListDetailPaneScaffold
import androidx.compose.material3.adaptive.layout.ListDetailPaneScaffoldRole
import androidx.compose.material3.adaptive.layout.calculatePaneScaffoldDirectiveWithTwoPanesOnMediumWidth
import androidx.compose.material3.adaptive.navigation.rememberListDetailPaneScaffoldNavigator
import androidx.compose.runtime.Composable
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import app.commandem.android.data.CommandemApi
import app.commandem.android.ui.adaptive.NavChrome
import app.commandem.android.ui.adaptive.PaneArrangement
import kotlinx.coroutines.launch

/**
 * The Status project list, adaptive: on [PaneArrangement.SINGLE_PANE]
 * (a phone, a folded cover screen, or a foldable held tabletop -- see
 * [app.commandem.android.ui.adaptive.FoldPosture]) it's the existing
 * [HomeScreenHost] unchanged, tapping a project pushes [ProjectDetailScreenHost]
 * onto the nav back stack exactly as every P1/P2 build did. On
 * [PaneArrangement.LIST_DETAIL] (an unfolded inner display, a tablet,
 * landscape) the list and the selected project's detail render side by
 * side in one [ListDetailPaneScaffold], via the Material3 adaptive
 * library's own navigator -- which is also what keeps content off a
 * vertical hinge: the navigator's scaffold directive already excludes
 * the hinge's bounds from both panes, so no custom hinge math lives
 * here. [rememberListDetailPaneScaffoldNavigator] backs its own
 * back-stack with `rememberSaveable`, so the selected project survives a
 * configuration change the same way [androidx.navigation.NavController]
 * already does for the single-pane stack.
 */
@OptIn(ExperimentalMaterial3AdaptiveApi::class)
@Composable
fun HomeAdaptiveHost(
    api: CommandemApi,
    arrangement: PaneArrangement,
    modifier: Modifier = Modifier,
    colorBlindSafe: Boolean = false,
    navChrome: NavChrome = NavChrome.BOTTOM_BAR,
    onOpenInbox: () -> Unit = {},
    onOpenQueue: () -> Unit = {},
    onOpenApprovals: () -> Unit = {},
    onOpenRoadmap: () -> Unit = {},
    onNavigateToProjectDetail: (String) -> Unit = {},
    onOpenChat: (String) -> Unit = {},
) {
    when (arrangement) {
        PaneArrangement.SINGLE_PANE -> HomeScreenHost(
            api = api,
            modifier = modifier,
            colorBlindSafe = colorBlindSafe,
            navChrome = navChrome,
            onOpenInbox = onOpenInbox,
            onOpenQueue = onOpenQueue,
            onOpenApprovals = onOpenApprovals,
            onOpenRoadmap = onOpenRoadmap,
            onProjectClick = onNavigateToProjectDetail,
        )
        PaneArrangement.LIST_DETAIL -> {
            // The library's PLAIN calculatePaneScaffoldDirective (the
            // navigator's own default when no directive is passed) only
            // grants a second horizontal partition at Expanded width
            // (~840dp+) -- so at genuinely Medium width (a foldable's
            // unfolded inner display held in portrait, ~674dp on the
            // AVD profile this was verified against) the list pane
            // alone filled the screen and tapping a project REPLACED it
            // full-width instead of splitting beside it, found by a
            // coordinator screenshot review (2026-10-21). paneArrangementFor
            // already decided LIST_DETAIL belongs here; honor that
            // decision with the variant that actually grants two panes
            // from Medium width up, splitting at a vertical hinge (and
            // avoiding it) when one is present.
            val directive = calculatePaneScaffoldDirectiveWithTwoPanesOnMediumWidth(currentWindowAdaptiveInfo())
            val navigator = rememberListDetailPaneScaffoldNavigator<String>(directive)
            val scope = rememberCoroutineScope()
            BackHandler(enabled = navigator.canNavigateBack()) {
                scope.launch { navigator.navigateBack() }
            }
            ListDetailPaneScaffold(
                directive = navigator.scaffoldDirective,
                value = navigator.scaffoldValue,
                modifier = modifier,
                listPane = {
                    AnimatedPane {
                        HomeScreenHost(
                            api = api,
                            colorBlindSafe = colorBlindSafe,
                            navChrome = navChrome,
                            onOpenInbox = onOpenInbox,
                            onOpenQueue = onOpenQueue,
                            onOpenApprovals = onOpenApprovals,
                            onOpenRoadmap = onOpenRoadmap,
                            onProjectClick = { name ->
                                scope.launch { navigator.navigateTo(ListDetailPaneScaffoldRole.Detail, name) }
                            },
                        )
                    }
                },
                detailPane = {
                    AnimatedPane {
                        val selected = navigator.currentDestination?.contentKey
                        if (selected != null) {
                            ProjectDetailScreenHost(
                                api = api,
                                projectName = selected,
                                onBack = { scope.launch { navigator.navigateBack() } },
                                onOpenChat = { onOpenChat(selected) },
                            )
                        } else {
                            EmptyDetailPane()
                        }
                    }
                },
            )
        }
    }
}

@Composable
private fun EmptyDetailPane() {
    Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
        Text(
            text = "Select a project to see its details.",
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}
