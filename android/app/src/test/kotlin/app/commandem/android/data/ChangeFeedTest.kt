package app.commandem.android.data

import java.io.ByteArrayInputStream
import java.io.IOException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.yield
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

/** Thrown by a fake to end a run: a CancellationException, so the feed treats it as a stop. */
private class Stop : CancellationException("stop")

/**
 * A scripted transport. Each attempt runs the next script; once the scripts
 * are used up a further attempt hangs, like a quiet socket.
 */
private class FakeSource(private vararg val scripts: suspend (suspend (ChangeEvent) -> Unit) -> Unit) : ChangeStreamSource {
    var attempts = 0
    override suspend fun watch(onEvent: suspend (ChangeEvent) -> Unit) {
        val script = scripts.getOrNull(attempts++)
        if (script == null) awaitCancellation() else script(onEvent)
    }
}

private fun hello(epoch: String = "e1") = ChangeEvent.Hello(1, epoch)
private fun changed(topic: ChangeTopic, seq: Long) = ChangeEvent.Changed(topic, seq)
private val ALL = ChangeTopic.entries.toSet()

private suspend fun (suspend (ChangeEvent) -> Unit).emit(vararg events: ChangeEvent) = events.forEach { this(it) }

private fun script(vararg events: ChangeEvent, end: suspend () -> Unit = { awaitCancellation() }): suspend (suspend (ChangeEvent) -> Unit) -> Unit =
    { emit -> events.forEach { emit(it) }; end() }

class ConnectFramingTest {
    @Test
    fun envelopeIsFlagLengthPayload() {
        val bytes = ConnectFraming.envelope("{}".toByteArray())
        assertEquals(listOf(0, 0, 0, 0, 2, '{'.code, '}'.code), bytes.map { it.toInt() })
    }

    @Test
    fun readsFramesBackToBackAndEndsCleanlyAtABoundary() {
        val data = ConnectFraming.envelope("abc".toByteArray()) + ConnectFraming.envelope("{}".toByteArray(), 2)
        val input = ByteArrayInputStream(data)
        val first = ConnectFraming.read(input)!!
        assertEquals("abc", String(first.payload))
        assertEquals(false, first.isEndStream)
        val second = ConnectFraming.read(input)!!
        assertEquals(true, second.isEndStream)
        assertNull(ConnectFraming.read(input))
    }

    @Test
    fun aTruncatedFrameIsAnErrorNotACleanEnd() {
        val data = ConnectFraming.envelope("abcdef".toByteArray()).copyOf(8)
        try {
            ConnectFraming.read(ByteArrayInputStream(data))
            fail("expected truncation")
        } catch (e: ChangeStreamException) {
            assertEquals(ChangeStreamException.Kind.Truncated, e.kind)
        }
    }

    @Test
    fun anOversizeOrCompressedFrameIsRefused() {
        val huge = byteArrayOf(0, 0x7f, 0x7f, 0x7f, 0x7f)
        try {
            ConnectFraming.read(ByteArrayInputStream(huge))
            fail("expected bad frame")
        } catch (e: ChangeStreamException) {
            assertEquals(ChangeStreamException.Kind.BadFrame, e.kind)
        }
        try {
            ConnectFraming.read(ByteArrayInputStream(ConnectFraming.envelope("x".toByteArray(), 1)))
            fail("compressed frames are not requested, so one is a bad frame")
        } catch (e: ChangeStreamException) {
            assertEquals(ChangeStreamException.Kind.BadFrame, e.kind)
        }
    }
}

class ChangeEventDecoderTest {
    private fun decode(json: String) = ChangeEventDecoder.event(json.toByteArray())

    @Test
    fun decodesTheThreeEventKindsAsProtojsonWritesThem() {
        assertEquals(ChangeEvent.Hello(1, "ab12"), decode("""{"hello":{"schemaVersion":1,"epoch":"ab12"}}"""))
        // uint64 is a JSON string in protojson.
        assertEquals(
            ChangeEvent.Changed(ChangeTopic.NeedsYou, 7),
            decode("""{"changed":{"topic":"TOPIC_NEEDS_YOU","seq":"7"}}"""),
        )
        assertEquals(ChangeEvent.Ping, decode("""{"ping":{}}"""))
    }

    @Test
    fun aNumberSeqAndTheShortTopicNamesAlsoDecode() {
        assertEquals(ChangeEvent.Changed(ChangeTopic.Lanes, 3), decode("""{"changed":{"topic":"lanes","seq":3}}"""))
        assertEquals(ChangeEvent.Changed(ChangeTopic.Bridge, 9), decode("""{"changed":{"topic":"TOPIC_BRIDGE","seq":"9"}}"""))
    }

