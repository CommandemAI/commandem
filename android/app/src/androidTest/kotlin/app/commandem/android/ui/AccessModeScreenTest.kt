package app.commandem.android.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.assertIsOn
import androidx.compose.ui.test.assertTextContains
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.test.ext.junit.runners.AndroidJUnit4
import app.commandem.android.data.ChatEvent
import app.commandem.android.data.CommandemApi
import app.commandem.android.data.InMemoryAccessModeStore
import app.commandem.android.data.InMemorySecuritySettingsStore
import app.commandem.android.data.MutationAccess
import app.commandem.android.data.OwnerAuthResult
import app.commandem.android.data.OwnerGate
import app.commandem.android.data.OwnerUnlockSession
import app.commandem.android.model.Approval
import app.commandem.android.model.ApprovalsResponse
import app.commandem.android.model.ChatOptionsResponse
import app.commandem.android.model.ChatSessionTranscript
import app.commandem.android.model.ChatSessionsResponse
import app.commandem.android.model.InboxResponse
import app.commandem.android.model.PairDevicesResponse
import app.commandem.android.model.ProjectDetail
import app.commandem.android.model.QueueResponse
import app.commandem.android.model.RoadmapResponse
import app.commandem.android.model.StatusResponse
import app.commandem.android.ui.theme.CommandemTheme
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * The Access menu in the real composer and the scope menu on the real
 * approval card, with a scripted owner check in place of BiometricPrompt.
 */
