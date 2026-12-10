package app.commandem.android.ui

import app.commandem.android.model.BotLoadout
import app.commandem.android.model.BotTemplate
import app.commandem.android.model.BotsResponse
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Test
import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/** The Bots screen model: same wording and rules as web BotsScreen.tsx. */
class BotsModelTest {
    private val data = BotsResponse(
        templates = listOf(
            BotTemplate("review-pair", "Two reviewers", 1, builtin = true, shadowsBuiltin = false),
            BotTemplate("nightly", "My nightly sweep", 3, builtin = false, shadowsBuiltin = false),
            BotTemplate("audit", "", 2, builtin = false, shadowsBuiltin = true),
        ),
        loadouts = listOf(BotLoadout("l1", "Careful", false, "claude"), BotLoadout("l2", "Fast", true, "")),
        loadoutsError = null,
    )

    @Test
    fun phaseMapping() {
        assertEquals(BotsPhase.Loading, BotsModel.phase(null, null))
        assertEquals(BotsPhase.Failed, BotsModel.phase(null, "boom"))
        assertEquals(BotsPhase.Ok, BotsModel.phase(data, null))
        assertEquals(BotsPhase.Stale, BotsModel.phase(data, "boom"))
    }

    @Test
    fun templateRowsCarryVersionBadgeAndShadowNote() {
        val rows = BotsModel.templateRows(data)
        assertEquals("Version 1 · Built-in", rows[0].versionLine)
        assertEquals("Built-in", rows[0].badge)
        assertEquals("Version 3 · Yours", rows[1].versionLine)
        assertEquals("Yours", rows[1].badge)
        assertEquals("My nightly sweep", rows[1].description)
        assertEquals("Version 2 · Yours (replaces the built-in)", rows[2].versionLine)
        assertNull(rows[2].description)
    }

    @Test
    fun loadoutRowsBadgeOnlyBuiltIns() {
        val rows = BotsModel.loadoutRows(data)
        assertEquals(listOf("Careful", "Fast"), rows.map { it.name })
        assertNull(rows[0].badge)
        assertEquals("Built-in", rows[1].badge)
    }

    @Test
    fun failureIsNotAnEmptyList() {
        assertEquals("Could not reach your Mac: boom", BotsModel.failureMessage(null, "boom"))
        assertNull(BotsModel.templatesEmptyMessage(null))
        assertNull(BotsModel.loadoutsEmptyMessage(null))
        assertNull(BotsModel.failureMessage(data, "boom"))
    }

    @Test
    fun staleKeepsRowsAndExplains() {
        assertEquals(
            "The last refresh failed (offline). Showing the last list that was read.",
            BotsModel.staleMessage(data, "offline"),
        )
        assertNull(BotsModel.staleMessage(data, null))
    }

    @Test
    fun emptyListsSayEmpty() {
        val empty = BotsResponse(emptyList(), emptyList(), null)
        assertEquals("No squadron templates yet.", BotsModel.templatesEmptyMessage(empty))
        assertEquals("No Loadouts yet.", BotsModel.loadoutsEmptyMessage(empty))
        assertNull(BotsModel.templatesEmptyMessage(data))
        assertNull(BotsModel.loadoutsEmptyMessage(data))
    }

    @Test
    fun unreadableLoadoutsKeepTemplates() {
        val d = data.copy(loadouts = emptyList(), loadoutsError = "loadouts file is unreadable")
        assertEquals("Loadouts could not be read: loadouts file is unreadable", BotsModel.loadoutsEmptyMessage(d))
        assertEquals(3, BotsModel.templateRows(d).size)
    }

    @Test
    fun copyHasNoEmDash() {
        val all = BotsModel.templateRows(data).map { it.versionLine } +
            listOfNotNull(BotsModel.failureMessage(null, "x"), BotsModel.staleMessage(data, "x"))
        all.forEach { assertFalse(it, it.contains('—')) }
    }

    /** Renaming web_screen_labels.bots in contract/vocab.json must fail here. */
    @Test
    fun titleIsTheVocabLabel() {
        val vocab = Json.parseToJsonElement(
            generateSequence(File("").absoluteFile) { it.parentFile }
                .map { File(it, "contract/vocab.json") }
                .first { it.isFile }
                .readText(),
        ).jsonObject
        val label = vocab.getValue("web_screen_labels").jsonObject.getValue("bots").jsonPrimitive.content
        assertEquals(label, BotsModel.TITLE)
    }

    /** concept_labels in contract/vocab.json is the owner-approved vocabulary (2026-12-03). */
    @Test
    fun conceptLabelsArePinned() {
        val vocab = Json.parseToJsonElement(
            generateSequence(File("").absoluteFile) { it.parentFile }
                .map { File(it, "contract/vocab.json") }
                .first { it.isFile }
                .readText(),
        ).jsonObject
        val labels = vocab.getValue("concept_labels").jsonObject
        val want = mapOf(
            "account" to listOf("Account", "Accounts"),
            "profile" to listOf("Profile", "Profiles"),
            "persona" to listOf("Persona", "Personas"),
            "guardrails" to listOf("Guardrails", "Guardrails"),
            "member" to listOf("Member", "Members"),
            "squadron_template" to listOf("Squadron template", "Squadron templates"),
            "tier" to listOf("Tier", "Tiers"),
            "loadout" to listOf("Loadout", "Loadouts"),
            "standing_squadron" to listOf("Admiral's Guard", "Admiral's Guards"),
        )
        assertEquals(want.keys, labels.keys)
        for ((id, pair) in want) {
            val o = labels.getValue(id).jsonObject
            assertEquals(pair, listOf("singular", "plural").map { o.getValue(it).jsonPrimitive.content })
        }
    }
}