    @Test
    fun anUnknownKindOrTopicIsSkippedNotFatal() {
        assertEquals(ChangeEvent.Unknown, decode("""{"future":{}}"""))
        assertEquals(ChangeEvent.Unknown, decode("""{"changed":{"topic":"TOPIC_NEW","seq":"1"}}"""))
    }

    @Test
    fun theEndFrameIsCleanOrAnError() {
        assertNull(ChangeEventDecoder.endError("{}".toByteArray()))
        val error = ChangeEventDecoder.endError("""{"error":{"code":"resource_exhausted","message":"too many"}}""".toByteArray())!!
        assertEquals(ChangeStreamException.Kind.Remote, error.kind)
        assertEquals("resource_exhausted", error.code)
    }

    @Test
    fun theWatchUrlSitsBesideTheRestRoutes() {
        assertEquals(
            "https://mac.local:8787/commandem.events.v1.EventsService/Watch",
            ConnectChangeStreamSource.watchUrl("https://mac.local:8787/"),
        )
    }
}

class ChangeFeedBackoffTest {
    @Test
    fun growsFromOneToSixtySecondsAndStays() {
        val steps = (0..9).map { ChangeFeed.backoffMs(it) }
        assertEquals(listOf(1_000L, 2_000, 4_000, 8_000, 16_000, 32_000, 60_000, 60_000, 60_000, 60_000), steps)
    }

    @Test
    fun jitterOnlyShortensTheWait() {
        assertEquals(1_000L, ChangeFeed.backoffMs(0, random = 1.0))
        assertEquals(500L, ChangeFeed.backoffMs(0, random = 0.0))
        assertEquals(30_000L, ChangeFeed.backoffMs(9, random = 0.0))
    }
}

class ChangeFeedTest {
    private val fastPing = ChangeFeed.Timing(pingIntervalMs = 10, graceMs = 0)

    /** Runs the feed until [done] holds, then cancels it. Fails after a few real seconds. */
    private fun drive(feed: ChangeFeed, done: () -> Boolean) = runBlocking {
        val job: Job = launch(start = CoroutineStart.UNDISPATCHED) { runCatching { feed.run() } }
        withTimeout(5_000) { while (!done() && job.isActive) yield() }
        job.cancel()
        job.join()
        assertTrue("condition never held", done())
    }

    /** Runs the feed to its end, which only a [Stop] from a fake brings. */
    private fun runToStop(feed: ChangeFeed) = runBlocking {
        try {
            withTimeout(5_000) { feed.run() }
        } catch (_: Stop) {
        }
    }

    private class Recorder {
        val refreshes = mutableListOf<Set<ChangeTopic>>()
        val sleeps = mutableListOf<Long>()
        suspend fun refresh(topics: Set<ChangeTopic>) { refreshes += topics }
    }

    @Test
    fun aHelloRefetchesEverythingAndAChangedRefetchesOnlyItsTopic() {
        val rec = Recorder()
        val source = FakeSource(script(hello(), changed(ChangeTopic.Bridge, 1), ChangeEvent.Ping, changed(ChangeTopic.Lanes, 2)))
        val feed = ChangeFeed(source, fastPing.copy(graceMs = 5_000), onRefresh = rec::refresh)
        drive(feed) { rec.refreshes.size >= 3 }
        assertEquals(listOf(ALL, setOf(ChangeTopic.Bridge), setOf(ChangeTopic.Lanes)), rec.refreshes)
        assertEquals(ChangeFeedState.Live, feed.state.value)
        assertNull(feed.quietNote)
    }

    @Test
    fun aSkippedSeqRefetchesEverything() {
        val rec = Recorder()
        val source = FakeSource(
            script(hello(), changed(ChangeTopic.Bridge, 4), changed(ChangeTopic.Bridge, 5), changed(ChangeTopic.Lanes, 9)),
        )
        val feed = ChangeFeed(source, fastPing.copy(graceMs = 5_000), onRefresh = rec::refresh)
        drive(feed) { rec.refreshes.size >= 4 }
        assertEquals(listOf(ALL, setOf(ChangeTopic.Bridge), setOf(ChangeTopic.Bridge), ALL), rec.refreshes)
    }

