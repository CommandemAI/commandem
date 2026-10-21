package app.commandem.android.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Conformance cases for GET /api/inbox, the same "tolerant of an unknown
 * field, defaults a missing optional, treats Go's zero time as unknown"
 * contract [StatusDecoderTest] documents in full for /api/status.
 */
class InboxDecoderTest {
    @Test
    fun decodesItemsAndByKindCounts() {
        val raw = """
            {"items":[{"kind":"approval","urgency":100,"project":"aurora-api",
              "title":"Allow bash?","ref":"abc123","action":"commandem approve"}],
             "total":1,"by_kind":{"approval":1}}
        """.trimIndent()
        val inbox = InboxDecoder.decode(raw)
        assertEquals(1, inbox.total)
        assertEquals(1, inbox.byKind["approval"])
        val item = inbox.items.single()
        assertEquals("approval", item.kind)
        assertEquals(100, item.urgency)
        assertEquals("aurora-api", item.project)
    }

    @Test
    fun unknownTopLevelAndItemFieldsAreIgnored() {
        val raw = """
            {"items":[{"kind":"plan","urgency":70,"project":"p","title":"t","ref":"r",
              "action":"a","swarm_id":"s11-future","notify":true,"episode":"ep1"}],
             "total":1,"by_kind":{},"future_field":{"nested":true}}
        """.trimIndent()
        val inbox = InboxDecoder.decode(raw)
        assertEquals(1, inbox.items.size)
        assertEquals("plan", inbox.items.single().kind)
    }

    @Test
    fun missingOptionalFieldsDefaultCleanly() {
        val raw = """{"items":[{"kind":"run","urgency":45,"project":"p","title":"t","ref":"r","action":"a"}],
            "total":1,"by_kind":{}}"""
        val item = InboxDecoder.decode(raw).items.single()
        assertNull(item.detail)
        assertNull(item.url)
        assertNull(item.age)
        assertNull(item.created)
        assertNull(item.node)
        assertNull(item.risk)
        assertNull(item.riskWhy)
    }

    @Test
    fun zeroGoTimeCreatedIsTreatedAsUnknown() {
        // Go's `created,omitempty` does NOT actually omit a zero time.Time
        // (encoding/json's omitempty only applies to strings/slices/maps/
        // pointers/interfaces/basic types, not struct types -- a well-known
        // stdlib gotcha) -- so a zero `created` is sent as the literal
        // "0001-01-01T00:00:00Z", same sentinel as /api/status' `ts`.
        val raw = """{"items":[{"kind":"review","urgency":60,"project":"p","title":"t","ref":"r",
            "action":"a","created":"0001-01-01T00:00:00Z"}],"total":1,"by_kind":{}}"""
        val item = InboxDecoder.decode(raw).items.single()
        assertNull("a Go zero time must decode to null", item.created)
    }

    @Test
    fun aRealCreatedTimestampParses() {
        val raw = """{"items":[{"kind":"review","urgency":60,"project":"p","title":"t","ref":"r",
            "action":"a","created":"2026-10-14T08:00:00Z"}],"total":1,"by_kind":{}}"""
        val item = InboxDecoder.decode(raw).items.single()
        assertEquals("2026-10-14T08:00:00Z", item.created.toString())
    }

    @Test
    fun riskAndRiskWhyDecodeWhenPresent() {
        val raw = """{"items":[{"kind":"run","urgency":50,"project":"p","title":"t","ref":"r",
            "action":"a","risk":80,"risk_why":"force-pushed over a failing check"}],"total":1,"by_kind":{}}"""
        val item = InboxDecoder.decode(raw).items.single()
        assertEquals(80, item.risk)
        assertTrue(item.riskWhy!!.contains("force-pushed"))
    }

    // Coordinator reconciliation, 2026-10-21 (Mission m-de50a0d6, task
    // t-d4d95bd5): see StatusDecoderTest's matching cases for the
    // seen-RED record; same fix (LenientListDecoding.kt), same test
    // shape, this surface's own array field ("items").
    @Test
    fun decodeDropsOneMalformedInboxItemButKeepsItsSiblings() {
        val raw = """
            {"items":[
                {"kind":"review","urgency":60,"project":"p1","title":"good one","ref":"r","action":"a"},
                "a drifted server sent something that isn't an object here",
                {"kind":"run","urgency":50,"project":"p2","title":"also good","ref":"r","action":"a"}
              ],"total":3,"by_kind":{}}
        """.trimIndent()
        val inbox = InboxDecoder.decode(raw)
        assertEquals(listOf("good one", "also good"), inbox.items.map { it.title })
    }
}
