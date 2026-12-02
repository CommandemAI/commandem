package app.commandem.android.data

import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import app.commandem.android.contract.bots.Bots
import app.commandem.android.contract.bots.Loadout
import app.commandem.android.contract.bots.Template
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json

/**
 * GET /api/bots. The contract tests build the body from the generated type
 * (contract/gen/kotlin/bots.kt, from contract/schema/bots.v1.json), not hand JSON.
 */
class BotsDecoderTest {
    private val body = """
        {"templates":[
           {"name":"review-pair","description":"Two reviewers","version":1,"builtin":true},
           {"name":"nightly","description":"My nightly sweep","version":3,"builtin":false},
           {"name":"audit","version":2,"builtin":false,"shadows_builtin":true}],
         "loadouts":[{"id":"l1","name":"Careful","agent":"claude"},{"id":"l2","name":"Fast","built_in":true}],
         "future_field":1}
    """.trimIndent()

    @Test
    fun decodesTemplatesAndLoadouts() {
        val b = BotsDecoder.decode(body)
        assertEquals(listOf("review-pair", "nightly", "audit"), b.templates.map { it.name })
        assertEquals(3, b.templates[1].version)
        assertTrue(b.templates[0].builtin)
        assertFalse(b.templates[1].builtin)
        assertTrue(b.templates[2].shadowsBuiltin)
        assertEquals("Two reviewers", b.templates[0].description)
        assertEquals(listOf("Careful", "Fast"), b.loadouts.map { it.name })
        assertTrue(b.loadouts[1].builtIn)
        assertNull(b.loadoutsError)
    }

    @Test
    fun nullListsAndMissingFieldsDegradeToEmpty() {
        val b = BotsDecoder.decode("""{"templates":null,"loadouts":null,"loadouts_error":"unreadable"}""")
        assertTrue(b.templates.isEmpty())
        assertTrue(b.loadouts.isEmpty())
        assertEquals("unreadable", b.loadoutsError)
        assertEquals(0, BotsDecoder.decode("""{"templates":[{"name":"x"}]}""").templates.single().version)
    }

    @Test
    fun urlIsTheBotsRoute() {
        assertEquals("https://h:1/api/bots", botsUrl("https://h:1/"))
    }

    @Test
    fun demoApiServesBotsWithBothBadges() = runBlocking {
        val demo = DemoCommandemApi { StatusDecoder.decode("""{"attention":[],"active":[],"idle":[]}""") }
        val b = demo.bots()
        assertEquals(setOf(true, false), b.templates.map { it.builtin }.toSet())
        assertTrue(b.loadouts.isNotEmpty())
    }

    private fun contractBody(): String = Json.encodeToString(
        Bots(
            templates = listOf(
                Template(builtin = true, description = "d1", name = "t1", shadowsBuiltin = true, version = 4),
            ),
            loadouts = listOf(Loadout(agent = "a1", builtIn = true, id = "i1", name = "l1")),
            loadoutsError = "e1",
        ),
    )

    @Test
    fun contractTypeRoundTripsThroughTheDecoder() {
        val b = BotsDecoder.decode(contractBody())
        val t = b.templates.single()
        assertEquals("t1", t.name)
        assertEquals("d1", t.description)
        assertEquals(4, t.version)
        assertTrue(t.builtin)
        assertTrue(t.shadowsBuiltin)
        val l = b.loadouts.single()
        assertEquals("i1", l.id)
        assertEquals("l1", l.name)
        assertEquals("a1", l.agent)
        assertTrue(l.builtIn)
        assertEquals("e1", b.loadoutsError)
    }

    @Test
    fun contractTypeWithNothingSetDecodes() {
        val b = BotsDecoder.decode(Json { encodeDefaults = true }.encodeToString(Bots()))
        assertTrue(b.templates.isEmpty())
        assertTrue(b.loadouts.isEmpty())
        assertNull(b.loadoutsError)
    }
}