    @Test
    fun anEpochChangeRefetchesEverythingAndRestartsSeqCounting() {
        val rec = Recorder()
        val source = FakeSource(
            script(hello("A"), changed(ChangeTopic.Bridge, 40)) { throw IOException("reset") },
            // New server start: seq restarts at 1. That is not a gap.
            script(hello("B"), changed(ChangeTopic.Bridge, 1), changed(ChangeTopic.NeedsYou, 2)),
        )
        val feed = ChangeFeed(source, fastPing.copy(graceMs = 5_000), sleep = { rec.sleeps += it }, onRefresh = rec::refresh)
        drive(feed) { rec.refreshes.lastOrNull() == setOf(ChangeTopic.NeedsYou) }
        assertEquals("B", feed.epoch)
        // hello A, changed 40, lost stream (no refetch: the poll window has not passed), hello B, changed 1, changed 2.
        assertEquals(
            listOf(ALL, setOf(ChangeTopic.Bridge), ALL, setOf(ChangeTopic.Bridge), setOf(ChangeTopic.NeedsYou)),
            rec.refreshes,
        )
    }

    @Test
    fun aMissingServerFlagPollsSilentlyEveryEightSeconds() {
        val rec = Recorder()
        val notFound = ChangeStreamException(ChangeStreamException.Kind.NotFound, "404")
        val source = FakeSource({ _ -> throw notFound })
        var polls = 0
        val feed = ChangeFeed(source, sleep = { ms ->
            rec.sleeps += ms
            if (++polls == 3) throw Stop()
        }, onRefresh = rec::refresh)
        runToStop(feed)
        assertEquals(listOf(8_000L, 8_000, 8_000), rec.sleeps)
        assertEquals(ChangeFeedState.Unsupported, feed.state.value)
        assertNull("a 404 shows nothing", feed.quietNote)
        assertEquals(1, source.attempts)
        assertEquals(listOf(ALL, ALL, ALL), rec.refreshes)
    }

    @Test
    fun twoMissedPingsShowQuietDegradedTextAndPoll() {
        val rec = Recorder()
        // Hello, then silence. The window is two ping intervals (20 ms here).
        val source = FakeSource(script(hello()))
        val feed = ChangeFeed(source, fastPing, sleep = { ms -> rec.sleeps += ms; throw Stop() }, onRefresh = rec::refresh)
        runToStop(feed)
        assertEquals(ChangeFeedState.Degraded, feed.state.value)
        assertNotNull(feed.quietNote)
        assertTrue(feed.quietNote!!.contains("8 seconds"))
        assertEquals(listOf(1_000L), rec.sleeps)
        // Only the hello refetch: going down does not refetch before the poll window passes.
        assertEquals(listOf(ALL), rec.refreshes)
    }

    @Test
    fun aQuickPingKeepsTheStreamLive() {
        val rec = Recorder()
        // A ping every 20 ms for 300 ms outlasts the 200 ms window, so only pings keep it live.
        val pinger = ChangeStreamSource { onEvent ->
            onEvent(hello())
            repeat(15) { kotlinx.coroutines.delay(20); onEvent(ChangeEvent.Ping) }
            awaitCancellation()
        }
        val feed = ChangeFeed(pinger, ChangeFeed.Timing(pingIntervalMs = 100, graceMs = 0), sleep = { throw Stop() }, onRefresh = rec::refresh)
        var live = false
        runBlocking {
            val job = launch { runCatching { feed.run() } }
            kotlinx.coroutines.delay(250)
            live = feed.state.value == ChangeFeedState.Live
            job.cancel()
        }
        assertTrue("pings inside the window keep it live", live)
    }

    @Test
    fun reconnectBackoffDoublesAndAPingResetsIt() {
        val rec = Recorder()
        val bad = script { throw IOException("down") }
        val source = FakeSource(bad, bad, bad, script(hello(), ChangeEvent.Ping) { throw IOException("dropped") }, bad)
        var n = 0
        val feed = ChangeFeed(source, fastPing.copy(graceMs = 5_000), sleep = { ms ->
            rec.sleeps += ms
            if (++n == 5) throw Stop()
        }, onRefresh = rec::refresh)
        runToStop(feed)
        // Three failures climb 1, 2, 4. The fourth connection got a ping, so the next wait is back to 1.
        assertEquals(listOf(1_000L, 2_000, 4_000, 1_000, 2_000), rec.sleeps)
    }

    @Test
    fun aHelloThenAnImmediateDropDoesNotResetTheBackoff() {
        val rec = Recorder()
        val bad = script { throw IOException("down") }
        val flap = script(hello()) { throw IOException("dropped at once") }
        val source = FakeSource(bad, bad, flap, flap, bad)
        var n = 0
        // A long ping interval: an instant drop has held for far less than one interval.
        val feed = ChangeFeed(source, ChangeFeed.Timing(pingIntervalMs = 60_000, pollMs = 1_000_000), sleep = { ms ->
            rec.sleeps += ms
            if (++n == 5) throw Stop()
        }, onRefresh = rec::refresh)
        runToStop(feed)
        // A server that says hello and hangs up must not be retried at 1 s forever: it keeps climbing.
        assertEquals(listOf(1_000L, 2_000, 4_000, 8_000, 16_000), rec.sleeps)
    }

