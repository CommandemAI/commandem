package app.commandem.android.data

import java.io.DataInputStream
import java.io.EOFException
import java.io.IOException
import java.io.InputStream
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull

/*
 * Live change notifications (Mission m-2eef1ff3). The Mac serves a
 * ConnectRPC server stream, EventsService.Watch, only when `commandem web
 * --events` is set (contract/proto/commandem/events/v1/events.proto). An
 * event says THAT a topic changed, never what; the app refetches the matching
 * read. Nothing is persisted or replayed: seq is in memory and epoch changes
 * on every server start, so a client refetches everything on connect, on an
 * epoch change and on a seq gap.
 *
 * This file is the whole client. It is hand-written on purpose, with no
 * connect-kotlin or protobuf dependency: the call is notify-only, the wire is
 * Connect's JSON streaming framing (a flag byte, a 4-byte big-endian length,
 * a JSON payload), and kotlinx.serialization.json is already a dependency.
 * connect-kotlin would add protobuf-javalite, OkHttp and a generated target
 * (and would open its own sockets, which TransportGateTest forbids outside
 * Transport.kt). Same choice as the iOS client. See
 * docs/dependencies-and-migrations.md.
 */

/** Names mirror contract/vocab.json "event_topics". */
enum class ChangeTopic {
    Bridge, NeedsYou, Lanes;

    companion object {
        /** protojson writes the enum by name; the short vocabulary names are accepted too. */
        fun fromWire(wire: String?): ChangeTopic? = when (wire) {
            "TOPIC_BRIDGE", "bridge" -> Bridge
            "TOPIC_NEEDS_YOU", "needs_you" -> NeedsYou
            "TOPIC_LANES", "lanes" -> Lanes
            else -> null
        }
    }
}

sealed interface ChangeEvent {
    data class Hello(val schemaVersion: Int, val epoch: String) : ChangeEvent
    data class Changed(val topic: ChangeTopic, val seq: Long) : ChangeEvent
    data object Ping : ChangeEvent

    /** A frame this client does not know (a newer server). It still proves the stream is alive. */
    data object Unknown : ChangeEvent
}

class ChangeStreamException(val kind: Kind, message: String, val code: String? = null) : IOException(message) {
    enum class Kind {
        /** 404: the Mac was not started with --events. Not an error to show. */
        NotFound,
        Status,

        /** The stream ended with a Connect error (for example resource_exhausted). */
        Remote,
        BadFrame,
        Truncated,
    }
}

/** One Connect envelope: a flag byte, a 4-byte big-endian length, the payload. */
class ConnectFrame(val flags: Int, val payload: ByteArray) {
    val isEndStream: Boolean get() = flags and 0x02 != 0
}

internal object ConnectFraming {
    const val MAX_PAYLOAD = 1 shl 20

    fun envelope(payload: ByteArray, flags: Int = 0): ByteArray {
        val n = payload.size
        return byteArrayOf(
            flags.toByte(), (n ushr 24).toByte(), (n ushr 16).toByte(), (n ushr 8).toByte(), n.toByte(),
        ) + payload
    }

    /** The next frame, or null at a clean end (EOF on a frame boundary). */
    fun read(input: InputStream): ConnectFrame? {
        val data = DataInputStream(input)
        val flags = data.read()
        if (flags < 0) return null
        val header = ByteArray(4)
        try {
            data.readFully(header)
            val length = header.fold(0L) { acc, b -> (acc shl 8) or (b.toLong() and 0xff) }
            if (length > MAX_PAYLOAD) throw ChangeStreamException(ChangeStreamException.Kind.BadFrame, "event frame too large")
            // Compression is never requested, so a compressed frame cannot be read.
            if (flags and 0x01 != 0) throw ChangeStreamException(ChangeStreamException.Kind.BadFrame, "compressed event frame")
            val payload = ByteArray(length.toInt())
            data.readFully(payload)
            return ConnectFrame(flags, payload)
        } catch (_: EOFException) {
            throw ChangeStreamException(ChangeStreamException.Kind.Truncated, "event stream cut mid-frame")
        }
    }
}

