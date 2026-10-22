package app.commandem.android.ui

import android.graphics.Bitmap
import androidx.activity.ComponentActivity
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import app.commandem.android.model.Bucket
import app.commandem.android.model.Project
import app.commandem.android.model.ProjectCheck
import app.commandem.android.model.ProjectDetail
import app.commandem.android.model.StatusResponse
import app.commandem.android.ui.adaptive.navChromeFor
import app.commandem.android.ui.adaptive.paneArrangementFor
import app.commandem.android.ui.adaptive.rememberAppWindowSizeClass
import app.commandem.android.ui.adaptive.rememberFoldPosture
import app.commandem.android.ui.theme.CommandemTheme
import java.io.File
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * Foldable/adaptive layout (owner, 2026-10-21). This test exercises the
 * REAL end-to-end pipeline every other test in this file hardcodes a
 * [app.commandem.android.ui.adaptive.PaneArrangement] to avoid:
 * [rememberAppWindowSizeClass] and [rememberFoldPosture] read this
 * instrumented test's OWN Activity, which (unlike a plain `@Preview` or
 * a fixed-size host) reflects whatever screen size and fold posture the
 * EMULATOR OR DEVICE IT RUNS ON ACTUALLY REPORTS -- so the layout this
 * captures is driven live by the AVD it executed on (a phone, a
 * foldable folded/unfolded/tabletop, a tablet), not a test-asserted
 * constant. The one screenshot this writes is meant to be pulled per
 * AVD into a device/posture-named host directory and eyeballed -- this
 * file is the capture mechanism, the human verdict lives in the
 * Mission's roadmap evidence comment, not in this test.
 */
@RunWith(AndroidJUnit4::class)
class AdaptiveLayoutDeviceScreenshotTest {
    @get:Rule
    val composeTestRule = createAndroidComposeRule<ComponentActivity>()

    private val status = StatusResponse(
        attention = listOf(
            Project(
                name = "aurora-api", workingDir = "/code/aurora-api", bucket = Bucket.ATTENTION,
                summary = "3 failing checks on main", tags = null, suggest = "fix the build",
                gitBranch = "main", gitDirty = true, gitAhead = 0, gitBehind = 0,
            ),
            Project(
                name = "beacon", workingDir = "/code/beacon", bucket = Bucket.ATTENTION,
                summary = "PR #42 awaiting review", tags = null, suggest = "review the PR",
                gitBranch = "main", gitDirty = false, gitAhead = 1, gitBehind = 0,
            ),
        ),
        active = listOf(
            Project(
                name = "commandem", workingDir = "/code/commandem", bucket = Bucket.ACTIVE,
                summary = "open in VS Code", tags = null, suggest = null,
                gitBranch = "main", gitDirty = true, gitAhead = 0, gitBehind = 0,
            ),
        ),
        idle = listOf(
            Project(
                name = "isla-research", workingDir = "/code/isla-research", bucket = Bucket.IDLE,
                summary = "no recent activity", tags = null, suggest = null,
                gitBranch = null, gitDirty = false, gitAhead = 0, gitBehind = 0,
            ),
        ),
        fetchedAt = null,
        refreshMs = null,
    )

    private val projects = listOf("aurora-api", "beacon", "commandem", "isla-research").associateWith { name ->
        ProjectDetail(
            name = name, workingDir = "/code/$name", bucket = Bucket.ATTENTION,
            summary = "detail view for $name, rendered beside the list on a wide enough pane",
            suggest = "fix the build", gitBranch = "main",
            gitDirty = false, gitAhead = 0, gitBehind = 0,
            checks = listOf(ProjectCheck("build", true), ProjectCheck("lint", false)),
        )
    }

    @Test
    fun rendersTheLiveDeviceDrivenAdaptiveLayoutThenCapturesAScreenshot() {
        val api = FakeCommandemApi(statusToReturn = status, projectsByName = projects)

        composeTestRule.setContent {
            val activity = androidx.compose.ui.platform.LocalContext.current as ComponentActivity
            val windowSizeClass = rememberAppWindowSizeClass(activity)
            val foldPosture = rememberFoldPosture(activity)
            val arrangement = paneArrangementFor(windowSizeClass.widthSizeClass, foldPosture)
            // Real bug, found by eyeballing this test's OWN first screenshot
            // (2026-10-21 round 3): this composable used to omit navChrome
            // entirely, silently defaulting to NavChrome.BOTTOM_BAR even on
            // the rail-worthy AVDs this test exists to exercise -- so the
            // "drop nav-duplicate actions on RAIL" fix never actually ran
            // here, even though CommandemNavHost.kt (the real app) always
            // computes and passes it correctly. Compute it the same way
            // CommandemNavHost does so this capture is honest about what a
            // real user on this device would see.
            val navChrome = navChromeFor(windowSizeClass.widthSizeClass)
            CommandemTheme {
                HomeAdaptiveHost(api = api, arrangement = arrangement, navChrome = navChrome)
            }
        }

        // Settle the fixture load before the first capture.
        composeTestRule.waitForIdle()
        captureScreenshot("adaptive_device")

        // Then select a project. On SINGLE_PANE this is a no-op (no
        // onNavigateToProjectDetail callback is wired in this standalone
        // host test, matching how a real single-pane tap would navigate
        // AWAY rather than split). On LIST_DETAIL it drives the
        // Material3 adaptive navigator into its Detail destination --
        // this is the screenshot that actually proves two panes render
        // side by side (an empty-selection capture alone cannot
        // distinguish "two narrow panes" from "one pane with an unused
        // reserved column").
        composeTestRule.onNodeWithTag("status.project.aurora-api").performClick()
        composeTestRule.waitForIdle()
        captureScreenshot("adaptive_device_selected")
    }

    private fun captureScreenshot(name: String) {
        val bitmap = composeTestRule.onRoot().captureToImage().asAndroidBitmap()
        val targetContext = InstrumentationRegistry.getInstrumentation().targetContext
        val dir = targetContext.getExternalFilesDir("screenshots")
        checkNotNull(dir) { "no external files dir available on this device/emulator" }
        dir.mkdirs()
        val file = File(dir, "$name.png")
        file.outputStream().use { out -> bitmap.compress(Bitmap.CompressFormat.PNG, 100, out) }
        check(file.length() > 0) { "screenshot at ${file.absolutePath} was written but is empty" }
    }
}
