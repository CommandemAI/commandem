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
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.test.espresso.Espresso.closeSoftKeyboard
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import app.commandem.android.data.Connection
import app.commandem.android.data.MutationAccess
import app.commandem.android.model.ChatSession
import app.commandem.android.model.ChatSessionsResponse
import app.commandem.android.model.PairResult
import app.commandem.android.model.RoadmapMission
import app.commandem.android.model.RoadmapProjectRollup
import app.commandem.android.model.RoadmapResponse
import app.commandem.android.ui.theme.CommandemTheme
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Feature verification with synthetic domain state and injected callbacks.
 * No HTTP, provider, credential store, or physical-device action is used. */
@RunWith(AndroidJUnit4::class)
class P2ReadScreensTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun setupUsesThePrimaryCodeExchangeAndKeepsAdvancedEntryVisible() {
        var pairingCalls = 0
        var advancedCalls = 0
        var submitted: Pair<String, String>? = null
        var connected: Connection? = null
        compose.setContent {
            CommandemTheme {
                SetupScreen(
                    testConnection = { advancedCalls++ },
                    pair = { url, code, _, _ ->
                        pairingCalls++
                        submitted = url to code
                        PairResult("synthetic-ui-opaque-token", "Example phone", "read", true)
                    },
                    onConnected = { connected = it },
                )
            }
        }
        compose.onNodeWithTag("setup.screen").assertIsDisplayed()
        compose.onNodeWithTag("setup.pair").assertIsNotEnabled()
        compose.onNodeWithTag("setup.connect").assertIsNotEnabled()
        compose.onNodeWithTag("setup.pairUrl").performTextInput("http://127.0.0.1:7375")
        compose.onNodeWithTag("setup.pairCode").performTextInput("123456")
        closeSoftKeyboard()
        compose.onNodeWithTag("setup.pair").assertIsEnabled().performClick()
        compose.runOnIdle {
            assertEquals(1, pairingCalls)
            assertEquals(0, advancedCalls)
            assertEquals("http://127.0.0.1:7375" to "123456", submitted)
            assertNotNull(connected)
            assertEquals("http://127.0.0.1:7375", connected!!.baseUrl)
            assertTrue("synthetic opaque token changed at the callback boundary", connected!!.token == "synthetic-ui-opaque-token")
        }
        compose.onNodeWithText("Advanced: manual token").assertIsDisplayed()
        compose.onNodeWithTag("setup.url").assertIsDisplayed()
        compose.onNodeWithTag("setup.token").assertIsDisplayed()
        compose.onNodeWithTag("setup.connect").assertIsDisplayed().assertIsNotEnabled()
        screenshot("p2_setup_pairing")
    }

    @Test
    fun sessionHistoryStaysReadableAndNavigableWithScopedNewChatControl() {
        val access = mutableStateOf(MutationAccess(reason = "Read-only fixture device."))
        var selected: String? = null
        var newChats = 0
        val sessions = listOf(
            ChatSession("fixture-session", "claude", "Fixture continuation", null, 3, null, null),
            ChatSession("fixture-lane-session", "codex", "Fixture lane review", null, 1, "Fixture-workbench", "fixture-lane"),
        )
        compose.setContent {
            CommandemTheme {
                ChatSessionsScreen(
                    projectName = "Fixture",
                    state = LoadState.Loaded(ChatSessionsResponse("Fixture", "claude", sessions)),
                    onSessionClick = { selected = it.id },
                    onNewChat = { newChats++ },
                    mutationAccess = access.value,
                )
            }
        }
        compose.onNodeWithTag("sessions.list").assertIsDisplayed()
        compose.onNodeWithText("Fixture continuation").assertIsDisplayed()
        compose.onNodeWithText("Fixture lane review").assertIsDisplayed()
        compose.onNodeWithTag("sessions.new").assertIsNotEnabled()
        compose.onNodeWithTag("sessions.item.fixture-session").performClick()
        compose.runOnIdle {
            assertEquals("fixture-session", selected)
            assertEquals(0, newChats)
            access.value = MutationAccess(canMutate = true, reason = null)
        }
        compose.onNodeWithTag("sessions.new").assertIsEnabled().performClick()
        compose.runOnIdle {
            assertEquals(1, newChats)
            access.value = MutationAccess(reason = "Read-only fixture device.")
        }
        compose.onNodeWithTag("sessions.new").assertIsNotEnabled()
        compose.onNodeWithText("Read-only fixture device.").assertIsDisplayed()
        screenshot("p2_chat_sessions")
    }

    @Test
    fun roadmapShowsTheRollupAndMissionProgressAndKeepsBackNavigation() {
        var backCalls = 0
        val missions = listOf(
            RoadmapMission("Fixture", "fixture-mission", 1, "Fixture client reconciliation", "now", null, "2026-10-30", 1, 3),
            RoadmapMission("Fixture", "fixture-done", 2, "Fixture completed groundwork", "done", null, null, 2, 2),
        )
        val response = RoadmapResponse(listOf(RoadmapProjectRollup("Fixture", "Fixture client reconciliation", 1, 2)), 1, 1, 2, missions, emptyList())
        compose.setContent {
            CommandemTheme {
                RoadmapScreen(LoadState.Loaded(response), onBack = { backCalls++ })
            }
        }
        compose.onNodeWithTag("roadmap.list").assertIsDisplayed()
        compose.onNodeWithText("1/2 Missions done · 1 project(s) active").assertIsDisplayed()
        compose.onNodeWithTag("roadmap.mission.Fixture.1").assertIsDisplayed()
        compose.onNodeWithText("Fixture client reconciliation").assertIsDisplayed()
        compose.onNodeWithText("1/3 tasks").assertIsDisplayed()
        compose.onNodeWithText("Due 2026-10-30").assertIsDisplayed()
        compose.onNodeWithTag("roadmap.mission.Fixture.2").assertIsDisplayed()
        compose.onNodeWithText("Fixture completed groundwork").assertIsDisplayed()
        compose.onNodeWithContentDescription("Back").performClick()
        compose.runOnIdle { assertEquals(1, backCalls) }
        screenshot("p2_roadmap")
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
