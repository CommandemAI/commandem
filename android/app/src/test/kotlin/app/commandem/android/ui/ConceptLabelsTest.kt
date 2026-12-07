package app.commandem.android.ui

import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Test

/** ConceptLabels must equal contract/vocab.json concept_labels, concept by concept. */
class ConceptLabelsTest {
    private val labels = Json.parseToJsonElement(
        generateSequence(File("").absoluteFile) { it.parentFile }
            .map { File(it, "contract/vocab.json") }
            .first { it.isFile }
            .readText(),
    ).jsonObject.getValue("concept_labels").jsonObject

    @Test
    fun clientConstantsEqualVocab() {
        assertEquals(labels.keys, ConceptLabels.ALL.keys)
        for ((id, concept) in ConceptLabels.ALL) {
            val o = labels.getValue(id).jsonObject
            assertEquals("$id singular", o.getValue("singular").jsonPrimitive.content, concept.singular)
            assertEquals("$id plural", o.getValue("plural").jsonPrimitive.content, concept.plural)
        }
    }

    @Test
    fun botsScreenWordingUsesVocab() {
        val loadouts = labels.getValue("loadout").jsonObject.getValue("plural").jsonPrimitive.content
        val templates = labels.getValue("squadron_template").jsonObject.getValue("plural").jsonPrimitive.content
        assertEquals(templates, BotsModel.templatesHeading)
        assertEquals(loadouts, BotsModel.loadoutsHeading)
        assertEquals("Read-only. $templates and $loadouts are authored on the Mac.", BotsModel.readOnlyNote)
    }
}
