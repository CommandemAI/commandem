package app.commandem.android.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import app.commandem.android.model.Bucket
import app.commandem.android.model.Project
import app.commandem.android.model.ProjectCheck
import app.commandem.android.model.ProjectDetail
import app.commandem.android.model.StatusResponse
import app.commandem.android.ui.adaptive.PaneArrangement
import app.commandem.android.ui.theme.CommandemTheme
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * Foldable/adaptive layout (owner, 2026-10-21): "preserve state across
 * fold/unfold ... without losing ... selection". [StateRestorationTester]
 * is the standard Compose idiom for this -- it round-trips the exact
 * `rememberSaveable`/Bundle mechanism a real configuration change (or a
 * process-death-and-restore) exercises, without needing a real fold
 * event or a second Activity instance.
 *
 * Seen RED against [HomeAdaptiveHost] BEFORE it used
 * `rememberListDetailPaneScaffoldNavigator` (an earlier draft tried a
 * plain `var selectedProject by remember { mutableStateOf<String?>(null) } }`):
 * the selection reverted to the empty-detail placeholder after
 * [StateRestorationTester.emulateSavedInstanceStateRestore], because a
 * bare `remember` is NOT carried across a saved-instance-state
 * round-trip. Green once the selection lived in the navigator's own
 * saveable back stack instead.
 */
@RunWith(AndroidJUnit4::class)
class HomeAdaptiveHostStateRestorationTest {
    @get:Rule
    val composeTestRule = createAndroidComposeRule<ComponentActivity>()

    private val status = StatusResponse(
        attention = listOf(
            Project(
                name = "aurora-api", workingDir = "/code/aurora-api", bucket = Bucket.ATTENTION,
                summary = "3 failing checks", tags = null, suggest = "fix the build",
                gitBranch = "main", gitDirty = true, gitAhead = 0, gitBehind = 0,
            ),
            Project(
                name = "beacon", workingDir = "/code/beacon", bucket = Bucket.ATTENTION,
                summary = "needs review", tags = null, suggest = null,
                gitBranch = "main", gitDirty = false, gitAhead = 1, gitBehind = 0,
            ),
        ),
        active = emptyList(),
        idle = emptyList(),
        fetchedAt = null,
        refreshMs = null,
    )

    private val projects = listOf("aurora-api", "beacon").associateWith { name ->
        ProjectDetail(
            name = name, workingDir = "/code/$name", bucket = Bucket.ATTENTION,
            summary = "detail for $name", suggest = null, gitBranch = "main",
            gitDirty = false, gitAhead = 0, gitBehind = 0,
            checks = listOf(ProjectCheck("build", true)),
        )
    }

    @Test
    fun selectedProjectInListDetailPaneSurvivesStateRestoration() {
        val stateRestorationTester = StateRestorationTester(composeTestRule)
        val api = FakeCommandemApi(statusToReturn = status, projectsByName = projects)

        stateRestorationTester.setContent {
            CommandemTheme {
                HomeAdaptiveHost(api = api, arrangement = PaneArrangement.LIST_DETAIL)
            }
        }

        // Select the second project in the list pane; the detail pane
        // should render its own summary text beside it.
        composeTestRule.onNodeWithTag("status.project.beacon").performClick()
        composeTestRule.onNodeWithText("detail for beacon").assertIsDisplayed()

        // Simulate the Bundle round-trip a configuration change or a
        // process restore performs.
        stateRestorationTester.emulateSavedInstanceStateRestore()

        // The selection -- and therefore the detail pane's content --
        // must still be "beacon", not the empty-detail placeholder.
        composeTestRule.onNodeWithText("detail for beacon").assertIsDisplayed()
    }
}
