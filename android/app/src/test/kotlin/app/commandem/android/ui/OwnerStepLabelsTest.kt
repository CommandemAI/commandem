package app.commandem.android.ui

import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * The words for the owner-step list and the Admiral entry are
 * contract/vocab.json owner_step_labels, the same on web, iOS and Android.
 * Rewording either side fails here (Go: TestOwnerStepLabelsMatchContract,
 * Swift: WireVocabTests).
 */
class OwnerStepLabelsTest {
    private val labels = Json.parseToJsonElement(
        generateSequence(File("").absoluteFile) { it.parentFile }
            .map { File(it, "contract/vocab.json") }
            .first { it.isFile }
            .readText(),
    ).jsonObject.getValue("owner_step_labels").jsonObject

    @Test
    fun screenLabelsAreTheVocab() {
        assertEquals(labels.getValue("your_steps").jsonPrimitive.content, YOUR_STEPS_LABEL)
        assertEquals(labels.getValue("admiral").jsonPrimitive.content, ADMIRAL_LABEL)
    }
}
