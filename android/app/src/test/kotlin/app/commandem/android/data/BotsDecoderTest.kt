package app.commandem.android.data

import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** GET /api/bots, in the shape the Go handler writes (cmd/commandem/web_bots.go on the web Bots branch). */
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
}
