package app.commandem.android.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** Conformance cases for GET /api/queue, mirroring [InboxDecoderTest]'s shape. */
class QueueDecoderTest {
    @Test
    fun decodesRunsTotalAndCounts() {
        val raw = """
            {"runs":[{"run_id":"r1","project":"aurora-api","task":"fix the thing",
              "phase":"executing","out_tokens":120}],
             "total":227,"counts":{"executing":1,"done":226}}
        """.trimIndent()
        val queue = QueueDecoder.decode(raw)
        assertEquals(227, queue.total)
        assertEquals(226, queue.counts["done"])
        val run = queue.runs.single()
        assertEquals("r1", run.runId)
        assertEquals("aurora-api", run.project)
        assertEquals("executing", run.phase)
        assertEquals(120L, run.outTokens)
    }

    @Test
    fun unknownFieldsAreIgnoredAndOptionalsDefault() {
        val raw = """
            {"runs":[{"run_id":"r2","project":"p","task":"t","phase":"queued",
              "from_a_future_server_version":true}],"total":1,"counts":{}}
        """.trimIndent()
        val run = QueueDecoder.decode(raw).runs.single()
        assertEquals("r2", run.runId)
        assertNull(run.kind)
        assertNull(run.account)
        assertNull(run.err)
        assertEquals(0L, run.outTokens)
        assertNull(run.startedAt)
        assertNull(run.live)
        assertNull(run.node)
    }

    @Test
    fun zeroGoTimeStartedAtIsTreatedAsUnknown() {
        val raw = """{"runs":[{"run_id":"r3","project":"p","task":"t","phase":"queued",
            "started_at":"0001-01-01T00:00:00Z"}],"total":1,"counts":{}}"""
        val run = QueueDecoder.decode(raw).runs.single()
        assertNull("a queued run with no start time yet must decode to null", run.startedAt)
    }

    @Test
    fun aRealStartedAtTimestampParses() {
        val raw = """{"runs":[{"run_id":"r4","project":"p","task":"t","phase":"executing",
            "started_at":"2026-10-14T09:00:00Z"}],"total":1,"counts":{}}"""
        val run = QueueDecoder.decode(raw).runs.single()
        assertEquals("2026-10-14T09:00:00Z", run.startedAt.toString())
    }

    @Test
    fun anEmptyQueueDecodesToAnEmptyList() {
        val queue = QueueDecoder.decode("""{"runs":[],"total":0,"counts":{}}""")
        assertEquals(0, queue.runs.size)
        assertEquals(0, queue.total)
    }

    // Coordinator reconciliation, 2026-10-21 (Mission m-de50a0d6, task
    // t-d4d95bd5): see StatusDecoderTest's matching cases for the
    // seen-RED record; same fix (LenientListDecoding.kt), this surface's
    // own array field ("runs").
    @Test
    fun decodeDropsOneMalformedRunButKeepsItsSiblings() {
        val raw = """
            {"runs":[
                {"run_id":"r1","project":"p1","task":"t","phase":"executing"},
                "a drifted server sent something that isn't an object here",
                {"run_id":"r2","project":"p2","task":"t","phase":"queued"}
              ],"total":3,"counts":{}}
        """.trimIndent()
        val queue = QueueDecoder.decode(raw)
        assertEquals(listOf("r1", "r2"), queue.runs.map { it.runId })
    }
}
