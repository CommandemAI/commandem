package app.commandem.android.ui

import android.graphics.Bitmap
import androidx.activity.ComponentActivity
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.espresso.Espresso.closeSoftKeyboard
import androidx.test.platform.app.InstrumentationRegistry
import app.commandem.android.data.MutationAccess
import app.commandem.android.model.Approval
import app.commandem.android.model.ApprovalsResponse
import app.commandem.android.model.Bucket
import app.commandem.android.model.ChatMessage
import app.commandem.android.model.ProjectDetail
import app.commandem.android.model.QueueResponse
import app.commandem.android.model.Run
import app.commandem.android.ui.theme.CommandemTheme
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Synthetic presentation state only: no saved configuration, HTTP, provider,
 * external intent, real approval, or physical-device interaction. */
@RunWith(AndroidJUnit4::class)
class MutationScopeScreenTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val allowed = MutationAccess(canMutate = true, reason = null)
    private val readOnly = MutationAccess(canMutate = false, reason = "Read-only fixture device.")

    @Test
    fun readScopeKeepsApprovalVisibleButDisablesBothDecisions() {
        var callbacks = 0
        compose.setContent {
            CommandemTheme {
                ApprovalsScreen(
                    state = LoadState.Loaded(ApprovalsResponse(listOf(Approval("fixture-approval", "Fixture", "Read", "Synthetic preview", null, null, "gate", null, null)), 1)),
                    onDecide = { _, _ -> callbacks++ },
                    mutationAccess = readOnly,
                )
            }
        }
        compose.onNodeWithTag("approvals.item.fixture-approval").assertIsDisplayed()
        compose.onNodeWithTag("approvals.allow.fixture-approval").assertIsNotEnabled()
        compose.onNodeWithTag("approvals.deny.fixture-approval").assertIsNotEnabled()
        compose.onNodeWithText(readOnly.reason!!).assertIsDisplayed()
        compose.runOnIdle { assertEquals(0, callbacks) }
        screenshot("scope_read_approvals")
    }

    @Test
    fun unknownScopeDisablesAnExecutingRunsKillWhileAllowedOppositeFires() {
        val access = mutableStateOf(allowed)
        var killed: String? = null
        val run = Run(runId = "fixture-run", project = "Fixture", task = "Synthetic task", phase = "executing", kind = null, account = null, err = null, outTokens = 0, startedAt = null, live = null, node = null, swarmId = null, swarmWorker = null)
        compose.setContent {
            CommandemTheme {
                QueueScreen(state = LoadState.Loaded(QueueResponse(listOf(run), 1, mapOf("executing" to 1))), onKill = { killed = it }, mutationAccess = access.value)
            }
        }
        compose.onNodeWithTag("queue.kill.fixture-run").assertIsEnabled().performClick()
        compose.runOnIdle {
            assertEquals("fixture-run", killed)
            killed = null
            access.value = MutationAccess.Unknown
        }
        compose.onNodeWithTag("queue.kill.fixture-run").assertIsNotEnabled()
        compose.onNodeWithText(MutationAccess.Unknown.reason!!).assertIsDisplayed()
        compose.runOnIdle { assertEquals(null, killed) }
        screenshot("scope_unknown_queue")
    }

    @Test
    fun readScopeDisablesEnqueueEvenWithAnAlreadyEnteredTask() {
        val access = mutableStateOf(allowed)
        var mutations = 0
        val project = ProjectDetail(name = "Fixture", workingDir = null, bucket = Bucket.ACTIVE, summary = "Synthetic project", suggest = null, gitBranch = null, gitDirty = false, gitAhead = 0, gitBehind = 0, checks = emptyList())
        compose.setContent {
            CommandemTheme {
                ProjectDetailScreen(state = LoadState.Loaded(project), onAck = { mutations++ }, onSnooze = { mutations++ }, onEnqueue = { mutations++ }, mutationAccess = access.value)
            }
        }
        compose.onNodeWithTag("project.enqueueTask").performTextInput("Synthetic queued task")
        closeSoftKeyboard()
        compose.onNodeWithTag("project.enqueue").assertIsEnabled()
        compose.runOnIdle { access.value = readOnly }
        compose.onNodeWithTag("project.enqueueTask").assertIsNotEnabled()
        compose.onNodeWithTag("project.enqueue").assertIsNotEnabled()
        compose.onNodeWithTag("project.ack").assertIsNotEnabled()
        compose.onNodeWithTag("project.snooze").assertIsNotEnabled()
        compose.onNodeWithText(readOnly.reason!!).assertIsDisplayed()
        compose.runOnIdle { assertEquals(0, mutations) }
        screenshot("scope_read_project")
    }

    @Test
    fun readScopeDisablesNonblankChatAndReplyOptionsWithoutHidingTranscript() {
        var callbacks = 0
        val message = ChatMessage("assistant", "Synthetic choice\n```options\nSynthetic reply\n```", null, emptyList())
        compose.setContent {
            CommandemTheme {
                ChatScreen(title = "Fixture chat", messages = listOf(message), loadState = LoadState.Loaded(Unit), draft = "Synthetic nonblank draft", onDraftChange = { callbacks++ }, onSend = { callbacks++ }, onOptionSelected = { callbacks++ }, mutationAccess = readOnly)
            }
        }
        compose.onNodeWithTag("chat.transcript").assertIsDisplayed()
        compose.onNodeWithTag("chat.composer").assertIsNotEnabled()
        compose.onNodeWithTag("chat.send").assertIsNotEnabled()
        compose.onNodeWithTag("chat.option.Synthetic reply").assertIsNotEnabled()
        compose.onNodeWithText(readOnly.reason!!).assertIsDisplayed()
        compose.runOnIdle { assertEquals(0, callbacks) }
        screenshot("scope_read_chat")
    }

    private fun screenshot(name: String) {
        val bitmap = compose.onRoot().captureToImage().asAndroidBitmap()
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val directory = checkNotNull(context.getExternalFilesDir("screenshots"))
        check(directory.isDirectory || directory.mkdirs())
        val file = File(directory, "$name.png")
        file.outputStream().use { check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, it)) }
        check(file.length() > 0)
    }
}