internal object ChangeEventDecoder {
    private val json = Json { ignoreUnknownKeys = true }

    /** Decodes one data frame (protojson of the Event message). Unknown kinds and topics are Unknown. */
    fun event(payload: ByteArray): ChangeEvent {
        val root = try {
            json.parseToJsonElement(String(payload, Charsets.UTF_8)).jsonObject
        } catch (_: Exception) {
            throw ChangeStreamException(ChangeStreamException.Kind.BadFrame, "event frame is not JSON")
        }
        root["hello"]?.let { element ->
            val hello = element as? JsonObject ?: return ChangeEvent.Unknown
            val version = (hello["schemaVersion"] ?: hello["schema_version"])?.jsonPrimitive?.longOrNull?.toInt() ?: 0
            return ChangeEvent.Hello(version, hello["epoch"]?.jsonPrimitive?.contentOrNull.orEmpty())
        }
        root["changed"]?.let { element ->
            val changed = element as? JsonObject ?: return ChangeEvent.Unknown
            val topic = ChangeTopic.fromWire(changed["topic"]?.jsonPrimitive?.contentOrNull) ?: return ChangeEvent.Unknown
            // protojson writes uint64 as a JSON string; a number is accepted too.
            val seq = (changed["seq"] as? JsonPrimitive)?.longOrNull ?: 0L
            return ChangeEvent.Changed(topic, seq)
        }
        if (root["ping"] != null) return ChangeEvent.Ping
        return ChangeEvent.Unknown
    }

    /** The end-of-stream frame: `{}` is a clean end (null), `{"error":{...}}` a failure. */
    fun endError(payload: ByteArray): ChangeStreamException? {
        val error = try {
            json.parseToJsonElement(String(payload, Charsets.UTF_8)).jsonObject["error"] as? JsonObject
        } catch (_: Exception) {
            null
        } ?: return null
        val code = error["code"]?.jsonPrimitive?.contentOrNull ?: "unknown"
        val message = error["message"]?.jsonPrimitive?.contentOrNull.orEmpty()
        return ChangeStreamException(ChangeStreamException.Kind.Remote, message.ifBlank { code }, code)
    }
}

/**
 * One open stream. [watch] returns when the server ends it cleanly and throws
 * when it fails; the feed owns reconnecting. The app uses
 * [ConnectChangeStreamSource]; tests use a fake.
 */
fun interface ChangeStreamSource {
    suspend fun watch(onEvent: suspend (ChangeEvent) -> Unit)
}

/** The Connect transport, opened through the one policy-checked connection gate in Transport.kt. */
class ConnectChangeStreamSource(private val connection: Connection) : ChangeStreamSource {
    override suspend fun watch(onEvent: suspend (ChangeEvent) -> Unit) = withContext(Dispatchers.IO) {
        withCommandemConnection(watchUrl(connection.baseUrl), connection.pin) { attempt ->
            coroutineScope {
                // A blocked socket read cannot be cancelled; closing the socket wakes it. The closer
                // runs when this scope is cancelled (the screen left the foreground).
                val closer = launch {
                    try {
                        awaitCancellation()
                    } finally {
                        attempt.disconnect()
                    }
                }
                try {
                    attempt.requestMethod = "POST"
                    attempt.doOutput = true
                    attempt.connectTimeout = CONNECT_TIMEOUT_MS
                    // Pings come every 20 s, so a long silence is a dead connection.
                    attempt.readTimeout = READ_TIMEOUT_MS
                    attempt.setRequestProperty("Authorization", "Bearer ${connection.token}")
                    attempt.setRequestProperty("Content-Type", "application/connect+json")
                    attempt.setRequestProperty("Accept", "application/connect+json")
                    attempt.setRequestProperty("Connect-Protocol-Version", "1")
                    // A transparent gzip layer could hold events back; the stream is small.
                    attempt.setRequestProperty("Accept-Encoding", "identity")
                    attempt.outputStream.use { it.write(ConnectFraming.envelope("{}".toByteArray())) }
                    val code = attempt.responseCode
                    if (code == 404) throw ChangeStreamException(ChangeStreamException.Kind.NotFound, "events are not enabled on this server")
                    if (code != 200) throw ChangeStreamException(ChangeStreamException.Kind.Status, "event stream failed ($code)")
                    attempt.inputStream.use { input ->
                        while (true) {
                            val frame = ConnectFraming.read(input) ?: return@use
                            if (frame.isEndStream) {
                                ChangeEventDecoder.endError(frame.payload)?.let { throw it }
                                return@use
                            }
                            onEvent(ChangeEventDecoder.event(frame.payload))
                        }
                    }
                } finally {
                    closer.cancel()
                }
            }
        }
    }

