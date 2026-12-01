package app.commandem.android.ui

import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Test

/** The app tabs match the order and labels in the shared wire contract. */
class AppTabsTest {
    private fun vocab() = Json.parseToJsonElement(
        generateSequence(File("").absoluteFile) { it.parentFile }
            .map { File(it, "contract/vocab.json") }
            .first { it.isFile }
            .readText(),
    ).jsonObject

    @Test
    fun tabIdsMatchVocabInOrder() {
        val ids = vocab().getValue("app_tabs").jsonArray.map { it.jsonPrimitive.content }
        assertEquals(ids, AppTabs.all.map { it.id })
    }

    @Test
    fun tabLabelsMatchVocab() {
        val labels = vocab().getValue("app_tab_labels").jsonObject.mapValues { it.value.jsonPrimitive.content }
        assertEquals(labels, AppTabs.all.associate { it.id to it.label })
    }

    @Test
    fun exactlyFourTabs() {
        assertEquals(4, AppTabs.all.size)
    }
}
