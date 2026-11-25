package app.commandem.android.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import app.commandem.android.data.Connection
import app.commandem.android.data.CredentialStore
import app.commandem.android.data.DemoCommandemApi
import app.commandem.android.data.FixtureStatusRepository
import app.commandem.android.ui.theme.CommandemTheme
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class DemoModeTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun setupOpensOfflineSamplesAndExitsWithoutConstructingLiveClient() {
        var credentialReads = 0
        val credentials = object : CredentialStore {
            override fun load(): Connection? {
                credentialReads++
                return null
            }

            override fun save(connection: Connection) = error("Demo saved a connection")
            override fun clear() = error("Demo cleared a connection")
        }
        val fixtures = FixtureStatusRepository(compose.activity.applicationContext)
        compose.setContent {
            CommandemTheme {
                CommandemNavHost(
                    credentialStore = credentials,
                    apiFactory = { error("Demo constructed a live client") },
                    demoApiFactory = { DemoCommandemApi(fixtures::load) },
                )
            }
        }

        compose.onNodeWithText("Try demo").performClick()
        compose.onNodeWithText("Demo · Sample data").assertIsDisplayed()
        compose.waitUntil(5_000) {
            compose.onAllNodes(androidx.compose.ui.test.hasText("aurora-api"))
                .fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("aurora-api").assertIsDisplayed()
        compose.runOnIdle { assertEquals(1, credentialReads) }
        compose.onNodeWithText("Exit demo").performClick()
        compose.onNodeWithText("Try demo").assertIsDisplayed()
        compose.runOnIdle { assertEquals(2, credentialReads) }
    }
}
