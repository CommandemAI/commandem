package app.commandem.android.ui

import app.commandem.android.model.BridgeCard
import app.commandem.android.model.BridgeResponse
import app.commandem.android.model.BridgeTile
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** The Bridge screen model: unknown is never zero; the tile row is fixed. */
class BridgeModelTest {
    private fun tile(id: String, state: String, value: Int?, reason: String? = null) =
        BridgeTile(id, id.replaceFirstChar { it.uppercase() }, state, value, "d", "h", reason)

    private fun resp(vararg t: BridgeTile, cards: List<BridgeCard> = emptyList(), total: Int = cards.size) =
        BridgeResponse("", t.toList(), cards, total, 6, 3, emptyMap(), false)

    @Test
    fun decisionChipIsSingularForOneAndRowsAreLabeledDecisions() {
        val c = BridgeCard("P", 1, 0, 0, 0, emptyList(), 0)
        assertEquals(listOf("1 decision"), BridgeModel.chips(c))
        assertEquals("Decisions", BridgeModel.rowLabel("waiting"))
    }

    @Test
    fun waitingTileIsLabeledDecisions() {
        assertEquals("Decisions", BridgeModel.tiles(null, BridgePhase.Loading).first { it.id == "waiting" }.label)
    }

    @Test
    fun tileRowIsAlwaysTheFourFixedTiles() {
        val views = BridgeModel.tiles(null, BridgePhase.Loading)
        assertEquals(listOf("waiting", "running", "queued", "failed"), views.map { it.id })
        assertTrue(views.all { it.value == "..." })
    }

    @Test
    fun okZeroPartialAndUnknownAreDistinct() {
        val r = resp(
            tile("waiting", "ok", 0),
            tile("running", "partial", 2, "late"),
            tile("queued", "unknown", 5),
            tile("failed", "ok", 3),
        )
        val v = BridgeModel.tiles(r, BridgePhase.Ok).associateBy { it.id }
        assertEquals("0", v.getValue("waiting").value)
        assertEquals(TileTone.Quiet, v.getValue("waiting").tone)
        assertEquals("2+", v.getValue("running").value)
        assertEquals("Unknown", v.getValue("queued").value)
        assertEquals(TileTone.Unknown, v.getValue("queued").tone)
        assertEquals(TileTone.Failed, v.getValue("failed").tone)
    }

    @Test
    fun failedReadIsUnknownNotZero() {
        val v = BridgeModel.tiles(null, BridgePhase.Failed)
        assertTrue(v.all { it.value == "Unknown" })
    }

    @Test
    fun notesMergeRunningAndQueuedOnce() {
        val r = resp(
            tile("running", "unknown", null, "runs"),
            tile("queued", "unknown", null, "runs"),
            tile("waiting", "partial", 1, "inbox"),
        )
        val n = BridgeModel.notes(r)
        assertEquals(2, n.size)
        assertTrue(n.any { it.startsWith("Running and Queued are unknown, not zero.") })
        assertTrue(n.any { it.startsWith("Waiting may be incomplete.") })
    }

    @Test
    fun cardChipsSpellOutUnknownAndOmitZero() {
        val c = BridgeCard("P", 2, null, 0, 1, emptyList(), 0)
        assertEquals(listOf("2 decisions", "running: unknown", "1 failed in 24h"), BridgeModel.chips(c))
    }

    @Test
    fun hiddenCardsAreCounted() {
        val r = resp(cards = listOf(BridgeCard("P", 0, 0, 0, 0, emptyList(), 0)), total = 9)
        assertEquals(8, BridgeModel.hiddenCards(r))
    }
}
