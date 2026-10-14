package app.commandem.android.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import app.commandem.android.data.StatusDecoder
import app.commandem.android.model.StatusResponse
import app.commandem.android.ui.theme.CommandemTheme
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import android.graphics.Bitmap

/**
 * Instrumented Compose UI test: renders [StatusScreen] against the same
 * checked-in fixture [app.commandem.android.data.FixtureStatusRepository]
 * loads at runtime, on a real emulator, and asserts the three attention
 * sections plus a project row actually render -- then captures a screenshot
 * of the composed screen for a human (or a design pass) to eyeball.
 *
 * Setting content directly (rather than launching MainActivity and waiting
 * on its async load) keeps the test deterministic: no race between the
 * LaunchedEffect fixture load and the assertions below.
 */
@RunWith(AndroidJUnit4::class)
class StatusScreenTest {
    @get:Rule
    val composeTestRule = createAndroidComposeRule<ComponentActivity>()

    private fun loadFixture(): StatusResponse {
        // targetContext (not the instrumentation/test package's own context)
        // so this reads the APP'S merged assets, the ones MainActivity's
        // FixtureStatusRepository reads at runtime -- the same file
        // StatusDecoderTest decodes from disk on the JVM side.
        val targetContext = InstrumentationRegistry.getInstrumentation().targetContext
        val raw = targetContext.assets.open("fixtures/status_sample.json").bufferedReader().use { it.readText() }
        return StatusDecoder.decode(raw)
    }

    @Test
    fun rendersAllThreeSectionsAndAProjectRowThenCapturesAScreenshot() {
        val status = loadFixture()

        composeTestRule.setContent {
            CommandemTheme {
                StatusScreen(status = status)
            }
        }

        composeTestRule.onNodeWithTag("status.list").assertIsDisplayed()
        composeTestRule.onNodeWithText("Needs attention (${status.attention.size})").assertIsDisplayed()
        composeTestRule.onNodeWithText("Active (${status.active.size})").assertIsDisplayed()
        composeTestRule.onNodeWithText("Idle (${status.idle.size})").assertIsDisplayed()

        val firstAttentionProject = status.attention.first().name
        composeTestRule.onNodeWithTag("status.project.$firstAttentionProject").assertIsDisplayed()

        captureScreenshot("status_screen")
    }

    private fun captureScreenshot(name: String) {
        val bitmap = composeTestRule.onRoot().captureToImage().asAndroidBitmap()
        val targetContext = InstrumentationRegistry.getInstrumentation().targetContext
        // App-specific external storage: no permission needed on API 26+,
        // and it is a stable, `adb pull`-able path off the emulator.
        val dir = targetContext.getExternalFilesDir("screenshots")
        checkNotNull(dir) { "no external files dir available on this device/emulator" }
        dir.mkdirs()
        val file = File(dir, "$name.png")
        file.outputStream().use { out -> bitmap.compress(Bitmap.CompressFormat.PNG, 100, out) }
        check(file.length() > 0) { "screenshot at ${file.absolutePath} was written but is empty" }
    }
}
