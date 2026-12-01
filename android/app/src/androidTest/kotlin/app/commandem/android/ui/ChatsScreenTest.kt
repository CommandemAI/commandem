package app.commandem.android.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import app.commandem.android.model.ChatSession
import app.commandem.android.ui.theme.CommandemTheme
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Device-run only: needs an emulator, so the host gate compiles it but does not run it. */
@RunWith(AndroidJUnit4::class)
class ChatsScreenTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun oneTapOpensTheChat() {
        val session = ChatSession("s1", "claude", "Fix it", null, 3, null, null)
        var opened: ChatRow? = null
        compose.setContent {
            CommandemTheme {
                ChatsScreen(LoadState.Loaded(chatRows(listOf("p" to listOf(session)))), onOpen = { opened = it })
            }
        }
        compose.onNodeWithTag("chats.item.s1").performClick()
        assertEquals("p", opened?.project)
    }
}