    companion object {
        const val PATH = "/commandem.events.v1.EventsService/Watch"
        private const val CONNECT_TIMEOUT_MS = 15_000
        private const val READ_TIMEOUT_MS = 90_000

        fun watchUrl(base: String): String = normalizeBaseUrl(base) + PATH
    }
}

enum class ChangeFeedState { Idle, Connecting, Live, Degraded, Unsupported }

/**
 * Owns the foreground subscription and the polling fallback. [run] suspends
 * for the life of the screen; cancel it to stop. [onRefresh] is told which
 * topics to refetch and is the same code the poll used to call.
 *
 * - hello: refetch everything (the first connect, a reconnect, a new epoch).
 * - changed: refetch that topic, or everything when seq skipped.
 * - two missed pings, a failure or a clean end: degraded, one refetch every
 *   [Timing.pollMs] (never faster, however short the backoff) while reconnecting with a 1 to 60 s backoff.
 * - before the first hello of a connection the feed also polls every
 *   [Timing.pollMs], so a slow or silent connect never leaves the Bridge stale.
 * - the backoff resets only once a connection has proved itself: a ping, or
 *   one ping interval held after hello. A hello followed by a drop does not.
 * - 404: the server runs without --events. Poll silently, never show text.
 */
class ChangeFeed(
    private val source: ChangeStreamSource,
    private val timing: Timing = Timing(),
    private val jitter: () -> Double = { 1.0 },
    private val sleep: suspend (Long) -> Unit = { delay(it) },
    private val onRefresh: suspend (Set<ChangeTopic>) -> Unit,
) {
    data class Timing(
        val pingIntervalMs: Long = 20_000,
        /** Slack on top of two ping intervals before the stream counts as down. */
        val graceMs: Long = 5_000,
        /** The Bridge poll the app always had (8 s); it runs whenever the stream is not live. */
        val pollMs: Long = 8_000,
        val backoffMinMs: Long = 1_000,
        val backoffMaxMs: Long = 60_000,
    ) {
        val missedPingWindowMs: Long get() = pingIntervalMs * 2 + graceMs
    }

    private sealed interface Item {
        data class Event(val event: ChangeEvent) : Item
        data class End(val error: Throwable?) : Item
    }

    private val mutableState = MutableStateFlow(ChangeFeedState.Idle)
    val state: StateFlow<ChangeFeedState> get() = mutableState

    @Volatile
    var epoch: String? = null
        private set

    /** Quiet text for the degraded case only. Unsupported (404) and live show nothing. */
    val quietNote: String? get() = quietNoteFor(mutableState.value, timing)

    private var sincePollMs = 0L
    private var lastSeq: Long? = null

    suspend fun run() {
        var attempt = 0
        while (true) {
            mutableState.value = ChangeFeedState.Connecting
            val outcome = connectOnce()
            if (outcome.proved) attempt = 0
            if ((outcome.error as? ChangeStreamException)?.kind == ChangeStreamException.Kind.NotFound) {
                mutableState.value = ChangeFeedState.Unsupported
                refresh(ALL)
                while (true) waitPolling(timing.pollMs)
            }
            mutableState.value = ChangeFeedState.Degraded
            // A failed reconnect is not a reason to refetch: while the stream is down the poll runs
            // once per pollMs (waitPolling), however short the backoff.
            if (sincePollMs >= timing.pollMs) refresh(ALL)
            waitPolling(backoffMs(attempt, timing, jitter()))
            attempt++
        }
    }

    private class Outcome(val proved: Boolean, val error: Throwable?)

    private suspend fun connectOnce(): Outcome = coroutineScope {
        val items = Channel<Item>(Channel.UNLIMITED)
        val producer = launch {
            try {
                source.watch { items.send(Item.Event(it)) }
                items.send(Item.End(null))
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                items.send(Item.End(e))
            }
        }
        var sawHello = false
        var sawPing = false
        var helloAt = 0L
        var error: Throwable? = null
        var lastItemAt = System.nanoTime()
        var lastPollAt = lastItemAt
        while (true) {
            // Until hello the stream is not live, so the poll keeps running; the silence window still applies.
            val silentMs = (System.nanoTime() - lastItemAt) / 1_000_000
            val toPollMs = timing.pollMs - (System.nanoTime() - lastPollAt) / 1_000_000
            val waitMs = if (sawHello) timing.missedPingWindowMs else minOf(timing.missedPingWindowMs - silentMs, toPollMs)
            val item = withTimeoutOrNull(waitMs.coerceAtLeast(1)) { items.receive() }
            if (item == null) {
                if (!sawHello && (System.nanoTime() - lastItemAt) / 1_000_000 < timing.missedPingWindowMs) {
                    lastPollAt = System.nanoTime()
                    refresh(ALL)
                    continue
                }
                error = IOException("two pings missed")
                break
            }
            lastItemAt = System.nanoTime()
            if (item is Item.End) {
                error = item.error
                break
            }
            when (val event = (item as Item.Event).event) {
                is ChangeEvent.Hello -> {
                    if (!sawHello) helloAt = System.nanoTime()
                    sawHello = true
                    epoch = event.epoch
                    // A new epoch or a reconnect: seq counting starts over and everything is refetched.
                    lastSeq = null
                    mutableState.value = ChangeFeedState.Live
                    refresh(ALL)
                }
                is ChangeEvent.Changed -> {
                    val previous = lastSeq
                    lastSeq = event.seq
                    if (previous != null && event.seq > previous + 1) refresh(ALL) else refresh(setOf(event.topic))
                }
                ChangeEvent.Ping -> sawPing = true
                ChangeEvent.Unknown -> Unit
            }
        }
        producer.cancel()
        val heldMs = if (sawHello) (System.nanoTime() - helloAt) / 1_000_000 else 0L
        Outcome(sawPing || (sawHello && heldMs >= timing.pingIntervalMs), error)
    }

    /** Waits [totalMs], refetching everything each time the poll interval passes. */
    private suspend fun waitPolling(totalMs: Long) {
        var remaining = totalMs
        while (remaining > 0) {
            val chunk = minOf(remaining, timing.pollMs - sincePollMs)
            sleep(chunk)
            remaining -= chunk
            sincePollMs += chunk
            if (sincePollMs >= timing.pollMs) refresh(ALL)
        }
    }

    private suspend fun refresh(topics: Set<ChangeTopic>) {
        sincePollMs = 0
        try {
            onRefresh(topics)
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            // The screen shows its own read error; the feed keeps going.
        }
    }

    companion object {
        private val ALL = ChangeTopic.entries.toSet()

        fun quietNoteFor(state: ChangeFeedState, timing: Timing): String? =
            if (state == ChangeFeedState.Degraded) "Live updates are paused. Refreshing every ${timing.pollMs / 1000} seconds." else null

        /** 1, 2, 4 ... capped at the maximum; jitter (0 to 1) only ever shortens it, by up to half. */
        fun backoffMs(attempt: Int, timing: Timing = Timing(), random: Double = 1.0): Long {
            var base = timing.backoffMinMs
            repeat(attempt.coerceAtMost(20)) { base = minOf(base * 2, timing.backoffMaxMs) }
            base = minOf(base, timing.backoffMaxMs)
            return (base * (0.5 + 0.5 * random.coerceIn(0.0, 1.0))).toLong()
        }
    }
}
