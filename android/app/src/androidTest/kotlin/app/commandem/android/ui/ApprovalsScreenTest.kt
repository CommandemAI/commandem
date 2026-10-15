package app.commandem.android.ui

import android.graphics.Bitmap
import androidx.activity.ComponentActivity
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import app.commandem.android.data.MutationAccess
import app.commandem.android.model.Approval
import app.commandem.android.model.ApprovalsResponse
import app.commandem.android.ui.theme.CommandemTheme
import java.io.File
import java.time.Instant
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * Instrumented Compose UI test for Phase 2's [ApprovalsScreen]: renders a
 * real pending approval, taps Allow, and asserts the callback fired with
 * the right id/decision -- the same "a real emulator, not just a JVM
 * decoder test" standard [StatusScreenTest] set for P1/P0. Fixture data is
 * built in-memory (an [Approval] is a plain domain type, no JSON asset
 * needed) rather than reading a checked-in fixture file.
 */
@RunWith(AndroidJUnit4::class)
class ApprovalsScreenTest {
    @get:Rule
    val composeTestRule = createAndroidComposeRule<ComponentActivity>()

    private val sampleApproval = Approval(
        id = "apv_8f3a21",
        project = "Commandem",
        tool = "Bash",
        preview = "git push origin main",
        diff = null,
        pattern = "git push",
        kind = "gate",
        runId = null,
        createdAt = Instant.parse("2026-10-14T12:00:00Z"),
    )

    @Test
    fun rendersAPendingApprovalAndTappingAllowFiresTheCallback() {
        var decided: Pair<String, String>? = null

        composeTestRule.setContent {
            CommandemTheme {
                ApprovalsScreen(
                    state = LoadState.Loaded(ApprovalsResponse(approvals = listOf(sampleApproval), count = 1)),
                    onDecide = { id, decision -> decided = id to decision },
                    mutationAccess = MutationAccess(canMutate = true, reason = null),
                )
            }
        }

        composeTestRule.onNodeWithTag("approvals.list").assertIsDisplayed()
        composeTestRule.onNodeWithTag("approvals.item.apv_8f3a21").assertIsDisplayed()
        composeTestRule.onNodeWithTag("approvals.allow.apv_8f3a21").performClick()

        composeTestRule.runOnIdle {
            assertEquals("apv_8f3a21" to "allow", decided)
        }

        captureScreenshot("approvals_screen")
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
