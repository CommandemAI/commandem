package app.commandem.android.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import app.commandem.android.data.DemoData
import app.commandem.android.data.MutationAccess
import app.commandem.android.ui.theme.CommandemTheme
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Device-run only: needs an emulator, so the host gate compiles it but does not run it. */
@RunWith(AndroidJUnit4::class)
class NeedsYouScreenTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun approveIsOneTapOnTheRow() {
        val approval = DemoData.approvals.first()
        val approved = mutableListOf<String>()
        compose.setContent {
            CommandemTheme {
                NeedsYouScreen(
                    state = LoadState.Loaded(needsYouRows(listOf(approval), emptyList(), emptyList())),
                    mutationAccess = MutationAccess(canMutate = true, reason = null),
                    onApprove = { approved += it },
                )
            }
        }
        compose.onNodeWithTag("needsyou.approve.${approval.id}").assertIsDisplayed().performClick()
        assertEquals(listOf(approval.id), approved)
    }
}
