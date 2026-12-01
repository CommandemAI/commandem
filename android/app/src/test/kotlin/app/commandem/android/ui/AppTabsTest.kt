package app.commandem.android.ui

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * The strict iOS/Android pair: exactly four top-level tabs, in the order and
 * with the labels the shared vocabulary names (contract/vocab.json app_tabs and
 * app_tab_labels). When vocab.json does not carry the keys yet (the lane that
 * adds them lands separately) the test falls back to the same values stubbed
 * here, so it stays a real check of Android against the agreed wire values.
 */
class AppTabsTest {
    private val stubIds = listOf("needs_you", "chats", "fleet", "bridge")
    private val stubLabels = mapOf("needs_you" to "Needs you", "chats" to "Chats", "fleet" to "Fleet", "bridge" to "Bridge")

    private fun vocabText(): String? {
        var dir: File? = File("").absoluteFile
        while (dir != null) {
            val f = File(dir, "contract/vocab.json")
            if (f.isFile) return f.readText()
            dir = dir.parentFile
        }
        return null
    }

    private fun vocabIds(): List<String> {
        val text = vocabText() ?: return stubIds
        val m = Regex("\"app_tabs\"\\s*:\\s*\\[([^\\]]*)]").find(text) ?: return stubIds
        return Regex("\"([^\"]+)\"").findAll(m.groupValues[1]).map { it.groupValues[1] }.toList()
    }

    private fun vocabLabels(): Map<String, String> {
        val text = vocabText() ?: return stubLabels
        val m = Regex("\"app_tab_labels\"\\s*:\\s*\\{([^}]*)}").find(text) ?: return stubLabels
        return Regex("\"([^\"]+)\"\\s*:\\s*\"([^\"]+)\"").findAll(m.groupValues[1])
            .associate { it.groupValues[1] to it.groupValues[2] }
    }

    @Test
    fun tabIdsMatchVocabInOrder() {
        assertEquals(vocabIds(), AppTabs.all.map { it.id })
    }

    @Test
    fun tabLabelsMatchVocab() {
        val labels = vocabLabels()
        assertEquals(AppTabs.all.map { labels[it.id] }, AppTabs.all.map { it.label })
        assertEquals(stubLabels, AppTabs.all.associate { it.id to it.label })
    }

    @Test
    fun exactlyFourTabs() {
        assertEquals(4, AppTabs.all.size)
    }
}
