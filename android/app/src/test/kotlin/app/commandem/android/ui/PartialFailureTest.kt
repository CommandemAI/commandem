package app.commandem.android.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import app.commandem.android.data.ApiException
import app.commandem.android.model.ChatSession
import app.commandem.android.ui.theme.CommandemTheme
import java.io.IOException
import java.time.Instant
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * A read that partly fails is never a clean "all clear" or "no chats": the
 * owner is told which read failed and offered Try again. Mission m-10ee9e67,
 * mobile audit items 1 and 2.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class PartialFailureTest {
    @get:Rule
    val rule = createAndroidComposeRule<ComponentActivity>()

    private val boom = Result.failure<List<Nothing>>(ApiException("down", 503))
    private val none = Result.success(emptyList<Nothing>())

    @Test
    fun needsYouWithOneFailedFeedIsNotAnAllClear() {
        val load = needsYouLoad(approvals = boom, attention = none, inbox = none)
        assertEquals(LoadState.Loaded(emptyList<NeedsYouRow>()), load.state)
        assertNotNull(load.partial)
        assertTrue(load.partial!!, load.partial!!.contains("approvals"))
    }

    @Test
    fun needsYouWithEveryFeedFailedIsAnError() {
        val load = needsYouLoad(boom, boom, boom)
        assertTrue(load.state is LoadState.Error)
        assertEquals(ReadFailure.words(ReadFailure.Kind.SERVER), (load.state as LoadState.Error).message)
    }

    @Test
    fun needsYouWithNoFailureHasNoWarning() {
        val load = needsYouLoad(none, none, none)
        assertNull(load.partial)
    }

    @Test
    fun needsYouScreenShowsTheWarningInsteadOfNothingNeedsYouAndRetries() {
        var retries = 0
        rule.setContent {
            CommandemTheme {
                ProvideReadRetry(onRetry = { retries++ }) {
                    NeedsYouScreen(state = LoadState.Loaded(emptyList()), partial = "Could not read your approvals. This list may be incomplete.")
                }
            }
        }
        rule.onNodeWithTag("needsyou.partial").assertIsDisplayed()
        rule.onNodeWithText("Nothing needs you.").assertDoesNotExist()
        rule.onNodeWithTag("error.retry").performClick()
        assertEquals(1, retries)
    }

    private fun session(id: String) = ChatSession(id, "claude", id, Instant.ofEpochSecond(5), 1, null, null)

    @Test
    fun chatsWhereEveryProjectFailedIsAnErrorNotAnEmptyList() {
        val load = chatsLoad(listOf("a" to Result.failure(IOException("x")), "b" to Result.failure(IOException("y"))))
        assertTrue(load.state is LoadState.Error)
    }

    @Test
    fun chatsWhereSomeProjectsFailedKeepsTheRowsAndSaysHowMany() {
        val load = chatsLoad(listOf("a" to Result.success(listOf(session("a1"))), "b" to Result.failure(IOException("y"))))
        assertEquals(listOf("a1"), (load.state as LoadState.Loaded).value.map { it.session.id })
        assertTrue(load.partial!!, load.partial!!.contains("1 project"))
    }

    @Test
    fun chatsWithNoFailureHasNoWarningAndAnEmptyListIsStillEmpty() {
        val load = chatsLoad(listOf("a" to Result.success(emptyList<ChatSession>())))
        assertEquals(LoadState.Loaded(emptyList<ChatRow>()), load.state)
        assertNull(load.partial)
        assertEquals(LoadState.Loaded(emptyList<ChatRow>()), chatsLoad(emptyList()).state)
    }

    @Test
    fun chatsScreenShowsTheWarningNotNoChatsYetWhenEmptyAndPartial() {
        rule.setContent {
            CommandemTheme { ChatsScreen(state = LoadState.Loaded(emptyList()), partial = "Could not read chats for 2 projects.") }
        }
        rule.onNodeWithTag("chats.partial").assertIsDisplayed()
        rule.onNodeWithText("No chats yet. Open a project in Fleet to start one.").assertDoesNotExist()
    }
}
