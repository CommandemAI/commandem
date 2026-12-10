package app.commandem.android.data

import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The per-agent mode table, labels and warnings match the Mac's ChatModePrefs. */
class AccessModesTest {
    @Test
    fun eachAgentOffersTheMacsModes() {
        assertEquals(listOf("plan", "default", "acceptEdits", "auto", "bypassPermissions"), AccessModes.modes("claude"))
        assertEquals(listOf("plan", "default", "acceptEdits", "auto", "bypassPermissions"), AccessModes.modes("codex"))
        assertEquals(listOf("plan", "default", "acceptEdits", "bypassPermissions"), AccessModes.modes("gemini"))
        assertEquals(listOf("default", "acceptEdits", "plan", "bypassPermissions"), AccessModes.modes("antigravity"))
        assertEquals(listOf("default", "bypassPermissions"), AccessModes.modes("grok"))
    }

    @Test
    fun labelsUseTheSharedWords() {
        assertEquals("Plan", AccessModes.label("plan", "claude"))
        assertEquals("Ask", AccessModes.label("default", "claude"))
        assertEquals("Accept edits", AccessModes.label("acceptEdits", "claude"))
        assertEquals("Auto", AccessModes.label("auto", "claude"))
        assertEquals("Custom auto", AccessModes.label("bypassPermissions", "claude"))
        assertEquals("Default", AccessModes.label("default", "antigravity"))
    }

    @Test
    fun autoIsOfferedWhereTheMacOffersItWithTheMacsWords() {
        for (agent in listOf("claude", "codex")) {
            assertEquals(3, AccessModes.modes(agent).indexOf("auto")) // after Accept edits, before Full
            assertTrue(AccessModes.selectable("auto", agent))
            assertEquals("Auto", AccessModes.label("auto", agent))
        }
        assertEquals("Claude approves safe actions itself", AccessModes.description("auto", "claude"))
        assertEquals("Codex approves safe actions itself", AccessModes.description("auto", "codex"))
        for (agent in listOf("gemini", "antigravity", "local", "grok", "muse")) {
            assertFalse("$agent has no Auto", AccessModes.modes(agent).contains("auto"))
        }
    }

    @Test
    fun planIsUnavailableForGeminiAndCopilotWithAReason() {
        for (agent in listOf("gemini", "copilot", "acp:copilot")) {
            assertTrue("$agent lists Plan", AccessModes.modes(agent).contains("plan"))
            assertFalse("$agent cannot choose Plan", AccessModes.selectable("plan", agent))
            val reason = AccessModes.unavailableReason("plan", agent)
            assertNotNull(reason)
            assertTrue(reason!!.startsWith("Plan is unavailable for "))
        }
        assertTrue(AccessModes.unavailableReason("plan", "gemini")!!.contains("Gemini"))
        assertTrue(AccessModes.unavailableReason("plan", "acp:copilot")!!.contains("Copilot"))
        assertNull(AccessModes.unavailableReason("plan", "claude"))
        assertTrue(AccessModes.selectable("plan", "claude"))
    }

    @Test
    fun modesAnAgentDoesNotListAreNotSelectable() {
        assertFalse(AccessModes.selectable("auto", "gemini"))
        assertFalse(AccessModes.selectable("plan", "grok"))
        assertFalse(AccessModes.selectable("dontAsk", "claude"))
        assertFalse(AccessModes.selectable("nonsense", "claude"))
    }

    @Test
    fun aStoredModeTheAgentCannotRunFallsBackToAsk() {
        assertEquals("default", AccessModes.effective("plan", "gemini"))
        assertEquals("default", AccessModes.effective("auto", "grok"))
        assertEquals("default", AccessModes.effective(null, "claude"))
        assertEquals("default", AccessModes.effective("nonsense", "claude"))
        assertEquals("acceptEdits", AccessModes.effective("acceptEdits", "claude"))
    }

    @Test
    fun geminiWarnsThatItCanSkipAskAndDenyRules() {
        assertEquals(
            "Gemini can skip your Ask and Deny rules for commands or edits it trusts or runs through helper agents.",
            AccessModes.warning("gemini", "default"),
        )
        assertEquals(
            "Gemini can skip your Ask and Deny rules for commands it trusts, edits it accepts, or actions run by helper agents.",
            AccessModes.warning("gemini", "acceptEdits"),
        )
        assertEquals(
            "In YOLO, Gemini can run commands and change files without checking your Ask and Deny rules.",
            AccessModes.warning("gemini", "bypassPermissions"),
        )
        assertNull(AccessModes.warning("claude", "default"))
        assertNotNull(AccessModes.warning("antigravity", "bypassPermissions"))
    }

    @Test
    fun everyModeIdIsInTheSharedVocabulary() {
        val vocab = listOf("../../contract/vocab.json", "../contract/vocab.json").map(::File).first { it.exists() }
        val wire = Json.parseToJsonElement(vocab.readText()).jsonObject.getValue("chat_modes").jsonArray
            .map { it.jsonPrimitive.content }.toSet()
        val offered = listOf("claude", "codex", "gemini", "antigravity", "grok", "local", "acp:copilot")
            .flatMap(AccessModes::modes).toSet()
        assertEquals(emptySet<String>(), offered - wire)
        assertTrue(offered.containsAll(listOf("plan", "default", "acceptEdits", "bypassPermissions")))
    }

    private fun displayRows(): List<Pair<String, String>> {
        val file = listOf("../../contract/agent_display.json", "../contract/agent_display.json").map(::File).first { it.exists() }
        return Json.parseToJsonElement(file.readText()).jsonObject["agents"]!!.jsonArray.map {
            it.jsonObject["id"]!!.jsonPrimitive.content to it.jsonObject["label"]!!.jsonPrimitive.content
        }
    }

    private fun drift(rows: List<Pair<String, String>>) =
        rows.filter { (id, label) -> AccessModes.agentLabel(id) != label }.map { it.first }

    @Test
    fun agentLabelsEqualTheSharedAgentDisplayContract() {
        val rows = displayRows()
        assertTrue(rows.size >= 8)
        assertEquals(emptyList<String>(), drift(rows))
    }

    @Test
    fun agentLabelCheckCanFailWhenTheContractLabelChanges() {
        val mutated = displayRows().map { (id, label) -> if (id == "gemini") id to "$label (changed)" else id to label }
        assertEquals(listOf("gemini"), drift(mutated))
    }

    @Test
    fun geminiIsLabeledPlainlyAndOrderedAfterAntigravity() {
        assertEquals("Gemini", AccessModes.agentLabel("gemini"))
        assertEquals("Antigravity", AccessModes.agentLabel("antigravity"))
        assertTrue(AccessModes.orderedAgents.indexOf("antigravity") < AccessModes.orderedAgents.indexOf("gemini"))
    }
}
