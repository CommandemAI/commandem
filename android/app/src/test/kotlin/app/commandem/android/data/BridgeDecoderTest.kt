package app.commandem.android.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** GET /api/bridge, in the shape cmd/commandem/web_bridge.go writes. */
class BridgeDecoderTest {
    private val body = """
        {"generated_at":"2026-12-01T10:00:00Z",
         "tiles":[
           {"id":"waiting","label":"Waiting on you","state":"ok","value":2,"detail":"2 items","help":"h1"},
           {"id":"running","label":"Running","state":"partial","value":1,"detail":"1 run","help":"h2","reason":"One node did not answer."},
           {"id":"queued","label":"Queued","state":"unknown","value":null,"detail":"","help":"h3","reason":"Queue unreadable."},
           {"id":"failed","label":"Failed, last 24h","state":"ok","value":0,"detail":"none","help":"h4"}],
         "cards":[{"project":"Alpha","waiting":1,"running":null,"queued":0,"failed":0,
           "rows":[{"kind":"waiting","item_kind":"approval","title":"Approve edit","detail":"Edit","age":"3m","run_id":"r1","node":"mini"}],
           "rows_total":4}],
         "cards_total":9,"card_cap":6,"row_cap":3,
         "sources":{"inbox":{"status":"ok"},"queue":{"status":"error","error":"boom"}},
         "stale":true,"future_field":1}
    """.trimIndent()

    @Test
    fun decodesTilesCardsAndCaps() {
        val b = BridgeDecoder.decode(body)
        assertEquals(listOf("waiting", "running", "queued", "failed"), b.tiles.map { it.id })
        assertEquals(2, b.tiles[0].value)
        assertEquals("partial", b.tiles[1].state)
        assertEquals("One node did not answer.", b.tiles[1].reason)
        assertNull(b.tiles[2].value)
        val card = b.cards.single()
        assertEquals("Alpha", card.project)
        assertEquals(1, card.waiting)
        assertNull(card.running)
        assertEquals(4, card.rowsTotal)
        assertEquals("mini", card.rows.single().node)
        assertEquals(9, b.cardsTotal)
        assertEquals("boom", b.sources["queue"]?.error)
        assertTrue(b.stale)
    }

    @Test
    fun missingFieldsDegradeToEmptyNotZero() {
        val b = BridgeDecoder.decode("""{"tiles":[{"id":"waiting"}],"cards":[{"project":"P"}]}""")
        assertNull(b.tiles.single().value)
        assertNull(b.cards.single().waiting)
        assertTrue(b.cards.single().rows.isEmpty())
        assertEquals(1, b.cardsTotal)
    }

    @Test
    fun urlIsApiBridge() {
        assertEquals("https://h:1/api/bridge", bridgeUrl("https://h:1/"))
    }
}