    @Test
    fun aConnectionThatHeldForAnIntervalResetsTheBackoff() {
        val rec = Recorder()
        val bad = script { throw IOException("down") }
        val held = script(hello()) { kotlinx.coroutines.delay(40); throw IOException("dropped late") }
        val source = FakeSource(bad, bad, held, bad)
        var n = 0
        val feed = ChangeFeed(source, ChangeFeed.Timing(pingIntervalMs = 20, graceMs = 5_000), sleep = { ms ->
            rec.sleeps += ms
            if (++n == 4) throw Stop()
        }, onRefresh = rec::refresh)
        runToStop(feed)
        assertEquals(listOf(1_000L, 2_000, 1_000, 2_000), rec.sleeps)
    }

    @Test
    fun theBridgeKeepsPollingUntilHelloArrives() {
        val rec = Recorder()
        // A connection that opens but never says hello.
        val source = FakeSource(script())
        val feed = ChangeFeed(source, ChangeFeed.Timing(pingIntervalMs = 5_000, pollMs = 20), onRefresh = rec::refresh)
        drive(feed) { rec.refreshes.size >= 3 }
        assertEquals(listOf(ALL, ALL, ALL), rec.refreshes.take(3))
        assertEquals(ChangeFeedState.Connecting, feed.state.value)
    }

    @Test
    fun pollingStopsOnceHelloArrives() {
        val rec = Recorder()
        val source = FakeSource(script(hello()))
        val feed = ChangeFeed(source, ChangeFeed.Timing(pingIntervalMs = 5_000, pollMs = 20), onRefresh = rec::refresh)
        runBlocking {
            val job = launch { runCatching { feed.run() } }
            kotlinx.coroutines.delay(150)
            job.cancel()
        }
        // Only the hello refetch: a live stream does not also poll.
        assertEquals(listOf(ALL), rec.refreshes)
    }

    @Test
    fun aLongBackoffStillPollsEveryEightSeconds() {
        val rec = Recorder()
        val source = FakeSource(script { throw IOException("down") })
        val timing = fastPing.copy(backoffMinMs = 40_000, backoffMaxMs = 60_000, pollMs = 8_000)
        var n = 0
        val feed = ChangeFeed(source, timing, sleep = { ms ->
            rec.sleeps += ms
            if (++n == 3) throw Stop()
        }, onRefresh = rec::refresh)
        runToStop(feed)
        assertEquals(listOf(8_000L, 8_000, 8_000), rec.sleeps.take(3))
        // One refetch after each full poll interval (the third sleep stops the run before its refetch).
        assertEquals(listOf(ALL, ALL), rec.refreshes)
    }

    @Test
    fun failedReconnectsNeverRefetchFasterThanOncePerPollWindow() {
        // Virtual clock: only the injected sleep advances it.
        var clock = 0L
        val refreshAt = mutableListOf<Long>()
        val source = FakeSource(*Array(40) { script { throw IOException("down") } })
        val feed = ChangeFeed(source, ChangeFeed.Timing(pollMs = 8_000), sleep = { ms ->
            clock += ms
            if (clock >= 40_000) throw Stop()
        }, onRefresh = { refreshAt += clock })
        runToStop(feed)
        // Backoff 1, 2, 4, 8, 16 s: several failed reconnects land inside every 8 s window.
        assertTrue("polled at least a few times: $refreshAt", refreshAt.size >= 3)
        refreshAt.zipWithNext { a, b -> assertTrue("refetches $a and $b ms are under 8 s apart: $refreshAt", b - a >= 8_000) }
    }

    @Test
    fun aServerErrorThatIsNotA404BacksOffInsteadOfGivingUp() {
        val rec = Recorder()
        val source = FakeSource({ _ -> throw ChangeStreamException(ChangeStreamException.Kind.Status, "503") })
        val feed = ChangeFeed(source, sleep = { ms -> rec.sleeps += ms; throw Stop() }, onRefresh = rec::refresh)
        runToStop(feed)
        assertEquals(ChangeFeedState.Degraded, feed.state.value)
        assertEquals(listOf(1_000L), rec.sleeps)
    }

    @Test
    fun aFailingRefetchDoesNotEndTheFeed() {
        var calls = 0
        val source = FakeSource(script(hello(), changed(ChangeTopic.Bridge, 1), changed(ChangeTopic.Bridge, 2)))
        val feed = ChangeFeed(source, fastPing.copy(graceMs = 5_000), onRefresh = {
            calls++
            if (calls == 1) throw IOException("read failed")
        })
        drive(feed) { calls >= 3 }
        assertEquals(3, calls)
    }
}
