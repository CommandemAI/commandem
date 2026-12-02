package app.commandem.android.data

import java.io.File
import java.net.InetSocketAddress
import java.net.Socket
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test

/**
 * Drives the real ChangeFeed and ConnectChangeStreamSource against a real
 * `commandem web` on loopback. It is skipped unless COMMANDEM_LIVE_EVENTS_BIN
 * names a binary, so the ordinary suite never needs one. The test owns a
 * private HOME and COMMANDEM_SUPPORT_DIR (COMMANDEM_LIVE_EVENTS_DIR), starts
 * and kills the server itself, and prints a "LIVE:" timeline (run Gradle with
 * -i to see it).
 */
class LiveChangeFeedTest {
    private val bin = System.getenv("COMMANDEM_LIVE_EVENTS_BIN")
    private val dir = System.getenv("COMMANDEM_LIVE_EVENTS_DIR")
    private val port = 17_391
    private val t0 = System.nanoTime()

    private fun log(msg: String) = println("LIVE: [%5.1fs] %s".format((System.nanoTime() - t0) / 1e9, msg))

    private fun cmd(vararg args: String): Process {
        val pb = ProcessBuilder(listOf(bin) + args).directory(File(dir)).redirectErrorStream(true)
        pb.environment()["HOME"] = "$dir/home"
        pb.environment()["COMMANDEM_HOME"] = "$dir/support"
        pb.environment()["COMMANDEM_SUPPORT_DIR"] = "$dir/support"
        return pb.start()
    }

    private fun run(vararg args: String): String {
        val p = cmd(*args)
        val out = p.inputStream.bufferedReader().readText()
        p.waitFor(60, TimeUnit.SECONDS)
        return out.trim()
    }

    private fun serve(events: Boolean): Process {
        val args = mutableListOf("web", "--listen", "127.0.0.1:$port", "--token-file", "$dir/token", "--interval", "1s")
        if (events) args += "--events"
        val p = cmd(*args.toTypedArray())
        val deadline = System.currentTimeMillis() + 20_000
        while (System.currentTimeMillis() < deadline) {
            try { Socket().use { it.connect(InetSocketAddress("127.0.0.1", port), 200) }; break } catch (_: Exception) { Thread.sleep(100) }
        }
        log("server up (events=$events)")
        return p
    }

    private suspend fun until(what: String, ms: Long, cond: () -> Boolean) {
        withTimeout(ms) { while (!cond()) delay(50) }
        log("saw: $what")
    }

    @Test
    fun liveRun() = runBlocking {
        assumeTrue("COMMANDEM_LIVE_EVENTS_BIN not set", bin != null && dir != null)
        val connection = Connection("http://127.0.0.1:$port", File("$dir/token").readText().trim())
        val api = HttpCommandemApi(connection)
        val refreshes = java.util.Collections.synchronizedList(mutableListOf<Set<ChangeTopic>>())
        fun mark() = refreshes.size
        fun feed() = ChangeFeed(ConnectChangeStreamSource(connection)) { topics ->
            val bridge = try { api.bridge().tiles.joinToString(",") { "${it.id}=${it.value}" } } catch (e: Exception) { "read failed: ${e.message}" }
            log("refetch ${topics.joinToString("+")} -> bridge tiles $bridge")
            refreshes += topics
        }
        val all = ChangeTopic.entries.toSet()

        // Phase 1 to 3: a server with --events.
        var server = serve(events = true)
        val f1 = feed()
        val job = CoroutineScope(Dispatchers.IO).launch { f1.run() }
        until("hello (state Live)", 20_000) { f1.state.value == ChangeFeedState.Live }
        log("epoch=${f1.epoch}")
        until("hello refetch of everything", 10_000) { refreshes.firstOrNull() == all }

        val before = mark()
        log("enqueue: " + run("enqueue", "--no-mission", "--force", "proj", "live events check"))
        until("a topic refetch after the enqueue", 30_000) { refreshes.drop(before).any { it != all } }
        assertTrue(refreshes.drop(before).any { it.size == 1 })

        log("killing the server")
        server.destroyForcibly().waitFor()
        until("state Degraded", 90_000) { f1.state.value == ChangeFeedState.Degraded }
        log("quiet note: ${f1.quietNote}")
        val degradedMark = mark()
        until("an 8 s poll refetch while down", 30_000) { mark() > degradedMark }

        server = serve(events = true)
        until("recovery: state Live again", 90_000) { f1.state.value == ChangeFeedState.Live }
        log("epoch after restart=${f1.epoch}")
        job.cancelAndJoin()
        server.destroyForcibly().waitFor()
        delay(500)

        // Phase 4: a server without --events answers 404.
        server = serve(events = false)
        refreshes.clear()
        val f2 = feed()
        val job2 = CoroutineScope(Dispatchers.IO).launch { f2.run() }
        until("state Unsupported (404)", 20_000) { f2.state.value == ChangeFeedState.Unsupported }
        log("quiet note on 404: ${f2.quietNote}")
        until("two polls on the 404 server (8 s apart)", 40_000) { refreshes.size >= 3 }
        job2.cancelAndJoin()
        server.destroyForcibly().waitFor()
        log("done")
    }
}
