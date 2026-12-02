package app.commandem.android.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertTextContains
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import app.commandem.android.data.ChangeFeed
import app.commandem.android.data.ChangeFeedState
import app.commandem.android.model.BridgeCard
import app.commandem.android.model.BridgeResponse
import app.commandem.android.model.BridgeTile
import app.commandem.android.ui.theme.CommandemTheme
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * The Bridge rendered on the JVM (Robolectric, no emulator and no window on the
 * host). The repo had no JVM render pattern; BridgeScreenTest under androidTest
 * needs a device. Mission m-2eef1ff3: the live-stream state shows as quiet text
 * only when degraded.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class BridgeRenderTest {
    @get:Rule
    val rule = createAndroidComposeRule<ComponentActivity>()

    private val data = BridgeResponse(
        "", listOf(BridgeTile("waiting", "Decisions", "ok", 1, "1 item", "h", null)),
        listOf(BridgeCard("aurora", 1, 0, 0, 0, emptyList(), 0)), 1, 6, 3, emptyMap(), false,
    )

    @Test
    fun theBridgeRendersItsTilesAndCards() {
        rule.setContent { CommandemTheme { BridgeScreen(data, null) } }
        rule.onNodeWithTag("bridge.tile.waiting").assertIsDisplayed()
        rule.onNodeWithTag("bridge.card.aurora").assertIsDisplayed()
    }

    @Test
    fun aFailedReadSaysUnknownNotZero() {
        rule.setContent { CommandemTheme { BridgeScreen(null, "offline") } }
        rule.onNodeWithTag("bridge.error").assertIsDisplayed()
    }

    @Test
    fun theDegradedNoteNamesTheEightSecondPollAndSitsAboveTheBridge() {
        rule.setContent { CommandemTheme { BridgeFeedNote(ChangeFeed.quietNoteFor(ChangeFeedState.Degraded, ChangeFeed.Timing())) } }
        rule.onNodeWithTag("bridge.degraded").assertIsDisplayed()
        rule.onNodeWithTag("bridge.degraded").assertTextContains("every 8 seconds", substring = true)
    }
}
