package app.commandem.android.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import app.commandem.android.data.Connection
import app.commandem.android.data.IncomingPairingLink
import app.commandem.android.data.PairingPayload
import app.commandem.android.data.PairingScanner
import app.commandem.android.model.PairResult
import app.commandem.android.ui.theme.CommandemTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

private class FakeScanner(private val result: () -> String?) : PairingScanner {
    var scans = 0
    override suspend fun scan(): String? {
        scans++
        return result()
    }
}

@RunWith(AndroidJUnit4::class)
class SetupScannerTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private class Recorder {
        val pairCalls = mutableListOf<List<String?>>()
        var connected: Connection? = null
    }

    private fun show(scanner: PairingScanner?, rec: Recorder, link: IncomingPairingLink? = null) {
        compose.setContent {
            CommandemTheme {
                SetupScreen(
                    testConnection = { },
                    pair = { url, code, _, pin ->
                        rec.pairCalls.add(listOf(url, code, pin))
                        PairResult(token = "tok-fake", name = "test", scope = "read", allowDispatch = false)
                    },
                    onConnected = { rec.connected = it },
                    scanner = scanner,
                    pairingLink = link,
                )
            }
        }
    }

    @Test
    fun noScanButtonWithoutAScanner() {
        show(null, Recorder())
        compose.onNodeWithTag("setup.screen").assertIsDisplayed()
        assertTrue(compose.onAllNodesWithTagCount("setup.scan") == 0)
    }

    @Test
    fun aSuccessfulScanFillsTheFormAndPairs() {
        val rec = Recorder()
        val scanner = FakeScanner { "commandem://pair?u=http://100.64.0.9:7375&c=123456" }
        show(scanner, rec)
        compose.onNodeWithTag("setup.scan").performClick()
        compose.waitUntil(5_000) { rec.connected != null }
        assertEquals(1, scanner.scans)
        assertEquals(listOf(listOf<String?>("http://100.64.0.9:7375", "123456", null)), rec.pairCalls)
        assertEquals("tok-fake", rec.connected?.token)
    }

    @Test
    fun aCancelledScanChangesNothing() {
        val rec = Recorder()
        val scanner = FakeScanner { null }
        show(scanner, rec)
        compose.onNodeWithTag("setup.scan").performClick()
        compose.waitForIdle()
        assertEquals(1, scanner.scans)
        assertTrue(rec.pairCalls.isEmpty())
        assertNull(rec.connected)
    }

    @Test
    fun aQrThatIsNotAPairingCodeShowsAnErrorAndDoesNotPair() {
        val rec = Recorder()
        show(FakeScanner { "https://example.test/menu" }, rec)
        compose.onNodeWithTag("setup.scan").performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithTagCount("setup.pairError") == 1
        }
        assertTrue(rec.pairCalls.isEmpty())
    }

    @Test
    fun anOpenedPairingLinkFillsTheFormWithoutPairing() {
        val rec = Recorder()
        show(null, rec, IncomingPairingLink(PairingPayload("https://mac.example.test:7375", "654321")))
        compose.onNodeWithText("https://mac.example.test:7375").assertIsDisplayed()
        compose.onNodeWithText("654321").assertIsDisplayed()
        assertTrue(rec.pairCalls.isEmpty())
    }

    private fun androidx.compose.ui.test.junit4.AndroidComposeTestRule<*, *>.onAllNodesWithTagCount(tag: String): Int =
        onAllNodes(androidx.compose.ui.test.hasTestTag(tag)).fetchSemanticsNodes().size
}
