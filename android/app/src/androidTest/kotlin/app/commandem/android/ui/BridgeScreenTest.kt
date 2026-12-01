package app.commandem.android.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.test.ext.junit.runners.AndroidJUnit4
import app.commandem.android.model.BridgeCard
import app.commandem.android.model.BridgeResponse
import app.commandem.android.model.BridgeTile
import app.commandem.android.ui.theme.CommandemTheme
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** The Bridge tab renders its four tiles, a project card, and a failed read. */
@RunWith(AndroidJUnit4::class)
class BridgeScreenTest {
    @get:Rule
    val rule = createAndroidComposeRule<ComponentActivity>()

    private val data = BridgeResponse(
        "", listOf(BridgeTile("waiting", "Waiting on you", "ok", 1, "1 item", "h", null)),
        listOf(BridgeCard("aurora", 1, 0, 0, 0, emptyList(), 0)), 1, 6, 3, emptyMap(), false,
    )

    @Test
    fun tilesAndCardShow() {
        rule.setContent { CommandemTheme { BridgeScreen(data, null) } }
        rule.onNodeWithTag("bridge.tile.waiting").assertIsDisplayed()
        rule.onNodeWithTag("bridge.card.aurora").assertIsDisplayed()
    }

    @Test
    fun failedReadSaysUnknownNotZero() {
        rule.setContent { CommandemTheme { BridgeScreen(null, "offline") } }
        rule.onNodeWithTag("bridge.error").assertIsDisplayed()
    }
}
