package app.commandem.android.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertTextEquals
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import app.commandem.android.ui.theme.CommandemTheme
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** The shared read-failure block on the JVM: title, reason, Try again wired to reload. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class ErrorBoxRetryTest {
    @get:Rule
    val rule = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun tryAgainInvokesTheProvidedReload() {
        var reloads = 0
        rule.setContent {
            CommandemTheme { ProvideReadRetry(onRetry = { reloads++ }) { ErrorBox("Commandem took too long to answer.") } }
        }
        rule.onNodeWithTag("error.title").assertTextEquals(ReadFailure.TITLE)
        rule.onNodeWithTag("error.message").assertTextEquals("Commandem took too long to answer.")
        rule.onNodeWithTag("error.retry").assertTextEquals(ReadFailure.RETRY).performClick()
        assertEquals(1, reloads)
    }

    @Test
    fun aScreenWithNoReloadShowsNoTryAgain() {
        rule.setContent { CommandemTheme { ErrorBox("Something went wrong.") } }
        rule.onNodeWithTag("error.message").assertIsDisplayed()
        rule.onNodeWithTag("error.retry").assertDoesNotExist()
    }
}
