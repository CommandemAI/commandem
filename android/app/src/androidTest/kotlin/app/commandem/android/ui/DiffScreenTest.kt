package app.commandem.android.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import app.commandem.android.model.RunDiff
import app.commandem.android.ui.theme.CommandemTheme
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** The Diff screen's three levels render: branches, files, one file's patch. */
@RunWith(AndroidJUnit4::class)
class DiffScreenTest {
    @get:Rule
    val rule = createAndroidComposeRule<ComponentActivity>()

    private val diff = RunDiff(
        "aurora", "agent/x", "1 file changed",
        "diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-old\n+new\n", false,
    )

    @Test
    fun branchListShowsBranches() {
        rule.setContent {
            CommandemTheme { DiffScreen("aurora", LoadState.Loaded(listOf("agent/x")), null, null, null) }
        }
        rule.onNodeWithTag("diff.branch.agent/x").assertIsDisplayed()
    }

    @Test
    fun fileListThenPatch() {
        val openFile = mutableStateOf<Int?>(null)
        rule.setContent {
            CommandemTheme {
                DiffScreen(
                    "aurora", LoadState.Loaded(listOf("agent/x")), "agent/x", LoadState.Loaded(diff),
                    openFile.value, onOpenFile = { openFile.value = it },
                )
            }
        }
        rule.onNodeWithText("a.txt", substring = true).assertIsDisplayed()
        rule.onNodeWithTag("diff.file.0").performClick()
        rule.onNodeWithTag("diff.patch").assertIsDisplayed()
    }
}