@RunWith(AndroidJUnit4::class)
class AccessModeScreenTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private var nextAuth: OwnerAuthResult = OwnerAuthResult.Success
    private var prompts = 0
    private fun gate(required: Boolean) = OwnerGate(
        InMemorySecuritySettingsStore(required),
        OwnerUnlockSession(authenticator = { prompts++; nextAuth }, now = { 0L }),
    )

    private class RecordingApi : CommandemApi {
        val sentModes = mutableListOf<String>()
        val decisions = mutableListOf<Pair<String, String>>()
        override suspend fun mutationAccess() = MutationAccess(canMutate = true, reason = null)
        override suspend fun sendChatTurn(
            project: String, resume: String, message: String, idempotencyKey: String,
            agent: String, mode: String, model: String, effort: String,
            approve: Boolean,
            steering: Boolean,
            onEvent: suspend (ChatEvent) -> Unit,
        ) { sentModes.add(mode) }
        override suspend fun approvals() = ApprovalsResponse(
            listOf(Approval("a1", "Fixture", "Bash", "Synthetic preview", null, "Bash(ls:*)", "gate", null, null)), 1,
        )
        override suspend fun approvalDecision(id: String, decision: String, reason: String, scope: String) {
            decisions.add(decision to scope)
        }
        override suspend fun status(): StatusResponse = throw NotImplementedError()
        override suspend fun project(name: String): ProjectDetail = throw NotImplementedError()
        override suspend fun inbox(): InboxResponse = throw NotImplementedError()
        override suspend fun queue(limit: Int): QueueResponse = throw NotImplementedError()
        override suspend fun dispatch(action: String, project: String, flags: Map<String, String>) = throw NotImplementedError()
        override suspend fun sessions(project: String, provider: String): ChatSessionsResponse = throw NotImplementedError()
        override suspend fun sessionMessages(project: String, id: String, provider: String, before: Int?, limit: Int?): ChatSessionTranscript =
            throw NotImplementedError()
        override suspend fun chatOptions(project: String?): ChatOptionsResponse = throw NotImplementedError()
        override suspend fun roadmap(): RoadmapResponse = throw NotImplementedError()
        override suspend fun pairDevices(): PairDevicesResponse = throw NotImplementedError()
    }

    private fun send(text: String) {
        compose.onNodeWithTag("chat.composer").performTextInput(text)
        compose.onNodeWithTag("chat.send").performClick()
        compose.waitForIdle()
    }

    @Test
    fun theChosenModeIsSentAndFullWaitsForTheCheck() {
        val api = RecordingApi()
        val store = InMemoryAccessModeStore()
        val gate = gate(required = true)
        compose.setContent {
            CommandemTheme { ChatScreenHost(api = api, projectName = "p", sessionId = null, accessModeStore = store, ownerGate = gate) }
        }
        compose.onNodeWithTag("chat.access").assertTextContains("Access: Ask")
        send("one")
        compose.onNodeWithTag("chat.access").performClick()
        compose.onNodeWithTag("chat.access.option.acceptEdits").performClick()
        compose.onNodeWithTag("chat.access").assertTextContains("Access: Accept edits")
        send("two")

        nextAuth = OwnerAuthResult.Canceled
        compose.onNodeWithTag("chat.access").performClick()
        compose.onNodeWithTag("chat.access.option.bypassPermissions").performClick()
        compose.onNodeWithTag("chat.access").assertTextContains("Access: Accept edits")
        send("three")

        nextAuth = OwnerAuthResult.Success
        compose.onNodeWithTag("chat.access").performClick()
        compose.onNodeWithTag("chat.access.option.bypassPermissions").performClick()
        compose.onNodeWithTag("chat.access").assertTextContains("Access: Custom auto")
        compose.onNodeWithTag("unlock.indicator").assertIsDisplayed()
        send("four")
        compose.onNodeWithTag("unlock.lockNow").performClick()
        compose.onNodeWithTag("unlock.indicator").assertDoesNotExist()

        compose.runOnIdle {
            assertEquals(listOf("default", "acceptEdits", "acceptEdits", "bypassPermissions"), api.sentModes)
            assertEquals(2, prompts)
        }
    }

    @Test
    fun geminiShowsItsWarningAndCannotChoosePlan() {
        compose.setContent {
            CommandemTheme {
                ChatScreen(
                    title = "p", messages = emptyList(), loadState = LoadState.Loaded(Unit), draft = "",
                    onDraftChange = {}, onSend = {}, onOptionSelected = {},
                    mutationAccess = MutationAccess(canMutate = true, reason = null),
                    accessAgent = "gemini", accessMode = "default",
                )
            }
        }
        // Gemini: Plan is listed, disabled, and the Ask warning shows.
        compose.onNodeWithTag("chat.access.warning").assertTextContains("Gemini can skip your Ask and Deny rules", substring = true)
        compose.onNodeWithTag("chat.access").performClick()
        compose.onNodeWithTag("chat.access.option.plan").assertIsNotEnabled()
        compose.onNodeWithTag("chat.access.option.auto").assertDoesNotExist()
    }

    @Test
    fun aRememberedScopeWaitsForTheCheckAndAllowOnceDoesNot() {
        val api = RecordingApi()
        val gate = gate(required = true)
        compose.setContent { CommandemTheme { ApprovalsScreenHost(api = api, ownerGate = gate) } }
        compose.waitUntil(5_000) { compose.onAllNodes(androidx.compose.ui.test.hasTestTag("approvals.item.a1")).fetchSemanticsNodes().isNotEmpty() }

        nextAuth = OwnerAuthResult.Canceled
        compose.onNodeWithTag("approvals.always.a1").performClick()
        compose.onNodeWithTag("approvals.scope.a1.project").performClick()
        compose.runOnIdle { assertEquals(emptyList<Pair<String, String>>(), api.decisions) }

        nextAuth = OwnerAuthResult.Success
        compose.onNodeWithTag("approvals.always.a1").performClick()
        compose.onNodeWithTag("approvals.scope.a1.project").performClick()
        compose.runOnIdle { assertEquals(listOf("allow" to "project"), api.decisions) }

        compose.onNodeWithTag("unlock.lockNow").performClick()
        compose.onNodeWithTag("approvals.allow.a1").performClick()
        compose.runOnIdle {
            assertEquals(listOf("allow" to "project", "allow" to ""), api.decisions)
            assertEquals(2, prompts)
        }
    }

    @Test
    fun theSecuritySettingIsOffAndTurningItOffNeedsACheck() {
        val gate = gate(required = false)
        compose.setContent { CommandemTheme { SettingsScreenHost(ownerGate = gate) } }
        compose.onNodeWithTag("settings.requireOwnerCheck").assertIsOff()
        compose.onNodeWithTag("settings.requireOwnerCheck").performClick()
        compose.onNodeWithTag("settings.requireOwnerCheck").assertIsOn()
        compose.runOnIdle { assertEquals(0, prompts) }
        nextAuth = OwnerAuthResult.Canceled
        compose.onNodeWithTag("settings.requireOwnerCheck").performClick()
        compose.onNodeWithTag("settings.requireOwnerCheck").assertIsOn()
        nextAuth = OwnerAuthResult.Success
        compose.onNodeWithTag("settings.requireOwnerCheck").performClick()
        compose.onNodeWithTag("settings.requireOwnerCheck").assertIsOff()
    }
}
